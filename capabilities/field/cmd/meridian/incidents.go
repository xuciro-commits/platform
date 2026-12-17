package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// A single marker spans every failed reconnect until the first fresh frame.
// Keep both timestamps and the original work ID across loss of the network.
func (h *Host) report(dir string, files []os.DirEntry) error {
	// Resolve finished outages in chronological order before opening a new one.
	for _, file := range files {
		if strings.HasPrefix(file.Name(), "restored-") {
			if err := h.reportFile(dir, file.Name()); err != nil {
				return err
			}
		}
	}
	for _, file := range files {
		name := file.Name()
		if name != "disconnected" && !strings.HasPrefix(name, "review-") {
			continue
		}
		if err := h.reportFile(dir, name); err != nil {
			if _, refused := err.(refusal); !refused {
				return err
			}
			if err = os.Rename(filepath.Join(dir, name), filepath.Join(dir, "damaged-"+name)); err != nil {
				return err
			}
		}
	}
	return nil
}

func (h *Host) reportFile(dir, name string) error {
	link := name == "disconnected" || strings.HasPrefix(name, "restored-")
	path := filepath.Join(dir, name)
	raw, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	var at int64
	var job string
	reason := "disconnected"
	if link {
		if err = json.Unmarshal(raw, &at); err != nil {
			return err
		}
	} else {
		var p pending
		if json.Unmarshal(raw, &p) != nil || !h.owns(p) {
			if err = os.Rename(path, filepath.Join(dir, "damaged-"+name)); err != nil {
				return err
			}
			return nil
		}
		at, job = p.Result.Operation.FromUS, p.Result.Operation.ID
		reason = string(p.Result.Reason)
		if reason == "" {
			reason = "rejected"
		}
		if p.Result.State == "collecting" {
			reason = "interrupted"
		}
	}
	if name == "disconnected" && h.reportedAt == at {
		return nil
	}
	var reply struct{ Incident string }
	if err = h.channel(map[string]any{"kind": "incident", "captured": at, "job": job, "reason": reason}, &reply); err != nil {
		return err
	}
	if reply.Incident == "" {
		return errors.New("incident receipt missing")
	}
	if name == "disconnected" {
		h.reportedAt = at
		return nil
	}
	if link {
		var restored struct{ Change string }
		if err = h.channel(map[string]any{"kind": "restored", "captured": at}, &restored); err != nil {
			return err
		}
		if restored.Change == "" {
			return errors.New("missing restoration receipt")
		}
		if err = os.Remove(path); err != nil {
			return err
		}
	} else {
		archive := filepath.Join(filepath.Dir(dir), "reviewed")
		if err = os.MkdirAll(archive, 0700); err != nil {
			return err
		}
		if err = os.Rename(path, filepath.Join(archive, fmt.Sprintf("%d-%s", at, name))); err != nil {
			return err
		}
		if err = syncDir(archive); err != nil {
			return err
		}
	}
	return syncDir(dir)
}
