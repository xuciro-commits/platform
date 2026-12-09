package gateway

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
)

const SimSlotHeader = "X-VSA-SIMSLOT"

type Scope string

const (
	ScopePersonal Scope = "personal"
	ScopeShared   Scope = "shared"
)

type PreferenceMode string

const (
	PreferenceAuto     PreferenceMode = "auto"
	PreferencePersonal PreferenceMode = "personal"
	PreferenceShared   PreferenceMode = "shared"
	PreferenceLine     PreferenceMode = "line"
)

// OutboundPreference stores a member's default outbound line selection policy.
type OutboundPreference struct {
	Mode   PreferenceMode `json:"mode"`
	LineID string         `json:"lineId,omitempty"`
}

var (
	ErrForbidden    = errors.New("voice gateway: the member is not allowed to use this phone line")
	ErrLineNotFound = errors.New("voice gateway: the phone line does not exist")
)

// Device is a physical phone or SIP gateway endpoint owned by the platform.
// Concurrency leases are enforced at the Device level (MaxConcurrent=1 for a
// single-channel dual-SIM phone, N for a multi-port hardware gateway).
type Device struct {
	ID            string `json:"id"`
	Tenant        string `json:"tenant,omitempty"`
	Trunk         string `json:"trunk"`
	MaxConcurrent int    `json:"maxConcurrent,omitempty"`
}

func (d Device) limit() int {
	if d.MaxConcurrent <= 0 {
		return 1
	}
	return d.MaxConcurrent
}

// Line is a logical phone number / SIM slot exposed to members with independent
// ownership and authorization. Multiple lines may share a single Device.
type Line struct {
	ID                   string   `json:"id"`
	Tenant               string   `json:"tenant,omitempty"`
	DeviceID             string   `json:"deviceId"`
	Number               string   `json:"number,omitempty"`
	SimSlot              string   `json:"simSlot,omitempty"`
	Scope                Scope    `json:"scope"`
	Owner                string   `json:"owner,omitempty"`
	Members              []string `json:"members,omitempty"`
	Enabled              bool     `json:"enabled"`
	AllowInboundBusiness bool     `json:"allowInboundBusiness,omitempty"`
}

// Route pairs an authorized Line with the Device that carries its SIP session.
type Route struct {
	Line   Line
	Device Device
}

// InboundDecision captures how an incoming call should be handled under the
// line's privacy and authorization rules.
type InboundDecision struct {
	Matched       bool
	PrivateIgnore bool
	Line          Line
	Device        Device
	Candidates    []string
	Preferred     string
	CanWiden      bool
}

// Directory is the single source of truth for devices, lines, ownership, and
// routing authorization inside the voice gateway.
type Directory struct {
	mu      sync.RWMutex
	devices map[string]Device
	byTrunk map[string]Device
	lines   map[string]Line
	prefs   map[string]OutboundPreference
}

func NewDirectory(devices []Device, lines []Line) (*Directory, error) {
	d := &Directory{}
	if err := d.Set(devices, lines); err != nil {
		return nil, err
	}
	return d, nil
}

func (d *Directory) Set(devices []Device, lines []Line) error {
	devMap := make(map[string]Device, len(devices))
	trunkMap := make(map[string]Device, len(devices))
	for _, dev := range devices {
		dev.ID = strings.TrimSpace(dev.ID)
		dev.Tenant = strings.TrimSpace(dev.Tenant)
		dev.Trunk = strings.TrimSpace(dev.Trunk)
		if dev.ID == "" || dev.Trunk == "" {
			return fmt.Errorf("voice directory: device %q needs id and trunk", dev.ID)
		}
		if _, dup := devMap[dev.ID]; dup {
			return fmt.Errorf("voice directory: duplicate device %q", dev.ID)
		}
		if _, dup := trunkMap[dev.Trunk]; dup {
			return fmt.Errorf("voice directory: duplicate trunk %q", dev.Trunk)
		}
		dev.MaxConcurrent = dev.limit()
		devMap[dev.ID] = dev
		trunkMap[dev.Trunk] = dev
	}

	lineMap := make(map[string]Line, len(lines))
	for _, line := range lines {
		line.ID = strings.TrimSpace(line.ID)
		line.Tenant = strings.TrimSpace(line.Tenant)
		line.DeviceID = strings.TrimSpace(line.DeviceID)
		line.Number = strings.TrimSpace(line.Number)
		line.SimSlot = strings.TrimSpace(line.SimSlot)
		line.Owner = strings.TrimSpace(line.Owner)
		if line.ID == "" {
			return errors.New("voice directory: line id is required")
		}
		if _, dup := lineMap[line.ID]; dup {
			return fmt.Errorf("voice directory: duplicate line %q", line.ID)
		}
		dev, ok := devMap[line.DeviceID]
		if !ok {
			return fmt.Errorf("voice directory: line %q references unknown device %q", line.ID, line.DeviceID)
		}
		if line.Tenant == "" {
			line.Tenant = dev.Tenant
		}
		if dev.Tenant != "" && line.Tenant != dev.Tenant {
			return fmt.Errorf("voice directory: line %q tenant %q mismatches device tenant %q", line.ID, line.Tenant, dev.Tenant)
		}
		switch line.Scope {
		case ScopePersonal:
			if line.Owner == "" {
				return fmt.Errorf("voice directory: personal line %q requires an owner", line.ID)
			}
			line.Members = nil
		case ScopeShared:
			line.Members = dedupeTrim(line.Members)
		default:
			return fmt.Errorf("voice directory: line %q has invalid scope %q", line.ID, line.Scope)
		}
		lineMap[line.ID] = line
	}

	d.mu.Lock()
	d.devices = devMap
	d.byTrunk = trunkMap
	d.lines = lineMap
	if d.prefs == nil {
		d.prefs = map[string]OutboundPreference{}
	}
	d.mu.Unlock()
	return nil
}

