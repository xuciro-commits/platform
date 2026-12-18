package partner

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"strings"
	"sync"
	"time"
)

type TSPLConfig struct {
	Upstream   string
	Source     string
	Capability string
	Firmware   FirmwareRange
}

type permit struct {
	Source     string `json:"source"`
	Capability string `json:"capability"`
	Serial     string `json:"serial"`
	Expires    int64  `json:"expires"`
	Work       string `json:"work"`
}

type outcome struct {
	State  string `json:"state"`
	Reason string `json:"reason,omitempty"`
	Serial string `json:"serial"`
}

func EncodeTSPLLabel(serial string) ([]byte, error) {
	if len(serial) == 0 || len(serial) > 26 {
		return nil, errors.New("invalid label serial length")
	}
	for _, c := range serial {
		if !(c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-' || c == '_') {
			return nil, errors.New("unsupported TSPL serial character")
		}
	}
	script := fmt.Sprintf("SIZE 60 mm,40 mm\r\nCLS\r\nBARCODE 40,40,\"128\",90,1,0,2,2,\"%s\"\r\nPRINT 1,1\r\n", serial)
	return []byte(script), nil
}

func mapTSPLStatus(code string) string {
	switch strings.TrimSpace(code) {
	case "00":
		return "ready"
	case "01":
		return "head_open"
	case "02":
		return "paper_jam"
	case "04":
		return "out_of_paper"
	case "20":
		return "busy"
	default:
		return "fault"
	}
}

func ServeTSPL(ctx context.Context, ln net.Listener, cfg TSPLConfig) error {
	if cfg.Source == "" {
		return errors.New("TSPL partner driver requires -source")
	}
	if cfg.Capability == "" {
		cfg.Capability = "label.print/1"
	}
	conn, _, _, err := openTSPL(cfg, time.Now().Add(2*time.Second))
	if err != nil {
		return err
	}
	conn.Close()
	go func() {
		<-ctx.Done()
		_ = ln.Close()
	}()
	var active sync.Mutex
	for {
		client, err := ln.Accept()
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
		go handleTSPLSession(client, cfg, &active)
	}
}

func openTSPL(cfg TSPLConfig, deadline time.Time) (net.Conn, *bufio.Reader, string, error) {
	timeout := time.Until(deadline)
	if timeout <= 0 {
		return nil, nil, "", errors.New("expired")
	}
	conn, err := dialUpstream(cfg.Upstream, min(timeout, 2*time.Second))
	if err != nil {
		return nil, nil, "", err
	}
	_ = conn.SetDeadline(deadline)
	if _, err := conn.Write([]byte("~!T\r\n")); err != nil {
		conn.Close()
		return nil, nil, "", err
	}
	r := bufio.NewReader(conn)
	banner, err := r.ReadString('\n')
	if err != nil {
		conn.Close()
		return nil, nil, "", err
	}
	if _, _, err := cfg.Firmware.Check(banner); err != nil {
		conn.Close()
		return nil, nil, "", err
	}
	status, err := queryTSPLStatus(conn, r)
	if err != nil {
		conn.Close()
		return nil, nil, "", err
	}
	return conn, r, status, nil
}

func queryTSPLStatus(conn net.Conn, r *bufio.Reader) (string, error) {
	if _, err := conn.Write([]byte("~!S\r\n")); err != nil {
		return "", err
	}
	line, err := r.ReadString('\n')
	if err != nil {
		return "", err
	}
	return mapTSPLStatus(line), nil
}

func handleTSPLSession(client net.Conn, cfg TSPLConfig, active *sync.Mutex) {
	defer client.Close()
	_ = client.SetDeadline(time.Now().Add(6 * time.Second))
	in := bufio.NewReader(client)
	out := json.NewEncoder(client)
	line, err := in.ReadBytes('\n')
	if err != nil {
		return
	}
	var prep struct {
		Prepare    string `json:"prepare"`
		Source     string `json:"source"`
		Capability string `json:"capability"`
		Expires    int64  `json:"expires"`
	}
	if json.Unmarshal(line, &prep) != nil || prep.Prepare == "" {
		return
	}
	until := time.UnixMicro(prep.Expires)
	if prep.Source != cfg.Source || prep.Capability != cfg.Capability || !time.Now().Before(until) {
		_ = out.Encode(outcome{State: "locked", Serial: prep.Prepare})
		return
	}
	if !active.TryLock() {
		_ = out.Encode(outcome{State: "busy", Serial: prep.Prepare})
		return
	}
	defer active.Unlock()
	_ = client.SetDeadline(until)
	printer, pr, status, err := openTSPL(cfg, until)
	if err != nil {
		_ = out.Encode(outcome{State: "unavailable", Serial: prep.Prepare})
		return
	}
	defer printer.Close()
	if status != "ready" {
		_ = out.Encode(outcome{State: status, Serial: prep.Prepare})
		return
	}
	if out.Encode(outcome{State: "ready", Serial: prep.Prepare}) != nil {
		return
	}
	cmdLine, err := in.ReadBytes('\n')
	if err != nil {
		return
	}
	var cmd struct {
		Execute permit `json:"execute"`
	}
	if json.Unmarshal(cmdLine, &cmd) != nil {
		return
	}
	p := cmd.Execute
	if p.Serial != prep.Prepare || p.Source != cfg.Source || p.Capability != cfg.Capability || p.Work == "" || !time.Now().Before(until) {
		_ = out.Encode(outcome{State: "void", Reason: "invalid or expired permit", Serial: prep.Prepare})
		return
	}
	script, err := EncodeTSPLLabel(p.Serial)
	if err != nil {
		_ = out.Encode(outcome{State: "void", Reason: err.Error(), Serial: p.Serial})
		return
	}
	// Re-check physical printer status immediately before emitting TSPL2 print bytes.
	status, err = queryTSPLStatus(printer, pr)
	if err != nil || status != "ready" || !time.Now().Before(until) {
		reason := status
		if reason == "" {
			reason = "printer unavailable"
		}
		_ = out.Encode(outcome{State: "void", Reason: reason, Serial: p.Serial})
		return
	}
	if _, err := printer.Write(script); err != nil {
		// Once print bytes begin leaving, silence forces Meridian into unknown/inspect.
		return
	}
	ack, err := pr.ReadString('\n')
	if err != nil || !time.Now().Before(until) {
		return
	}
	ack = strings.TrimSpace(ack)
	if reason, ok := strings.CutPrefix(ack, "VOID "); ok {
		_ = out.Encode(outcome{State: "void", Reason: strings.TrimSpace(reason), Serial: p.Serial})
		return
	}
	if ack == "OK "+p.Serial {
		_ = out.Encode(outcome{State: "done", Reason: "tspl2 printed", Serial: p.Serial})
	}
	// Any mismatched or late receipt (e.g. OK <old-serial>) closes without a
	// matching reply so Meridian marks the execution unknown for physical check.
}
