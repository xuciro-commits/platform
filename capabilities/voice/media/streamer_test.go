package media

import (
	"encoding/binary"
	"sync"
	"testing"
)

func TestLiveStreamerEmitsSeparateAgentAndRemoteUtterances(t *testing.T) {
	var mu sync.Mutex
	var got []SpeechSegment
	st := NewLiveStreamer(func(seg SpeechSegment) {
		mu.Lock()
		got = append(got, seg)
		mu.Unlock()
	})

	// 20ms frame = 160 bytes at 8kHz.
	// 0x00 decodes to high-amplitude PCM (~-32124), 0x7f decodes to 0 (silence).
	loud := make([]byte, 160)
	for i := range loud {
		loud[i] = 0x00
	}
	silent := make([]byte, 160)
	for i := range silent {
		silent[i] = 0x7f
	}

	// Agent speaks 500ms (25 frames) then 600ms silence (30 frames) -> should emit 1 agent segment.
	for i := 0; i < 25; i++ {
		st.WriteBrowser(loud)
	}
	for i := 0; i < 30; i++ {
		st.WriteBrowser(silent)
	}

	// Remote speaks 500ms (25 frames), then Close() flushes pending utterance.
	for i := 0; i < 25; i++ {
		st.WritePhone(loud)
	}
	st.Close()

	mu.Lock()
	defer mu.Unlock()
	if len(got) != 2 {
		t.Fatalf("expected 2 segments (agent + remote), got %d", len(got))
	}
	speakers := map[string]bool{}
	for _, seg := range got {
		speakers[seg.Speaker] = true
		if len(seg.WAV) <= 44 || string(seg.WAV[0:4]) != "RIFF" {
			t.Fatalf("invalid WAV emitted for %s: len=%d", seg.Speaker, len(seg.WAV))
		}
		channels := binary.LittleEndian.Uint16(seg.WAV[22:24])
		rate := binary.LittleEndian.Uint32(seg.WAV[24:28])
		if channels != 1 || rate != 8000 {
			t.Fatalf("expected 1ch 8000Hz mono WAV, got %dch %dHz", channels, rate)
		}
	}
	if !speakers["agent"] || !speakers["remote"] {
		t.Fatalf("expected both agent and remote speakers, got %+v", speakers)
	}
}
