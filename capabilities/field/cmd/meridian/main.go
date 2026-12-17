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
		return errors.New("expected pair, serve, execute, capture, simulate, sync, scan, label or status")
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
	home := flags.String("home", "meridian-data", "directory for one paired instrument")
	interlock := flags.String("interlock", "", "local controller mode input (ready, busy or locked)")
	var d device.Reader
	flags.StringVar(&d.Protocol, "protocol", "sics", "scale protocol")
	flags.StringVar(&d.Endpoint, "endpoint", "", "serial, tcp or tls endpoint")
	flags.IntVar(&d.PollMS, "poll-ms", 50, "polling interval in milliseconds")
	flags.IntVar(&d.Baud, "scale-baud", 9600, "scale baud rate")
	flags.StringVar(&d.Topic, "topic", "", "MQTT topic")
	flags.StringVar(&d.DataSet.Publisher, "publisher", "", "OPC UA publisher")
	flags.StringVar(&d.DataSet.Field, "field", "", "OPC UA mass field in grams")
	var writer, unit, function, register uint
	flags.UintVar(&writer, "writer", 0, "OPC UA writer id")
	flags.UintVar(&unit, "unit", 1, "Modbus unit id")
	flags.UintVar(&function, "function", 3, "Modbus read function")
	flags.UintVar(&register, "register", 0, "Modbus grams register")
	flags.BoolVar(&d.Register.Wide, "wide", false, "two-register mass")
	flags.BoolVar(&d.Register.Signed, "signed", false, "signed register")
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
	switch args[0] {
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
			if args[0] == "sync" {
				return h.sync(dir)
			}
			if err = h.recover(dir); err != nil {
				return err
			}
		} else if !os.IsNotExist(err) || args[0] == "sync" {
			return err
		}
		if writer > 65535 || register > 65535 || unit > 255 || function > 255 || d.Endpoint == "" {
			return errors.New("invalid instrument settings")
		}
		d.DataSet.Writer = uint16(writer)
		d.Register.Unit, d.Register.Function, d.Register.Address = byte(unit), byte(function), uint16(register)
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
	case "pair", "capture", "scan", "label":
	default:
		return errors.New("unknown command")
	}
	var j Job
	if args[0] == "capture" {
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
		if args[0] == "serve" || args[0] == "execute" {
			deadline = time.Time{}
		}
		if err = scanner.SetDeadline(deadline); err != nil {
			return err
		}
		input = scanner
	}
	scanner := bufio.NewReader(input)
	if args[0] == "pair" || (args[0] == "serve" || args[0] == "execute") && h.Token == "" {
		var err error
		if err = h.validate(); err != nil {
			return err
		}
		if err = os.MkdirAll(dir, 0700); err != nil {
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
		h.Source, h.Capability = a.Source, a.Capability
		if err = publish(*home, "link.json", h); err != nil {
			return err
		}
		fmt.Println("paired", a.Station, a.Source, a.Binding)
		if args[0] == "pair" {
			return nil
		}
	}
	if args[0] == "execute" {
		if *interlock == "" || h.Capability == "" || h.Source == "" {
			return errors.New("requires an actuator pairing and -interlock")
		}
		a := device.Actuator{Source: h.Source, Capability: h.Capability, Interlock: *interlock, Endpoint: d.Endpoint, Baud: d.Baud}
		if d.Protocol == "zpl" {
			if a.Capability != "label.print/1" {
				return errors.New("ZPL needs the label printing capability")
			}
			a.Encode = func(p device.Permit) ([]byte, error) { return device.Label(p.Serial) }
		} else if d.Protocol != "driver/1" {
			return errors.New("choose -protocol driver/1 or zpl")
		}
		return h.execute(scanner, a)
	}
	if args[0] == "serve" && h.Capability != "" {
		return errors.New("actuator requires execute")
	}
	if args[0] == "serve" {
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		return h.serve(ctx, dir, d, scanner)
	}
	code, err := device.Scan(scanner)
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
