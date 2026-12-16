package device

import (
	"bufio"
	"testing"
)

type repeatFrame []byte

func (r repeatFrame) Read(b []byte) (int, error)      { return copy(b, r), nil }
func (repeatFrame) Write(b []byte) (int, error)       { return len(b), nil }
func (repeatFrame) WriteString(s string) (int, error) { return len(s), nil }

func BenchmarkSICS(b *testing.B) {
	port := repeatFrame("S S   50.000 kg\r\n")
	rd := bufio.NewReader(port)
	b.ReportAllocs()
	for b.Loop() {
		v, ok, err := ReadSICS(&port, rd, "g")
		if !ok || err != nil || v != 50000 {
			b.Fatal(v, err)
		}
	}
}

type registerPort struct{ data []byte }

func (r *registerPort) Write(b []byte) (int, error) { r.data = sampleFrame; return len(b), nil }
func (r *registerPort) Read(b []byte) (int, error) {
	n := copy(b, r.data)
	r.data = r.data[n:]
	return n, nil
}

var sampleFrame = []byte{0, 7, 0, 0, 0, 5, 1, 3, 2, 0xc3, 0x50}

func BenchmarkModbus(b *testing.B) {
	port := &registerPort{}
	reg := Register{Unit: 1, Function: 3}
	b.ReportAllocs()
	for b.Loop() {
		v, err := reg.Read(port, 7)
		if err != nil || v != 50000 {
			b.Fatal(v, err)
		}
	}
}
