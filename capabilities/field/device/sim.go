package device

import (
	"errors"

	"platformfield"
)

// Simulate uses only virtual time and the real capture logic. It cannot
// open a physical port, load credentials, or enqueue evidence.
func Simulate(op field.Operation, b field.Binding, value int64, scenario string) (field.Result, error) {
	c, err := field.Open(op, b)
	if err != nil {
		return field.Result{}, err
	}
	step := min(op.Need.MaxGapUS, max(1, op.Need.HoldUS/10))
	if op.Need.HoldUS/step > 1_000_000 {
		return field.Result{}, errors.New("simulation exceeds one million samples")
	}
	s := field.Sample{Binding: b.ID, Sequence: 1, AtUS: op.FromUS, Value: value, Quality: field.Dynamic}
	c.Observe(s)
	s.Sequence++
	s.AtUS += step
	s.Quality = field.Good
	switch scenario {
	case "normal":
	case "gap":
		s.Sequence++
	case "clock":
		s.Quality = field.UnknownClock
	case "changed":
		s.Binding++
	case "drift":
		s.Quality = field.Dynamic
	default:
		return field.Result{}, errors.New("expected normal, gap, clock, changed or drift")
	}
	for !c.Observe(s) {
		if scenario == "drift" {
			c.Advance(op.UntilUS)
			break
		}
		s.Sequence++
		s.AtUS += step
	}
	return c.Result(), nil
}
