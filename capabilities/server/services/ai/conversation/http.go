package conversation

import (
	"encoding/json"
	"fmt"
	"net/http"
	pb "platformkernel/gen/platform/kernel/v1alpha1"
	"platformserver/platform"
	"strings"
	"time"
)

func ServeRead(
	w http.ResponseWriter,
	tenant, id string,
	now time.Time,
	writeOut func(http.ResponseWriter, int, any),
) {
	id = strings.TrimSpace(id)
	s := HubFor(tenant).GetOrCreate(id, now)
	writeOut(w, http.StatusOK, s.Snapshot())
}

func ServeInput(
	w http.ResponseWriter,
	r *http.Request,
	tenant, id string,
	m platform.Member,
	engine Engine,
	replyErr func(http.ResponseWriter, *platform.Error),
	writeOut func(http.ResponseWriter, int, any),
) {
	id = strings.TrimSpace(id)
	if id == "" {
		replyErr(w, platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "Conversation ID is required"))
		return
	}
	var in ConversationInput
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&in) != nil {
		replyErr(w, platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "Invalid conversation event payload"))
		return
	}
	if in.HumanMember == "" && !m.Agent {
		in.HumanMember = m.ID
	}
	s := HubFor(tenant).GetOrCreate(id, engine.now())
	snap := engine.HandleInput(r.Context(), m, s, in)
	writeOut(w, http.StatusOK, snap)
}

func ServeStream(
	w http.ResponseWriter,
	r *http.Request,
	tenant, id string,
	now time.Time,
) {
	id = strings.TrimSpace(id)
	s := HubFor(tenant).GetOrCreate(id, now)
	snap, ch, unsub := s.Subscribe()
	defer unsub()

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	flusher, _ := w.(http.Flusher)

	initEvt := ConversationEvent{
		Type:           "session.snapshot",
		ConversationID: id,
		At:             now,
		Snapshot:       &snap,
	}
	if raw, err := json.Marshal(initEvt); err == nil {
		_, _ = fmt.Fprintf(w, "event: conversation\ndata: %s\n\n", raw)
		if flusher != nil {
			flusher.Flush()
		}
	}

	tick := time.NewTicker(15 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-tick.C:
			if _, err := fmt.Fprint(w, ": keepalive\n\n"); err != nil {
				return
			}
			if flusher != nil {
				flusher.Flush()
			}
		case evt := <-ch:
			raw, err := json.Marshal(evt)
			if err != nil {
				continue
			}
			if _, err := fmt.Fprintf(w, "event: conversation\ndata: %s\n\n", raw); err != nil {
				return
			}
			if flusher != nil {
				flusher.Flush()
			}
		}
	}
}
