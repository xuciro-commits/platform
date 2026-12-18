package data

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"math"
	ruleprotocol "platformserver/kernel/protocol"
	"slices"
	"strconv"
	"strings"
	"time"

	pb "platformkernel/gen/platform/kernel/v1alpha1"
	"platformserver/platform"
)

const (
	DeviceType = "build.device"

	SchemaDeviceEnqueue    = "build.device.enqueue"
	SchemaDeviceRotate     = "build.device.rotate"
	SchemaDeviceMarkPaired = "build.device.paired"
	SchemaDeviceReport     = "build.device.report"

	SchemaDispatchComplete = ruleprotocol.DispatchType + ".complete"
	SchemaDispatchHold     = ruleprotocol.DispatchType + ".hold"
	SchemaDispatchRelease  = ruleprotocol.DispatchType + ".release"
	SchemaDispatchCancel   = ruleprotocol.DispatchType + ".cancel"
)

var (
	deviceCategories    = []string{"meter", "printer", "sensor", "actuator"}
	deviceProtocols     = []string{"ipp", "tspl2", "sbi", "modbus_tcp", "mqtt_http", "opc_ua"}
	deviceDimensions    = []string{"mass", "temperature", "humidity", "length", "count", "pressure", "signal"}
	deviceDispatchKinds = []string{"document", "card", "label", "command"}
)

type Device struct {
	platform.Record
	Name             string     `json:"name" field:"required,search" title:"Device code"`
	Title            string     `json:"title" field:"required,search" title:"Device name"`
	Category         string     `json:"category" field:"required" choices:"meter,printer,sensor,actuator" title:"Device category"`
	Area             string     `json:"area,omitempty" field:"search" title:"Area or station"`
	Protocol         string     `json:"protocol,omitempty" choices:"ipp,tspl2,sbi,modbus_tcp,mqtt_http,opc_ua" title:"Protocol"`
	Endpoint         string     `json:"endpoint,omitempty" title:"Network endpoint"`
	Observation      string     `json:"observation,omitempty" ref:"build.observation" title:"Observation source"`
	Dimension        string     `json:"dimension,omitempty" choices:"mass,temperature,humidity,length,count,pressure,signal" title:"Measured dimension"`
	Unit             string     `json:"unit,omitempty" title:"Engineering unit"`
	Description      string     `json:"description,omitempty" type:"longtext" title:"Description"`
	State            string     `json:"state" field:"readonly" title:"Status"`
	LastValue        string     `json:"lastValue,omitempty" field:"readonly" title:"Latest reading"`
	LastNumericValue *float64   `json:"lastNumericValue,omitempty" field:"readonly" title:"Latest numeric value"`
	LastEvent        string     `json:"lastEvent,omitempty" field:"readonly" title:"Latest event"`
	Stable           bool       `json:"stable,omitempty" field:"readonly" title:"Reading stable"`
	SampleSeq        int64      `json:"sampleSeq,omitempty" field:"readonly" title:"Sample sequence"`
	LastSeenAt       *time.Time `json:"lastSeenAt,omitempty" field:"readonly" title:"Last heartbeat"`
	TokenGeneration  int        `json:"tokenGeneration,omitempty" field:"readonly" title:"Credential generation"`
	PairedBy         string     `json:"pairedBy,omitempty" field:"readonly" type:"member" title:"Paired by"`
	PairedAt         *time.Time `json:"pairedAt,omitempty" field:"readonly" title:"Paired at"`
}

func deviceWorkspaceScope() platform.Scope {
	return platform.Scope{
		Default:      platform.ScopeTenant,
		Participants: func(_ any) []string { return nil },
		Share:        func(_ any, memberID string) (bool, string) { return memberID != "", "" },
	}
}

