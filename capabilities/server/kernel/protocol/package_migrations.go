package protocol

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"platformserver/platform"
)

const (
	MaxPackageMigrations     = 64
	MaxPackageMigrationBytes = 256 << 10
)

type PackageMigration struct {
	From    string                   `json:"from"`
	To      string                   `json:"to,omitempty"`
	Title   string                   `json:"title,omitempty"`
	Objects []PackageObjectMigration `json:"objects,omitempty"`
	Work    []PackageWorkMigration   `json:"work,omitempty"`
}

type PackageObjectMigration struct {
	Object       string                       `json:"object"`
	RenameFields map[string]string            `json:"renameFields,omitempty"`
	Fields       []PackageFieldMigration      `json:"fields,omitempty"`
	DropFields   []string                     `json:"dropFields,omitempty"`
	States       map[string]string            `json:"states,omitempty"`
	Choices      map[string]map[string]string `json:"choices,omitempty"`
}

type PackageFieldMigration struct {
	Field string        `json:"field"`
	Expr  platform.Expr `json:"expr"`
}

type PackageWorkMigration struct {
	Kind   string `json:"kind"`
	From   string `json:"from"`
	Policy string `json:"policy"`
	To     string `json:"to,omitempty"`
	Reason string `json:"reason,omitempty"`
}

var reservedMigrationFields = map[string]bool{
	"id":       true,
	"state":    true,
	"revision": true,
	"archived": true,
	"created":  true,
	"changed":  true,
}

func IsReservedMigrationField(name string) bool {
	return reservedMigrationFields[name]
}

func DecodePackageMigrations(entries []json.RawMessage) ([]PackageMigration, error) {
	if len(entries) == 0 {
		return nil, nil
	}
	if len(entries) > MaxPackageMigrations {
		return nil, fmt.Errorf("a package declares at most %d version migrations", MaxPackageMigrations)
	}
	total := 0
	out := make([]PackageMigration, 0, len(entries))
	for i, raw := range entries {
		total += len(raw)
		if len(raw) == 0 || total > MaxPackageMigrationBytes {
			return nil, fmt.Errorf("package migration %d exceeds bounded 256 KiB declaration budget", i+1)
		}
		var item PackageMigration
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.DisallowUnknownFields()
		dec.UseNumber()
		if err := dec.Decode(&item); err != nil {
			return nil, fmt.Errorf("package migration %d: %w", i+1, err)
		}
		if dec.More() {
			return nil, fmt.Errorf("package migration %d contains trailing JSON tokens", i+1)
		}
		out = append(out, item)
	}
	return out, nil
}

func CheckDeterministicMigrationExpr(e platform.Expr) error {
	return checkDeterministicExprAt(e, "$")
}

func checkDeterministicExprAt(e platform.Expr, at string) error {
	if e.Window != nil {
		return fmt.Errorf("%s: window expressions are not deterministic per-record migrations", at)
	}
	if e.Agg != nil {
		return fmt.Errorf("%s: cross-record set aggregates (%s) are forbidden in per-record migrations", at, e.Op)
	}
	switch e.Op {
	case "$now", "$today", "$me":
		return fmt.Errorf("%s: ambient runtime operator %s is non-deterministic in package migrations", at, e.Op)
	case "workdays":
		return fmt.Errorf("%s: ambient calendar operator workdays is non-deterministic in package migrations", at)
	case "prior-balance":
		return fmt.Errorf("%s: ledger operator prior-balance is forbidden in package migrations", at)
	case "path":
		return fmt.Errorf("%s: cross-record reference path traversal is forbidden in per-record migrations", at)
	}
	if ref := strings.TrimSpace(e.Ref); ref != "" {
		for _, prefix := range []string{"caller.", "input.", "step.", "row.", "item.", "sample.", "observation.", "intervals."} {
			if strings.HasPrefix(ref, prefix) {
				return fmt.Errorf("%s: ambient reference %q is non-deterministic in package migrations", at, ref)
			}
		}
		if strings.Contains(ref, ".") {
			return fmt.Errorf("%s: cross-record dotted reference %q is forbidden in per-record migrations", at, ref)
		}
	}
	for i, child := range e.Args {
		if err := checkDeterministicExprAt(child, fmt.Sprintf("%s.args[%d]", at, i)); err != nil {
			return err
		}
	}
	if e.In != nil {
		if err := checkDeterministicExprAt(*e.In, at+".in"); err != nil {
			return err
		}
	}
	return nil
}

