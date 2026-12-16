package main

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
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
