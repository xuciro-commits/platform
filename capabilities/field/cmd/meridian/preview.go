package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strconv"
	"time"

	"platformfield"
)

type frame struct {
	sample field.Sample
	stable bool
}

type preview struct {
	frames chan frame
	nextUS int64
}

func newPreview() *preview { return &preview{frames: make(chan frame, 1)} }

// Only the capture loop publishes. A slow sink gets the newest eligible
// point, never a backlog. The final stable point bypasses throttling.
func (p *preview) show(s field.Sample, stable bool) {
	if !stable && s.AtUS < p.nextUS {
		return
	}
	p.nextUS = s.AtUS + 200000
	select {
	case <-p.frames:
	default:
	}
	p.frames <- frame{s, stable}
}

func (p *preview) publish(h Host, name string, b field.Binding) error {
	var list []struct {
		Ref        struct{ App, Name string }
		Definition struct {
			Unit      string
			Scheduled bool
			Decision  json.RawMessage
		}
	}
	if err := h.request("/v1/observations", nil, "", &list); err != nil {
		return err
	}
	allowed := false
	for _, obs := range list {
		if obs.Ref.App == "build" && obs.Ref.Name == name {
			allowed = obs.Definition.Unit == b.Unit && !obs.Definition.Scheduled && len(obs.Definition.Decision) == 0
			break
		}
	}
	if !allowed {
		return errors.New("expected an authorized, display-only observation with a matching unit")
	}
	path := "/v1/observations/build/" + url.PathEscape(name) + "/samples"
	for f := range p.frames {
		s := f.sample
		quality, reason := "uncertain", "collecting"
		if f.stable {
			quality, reason = "good", "stable"
		}
		body, err := json.Marshal(map[string]any{"samples": []any{map[string]any{
			"device": b.Source, "at": time.UnixMicro(s.AtUS).UTC(), "sequence": strconv.FormatUint(s.Sequence, 10),
			"value": strconv.FormatInt(s.Value, 10), "quality": quality, "reason": reason,
		}}})
		if err != nil {
			return err
		}
		var answer struct{ Accepted int }
		if err = h.request(path, body, "", &answer); err != nil {
			return err
		}
		if answer.Accepted != 1 {
			return errors.New("display point not accepted")
		}
	}
	return nil
}

func (h Host) preview(j *Job, name string) func() {
	p := newPreview()
	j.Reader.Preview = p.show
	done := make(chan error, 1)
	go func() { done <- p.publish(h, name, j.Binding) }()
	return func() {
		close(p.frames)
		select {
		case err := <-done:
			if err != nil {
				fmt.Fprintln(os.Stderr, "live display:", err)
			}
		case <-time.After(time.Second):
			fmt.Fprintln(os.Stderr, "live display: timeout")
		}
	}
}