func CheckMigrationChoiceLiterals(e platform.Expr, allowed []string) error {
	if len(allowed) == 0 {
		return nil
	}
	if e.Lit != nil && (e.Kind == "choice" || e.Kind == "text") {
		var val string
		if json.Unmarshal(e.Lit.Value, &val) == nil && !slices.Contains(allowed, val) {
			return fmt.Errorf("choice literal %q is not among target choices %v", val, allowed)
		}
	}
	switch e.Op {
	case "if":
		if len(e.Args) == 3 {
			if err := CheckMigrationChoiceLiterals(e.Args[1], allowed); err != nil {
				return err
			}
			return CheckMigrationChoiceLiterals(e.Args[2], allowed)
		}
	case "coalesce":
		for _, arg := range e.Args {
			if err := CheckMigrationChoiceLiterals(arg, allowed); err != nil {
				return err
			}
		}
	}
	return nil
}

func SelectPackageMigrations(
	migrations []PackageMigration,
	packageVersion string,
	fromVersion string,
	toVersion string,
	match func(version, constraint string) bool,
	compare func(a, b string) int,
) ([]PackageMigration, error) {
	if len(migrations) == 0 || fromVersion == "" || toVersion == "" || compare(toVersion, fromVersion) <= 0 {
		return nil, nil
	}
	normalized := make([]PackageMigration, len(migrations))
	for i, m := range migrations {
		m.From = strings.TrimSpace(m.From)
		m.To = strings.TrimSpace(m.To)
		if m.To == "" {
			m.To = packageVersion
		}
		normalized[i] = m
	}

	// Prefer a step chain advancing strictly forward from fromVersion to toVersion.
	current := strings.Split(fromVersion, "+")[0]
	target := strings.Split(toVersion, "+")[0]
	var chain []PackageMigration
	visited := map[string]bool{current: true}
	for current != target {
		var candidates []PackageMigration
		for _, m := range normalized {
			mTo := strings.Split(m.To, "+")[0]
			if compare(mTo, current) <= 0 || compare(mTo, target) > 0 {
				continue
			}
			mFrom := strings.Split(m.From, "+")[0]
			if mFrom == current || (match != nil && match(current, m.From)) {
				candidates = append(candidates, m)
			}
		}
		if len(candidates) == 0 {
			if len(chain) == 0 {
				return nil, nil
			}
			return nil, fmt.Errorf("incomplete package migration chain from %s to %s (stopped at %s)", current, target, chain[len(chain)-1].To)
		}
		// Prefer exact `from` match over range constraint, and highest reachable `to` <= target.
		slices.SortFunc(candidates, func(a, b PackageMigration) int {
			aExact := strings.Split(a.From, "+")[0] == current
			bExact := strings.Split(b.From, "+")[0] == current
			if aExact != bExact {
				if aExact {
					return -1
				}
				return 1
			}
			return compare(strings.Split(b.To, "+")[0], strings.Split(a.To, "+")[0])
		})
		if len(candidates) > 1 {
			a, b := candidates[0], candidates[1]
			aExact := strings.Split(a.From, "+")[0] == current
			bExact := strings.Split(b.From, "+")[0] == current
			if aExact == bExact && strings.Split(a.To, "+")[0] == strings.Split(b.To, "+")[0] {
				return nil, fmt.Errorf("ambiguous package migration steps matching %s -> %s", current, a.To)
			}
		}
		chosen := candidates[0]
		nextVer := strings.Split(chosen.To, "+")[0]
		if visited[nextVer] {
			return nil, fmt.Errorf("cyclic package migration step to %s", nextVer)
		}
		visited[nextVer] = true
		chain = append(chain, chosen)
		current = nextVer
	}
	return chain, nil
}
