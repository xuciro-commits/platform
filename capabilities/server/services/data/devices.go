package data

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	pb "platformkernel/gen/platform/kernel/v1alpha1"
	"platformserver/platform"
)

const (
	DeviceType     = "build.device"
	DeviceJobType  = "build.devicejob"
	DeviceWireType = "build.devicewire"

	SchemaDevicePrint       = "build.device.print"
	SchemaDeviceRotate      = "build.device.rotate"
	SchemaDeviceMarkPaired  = "build.device.paired"
	SchemaDeviceHeartbeat   = "build.device.heartbeat"
	SchemaDeviceJobComplete = "build.devicejob.complete"
	SchemaDeviceJobBlock    = "build.devicejob.block"
	SchemaDeviceJobResume   = "build.devicejob.resume"
	SchemaDeviceJobCancel   = "build.devicejob.cancel"
	SchemaDeviceWireFired   = "build.devicewire.fired"
)

var (
	deviceOrgans        = []string{"meter", "output", "sensor", "actuator"}
	deviceDeliveryModes = []string{"standby", "guarded"}
	deviceJobKinds      = []string{"document", "card", "label", "alert", "command"}
	deviceWireDirs      = []string{"signal_to_system", "system_to_device", "form_capture"}
	deviceWireOperators = []string{"gt", "gte", "lt", "lte", "eq", "pulse"}
)

type Device struct {
	platform.Record
	Name            string     `json:"name" field:"required,search" title:"Device code"`
	Title           string     `json:"title" field:"required,search" title:"Device name"`
	Space           string     `json:"space,omitempty" field:"search" title:"Location or workshop"`
	Organ           string     `json:"organ" field:"required" choices:"meter,output,sensor,actuator" title:"Device category"`
	Dimension       string     `json:"dimension,omitempty" field:"search" title:"Physical dimension"`
	Unit            string     `json:"unit,omitempty" title:"Default unit"`
	Formats         []string   `json:"formats,omitempty" title:"Supported formats"`
	DeliveryMode    string     `json:"deliveryMode,omitempty" choices:"standby,guarded" title:"Execution mode"`
	Protocol        string     `json:"protocol,omitempty" title:"Driver protocol"`
	Endpoint        string     `json:"endpoint,omitempty" title:"Physical endpoint"`
	Description     string     `json:"description,omitempty" type:"longtext" title:"Notes"`
	State           string     `json:"state" field:"readonly" title:"Status"`
	TokenGeneration int        `json:"tokenGeneration,omitempty" field:"readonly" title:"Credential generation"`
	PairedBy        string     `json:"pairedBy,omitempty" field:"readonly" title:"Paired by"`
	PairedAt        *time.Time `json:"pairedAt,omitempty" field:"readonly" title:"Paired at"`
	LastSeenAt      *time.Time `json:"lastSeenAt,omitempty" field:"readonly" title:"Last heartbeat"`
	LastValue       string     `json:"lastValue,omitempty" field:"readonly" title:"Latest reading"`
}

type DeviceJob struct {
	platform.Record
	Device      string     `json:"device" field:"required,search" ref:"build.device" title:"Target device"`
	Space       string     `json:"space,omitempty" field:"readonly,search" title:"Location or workshop"`
	Organ       string     `json:"organ,omitempty" field:"readonly" title:"Device category"`
	Kind        string     `json:"kind" field:"required" choices:"document,card,label,alert,command" title:"Job kind"`
	Title       string     `json:"title" field:"required,search" title:"Job title"`
	SourceType  string     `json:"sourceType,omitempty" field:"search" title:"Source object"`
	SourceID    string     `json:"sourceId,omitempty" field:"search" title:"Source record"`
	Content     string     `json:"content,omitempty" type:"longtext" title:"Payload content"`
	Copies      int        `json:"copies,omitempty" title:"Copies"`
	Sequence    int64      `json:"sequence" field:"readonly" title:"Queue order"`
	State       string     `json:"state" field:"readonly" title:"Queue state"`
	RequestedBy string     `json:"requestedBy,omitempty" field:"readonly" title:"Requested by"`
	RequestedAt time.Time  `json:"requestedAt" field:"readonly" title:"Queued at"`
	CompletedAt *time.Time `json:"completedAt,omitempty" field:"readonly" title:"Finished at"`
	Receipt     string     `json:"receipt,omitempty" field:"readonly" title:"Device receipt"`
	Reason      string     `json:"reason,omitempty" field:"readonly" title:"Outcome note"`
}

