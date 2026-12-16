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
	"strconv"
	"strings"
	"time"

	"platformfield"
)

const maxEntries = 4096

type Target struct {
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
		return fmt.Errorf("%s: HTTP %d", path, resp.StatusCode)
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 16<<20)).Decode(dst)
}

func (h Host) sync(dir string) error {
	u, err := url.Parse(h.URL)
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Path != "" || !(u.Scheme == "https" || u.Scheme == "http" && net.ParseIP(u.Hostname()).IsLoopback()) {
		return errors.New("host must be an HTTPS origin or loopback HTTP")
	}
	if h.Token == "" || h.Tenant == "" {
		return errors.New("missing token or tenant")
	}
	files, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	var identity struct{ TenantID, PrincipalID string }
	if err = h.request("/v1/me", nil, "", &identity); err != nil {
		return err
	}
	if identity.TenantID != h.Tenant || identity.PrincipalID == "" {
		return errors.New("unexpected host identity")
	}
	var actions []struct {
		Schema, Target string
		SchemaVersion  struct {
			Family  int
			Version string
		}
	}
	if err = h.request("/v1/actions", nil, "", &actions); err != nil {
		return err
	}
	var declarations []struct{ DataClass, AuthorityID string }
	if err = h.request("/v1/declarations", nil, "", &declarations); err != nil {
		return err
	}
	for _, file := range files {
		if !strings.HasPrefix(file.Name(), "field-") || !strings.HasSuffix(file.Name(), ".json") {
			continue
		}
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
		if t.Tenant != identity.TenantID || t.Principal != identity.PrincipalID || p.key()+".json" != file.Name() || r.State != field.Captured {
			return fmt.Errorf("pending identity or state mismatch: %s", file.Name())
		}
		schema := t.Type + "." + t.Action
		authority, version, family := "", "", 0
		for _, a := range actions {
			if a.Schema == schema && a.Target == t.Type {
				version, family = a.SchemaVersion.Version, a.SchemaVersion.Family
				break
			}
		}
		for _, d := range declarations {
			if d.DataClass == t.Type {
				authority = d.AuthorityID
				break
			}
		}
		if authority == "" || version == "" || family <= 0 {
			return fmt.Errorf("missing authorized action %s", schema)
		}
		proof, err := json.Marshal(r)
		if err != nil {
			return err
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
			return errors.New("measurement field collision")
		}
		payload, err := json.Marshal(fields)
		if err != nil {
			return err
		}
		body, err := json.Marshal(map[string]any{
			"tenantId": t.Tenant, "principalId": t.Principal, "authority": authority,
			"target":           map[string]string{"type": t.Type, "id": r.Operation.ID},
			"schema":           map[string]any{"name": schema, "version": family},
			"expectedRevision": t.Revision, "idempotencyKey": p.key(), "payload": payload,
		})
		if err != nil {
			return err
		}
		var answer struct {
			Record struct{ ChangeID string }
			Error  *struct{ Code string }
		}
		if err = h.request("/v1/submissions", body, version, &answer); err != nil {
			return fmt.Errorf("%s: %w", file.Name(), err)
		}
		if answer.Error != nil {
			return fmt.Errorf("%s refused: %s", file.Name(), answer.Error.Code)
		}
		if answer.Record.ChangeID == "" {
			return errors.New("no acceptance receipt")
		}
		if err = os.Remove(path); err != nil {
			return err
		}
		fmt.Println(p.key(), answer.Record.ChangeID)
	}
	return nil
}
