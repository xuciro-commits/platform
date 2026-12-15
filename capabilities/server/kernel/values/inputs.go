package values

import (
	"fmt"
	"math"
	"slices"
	"time"
	"unicode/utf8"
)

const MaxValuePattern = 256

type InputConstraints struct {
	Min          *float64 `json:"min,omitempty"`
	Max          *float64 `json:"max,omitempty"`
	ExclusiveMin bool     `json:"exclusiveMin,omitempty"`
	ExclusiveMax bool     `json:"exclusiveMax,omitempty"`
	MinLength    *int     `json:"minLength,omitempty"`
	MaxLength    *int     `json:"maxLength,omitempty"`
	Before       string   `json:"before,omitempty"`
	After        string   `json:"after,omitempty"`
	Earliest     string   `json:"earliest,omitempty"`
	Latest       string   `json:"latest,omitempty"`
	Inclusive    bool     `json:"inclusive,omitempty"`
	DateTime     bool     `json:"dateTime,omitempty"`
	Pattern      string   `json:"pattern,omitempty"`
}

type DateRange struct {
	End       string `json:"end"`
	Inclusive bool   `json:"inclusive,omitempty"`
}

type InputDeclaration struct {
	Name        string
	Type        string
	Group       string
	Dimension   string
	UnitRef     string
	Constraints *InputConstraints
	Range       *DateRange
}

func CheckPattern(pattern string) error {
	if len(pattern) > MaxValuePattern || !utf8.ValidString(pattern) {
		return fmt.Errorf("pattern exceeds %d bytes", MaxValuePattern)
	}
	if _, err := PatternProgram(pattern); err != nil {
		return fmt.Errorf("pattern is not a valid RE2 expression")
	}
	return nil
}

func CheckInputDeclarations(fields []InputDeclaration) error {
	byName := map[string]InputDeclaration{}
	for _, f := range fields {
		if _, ok := byName[f.Name]; ok {
			return fmt.Errorf("duplicate input %q", f.Name)
		}
		byName[f.Name] = f
	}
	seenEnds := map[string]bool{}
	for _, f := range fields {
		if len(f.Group) > 128 {
			return fmt.Errorf("%s group exceeds bounds", f.Name)
		}
		if f.Dimension != "" {
			if f.Type != "quantity" || !ValidDimension(f.Dimension) {
				return fmt.Errorf("%s declares an invalid quantity dimension %q", f.Name, f.Dimension)
			}
		}
		if f.UnitRef != "" && f.Type != "quantity" {
			return fmt.Errorf("%s declares a unit reference without quantity type", f.Name)
		}
		c := f.Constraints
		if c != nil {
			if c.DateTime && f.Type != "date" {
				return fmt.Errorf("%s does not take a date or local date-time", f.Name)
			}
			numeric := f.Type == "integer" || f.Type == "decimal" || f.Type == "float" || f.Type == "number" || f.Type == "quantity"
			if (c.Min != nil || c.Max != nil) && !numeric {
				return fmt.Errorf("%s has nonnumeric bounds", f.Name)
			}
			if c.Min != nil && (math.IsNaN(*c.Min) || math.IsInf(*c.Min, 0)) || c.Max != nil && (math.IsNaN(*c.Max) || math.IsInf(*c.Max, 0)) {
				return fmt.Errorf("%s has invalid bounds", f.Name)
			}
			if c.ExclusiveMin && c.Min == nil || c.ExclusiveMax && c.Max == nil || c.Min != nil && c.Max != nil && (*c.Min > *c.Max || *c.Min == *c.Max && (c.ExclusiveMin || c.ExclusiveMax)) {
				return fmt.Errorf("%s has empty bounds", f.Name)
			}
			if c.Earliest != "" || c.Latest != "" {
				if !slices.Contains([]string{"date", "datetime"}, f.Type) || c.DateTime {
					return fmt.Errorf("%s has nondate bounds", f.Name)
				}
				var earliest, latest time.Time
				var err error
				if c.Earliest != "" {
					earliest, err = AbsoluteDate(f.Type, c.Earliest)
					if err != nil {
						return fmt.Errorf("%s: %w", f.Name, err)
					}
				}
				if c.Latest != "" {
					latest, err = AbsoluteDate(f.Type, c.Latest)
					if err != nil {
						return fmt.Errorf("%s: %w", f.Name, err)
					}
				}
				if c.Earliest != "" && c.Latest != "" && earliest.After(latest) {
					return fmt.Errorf("%s has empty date bounds", f.Name)
				}
			}
			if (c.MinLength != nil || c.MaxLength != nil || c.Pattern != "") && f.Type != "string" {
				return fmt.Errorf("%s has nontext length or pattern", f.Name)
			}
			if c.Pattern != "" {
				if err := CheckPattern(c.Pattern); err != nil {
					return fmt.Errorf("%s: %w", f.Name, err)
				}
			}
			for _, n := range []*int{c.MinLength, c.MaxLength} {
				if n != nil && (*n < 0 || *n > 4096) {
					return fmt.Errorf("%s has invalid length", f.Name)
				}
			}
			if c.MinLength != nil && c.MaxLength != nil && *c.MinLength > *c.MaxLength {
				return fmt.Errorf("%s has empty length bounds", f.Name)
			}
			for _, name := range []string{c.Before, c.After} {
				if name != "" {
					other, ok := byName[name]
					if !ok || name == f.Name || other.Type != f.Type || !slices.Contains([]string{"date", "datetime", "integer", "decimal", "float", "number"}, f.Type) {
						return fmt.Errorf("%s has invalid comparison %q", f.Name, name)
					}
				}
			}
		}
		if f.Range != nil {
			if seenEnds[f.Range.End] {
				return fmt.Errorf("%s repeats a date range end", f.Name)
			}
			seenEnds[f.Range.End] = true
			other, ok := byName[f.Range.End]
			if !ok || other.Name == f.Name || f.Type != "date" || other.Type != "date" || other.Range != nil {
				return fmt.Errorf("%s has invalid date range", f.Name)
			}
		}
	}
	state := map[string]uint8{}
	var visit func(string) bool
	visit = func(name string) bool {
		if state[name] == 1 {
			return false
		}
		if state[name] == 2 {
			return true
		}
		state[name] = 1
		if c := byName[name].Constraints; c != nil {
			for _, dependency := range []string{c.Before, c.After} {
				if dependency != "" && !visit(dependency) {
					return false
				}
			}
		}
		state[name] = 2
		return true
	}
	for name := range byName {
		if !visit(name) {
			return fmt.Errorf("%s has cyclic input dependencies", name)
		}
	}
	return nil
}
