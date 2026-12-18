package main

import (
	"bufio"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"platformfield/device"
)

func TestLocalDenialCannotWaitForUnlock(t *testing.T) {
	mode := filepath.Join(t.TempDir(), "permit")
	if err := os.WriteFile(mode, []byte("locked"), 0600); err != nil {
		t.Fatal(err)
	}
	requests := make(chan string, 2)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var q struct{ Scan, Reason string }
		if err := json.NewDecoder(r.Body).Decode(&q); err != nil {
			t.Error(err)
		}
		requests <- q.Scan + " " + q.Reason
		io.WriteString(w, "{}")
	}))
	defer server.Close()
	h := Host{URL: server.URL, Tenant: "T", Token: "test"}
	input := bufio.NewReader(io.MultiReader(strings.NewReader("A\nB\n"), unlockOnEOF{mode}))
	if err := h.execute(input, device.Actuator{Interlock: mode}); err != nil {
		t.Fatal(err)
	}
	if len(requests) != 2 || <-requests != "A locked" || <-requests != "B locked" {
		t.Fatal("buffered scan escaped maintenance lock")
	}
}

type unlockOnEOF struct{ path string }

func (u unlockOnEOF) Read([]byte) (int, error) {
	if err := os.WriteFile(u.path, []byte("ready"), 0600); err != nil {
		return 0, err
	}
	return 0, io.EOF
}

func TestExecuteLeavesMeasurementQueueAlone(t *testing.T) {
	home := t.TempDir()
	h, _ := newCapture()
	h.Token = "test"
	h.Source = "lamp"
	h.Capability = "signal.pulse/1"
	if err := publish(home, "link.json", h); err != nil {
		t.Fatal(err)
	}
	pending := filepath.Join(home, "pending")
	if err := os.Mkdir(pending, 0700); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(pending, ".writing-unfinished")
	if err := os.WriteFile(file, []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := run([]string{"execute", "-home", home, "-endpoint", "tcp://127.0.0.1:1", "-protocol", "zpl", "-interlock", "mode"}); err == nil {
		t.Fatal("wrong controller capability")
	}
	if _, err := os.Stat(file); err != nil {
		t.Fatal("actuator touched unfinished measurement", err)
	}
}

func TestExecuteValidatesBeforePairing(t *testing.T) {
	home := t.TempDir()
	err := run([]string{"execute", "-home", home, "-host", "https://example.test", "-tenant", "plant", "-endpoint", "tcp://127.0.0.1:1", "-scanner", "not-a-scanner"})
	if err == nil || !strings.Contains(err.Error(), "-interlock") {
		t.Fatal("opened scanner before validating controller settings", err)
	}
}