func (o *Owner) deviceEntity() platform.RecordType {
	return platform.RecordType{
		Type:        DeviceType,
		Title:       "Device",
		Plural:      "Devices",
		Model:       Device{},
		Display:     "title",
		Description: "Shared IoT and physical endpoints connected to this workspace: metering terminals, standby printers, environmental or station sensors, and shopfloor actuators.",
		Scope:       deviceWorkspaceScope(),
		Standard:    platform.Standard{Create: true, Edit: true, Archive: true, Roles: []string{platform.AnyMember}, Capability: "devices"},
		Validate: func(c platform.Caller, record any) *platform.Error {
			dev := record.(*Device)
			dev.Name = strings.TrimSpace(dev.Name)
			dev.Title = strings.TrimSpace(dev.Title)
			dev.Area = strings.TrimSpace(dev.Area)
			dev.Endpoint = strings.TrimSpace(dev.Endpoint)
			dev.Unit = strings.TrimSpace(dev.Unit)
			if dev.Name == "" || dev.Title == "" {
				return platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "A device requires both a code and a name")
			}
			if !slices.Contains(deviceCategories, dev.Category) {
				return platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "Device category must be meter, printer, sensor or actuator")
			}
			if dev.Protocol != "" && !slices.Contains(deviceProtocols, dev.Protocol) {
				return platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "Unsupported device protocol")
			}
			if dev.Dimension != "" && !slices.Contains(deviceDimensions, dev.Dimension) {
				return platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "Unsupported measured dimension")
			}
			if dev.TokenGeneration < 1 {
				dev.TokenGeneration = 1
			}
			if dev.State == "" {
				dev.State = "standby"
			}
			if prior, exists := platform.Get[Device](c, dev.ID); exists {
				dev.TokenGeneration = max(1, prior.TokenGeneration)
				dev.PairedBy = prior.PairedBy
				dev.PairedAt = prior.PairedAt
				dev.LastSeenAt = prior.LastSeenAt
				dev.LastValue = prior.LastValue
				dev.LastNumericValue = prior.LastNumericValue
				dev.LastEvent = prior.LastEvent
				dev.Stable = prior.Stable
				dev.SampleSeq = prior.SampleSeq
			}
			return nil
		},
		Lifecycle: &platform.Lifecycle{
			Field:   "state",
			Initial: "standby",
			States: []platform.State{
				{Name: "standby", Title: "Standby", Tone: "info"},
				{Name: "online", Title: "Online", Tone: "success"},
				{Name: "maintenance", Title: "Maintenance", Tone: "warning"},
				{Name: "offline", Title: "Offline", Tone: "neutral"},
			},
			Actions: []platform.ActionType{
				{
					Name:        "hold",
					Title:       "Enter maintenance",
					Description: "Pause dispatches and print output while this device is under maintenance.",
					Roles:       []string{platform.AnyMember},
					Capability:  "devices",
					Parameters:  []platform.Field{},
					Criteria:    platform.ActionCriteria{State: &platform.FieldCondition{Field: "state", In: []string{"standby", "online", "offline"}}},
					Rules:       []platform.ActionRule{{Edit: &platform.PropertyRule{Field: "state", Allowed: []string{"maintenance"}}}},
				},
				{
					Name:        "enable",
					Title:       "Resume standby",
					Description: "Return this device from maintenance or offline status to active standby.",
					Roles:       []string{platform.AnyMember},
					Capability:  "devices",
					Parameters:  []platform.Field{},
					Criteria:    platform.ActionCriteria{State: &platform.FieldCondition{Field: "state", In: []string{"maintenance", "offline"}}},
					Rules:       []platform.ActionRule{{Edit: &platform.PropertyRule{Field: "state", Allowed: []string{"standby"}}}},
				},
			},
		},
	}
}

func deviceActions() []platform.Action {
	anyRole := []string{platform.AnyMember}
	return []platform.Action{
		{
			Schema:      SchemaDeviceEnqueue,
			Target:      DeviceType,
			Capability:  "devices",
			Title:       "Enqueue device dispatch",
			Description: "Enqueue a document, batch card, label or equipment command in strict FIFO order across one or multiple devices.",
			Roles:       anyRole,
			Payload: []platform.Field{
				{Name: "devices", Type: "string[]", Description: "One or more target device IDs; defaults to the target device"},
				{Name: "kind", Type: "choice", Choices: deviceDispatchKinds, Default: json.RawMessage(`"document"`)},
				{Name: "title", Type: "string", Required: true},
				{Name: "sourceType", Type: "string"},
				{Name: "sourceId", Type: "string"},
				{Name: "content", Type: "longtext"},
				{Name: "copies", Type: "integer"},
			},
		},
		{
			Schema:      SchemaDeviceRotate,
			Target:      DeviceType,
			Capability:  "devices",
			Title:       "Rotate device credential",
			Description: "Invalidate previous hardware credentials for this device without affecting any member account.",
			Roles:       anyRole,
			Payload:     []platform.Field{},
		},
		{
			Schema:      SchemaDeviceMarkPaired,
			Target:      DeviceType,
			Capability:  "devices",
			Title:       "Record device pairing",
			Description: "Record the workspace member who issued a pairing handoff for this device.",
			Automation:  true,
			Payload:     []platform.Field{{Name: "pairedBy", Type: "string"}},
		},
		{
			Schema:      SchemaDeviceReport,
			Target:      DeviceType,
			Capability:  "devices",
			Title:       "Record device reading",
			Description: "Update latest telemetry value, discrete event and sample sequence for an active device.",
			Automation:  true,
			Payload: []platform.Field{
				{Name: "value", Type: "string"},
				{Name: "unit", Type: "string"},
				{Name: "event", Type: "string"},
				{Name: "stable", Type: "boolean"},
				{Name: "online", Type: "boolean"},
			},
		},
	}
}

