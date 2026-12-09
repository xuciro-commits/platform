package transcribe

import (
	"context"
	"encoding/binary"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestFormatIntelligenceComment(t *testing.T) {
	intel := Intelligence{
		CallID: "CALL-2026-000010",
		Transcript: Transcript{
			Text: "[员工] 明天下午发报价。\n[对方] 好的谢谢。",
		},
		Summary: &Summary{
			Summary:   "双方确认明天下午发送报价单。",
			KeyPoints: []string{"确认报价时间"},
			ActionItems: []ActionItem{
				{Owner: "员工", Task: "发送报价单", Due: "明天下午"},
			},
		},
	}
	got := FormatIntelligenceComment(intel)
	for _, want := range []string{"### AI 通话纪要", "双方确认明天下午发送报价单。", "核心要点", "[员工] 发送报价单（截止：明天下午）", "### 通话逐字稿", "[对方] 好的谢谢。"} {
		if !strings.Contains(got, want) {
			t.Fatalf("expected comment to contain %q, got:\n%s", want, got)
		}
	}
}

func TestCompressToM4A(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not installed in test environment")
	}
	dir := t.TempDir()
	wavPath := filepath.Join(dir, "CALL-TEST.wav")
	// Write a valid 1-second stereo 8kHz 16-bit PCM WAV (32044 bytes).
	const dataSize = 8000 * 2 * 2
	buf := make([]byte, 44+dataSize)
	copy(buf[0:4], "RIFF")
	binary.LittleEndian.PutUint32(buf[4:8], uint32(36+dataSize))
	copy(buf[8:12], "WAVE")
	copy(buf[12:16], "fmt ")
	binary.LittleEndian.PutUint32(buf[16:20], 16)
	binary.LittleEndian.PutUint16(buf[20:22], 1)
	binary.LittleEndian.PutUint16(buf[22:24], 2)
	binary.LittleEndian.PutUint32(buf[24:28], 8000)
	binary.LittleEndian.PutUint32(buf[28:32], 8000*4)
	binary.LittleEndian.PutUint16(buf[32:34], 4)
	binary.LittleEndian.PutUint16(buf[34:36], 16)
	copy(buf[36:40], "data")
	binary.LittleEndian.PutUint32(buf[40:44], uint32(dataSize))
	if err := os.WriteFile(wavPath, buf, 0o600); err != nil {
		t.Fatalf("write wav: %v", err)
	}
	m4aPath, err := CompressToM4A(context.Background(), wavPath)
	if err != nil {
		t.Fatalf("CompressToM4A: %v", err)
	}
	if filepath.Ext(m4aPath) != ".m4a" {
		t.Fatalf("expected .m4a output, got %s", m4aPath)
	}
	info, err := os.Stat(m4aPath)
	if err != nil {
		t.Fatalf("stat m4a: %v", err)
	}
	if info.Size() == 0 || info.Size() >= int64(len(buf)) {
		t.Fatalf("expected compressed m4a smaller than %d bytes, got %d", len(buf), info.Size())
	}
}
