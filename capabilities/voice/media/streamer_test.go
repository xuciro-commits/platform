package media

import (
	"encoding/binary"
	"net"
	"strings"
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

func TestBridgePrefersPCMUWhenRecordingOrStreaming(t *testing.T) {
	browserSDP := []byte(strings.Join([]string{
		"v=0",
		"o=- 1 2 IN IP4 127.0.0.1",
		"s=-",
		"c=IN IP4 127.0.0.1",
		"t=0 0",
		"m=audio 9 UDP/TLS/RTP/SAVPF 111 0 110 126",
		"a=rtpmap:111 opus/48000/2",
		"a=rtpmap:0 PCMU/8000",
		"a=rtpmap:110 telephone-event/48000",
		"a=rtpmap:126 telephone-event/8000",
		"",
	}, "\r\n"))

	plainBridge, err := NewWithConfig(Config{Address: net.ParseIP("127.0.0.1")}, browserSDP)
	if err != nil {
		t.Fatalf("NewWithConfig plain: %v", err)
	}
	defer plainBridge.Close()
	plainOffer := string(plainBridge.Offer())
	if !strings.Contains(plainOffer, "opus/48000") || !strings.Contains(plainOffer, "PCMU/8000") {
		t.Fatalf("plain bridge should offer both opus and PCMU, got:\n%s", plainOffer)
	}

	streamBridge, err := NewWithConfig(Config{
		Address:  net.ParseIP("127.0.0.1"),
		Streamer: NewLiveStreamer(func(SpeechSegment) {}),
	}, browserSDP)
	if err != nil {
		t.Fatalf("NewWithConfig streamer: %v", err)
	}
	defer streamBridge.Close()
	streamOffer := string(streamBridge.Offer())
	if strings.Contains(streamOffer, "opus/48000") {
		t.Fatalf("streaming bridge should offer PCMU only when browser supports PCMU, got:\n%s", streamOffer)
	}
	if !strings.Contains(streamOffer, "PCMU/8000") {
		t.Fatalf("streaming bridge must offer PCMU/8000, got:\n%s", streamOffer)
	}

	phoneDesc, err := parse(browserSDP)
	if err != nil {
		t.Fatalf("parse phone sdp: %v", err)
	}
	pvDefault, _, ok := shared(phoneDesc, plainBridge.browser, false)
	if !ok || pvDefault.name != "opus" {
		t.Fatalf("default shared codec should be opus, got %+v ok=%v", pvDefault, ok)
	}
	pvPCMU, _, ok := shared(phoneDesc, streamBridge.browser, true)
	if !ok || pvPCMU.name != "pcmu" {
		t.Fatalf("preferPCMU shared codec should be pcmu, got %+v ok=%v", pvPCMU, ok)
	}
}
