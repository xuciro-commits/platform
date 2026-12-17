package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"platformfield"
)

const maxEntries = 4096

func syncDir(dir string) error {
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}

// Publish an immutable record only after syncing its contents. The link
// refuses to replace an older unacknowledged result for the same job.
func publish(dir, name string, v any) error {
	f, err := os.CreateTemp(dir, ".writing-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	err = json.NewEncoder(f).Encode(v)
	if err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	if err = os.Link(f.Name(), filepath.Join(dir, name)); err != nil {
		return err
	}
	return syncDir(dir)
}

func (p pending) start(dir string) error {
	files, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	if len(files) >= maxEntries {
		return errors.New("pending directory full; resume after reconciliation")
	}
	key := p.key() + ".json"
	if _, err = os.Stat(filepath.Join(dir, key)); !os.IsNotExist(err) {
		if err == nil {
			return os.ErrExist
		}
		return err
	}
	return publish(dir, "active-"+key, p)
}

func (p pending) reviewFile() string {
	return fmt.Sprintf("review-%d-%s.json", p.Result.Operation.FromUS, p.key())
}

func save(dir string, t Target, r field.Result) error {
	p := pending{t, r}
	name := p.key() + ".json"
	if r.State == field.Review {
		name = p.reviewFile()
	} else if r.State != field.Captured {
		return errors.New("cannot persist an incomplete capture")
	}
	if err := publish(dir, name, p); err != nil {
		return err
	}
	marker := filepath.Join(dir, "active-"+p.key()+".json")
	if err := os.Remove(marker); err != nil && !os.IsNotExist(err) {
		return err
	}
	return syncDir(dir)
}

// Run before either the scanner or the uploader starts. An interrupted
// observation requires another physical check, never a synthetic reading.
func (h Host) recover(dir string) error {
	files, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, file := range files {
		name := file.Name()
		if !strings.HasPrefix(name, ".writing-") {
			continue
		}
		path := filepath.Join(dir, name)
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		var p pending
		if json.Unmarshal(raw, &p) != nil || !h.owns(p) || (p.Result.State != field.Captured && p.Result.State != field.Review) {
			if err = os.Rename(path, filepath.Join(dir, "partial-"+name)); err != nil {
				return err
			}
			continue
		}
		if err = save(dir, p.Target, p.Result); err != nil && !errors.Is(err, os.ErrExist) {
			return err
		}
		if err = os.Remove(path); err != nil {
			return err
		}
	}
	for _, file := range files {
		name := file.Name()
		key, ok := strings.CutPrefix(name, "active-")
		if !ok {
			continue
		}
		path := filepath.Join(dir, name)
		raw, readErr := os.ReadFile(path)
		if os.IsNotExist(readErr) {
			continue
		}
		if readErr != nil {
			return readErr
		}
		var p pending
		if json.Unmarshal(raw, &p) != nil || !h.owns(p) || p.key()+".json" != key {
			if err := os.Rename(path, filepath.Join(dir, "damaged-"+name)); err != nil {
				return err
			}
			continue
		}
		if _, err = os.Stat(filepath.Join(dir, key)); os.IsNotExist(err) {
			err = os.Link(path, filepath.Join(dir, p.reviewFile()))
			if err != nil && !os.IsExist(err) {
				return err
			}
			if err = syncDir(dir); err != nil {
				return err
			}
		} else if err != nil {
			return err
		}
		err = os.Remove(path)
		if err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	return syncDir(dir)
}

func (h Host) owns(p pending) bool {
	return p.Target.Tenant == h.Tenant && p.Target.Origin == h.URL && p.Result.Binding.Generation == h.Binding && p.Result.Operation.ID != "" && p.Result.Operation.Need.Contract == "measure.mass/1"
}