func nextDeviceDispatchSequence(c platform.Caller, deviceID string) int64 {
	runs, _, err := platform.Find[platform.DispatchRun](c, platform.Query{Limit: 1000})
	if err != nil {
		return 1
	}
	var maxSeq int64
	for _, run := range runs {
		if run.Device == deviceID && run.Sequence > maxSeq {
			maxSeq = run.Sequence
		}
	}
	return maxSeq + 1
}

func hasEarlierActiveDeviceDispatch(c platform.Caller, deviceID string, seq int64, selfID string) bool {
	if deviceID == "" || seq <= 1 {
		return false
	}
	runs, _, err := platform.Find[platform.DispatchRun](c, platform.Query{Limit: 1000})
	if err != nil {
		return false
	}
	for _, run := range runs {
		if run.Archived || run.ID == selfID || run.Device != deviceID {
			continue
		}
		if run.Sequence > 0 && run.Sequence < seq && slices.Contains([]string{"pending", "accepted", "running", "stuck"}, run.State) {
			return true
		}
	}
	return false
}

func (o *Owner) SubmitDeviceEnqueue(authority platform.Authority, c platform.Caller, s *pb.Submission, now time.Time) (*pb.ChangeRecord, *platform.Error) {
	return authority.Receive(c, s, now, nil, func() (func(*pb.ChangeRecord), *platform.Error) {
		var input struct {
			Devices    []string `json:"devices"`
			Kind       string   `json:"kind"`
			Title      string   `json:"title"`
			SourceType string   `json:"sourceType"`
			SourceID   string   `json:"sourceId"`
			Content    string   `json:"content"`
			Copies     int      `json:"copies"`
		}
		if json.Unmarshal(s.GetPayload(), &input) != nil {
			return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT}
		}
		input.Title = strings.TrimSpace(input.Title)
		if input.Title == "" {
			return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "Dispatch title is required")
		}
		if input.Kind == "" {
			input.Kind = "document"
		}
		if !slices.Contains(deviceDispatchKinds, input.Kind) {
			return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "Unsupported dispatch kind")
		}
		if input.Copies <= 0 {
			input.Copies = 1
		}
		targets := make([]string, 0, len(input.Devices)+1)
		for _, id := range input.Devices {
			clean := strings.TrimSpace(id)
			if clean != "" && !slices.Contains(targets, clean) {
				targets = append(targets, clean)
			}
		}
		if len(targets) == 0 && strings.TrimSpace(s.GetTarget().GetId()) != "" {
			targets = append(targets, strings.TrimSpace(s.GetTarget().GetId()))
		}
		if len(targets) == 0 {
			return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "Select at least one target device")
		}

		explicitSubject := ""
		if st, sid := strings.TrimSpace(input.SourceType), strings.TrimSpace(input.SourceID); st != "" && sid != "" {
			explicitSubject = st + "/" + sid
		}

		created := make([]platform.DispatchRun, 0, len(targets))
		for idx, devID := range targets {
			dev, ok := platform.Get[Device](c, devID)
			if !ok || dev.Archived {
				return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_NOT_FOUND, "Device {device} was not found", devID)
			}
			subject := explicitSubject
			if subject == "" {
				subject = DeviceType + "/" + dev.ID
			}
			seq := nextDeviceDispatchSequence(c, devID)
			runID := fmt.Sprintf("DSP-%s-%04d-%s", devID, seq, rand.Text()[:6])
			if c.Replaying {
				runID = fmt.Sprintf("DSP-%s-%s-%d", s.GetIdempotencyKey(), devID, idx+1)
				if len(runID) > 64 {
					runID = runID[:64]
				}
			}
			payload := map[string]any{
				"kind":       input.Kind,
				"title":      input.Title,
				"sourceType": strings.TrimSpace(input.SourceType),
				"sourceId":   strings.TrimSpace(input.SourceID),
				"content":    input.Content,
				"copies":     input.Copies,
			}
			created = append(created, platform.DispatchRun{
				Record:    platform.Record{ID: runID},
				Subject:   subject,
				Title:     input.Title,
				Kind:      input.Kind,
				Action:    SchemaDeviceEnqueue,
				Member:    c.ID,
				Command:   platform.DispatchCommand{Name: input.Kind, Title: input.Title, EndpointKind: dev.Category},
				Target:    dev.Name,
				Device:    dev.ID,
				Key:       fmt.Sprintf("%s:%d", dev.ID, seq),
				Sequence:  seq,
				Copies:    input.Copies,
				State:     "pending",
				StartedAt: now,
				StateAt:   now,
				Deadline:  now.Add(24 * time.Hour),
				ReadDue:   now,
				Attempt:   1,
				Intent:    runID + ":1",
				Input:     platform.Raw(payload),
				Request:   platform.Raw(payload),
				Attempts:  []platform.DispatchAttempt{{Number: 1, Intent: runID + ":1", Target: dev.Name, State: "pending", At: now}},
				Readback:  []platform.DispatchReading{},
				Reviewers: []string{},
			})
		}

		return func(r *pb.ChangeRecord) {
			for _, run := range created {
				c.Put(r, run)
			}
		}, nil
	})
}

