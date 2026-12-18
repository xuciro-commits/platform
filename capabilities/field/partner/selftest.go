package partner

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"
)

type SelfTestReport struct {
	BrandScale   string   `json:"brandScale"`
	BrandPrinter string   `json:"brandPrinter"`
	FirmwareGate bool     `json:"firmwareGate"`
	RollbackGate bool     `json:"rollbackGate"`
	Checks       []string `json:"checks"`
}

func RunSelfTest() (SelfTestReport, error) {
	var report SelfTestReport
	sbiRange, err := ParseRange("2.2.0", "3.0.0")
	if err != nil {
		return report, err
	}
	tsplRange, err := ParseRange("7.20.0", "8.0.0")
	if err != nil {
		return report, err
	}

	// 1. Simulated Minebea/Sartorius SBI scale.
	var sbiFW atomic.Value
	sbiFW.Store("Minebea-Combics,FW 2.1.9")
	var sbiFrame atomic.Value
	sbiFrame.Store("N +   1000.00   ")
	scaleLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return report, err
	}
	defer scaleLn.Close()
	go func() {
		for {
			c, err := scaleLn.Accept()
			if err != nil {
				return
			}
			go func(conn net.Conn) {
				defer conn.Close()
				r := bufio.NewReader(conn)
				for {
					cmd, err := r.ReadString('\n')
					if err != nil {
						return
					}
					switch cmd {
					case "\x1bx9_\r\n":
						_, _ = fmt.Fprintf(conn, "%s\r\n", sbiFW.Load().(string))
					case "\x1bP\r\n":
						_, _ = fmt.Fprintf(conn, "%s\r\n", sbiFrame.Load().(string))
					default:
						return
					}
				}
			}(c)
		}
	}()

	scaleUpstream := "tcp://" + scaleLn.Addr().String()
	// Firmware below 2.2.0 must be rejected before opening driver/1.
	badLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return report, err
	}
	if err := ServeSBI(context.Background(), badLn, SBIConfig{Upstream: scaleUpstream, Source: "B2/scale", ScaleUnit: "kg", PollMS: 10, Firmware: sbiRange}); err == nil {
		badLn.Close()
		return report, errors.New("accepted uncertified SBI firmware 2.1.9")
	}
	badLn.Close()
	sbiFW.Store("Minebea-Combics,FW 2.4.1")
	report.BrandScale = "Minebea-Combics (SBI FW 2.4.1)"
	report.Checks = append(report.Checks, "sbi_firmware_range")

	// Atomic activate + reject incompatible 3.0.2 upgrade + rollback verification.
	stateDir, err := os.MkdirTemp("", "partner-state-")
	if err != nil {
		return report, err
	}
	defer os.RemoveAll(stateDir)
	goodProfile := Profile{Role: "sbi", Brand: "Minebea-Intec", Source: "B2/scale", Listen: "127.0.0.1:0", Upstream: scaleUpstream, ScaleUnit: "kg", PollMS: 10, MinFirmware: "2.2.0", MaxFirmware: "3.0.0"}
	if _, _, err := Activate(stateDir, goodProfile); err != nil {
		return report, err
	}
	sbiFW.Store("Minebea-Combics,FW 3.0.2")
	if _, _, err := Activate(stateDir, goodProfile); err == nil {
		return report, errors.New("accepted uncertified major SBI firmware 3.0.2")
	}
	sbiFW.Store("Minebea-Combics,FW 2.5.0")
	nextProfile := goodProfile
	nextProfile.PollMS = 15
	if _, _, err := Activate(stateDir, nextProfile); err != nil {
		return report, err
	}
	rolled, _, _, err := Rollback(stateDir)
	if err != nil || rolled.PollMS != 10 {
		return report, fmt.Errorf("rollback failed: %+v %v", rolled, err)
	}
	if _, err := os.Stat(filepath.Join(stateDir, "current.json")); err != nil {
		return report, err
	}
	report.FirmwareGate = true
	report.RollbackGate = true
	report.Checks = append(report.Checks, "atomic_upgrade_and_rollback")

	// Verify driver/1 dynamic -> stable transition & overload termination.
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	sbiDriverLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return report, err
	}
	defer sbiDriverLn.Close()
	go func() {
		_ = ServeSBI(ctx, sbiDriverLn, SBIConfig{Upstream: scaleUpstream, Source: "B2/scale", ScaleUnit: "kg", PollMS: 10, Firmware: sbiRange})
	}()
	stream, err := net.DialTimeout("tcp", sbiDriverLn.Addr().String(), time.Second)
	if err != nil {
		return report, err
	}
	defer stream.Close()
	_ = stream.SetDeadline(time.Now().Add(2 * time.Second))
	if _, err := io.WriteString(stream, "meridian/1 measure.mass/1 g B2/scale WP-B2\n"); err != nil {
		return report, err
	}
	sr := bufio.NewReader(stream)
	first, err := sr.ReadString('\n')
	if err != nil || !strings.HasSuffix(strings.TrimSpace(first), ",1000000,g,dynamic") {
		return report, fmt.Errorf("expected dynamic 1000000 g SBI frame, got %q (%v)", first, err)
	}
	sbiFrame.Store("N +   1000.00 kg")
	var gotStable bool
	for range 5 {
		line, err := sr.ReadString('\n')
		if err != nil {
			return report, err
		}
		if strings.HasSuffix(strings.TrimSpace(line), ",1000000,g,stable") {
			gotStable = true
			break
		}
	}
	if !gotStable {
		return report, errors.New("SBI driver did not transition to stable")
	}
	sbiFrame.Store("+     H       ")
	var closedOnOverload bool
	for range 4 {
		if _, err := sr.ReadString('\n'); err != nil {
			closedOnOverload = true
			break
		}
	}
	if !closedOnOverload {
		return report, errors.New("SBI driver must terminate stream on overload")
	}
	report.Checks = append(report.Checks, "sbi_dynamic_stable_and_overload")

	// 2. Simulated TSC TSPL2 printer controller.
	var printerStatus atomic.Value
	printerStatus.Store("00")
	var dropAck atomic.Bool
	var prints atomic.Int32
	printerLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return report, err
	}
	defer printerLn.Close()
	go func() {
		for {
			c, err := printerLn.Accept()
			if err != nil {
				return
			}
			go func(conn net.Conn) {
				defer conn.Close()
				r := bufio.NewReader(conn)
				var barcode string
				for {
					line, err := r.ReadString('\n')
					if err != nil {
						return
					}
					switch {
					case line == "~!T\r\n":
						_, _ = io.WriteString(conn, "TSC-TTP247,FW V7.32\r\n")
					case line == "~!S\r\n":
						_, _ = fmt.Fprintf(conn, "%s\r\n", printerStatus.Load().(string))
					case strings.HasPrefix(line, "BARCODE "):
						parts := strings.Split(strings.TrimSpace(line), "\"")
						if len(parts) >= 4 {
							barcode = parts[len(parts)-2]
						}
					case strings.HasPrefix(line, "PRINT "):
						prints.Add(1)
						if dropAck.Load() {
							conn.Close()
							return
						}
						_, _ = fmt.Fprintf(conn, "OK %s\r\n", barcode)
					}
				}
			}(c)
		}
	}()

	tsplDriverLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return report, err
	}
	defer tsplDriverLn.Close()
	go func() {
		_ = ServeTSPL(ctx, tsplDriverLn, TSPLConfig{Upstream: "tcp://" + printerLn.Addr().String(), Source: "B2/printer", Capability: "label.print/1", Firmware: tsplRange})
	}()
	report.BrandPrinter = "TSC-TTP247 (TSPL2 FW 7.32.0)"

	execOnce := func(serial string) (string, error) {
		c, err := net.DialTimeout("tcp", tsplDriverLn.Addr().String(), time.Second)
		if err != nil {
			return "", err
		}
		defer c.Close()
		_ = c.SetDeadline(time.Now().Add(2 * time.Second))
		out, in := json.NewEncoder(c), bufio.NewReader(c)
		exp := time.Now().Add(2 * time.Second).UnixMicro()
		if err := out.Encode(map[string]any{"prepare": serial, "source": "B2/printer", "capability": "label.print/1", "expires": exp}); err != nil {
			return "", err
		}
		line, err := in.ReadBytes('\n')
		if err != nil {
			return "", err
		}
		var ready outcome
		if err := json.Unmarshal(line, &ready); err != nil {
			return "", err
		}
		if ready.State != "ready" {
			return ready.State, nil
		}
		if err := out.Encode(map[string]any{"execute": permit{Source: "B2/printer", Capability: "label.print/1", Serial: serial, Expires: exp, Work: "JOB-" + serial}}); err != nil {
			return "", err
		}
		line, err = in.ReadBytes('\n')
		if err != nil {
			return "unknown", nil
		}
		var res outcome
		if err := json.Unmarshal(line, &res); err != nil || res.Serial != serial {
			return "unknown", nil
		}
		return res.State, nil
	}

	printerStatus.Store("01")
	if state, err := execOnce("XR-HEADOPEN"); err != nil || state != "head_open" || prints.Load() != 0 {
		return report, fmt.Errorf("expected head_open veto without printing, got %s (%v) prints=%d", state, err, prints.Load())
	}
	printerStatus.Store("00")
	if state, err := execOnce("XR-GOOD01"); err != nil || state != "done" || prints.Load() != 1 {
		return report, fmt.Errorf("expected TSPL2 done, got %s (%v) prints=%d", state, err, prints.Load())
	}
	dropAck.Store(true)
	if state, err := execOnce("XR-LOST01"); err != nil || state != "unknown" || prints.Load() != 2 {
		return report, fmt.Errorf("expected unknown on lost printer ack without auto-reprint, got %s (%v) prints=%d", state, err, prints.Load())
	}
	report.Checks = append(report.Checks, "tspl2_two_phase_interlock_and_lost_ack")
	return report, nil
}

// ioWriteString avoids pulling extra helpers into sbi/tspl files.
var io = struct {
	WriteString func(net.Conn, string) (int, error)
}{
	WriteString: func(c net.Conn, s string) (int, error) { return c.Write([]byte(s)) },
}
