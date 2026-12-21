package dnstap

import (
	"encoding/binary"
	"fmt"
	"net"
	"strings"
	"time"

	"github.com/miekg/dns"
)

// MessageType matches dnstap.Message.Type in NSD's dnstap/dnstap.proto.
type MessageType uint32

const (
	AuthQuery         MessageType = 1
	AuthResponse      MessageType = 2
	ResolverQuery     MessageType = 3
	ResolverResponse  MessageType = 4
	ClientQuery       MessageType = 5
	ClientResponse    MessageType = 6
	ForwarderQuery    MessageType = 7
	ForwarderResponse MessageType = 8
	StubQuery         MessageType = 9
	StubResponse      MessageType = 10
)

func (m MessageType) String() string {
	switch m {
	case AuthQuery:
		return "AUTH_QUERY"
	case AuthResponse:
		return "AUTH_RESPONSE"
	case ResolverQuery:
		return "RESOLVER_QUERY"
	case ResolverResponse:
		return "RESOLVER_RESPONSE"
	case ClientQuery:
		return "CLIENT_QUERY"
	case ClientResponse:
		return "CLIENT_RESPONSE"
	case ForwarderQuery:
		return "FORWARDER_QUERY"
	case ForwarderResponse:
		return "FORWARDER_RESPONSE"
	case StubQuery:
		return "STUB_QUERY"
	case StubResponse:
		return "STUB_RESPONSE"
	default:
		return fmt.Sprintf("TYPE_%d", uint32(m))
	}
}

// QueryEvent is a decoded, high-level DNS telemetry event received from NSD dnstap.
type QueryEvent struct {
	Timestamp     time.Time `json:"timestamp"`
	Identity      string    `json:"identity"`
	Version       string    `json:"version"`
	MessageType   string    `json:"messageType"`
	Protocol      string    `json:"protocol"` // UDP or TCP
	ClientIP      string    `json:"clientIp"`
	ClientPort    uint32    `json:"clientPort"`
	QName         string    `json:"qname"`
	QType         string    `json:"qtype"`
	RCode         string    `json:"rcode"`
	ResponseBytes int       `json:"responseBytes"`
}

// EncodeEvent encodes a QueryEvent (plus wire DNS message) into a valid dnstap.Dnstap protobuf frame.
// Useful for testing and for the NSD protocol simulator.
func EncodeEvent(ev QueryEvent, dnsMsg *dns.Msg) ([]byte, error) {
	wire, err := dnsMsg.Pack()
	if err != nil {
		return nil, err
	}
	var mtype uint64 = uint64(AuthResponse)
	if ev.MessageType == "AUTH_QUERY" {
		mtype = uint64(AuthQuery)
	}
	var family uint64 = 1 // INET
	ip := net.ParseIP(ev.ClientIP)
	var ipBytes []byte
	if ip != nil {
		if ip4 := ip.To4(); ip4 != nil {
			family = 1
			ipBytes = ip4
		} else {
			family = 2
			ipBytes = ip.To16()
		}
	}
	var proto uint64 = 1 // UDP
	if strings.EqualFold(ev.Protocol, "TCP") {
		proto = 2
	}
	ts := ev.Timestamp
	if ts.IsZero() {
		ts = time.Now().UTC()
	}

	var msg []byte
	msg = appendVarintField(msg, 1, mtype)
	msg = appendVarintField(msg, 2, family)
	msg = appendVarintField(msg, 3, proto)
	if len(ipBytes) > 0 {
		msg = appendBytesField(msg, 4, ipBytes)
	}
	if ev.ClientPort > 0 {
		msg = appendVarintField(msg, 6, uint64(ev.ClientPort))
	}
	if mtype == uint64(AuthQuery) {
		msg = appendVarintField(msg, 8, uint64(ts.Unix()))
		msg = appendFixed32Field(msg, 9, uint32(ts.Nanosecond()))
		msg = appendBytesField(msg, 10, wire)
	} else {
		msg = appendVarintField(msg, 12, uint64(ts.Unix()))
		msg = appendFixed32Field(msg, 13, uint32(ts.Nanosecond()))
		msg = appendBytesField(msg, 14, wire)
	}

	var top []byte
	if ev.Identity != "" {
		top = appendBytesField(top, 1, []byte(ev.Identity))
	}
	if ev.Version != "" {
		top = appendBytesField(top, 2, []byte(ev.Version))
	}
	top = appendBytesField(top, 14, msg)
	top = appendVarintField(top, 15, 1) // Dnstap.Type.MESSAGE = 1
	return top, nil
}

// DecodeDnstap decodes a raw protobuf `dnstap.Dnstap` payload (dnstap/dnstap.proto).
func DecodeDnstap(data []byte) (QueryEvent, error) {
	var ev QueryEvent
	var msgBytes []byte
	off := 0
	for off < len(data) {
		fieldNum, wireType, n := consumeTag(data[off:])
		if n <= 0 {
			return ev, fmt.Errorf("dnstap: invalid protobuf tag at %d", off)
		}
		off += n
		switch wireType {
		case 0: // varint
			_, vn := consumeVarint(data[off:])
			if vn <= 0 {
				return ev, fmt.Errorf("dnstap: invalid varint")
			}
			off += vn
		case 2: // length-delimited
			b, bn := consumeBytes(data[off:])
			if bn <= 0 {
				return ev, fmt.Errorf("dnstap: invalid bytes field %d", fieldNum)
			}
			off += bn
			switch fieldNum {
			case 1:
				ev.Identity = string(b)
			case 2:
				ev.Version = string(b)
			case 14:
				msgBytes = b
			}
		case 5: // fixed32
			if off+4 > len(data) {
				return ev, fmt.Errorf("dnstap: truncated fixed32")
			}
			off += 4
		case 1: // fixed64
			if off+8 > len(data) {
				return ev, fmt.Errorf("dnstap: truncated fixed64")
			}
			off += 8
		default:
			return ev, fmt.Errorf("dnstap: unsupported wire type %d", wireType)
		}
	}
	if len(msgBytes) == 0 {
		return ev, fmt.Errorf("dnstap: missing message payload")
	}
	if err := decodeMessage(msgBytes, &ev); err != nil {
		return ev, err
	}
	return ev, nil
}

