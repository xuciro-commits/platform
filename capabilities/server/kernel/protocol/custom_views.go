package protocol

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

const (
	MaxPackageCustomViews         = 32
	MaxCustomViewModuleBytes      = 256 << 10
	MaxPackageCustomViewTotalSize = 2 << 20
)

var validCustomViewName = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,63}$`)

var validCustomViewSurfaces = []string{"list", "record", "canvas"}

type PackageCustomView struct {
	Name        string   `json:"name"`
	Title       string   `json:"title,omitempty"`
	Description string   `json:"description,omitempty"`
	Surfaces    []string `json:"surfaces"`
	Object      string   `json:"object,omitempty"`
	Reads       []string `json:"reads,omitempty"`
	Actions     []string `json:"actions,omitempty"`
	Digest      string   `json:"digest"`
	Module      string   `json:"module"`
}

type CustomViewDescriptor struct {
	Package     string   `json:"package"`
	Namespace   string   `json:"namespace"`
	Name        string   `json:"name"`
	Title       string   `json:"title"`
	Description string   `json:"description,omitempty"`
	Surfaces    []string `json:"surfaces"`
	Object      string   `json:"object,omitempty"`
	Reads       []string `json:"reads,omitempty"`
	Actions     []string `json:"actions,omitempty"`
	Digest      string   `json:"digest"`
}

func CustomViewModuleDigest(module string) string {
	sum := sha256.Sum256([]byte(module))
	return "sha256:" + hex.EncodeToString(sum[:])
}

func ValidCustomViewName(name string) bool {
	return validCustomViewName.MatchString(name)
}

func ValidCustomViewSurface(surface string) bool {
	return slices.Contains(validCustomViewSurfaces, surface)
}

func DecodePackageCustomViews(entries []json.RawMessage) ([]PackageCustomView, error) {
	if len(entries) == 0 {
		return nil, nil
	}
	if len(entries) > MaxPackageCustomViews {
		return nil, fmt.Errorf("a package declares at most %d custom views", MaxPackageCustomViews)
	}
	total := 0
	seen := map[string]bool{}
	out := make([]PackageCustomView, 0, len(entries))
	for i, raw := range entries {
		if len(raw) == 0 {
			return nil, fmt.Errorf("custom view %d is empty", i+1)
		}
		total += len(raw)
		if total > MaxPackageCustomViewTotalSize {
			return nil, fmt.Errorf("package custom views exceed bounded 2 MiB total budget")
		}
		var item PackageCustomView
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&item); err != nil {
			return nil, fmt.Errorf("custom view %d: %w", i+1, err)
		}
		if dec.More() {
			return nil, fmt.Errorf("custom view %d contains trailing JSON tokens", i+1)
		}
		item.Name = strings.TrimSpace(item.Name)
		if !ValidCustomViewName(item.Name) {
			return nil, fmt.Errorf("custom view %d: invalid view name %q", i+1, item.Name)
		}
		if seen[item.Name] {
			return nil, fmt.Errorf("custom view %q is declared more than once", item.Name)
		}
		seen[item.Name] = true
		if len(item.Surfaces) == 0 {
			return nil, fmt.Errorf("custom view %q must declare at least one surface (list, record or canvas)", item.Name)
		}
		seenSurf := map[string]bool{}
		for _, s := range item.Surfaces {
			if !ValidCustomViewSurface(s) {
				return nil, fmt.Errorf("custom view %q declares unsupported surface %q", item.Name, s)
			}
			if seenSurf[s] {
				return nil, fmt.Errorf("custom view %q repeats surface %q", item.Name, s)
			}
			seenSurf[s] = true
		}
		if strings.TrimSpace(item.Module) == "" {
			return nil, fmt.Errorf("custom view %q requires a non-empty JavaScript module", item.Name)
		}
		if len(item.Module) > MaxCustomViewModuleBytes {
			return nil, fmt.Errorf("custom view %q exceeds 256 KiB module budget", item.Name)
		}
		if strings.Contains(strings.ToLower(item.Module), "</script") {
			return nil, fmt.Errorf("custom view %q module must escape closing script tags", item.Name)
		}
		wantDigest := CustomViewModuleDigest(item.Module)
		if item.Digest == "" || item.Digest != wantDigest {
			return nil, fmt.Errorf("custom view %q content-addressed digest mismatch (declared %q, computed %q)", item.Name, item.Digest, wantDigest)
		}
		if (seenSurf["list"] || seenSurf["record"]) && strings.TrimSpace(item.Object) == "" {
			return nil, fmt.Errorf("custom view %q mounting on list or record surface must bind a primary object", item.Name)
		}
		out = append(out, item)
	}
	return out, nil
}
