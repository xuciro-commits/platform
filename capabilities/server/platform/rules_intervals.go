package platform

import (
	"fmt"
	"slices"
	"time"
)

const (
	ObservationIntervalVersion = "platform.interval.v1"
	ObservationMaxIntervals    = 256
)

type ObservationIntervals struct {
	ValueKind       string `json:"valueKind" enum:"decimal,choice,boolean"`
	When            Expr   `json:"when"`
	MaxGapSeconds   int    `json:"maxGapSeconds"`
	LatePolicy      string `json:"latePolicy" enum:"reject,correct"`
	LatenessSeconds int    `json:"latenessSeconds"`
	MaxIntervals    int    `json:"maxIntervals"`
}

type ObservationStatePoint struct {
	At         time.Time `json:"at"`
	ReceivedAt time.Time `json:"receivedAt"`
	Quality    string    `json:"quality" enum:"good,bad,uncertain,stale"`
	Value      string    `json:"value,omitempty"`
	Clock      string    `json:"clock,omitempty"`
}

type ObservationIntervalInput struct {
	Since    time.Time               `json:"since"`
	Until    time.Time               `json:"until"`
	Revision string                  `json:"revision"`
	Points   []ObservationStatePoint `json:"points"`
	Coverage *ObservationCoverage    `json:"coverage,omitempty"`
}

type ObservationInterval struct {
	Since     time.Time `json:"since"`
	Until     time.Time `json:"until"`
	OpenStart bool      `json:"openStart,omitempty"`
	OpenEnd   bool      `json:"openEnd,omitempty"`
}

type ObservationUnknown struct {
	Since  time.Time `json:"since"`
	Until  time.Time `json:"until"`
	Reason string    `json:"reason" enum:"coverage,gap,bad,uncertain,stale,late,rule"`
}

type ObservationIntervalResult struct {
	Version   string                `json:"version"`
	Revision  string                `json:"revision"`
	Since     time.Time             `json:"since"`
	Until     time.Time             `json:"until"`
	Ready     bool                  `json:"ready"`
	Count     int                   `json:"count"`
	Intervals []ObservationInterval `json:"intervals"`
	Unknown   []ObservationUnknown  `json:"unknown"`
}

func (d *ObservationIntervals) UnmarshalJSON(raw []byte) error {
	type plain ObservationIntervals
	return strictTxn(raw, (*plain)(d))
}

func (d ObservationIntervals) Check(windowSeconds int, engines ...RuleEngine) error {
	if !slices.Contains([]string{"decimal", "choice", "boolean"}, d.ValueKind) || d.When.Kind != "boolean" || d.MaxGapSeconds < 1 || d.MaxGapSeconds > windowSeconds || !slices.Contains([]string{"reject", "correct"}, d.LatePolicy) || d.LatenessSeconds < 0 || d.LatenessSeconds > windowSeconds || d.LatePolicy == "reject" && d.LatenessSeconds != 0 || d.MaxIntervals < 1 || d.MaxIntervals > ObservationMaxIntervals {
		return fmt.Errorf("state intervals need a typed condition, bounded gap/results and explicit late-data policy")
	}
	schema := ExprSchema{Refs: map[string]ExprType{"sample.value": {Kind: d.ValueKind}, "sample.at": {Kind: "datetime"}, "sample.receivedAt": {Kind: "datetime"}}}
	_, err := RuleEngineOf(engines).CompileExpr(d.When, schema)
	return err
}

func (r ObservationIntervalResult) Check() error {
	if r.Version != ObservationIntervalVersion || r.Revision == "" || len(r.Revision) > 256 || r.Since.IsZero() || !r.Since.Before(r.Until) || r.Until.Sub(r.Since) > time.Duration(ObservationMaxWindowSeconds)*time.Second || !r.Ready || r.Count < 1 || r.Count > ObservationMaxPoints || r.Intervals == nil || r.Unknown == nil || len(r.Unknown) != 0 || len(r.Intervals) > ObservationMaxIntervals || len(r.Intervals) > r.Count {
		return fmt.Errorf("accepted state intervals need complete bounded evidence and their processing version")
	}
	for i, event := range r.Intervals {
		if event.Since.Before(r.Since) || event.Until.After(r.Until) || !event.Since.Before(event.Until) || i > 0 && !r.Intervals[i-1].Until.Before(event.Since) || event.OpenStart != event.Since.Equal(r.Since) || event.OpenEnd != event.Until.Equal(r.Until) {
			return fmt.Errorf("accepted state interval bounds or open boundaries are invalid")
		}
	}
	return nil
}

func (r ObservationIntervalResult) Clone() ObservationIntervalResult {
	r.Intervals = slices.Clone(r.Intervals)
	r.Unknown = slices.Clone(r.Unknown)
	return r
}
