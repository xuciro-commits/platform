// Meridian captures one authorized work item at a time. It never dispatches
// device commands when flushing the local measurement outbox.
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"time"

	"platformfield"
	"platformfield/device"
)

type Job struct {
	Operation  field.Operation `json:"operation"`
	Binding    field.Binding   `json:"binding"`
	Reader     device.Reader   `json:"reader"`
	Target     Target          `json:"target"`
	DurationMS int             `json:"durationMs,omitempty"`
}

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "meridian:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		return errors.New("expected prepare, capture, simulate, sync, scan, label or status")
	}
	flags := flag.NewFlagSet(args[0], flag.ContinueOnError)
	if args[0] == "simulate" {
		scenario := flags.String("scenario", "normal", "normal, gap, clock, changed, drift")
		value := flags.Int64("grams", 50000, "virtual reading in grams")
		if err := flags.Parse(args[1:]); err != nil {
			return err
		}
		if flags.NArg() != 0 {
			return errors.New("unexpected simulation arguments")
		}
		slot := field.Slot{Station: "demo", Purpose: "net"}
		need := field.Requirement{Contract: "measure.mass/1", Unit: "g", Max: 100000, MaxStep: 1, HoldUS: 300000, MaxGapUS: 100000}
		op := field.Operation{ID: "simulation", Slot: slot, FromUS: 1, UntilUS: 30000001, Need: need}
		b := field.Binding{ID: 1, Slot: slot, Source: "virtual", Generation: "simulation", FromUS: 1, Contract: need.Contract, Unit: need.Unit, Max: need.Max, Step: 1}
		result, err := device.Simulate(op, b, *value, *scenario)
		if err != nil {
			return err
		}
		return json.NewEncoder(os.Stdout).Encode(struct {
			Simulation bool         `json:"simulation"`
			Result     field.Result `json:"result"`
		}{true, result})
	}
	observe := flags.String("observe", "", "authorized display-only observation name")
	watch := flags.Bool("watch", false, "keep checking the evidence directory after sync")
	stationFile := flags.String("station", "", "local station profile to resolve from the host")
	jobFile := flags.String("job", "", "path to the assigned operation")
	dir := flags.String("pending", "", "dedicated local evidence directory (omit for observation only)")
	host := flags.String("host", "", "Xirang HTTPS origin")
	tenant := flags.String("tenant", "", "workspace identifier")
	address := flags.String("scanner", "", "scanner endpoint (default: standard input)")
	baud := flags.Int("baud", 9600, "scanner baud rate, 8N1")
	if err := flags.Parse(args[1:]); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return errors.New("unexpected positional arguments")
	}
	h := Host{URL: strings.TrimSuffix(*host, "/"), Tenant: *tenant, Token: os.Getenv("MERIDIAN_TOKEN")}
	if *stationFile != "" && *jobFile != "" {
		return errors.New("choose station or job, not both")
	}
	if *watch && args[0] != "sync" {
		return errors.New("watch requires sync")
	}
	switch args[0] {
	case "sync":
		if *dir == "" {
			return errors.New("sync requires -pending")
		}

		if *watch {
			ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
			defer stop()
			return h.watch(ctx, *dir, 2*time.Second)
		}
		return h.sync(*dir)
	case "status":
		if *dir == "" {
			return errors.New("status requires -pending")
		}
		files, err := os.ReadDir(*dir)
		if err != nil {
			return err
		}
		var pending, partial, review int
		for _, f := range files {
			if strings.HasPrefix(f.Name(), "field-") {
				pending++
			}
			if strings.HasPrefix(f.Name(), "review-") {
				review++
			}
			if strings.HasPrefix(f.Name(), ".writing-") {
				partial++
			}
		}
		fmt.Printf("pending=%d review=%d partial=%d entries=%d limit=%d\n", pending, review, partial, len(files), maxEntries)
		return nil
	case "prepare", "capture", "scan", "label":
	default:
		return errors.New("unknown command")
	}
	var j Job
	if args[0] == "capture" || args[0] == "prepare" {
		var station Station
		var into any = &j
		path := *jobFile
		if *stationFile != "" {
			path, into = *stationFile, &station
		}
		if args[0] == "prepare" && *stationFile == "" {
			return errors.New("prepare requires -station")
		}
		f, err := os.Open(path)
		if err != nil {
			return err
		}
		defer f.Close()
		dec := json.NewDecoder(f)
		dec.DisallowUnknownFields()
		if err = dec.Decode(into); err != nil {
			return err
		}
		if dec.Decode(new(any)) != io.EOF {
			return errors.New("expected exactly one job")
		}
		if *stationFile != "" {
			j, err = h.prepare(station)
			if err != nil {
				return err
			}
			if args[0] == "prepare" {
				return json.NewEncoder(os.Stdout).Encode(j)
			}
		}
		if j.Target.Scan == "" {
			return errors.New("expected an assigned scan")
		}
		if *dir != "" && (j.Target.Tenant == "" || j.Target.Principal == "" || j.Target.Revision <= 0 || j.Target.Type == "" || j.Target.Action == "" || j.Target.ScanField == "") {
			return errors.New("missing submission identity, revision or field mapping")
		}
	}
	var input io.Reader = os.Stdin
	if *address != "" {
		deadline := time.Now().Add(30 * time.Second)
		scanner, err := device.Connect(*address, *baud, deadline)
		if err != nil {
			return err
		}
		defer scanner.Close()
		if err = scanner.SetDeadline(deadline); err != nil {
			return err
		}
		input = scanner
	}
	code, err := device.Scan(bufio.NewReader(input))
	if err != nil {
		return err
	}
	switch args[0] {
	case "scan":
		fmt.Println(code)
		return nil
	case "label":
		label, err := device.Label(code)
		if err != nil {
			return err
		}
		_, err = os.Stdout.Write(label)
		return err
	}
	if code != j.Target.Scan {
		return errors.New("scanned identity does not match this operation")
	}
	if j.DurationMS != 0 {
		if j.Operation.FromUS != 0 || j.Operation.UntilUS != 0 || j.DurationMS < 1 || j.DurationMS > 3600000 {
			return errors.New("use either absolute operation times or a scan window of up to one hour")
		}
		j.Operation.FromUS = time.Now().UnixMicro()
		j.Operation.UntilUS = j.Operation.FromUS + int64(j.DurationMS)*1000
	}
	if *observe != "" {
		if err := h.validate(); err != nil {
			return err
		}
		if h.Tenant != j.Target.Tenant || j.Target.Origin != "" && j.Target.Origin != h.URL {
			return errors.New("display origin or tenant mismatch")
		}
		defer h.preview(&j, *observe)()
	}
	r, err := j.Reader.Capture(j.Operation, j.Binding)
	if err != nil {
		return err
	}
	if *dir != "" {
		if err = save(*dir, j.Target, r); err != nil {
			return err
		}
	}
	if err = json.NewEncoder(os.Stdout).Encode(r); err != nil {
		return err
	}
	if r.State != field.Captured {
		return fmt.Errorf("manual review: %s", r.Reason)
	}
	return nil
}
