package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"platformfield"
	"platformfield/device"
)

type ManualTicket struct {
	Scan string `json:"scan"`
	NetG int64  `json:"netG"`
}

type ShadowEntry struct {
	Scan       string  `json:"scan"`
	Verdict    string  `json:"verdict"`
	State      string  `json:"state,omitempty"`
	Reason     string  `json:"reason,omitempty"`
	MeasuredG  int64   `json:"measuredG,omitempty"`
	ManualG    int64   `json:"manualG,omitempty"`
	DiffG      int64   `json:"diffG,omitempty"`
	Samples    uint64  `json:"samples,omitempty"`
	MeasuredHz float64 `json:"measuredHz,omitempty"`
	LatencyUS  int64   `json:"latencyUs,omitempty"`
}

type ShadowReport struct {
	Shadow        bool           `json:"shadow"`
	Simulation    bool           `json:"simulation"`
	Station       string         `json:"station"`
	Source        string         `json:"source"`
	Model         string         `json:"model"`
	Firmware      string         `json:"firmware"`
	Operator      string         `json:"operator"`
	Unit          string         `json:"unit"`
	StepG         int64          `json:"stepG"`
	HoldUS        int64          `json:"holdUs"`
	ToleranceG    int64          `json:"toleranceG"`
	Matched       int            `json:"matched"`
	Variance      int            `json:"variance"`
	Rejected      int            `json:"rejected"`
	Missed        int            `json:"missed"`
	FalsePositive int            `json:"falsePositive"`
	Reasons       map[string]int `json:"reasons"`
	MedianHz      float64        `json:"medianHz"`
	P50LatencyUS  int64          `json:"p50LatencyUs"`
	MaxLatencyUS  int64          `json:"maxLatencyUs"`
	Items         []ShadowEntry  `json:"items"`
}

type shadowConfig struct {
	Home       string
	Host       string
	Tenant     string
	Station    string
	Source     string
	Model      string
	Firmware   string
	Operator   string
	ManualFile string
	OutFile    string
	StepG      int64
	MaxG       int64
	HoldMS     int64
	GapMS      int64
	WindowMS   int64
	ToleranceG int64
	Reader     device.Reader
}

