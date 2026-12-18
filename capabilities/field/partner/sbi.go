package partner

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"
)

type SBIConfig struct {
	Upstream  string
	Source    string
	ScaleUnit string
	PollMS    int
	Firmware  FirmwareRange
}

// ParseSBI decodes one Sartorius / Minebea Intec SBI response line into the
// requested target unit. SBI omits the unit token while the platter is moving
// and emits H, L or E frames on overload, underload or hardware fault.
func ParseSBI(line, defaultScaleUnit, targetUnit string) (int64, bool, error) {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" || strings.HasPrefix(trimmed, "E") {
		return 0, false, errors.New("SBI fault or empty frame")
	}
	fields := strings.Fields(trimmed)
	if len(fields) > 0 && (fields[0] == "G" || fields[0] == "N" || fields[0] == "T") {
		fields = fields[1:]
	}
	if len(fields) == 0 {
		return 0, false, errors.New("SBI missing weight")
	}
	sign := ""
	if fields[0] == "+" || fields[0] == "-" {
		sign = fields[0]
		fields = fields[1:]
	}
	if len(fields) == 0 || fields[0] == "H" || fields[0] == "L" {
		return 0, false, errors.New("SBI overload or underload")
	}
	numText := sign + fields[0]
	stable := false
	fromUnit := defaultScaleUnit
	if len(fields) == 2 {
		fromUnit = fields[1]
		stable = true
	} else if len(fields) > 2 {
		return 0, false, errors.New("extra SBI fields")
	}
	if fromUnit == "" {
		return 0, false, errors.New("missing SBI scale unit")
	}
	value, err := convertMassExact(numText, fromUnit, targetUnit)
	return value, stable, err
}

func convertMassExact(raw, from, to string) (int64, error) {
	shift := 0
	if from != to {
		switch {
		case from == "kg" && to == "g", from == "g" && to == "mg":
			shift = 3
		case from == "kg" && to == "mg":
			shift = 6
		default:
			return 0, fmt.Errorf("SBI unit mismatch %s -> %s", from, to)
		}
	}
	whole, frac, dot := strings.Cut(raw, ".")
	digits := whole
	if len(digits) > 0 && (digits[0] == '+' || digits[0] == '-') {
		digits = digits[1:]
	}
	if digits == "" || dot && frac == "" {
		return 0, errors.New("invalid SBI number")
	}
	for _, part := range []string{digits, frac} {
		for _, c := range part {
			if c < '0' || c > '9' {
				return 0, errors.New("invalid SBI digit")
			}
		}
	}
	frac = strings.TrimRight(frac, "0")
	if len(frac) > shift {
		return 0, errors.New("SBI reading below target unit resolution")
	}
	return strconv.ParseInt(whole+frac+"000000"[:shift-len(frac)], 10, 64)
}

func ServeSBI(ctx context.Context, ln net.Listener, cfg SBIConfig) error {
	if cfg.Source == "" {
		return errors.New("SBI partner driver requires -source")
	}
	if cfg.ScaleUnit == "" {
		cfg.ScaleUnit = "kg"
	}
	if cfg.PollMS <= 0 {
		cfg.PollMS = 20
	}
	// Verify scale firmware before accepting any Meridian stream.
	if _, _, err := probeSBI(cfg); err != nil {
		return err
	}
	go func() {
		<-ctx.Done()
		_ = ln.Close()
	}()
	for {
		client, err := ln.Accept()
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
		go handleSBIStream(ctx, client, cfg)
	}
}

func probeSBI(cfg SBIConfig) (net.Conn, *bufio.Reader, error) {
	conn, err := dialUpstream(cfg.Upstream, 2*time.Second)
	if err != nil {
		return nil, nil, err
	}
	if _, err := conn.Write([]byte("\x1bx9_\r\n")); err != nil {
		conn.Close()
		return nil, nil, err
	}
	r := bufio.NewReader(conn)
	banner, err := r.ReadString('\n')
	if err != nil {
		conn.Close()
		return nil, nil, err
	}
	if _, _, err := cfg.Firmware.Check(banner); err != nil {
		conn.Close()
		return nil, nil, err
	}
	return conn, r, nil
}

func handleSBIStream(ctx context.Context, client net.Conn, cfg SBIConfig) {
	defer client.Close()
	_ = client.SetReadDeadline(time.Now().Add(5 * time.Second))
	line, err := bufio.NewReader(client).ReadString('\n')
	if err != nil {
		return
	}
	parts := strings.Fields(strings.TrimRight(line, "\r\n"))
	if len(parts) != 5 || parts[0] != "meridian/1" || parts[1] != "measure.mass/1" || parts[3] != cfg.Source || parts[4] == "" {
		return
	}
	targetUnit := parts[2]
	if targetUnit != "g" && targetUnit != "mg" {
		return
	}
	_ = client.SetReadDeadline(time.Time{})
	scale, reader, err := probeSBI(cfg)
	if err != nil {
		return
	}
	defer scale.Close()
	interval := time.Duration(cfg.PollMS) * time.Millisecond
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	var seq uint64
	var lastAt int64
	for {
		_ = scale.SetDeadline(time.Now().Add(max(500*time.Millisecond, 4*interval)))
		if _, err := scale.Write([]byte("\x1bP\r\n")); err != nil {
			return
		}
		frame, err := reader.ReadString('\n')
		if err != nil {
			return
		}
		value, stable, err := ParseSBI(frame, cfg.ScaleUnit, targetUnit)
		if err != nil {
			return
		}
		now := time.Now().UnixMicro()
		if now <= lastAt {
			now = lastAt + 1
		}
		lastAt = now
		seq++
		state := "dynamic"
		if stable {
			state = "stable"
		}
		_ = client.SetWriteDeadline(time.Now().Add(time.Second))
		if _, err := fmt.Fprintf(client, "%d,%d,%d,%s,%s\n", seq, now, value, targetUnit, state); err != nil {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
