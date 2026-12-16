// Package field extracts evidence from ordered physical measurements.
// It has no transport, storage or business authority.
package field

import (
	"errors"
	"strings"
)

type Slot struct {
	Station string `json:"station"`
	Purpose string `json:"purpose"`
}

// Bounds, steps and values use integer multiples of the same exact unit.
type Requirement struct {
	Contract string `json:"contract"`
	Unit     string `json:"unit"`
	Min      int64  `json:"min,string"`
	Max      int64  `json:"max,string"`
	MaxStep  int64  `json:"maxStep,string"`
	HoldUS   int64  `json:"holdUs"`
	MaxGapUS int64  `json:"maxGapUs"`
}

type Operation struct {
	ID      string      `json:"id"`
	Slot    Slot        `json:"slot"`
	FromUS  int64       `json:"fromUs"`
	UntilUS int64       `json:"untilUs"`
	Need    Requirement `json:"need"`
}

// ID identifies one binding of one source generation. Zero UntilUS is open-ended.
type Binding struct {
	ID         uint64 `json:"id"`
	Slot       Slot   `json:"slot"`
	Source     string `json:"source"`
	Generation string `json:"generation"`
	FromUS     int64  `json:"fromUs"`
	UntilUS    int64  `json:"untilUs,omitempty"`
	Contract   string `json:"contract"`
	Unit       string `json:"unit"`
	Min        int64  `json:"min,string"`
	Max        int64  `json:"max,string"`
	Step       int64  `json:"step,string"`
}

type Quality uint8

const (
	Unknown Quality = iota
	Good
	UnknownClock
	Dynamic
)

// Sample is local to an ordered adapter stream. AtUS is Unix time in microseconds.
type Sample struct {
	Binding  uint64  `json:"binding"`
	Sequence uint64  `json:"sequence"`
	AtUS     int64   `json:"atUs"`
	Value    int64   `json:"value,string"`
	Quality  Quality `json:"quality"`
}

type State string

const (
	Collecting State = "collecting"
	Captured   State = "captured"
	Review     State = "review"
)

type Reason string

const (
	WrongBinding     Reason = "wrong_binding"
	OutsideWindow    Reason = "outside_window"
	BadQuality       Reason = "bad_quality"
	UntrustedClock   Reason = "untrusted_clock"
	OutOfRange       Reason = "out_of_range"
	OffStep          Reason = "off_step"
	SequenceConflict Reason = "sequence_conflict"
	MissingSamples   Reason = "missing_samples"
	InvalidTime      Reason = "invalid_time"
)

type Result struct {
	Operation Operation `json:"operation"`
	Binding   Binding   `json:"binding"`
	State     State     `json:"state"`
	Reason    Reason    `json:"reason,omitempty"`
	First     Sample    `json:"first,omitzero"`
	Last      Sample    `json:"last,omitzero"`
	Count     uint64    `json:"count"`
}

type Capture struct {
	result      Result
	endUS       int64
	watermarkUS int64
}

func Open(op Operation, b Binding) (Capture, error) {
	n := op.Need
	for _, s := range []string{op.ID, op.Slot.Station, op.Slot.Purpose, n.Contract, n.Unit, b.Source, b.Generation} {
		if strings.TrimSpace(s) == "" {
			return Capture{}, errors.New("missing operation, slot, contract, unit or source identity")
		}
	}
	if b.ID == 0 || op.Slot != b.Slot {
		return Capture{}, errors.New("binding does not identify the requested slot")
	}
	if n.Contract != b.Contract || n.Unit != b.Unit {
		return Capture{}, errors.New("contract or exact unit mismatch")
	}
	if n.Min >= n.Max || b.Min > n.Min || b.Max < n.Max {
		return Capture{}, errors.New("measurement range does not cover requirement")
	}
	if b.Step <= 0 || b.Step > n.MaxStep {
		return Capture{}, errors.New("insufficient measurement resolution")
	}
	if op.FromUS <= 0 || n.HoldUS <= 0 || n.MaxGapUS <= 0 || op.UntilUS <= op.FromUS || op.UntilUS-op.FromUS <= n.HoldUS {
		return Capture{}, errors.New("invalid operation window or sampling policy")
	}
	end := op.UntilUS
	if b.UntilUS != 0 {
		end = min(end, b.UntilUS)
	}
	if b.FromUS <= 0 || b.FromUS > op.FromUS || end <= op.FromUS {
		return Capture{}, errors.New("binding inactive at operation start")
	}
	return Capture{result: Result{Operation: op, Binding: b, State: Collecting}, endUS: end}, nil
}

func (c *Capture) Result() Result { return c.result }

func (c *Capture) review(reason Reason) bool {
	c.result.State, c.result.Reason = Review, reason
	return true
}

// Advance passes a source-time watermark, never the time of a delayed upload.
// Both Advance and Observe return true only on the transition to a final result.
func (c *Capture) Advance(atUS int64) bool {
	r := &c.result
	if r.State != Collecting {
		return false
	}
	if atUS < r.Operation.FromUS || atUS >= c.endUS {
		return c.review(OutsideWindow)
	}
	if atUS < c.watermarkUS {
		return c.review(InvalidTime)
	}
	c.watermarkUS = atUS
	last := r.Operation.FromUS
	if r.Last.Sequence != 0 {
		last = r.Last.AtUS
	}
	if atUS-last > r.Operation.Need.MaxGapUS {
		return c.review(MissingSamples)
	}
	return false
}

func (c *Capture) Observe(s Sample) bool {
	r := &c.result
	if r.State != Collecting {
		return false
	}
	if s.Binding != r.Binding.ID {
		return c.review(WrongBinding)
	}
	if s.Quality == UnknownClock {
		return c.review(UntrustedClock)
	}
	if s.Quality != Good && s.Quality != Dynamic {
		return c.review(BadQuality)
	}
	if s.Sequence == 0 {
		return c.review(SequenceConflict)
	}
	if r.Last.Sequence != 0 && s.Sequence <= r.Last.Sequence {
		if s == r.Last {
			return false
		}
		return c.review(SequenceConflict)
	}
	if c.Advance(s.AtUS) {
		return true
	}
	if r.Last.Sequence != 0 {
		if s.AtUS <= r.Last.AtUS {
			return c.review(InvalidTime)
		}
		if s.Sequence-r.Last.Sequence != 1 {
			return c.review(MissingSamples)
		}
	}
	if s.Value < r.Binding.Min || s.Value > r.Binding.Max {
		return c.review(OutOfRange)
	}
	if s.Value%r.Binding.Step != 0 {
		return c.review(OffStep)
	}
	if s.Quality == Dynamic {
		r.First, r.Last, r.Count = Sample{}, s, 0
		return false
	}
	if r.Count == 0 || s.Value != r.Last.Value {
		r.First = s
		r.Count = 0
	}
	r.Last = s
	r.Count++
	if s.AtUS-r.First.AtUS < r.Operation.Need.HoldUS {
		return false
	}
	r.State = Captured
	return true
}
