package device

import (
	"bufio"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"time"
)

// Permit is a single live handoff. It is never put in the measurement spool.
type Permit struct {
	Source     string `json:"source"`
	Capability string `json:"capability"`
	Serial     string `json:"serial"`
	Expires    int64  `json:"expires"`
	Work       string `json:"work"`
}

type Outcome struct {
	State  string `json:"state"`
	Reason string `json:"reason"`
	Serial string `json:"serial"`
}

type Actuator struct {
	Endpoint, Interlock, Source, Capability string
	Baud                                    int
	Encode                                  func(Permit) ([]byte, error)
}

// Local maintenance and loss of the mode signal both veto a new attempt.
func (a Actuator) Veto() string {
	raw, err := os.ReadFile(a.Interlock)
	if err != nil {
		return "interlock unavailable"
	}
	mode := strings.TrimSpace(string(raw))
	if mode == "ready" {
		return ""
	}
	if mode == "busy" {
		return "busy"
	}
	return "locked"
}

// The controller checks its own physical interlock and deadline at the
// output. Once the commit starts, silence or a mismatched reply is unknown.
func (a Actuator) Execute(p Permit) Outcome {
	refuse := func(why string) Outcome { return Outcome{State: "void", Reason: why, Serial: p.Serial} }
	unknown := Outcome{State: "unknown", Reason: "inspect on site", Serial: p.Serial}
	if p.Source != a.Source || p.Capability != a.Capability || p.Serial == "" || p.Work == "" {
		return refuse("wrong device or capability")
	}
	until := time.UnixMicro(p.Expires)
	if !time.Now().Before(until) {
		return refuse("expired")
	}
	if why := a.Veto(); why != "" {
		return refuse(why)
	}
	var body []byte
	var err error
	if a.Encode != nil {
		body, err = a.Encode(p)
		if err != nil {
			return refuse(err.Error())
		}
	}
	port, err := Connect(a.Endpoint, a.Baud, until)
	if err != nil {
		return refuse("controller unavailable")
	}
	defer port.Close()
	if port.SetDeadline(until) != nil {
		return refuse("deadline unavailable")
	}
	input := bufio.NewReader(port)
	output := json.NewEncoder(port)
	if output.Encode(struct {
		Prepare    string `json:"prepare"`
		Source     string `json:"source"`
		Capability string `json:"capability"`
		Expires    int64  `json:"expires"`
	}{p.Serial, p.Source, p.Capability, p.Expires}) != nil {
		return refuse("controller unavailable")
	}
	read := func() (Outcome, error) {
		var answer Outcome
		line, err := input.ReadSlice('\n')
		if err == nil {
			err = json.Unmarshal(line, &answer)
		}
		if err == nil && answer.Serial != p.Serial {
			err = errors.New("unrelated controller receipt")
		}
		return answer, err
	}
	ready, err := read()
	if err != nil {
		return refuse("no matching reservation")
	}
	if ready.State != "ready" {
		return refuse("controller " + ready.State)
	}
	if why := a.Veto(); why != "" {
		return refuse(why)
	}
	if !time.Now().Before(until) {
		return refuse("expired")
	}
	if output.Encode(struct {
		Execute Permit `json:"execute"`
		Body    []byte `json:"body,omitempty"`
	}{p, body}) != nil {
		return unknown
	}
	reply, err := read()
	if err != nil || !time.Now().Before(until) || reply.State != "done" && reply.State != "void" {
		return unknown
	}
	if reply.Reason == "" {
		reply.Reason = reply.State
	}
	return reply
}
