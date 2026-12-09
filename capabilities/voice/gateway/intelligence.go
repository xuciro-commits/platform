package gateway

import (
	"slices"
	"strings"
	"sync"
	"time"

	"platformvoice/transcribe"
)

// MissedCall represents an actionable missed inbound call scoped to authorized members
// so it can be surfaced in the member's Inbox for one-click callback.
type MissedCall struct {
	ID            string    `json:"id"`
	Tenant        string    `json:"tenant"`
	CallID        string    `json:"callId"`
	Number        string    `json:"number"`
	LineID        string    `json:"lineId"`
	Scope         Scope     `json:"scope"`
	TargetMembers []string  `json:"targetMembers"`
	Reason        string    `json:"reason"`
	OccurredAt    time.Time `json:"occurredAt"`
	Dismissed     bool      `json:"dismissed"`
}

// IntelligenceStore keeps missed-call callback items and post-call transcription/summary
// artifacts in memory for the gateway control plane.
type IntelligenceStore struct {
	Captions *CaptionHub
	mu       sync.RWMutex
	missed   map[string]*MissedCall
	order    []string
	intel    map[string]transcribe.Intelligence
}

func NewIntelligenceStore() *IntelligenceStore {
	return &IntelligenceStore{
		Captions: NewCaptionHub(),
		missed:   map[string]*MissedCall{},
		intel:    map[string]transcribe.Intelligence{},
	}
}

// RecordMissed stores a missed inbound call for its authorized target member(s).
func (s *IntelligenceStore) RecordMissed(item MissedCall) {
	if s == nil || item.ID == "" {
		return
	}
	if item.OccurredAt.IsZero() {
		item.OccurredAt = time.Now().UTC()
	}
	item.TargetMembers = dedupeTrim(item.TargetMembers)
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, exists := s.missed[item.ID]; !exists {
		s.order = append(s.order, item.ID)
	}
	cp := item
	s.missed[item.ID] = &cp
}

// ListMissed returns non-dismissed missed calls visible to the given tenant and member.
// Personal-line privacy is strictly enforced: only members present in TargetMembers see the item.
func (s *IntelligenceStore) ListMissed(tenant, member string) []MissedCall {
	if s == nil || strings.TrimSpace(member) == "" {
		return []MissedCall{}
	}
	member = strings.TrimSpace(member)
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := []MissedCall{}
	for i := len(s.order) - 1; i >= 0; i-- {
		item := s.missed[s.order[i]]
		if item == nil || item.Dismissed {
			continue
		}
		if !sameTenant(tenant, item.Tenant) {
			continue
		}
		if !slices.Contains(item.TargetMembers, member) {
			continue
		}
		out = append(out, *item)
	}
	return out
}

// DismissMissed marks a missed call as handled by an authorized member.
func (s *IntelligenceStore) DismissMissed(tenant, member, id string) error {
	if s == nil {
		return ErrLineNotFound
	}
	member = strings.TrimSpace(member)
	s.mu.Lock()
	defer s.mu.Unlock()
	item, ok := s.missed[id]
	if !ok {
		return ErrLineNotFound
	}
	if !sameTenant(tenant, item.Tenant) || !slices.Contains(item.TargetMembers, member) {
		return ErrForbidden
	}
	item.Dismissed = true
	return nil
}

// SaveIntelligence stores the post-call transcript and structured summary for a call.
func (s *IntelligenceStore) SaveIntelligence(intel transcribe.Intelligence) {
	if s == nil || intel.CallID == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.intel[intel.CallID] = intel
}

// GetIntelligence retrieves stored post-call transcription and summary by call ID.
func (s *IntelligenceStore) GetIntelligence(callID string) (transcribe.Intelligence, bool) {
	if s == nil {
		return transcribe.Intelligence{}, false
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	v, ok := s.intel[callID]
	return v, ok
}
