package field

import (
	"math"
	"strconv"
	"testing"
)

func fixture() (Operation, Binding) {
	slot := Slot{Station: "dock-2", Purpose: "net"}
	job := Operation{
		ID: "receipt-27/pallet-6", Slot: slot, FromUS: 100, UntilUS: 200,
		Need: Requirement{Contract: "measure.mass/1", Unit: "g", Min: 0, Max: 60000, MaxStep: 10, HoldUS: 20, MaxGapUS: 10},
	}
	b := Binding{
		ID: 7, Slot: slot, Source: "scale-A/out", Generation: "boot-4", FromUS: 50, UntilUS: 180,
		Contract: "measure.mass/1", Unit: "g", Min: 0, Max: 100000, Step: 5,
	}
	return job, b
}

func TestFieldMatch(t *testing.T) {
	job, b := fixture()
	for name, edit := range map[string]func(*Binding){
		"contract":      func(b *Binding) { b.Contract = "measure.mass/2" },
		"station":       func(b *Binding) { b.Slot.Station = "dock-1" },
		"purpose":       func(b *Binding) { b.Slot.Purpose = "gross" },
		"unit":          func(b *Binding) { b.Unit = "kg" },
		"lower":         func(b *Binding) { b.Min = 1 },
		"upper":         func(b *Binding) { b.Max = 59999 },
		"resolution":    func(b *Binding) { b.Step = 20 },
		"expired":       func(b *Binding) { b.UntilUS = 100 },
		"future":        func(b *Binding) { b.FromUS = 101 },
		"no generation": func(b *Binding) { b.Generation = "" },
	} {
		t.Run(name, func(t *testing.T) {
			other := b
			edit(&other)
			if _, err := Open(job, other); err == nil {
				t.Fatal("incompatible source admitted")
			}
		})
	}
	b.ID, b.Source, b.Step = 8, "scale-B/out", 1
	if _, err := Open(job, b); err != nil {
		t.Fatal(err)
	}
}

func TestFieldCapture(t *testing.T) {
	job, b := fixture()
	c, err := Open(job, b)
	if err != nil {
		t.Fatal(err)
	}
	input := []Sample{
		{7, 1, 100, 50005, Good},
		{7, 2, 110, 50000, Good},
		{7, 2, 110, 50000, Good},
		{7, 3, 120, 50000, Good},
		{7, 4, 130, 50000, Good},
		{7, 5, 140, 50000, Good},
		{7, 6, 150, 50005, Good},
	}
	for i, s := range input {
		if c.Observe(s) != (i == 4) {
			t.Fatalf("unexpected transition at %d: %+v", i, c.Result())
		}
	}
	r := c.Result()
	if r.State != Captured || r.Operation != job || r.Binding != b || r.First != input[1] || r.Last != input[4] || r.Count != 3 {
		t.Fatalf("lost evidence: %+v", r)
	}
	if c.Advance(201) || c.Result() != r {
		t.Fatal("a terminal result changed")
	}
}

func TestFieldUncertain(t *testing.T) {
	job, b := fixture()
	for _, test := range []struct {
		sample Sample
		reason Reason
	}{
		{Sample{8, 2, 110, 10, Good}, WrongBinding},
		{Sample{7, 2, 180, 10, Good}, OutsideWindow},
		{Sample{7, 2, 99, 10, Good}, OutsideWindow},
		{Sample{7, 2, 110, 10, UnknownClock}, UntrustedClock},
		{Sample{7, 2, 110, 10, 0}, BadQuality},
		{Sample{7, 2, 110, 100005, Good}, OutOfRange},
		{Sample{7, 2, 110, 11, Good}, OffStep},
		{Sample{7, 1, 100, 15, Good}, SequenceConflict},
		{Sample{7, 3, 110, 10, Good}, MissingSamples},
		{Sample{7, 2, 111, 10, Good}, MissingSamples},
		{Sample{7, 2, 100, 10, Good}, InvalidTime},
	} {
		t.Run(string(test.reason), func(t *testing.T) {
			c, err := Open(job, b)
			if err != nil {
				t.Fatal(err)
			}
			c.Observe(Sample{7, 1, 100, 10, Good})
			if !c.Observe(test.sample) || c.Result().State != Review || c.Result().Reason != test.reason {
				t.Fatalf("unexpected result: %+v", c.Result())
			}
		})
	}
}

func TestFieldChangeoverAndSilence(t *testing.T) {
	job, b := fixture()
	job.FromUS = 160
	c, err := Open(job, b)
	if err != nil {
		t.Fatal(err)
	}
	c.Observe(Sample{7, 1, 160, 10, Good})
	c.Observe(Sample{7, 2, 170, 10, Good})
	if !c.Advance(180) || c.Result().Reason != OutsideWindow {
		t.Fatal("old capture survived changeover")
	}
	job.FromUS, job.UntilUS = 180, 300
	b.ID, b.Source, b.FromUS, b.UntilUS = 8, "scale-B/out", 180, 0
	c, err = Open(job, b)
	if err != nil {
		t.Fatal(err)
	}
	if c.Advance(190) || !c.Advance(191) || c.Result().Reason != MissingSamples {
		t.Fatal("silent stream")
	}
	c, err = Open(job, b)
	if err != nil {
		t.Fatal(err)
	}
	for i := range 3 {
		c.Observe(Sample{8, uint64(i + 1), 180 + int64(i)*10, 10, Good})
	}
	if c.Result().State != Captured || c.Result().Binding.ID != 8 {
		t.Fatal("new capture rejected")
	}
}

