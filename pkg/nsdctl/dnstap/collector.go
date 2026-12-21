package dnstap

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"slices"
	"strings"
	"sync"

	"github.com/miekg/dns"
)

// Bucket is one aggregated top-N counter (e.g. top queried domain or client IP).
type Bucket struct {
	Label string `json:"label"`
	Count int64  `json:"count"`
}

// Collector listens on a Unix domain socket or TCP address, speaks Frame Streams (FSTRM)
// with NSD dnstap, and retains a bounded ring buffer of decoded QueryEvents.
type Collector struct {
	addr     string
	capacity int
	ln       net.Listener
	wg       sync.WaitGroup

	mu     sync.RWMutex
	events []QueryEvent
	next   int
	full   bool
}

// NewCollector creates a collector retaining up to capacity recent events (default 2000).
func NewCollector(listenAddr string, capacity int) *Collector {
	if capacity <= 0 {
		capacity = 2000
	}
	return &Collector{
		addr:     strings.TrimSpace(listenAddr),
		capacity: capacity,
		events:   make([]QueryEvent, capacity),
	}
}

// Start begins accepting FSTRM connections from NSD over Unix socket or TCP.
func (c *Collector) Start() error {
	if c.addr == "" {
		return errors.New("dnstap: listen address is required")
	}
	var (
		ln  net.Listener
		err error
	)
	if strings.HasPrefix(c.addr, "/") || strings.HasPrefix(c.addr, "unix://") {
		p := strings.TrimPrefix(c.addr, "unix://")
		_ = os.Remove(p)
		ln, err = net.Listen("unix", p)
	} else {
		ln, err = net.Listen("tcp", strings.TrimPrefix(c.addr, "tcp://"))
	}
	if err != nil {
		return fmt.Errorf("dnstap: listen %s: %w", c.addr, err)
	}
	c.ln = ln
	c.wg.Add(1)
	go c.acceptLoop()
	return nil
}

// Addr returns the bound listener address.
func (c *Collector) Addr() string {
	if c.ln == nil {
		return c.addr
	}
	return c.ln.Addr().String()
}

// Stop closes the listener and waits for active connections to exit.
func (c *Collector) Stop() error {
	if c.ln == nil {
		return nil
	}
	err := c.ln.Close()
	c.wg.Wait()
	return err
}

func (c *Collector) acceptLoop() {
	defer c.wg.Done()
	for {
		conn, err := c.ln.Accept()
		if err != nil {
			return
		}
		c.wg.Add(1)
		go func(nc net.Conn) {
			defer c.wg.Done()
			defer nc.Close()
			c.handleConn(nc)
		}(conn)
	}
}

func (c *Collector) handleConn(conn net.Conn) {
	for {
		isCtrl, payload, err := readFrame(conn)
		if err != nil {
			return
		}
		if isCtrl {
			ctrlType, ct, perr := parseControlFrame(payload)
			if perr != nil {
				return
			}
			switch ctrlType {
			case ctrlReady:
				if ct == "" {
					ct = ContentType
				}
				if err := writeControlFrame(conn, ctrlAccept, ct); err != nil {
					return
				}
			case ctrlStart:
				// Stream started; continue reading data frames.
			case ctrlStop:
				_ = writeControlFrame(conn, ctrlFinish, "")
				return
			}
			continue
		}
		ev, err := DecodeDnstap(payload)
		if err == nil && ev.QName != "" {
			c.record(ev)
		}
	}
}

func (c *Collector) record(ev QueryEvent) {
	c.mu.Lock()
	c.events[c.next] = ev
	c.next = (c.next + 1) % c.capacity
	if c.next == 0 {
		c.full = true
	}
	c.mu.Unlock()
}