func dedupeTrim(in []string) []string {
	out := make([]string, 0, len(in))
	for _, v := range in {
		v = strings.TrimSpace(v)
		if v != "" && !slices.Contains(out, v) {
			out = append(out, v)
		}
	}
	return out
}

func (d *Directory) Devices() []Device {
	d.mu.RLock()
	defer d.mu.RUnlock()
	out := make([]Device, 0, len(d.devices))
	for _, dev := range d.devices {
		out = append(out, dev)
	}
	slices.SortFunc(out, func(a, b Device) int { return strings.Compare(a.ID, b.ID) })
	return out
}

func (d *Directory) Lines() []Line {
	d.mu.RLock()
	defer d.mu.RUnlock()
	out := make([]Line, 0, len(d.lines))
	for _, line := range d.lines {
		cp := line
		cp.Members = slices.Clone(line.Members)
		out = append(out, cp)
	}
	slices.SortFunc(out, func(a, b Line) int { return strings.Compare(a.ID, b.ID) })
	return out
}

func (d *Directory) DeviceLimits() map[string]int {
	d.mu.RLock()
	defer d.mu.RUnlock()
	out := make(map[string]int, len(d.devices))
	for _, dev := range d.devices {
		out[dev.Trunk] = dev.limit()
	}
	return out
}

func (l Line) allowsMember(member string) bool {
	if member == "" {
		return false
	}
	switch l.Scope {
	case ScopePersonal:
		return l.Owner == member
	case ScopeShared:
		return slices.Contains(l.Members, member)
	default:
		return false
	}
}

func sameTenant(reqTenant, resTenant string) bool {
	if reqTenant == "" && resTenant == "" {
		return true
	}
	if reqTenant == "" || resTenant == "" {
		return resTenant == ""
	}
	return reqTenant == resTenant
}

// OutboundRoutes resolves the ordered list of authorized routes for an outbound
// call. When explicitLineID is non-empty, it strictly authorizes that single line
// and never falls back to another line.
func (d *Directory) OutboundRoutes(tenant, member, explicitLineID string) ([]Route, error) {
	d.mu.RLock()
	defer d.mu.RUnlock()

	if explicitLineID != "" {
		line, ok := d.lines[explicitLineID]
		if !ok {
			return nil, ErrLineNotFound
		}
		if !sameTenant(tenant, line.Tenant) {
			return nil, ErrForbidden
		}
		if !line.allowsMember(member) {
			return nil, ErrForbidden
		}
		if !line.Enabled {
			return nil, ErrNotRegistered
		}
		dev, ok := d.devices[line.DeviceID]
		if !ok || !sameTenant(tenant, dev.Tenant) {
			return nil, ErrForbidden
		}
		return []Route{{Line: line, Device: dev}}, nil
	}

	pref := d.prefs[prefKey(tenant, member)]
	if pref.Mode == PreferenceLine && pref.LineID != "" {
		line, ok := d.lines[pref.LineID]
		if !ok {
			return nil, ErrLineNotFound
		}
		if !sameTenant(tenant, line.Tenant) || !line.allowsMember(member) {
			return nil, ErrForbidden
		}
		if !line.Enabled {
			return nil, ErrNotRegistered
		}
		dev, ok := d.devices[line.DeviceID]
		if !ok || !sameTenant(tenant, dev.Tenant) {
			return nil, ErrForbidden
		}
		return []Route{{Line: line, Device: dev}}, nil
	}

	var personal, shared []Route
	for _, line := range d.lines {
		if !line.Enabled || !sameTenant(tenant, line.Tenant) || !line.allowsMember(member) {
			continue
		}
		dev, ok := d.devices[line.DeviceID]
		if !ok || !sameTenant(tenant, dev.Tenant) {
			continue
		}
		route := Route{Line: line, Device: dev}
		if line.Scope == ScopePersonal {
			personal = append(personal, route)
		} else {
			shared = append(shared, route)
		}
	}
	cmp := func(a, b Route) int { return strings.Compare(a.Line.ID, b.Line.ID) }
	slices.SortFunc(personal, cmp)
	slices.SortFunc(shared, cmp)
	var routes []Route
	switch pref.Mode {
	case PreferencePersonal:
		routes = personal
	case PreferenceShared:
		routes = shared
	default:
		routes = append(personal, shared...)
	}
	if len(routes) == 0 {
		return nil, ErrForbidden
	}
	return routes, nil
}