func TestFieldExact(t *testing.T) {
	job, b := fixture()
	job.Need.Max, b.Max, b.Step = math.MaxInt64, math.MaxInt64, 1
	c, err := Open(job, b)
	if err != nil {
		t.Fatal(err)
	}
	for i, v := range []int64{1 << 53, 1<<53 + 1, 1<<53 + 1, 1<<53 + 1} {
		if c.Observe(Sample{7, uint64(i + 1), 100 + int64(i)*10, v, Good}) != (i == 3) {
			t.Fatal("precision lost")
		}
	}
	if c.Result().Last.Value != 1<<53+1 {
		t.Fatal("wrong integer")
	}
}

func TestFieldMillionSamples(t *testing.T) {
	job, b := fixture()
	job.UntilUS, b.UntilUS = 2000000, 0
	c, err := Open(job, b)
	if err != nil {
		t.Fatal(err)
	}
	var emitted int
	allocs := testing.AllocsPerRun(3, func() {
		run := c
		emitted = 0
		for i := range 1000000 {
			value := int64(i%2) * 5
			if i >= 999979 {
				value = 10
			}
			if run.Observe(Sample{7, uint64(i + 1), 100 + int64(i), value, Good}) {
				emitted++
			}
		}
		if run.Result().State != Captured || run.Result().Count != 21 {
			t.Fatal("wrong stable segment")
		}
	})
	if emitted != 1 || allocs != 0 {
		t.Fatalf("%d outputs, %f allocations", emitted, allocs)
	}
}

func BenchmarkFieldMoving(b *testing.B) {
	job, source := fixture()
	job.UntilUS, source.UntilUS = math.MaxInt64, 0
	c, err := Open(job, source)
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	for i := 0; b.Loop(); i++ {
		if c.Observe(Sample{7, uint64(i + 1), 100 + int64(i), int64(i%2) * 5, Good}) {
			b.Fatal("unexpected transition")
		}
	}
}

func TestFieldWatermark(t *testing.T) {
	job, b := fixture()
	c, err := Open(job, b)
	if err != nil {
		t.Fatal(err)
	}
	c.Advance(108)
	if !c.Observe(Sample{7, 1, 105, 10, Good}) || c.Result().Reason != InvalidTime {
		t.Fatal("a sample older than the watermark entered the live window")
	}
}

func TestFieldRates(t *testing.T) {
	for _, hz := range []int64{10, 100, 1000} {
		op, b := fixture()
		op.UntilUS, b.UntilUS = op.FromUS+60000000, 0
		op.Need.HoldUS, op.Need.MaxGapUS = 1000000, 100000
		c, err := Open(op, b)
		if err != nil {
			t.Fatal(err)
		}
		emitted := 0
		for i := int64(0); i < 60*hz; i++ {
			if c.Observe(Sample{7, uint64(i + 1), op.FromUS + i*(1000000/hz), 50000, Good}) {
				emitted++
			}
		}
		r := c.Result()
		if emitted != 1 || r.State != Captured || r.Last.AtUS != op.FromUS+1000000 || r.Last.Value != 50000 || r.Count != uint64(hz+1) {
			t.Fatalf("%d Hz: %d results, %+v", hz, emitted, r)
		}
		t.Logf("%d Hz: %d input samples, %d stable samples, %d result", hz, 60*hz, r.Count, emitted)
	}
}

func TestDynamicBreaksStableInterval(t *testing.T) {
	op, b := fixture()
	c, err := Open(op, b)
	if err != nil {
		t.Fatal(err)
	}
	for i, q := range []Quality{Good, Dynamic, Good, Good, Good} {
		if c.Observe(Sample{7, uint64(i + 1), 100 + int64(i)*10, 50, q}) != (i == 4) {
			t.Fatalf("sample %d: %+v", i, c.Result())
		}
	}
	if c.Result().Count != 3 {
		t.Fatal("dynamic sample counted as stable")
	}
}

// Exercise the moving part of every capture, not the terminal fast return.
// Each iteration represents ten seconds of motion then a 300 ms stable load.
func BenchmarkFieldRates(b *testing.B) {
	for _, rate := range []int64{10, 100, 1000} {
		b.Run(strconv.FormatInt(rate, 10)+"Hz", func(b *testing.B) {
			op, binding := fixture()
			binding.UntilUS = 0
			op.UntilUS = op.FromUS + 12_000_000
			op.Need.HoldUS, op.Need.MaxGapUS = 300_000, 1_000_000
			samples := 10*rate + rate*3/10 + 1
			b.ReportAllocs()
			for b.Loop() {
				c, err := Open(op, binding)
				if err != nil {
					b.Fatal(err)
				}
				for i := int64(0); i < samples; i++ {
					s := Sample{Binding: binding.ID, Sequence: uint64(i + 1), AtUS: op.FromUS + i*(1_000_000/rate), Value: 50_000, Quality: Good}
					if i < 10*rate {
						s.Value += 5 * (1 + i%2)
					}
					if c.Observe(s) != (i == samples-1) {
						b.Fatal("early or missing terminal result")
					}
				}
				if r := c.Result(); r.State != Captured || r.Last.Value != 50_000 || r.Count != uint64(1+rate*3/10) {
					b.Fatal(r)
				}
			}
			b.ReportMetric(float64(samples), "samples/job")
			b.ReportMetric(float64(b.Elapsed().Nanoseconds())/(float64(b.N)*float64(samples)), "ns/sample")
		})
	}
}
