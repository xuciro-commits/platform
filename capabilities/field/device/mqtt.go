package device

import (
	"bytes"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Subscription is a short-lived, clean MQTT 3.1.1 session for one QoS 0 topic.
type Subscription struct {
	port  io.ReadWriter
	topic string
	buf   [4096]byte
}

func Subscribe(port io.ReadWriter, topic string) (*Subscription, error) {
	if len(topic) == 0 || len(topic) > 1024 || strings.ContainsAny(topic, "+#\x00") || !utf8.ValidString(topic) {
		return nil, errors.New("expected one exact MQTT topic")
	}
	m := &Subscription{port: port, topic: topic}
	client := rand.Text()[:20]
	connect := append([]byte{0, 4, 'M', 'Q', 'T', 'T', 4, 2, 0, 0, 0, byte(len(client))}, client...)
	sub := append([]byte{0, 1, byte(len(topic) >> 8), byte(len(topic))}, topic...)
	for _, step := range []struct {
		kind byte
		data []byte
		ack  string
	}{
		{0x10, connect, "\x20\x02\x00\x00"},
		{0x82, append(sub, 0), "\x90\x03\x00\x01\x00"},
	} {
		pkt := binary.AppendUvarint([]byte{step.kind}, uint64(len(step.data)))
		pkt = append(pkt, step.data...)
		if n, err := port.Write(pkt); err != nil {
			return nil, err
		} else if n != len(pkt) {
			return nil, io.ErrShortWrite
		}
		ack := m.buf[:len(step.ack)]
		if _, err := io.ReadFull(port, ack); err != nil {
			return nil, err
		}
		if string(ack) != step.ack {
			return nil, fmt.Errorf("MQTT request %x rejected: %x", step.kind, ack)
		}
	}
	return m, nil
}

func (m *Subscription) publish() ([]byte, error) {
	for {
		b := m.buf[:]
		if _, err := io.ReadFull(m.port, b[:2]); err != nil {
			return nil, err
		}
		flags := b[0]
		size := int(b[1])
		if size >= 128 {
			if _, err := io.ReadFull(m.port, b[2:3]); err != nil {
				return nil, err
			}
			size = size&127 + int(b[2])*128
		}
		if flags != 0x30 && flags != 0x31 || size < 2 || size > len(b) {
			return nil, errors.New("invalid or oversized MQTT publish")
		}
		if _, err := io.ReadFull(m.port, b[:size]); err != nil {
			return nil, err
		}
		n := int(binary.BigEndian.Uint16(b))
		if n+2 > size || string(b[2:n+2]) != m.topic {
			return nil, errors.New("MQTT topic mismatch")
		}
		if flags == 0x31 {
			continue
		}
		return b[n+2 : size], nil
	}
}

// Next reads sequence,UnixMicro,value,unit. Retained snapshots are never events.
func (m *Subscription) Next(unit string) (uint64, int64, int64, error) {
	data, err := m.publish()
	if err != nil {
		return 0, 0, 0, err
	}
	seqText, data, _ := bytes.Cut(data, []byte(","))
	atText, data, _ := bytes.Cut(data, []byte(","))
	valueText, u, ok := bytes.Cut(data, []byte(","))
	if !ok || string(u) != unit {
		return 0, 0, 0, errors.New("MQTT sample needs sequence,time,value,unit")
	}
	seq, err := strconv.ParseUint(string(seqText), 10, 64)
	if err != nil {
		return 0, 0, 0, err
	}
	at, err := strconv.ParseInt(string(atText), 10, 64)
	if err != nil {
		return 0, 0, 0, err
	}
	value, err := strconv.ParseInt(string(valueText), 10, 64)
	return seq, at, value, err
}