type DeviceWireAction struct {
	Kind       string         `json:"kind"`
	Title      string         `json:"title,omitempty"`
	DeviceID   string         `json:"deviceId,omitempty"`
	Format     string         `json:"format,omitempty"`
	Schema     string         `json:"schema,omitempty"`
	TargetType string         `json:"targetType,omitempty"`
	TargetID   string         `json:"targetId,omitempty"`
	Payload    map[string]any `json:"payload,omitempty"`
}

type DeviceWire struct {
	platform.Record
	Title           string             `json:"title" field:"required,search" title:"Rule title"`
	Space           string             `json:"space,omitempty" field:"search" title:"Location or workshop"`
	Direction       string             `json:"direction" field:"required" choices:"signal_to_system,system_to_device,form_capture" title:"Wiring mode"`
	SourceDevice    string             `json:"sourceDevice,omitempty" ref:"build.device" title:"Source device"`
	SignalEvent     string             `json:"signalEvent,omitempty" title:"Signal event"`
	Operator        string             `json:"operator,omitempty" choices:"gt,gte,lt,lte,eq,pulse" title:"Condition"`
	Threshold       string             `json:"threshold,omitempty" title:"Threshold"`
	TriggerObject   string             `json:"triggerObject,omitempty" field:"search" title:"Business object"`
	TriggerField    string             `json:"triggerField,omitempty" title:"Target field or state"`
	CaptureCount    int                `json:"captureCount,omitempty" title:"Default capture count"`
	TargetDevices   []string           `json:"targetDevices,omitempty" title:"Target devices"`
	TargetActions   []DeviceWireAction `json:"targetActions,omitempty" type:"json" title:"System responses"`
	Enabled         bool               `json:"enabled" title:"Enabled"`
	TriggeredCount  int                `json:"triggeredCount,omitempty" field:"readonly" title:"Triggered count"`
	LastTriggeredAt *time.Time         `json:"lastTriggeredAt,omitempty" field:"readonly" title:"Last triggered"`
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
		Title:       "Physical device",
		Plural:      "Physical devices",
		Model:       Device{},
		Display:     "title",
		Description: "Shared workspace physical hardware: scales and meters, standby printers and displays, environmental or station sensors, and guarded shopfloor actuators.",
		Scope:       deviceWorkspaceScope(),
		Standard:    platform.Standard{Create: true, Edit: true, Archive: true, Roles: []string{platform.AnyMember}, Capability: "devices"},
		Validate: func(c platform.Caller, record any) *platform.Error {
			dev := record.(*Device)
			dev.Name = strings.TrimSpace(dev.Name)
			dev.Title = strings.TrimSpace(dev.Title)
			dev.Space = strings.TrimSpace(dev.Space)
			dev.Dimension = strings.TrimSpace(dev.Dimension)
			dev.Unit = strings.TrimSpace(dev.Unit)
			if dev.Name == "" || dev.Title == "" {
				return platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "A device requires both a code and a display name")
			}
			if !slices.Contains(deviceOrgans, dev.Organ) {
				return platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "Device organ must be one of meter, output, sensor or actuator")
			}
			if dev.DeliveryMode == "" {
				if dev.Organ == "actuator" {
					dev.DeliveryMode = "guarded"
				} else {
					dev.DeliveryMode = "standby"
				}
			}
			if !slices.Contains(deviceDeliveryModes, dev.DeliveryMode) {
				return platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "Delivery mode must be standby or guarded")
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
				if dev.LastValue == "" {
					dev.LastValue = prior.LastValue
				}
			}
			return nil
		},
		Lifecycle: &platform.Lifecycle{
			Field:   "state",
			Initial: "standby",
			States: []platform.State{
				{Name: "standby", Title: "Standby", Tone: "info"},
				{Name: "online", Title: "Online", Tone: "success"},
				{Name: "maintenance", Title: "Maintenance hold", Tone: "warning"},
				{Name: "offline", Title: "Offline", Tone: "neutral"},
			},
			Actions: []platform.ActionType{
				{
					Name:        "hold",
					Title:       "Maintenance hold",
					Description: "Pause new executions or print output while this device is under maintenance.",
					Roles:       []string{platform.AnyMember},
					Capability:  "devices",
					Parameters:  []platform.Field{},
					Criteria:    platform.ActionCriteria{State: &platform.FieldCondition{Field: "state", In: []string{"standby", "online", "offline"}}},
					Rules:       []platform.ActionRule{{Edit: &platform.PropertyRule{Field: "state", Allowed: []string{"maintenance"}}}},
				},
				{
					Name:        "enable",
					Title:       "Resume standby",
					Description: "Return this device from maintenance hold to active standby.",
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

func (o *Owner) deviceJobEntity() platform.RecordType {
	return platform.RecordType{
		Type:        DeviceJobType,
		Title:       "Device queue job",
		Plural:      "Device queue jobs",
		Model:       DeviceJob{},
		Display:     "title",
		Description: "Ordered FIFO print, broadcast or actuation job queued for a shared physical device.",
		Scope:       deviceWorkspaceScope(),
		Standard:    platform.Standard{Roles: []string{platform.AnyMember}, Capability: "devices"},
	}
}

func (o *Owner) deviceWireEntity() platform.RecordType {
	return platform.RecordType{
		Type:        DeviceWireType,
		Title:       "Device wiring rule",
		Plural:      "Device wiring rules",
		Model:       DeviceWire{},
		Display:     "title",
		Description: "Declarative wiring connecting physical sensor signals to one or many system actions, or routing business events and form fields to shared devices.",
		Scope:       deviceWorkspaceScope(),
		Standard:    platform.Standard{Create: true, Edit: true, Archive: true, Roles: []string{platform.AnyMember}, Capability: "devices"},
		Validate: func(_ platform.Caller, record any) *platform.Error {
			wire := record.(*DeviceWire)
			wire.Title = strings.TrimSpace(wire.Title)
			if wire.Title == "" {
				return platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "A wiring rule requires a title")
			}
			if !slices.Contains(deviceWireDirs, wire.Direction) {
				return platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "Wiring mode must be signal_to_system, system_to_device or form_capture")
			}
			if wire.Operator != "" && !slices.Contains(deviceWireOperators, wire.Operator) {
				return platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "Unsupported signal condition operator")
			}
			return nil
		},
	}
}

