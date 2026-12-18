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
	"path/filepath"
	"strings"
	"syscall"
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
		return errors.New("expected pair, serve, execute, shadow, capture, simulate, sync, scan, label or status")
	}
	command := args[0]
	flags := flag.NewFlagSet(command, flag.ContinueOnError)
	if command == "simulate" {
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
	home := flags.String("home", "meridian-data", "directory for one paired instrument")
	interlock := flags.String("interlock", "", "local controller mode input (ready, busy or locked)")
	protocol := flags.String("protocol", "sics", "measurement protocol or actuator driver (driver/1, zpl)")
	endpoint := flags.String("endpoint", "", "serial, tcp or tls endpoint")
	deviceBaud := flags.Int("scale-baud", 9600, "device baud rate")
	var d device.Reader
	var writer, unit, function, register uint
	var sh shadowConfig
	if command == "serve" || command == "shadow" {
		flags.IntVar(&d.PollMS, "poll-ms", 50, "polling interval in milliseconds")
		flags.StringVar(&d.Topic, "topic", "", "MQTT topic")
		flags.StringVar(&d.DataSet.Publisher, "publisher", "", "OPC UA publisher")
		flags.StringVar(&d.DataSet.Field, "field", "", "OPC UA mass field in grams")
		flags.UintVar(&writer, "writer", 0, "OPC UA writer id")
		flags.UintVar(&unit, "unit", 1, "Modbus unit id")
		flags.UintVar(&function, "function", 3, "Modbus read function")
		flags.UintVar(&register, "register", 0, "Modbus grams register")
		flags.BoolVar(&d.Register.Wide, "wide", false, "two-register mass")
		flags.BoolVar(&d.Register.Signed, "signed", false, "signed register")
	}
	if command == "shadow" {
		flags.StringVar(&sh.Station, "station", "", "station identifier")
		flags.StringVar(&sh.Source, "source", "", "instrument source identifier")
		flags.StringVar(&sh.Model, "model", "", "instrument model")
		flags.StringVar(&sh.Firmware, "firmware", "", "instrument firmware version")
		flags.StringVar(&sh.Operator, "operator", "", "responsible person on site")
		flags.StringVar(&sh.ManualFile, "manual", "", "manual weigh slips JSONL")
		flags.StringVar(&sh.OutFile, "out", "", "shadow report output file")
		flags.Int64Var(&sh.StepG, "step-g", 1, "scale resolution in grams")
		flags.Int64Var(&sh.MaxG, "max-g", 10000000, "maximum capacity in grams")
		flags.Int64Var(&sh.HoldMS, "hold-ms", 300, "stability hold in milliseconds")
		flags.Int64Var(&sh.GapMS, "gap-ms", 1000, "maximum sample gap in milliseconds")
		flags.Int64Var(&sh.WindowMS, "window-ms", 30000, "capture window in milliseconds")
		flags.Int64Var(&sh.ToleranceG, "tolerance-g", 0, "allowed absolute difference in grams")
	}
	jobFile := flags.String("job", "", "offline capture fixture")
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
	h := Host{URL: strings.TrimSuffix(*host, "/"), Tenant: *tenant}
	dir := filepath.Join(*home, "pending")
	link := filepath.Join(*home, "link.json")
	switch command {
	case "execute":
		if *interlock == "" || *endpoint == "" {
			return errors.New("execute requires -endpoint and -interlock")
		}
		if *protocol != "driver/1" && *protocol != "zpl" {
			return errors.New("choose -protocol driver/1 or zpl")
		}
	case "serve", "shadow":
		if writer > 65535 || register > 65535 || unit > 255 || function > 255 || *endpoint == "" {
			return errors.New("invalid instrument settings")
		}
		d.Protocol, d.Endpoint, d.Baud = *protocol, *endpoint, *deviceBaud
		d.DataSet.Writer = uint16(writer)
		d.Register.Unit, d.Register.Function, d.Register.Address = byte(unit), byte(function), uint16(register)
	}
	switch command {
	case "sync", "serve", "execute":
		raw, err := os.ReadFile(link)
		if err == nil {
			if err = json.Unmarshal(raw, &h); err != nil {
				return err
			}
			if err = h.validate(); err != nil {
				return err
			}
			if h.Binding == "" || h.Token == "" {
				return errors.New("missing paired channel")
			}
			if command == "sync" {
				return h.sync(dir)
			}
		} else if !os.IsNotExist(err) || command == "sync" {
			return err
		}
	case "status":
		files, err := os.ReadDir(dir)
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
			if strings.HasPrefix(f.Name(), ".writing-") || strings.HasPrefix(f.Name(), "active-") || strings.HasPrefix(f.Name(), "damaged-") || strings.HasPrefix(f.Name(), "partial-") {
				partial++
			}
		}
		fmt.Printf("pending=%d review=%d partial=%d entries=%d limit=%d\n", pending, review, partial, len(files), maxEntries)
		return nil
	case "pair", "shadow", "capture", "scan", "label":
	default:
		return errors.New("unknown command")
	}
	if command == "shadow" {
		sh.Home, sh.Host, sh.Tenant, sh.Reader = *home, *host, *tenant, d
		var input io.Reader = os.Stdin
		if *address != "" {
			scannerConn, err := device.Connect(*address, *baud, time.Now().Add(30*time.Second))
			if err != nil {
				return err
			}
			defer scannerConn.Close()
			if err = scannerConn.SetDeadline(time.Time{}); err != nil {
				return err
			}
			input = scannerConn
		}
		return runShadow(sh, bufio.NewReader(input))
	}
	var j Job
	if command == "capture" {
		f, err := os.Open(*jobFile)
		if err != nil {
			return err
		}
		defer f.Close()
		dec := json.NewDecoder(f)
		dec.DisallowUnknownFields()
		if err = dec.Decode(&j); err != nil {
			return err
		}
		if dec.Decode(new(any)) != io.EOF || j.Target.Scan == "" {
			return errors.New("expected one scan assignment")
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
		if command == "serve" || command == "execute" {
			deadline = time.Time{}
		}
		if err = scanner.SetDeadline(deadline); err != nil {
			return err
		}
		input = scanner
	}
	scanner := bufio.NewReader(input)
	if command == "pair" || (command == "serve" || command == "execute") && h.Token == "" {
		var err error
		if err = h.validate(); err != nil {
			return err
		}
		if err = os.MkdirAll(*home, 0700); err != nil {
			return err
		}
		if _, err = os.Stat(link); !os.IsNotExist(err) {
			return errors.New("use a fresh home for each assignment")
		}
		fmt.Fprintln(os.Stderr, "scan pairing code")
		code, err := device.Scan(scanner)
		if err != nil {
			return err
		}
		body, _ := json.Marshal(map[string]string{"tenant": h.Tenant, "code": code})
		var answer struct{ Credential string }
		if err = h.request("/v1/field/claim", body, &answer); err != nil {
			return err
		}
		h.Token = answer.Credential
		a, err := h.poll()
		if err != nil {
			return err
		}
		h.Binding = a.Binding
		h.Incidents = a.Incidents
		if a.Capability != "" {
			h.Source, h.Capability = a.Source, a.Capability
		} else if err = os.MkdirAll(dir, 0700); err != nil {
			return err
		}
		if err = publish(*home, "link.json", h); err != nil {
			return err
		}
		fmt.Println("paired", a.Station, a.Source, a.Binding)
		if command == "pair" {
			return nil
		}
	}
	if command == "execute" {
		if h.Capability == "" || h.Source == "" {
			return errors.New("execute requires an actuator pairing")
		}
		a := device.Actuator{Source: h.Source, Capability: h.Capability, Interlock: *interlock, Endpoint: *endpoint, Baud: *deviceBaud}
		if *protocol == "zpl" {
			if a.Capability != "label.print/1" {
				return errors.New("ZPL needs the label printing capability")
			}
			a.Encode = func(p device.Permit) ([]byte, error) { return device.Label(p.Serial) }
		}
		return h.execute(scanner, a)
	}
	if command == "serve" {
		if h.Capability != "" {
			return errors.New("actuator requires execute")
		}
		if err := h.recover(dir); err != nil {
			return err
		}
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		return h.serve(ctx, dir, d, scanner)
	}
	code, err := device.Scan(scanner)
	if err != nil {
		return err
	}
	switch command {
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
		h.Token = os.Getenv("MERIDIAN_TOKEN")
		if h.Token == "" {
			return errors.New("missing preview token")
		}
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
	if err = json.NewEncoder(os.Stdout).Encode(r); err != nil {
		return err
	}
	if r.State != field.Captured {
		return fmt.Errorf("manual review: %s", r.Reason)
	}
	return nil
}
