package media

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
)

func TestStereoRecorderWritesValidTwoChannelWAV(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "call-1.wav")
	rec := NewStereoRecorder(path)

	// 160 bytes of PCMU = 20ms at 8kHz on each leg.
	agentFrame := make([]byte, 160)
	remoteFrame := make([]byte, 160)
	for i := range agentFrame {
		agentFrame[i] = 0x00  // non-zero u-law sample
		remoteFrame[i] = 0x7f // near-silence u-law sample
	}
	rec.WriteBrowser(agentFrame)
	rec.WritePhone(remoteFrame)
	if rec.Samples() != 160 {
		t.Fatalf("expected 160 samples, got %d", rec.Samples())
	}
	if err := rec.Close(); err != nil {
		t.Fatalf("Close failed: %v", err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read wav: %v", err)
	}
	if len(raw) != 44+160*4 {
		t.Fatalf("unexpected wav length: %d", len(raw))
	}
	if string(raw[0:4]) != "RIFF" || string(raw[8:12]) != "WAVE" {
		t.Fatalf("invalid wav header")
	}
	channels := binary.LittleEndian.Uint16(raw[22:24])
	sampleRate := binary.LittleEndian.Uint32(raw[24:28])
	if channels != 2 || sampleRate != 8000 {
		t.Fatalf("expected 2ch 8000Hz, got %dch %dHz", channels, sampleRate)
	}
	leftSample := int16(binary.LittleEndian.Uint16(raw[44:46]))
	rightSample := int16(binary.LittleEndian.Uint16(raw[46:48]))
	if leftSample == 0 || rightSample != 0 {
		t.Fatalf("expected distinct left/right decoded samples, got left=%d right=%d", leftSample, rightSample)
	}
}