func deviceActions() []platform.Action {
	anyRole := []string{platform.AnyMember}
	return []platform.Action{
		{
			Schema:      SchemaDevicePrint,
			Target:      DeviceType,
			Capability:  "devices",
			Title:       "Send to device queue",
			Description: "Enqueue a document, batch card, label or actuator command in strict FIFO order across one or multiple shared devices.",
			Roles:       anyRole,
			Payload: []platform.Field{
				{Name: "devices", Type: "string[]", Description: "One or more target device IDs; defaults to the target device"},
				{Name: "kind", Type: "choice", Choices: deviceJobKinds, Default: json.RawMessage(`"document"`)},
				{Name: "title", Type: "string", Required: true},
				{Name: "sourceType", Type: "string"},
				{Name: "sourceId", Type: "string"},
				{Name: "content", Type: "longtext"},
				{Name: "copies", Type: "integer"},
				{Name: "autoCompleteStandby", Type: "boolean", Description: "Immediately complete if standby virtual printer has no external daemon attached"},
			},
		},
		{
			Schema:      SchemaDeviceRotate,
			Target:      DeviceType,
			Capability:  "devices",
			Title:       "Rotate device credential",
			Description: "Invalidate all previous hardware credentials for this device without affecting any member account.",
			Roles:       anyRole,
			Payload:     []platform.Field{},
		},
		{
			Schema:      SchemaDeviceMarkPaired,
			Target:      DeviceType,
			Capability:  "devices",
			Title:       "Record device pairing",
			Description: "Record the administrator who issued a pairing handoff for this workspace device.",
			Automation:  true,
			Payload:     []platform.Field{{Name: "pairedBy", Type: "string"}},
		},
		{
			Schema:      SchemaDeviceHeartbeat,
			Target:      DeviceType,
			Capability:  "devices",
			Title:       "Record device heartbeat",
			Description: "Update latest heartbeat and value snapshot for an active workspace device.",
			Automation:  true,
			Payload:     []platform.Field{{Name: "lastValue", Type: "string"}, {Name: "online", Type: "boolean"}},
		},
		{
			Schema:      SchemaDeviceJobComplete,
			Target:      DeviceJobType,
			Capability:  "devices",
			Title:       "Complete queued job",
			Description: "Mark the head or active job as completed with an optional physical receipt.",
			Roles:       anyRole,
			Payload:     []platform.Field{{Name: "receipt", Type: "string"}, {Name: "reason", Type: "string"}},
		},
		{
			Schema:      SchemaDeviceJobBlock,
			Target:      DeviceJobType,
			Capability:  "devices",
			Title:       "Pause queued job",
			Description: "Hold the device queue on paper-out, ribbon-out or safety interlock.",
			Roles:       anyRole,
			Payload:     []platform.Field{{Name: "reason", Type: "string", Required: true}},
		},
		{
			Schema:      SchemaDeviceJobResume,
			Target:      DeviceJobType,
			Capability:  "devices",
			Title:       "Resume queued job",
			Description: "Clear a temporary block and return the job to the FIFO queue.",
			Roles:       anyRole,
			Payload:     []platform.Field{},
		},
		{
			Schema:      SchemaDeviceJobCancel,
			Target:      DeviceJobType,
			Capability:  "devices",
			Title:       "Cancel queued job",
			Description: "Remove an unprinted or blocked job so subsequent queued items can proceed.",
			Roles:       anyRole,
			Payload:     []platform.Field{{Name: "reason", Type: "string"}},
		},
		{
			Schema:      SchemaDeviceWireFired,
			Target:      DeviceWireType,
			Capability:  "devices",
			Title:       "Record wiring trigger",
			Description: "Increment trigger counter when a physical signal fires a wiring rule.",
			Automation:  true,
			Payload:     []platform.Field{},
		},
	}
}

