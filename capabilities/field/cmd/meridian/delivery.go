package main

import (
	"bytes"

	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"platformfield"
)

const maxEntries = 4096

type Target struct {
	Tenant string `json:"tenant"`
	Origin string `json:"origin"`
	Scan   string `json:"scan"`
}
type pending struct {
	Target Target       `json:"target"`
	Result field.Result `json:"result"`
}

func (p pending) key() string {
	id, _ := json.Marshal([]string{p.Target.Origin, p.Target.Tenant, p.Result.Binding.Generation, p.Result.Operation.ID})
	return fmt.Sprintf("field-%x", sha256.Sum256(id))
}

// A completed capture becomes visible only after its bytes are durable.
// A second capture with the same operation key must not replace a pending one.
func save(dir string, t Target, r field.Result) error {
	if r.State != field.Captured && r.State != field.Review {
		return errors.New("cannot persist an incomplete capture")
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	if len(entries) >= maxEntries {
		return errors.New("pending directory full; reconcile before accepting more work")
	}
	p := pending{t, r}
	f, err := os.CreateTemp(dir, ".writing-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	err = json.NewEncoder(f).Encode(p)
	if err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	name := p.key() + ".json"
	if r.State == field.Review {
		name = "review-" + filepath.Base(f.Name()) + "-" + name
	}
	if err = os.Link(f.Name(), filepath.Join(dir, name)); err != nil {
		return err
	}
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}

type Host struct {
	URL     string
	Tenant  string
	Token   string
	Binding string
}

type refusal string

func (r refusal) Error() string { return string(r) }

var client = &http.Client{Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

func (h Host) request(path string, body []byte, dst any) error {
	method := "GET"
	if body != nil {
		method = "POST"
	}
	req, err := http.NewRequest(method, h.URL+path, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+h.Token)
	req.Header.Set("Platform-Tenant", h.Tenant)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")

	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode == 401 || resp.StatusCode == 403 {
		return errDenied
	}
	if resp.StatusCode != 200 {
		// Only a typed business refusal resolves delivery. A proxy error, revoked
		// credential or absent receipt must leave the original bytes pending.
		if body != nil && slices.Contains([]int{400, 404, 409, 422}, resp.StatusCode) {
			var answer struct{ Error struct{ Code string } }
			if json.NewDecoder(io.LimitReader(resp.Body, 65536)).Decode(&answer) == nil {
				switch code := answer.Error.Code; code {
				case "ERROR_CODE_CONFLICT", "ERROR_CODE_IDEMPOTENCY_CONFLICT", "ERROR_CODE_INVALID_ARGUMENT", "ERROR_CODE_INVALID_REFERENCE", "ERROR_CODE_UNKNOWN_SCHEMA", "ERROR_CODE_NOT_FOUND", "CONSTRAINT_VIOLATION":
					return refusal(code)
				}
			}
		}
		return fmt.Errorf("%s: HTTP %d", path, resp.StatusCode)
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 16<<20)).Decode(dst)
}

func (h Host) validate() error {
	u, err := url.Parse(h.URL)
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Path != "" || !(u.Scheme == "https" || u.Scheme == "http" && net.ParseIP(u.Hostname()).IsLoopback()) {
		return errors.New("host must be an HTTPS origin or loopback HTTP")
	}
	if h.Tenant == "" {
		return errors.New("missing tenant")
	}
	return nil
}

func (h Host) sync(dir string) error {
	if err := h.validate(); err != nil {
		return err
	}
	files, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	files = slices.DeleteFunc(files, func(f os.DirEntry) bool {
		return !strings.HasPrefix(f.Name(), "field-") || !strings.HasSuffix(f.Name(), ".json")
	})
	if len(files) == 0 {
		return nil
	}
	var refused int
	for _, file := range files {
		path := filepath.Join(dir, file.Name())
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		var p pending
		if err = json.Unmarshal(data, &p); err != nil {
			return err
		}
		t, r := p.Target, p.Result
		if t.Tenant != h.Tenant || r.Binding.Generation != h.Binding || t.Origin != h.URL || p.key()+".json" != file.Name() || r.State != field.Captured {
			return fmt.Errorf("pending identity or state mismatch: %s", file.Name())
		}
		change, err := h.deliver(p)
		if err != nil {
			if code, ok := err.(refusal); ok {
				// Preserve earlier reviews even if a corrected reading used the same job.
				review, err := os.CreateTemp(dir, "review-"+string(code)+"-*-"+file.Name())
				if err != nil {
					return err
				}
				if err = review.Close(); err != nil {
					return err
				}
				if err = os.Rename(path, review.Name()); err != nil {
					return err
				}
				fmt.Fprintln(os.Stderr, "manual review:", filepath.Base(review.Name()))
				refused++
				continue
			}
			return fmt.Errorf("%s: %w", file.Name(), err)
		}
		if err = os.Remove(path); err != nil {
			return err
		}
		fmt.Println(p.key(), change)
	}
	if refused > 0 {
		return fmt.Errorf("%d measurements moved to review", refused)
	}
	return nil
}

var errDenied = errors.New("channel access denied")

type assignment struct {
	Binding, Station, Source string
	From                     int64
	Jobs                     []struct{ ID, Scan string }
	byScan                   map[string]string
}

func (h Host) channel(q any, answer any) error {
	body, err := json.Marshal(q)
	if err != nil {
		return err
	}
	return h.request("/v1/field/channel", body, answer)
}

func (h Host) poll() (assignment, error) {
	var a assignment
	err := h.channel(map[string]string{"kind": "poll"}, &a)
	if err == nil && (a.Binding == "" || a.Station == "" || a.Source == "" || a.From <= 0 || h.Binding != "" && a.Binding != h.Binding) {
		return a, errors.New("invalid assignment")
	}
	a.byScan = make(map[string]string, len(a.Jobs))
	for _, job := range a.Jobs {
		if _, exists := a.byScan[job.Scan]; exists {
			a.byScan[job.Scan] = ""
		} else {
			a.byScan[job.Scan] = job.ID
		}
	}
	return a, err
}

func (h Host) deliver(p pending) (string, error) {
	r := p.Result
	var receipt struct{ Change string }
	err := h.channel(map[string]any{"kind": r.Operation.Need.Contract, "job": r.Operation.ID, "scan": p.Target.Scan, "first": r.First.Sequence, "last": r.Last.Sequence, "started": r.First.AtUS, "captured": r.Last.AtUS, "value": strconv.FormatInt(r.Last.Value, 10)}, &receipt)
	if err == nil && receipt.Change == "" {
		err = errors.New("missing measurement receipt")
	}
	return receipt.Change, err
}
