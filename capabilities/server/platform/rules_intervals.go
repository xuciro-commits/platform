package platform

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"time"
)

const (
	ObservationIntervalVersion = "platform.interval.v1"
	ObservationMaxIntervals    = 256
)

type ObservationVertex struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

type ObservationPose struct {
	Frame    string   `json:"frame"`
	X        float64  `json:"x"`
	Y        float64  `json:"y"`
	Z        *float64 `json:"z,omitempty"`
	Yaw      *float64 `json:"yaw,omitempty"`
	Accuracy float64  `json:"accuracy"`
}

type ObservationFence struct {
	Frame string              `json:"frame"`
	MinX  float64             `json:"minX,omitempty"`
	MinY  float64             `json:"minY,omitempty"`
	MaxX  float64             `json:"maxX,omitempty"`
	MaxY  float64             `json:"maxY,omitempty"`
	Poly  []ObservationVertex `json:"poly,omitempty"`
}

type ObservationIntervals struct {
	ValueKind       string            `json:"valueKind" enum:"decimal,float,choice,boolean,pose"`
	Fence           *ObservationFence `json:"fence,omitempty"`
	When            Expr              `json:"when"`
	MaxGapSeconds   int               `json:"maxGapSeconds"`
	LatePolicy      string            `json:"latePolicy" enum:"reject,correct"`
	LatenessSeconds int               `json:"latenessSeconds"`
	MaxIntervals    int               `json:"maxIntervals"`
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

func isFiniteObservationCoord(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

func (p *ObservationPose) UnmarshalJSON(raw []byte) error {
	type plain ObservationPose
	return strictTxn(raw, (*plain)(p))
}

func (p ObservationPose) Check() error {
	frame := strings.TrimSpace(p.Frame)
	if frame == "" || len(frame) > 128 || !isFiniteObservationCoord(p.X) || !isFiniteObservationCoord(p.Y) || !isFiniteObservationCoord(p.Accuracy) || p.Accuracy < 0 {
		return fmt.Errorf("spatial pose needs a named coordinate frame, finite coordinates and non-negative accuracy")
	}
	if (p.Z != nil && !isFiniteObservationCoord(*p.Z)) || (p.Yaw != nil && !isFiniteObservationCoord(*p.Yaw)) {
		return fmt.Errorf("spatial pose optional elevation and heading must be finite numbers")
	}
	return nil
}

func (f *ObservationFence) UnmarshalJSON(raw []byte) error {
	type plain ObservationFence
	return strictTxn(raw, (*plain)(f))
}

func (f ObservationFence) Check() error {
	frame := strings.TrimSpace(f.Frame)
	if frame == "" || len(frame) > 128 {
		return fmt.Errorf("spatial fence needs a named coordinate frame")
	}
	if len(f.Poly) > 0 {
		if f.MinX != 0 || f.MinY != 0 || f.MaxX != 0 || f.MaxY != 0 {
			return fmt.Errorf("spatial fence uses either bounding coordinates or polygon vertices")
		}
		if len(f.Poly) < 3 || len(f.Poly) > 64 {
			return fmt.Errorf("spatial polygon fence requires between 3 and 64 vertices")
		}
		area2 := 0.0
		for i, v := range f.Poly {
			next := f.Poly[(i+1)%len(f.Poly)]
			if !isFiniteObservationCoord(v.X) || !isFiniteObservationCoord(v.Y) {
				return fmt.Errorf("spatial polygon fence vertices must be finite coordinates")
			}
			if math.Hypot(next.X-v.X, next.Y-v.Y) < 1e-9 {
				return fmt.Errorf("spatial polygon fence cannot contain zero-length edges")
			}
			area2 += v.X*next.Y - next.X*v.Y
		}
		if math.Abs(area2) < 1e-9 {
			return fmt.Errorf("spatial polygon fence must enclose non-zero area")
		}
		return nil
	}
	if !isFiniteObservationCoord(f.MinX) || !isFiniteObservationCoord(f.MinY) || !isFiniteObservationCoord(f.MaxX) || !isFiniteObservationCoord(f.MaxY) || !(f.MinX < f.MaxX) || !(f.MinY < f.MaxY) {
		return fmt.Errorf("spatial bounding fence requires finite minX < maxX and minY < maxY")
	}
	return nil
}

func (d *ObservationIntervals) UnmarshalJSON(raw []byte) error {
	type plain ObservationIntervals
	return strictTxn(raw, (*plain)(d))
}

func (d ObservationIntervals) Check(windowSeconds int, engines ...RuleEngine) error {
	if !slices.Contains([]string{"decimal", "float", "choice", "boolean", "pose"}, d.ValueKind) || d.When.Kind != "boolean" || d.MaxGapSeconds < 1 || d.MaxGapSeconds > windowSeconds || !slices.Contains([]string{"reject", "correct"}, d.LatePolicy) || d.LatenessSeconds < 0 || d.LatenessSeconds > windowSeconds || d.LatePolicy == "reject" && d.LatenessSeconds != 0 || d.MaxIntervals < 1 || d.MaxIntervals > ObservationMaxIntervals {
		return fmt.Errorf("state intervals need a typed condition, bounded gap/results and explicit late-data policy")
	}
	if d.ValueKind == "pose" {
		if d.Fence == nil {
			return fmt.Errorf("pose state intervals require a declared spatial fence")
		}
		if err := d.Fence.Check(); err != nil {
			return err
		}
	} else if d.Fence != nil {
		return fmt.Errorf("spatial fence applies only to pose state intervals")
	}
	refs := map[string]ExprType{"sample.at": {Kind: "datetime"}, "sample.receivedAt": {Kind: "datetime"}}
	if d.ValueKind == "pose" {
		refs["sample.inside"] = ExprType{Kind: "boolean"}
		refs["sample.frame"] = ExprType{Kind: "text"}
	} else {
		refs["sample.value"] = ExprType{Kind: d.ValueKind}
	}
	_, err := RuleEngineOf(engines).CompileExpr(d.When, ExprSchema{Refs: refs})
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