func nextDeviceSequence(c platform.Caller, deviceID string) int64 {
	jobs, _, err := platform.Find[DeviceJob](c, platform.Query{Limit: 1000})
	if err != nil {
		return 1
	}
	var maxSeq int64
	for _, j := range jobs {
		if j.Device == deviceID && j.Sequence > maxSeq {
			maxSeq = j.Sequence
		}
	}
	return maxSeq + 1
}

func hasEarlierActiveJob(c platform.Caller, deviceID string, seq int64, selfID string) bool {
	jobs, _, err := platform.Find[DeviceJob](c, platform.Query{Limit: 1000})
	if err != nil {
		return false
	}
	for _, j := range jobs {
		if j.Archived || j.ID == selfID || j.Device != deviceID {
			continue
		}
		if j.Sequence < seq && (j.State == "queued" || j.State == "running" || j.State == "blocked") {
			return true
		}
	}
	return false
}

func (o *Owner) SubmitDevicePrint(authority platform.Authority, c platform.Caller, s *pb.Submission, now time.Time) (*pb.ChangeRecord, *platform.Error) {
	return authority.Receive(c, s, now, nil, func() (func(*pb.ChangeRecord), *platform.Error) {
		var input struct {
			Devices             []string `json:"devices"`
			Kind                string   `json:"kind"`
			Title               string   `json:"title"`
			SourceType          string   `json:"sourceType"`
			SourceID            string   `json:"sourceId"`
			Content             string   `json:"content"`
			Copies              int      `json:"copies"`
			AutoCompleteStandby bool     `json:"autoCompleteStandby"`
		}
		if json.Unmarshal(s.GetPayload(), &input) != nil {
			return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT}
		}
		input.Title = strings.TrimSpace(input.Title)
		if input.Title == "" {
			return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "Job title is required")
		}
		if input.Kind == "" {
			input.Kind = "document"
		}
		if !slices.Contains(deviceJobKinds, input.Kind) {
			return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "Unsupported job kind")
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

		created := make([]DeviceJob, 0, len(targets))
		updatedDevs := make([]Device, 0, len(targets))
		for idx, devID := range targets {
			dev, ok := platform.Get[Device](c, devID)
			if !ok || dev.Archived {
				return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_NOT_FOUND, "Device {device} was not found", devID)
			}
			seq := nextDeviceSequence(c, devID)
			state := "queued"
			var completedAt *time.Time
			receipt := ""
			if input.AutoCompleteStandby && dev.DeliveryMode == "standby" && dev.State != "maintenance" && !hasEarlierActiveJob(c, devID, seq, "") {
				state = "done"
				doneAt := now
				completedAt = &doneAt
				receipt = fmt.Sprintf("PRT-%s-%04d", dev.Name, seq)
				dev.LastSeenAt = &doneAt
				dev.LastValue = fmt.Sprintf("#%d %s", seq, input.Title)
				if dev.State == "standby" {
					dev.State = "online"
				}
				updatedDevs = append(updatedDevs, dev)
			}
			jobID := fmt.Sprintf("DJOB-%s-%04d-%s", devID, seq, rand.Text()[:6])
			if c.Replaying {
				jobID = fmt.Sprintf("DJOB-%s-%s-%d", s.GetIdempotencyKey(), devID, idx+1)
				if len(jobID) > 64 {
					jobID = jobID[:64]
				}
			}
			created = append(created, DeviceJob{
				Record:      platform.Record{ID: jobID},
				Device:      devID,
				Space:       dev.Space,
				Organ:       dev.Organ,
				Kind:        input.Kind,
				Title:       input.Title,
				SourceType:  strings.TrimSpace(input.SourceType),
				SourceID:    strings.TrimSpace(input.SourceID),
				Content:     input.Content,
				Copies:      input.Copies,
				Sequence:    seq,
				State:       state,
				RequestedBy: c.ID,
				RequestedAt: now,
				CompletedAt: completedAt,
				Receipt:     receipt,
			})
		}

		return func(r *pb.ChangeRecord) {
			for _, dev := range updatedDevs {
				c.Put(r, dev)
			}
			for _, job := range created {
				c.Put(r, job)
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

func (o *Owner) SubmitDeviceHeartbeat(authority platform.Authority, c platform.Caller, s *pb.Submission, now time.Time) (*pb.ChangeRecord, *platform.Error) {
	return authority.Receive(c, s, now, nil, func() (func(*pb.ChangeRecord), *platform.Error) {
		dev, ok := platform.Get[Device](c, s.GetTarget().GetId())
		if !ok || dev.Archived {
			return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_NOT_FOUND}
		}
		var p struct {
			LastValue string `json:"lastValue"`
			Online    bool   `json:"online"`
		}
		_ = json.Unmarshal(s.GetPayload(), &p)
		at := now
		dev.LastSeenAt = &at
		if p.LastValue != "" {
			dev.LastValue = p.LastValue
		}
		if p.Online && dev.State != "maintenance" {
			dev.State = "online"
		}
		return func(r *pb.ChangeRecord) { c.Put(r, dev) }, nil
	})
}

func (o *Owner) SubmitDeviceJobTransition(authority platform.Authority, c platform.Caller, s *pb.Submission, now time.Time) (*pb.ChangeRecord, *platform.Error) {
	return authority.Receive(c, s, now, nil, func() (func(*pb.ChangeRecord), *platform.Error) {
		job, ok := platform.Get[DeviceJob](c, s.GetTarget().GetId())
		if !ok || job.Archived {
			return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_NOT_FOUND}
		}
		var p struct {
			Receipt string `json:"receipt"`
			Reason  string `json:"reason"`
		}
		_ = json.Unmarshal(s.GetPayload(), &p)
		var updatedDev *Device
		switch s.GetSchema().GetName() {
		case SchemaDeviceJobComplete:
			if job.State == "done" || job.State == "cancelled" {
				return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_CONFLICT, "This queue job is already finished")
			}
			if dev, exists := platform.Get[Device](c, job.Device); exists && dev.State == "maintenance" {
				return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_CONFLICT, "Device is under maintenance hold; resume standby before printing")
			}
			if hasEarlierActiveJob(c, job.Device, job.Sequence, job.ID) {
				return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_CONFLICT, "FIFO queue order enforced: finish or cancel earlier queued jobs on this device first")
			}
			doneAt := now
			job.State = "done"
			job.CompletedAt = &doneAt
			if strings.TrimSpace(p.Receipt) != "" {
				job.Receipt = strings.TrimSpace(p.Receipt)
			} else if job.Receipt == "" {
				job.Receipt = fmt.Sprintf("ACK-%04d", job.Sequence)
			}
			if strings.TrimSpace(p.Reason) != "" {
				job.Reason = strings.TrimSpace(p.Reason)
			}
			if dev, exists := platform.Get[Device](c, job.Device); exists {
				dev.LastSeenAt = &doneAt
				dev.LastValue = fmt.Sprintf("#%d %s", job.Sequence, job.Title)
				if dev.State == "standby" || dev.State == "offline" {
					dev.State = "online"
				}
				updatedDev = &dev
			}
		case SchemaDeviceJobBlock:
			if job.State == "done" || job.State == "cancelled" {
				return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_CONFLICT, "Finished jobs cannot be paused")
			}
			job.State = "blocked"
			job.Reason = strings.TrimSpace(p.Reason)
		case SchemaDeviceJobResume:
			if job.State != "blocked" {
				return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_CONFLICT, "Only paused jobs can be resumed")
			}
			job.State = "queued"
			job.Reason = ""
		case SchemaDeviceJobCancel:
			if job.State == "done" || job.State == "cancelled" {
				return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_CONFLICT, "This queue job is already finished")
			}
			doneAt := now
			job.State = "cancelled"
			job.CompletedAt = &doneAt
			job.Reason = strings.TrimSpace(p.Reason)
		default:
			return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_UNKNOWN_SCHEMA}
		}
		return func(r *pb.ChangeRecord) {
			if updatedDev != nil {
				c.Put(r, *updatedDev)
			}
			c.Put(r, job)
		}, nil
	})
}

func (o *Owner) SubmitDeviceWireFired(authority platform.Authority, c platform.Caller, s *pb.Submission, now time.Time) (*pb.ChangeRecord, *platform.Error) {
	return authority.Receive(c, s, now, nil, func() (func(*pb.ChangeRecord), *platform.Error) {
		wire, ok := platform.Get[DeviceWire](c, s.GetTarget().GetId())
		if !ok || wire.Archived {
			return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_NOT_FOUND}
		}
		at := now
		wire.TriggeredCount++
		wire.LastTriggeredAt = &at
		return func(r *pb.ChangeRecord) { c.Put(r, wire) }, nil
	})
}
