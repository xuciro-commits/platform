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
