package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"platformfield"
)

func TestPending(t *testing.T) {
	dir := t.TempDir()
	target := Target{Tenant: "acme", Principal: "meter", Type: "test.reading", Action: "weigh", Revision: 3, Scan: "P-1", ScanField: "pallet"}
	r := field.Result{Operation: field.Operation{ID: "V1", Slot: field.Slot{Station: "Z", Purpose: "net"}}, Binding: field.Binding{ID: 7, Source: "A", Unit: "g"}, State: field.Captured, Last: field.Sample{Value: 9007199254740993, AtUS: 1800000000000000}}
	if err := save(dir, target, r); err != nil {
		t.Fatal(err)
	}
	r.Last.Value++
	if err := save(dir, target, r); err == nil {
		t.Fatal("pending file overwritten")
	}
	var sent []string
	host := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.Header.Get("Authorization") != "Bearer test" || req.Header.Get("Platform-Tenant") != "acme" {
			t.Error("identity")
		}
		switch req.URL.Path {
		case "/v1/me":
			io.WriteString(w, `{"tenantId":"acme","principalId":"meter"}`)
		case "/v1/actions":
			io.WriteString(w, `[{"schema":"test.reading.weigh","target":"test.reading","schemaVersion":{"family":1,"version":"v1"}}]`)
		case "/v1/declarations":
			io.WriteString(w, `[{"dataClass":"test.reading","authorityId":"build"}]`)
		case "/v1/submissions":
			body, _ := io.ReadAll(req.Body)
			sent = append(sent, string(body))
			var msg struct {
				Payload          []byte
				ExpectedRevision int
				IdempotencyKey   string
			}
			if json.Unmarshal(body, &msg) != nil || msg.ExpectedRevision != 3 || msg.IdempotencyKey == "" {
				t.Error("submission")
			}
			var p struct{ Net struct{ Amount string } }
			if json.Unmarshal(msg.Payload, &p) != nil || p.Net.Amount != "9007199254740993" {
				t.Error("precision")
			}
			if len(sent) == 1 {
				http.Error(w, "uncertain", 503)
				return
			}
			io.WriteString(w, `{"record":{"changeId":"accepted"}}`)
		default:
			t.Error("unexpected request")
		}
	}))
	defer host.Close()
	h := Host{URL: host.URL, Tenant: "acme", Token: "test"}
	if err := h.sync(dir); err == nil {
		t.Fatal("lost receipt")
	}
	if err := h.sync(dir); err != nil {
		t.Fatal(err)
	}
	if len(sent) != 2 || sent[0] != sent[1] {
		t.Fatal("retry was not identical")
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 0 {
		t.Fatal("accepted item not cleared")
	}
}

func TestManualReviewStaysLocal(t *testing.T) {
	dir := t.TempDir()
	target := Target{Tenant: "acme", Principal: "meter", Type: "test.reading", Action: "weigh", Revision: 1}
	r := field.Result{State: field.Review, Reason: field.MissingSamples}
	if err := save(dir, target, r); err != nil {
		t.Fatal(err)
	}
	files, err := os.ReadDir(dir)
	if err != nil || len(files) != 1 || !strings.HasPrefix(files[0].Name(), "review-") {
		t.Fatal(files, err)
	}
}

