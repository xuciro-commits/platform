package main

import (
	"bytes"
	"context"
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
	Origin    string `json:"origin,omitempty"`
	Authority string `json:"authority,omitempty"`
	Version   string `json:"version,omitempty"`
	Family    int    `json:"family,omitempty"`
	Tenant    string `json:"tenant"`
	Principal string `json:"principal"`
	Type      string `json:"type"`
	Action    string `json:"action"`
	Revision  int64  `json:"revision"`
	Scan      string `json:"scan"`
	ScanField string `json:"scanField"`
}

type pending struct {
	Target Target       `json:"target"`
	Result field.Result `json:"result"`
}

func (p pending) key() string {
	t := p.Target
	id, _ := json.Marshal([]string{t.Tenant, t.Type, p.Result.Operation.ID, t.Action, strconv.FormatInt(t.Revision, 10)})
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
		name = "review-" + name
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
	URL    string
	Tenant string
	Token  string
}

type refusal string

func (r refusal) Error() string { return string(r) }

var client = &http.Client{Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

func (h Host) request(path string, body []byte, version string, dst any) error {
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
		req.Header.Set("Platform-Schema-Version", version)
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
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
	if h.Token == "" || h.Tenant == "" {
		return errors.New("missing token or tenant")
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
	catalog, err := h.catalog()
	if err != nil {
		return err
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
		if t.Tenant != h.Tenant || t.Principal != catalog.PrincipalID || t.Origin != "" && t.Origin != h.URL || p.key()+".json" != file.Name() || r.State != field.Captured {
			return fmt.Errorf("pending identity or state mismatch: %s", file.Name())
		}
		change, err := h.deliver(p, catalog)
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

func (h Host) deliver(p pending, c catalog) (string, error) {
	t, r := p.Target, p.Result
	schema := t.Type + "." + t.Action
	authority, version, family, err := c.resolve(t)
	if err != nil {
		return "", err
	}
	if t.Origin != "" && (t.Authority != authority || t.Version != version || t.Family != family) {
		return "", refusal("action_changed")
	}
	proof, err := json.Marshal(r)
	if err != nil {
		return "", err
	}
	fields := map[string]any{
		"source": r.Binding.Source, "station": r.Operation.Slot.Station,
		"binding":                fmt.Sprintf("%d:%s", r.Binding.ID, r.Binding.Generation),
		"capturedat":             time.UnixMicro(r.Last.AtUS).UTC().Format(time.RFC3339Nano),
		"proof":                  string(proof),
		t.ScanField:              t.Scan,
		r.Operation.Slot.Purpose: map[string]string{"amount": strconv.FormatInt(r.Last.Value, 10), "unit": r.Binding.Unit},
	}
	if len(fields) != 7 {
		return "", refusal("invalid_fields")
	}
	payload, err := json.Marshal(fields)
	if err != nil {
		return "", err
	}
	body, err := json.Marshal(map[string]any{
		"tenantId": t.Tenant, "principalId": t.Principal, "authority": authority,
		"target":           map[string]string{"type": t.Type, "id": r.Operation.ID},
		"schema":           map[string]any{"name": schema, "version": family},
		"expectedRevision": t.Revision, "idempotencyKey": p.key(), "payload": payload,
	})
	if err != nil {
		return "", err
	}
	var answer struct {
		Record struct{ ChangeID string }
		Error  *struct{ Code string }
	}

	if err = h.request("/v1/submissions", body, version, &answer); err != nil {
		return "", err
	}
	if answer.Error != nil {
		return "", fmt.Errorf("no receipt: %s", answer.Error.Code)
	}
	if answer.Record.ChangeID == "" {
		return "", errors.New("no acceptance receipt")
	}
	return answer.Record.ChangeID, nil
}

// Watch schedules delivery only. Never acquire a device or replay an action
// against a new revision when connectivity returns.
func (h Host) watch(ctx context.Context, dir string, interval time.Duration) error {
	if err := h.validate(); err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	var previous string
	delay := interval
	for ctx.Err() == nil {
		err := h.sync(dir)
		if err != nil {
			if err.Error() != previous {
				fmt.Fprintln(os.Stderr, "sync:", err)
				previous = err.Error()
			}
			delay = min(delay*2, time.Minute)
		} else {
			if previous != "" {
				fmt.Fprintln(os.Stderr, "sync: pending delivery resumed")
			}
			previous = ""
			delay = interval
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(delay):
		}
	}
	return nil
}
