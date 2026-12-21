package dnstap

import (
	"encoding/binary"
	"fmt"
	"io"
)

// Frame Streams (FSTRM) wire constants matching NSD's dnstap / libfstrm.
const (
	ContentType = "protobuf:dnstap.Dnstap"

	ctrlAccept = uint32(0x01)
	ctrlStart  = uint32(0x02)
	ctrlStop   = uint32(0x03)
	ctrlReady  = uint32(0x04)
	ctrlFinish = uint32(0x05)

	fieldContentType = uint32(0x01)

	maxFrameSize = 4 * 1024 * 1024
)

func readFrame(r io.Reader) (isControl bool, payload []byte, err error) {
	var lenBuf [4]byte
	if _, err := io.ReadFull(r, lenBuf[:]); err != nil {
		return false, nil, err
	}
	frameLen := binary.BigEndian.Uint32(lenBuf[:])
	if frameLen == 0 {
		// Control frame: 4-byte control frame length followed by control payload.
		if _, err := io.ReadFull(r, lenBuf[:]); err != nil {
			return true, nil, err
		}
		ctrlLen := binary.BigEndian.Uint32(lenBuf[:])
		if ctrlLen == 0 || ctrlLen > 64*1024 {
			return true, nil, fmt.Errorf("dnstap/fstrm: invalid control frame length %d", ctrlLen)
		}
		buf := make([]byte, ctrlLen)
		if _, err := io.ReadFull(r, buf); err != nil {
			return true, nil, err
		}
		return true, buf, nil
	}
	if frameLen > maxFrameSize {
		return false, nil, fmt.Errorf("dnstap/fstrm: data frame length %d exceeds limit", frameLen)
	}
	buf := make([]byte, frameLen)
	if _, err := io.ReadFull(r, buf); err != nil {
		return false, nil, err
	}
	return false, buf, nil
}

func writeDataFrame(w io.Writer, payload []byte) error {
	var lenBuf [4]byte
	binary.BigEndian.PutUint32(lenBuf[:], uint32(len(payload)))
	if _, err := w.Write(lenBuf[:]); err != nil {
		return err
	}
	_, err := w.Write(payload)
	return err
}

func writeControlFrame(w io.Writer, ctrlType uint32, contentType string) error {
	size := 4
	if contentType != "" {
		size += 8 + len(contentType)
	}
	buf := make([]byte, 8+size)
	// Leading 0x00000000 escape + control frame length
	binary.BigEndian.PutUint32(buf[0:4], 0)
	binary.BigEndian.PutUint32(buf[4:8], uint32(size))
	binary.BigEndian.PutUint32(buf[8:12], ctrlType)
	if contentType != "" {
		binary.BigEndian.PutUint32(buf[12:16], fieldContentType)
		binary.BigEndian.PutUint32(buf[16:20], uint32(len(contentType)))
		copy(buf[20:], contentType)
	}
	_, err := w.Write(buf)
	return err
}

func parseControlFrame(payload []byte) (ctrlType uint32, contentType string, err error) {
	if len(payload) < 4 {
		return 0, "", fmt.Errorf("dnstap/fstrm: control frame too short")
	}
	ctrlType = binary.BigEndian.Uint32(payload[0:4])
	off := 4
	for off+8 <= len(payload) {
		ft := binary.BigEndian.Uint32(payload[off : off+4])
		fl := int(binary.BigEndian.Uint32(payload[off+4 : off+8]))
		off += 8
		if off+fl > len(payload) {
			return ctrlType, contentType, fmt.Errorf("dnstap/fstrm: truncated control field")
		}
		if ft == fieldContentType {
			contentType = string(payload[off : off+fl])
		}
		off += fl
	}
	return ctrlType, contentType, nil
}
