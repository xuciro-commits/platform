package device

import (
	"bufio"
	"bytes"
	"io"
	"net"
	"testing"
	"time"
)

func exchange(t *testing.T, request, reply []byte) net.Conn {
	t.Helper()
	c, s := net.Pipe()
	t.Cleanup(func() { c.Close() })
	c.SetDeadline(time.Now().Add(time.Second))
	go func() {
		defer s.Close()
		got := make([]byte, len(request))
		if _, err := io.ReadFull(s, got); err != nil || !bytes.Equal(got, request) {
			t.Errorf("request %x: %v", got, err)
			return
		}
		for _, b := range reply {
			if _, err := s.Write([]byte{b}); err != nil {
				return
			}
		}
	}()
	return c
}

func TestReadRegister(t *testing.T) {
	for _, tc := range []struct {
		rtu            bool
		request, reply []byte
	}{
		{false, []byte{0, 7, 0, 0, 0, 6, 1, 3, 0, 0, 0, 1}, []byte{0, 7, 0, 0, 0, 5, 1, 3, 2, 0xc3, 0x50}},
		{true, []byte{1, 3, 0, 0, 0, 1, 0x84, 0x0a}, []byte{1, 3, 2, 0, 10, 0x38, 0x43}},
	} {
		r := Register{Unit: 1, Function: 3, RTU: tc.rtu}
		value, err := r.Read(exchange(t, tc.request, tc.reply), 7)
		if err != nil || (tc.rtu && value != 10) || (!tc.rtu && value != 50000) {
			t.Fatal(value, err)
		}
		if tc.rtu {
			tc.reply[6] ^= 1
		} else {
			tc.reply[1]++
		}
		if _, err := r.Read(exchange(t, tc.request, tc.reply), 7); err == nil {
			t.Fatal("bad correlation or CRC accepted")
		}
	}
}

func TestScale(t *testing.T) {
	for _, tc := range []struct {
		line       string
		value      int64
		stable, ok bool
	}{
		{"S S      50.000 kg", 50000, true, true}, {"S D -0.01 kg", -10, false, true},
		{"S S 9007199254740993 g", 9007199254740993, true, true},
		{"S S 0.0001 kg", 0, false, false}, {"S S 10 lb", 0, false, false}, {"S +", 0, false, false},
		{"S S 9223372036854776 kg", 0, false, false}, {"S S 3e4 g", 0, false, false},
	} {
		c := exchange(t, []byte("SI\r\n"), []byte(tc.line+"\r\n"))
		v, stable, err := ReadSICS(c, bufio.NewReader(c), "g")
		if (err == nil) != tc.ok || tc.ok && (v != tc.value || stable != tc.stable) {
			t.Fatalf("%s: %d %v %v", tc.line, v, stable, err)
		}
	}
}

func TestScanLabel(t *testing.T) {
	code, err := Scan(bufio.NewReader(bytes.NewBufferString("P-06\r\n")))
	if err != nil || code != "P-06" {
		t.Fatal(code, err)
	}
	data, err := Label(code)
	if err != nil || !bytes.Contains(data, []byte("^FDP-06^FS")) {
		t.Fatal(string(data), err)
	}
	if _, err = Label("A^XZ^XA"); err == nil {
		t.Fatal("embedded command")
	}
	if _, err = Scan(bufio.NewReader(bytes.NewBufferString("PARTIAL"))); err == nil {
		t.Fatal("truncated scan")
	}
}
