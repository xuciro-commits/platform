package gateway

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"time"
)

// StatusSnapshot is the redacted runtime view exposed by /status.
// It never includes SIP passwords or platform tokens.
type StatusSnapshot struct {
	Status  string         `json:"status"`
	Address string         `json:"address,omitempty"`
	Realm   string         `json:"realm"`
	Devices []DeviceStatus `json:"devices"`
	Lines   []LineStatus   `json:"lines,omitempty"`
}

type DeviceStatus struct {
	ID               string     `json:"id,omitempty"`
	Tenant           string     `json:"tenant,omitempty"`
	Trunk            string     `json:"trunk"`
	Online           bool       `json:"online"`
	Health           string     `json:"health"`
	Expires          *time.Time `json:"expires,omitempty"`
	LastRegisteredAt *time.Time `json:"lastRegisteredAt,omitempty"`
	AuthFailures     int        `json:"authFailures,omitempty"`
	ActiveCalls      int        `json:"activeCalls"`
	MaxConcurrent    int        `json:"maxConcurrent"`
}

type LineStatus struct {
	ID       string   `json:"id"`
	Tenant   string   `json:"tenant,omitempty"`
	DeviceID string   `json:"deviceId"`
	Number   string   `json:"number,omitempty"`
	SimSlot  string   `json:"simSlot,omitempty"`
	Scope    Scope    `json:"scope"`
	Owner    string   `json:"owner,omitempty"`
	Members  []string `json:"members,omitempty"`
	Enabled  bool     `json:"enabled"`
	Online   bool     `json:"online"`
	Health   string   `json:"health"`
	Busy     bool     `json:"busy"`
}

func (g *Gateway) Status(dir *Directory) StatusSnapshot {
	regs := map[string]Registration{}
	for _, r := range g.Registrations() {
		regs[r.Trunk] = r
	}
	g.mu.Lock()
	addr := g.listenAddr
	realm := g.cfg.Realm
	activeCounts := make(map[string]int, len(g.active))
	for trunk, calls := range g.active {
		activeCounts[trunk] = len(calls)
	}
	trunks := make([]string, 0, len(g.cfg.Trunks))
	for trunk := range g.cfg.Trunks {
		trunks = append(trunks, trunk)
	}
	limits := make(map[string]int, len(g.limits))
	for trunk, n := range g.limits {
		limits[trunk] = n
	}
	healthMap := make(map[string]trunkHealth, len(g.health))
	for trunk, h := range g.health {
		healthMap[trunk] = h
	}
	g.mu.Unlock()
	healthOf := func(trunk string, online bool) (string, *time.Time, int) {
		h := healthMap[trunk]
		var lastReg *time.Time
		if !h.LastRegisteredAt.IsZero() {
			t := h.LastRegisteredAt
			lastReg = &t
		}
		if online {
			return "online", lastReg, h.AuthFailures
		}
		if h.AuthFailures > 0 {
			return "auth_error", lastReg, h.AuthFailures
		}
		if h.EverRegistered {
			return "expired", lastReg, 0
		}
		return "offline", lastReg, 0
	}
	slices.Sort(trunks)

	limitOf := func(trunk string) int {
		if n := limits[trunk]; n > 0 {
			return n
		}
		return 1
	}

	snap := StatusSnapshot{Status: "ok", Address: addr, Realm: realm}
	if dir != nil {
		devs := dir.Devices()
		devByID := make(map[string]DeviceStatus, len(devs))
		for _, dev := range devs {
			ds := DeviceStatus{
				ID:            dev.ID,
				Tenant:        dev.Tenant,
				Trunk:         dev.Trunk,
				ActiveCalls:   activeCounts[dev.Trunk],
				MaxConcurrent: dev.limit(),
			}
			if reg, ok := regs[dev.Trunk]; ok {
				exp := reg.Expires
				ds.Online = true
				ds.Expires = &exp
			}
			ds.Health, ds.LastRegisteredAt, ds.AuthFailures = healthOf(dev.Trunk, ds.Online)
			snap.Devices = append(snap.Devices, ds)
			devByID[dev.ID] = ds
		}
		for _, line := range dir.Lines() {
			ds := devByID[line.DeviceID]
			snap.Lines = append(snap.Lines, LineStatus{
				ID:       line.ID,
				Tenant:   line.Tenant,
				DeviceID: line.DeviceID,
				Number:   line.Number,
				SimSlot:  line.SimSlot,
				Scope:    line.Scope,
				Owner:    line.Owner,
				Members:  line.Members,
				Enabled:  line.Enabled,
				Online:   ds.Online,
				Health:   ds.Health,
				Busy:     ds.ActiveCalls >= ds.MaxConcurrent && ds.MaxConcurrent > 0,
			})
		}
		return snap
	}

	for _, trunk := range trunks {
		ds := DeviceStatus{
			Trunk:         trunk,
			ActiveCalls:   activeCounts[trunk],
			MaxConcurrent: limitOf(trunk),
		}
		if reg, ok := regs[trunk]; ok {
			exp := reg.Expires
			ds.Online = true
			ds.Expires = &exp
		}
		ds.Health, ds.LastRegisteredAt, ds.AuthFailures = healthOf(trunk, ds.Online)
		snap.Devices = append(snap.Devices, ds)
	}
	return snap
}

// StatusHandler serves /healthz and /status for local orchestration and monitoring.
func StatusHandler(g *Gateway, dir *Directory) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
	})
	mux.HandleFunc("/status", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		snap := g.Status(dir)
		_ = json.NewEncoder(w).Encode(snap)
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/") {
			http.NotFound(w, r)
			return
		}
		mux.ServeHTTP(w, r)
	})
}