// Snapshot returns up to limit most recent events (newest first), optionally filtered by zone suffix,
// along with top queried domain names and top client IPs across all matching buffered events.
func (c *Collector) Snapshot(zoneFilter string, limit int) (recent []QueryEvent, topDomains []Bucket, topClients []Bucket, total int) {
	if limit <= 0 {
		limit = 50
	}
	zf := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(zoneFilter)), ".")

	c.mu.RLock()
	count := c.next
	if c.full {
		count = c.capacity
	}
	domCounts := make(map[string]int64)
	cliCounts := make(map[string]int64)
	recent = make([]QueryEvent, 0, min(limit, count))

	for i := 0; i < count; i++ {
		idx := (c.next - 1 - i + c.capacity) % c.capacity
		ev := c.events[idx]
		if zf != "" && ev.QName != zf && !strings.HasSuffix(ev.QName, "."+zf) {
			continue
		}
		total++
		domCounts[ev.QName]++
		if ev.ClientIP != "" {
			cliCounts[ev.ClientIP]++
		}
		if len(recent) < limit {
			recent = append(recent, ev)
		}
	}
	c.mu.RUnlock()

	return recent, topBuckets(domCounts, 12), topBuckets(cliCounts, 12), total
}

func topBuckets(m map[string]int64, maxItems int) []Bucket {
	out := make([]Bucket, 0, len(m))
	for k, v := range m {
		if k != "" && v > 0 {
			out = append(out, Bucket{Label: k, Count: v})
		}
	}
	slices.SortFunc(out, func(a, b Bucket) int {
		if a.Count != b.Count {
			if a.Count > b.Count {
				return -1
			}
			return 1
		}
		return strings.Compare(a.Label, b.Label)
	})
	if len(out) > maxItems {
		out = out[:maxItems]
	}
	return out
}

// Emitter is a lightweight FSTRM client for sending dnstap events (used by tests & simulator).
type Emitter struct {
	target string
	mu     sync.Mutex
	conn   net.Conn
}

func NewEmitter(target string) *Emitter {
	return &Emitter{target: strings.TrimSpace(target)}
}

func (e *Emitter) Send(ctx context.Context, ev QueryEvent, dnsMsg *dns.Msg) error {
	if e.target == "" {
		return nil
	}
	payload, err := EncodeEvent(ev, dnsMsg)
	if err != nil {
		return err
	}
	e.mu.Lock()
	defer e.mu.Unlock()

	if e.conn == nil {
		if err := e.connectLocked(ctx); err != nil {
			return err
		}
	}
	if err := writeDataFrame(e.conn, payload); err != nil {
		_ = e.conn.Close()
		e.conn = nil
		if cerr := e.connectLocked(ctx); cerr != nil {
			return cerr
		}
		return writeDataFrame(e.conn, payload)
	}
	return nil
}

func (e *Emitter) Close() error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.conn == nil {
		return nil
	}
	_ = writeControlFrame(e.conn, ctrlStop, "")
	_, _, _ = readFrame(e.conn)
	err := e.conn.Close()
	e.conn = nil
	return err
}

func (e *Emitter) connectLocked(ctx context.Context) error {
	d := net.Dialer{}
	network := "tcp"
	addr := strings.TrimPrefix(e.target, "tcp://")
	if strings.HasPrefix(e.target, "/") || strings.HasPrefix(e.target, "unix://") {
		network = "unix"
		addr = strings.TrimPrefix(e.target, "unix://")
	}
	conn, err := d.DialContext(ctx, network, addr)
	if err != nil {
		return err
	}
	// Bi-directional FSTRM handshake: READY -> ACCEPT -> START.
	if err := writeControlFrame(conn, ctrlReady, ContentType); err != nil {
		_ = conn.Close()
		return err
	}
	isCtrl, payload, err := readFrame(conn)
	if err != nil || !isCtrl {
		_ = conn.Close()
		if err == nil {
			err = io.ErrUnexpectedEOF
		}
		return err
	}
	ct, _, err := parseControlFrame(payload)
	if err != nil || ct != ctrlAccept {
		_ = conn.Close()
		return fmt.Errorf("dnstap/fstrm: expected ACCEPT, got %d (%v)", ct, err)
	}
	if err := writeControlFrame(conn, ctrlStart, ContentType); err != nil {
		_ = conn.Close()
		return err
	}
	e.conn = conn
	return nil
}
