package media

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"sync"
	"time"
)

const (
	pcmuSampleRate = 8000
	wavChannels    = 2 // Left = browser (agent), Right = phone (remote)
	wavBits        = 16
)

// StereoRecorder captures bidirectional G.711 u-law (PCMU, 8 kHz) RTP payloads
// into a standard 16-bit PCM stereo WAV file:
//   - Left channel (ch 0): browser / agent voice
//   - Right channel (ch 1): phone / remote party voice
//
// Because the two legs are physically separate streams in the bridge, stereo
// recording yields 100% accurate speaker separation without acoustic diarization.
type StereoRecorder struct {
	path   string
	mu     sync.Mutex
	closed bool
	start  time.Time
	left   []int16
	right  []int16
}

// NewStereoRecorder prepares a stereo WAV recorder that writes to path on Close.
func NewStereoRecorder(path string) *StereoRecorder {
	return &StereoRecorder{path: path}
}

// Path returns the target WAV file path.
func (r *StereoRecorder) Path() string { return r.path }

// WriteBrowser appends a PCMU payload from the browser (agent) leg to the left channel.
func (r *StereoRecorder) WriteBrowser(pcmu []byte) {
	if len(pcmu) == 0 {
		return
	}
	r.write(true, pcmu)
}

// WritePhone appends a PCMU payload from the phone (remote) leg to the right channel.
func (r *StereoRecorder) WritePhone(pcmu []byte) {
	if len(pcmu) == 0 {
		return
	}
	r.write(false, pcmu)
}

func (r *StereoRecorder) write(isBrowser bool, pcmu []byte) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return
	}
	now := time.Now()
	if r.start.IsZero() {
		r.start = now
	}
	// Align stream offset to elapsed wall-clock time so both legs stay in sync
	// across silence/DTX gaps without drifting.
	expectedOffset := int(now.Sub(r.start).Seconds() * pcmuSampleRate)
	var dst *[]int16
	if isBrowser {
		dst = &r.left
	} else {
		dst = &r.right
	}
	// If the gap is modest (> 40ms silence), pad zeros to preserve timing alignment.
	if expectedOffset > len(*dst)+320 {
		gap := expectedOffset - len(*dst)
		// Cap single-packet padding to 30 seconds to avoid runaway allocation.
		if gap > pcmuSampleRate*30 {
			gap = pcmuSampleRate * 30
		}
		*dst = append(*dst, make([]int16, gap)...)
	}
	for _, b := range pcmu {
		*dst = append(*dst, ulawToLinear(b))
	}
}

// Samples returns the total stereo frame count captured so far.
func (r *StereoRecorder) Samples() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.left) >= len(r.right) {
		return len(r.left)
	}
	return len(r.right)
}

// Close flushes the captured stereo audio as a 16-bit 8kHz stereo WAV file.
// If no audio was captured, no file is written and nil is returned.
func (r *StereoRecorder) Close() error {
	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		return nil
	}
	r.closed = true
	left, right, path := r.left, r.right, r.path
	r.left, r.right = nil, nil
	r.mu.Unlock()

	frames := max(len(left), len(right))
	if frames == 0 || path == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return writeStereoWAV(path, left, right, pcmuSampleRate)
}

func writeStereoWAV(path string, left, right []int16, sampleRate int) error {
	frames := max(len(left), len(right))
	dataBytes := uint32(frames * wavChannels * (wavBits / 8))
	byteRate := uint32(sampleRate * wavChannels * (wavBits / 8))
	blockAlign := uint16(wavChannels * (wavBits / 8))

	buf := make([]byte, 44+dataBytes)
	copy(buf[0:4], "RIFF")
	binary.LittleEndian.PutUint32(buf[4:8], 36+dataBytes)
	copy(buf[8:12], "WAVE")
	copy(buf[12:16], "fmt ")
	binary.LittleEndian.PutUint32(buf[16:20], 16)
	binary.LittleEndian.PutUint16(buf[20:22], 1) // PCM
	binary.LittleEndian.PutUint16(buf[22:24], wavChannels)
	binary.LittleEndian.PutUint32(buf[24:28], uint32(sampleRate))
	binary.LittleEndian.PutUint32(buf[28:32], byteRate)
	binary.LittleEndian.PutUint16(buf[32:34], blockAlign)
	binary.LittleEndian.PutUint16(buf[34:36], wavBits)
	copy(buf[36:40], "data")
	binary.LittleEndian.PutUint32(buf[40:44], dataBytes)

	off := 44
	for i := 0; i < frames; i++ {
		var l, r int16
		if i < len(left) {
			l = left[i]
		}
		if i < len(right) {
			r = right[i]
		}
		binary.LittleEndian.PutUint16(buf[off:off+2], uint16(l))
		binary.LittleEndian.PutUint16(buf[off+2:off+4], uint16(r))
		off += 4
	}
	return os.WriteFile(path, buf, 0o600)
}

// ulawToLinear decodes an ITU-T G.711 u-law byte into a 16-bit signed linear PCM sample.
func ulawToLinear(u byte) int16 {
	u = ^u
	sign := u & 0x80
	exponent := (u >> 4) & 0x07
	mantissa := u & 0x0f
	sample := ((int16(mantissa) << 3) + 0x84) << exponent
	sample -= 0x84
	if sign != 0 {
		return -sample
	}
	return sample
}
