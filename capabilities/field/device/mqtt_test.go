package device

import (
	"encoding/binary"
	"io"
	"net"
	"testing"
	"time"
)

func TestMQTT(t *testing.T) {
	c, s := net.Pipe()
	defer c.Close()
	c.SetDeadline(time.Now().Add(time.Second))
	go func() {
		defer s.Close()
		for _, pair := range []struct {
			kind byte
			ack  string
		}{{0x10, "\x20\x02\x00\x00"}, {0x82, "\x90\x03\x00\x01\x00"}} {
			var h [2]byte
			if _, err := io.ReadFull(s, h[:]); err != nil || h[0] != pair.kind {
				return
			}
			b := make([]byte, h[1])
			io.ReadFull(s, b)
			if h[0] == 0x10 && (string(b[2:6]) != "MQTT" || b[6] != 4 || b[7] != 2) {
				return
			}
			if h[0] == 0x82 && (binary.BigEndian.Uint16(b) != 1 || string(b[4:len(b)-1]) != "d/2" || b[len(b)-1] != 0) {
				return
			}
			io.WriteString(s, pair.ack)
		}
		for _, flags := range []byte{0x31, 0x30} {
			body := "\x00\x03d/2" + "3,1800000000000000,50000,g"
			if flags == 0x31 {
				body = "\x00\x03d/2stale"
			}
			s.Write(append([]byte{flags, byte(len(body))}, body...))
		}
	}()
	m, err := Subscribe(c, "d/2")
	if err != nil {
		t.Fatal(err)
	}
	data, err := m.publish()
	if err != nil {
		t.Fatal(err)
	}
	seq, at, v, err := parseSample(data, "g")
	if err != nil || seq != 3 || at != 1800000000000000 || v != 50000 {
		t.Fatal(seq, at, v, err)
	}
}
