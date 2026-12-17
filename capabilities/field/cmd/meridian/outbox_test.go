package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"platformfield"
)

func newCapture() (Host, pending) {
	h := Host{URL: "https://example.test", Tenant: "factory", Binding: "WP"}
	return h, pending{Target: Target{Tenant: h.Tenant, Origin: h.URL, Scan: "P"}, Result: field.Result{
		Binding: field.Binding{Generation: h.Binding}, Operation: field.Operation{ID: "A", FromUS: 100, Need: field.Requirement{Contract: "measure.mass/1"}}, State: field.Collecting,
	}}
}

func TestInterruptedOutbox(t *testing.T) {
	for _, cut := range []string{"scan", "partial", "written", "linked", "complete"} {
		t.Run(cut, func(t *testing.T) {
			dir := t.TempDir()
			h, p := newCapture()
			if err := p.start(dir); err != nil {
				t.Fatal(err)
			}
			p.Result.State = field.Captured
			p.Result.Last = field.Sample{Value: 9007199254740993, AtUS: 500100, Sequence: 9}
			p.Result.First = field.Sample{Value: p.Result.Last.Value, AtUS: 100, Sequence: 1}
			key := p.key() + ".json"
			if cut == "partial" || cut == "written" || cut == "linked" {
				data, _ := json.Marshal(p)
				if cut == "partial" {
					data = data[:len(data)/2]
				}
				if err := os.WriteFile(filepath.Join(dir, ".writing-cut"), data, 0600); err != nil {
					t.Fatal(err)
				}
				if cut == "linked" {
					if err := os.Link(filepath.Join(dir, ".writing-cut"), filepath.Join(dir, key)); err != nil {
						t.Fatal(err)
					}
				}
			}
			if cut == "complete" {
				if err := save(dir, p.Target, p.Result); err != nil {
					t.Fatal(err)
				}
			}
			for range 2 {
				if err := h.recover(dir); err != nil {
					t.Fatal(err)
				}
			}
			if cut == "scan" || cut == "partial" {
				if _, err := os.Stat(filepath.Join(dir, key)); !os.IsNotExist(err) {
					t.Fatal("fabricated measurement")
				}
				key = p.reviewFile()
			}
			raw, err := os.ReadFile(filepath.Join(dir, key))
			if err != nil {
				t.Fatal(err)
			}
			var got pending
			if json.Unmarshal(raw, &got) != nil || got.key() != p.key() {
				t.Fatal("job changed")
			}
			if got.Result.State == field.Captured && got.Result.Last != p.Result.Last {
				t.Fatal("result changed")
			}
			if _, err = os.Stat(filepath.Join(dir, "active-"+p.key()+".json")); !os.IsNotExist(err) {
				t.Fatal("stale marker")
			}
		})
	}
}

// Only the disposable, bounded tmpfs started by make field-pressure is filled.
func TestFullSpool(t *testing.T) {
	if os.Getenv("MERIDIAN_TMPFS") != "1" || os.TempDir() != "/spool" {
		t.Skip("requires isolated tmpfs")
	}
	dir := t.TempDir()
	_, p := newCapture()
	if err := p.start(dir); err != nil {
		t.Fatal(err)
	}
	p.Result.State = field.Captured
	ballast := filepath.Join(dir, "ballast")
	if err := os.WriteFile(ballast, make([]byte, 2<<20), 0600); !errors.Is(err, syscall.ENOSPC) {
		t.Fatalf("expected ENOSPC, got %v", err)
	}
	if err := save(dir, p.Target, p.Result); !errors.Is(err, syscall.ENOSPC) {
		t.Fatal("disk full was not surfaced", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "active-"+p.key()+".json")); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- commitResult(ctx, dir, p.Target, p.Result) }()
	select {
	case err := <-done:
		t.Fatal("finished before storage recovered", err)
	case <-time.After(100 * time.Millisecond):
	}
	if err := os.Remove(ballast); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) != 1 || files[0].Name() != p.key()+".json" {
		t.Fatal("missing or duplicated result", files, err)
	}
}

func TestReviewSurvivesCutBeforeMarkerCleanup(t *testing.T) {
	dir := t.TempDir()
	h, p := newCapture()
	if err := p.start(dir); err != nil {
		t.Fatal(err)
	}
	p.Result.State = field.Review
	p.Result.Reason = field.MissingSamples
	if err := publish(dir, p.reviewFile(), p); err != nil {
		t.Fatal(err)
	}
	if err := h.recover(dir); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, p.reviewFile()))
	var got pending
	if err != nil || json.Unmarshal(raw, &got) != nil || got.Result.Reason != field.MissingSamples {
		t.Fatal("lost review evidence", err)
	}
	p.Result.State = field.Collecting
	for range 2 {
		p.Result.Operation.FromUS++
		if err := p.start(dir); err != nil {
			t.Fatal(err)
		}
		if err := h.sync(dir); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(filepath.Join(dir, "active-"+p.key()+".json")); err != nil {
			t.Fatal("sync disturbed active scan", err)
		}
		if err := h.recover(dir); err != nil {
			t.Fatal(err)
		}
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) != 3 {
		t.Fatal("overwritten incident", files, err)
	}
}