func (o *Owner) SubmitDeviceRotate(authority platform.Authority, c platform.Caller, s *pb.Submission, now time.Time) (*pb.ChangeRecord, *platform.Error) {
	return authority.Receive(c, s, now, nil, func() (func(*pb.ChangeRecord), *platform.Error) {
		dev, ok := platform.Get[Device](c, s.GetTarget().GetId())
		if !ok || dev.Archived {
			return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_NOT_FOUND}
		}
		dev.TokenGeneration = max(1, dev.TokenGeneration) + 1
		if dev.State == "online" {
			dev.State = "standby"
		}
		return func(r *pb.ChangeRecord) { c.Put(r, dev) }, nil
	})
}

func (o *Owner) SubmitDeviceMarkPaired(authority platform.Authority, c platform.Caller, s *pb.Submission, now time.Time) (*pb.ChangeRecord, *platform.Error) {
	return authority.Receive(c, s, now, nil, func() (func(*pb.ChangeRecord), *platform.Error) {
		dev, ok := platform.Get[Device](c, s.GetTarget().GetId())
		if !ok || dev.Archived {
			return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_NOT_FOUND}
		}
		var p struct {
			PairedBy string `json:"pairedBy"`
		}
		_ = json.Unmarshal(s.GetPayload(), &p)
		at := now
		dev.PairedBy = p.PairedBy
		dev.PairedAt = &at
		if dev.TokenGeneration < 1 {
			dev.TokenGeneration = 1
		}
		return func(r *pb.ChangeRecord) { c.Put(r, dev) }, nil
	})
}

func isZeroSampleValue(raw string) bool {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || trimmed == "0" {
		return true
	}
	v, err := strconv.ParseFloat(trimmed, 64)
	return err == nil && math.Abs(v) < 1e-9
}

func (o *Owner) SubmitDeviceReport(authority platform.Authority, c platform.Caller, s *pb.Submission, now time.Time) (*pb.ChangeRecord, *platform.Error) {
	return authority.Receive(c, s, now, nil, func() (func(*pb.ChangeRecord), *platform.Error) {
		dev, ok := platform.Get[Device](c, s.GetTarget().GetId())
		if !ok || dev.Archived {
			return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_NOT_FOUND}
		}
		var p struct {
			Value  string `json:"value"`
			Unit   string `json:"unit"`
			Event  string `json:"event"`
			Stable *bool  `json:"stable"`
			Online bool   `json:"online"`
		}
		_ = json.Unmarshal(s.GetPayload(), &p)
		val := strings.TrimSpace(p.Value)
		unit := strings.TrimSpace(p.Unit)
		if unit == "" {
			unit = dev.Unit
		}
		ev := strings.TrimSpace(p.Event)
		stable := true
		if p.Stable != nil {
			stable = *p.Stable
		}

		wasReadyForNext := !dev.Stable || isZeroSampleValue(strings.Fields(dev.LastValue + " ")[0])
		if num, err := strconv.ParseFloat(val, 64); err == nil && !math.IsNaN(num) && !math.IsInf(num, 0) {
			cp := num
			priorSame := dev.LastNumericValue != nil && math.Abs(*dev.LastNumericValue-num) < 1e-9
			dev.LastNumericValue = &cp
			if stable && math.Abs(num) >= 1e-9 && (wasReadyForNext || !priorSame || dev.SampleSeq == 0) {
				dev.SampleSeq++
			}
		} else if ev != "" {
			dev.SampleSeq++
		}
		if ev != "" && val != "" && dev.SampleSeq == 0 {
			dev.SampleSeq = 1
		}

		dev.Stable = stable
		dev.LastEvent = ev
		summary := val
		if summary != "" && unit != "" {
			summary = summary + " " + unit
		}
		if ev != "" {
			if summary != "" {
				summary = ev + " · " + summary
			} else {
				summary = ev
			}
		}
		if summary != "" || isZeroSampleValue(val) {
			if summary == "" && val != "" {
				summary = val
			}
			dev.LastValue = summary
		}
		at := now
		dev.LastSeenAt = &at
		if p.Online && dev.State != "maintenance" {
			dev.State = "online"
		}
		return func(r *pb.ChangeRecord) { c.Put(r, dev) }, nil
	})
}