func TestSyncSeparatesRefusalAndRetriesOnlyUnknown(t *testing.T) {
	dir := t.TempDir()
	target := Target{Tenant: "acme", Principal: "meter", Type: "test.reading", Action: "weigh", Revision: 3, Scan: "P", ScanField: "pallet"}
	r := field.Result{Operation: field.Operation{Slot: field.Slot{Station: "Z", Purpose: "net"}}, Binding: field.Binding{ID: 7, Source: "A", Unit: "g"}, State: field.Captured}
	for _, id := range []string{"a", "b"} {
		r.Operation.ID = id
		if err := save(dir, target, r); err != nil {
			t.Fatal(err)
		}
	}
	var refused string
	var calls []string
	host := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		switch req.URL.Path {
		case "/v1/me":
			io.WriteString(w, `{"tenantId":"acme","principalId":"meter"}`)
		case "/v1/actions":
			io.WriteString(w, `[{"schema":"test.reading.weigh","target":"test.reading","schemaVersion":{"family":1,"version":"v1"}}]`)
		case "/v1/declarations":
			io.WriteString(w, `[{"dataClass":"test.reading","authorityId":"build"}]`)
		case "/v1/submissions":
			var m struct{ IdempotencyKey string }
			if err := json.NewDecoder(req.Body).Decode(&m); err != nil {
				t.Error(err)
				return
			}
			calls = append(calls, m.IdempotencyKey)
			switch len(calls) {
			case 1:
				refused = m.IdempotencyKey
				w.WriteHeader(http.StatusConflict)
				io.WriteString(w, `{"error":{"code":"ERROR_CODE_CONFLICT","reasonCode":"stale_revision"}}`)
			case 2:
				w.WriteHeader(http.StatusServiceUnavailable)
				io.WriteString(w, `{"error":{"code":"ERROR_CODE_CONFLICT"}}`)
			default:
				io.WriteString(w, `{"record":{"changeId":"x"}}`)
			}
		default:
			t.Error("unexpected request")
		}
	}))
	defer host.Close()
	h := Host{URL: host.URL, Tenant: "acme", Token: "test"}
	if err := h.sync(dir); err == nil {
		t.Fatal("offline receipt acknowledged")
	}
	if len(calls) != 2 {
		t.Fatalf("one rejected item blocked the queue: %v", calls)
	}
	if err := h.sync(dir); err != nil {
		t.Fatal(err)
	}
	if len(calls) != 3 || calls[2] != calls[1] {
		t.Fatal(calls)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 || !strings.HasPrefix(entries[0].Name(), "review-") || !strings.Contains(entries[0].Name(), refused) {
		t.Fatal(entries)
	}
}

func TestWatchRecoversAfterOutage(t *testing.T) {
	dir := t.TempDir()
	var attempts atomic.Int32
	var up atomic.Bool
	host := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		switch req.URL.Path {
		case "/v1/me":
			if !up.Load() {
				w.WriteHeader(503)
				up.Store(true)
				return
			}
			io.WriteString(w, `{"tenantId":"acme","principalId":"meter"}`)
		case "/v1/actions":
			io.WriteString(w, `[{"schema":"test.reading.weigh","target":"test.reading","schemaVersion":{"family":1,"version":"v2"}}]`)
		case "/v1/declarations":
			io.WriteString(w, `[{"dataClass":"test.reading","authorityId":"build"}]`)
		case "/v1/submissions":
			attempts.Add(1)
			io.WriteString(w, `{"record":{"changeId":"receipt"}}`)
		default:
			t.Error("unexpected request")
		}
	}))
	defer host.Close()
	target := Target{Tenant: "acme", Principal: "meter", Type: "test.reading", Action: "weigh", Revision: 3, Scan: "P", ScanField: "pallet", Origin: host.URL, Authority: "build", Version: "v1", Family: 1}
	r := field.Result{Operation: field.Operation{ID: "V1", Slot: field.Slot{Station: "Z", Purpose: "net"}}, Binding: field.Binding{ID: 7, Source: "A", Unit: "g"}, State: field.Captured}
	if err := save(dir, target, r); err != nil {
		t.Fatal(err)
	}
	target.Version = "v2"
	r.Operation.ID = "V2"
	if err := save(dir, target, r); err != nil {
		t.Fatal(err)
	}
	h := Host{URL: host.URL, Tenant: "acme", Token: "test"}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- h.watch(ctx, dir, 5*time.Millisecond) }()
	for ctx.Err() == nil {
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		if len(entries) == 1 && strings.HasPrefix(entries[0].Name(), "review-") {
			cancel()
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if ctx.Err() != context.Canceled || attempts.Load() != 1 {
		t.Fatalf("stale schema blocked recovery or was redelivered: %d", attempts.Load())
	}
}