func decodeMessage(data []byte, ev *QueryEvent) error {
	var qSec, rSec int64
	var qNsec, rNsec int64
	var qWire, rWire []byte

	off := 0
	for off < len(data) {
		fieldNum, wireType, n := consumeTag(data[off:])
		if n <= 0 {
			return fmt.Errorf("dnstap: invalid message tag at %d", off)
		}
		off += n
		switch wireType {
		case 0:
			v, vn := consumeVarint(data[off:])
			if vn <= 0 {
				return fmt.Errorf("dnstap: invalid message varint")
			}
			off += vn
			switch fieldNum {
			case 1:
				ev.MessageType = MessageType(v).String()
			case 3:
				if v == 2 {
					ev.Protocol = "TCP"
				} else {
					ev.Protocol = "UDP"
				}
			case 6:
				ev.ClientPort = uint32(v)
			case 8:
				qSec = int64(v)
			case 12:
				rSec = int64(v)
			}
		case 2:
			b, bn := consumeBytes(data[off:])
			if bn <= 0 {
				return fmt.Errorf("dnstap: invalid message bytes field %d", fieldNum)
			}
			off += bn
			switch fieldNum {
			case 4:
				if len(b) == 4 || len(b) == 16 {
					ev.ClientIP = net.IP(b).String()
				}
			case 10:
				qWire = b
			case 14:
				rWire = b
			}
		case 5:
			if off+4 > len(data) {
				return fmt.Errorf("dnstap: truncated fixed32")
			}
			v := binary.LittleEndian.Uint32(data[off : off+4])
			off += 4
			switch fieldNum {
			case 9:
				qNsec = int64(v)
			case 13:
				rNsec = int64(v)
			}
		case 1:
			if off+8 > len(data) {
				return fmt.Errorf("dnstap: truncated fixed64")
			}
			off += 8
		default:
			return fmt.Errorf("dnstap: unsupported message wire type %d", wireType)
		}
	}

	if rSec > 0 {
		ev.Timestamp = time.Unix(rSec, rNsec).UTC()
	} else if qSec > 0 {
		ev.Timestamp = time.Unix(qSec, qNsec).UTC()
	} else {
		ev.Timestamp = time.Now().UTC()
	}
	if ev.Protocol == "" {
		ev.Protocol = "UDP"
	}

	wire := rWire
	if len(wire) == 0 {
		wire = qWire
	} else {
		ev.ResponseBytes = len(rWire)
	}
	if len(wire) > 0 {
		m := new(dns.Msg)
		if err := m.Unpack(wire); err == nil {
			if len(m.Question) > 0 {
				ev.QName = strings.TrimSuffix(strings.ToLower(m.Question[0].Name), ".")
				ev.QType = dns.TypeToString[m.Question[0].Qtype]
				if ev.QType == "" {
					ev.QType = fmt.Sprintf("TYPE%d", m.Question[0].Qtype)
				}
			}
			if len(rWire) > 0 {
				ev.RCode = dns.RcodeToString[m.Rcode]
				if ev.RCode == "" {
					ev.RCode = fmt.Sprintf("RCODE%d", m.Rcode)
				}
			}
		}
	}
	return nil
}

func appendVarintField(dst []byte, fieldNum uint64, v uint64) []byte {
	dst = binary.AppendUvarint(dst, (fieldNum<<3)|0)
	return binary.AppendUvarint(dst, v)
}

func appendBytesField(dst []byte, fieldNum uint64, b []byte) []byte {
	dst = binary.AppendUvarint(dst, (fieldNum<<3)|2)
	dst = binary.AppendUvarint(dst, uint64(len(b)))
	return append(dst, b...)
}

func appendFixed32Field(dst []byte, fieldNum uint64, v uint32) []byte {
	dst = binary.AppendUvarint(dst, (fieldNum<<3)|5)
	return binary.LittleEndian.AppendUint32(dst, v)
}

func consumeTag(b []byte) (fieldNum uint64, wireType uint64, n int) {
	v, n := binary.Uvarint(b)
	if n <= 0 {
		return 0, 0, -1
	}
	return v >> 3, v & 0x7, n
}

func consumeVarint(b []byte) (uint64, int) {
	v, n := binary.Uvarint(b)
	if n <= 0 {
		return 0, -1
	}
	return v, n
}

func consumeBytes(b []byte) ([]byte, int) {
	l, n := binary.Uvarint(b)
	if n <= 0 || int(l) < 0 || n+int(l) > len(b) {
		return nil, -1
	}
	return b[n : n+int(l)], n + int(l)
}