func (o *Owner) SubmitDeviceDispatchTransition(authority platform.Authority, c platform.Caller, s *pb.Submission, now time.Time) (*pb.ChangeRecord, *platform.Error) {
	return authority.Receive(c, s, now, nil, func() (func(*pb.ChangeRecord), *platform.Error) {
		run, ok := platform.Get[platform.DispatchRun](c, s.GetTarget().GetId())
		if !ok || run.Archived {
			return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_NOT_FOUND}
		}
		var p struct {
			Receipt string `json:"receipt"`
			Reason  string `json:"reason"`
		}
		_ = json.Unmarshal(s.GetPayload(), &p)
		var updatedDev *Device

		switch s.GetSchema().GetName() {
		case SchemaDispatchComplete:
			if dispatchTerminal(run.State) {
				return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_CONFLICT, "This dispatch is already finished")
			}
			if run.Device != "" {
				if dev, exists := platform.Get[Device](c, run.Device); exists && dev.State == "maintenance" {
					return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_CONFLICT, "Device is in maintenance; resume standby before executing queued dispatches")
				}
			}
			if hasEarlierActiveDeviceDispatch(c, run.Device, run.Sequence, run.ID) {
				return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_CONFLICT, "FIFO queue order enforced: complete or cancel earlier dispatches on this device first")
			}
			run.State = "completed"
			run.StateAt = now
			if strings.TrimSpace(p.Receipt) != "" {
				run.Receipt = strings.TrimSpace(p.Receipt)
			} else if run.Receipt == "" {
				run.Receipt = fmt.Sprintf("ACK-%04d", max(int64(1), run.Sequence))
			}
			if strings.TrimSpace(p.Reason) != "" {
				run.Reason = strings.TrimSpace(p.Reason)
			}
			run.Readback = append(run.Readback, platform.DispatchReading{At: now, State: "completed", Value: run.Receipt, Reason: run.Reason})
			if run.Device != "" {
				if dev, exists := platform.Get[Device](c, run.Device); exists {
					at := now
					dev.LastSeenAt = &at
					label := run.Title
					if label == "" {
						label = run.Subject
					}
					dev.LastValue = fmt.Sprintf("#%d %s", run.Sequence, label)
					if dev.State == "standby" || dev.State == "offline" {
						dev.State = "online"
					}
					updatedDev = &dev
				}
			}
		case SchemaDispatchHold:
			if dispatchTerminal(run.State) {
				return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_CONFLICT, "Finished dispatches cannot be held")
			}
			reason := strings.TrimSpace(p.Reason)
			if reason == "" {
				return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "Provide a reason for holding the device dispatch")
			}
			run.State = "stuck"
			run.StateAt = now
			run.Reason = reason
		case SchemaDispatchRelease:
			if run.State != "stuck" {
				return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_CONFLICT, "Only held dispatches can be resumed")
			}
			run.State = "pending"
			run.StateAt = now
			run.Reason = ""
		case SchemaDispatchCancel:
			if dispatchTerminal(run.State) {
				return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_CONFLICT, "This dispatch is already finished")
			}
			run.State = "cancelled"
			run.StateAt = now
			run.Reason = strings.TrimSpace(p.Reason)
		default:
			return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_UNKNOWN_SCHEMA}
		}

		return func(r *pb.ChangeRecord) {
			if updatedDev != nil {
				c.Put(r, *updatedDev)
			}
			c.Put(r, run)
		}, nil
	})
}