func runShadow(cfg shadowConfig, scanner *bufio.Reader) error {
	// Hard environment isolation: bystander mode never touches production host,
	// paired link credentials, actuator outputs or formal inventory records.
	if cfg.Host != "" || cfg.Tenant != "" || os.Getenv("MERIDIAN_TOKEN") != "" {
		return errors.New("shadow mode forbids production host, tenant or token credentials")
	}
	if cfg.Home != "" {
		if _, err := os.Stat(filepath.Join(cfg.Home, "link.json")); err == nil {
			return errors.New("shadow mode forbids paired production home directory")
		} else if !os.IsNotExist(err) {
			return err
		}
	}
	for _, v := range []string{cfg.Station, cfg.Source, cfg.Model, cfg.Firmware, cfg.Operator, cfg.Reader.Endpoint} {
		if strings.TrimSpace(v) == "" {
			return errors.New("shadow requires -station, -source, -model, -firmware, -operator and -endpoint")
		}
	}
	if cfg.StepG <= 0 || cfg.MaxG <= 0 || cfg.HoldMS <= 0 || cfg.GapMS <= 0 || cfg.WindowMS <= cfg.HoldMS || cfg.ToleranceG < 0 {
		return errors.New("invalid shadow metrology bounds")
	}
	manualOrder, manualByScan, err := loadManualTickets(cfg.ManualFile)
	if err != nil {
		return err
	}
	slot := field.Slot{Station: cfg.Station, Purpose: "net"}
	need := field.Requirement{
		Contract: "measure.mass/1",
		Unit:     "g",
		Min:      0,
		Max:      cfg.MaxG,
		MaxStep:  cfg.StepG,
		HoldUS:   cfg.HoldMS * 1000,
		MaxGapUS: cfg.GapMS * 1000,
	}
	report := ShadowReport{
		Shadow:     true,
		Simulation: false,
		Station:    cfg.Station,
		Source:     cfg.Source,
		Model:      cfg.Model,
		Firmware:   cfg.Firmware,
		Operator:   cfg.Operator,
		Unit:       "g",
		StepG:      cfg.StepG,
		HoldUS:     need.HoldUS,
		ToleranceG: cfg.ToleranceG,
		Reasons:    map[string]int{},
	}
	seen := map[string]bool{}
	var rates []float64
	var latencies []int64
	seq := 0
	for {
		code, err := device.Scan(scanner)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return err
		}
		seq++
		seen[code] = true
		startUS := time.Now().UnixMicro()
		b := field.Binding{
			ID:         1,
			Slot:       slot,
			Source:     cfg.Source,
			Generation: fmt.Sprintf("shadow-%d", seq),
			FromUS:     startUS,
			Contract:   need.Contract,
			Unit:       need.Unit,
			Min:        0,
			Max:        cfg.MaxG,
			Step:       cfg.StepG,
		}
		op := field.Operation{
			ID:      fmt.Sprintf("shadow-%d-%s", seq, code),
			Slot:    slot,
			FromUS:  startUS,
			UntilUS: startUS + cfg.WindowMS*1000,
			Need:    need,
		}
		var obsCount uint64
		var firstAt, lastAt int64
		reader := cfg.Reader
		reader.Preview = func(s field.Sample, _ bool) {
			obsCount++
			if firstAt == 0 {
				firstAt = s.AtUS
			}
			lastAt = s.AtUS
		}
		res, capErr := reader.Capture(op, b)
		latency := max(int64(1), time.Now().UnixMicro()-startUS)
		latencies = append(latencies, latency)
		var hz float64
		if obsCount > 1 && lastAt > firstAt {
			hz = float64(obsCount-1) * 1e6 / float64(lastAt-firstAt)
			rates = append(rates, hz)
		}
		entry := ShadowEntry{
			Scan:       code,
			State:      string(res.State),
			Samples:    obsCount,
			MeasuredHz: hz,
			LatencyUS:  latency,
		}
		manual, hasManual := manualByScan[code]
		if hasManual {
			entry.ManualG = manual.NetG
		}
		if capErr != nil && res.State != field.Captured {
			res.State = field.Review
			if res.Reason == "" {
				res.Reason = field.MissingSamples
			}
		}
		if res.State == field.Captured {
			entry.MeasuredG = res.Last.Value
			if !hasManual {
				entry.Verdict = "false_positive"
				entry.Reason = "unlisted_manual_ticket"
				report.FalsePositive++
				report.Reasons[entry.Reason]++
			} else {
				entry.DiffG = entry.MeasuredG - manual.NetG
				absDiff := entry.DiffG
				if absDiff < 0 {
					absDiff = -absDiff
				}
				if absDiff <= cfg.ToleranceG {
					entry.Verdict = "matched"
					report.Matched++
				} else {
					entry.Verdict = "variance"
					entry.Reason = "mass_difference"
					report.Variance++
					report.Reasons[entry.Reason]++
				}
			}
		} else {
			reason := string(res.Reason)
			if reason == "" {
				reason = "rejected"
			}
			entry.Verdict = "rejected"
			entry.Reason = reason
			report.Rejected++
			report.Reasons[reason]++
		}
		report.Items = append(report.Items, entry)
	}
	for _, m := range manualOrder {
		if !seen[m.Scan] {
			report.Missed++
			report.Reasons["missed_scan"]++
			report.Items = append(report.Items, ShadowEntry{
				Scan:    m.Scan,
				Verdict: "missed",
				Reason:  "missed_scan",
				ManualG: m.NetG,
			})
		}
	}
	if len(rates) > 0 {
		slices.Sort(rates)
		report.MedianHz = rates[len(rates)/2]
	}
	if len(latencies) > 0 {
		slices.Sort(latencies)
		report.P50LatencyUS = latencies[len(latencies)/2]
		report.MaxLatencyUS = latencies[len(latencies)-1]
	}
	raw, err := json.Marshal(report)
	if err != nil {
		return err
	}
	if cfg.OutFile != "" {
		if err := os.WriteFile(cfg.OutFile, append(raw, '\n'), 0600); err != nil {
			return err
		}
	}
	_, err = os.Stdout.Write(append(raw, '\n'))
	return err
}

func loadManualTickets(path string) ([]ManualTicket, map[string]ManualTicket, error) {
	byScan := map[string]ManualTicket{}
	if path == "" {
		return nil, byScan, nil
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, nil, err
	}
	defer f.Close()
	var list []ManualTicket
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var t ManualTicket
		if err := json.Unmarshal([]byte(line), &t); err != nil {
			return nil, nil, err
		}
		if t.Scan == "" || t.NetG <= 0 {
			return nil, nil, errors.New("manual ticket requires nonempty scan and positive netG")
		}
		if _, dup := byScan[t.Scan]; dup {
			return nil, nil, fmt.Errorf("duplicate manual ticket %s", t.Scan)
		}
		byScan[t.Scan] = t
		list = append(list, t)
	}
	return list, byScan, sc.Err()
}
