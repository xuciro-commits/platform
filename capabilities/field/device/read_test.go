package device

import (
	"bufio"
	"net"
	"testing"
	"time"

	"platformfield"
)

func TestCaptureTCP(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	go func() {
		conn, err := l.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		lines := bufio.NewReader(conn)
		for _, s := range []string{"S D 1.000 kg", "S S 1.000 kg", "S S 1.000 kg", "S S 1.000 kg"} {
			line, err := lines.ReadString('\n')
			if err != nil || line != "SI\r\n" {
				return
			}
			conn.Write([]byte(s + "\r\n"))
		}
	}()
	start := time.Now().UnixMicro()
	slot := field.Slot{Station: "s", Purpose: "net"}
	op := field.Operation{ID: "1", Slot: slot, FromUS: start, UntilUS: start + 2000000, Need: field.Requirement{Contract: "measure.mass/1", Unit: "g", Min: 0, Max: 2000, MaxStep: 1, HoldUS: 5000, MaxGapUS: 500000}}
	b := field.Binding{ID: 7, Slot: slot, Source: "scale", Generation: "1", FromUS: start, Contract: "measure.mass/1", Unit: "g", Min: 0, Max: 2000, Step: 1}
	cfg := Reader{Protocol: "sics", Endpoint: "tcp://" + l.Addr().String(), PollMS: 10}
	result, err := cfg.Capture(op, b)
	if err != nil || result.State != field.Captured || result.First.Sequence != 2 || result.Last.Value != 1000 {
		t.Fatalf("%+v %v", result, err)
	}
}
