package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"strconv"
	"time"

	"platformfield"
	"platformfield/device"
)

// One goroutine owns the port. Neither network latency nor the number of
// pending jobs is on the sampling path.
func (h Host) serve(ctx context.Context, dir string, d device.Reader, scanner *bufio.Reader) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	scans := make(chan string)
	stopped := make(chan error, 2)
	go func() {
		for {
			code, err := device.Scan(scanner)
			if err != nil {
				stopped <- err
				return
			}
			select {
			case scans <- code:
			case <-ctx.Done():
				return
			}
		}
	}()
	ticks := time.NewTicker(time.Second)
	defer ticks.Stop()
	jobs := make(chan assignment, 1)
	preview := newPreview()
	started := false
	for {
		if err := h.sync(dir); err != nil {
			if errors.Is(err, errDenied) {
				return err
			}
			fmt.Fprintln(os.Stderr, "outbox:", err)
		}
		a, err := h.poll()
		if err != nil {
			if errors.Is(err, errDenied) {
				return err
			}
			fmt.Fprintln(os.Stderr, "poll:", err)
		} else {
			if !started {
				started = true
				go func() { stopped <- h.acquire(ctx, dir, d, a, jobs, scans, preview) }()
			} else {
				select {
				case <-jobs:
				default:
				}
				jobs <- a
			}
		}
	wait:
		for {
			select {
			case <-ctx.Done():
				return nil
			case err := <-stopped:
				return err
			case <-ticks.C:
				break wait
			case f := <-preview.frames:
				err := h.channel(map[string]any{"kind": "display", "value": strconv.FormatInt(f.sample.Value, 10), "captured": f.sample.AtUS, "stable": f.stable}, &struct{}{})
				if errors.Is(err, errDenied) {
					// Retirement closes live access but can still admit evidence from the former interval.
					if syncErr := h.sync(dir); syncErr != nil {
						return syncErr
					}
					return err
				}
				if err != nil {
					fmt.Fprintln(os.Stderr, "display:", err)
					select {
					case <-ctx.Done():
						return nil
					case <-ticks.C:
						break wait
					}
				}
			}
		}
	}
}

func (h Host) acquire(ctx context.Context, dir string, d device.Reader, a assignment, jobs <-chan assignment, scans <-chan string, p *preview) error {
	need := field.Requirement{Contract: "measure.mass/1", Unit: "g", Max: math.MaxInt64, MaxStep: 1, HoldUS: 300000, MaxGapUS: 1000000}
	b := field.Binding{ID: 1, Slot: field.Slot{Station: a.Station, Purpose: "net"}, Source: a.Source, Generation: a.Binding, FromUS: a.From, Contract: need.Contract, Unit: need.Unit, Max: need.Max, Step: 1}
	completed := map[string]string{}
	for ctx.Err() == nil {
		var prev field.Sample
		var since int64
		var c field.Capture
		var scan string
		var fatal error
		cleared := false
		err := d.Stream(b, time.Now().UnixMicro(), math.MaxInt64, need.MaxGapUS, func(s field.Sample) bool {
			if ctx.Err() != nil {
				return false
			}
			if s.Quality != field.Good || prev.Quality != field.Good || s.Value != prev.Value || s.Sequence != prev.Sequence+1 || s.AtUS <= prev.AtUS || s.AtUS-prev.AtUS > need.MaxGapUS {
				since = s.AtUS
			}
			stable := s.Quality == field.Good && s.AtUS-since >= need.HoldUS
			prev = s
			if stable && s.Value == 0 {
				cleared = true
			}
			if s.Quality == field.Good || s.Quality == field.Dynamic {
				if s.AtUS >= p.nextUS {
					p.show(s, stable)
				}
			}
			select {
			case a = <-jobs:
				for code, id := range completed {
					if a.byScan[code] != id {
						delete(completed, code)
					}
				}
			default:
			}
			select {
			case code := <-scans:
				id := a.byScan[code]
				if id == "" || completed[code] == id || scan != "" || !cleared {
					fmt.Fprintln(os.Stderr, "scan refused: check empty scale and unique waiting job")
					break
				}
				op := field.Operation{ID: id, Slot: b.Slot, Need: need, FromUS: s.AtUS, UntilUS: s.AtUS + 30000000}
				var err error
				c, err = field.Open(op, b)
				if err != nil {
					fmt.Fprintln(os.Stderr, "scan:", err)
					break
				}
				scan = code
				fmt.Println("measuring", id)
			default:
			}
			if scan == "" {
				return true
			}
			// A stable empty scale can arm a scan but never complete a receipt.
			if s.Value == 0 && s.Quality == field.Good {
				s.Quality = field.Dynamic
			}
			if !c.Observe(s) {
				return true
			}
			result := c.Result()
			if fatal = save(dir, Target{Origin: h.URL, Tenant: h.Tenant, Scan: scan}, result); errors.Is(fatal, os.ErrExist) {
				fmt.Fprintln(os.Stderr, "already pending", result.Operation.ID)
				fatal = nil
			} else if fatal != nil {
				return false
			}
			if result.State == field.Captured {
				completed[scan] = result.Operation.ID
				fmt.Println("pending", result.Operation.ID)
			} else {
				fmt.Fprintln(os.Stderr, "manual review:", result.Reason)
			}
			cleared = false
			scan = ""
			return true
		})
		if fatal != nil {
			return fatal
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, "scale disconnected; rescan after zero:", err)
			select {
			case <-ctx.Done():
				return nil
			case <-time.After(time.Second):
			}
		}
	}
	return nil
}
