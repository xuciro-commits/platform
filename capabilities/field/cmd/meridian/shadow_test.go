package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestShadowEnvironmentIsolationAndReconciliation(t *testing.T) {
	// 1. Refuse production credentials or paired home directories.
	paired := t.TempDir()
	if err := os.WriteFile(filepath.Join(paired, "link.json"), []byte(`{}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := run([]string{"shadow", "-home", paired, "-station", "Z-DOCK-02", "-source", "B2/scale", "-model", "Combics", "-firmware", "2.4.1", "-operator", "user-1", "-endpoint", "tcp://127.0.0.1:1"}); err == nil || !strings.Contains(err.Error(), "forbids paired") {
		t.Fatal("shadow allowed paired home:", err)
	}
	if err := run([]string{"shadow", "-host", "https://host.example", "-station", "Z-DOCK-02", "-source", "B2/scale", "-model", "Combics", "-firmware", "2.4.1", "-operator", "user-1", "-endpoint", "tcp://127.0.0.1:1"}); err == nil || !strings.Contains(err.Error(), "forbids production") {
		t.Fatal("shadow allowed production host:", err)
	}

	// 2. Reconcile matched, variance, rejected, false_positive and missed slips over driver/1.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	weights := []struct {
		grams   int64
		dynamic bool
	}{
		{1000000, false}, // P-MATCH -> matched
		{980000, false},  // P-VAR   -> variance (-20000 g)
		{500000, true},   // P-DRIFT -> dynamic only, outside_window rejected
		{400000, false},  // P-EXTRA -> false_positive
	}
	idx := 0
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			cur := weights[idx]
			idx++
			go func(conn net.Conn) {
				defer conn.Close()
				if _, err := bufio.NewReader(conn).ReadString('\n'); err != nil {
					return
				}
				state := "stable"
				if cur.dynamic {
					state = "dynamic"
				}
				for seq := 1; seq <= 25; seq++ {
					if _, err := fmt.Fprintf(conn, "%d,%d,%d,g,%s\n", seq, time.Now().UnixMicro(), cur.grams, state); err != nil {
						return
					}
					time.Sleep(10 * time.Millisecond)
				}
			}(c)
		}
	}()

	dir := t.TempDir()
	manual := filepath.Join(dir, "manual.jsonl")
	slips := strings.Join([]string{
		`{"scan":"P-MATCH","netG":1000000}`,
		`{"scan":"P-VAR","netG":1000000}`,
		`{"scan":"P-DRIFT","netG":500000}`,
		`{"scan":"P-MISSED","netG":750000}`,
	}, "\n") + "\n"
	if err := os.WriteFile(manual, []byte(slips), 0600); err != nil {
		t.Fatal(err)
	}
	scannerLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer scannerLn.Close()
	go func() {
		c, err := scannerLn.Accept()
		if err != nil {
			return
		}
		_, _ = c.Write([]byte("P-MATCH\nP-VAR\nP-DRIFT\nP-EXTRA\n"))
		c.Close()
	}()
	out := filepath.Join(dir, "report.json")
	if err := run([]string{
		"shadow", "-home", dir,
		"-station", "Z-DOCK-02", "-source", "B2/scale",
		"-model", "Minebea-Combics", "-firmware", "2.4.1", "-operator", "user-1",
		"-protocol", "driver/1", "-endpoint", "tcp://" + ln.Addr().String(),
		"-scanner", "tcp://" + scannerLn.Addr().String(),
		"-hold-ms", "60", "-gap-ms", "200", "-window-ms", "150",
		"-manual", manual, "-out", out,
	}); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	var rep ShadowReport
	if err := json.Unmarshal(raw, &rep); err != nil {
		t.Fatal(err)
	}
	if !rep.Shadow || rep.Simulation || rep.Matched != 1 || rep.Variance != 1 || rep.Rejected != 1 || rep.FalsePositive != 1 || rep.Missed != 1 || rep.MedianHz <= 0 || rep.P50LatencyUS <= 0 {
		t.Fatalf("unexpected shadow report: %+v", rep)
	}
}
