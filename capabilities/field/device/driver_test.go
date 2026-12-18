package device

import (
	"bufio"
	"fmt"
	"net"
	"testing"
	"time"

	"platformfield"
)

func measurement(at int64) (field.Operation, field.Binding) {
	slot := field.Slot{Station: "S", Purpose: "net"}
	op := field.Operation{ID: "1", Slot: slot, FromUS: at, UntilUS: at + 3_000_000, Need: field.Requirement{Contract: "measure.mass/1", Unit: "g", Max: 60000, MaxStep: 5, HoldUS: 20000, MaxGapUS: 500000}}
	binding := field.Binding{ID: 7, Slot: slot, Source: "A", Generation: "one", FromUS: at, Contract: "measure.mass/1", Unit: "g", Max: 60000, Step: 1}
	return op, binding
}

func TestSimulation(t *testing.T) {
	op, b := measurement(100)
	for _, tc := range []struct {
		scenario string
		reason   field.Reason
	}{
		{"normal", ""}, {"gap", field.MissingSamples}, {"clock", field.UntrustedClock}, {"drift", field.OutsideWindow}, {"changed", field.WrongBinding},
	} {
		r, err := Simulate(op, b, 50000, tc.scenario)
		if err != nil || r.Reason != tc.reason {
			t.Fatalf("%s: %+v %v", tc.scenario, r, err)
		}
		if tc.reason == "" && (r.State != field.Captured || r.Last.Value != 50000 || r.First.Sequence < 2) {
			t.Fatal("bad capture", r)
		}
		if tc.reason != "" && r.State != field.Review {
			t.Fatalf("automatic %s", tc.scenario)
		}
	}
	if _, err := Simulate(op, b, 50000, "typo"); err == nil {
		t.Fatal("bad scenario")
	}
}

func TestIndependentDriver(t *testing.T) {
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
		line, err := bufio.NewReader(conn).ReadString('\n')
		if err != nil || line != "meridian/1 measure.mass/1 g A one\n" {
			return
		}
		for i := 1; i < 8; i++ {
			if _, err := fmt.Fprintf(conn, "%d,%d,50000,g\n", i, time.Now().UnixMicro()); err != nil {
				return
			}
			time.Sleep(12 * time.Millisecond)
		}
	}()
	op, b := measurement(time.Now().UnixMicro())
	r, err := (Reader{Protocol: "driver/1", Endpoint: "tcp://" + l.Addr().String()}).Capture(op, b)
	if err != nil || r.State != field.Captured || r.Last.Value != 50000 {
		t.Fatal(r, err)
	}
}

func TestIndependentDriverDynamicHoldReset(t *testing.T) {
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
		line, err := bufio.NewReader(conn).ReadString('\n')
		if err != nil || line != "meridian/1 measure.mass/1 g A one\n" {
			return
		}
		for i := 1; i <= 5; i++ {
			if _, err := fmt.Fprintf(conn, "%d,%d,50000,g,dynamic\n", i, time.Now().UnixMicro()); err != nil {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		for i := 6; i <= 10; i++ {
			if _, err := fmt.Fprintf(conn, "%d,%d,50000,g,stable\n", i, time.Now().UnixMicro()); err != nil {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
	}()
	op, b := measurement(time.Now().UnixMicro())
	r, err := (Reader{Protocol: "driver/1", Endpoint: "tcp://" + l.Addr().String()}).Capture(op, b)
	if err != nil || r.State != field.Captured || r.First.Sequence != 6 || r.Last.Value != 50000 {
		t.Fatalf("expected stable segment starting at seq 6, got %+v (%v)", r, err)
	}
}
