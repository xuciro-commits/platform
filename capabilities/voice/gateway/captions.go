package gateway

import (
	"sync"
	"time"
)

const maxCaptionHistory = 200

// CaptionEvent is one real-time utterance emitted during an active call.
type CaptionEvent struct {
	CallID    string    `json:"callId"`
	Seq       int       `json:"seq"`
	Speaker   string    `json:"speaker"` // "员工" or "对方"
	Start     float64   `json:"start"`
	End       float64   `json:"end"`
	Text      string    `json:"text"`
	Model     string    `json:"model,omitempty"`
	ElapsedMs int64     `json:"elapsedMs,omitempty"`
	At        time.Time `json:"at"`
}

// CaptionHub fans out live captions per call ID to SSE subscribers while keeping
// a bounded replay history so browser reconnects never lose mid-call text.
type CaptionHub struct {
	mu        sync.RWMutex
	history   map[string][]CaptionEvent
	subs      map[string]map[chan CaptionEvent]struct{}
	seq       map[string]int
	onPublish func(CaptionEvent)
}

func (h *CaptionHub) SetOnPublish(fn func(CaptionEvent)) {
	if h == nil {
		return
	}
	h.mu.Lock()
	h.onPublish = fn
	h.mu.Unlock()
}

func NewCaptionHub() *CaptionHub {
	return &CaptionHub{
		history: map[string][]CaptionEvent{},
		subs:    map[string]map[chan CaptionEvent]struct{}{},
		seq:     map[string]int{},
	}
}

// Publish records a caption event and pushes it to all active subscribers for that call.
func (h *CaptionHub) Publish(evt CaptionEvent) CaptionEvent {
	if h == nil || evt.CallID == "" || evt.Text == "" {
		return evt
	}
	if evt.At.IsZero() {
		evt.At = time.Now().UTC()
	}
	h.mu.Lock()
	h.seq[evt.CallID]++
	evt.Seq = h.seq[evt.CallID]
	list := append(h.history[evt.CallID], evt)
	if len(list) > maxCaptionHistory {
		list = list[len(list)-maxCaptionHistory:]
	}
	h.history[evt.CallID] = list
	for ch := range h.subs[evt.CallID] {
		select {
		case ch <- evt:
		default:
			// Drop if subscriber is stalled so publishing never blocks.
		}
	}
	hook := h.onPublish
	h.mu.Unlock()
	if hook != nil {
		go hook(evt)
	}
	return evt
}

// Subscribe returns a snapshot of past captions for callID, a live channel for new
// captions, and an unsubscribe cleanup function.
func (h *CaptionHub) Subscribe(callID string) ([]CaptionEvent, <-chan CaptionEvent, func()) {
	ch := make(chan CaptionEvent, 32)
	if h == nil {
		close(ch)
		return nil, ch, func() {}
	}
	h.mu.Lock()
	hist := append([]CaptionEvent(nil), h.history[callID]...)
	if h.subs[callID] == nil {
		h.subs[callID] = map[chan CaptionEvent]struct{}{}
	}
	h.subs[callID][ch] = struct{}{}
	h.mu.Unlock()

	unsub := func() {
		h.mu.Lock()
		if set := h.subs[callID]; set != nil {
			delete(set, ch)
			if len(set) == 0 {
				delete(h.subs, callID)
			}
		}
		h.mu.Unlock()
	}
	return hist, ch, unsub
}

// History returns all recorded caption events for callID.
func (h *CaptionHub) History(callID string) []CaptionEvent {
	if h == nil {
		return nil
	}
	h.mu.RLock()
	defer h.mu.RUnlock()
	return append([]CaptionEvent(nil), h.history[callID]...)
}
