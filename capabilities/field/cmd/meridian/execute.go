package main

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"time"

	"platformfield/device"
)

// Never wait for network I/O in the scanner loop. Only explicit denials
// may be buffered. Neither the spool nor a poll can start an operation.
func (h Host) execute(scanner *bufio.Reader, a device.Actuator) error {
	type trigger struct {
		work, reason string
		at           time.Time
	}
	denied := make(chan trigger, 16)
	var workers sync.WaitGroup
	defer workers.Wait()
	defer close(denied)
	workers.Go(func() {
		for event := range denied {
			err := h.channel(map[string]any{"kind": "take", "scan": event.work, "reason": event.reason, "captured": event.at.UnixMicro()}, &struct{}{})
			fmt.Fprintln(os.Stderr, "refused", event.work, event.reason, err)
		}
	})
	var lease sync.Mutex
	for {
		work, err := device.Scan(scanner)
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		start := time.Now()
		if strings.HasPrefix(work, "XR-") {
			if !lease.TryLock() {
				fmt.Fprintln(os.Stderr, "busy; rescan receipt")
				continue
			}
			workers.Go(func() {
				defer lease.Unlock()
				var receipt struct{ Change string }
				if err := h.channel(map[string]any{"kind": "scan", "serial": work, "scan": work}, &receipt); err != nil || receipt.Change == "" {
					fmt.Fprintln(os.Stderr, "receipt refused", err)
				} else {
					fmt.Println("scanned", receipt.Change)
				}
			})
			continue
		}
		reason := a.Veto()
		if reason == "" && !lease.TryLock() {
			reason = "busy"
		}
		if reason != "" {
			select {
			case denied <- trigger{work, reason, start}:
			default:
				fmt.Fprintln(os.Stderr, "refused locally; denial not delivered", work, reason)
			}
			continue
		}
		workers.Go(func() {
			defer lease.Unlock()
			var grant struct {
				device.Permit
				Reason, Change string
			}
			err := h.channel(map[string]any{"kind": "take", "scan": work, "captured": start.UnixMicro()}, &grant)
			if err != nil || grant.Change == "" || grant.Serial == "" || grant.Reason != "" {
				fmt.Fprintln(os.Stderr, "not dispatched", work, grant.Reason, err)
				return
			}
			p := grant.Permit
			p.Work = work
			if p.Expires > start.Add(5*time.Second).UnixMicro() || time.Since(start) >= 5*time.Second {
				fmt.Fprintln(os.Stderr, "expired", work)
				return
			}
			result := a.Execute(p)
			if result.State == "unknown" {
				fmt.Fprintln(os.Stderr, "unknown", work, result.Reason)
				return
			}
			var ack struct{ Change string }
			err = h.channel(map[string]any{"kind": "result", "scan": work, "serial": p.Serial, "value": result.State, "reason": result.Reason}, &ack)
			if err != nil || ack.Change == "" {
				fmt.Fprintln(os.Stderr, "unknown", work, err)
				return
			}
			fmt.Println(result.State, work, result.Reason)
		})
	}
}
