package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"platformfield"
)

func TestDelivery(t *testing.T) {
	dir := t.TempDir()
	var sent []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.URL.Path != "/v1/field/channel" || req.Header.Get("Platform-Tenant") != "acme" || req.Header.Get("Authorization") != "Bearer restricted" {
			t.Error("unexpected channel")
		}
		body, _ := io.ReadAll(req.Body)
		var q struct{ Kind, Job, Value string }
		if json.Unmarshal(body, &q) != nil {
			t.Error("bad payload")
		}
		if q.Kind == "poll" {
			io.WriteString(w, `{"binding":"B","station":"Z","source":"A","from":1,"jobs":[{"id":"1","scan":"P"},{"id":"2","scan":"P"},{"id":"3","scan":"Q"}]}`)
			return
		}
		if q.Kind != "measure.mass/1" || q.Value != "9007199254740993" || strings.Contains(string(body), "revision") {
			t.Error("invalid contract", string(body))
		}
		if q.Job == "wrong" {
			w.WriteHeader(409)
			io.WriteString(w, `{"error":{"code":"ERROR_CODE_CONFLICT"}}`)
			return
		}
		sent = append(sent, string(body))
		switch len(sent) {
		case 1:
			w.WriteHeader(503)
		case 2:
			io.WriteString(w, "{}")
		default:
			io.WriteString(w, `{"change":"accepted"}`)
		}
	}))
	defer server.Close()
	h := Host{URL: server.URL, Tenant: "acme", Token: "restricted", Binding: "B"}
	a, err := h.poll()
	if err != nil || a.byScan["P"] != "" || a.byScan["Q"] != "3" {
		t.Fatal("ambiguous or missing job", a, err)
	}
	target := Target{Tenant: h.Tenant, Origin: h.URL, Scan: "Q"}
	r := field.Result{Operation: field.Operation{ID: "3", Need: field.Requirement{Contract: "measure.mass/1"}}, Binding: field.Binding{Generation: "B"}, State: field.Captured, Last: field.Sample{Value: 9007199254740993}}
	if err := save(dir, target, r); err != nil {
		t.Fatal(err)
	}
	if err := save(dir, target, r); !errors.Is(err, os.ErrExist) {
		t.Fatal("duplicate replaced", err)
	}
	h.Binding = "C"
	if h.sync(dir) == nil {
		t.Fatal("wrong assignment")
	}
	h.Binding = "B"
	if h.sync(dir) == nil || h.sync(dir) == nil {
		t.Fatal("missing receipt")
	}
	if err := h.sync(dir); err != nil || len(sent) != 3 || sent[0] != sent[1] || sent[1] != sent[2] {
		t.Fatal("retry", sent, err)
	}
	r.Operation.ID = "wrong"
	if err := save(dir, target, r); err != nil {
		t.Fatal(err)
	}
	if h.sync(dir) == nil {
		t.Fatal("business refusal")
	}
	r.State = field.Review
	for range 2 {
		r.Operation.FromUS++
		if err := save(dir, target, r); err != nil {
			t.Fatal(err)
		}
	}
	if err := h.sync(dir); err != nil {
		t.Fatal(err)
	}
	files, err := os.ReadDir(dir)
	if err != nil || len(files) != 3 {
		t.Fatal("missing reviews", files, err)
	}
	for _, f := range files {
		if !strings.HasPrefix(f.Name(), "review-") {
			t.Fatal(f.Name())
		}
	}
}

func TestRecoveryReceiptAndRepeatedOutage(t *testing.T) {
	var calls []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var q struct {
			Kind     string
			Captured int
		}
		if err := json.NewDecoder(r.Body).Decode(&q); err != nil {
			t.Error(err)
		}
		calls = append(calls, fmt.Sprintf("%s-%d", q.Kind, q.Captured))
		if len(calls) == 2 {
			io.WriteString(w, "{}")
			return
		}
		io.WriteString(w, `{"incident":"link","change":"ok"}`)
	}))
	defer server.Close()
	dir := t.TempDir()
	h := Host{URL: server.URL, Tenant: "plant", Binding: "b", Incidents: true}
	for name, at := range map[string]int{"restored-120": 100, "disconnected": 200} {
		if err := publish(dir, name, at); err != nil {
			t.Fatal(err)
		}
	}
	if h.sync(dir) == nil {
		t.Fatal("empty receipt cleared link failure")
	}
	for range 2 {
		if err := h.sync(dir); err != nil {
			t.Fatal(err)
		}
	}
	if got := strings.Join(calls, ","); got != "incident-100,restored-100,incident-100,restored-100,incident-200" {
		t.Fatal(got)
	}
}

func TestBadEntryDoesNotBlockLaterMeasurement(t *testing.T) {
	h, p := newCapture()
	p.Result.State = field.Captured
	dir := t.TempDir()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"change":"ok"}`)
	}))
	defer server.Close()
	h.URL = server.URL
	p.Target.Origin = server.URL
	if err := os.WriteFile(filepath.Join(dir, "field-000.json"), []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := save(dir, p.Target, p.Result); err != nil {
		t.Fatal(err)
	}
	if err := h.sync(dir); err == nil {
		t.Fatal("no review requested")
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 || entries[0].Name() != "damaged-field-000.json" {
		t.Fatal(entries, err)
	}
}
