// Field-partner runs independent second-brand drivers (Minebea/Sartorius SBI
// scales and TSC TSPL2 label controllers) over Meridian's public driver/1 wire
// contracts without importing platform host or business package definitions.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net"
	"os"
	"os/signal"
	"syscall"

	"platformfield/partner"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "field-partner:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		return errors.New("expected selftest, sbi, tspl, activate or rollback")
	}
	cmd := args[0]
	flags := flag.NewFlagSet(cmd, flag.ContinueOnError)
	switch cmd {
	case "selftest":
		if err := flags.Parse(args[1:]); err != nil {
			return err
		}
		report, err := partner.RunSelfTest()
		if err != nil {
			return err
		}
		return json.NewEncoder(os.Stdout).Encode(report)
	case "activate":
		state := flags.String("state", "", "partner state directory")
		file := flags.String("profile", "", "candidate profile JSON")
		if err := flags.Parse(args[1:]); err != nil {
			return err
		}
		if *state == "" || *file == "" {
			return errors.New("activate requires -state and -profile")
		}
		raw, err := os.ReadFile(*file)
		if err != nil {
			return err
		}
		var p partner.Profile
		if err := json.Unmarshal(raw, &p); err != nil {
			return err
		}
		model, ver, err := partner.Activate(*state, p)
		if err != nil {
			return err
		}
		return json.NewEncoder(os.Stdout).Encode(map[string]any{"active": true, "model": model, "firmware": ver.String(), "source": p.Source})
	case "rollback":
		state := flags.String("state", "", "partner state directory")
		if err := flags.Parse(args[1:]); err != nil {
			return err
		}
		if *state == "" {
			return errors.New("rollback requires -state")
		}
		p, model, ver, err := partner.Rollback(*state)
		if err != nil {
			return err
		}
		return json.NewEncoder(os.Stdout).Encode(map[string]any{"rolledBack": true, "model": model, "firmware": ver.String(), "source": p.Source, "pollMs": p.PollMS})
	case "sbi":
		listen := flags.String("listen", "127.0.0.1:0", "driver/1 listen address")
		upstream := flags.String("upstream", "", "SBI scale tcp://host:port")
		source := flags.String("source", "", "configured binding source")
		scaleUnit := flags.String("scale-unit", "kg", "native SBI scale unit")
		pollMS := flags.Int("poll-ms", 20, "SBI polling interval in ms")
		minFW := flags.String("min-fw", "2.2.0", "minimum certified firmware")
		maxFW := flags.String("max-fw", "3.0.0", "maximum certified firmware (exclusive)")
		if err := flags.Parse(args[1:]); err != nil {
			return err
		}
		rng, err := partner.ParseRange(*minFW, *maxFW)
		if err != nil {
			return err
		}
		ln, err := net.Listen("tcp", *listen)
		if err != nil {
			return err
		}
		defer ln.Close()
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		fmt.Println("listening", ln.Addr().String())
		return partner.ServeSBI(ctx, ln, partner.SBIConfig{Upstream: *upstream, Source: *source, ScaleUnit: *scaleUnit, PollMS: *pollMS, Firmware: rng})
	case "tspl":
		listen := flags.String("listen", "127.0.0.1:0", "driver/1 actuator listen address")
		upstream := flags.String("upstream", "", "TSPL2 printer tcp://host:port")
		source := flags.String("source", "", "configured endpoint device source")
		capability := flags.String("capability", "label.print/1", "actuator capability")
		minFW := flags.String("min-fw", "7.20.0", "minimum certified firmware")
		maxFW := flags.String("max-fw", "8.0.0", "maximum certified firmware (exclusive)")
		if err := flags.Parse(args[1:]); err != nil {
			return err
		}
		rng, err := partner.ParseRange(*minFW, *maxFW)
		if err != nil {
			return err
		}
		ln, err := net.Listen("tcp", *listen)
		if err != nil {
			return err
		}
		defer ln.Close()
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		fmt.Println("listening", ln.Addr().String())
		return partner.ServeTSPL(ctx, ln, partner.TSPLConfig{Upstream: *upstream, Source: *source, Capability: *capability, Firmware: rng})
	default:
		return errors.New("unknown partner command")
	}
}