// ResolveInbound maps an incoming SIP leg (trunk + optional SIM slot / dialed
// number) to its configured Line and Device.
func (d *Directory) ResolveInbound(trunk, simSlot, dialed string) (Line, Device, bool) {
	d.mu.RLock()
	defer d.mu.RUnlock()

	dev, ok := d.byTrunk[trunk]
	if !ok {
		return Line{}, Device{}, false
	}
	var enabled []Line
	for _, line := range d.lines {
		if line.DeviceID == dev.ID && line.Enabled {
			enabled = append(enabled, line)
		}
	}
	slices.SortFunc(enabled, func(a, b Line) int { return strings.Compare(a.ID, b.ID) })
	if simSlot = strings.TrimSpace(simSlot); simSlot != "" {
		for _, line := range enabled {
			if line.SimSlot == simSlot {
				return line, dev, true
			}
		}
		return Line{}, Device{}, false
	}
	if dialed = strings.TrimSpace(dialed); dialed != "" {
		for _, line := range enabled {
			if line.Number != "" && line.Number == dialed {
				return line, dev, true
			}
		}
	}
	if len(enabled) == 1 {
		return enabled[0], dev, true
	}
	return Line{}, Device{}, false
}

// DecideInbound enforces personal-line privacy and shared-line authorization
// before applying CRM contact owner preference.
func (d *Directory) DecideInbound(trunk, simSlot, dialed, crmOwner string) InboundDecision {
	line, dev, ok := d.ResolveInbound(trunk, simSlot, dialed)
	if !ok {
		return InboundDecision{}
	}
	dec := InboundDecision{Matched: true, Line: line, Device: dev}
	switch line.Scope {
	case ScopePersonal:
		if !line.AllowInboundBusiness {
			dec.PrivateIgnore = true
			return dec
		}
		dec.Candidates = []string{line.Owner}
		dec.Preferred = line.Owner
		dec.CanWiden = false
	case ScopeShared:
		dec.Candidates = slices.Clone(line.Members)
		if crmOwner != "" && slices.Contains(line.Members, crmOwner) {
			dec.Preferred = crmOwner
		}
		dec.CanWiden = dec.Preferred != "" && len(line.Members) > 1
	}
	return dec
}

func prefKey(tenant, member string) string {
	return strings.TrimSpace(tenant) + "\x00" + strings.TrimSpace(member)
}

func (d *Directory) MemberPreference(tenant, member string) OutboundPreference {
	d.mu.RLock()
	defer d.mu.RUnlock()
	if p, ok := d.prefs[prefKey(tenant, member)]; ok && p.Mode != "" {
		return p
	}
	return OutboundPreference{Mode: PreferenceAuto}
}

func (d *Directory) SetMemberPreference(tenant, member string, pref OutboundPreference) error {
	tenant = strings.TrimSpace(tenant)
	member = strings.TrimSpace(member)
	if member == "" {
		return ErrForbidden
	}
	if pref.Mode == "" {
		pref.Mode = PreferenceAuto
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	switch pref.Mode {
	case PreferenceAuto, PreferencePersonal, PreferenceShared:
		pref.LineID = ""
	case PreferenceLine:
		pref.LineID = strings.TrimSpace(pref.LineID)
		line, ok := d.lines[pref.LineID]
		if !ok {
			return ErrLineNotFound
		}
		if !sameTenant(tenant, line.Tenant) || !line.allowsMember(member) {
			return ErrForbidden
		}
	default:
		return fmt.Errorf("voice directory: invalid outbound preference mode %q", pref.Mode)
	}
	if d.prefs == nil {
		d.prefs = map[string]OutboundPreference{}
	}
	d.prefs[prefKey(tenant, member)] = pref
	return nil
}
