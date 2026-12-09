package transcribe

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// CompressToM4A transcodes a WAV recording into a compact stereo AAC-in-M4A file
// (~32 kbps, ~8-10x smaller than 8kHz stereo PCM WAV) with faststart metadata so
// browsers can seek and play it immediately.
func CompressToM4A(ctx context.Context, wavPath string) (string, error) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		return "", fmt.Errorf("ffmpeg not found: %w", err)
	}
	ext := filepath.Ext(wavPath)
	outPath := strings.TrimSuffix(wavPath, ext) + ".m4a"
	tmpPath := outPath + ".tmp.m4a"
	var stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, ffmpeg,
		"-y",
		"-hide_banner",
		"-loglevel", "error",
		"-i", wavPath,
		"-c:a", "aac",
		"-b:a", "32k",
		"-ac", "2",
		"-movflags", "+faststart",
		tmpPath,
	)
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		_ = os.Remove(tmpPath)
		return "", fmt.Errorf("ffmpeg compress: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	if err := os.Rename(tmpPath, outPath); err != nil {
		_ = os.Remove(tmpPath)
		return "", fmt.Errorf("rename compressed recording: %w", err)
	}
	return outPath, nil
}

// FormatIntelligenceComment renders post-call summary and transcript as clean
// Markdown suitable for posting to the call record's activity timeline.
func FormatIntelligenceComment(intel Intelligence) string {
	var b strings.Builder
	if intel.Summary != nil && strings.TrimSpace(intel.Summary.Summary) != "" {
		b.WriteString("### AI 通话纪要\n\n")
		b.WriteString(strings.TrimSpace(intel.Summary.Summary))
		b.WriteString("\n")
		if len(intel.Summary.KeyPoints) > 0 {
			b.WriteString("\n**核心要点**\n")
			for _, kp := range intel.Summary.KeyPoints {
				if s := strings.TrimSpace(kp); s != "" {
					b.WriteString("- " + s + "\n")
				}
			}
		}
		if len(intel.Summary.ActionItems) > 0 {
			b.WriteString("\n**待办事项**\n")
			for _, ai := range intel.Summary.ActionItems {
				if strings.TrimSpace(ai.Task) == "" {
					continue
				}
				line := "- "
				if owner := strings.TrimSpace(ai.Owner); owner != "" {
					line += "[" + owner + "] "
				}
				line += strings.TrimSpace(ai.Task)
				if due := strings.TrimSpace(ai.Due); due != "" {
					line += "（截止：" + due + "）"
				}
				b.WriteString(line + "\n")
			}
		}
	}
	if intel.Summary != nil && len(intel.Summary.CleanedTranscript) > 0 {
		if b.Len() > 0 {
			b.WriteString("\n")
		}
		b.WriteString("### 通话逐字稿\n\n")
		for _, line := range intel.Summary.CleanedTranscript {
			txt := strings.TrimSpace(line.Text)
			if txt == "" {
				continue
			}
			speaker := strings.TrimSpace(line.Speaker)
			if speaker == "" {
				speaker = "对话"
			}
			if ts := strings.TrimSpace(line.Time); ts != "" {
				fmt.Fprintf(&b, "[%s] [%s] %s\n", ts, speaker, txt)
			} else {
				fmt.Fprintf(&b, "[%s] %s\n", speaker, txt)
			}
		}
	} else if len(intel.Transcript.Segments) > 0 {
		if b.Len() > 0 {
			b.WriteString("\n")
		}
		b.WriteString("### 通话逐字稿\n\n")
		for _, seg := range intel.Transcript.Segments {
			txt := strings.TrimSpace(seg.Text)
			if txt == "" {
				continue
			}
			speaker := strings.TrimSpace(seg.Speaker)
			if speaker == "" {
				speaker = "对话"
			}
			sec := int(seg.Start)
			if sec < 0 {
				sec = 0
			}
			fmt.Fprintf(&b, "[%02d:%02d] [%s] %s\n", sec/60, sec%60, speaker, txt)
		}
	} else if text := strings.TrimSpace(intel.Transcript.Text); text != "" {
		if b.Len() > 0 {
			b.WriteString("\n")
		}
		b.WriteString("### 通话逐字稿\n\n")
		b.WriteString(text)
		b.WriteString("\n")
	}
	return strings.TrimSpace(b.String())
}

func formatSegmentsForLLM(tr Transcript) string {
	if len(tr.Segments) == 0 {
		return tr.Text
	}
	var b strings.Builder
	for _, seg := range tr.Segments {
		txt := strings.TrimSpace(seg.Text)
		if txt == "" {
			continue
		}
		speaker := strings.TrimSpace(seg.Speaker)
		if speaker == "" {
			speaker = "对话"
		}
		sec := int(seg.Start)
		if sec < 0 {
			sec = 0
		}
		fmt.Fprintf(&b, "[%02d:%02d] [%s] %s\n", sec/60, sec%60, speaker, txt)
	}
	if b.Len() == 0 {
		return tr.Text
	}
	return strings.TrimSpace(b.String())
}
