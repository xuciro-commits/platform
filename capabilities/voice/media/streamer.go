package media

import (
	"encoding/binary"
	"math"
	"sync"
	"time"
)

const (
	vadMinSamples     = pcmuSampleRate * 4 / 10 // 400ms minimum utterance
	vadSilenceSamples = pcmuSampleRate * 5 / 10 // 500ms trailing silence triggers flush
	vadMaxSamples     = pcmuSampleRate * 4      // 4.0s max utterance cap for low-latency streaming
	vadEnergyThresh   = 320.0                   // ~-40 dBFS RMS on 16-bit PCM
	vadBargeInThresh  = 480.0                   // ~-36.5 dBFS RMS for genuine caller barge-in speech
	vadBargeInMinRuns = 5                       // 5 * 20ms = 100ms sustained remote voice triggers interrupt
)

// SpeechSegment is a single-speaker mono 8kHz 16-bit WAV utterance emitted in real time.
type SpeechSegment struct {
	Speaker  string // "agent" (browser) or "remote" (phone)
	StartSec float64
	EndSec   float64
	WAV      []byte
}

// SegmentHandler receives real-time speech segments without blocking RTP relay.
type SegmentHandler func(SpeechSegment)

// LiveStreamer taps bidirectional PCMU audio with independent per-channel energy VAD
// so agent (browser) and remote (phone) utterances stream independently with 100%
// speaker attribution and sub-second latency.
type LiveStreamer struct {
	onSegment         SegmentHandler
	bargeMu           sync.RWMutex
	onBargeIn         func()
	mu                sync.Mutex
	closed            bool
	start             time.Time
	agent             vadChannel
	remote            vadChannel
	remoteBargeInRuns int
	queue             chan SpeechSegment
	wg                sync.WaitGroup
}

type vadChannel struct {
	speaker     string
	inSpeech    bool
	startSec    float64
	samples     []int16
	silenceRuns int
}

// NewLiveStreamer creates an asynchronous real-time VAD utterance streamer.
func NewLiveStreamer(onSegment SegmentHandler) *LiveStreamer {
	if onSegment == nil {
		return nil
	}
	s := &LiveStreamer{
		onSegment: onSegment,
		agent:     vadChannel{speaker: "agent"},
		remote:    vadChannel{speaker: "remote"},
		queue:     make(chan SpeechSegment, 32),
	}
	s.wg.Add(1)
	go s.drain()
	return s
}

// SetBargeInHandler registers or clears a non-blocking callback fired as soon as
// sustained remote (phone) speech (~100ms) is detected so active AI TTS playback
// can halt immediately.
func (s *LiveStreamer) SetBargeInHandler(fn func()) {
	if s == nil {
		return
	}
	s.bargeMu.Lock()
	s.onBargeIn = fn
	s.bargeMu.Unlock()
}

func (s *LiveStreamer) drain() {
	defer s.wg.Done()
	for seg := range s.queue {
		s.onSegment(seg)
	}
}

// WriteBrowser feeds a PCMU frame from the browser (agent) leg.
func (s *LiveStreamer) WriteBrowser(pcmu []byte) {
	if s == nil || len(pcmu) == 0 {
		return
	}
	s.feed(&s.agent, pcmu, false)
}

// WritePhone feeds a PCMU frame from the phone (remote) leg.
func (s *LiveStreamer) WritePhone(pcmu []byte) {
	if s == nil || len(pcmu) == 0 {
		return
	}
	s.feed(&s.remote, pcmu, true)
}

func (s *LiveStreamer) feed(ch *vadChannel, pcmu []byte, isRemote bool) {
	pcm := make([]int16, len(pcmu))
	var sumSq float64
	for i, b := range pcmu {
		v := ulawToLinear(b)
		pcm[i] = v
		f := float64(v)
		sumSq += f * f
	}
	rms := math.Sqrt(sumSq / float64(len(pcm)))
	active := rms >= vadEnergyThresh

	var fireBargeIn bool
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	if isRemote {
		if rms >= vadBargeInThresh {
			s.remoteBargeInRuns++
			if s.remoteBargeInRuns == vadBargeInMinRuns {
				fireBargeIn = true
			}
		} else {
			s.remoteBargeInRuns = 0
		}
	}
	now := time.Now()
	if s.start.IsZero() {
		s.start = now
	}
	elapsed := now.Sub(s.start).Seconds()

	var emit *SpeechSegment
	if active {
		if !ch.inSpeech {
			ch.inSpeech = true
			ch.startSec = elapsed
			ch.samples = ch.samples[:0]
		}
		ch.silenceRuns = 0
		ch.samples = append(ch.samples, pcm...)
		if len(ch.samples) >= vadMaxSamples {
			emit = ch.flush(elapsed)
		}
	} else if ch.inSpeech {
		ch.samples = append(ch.samples, pcm...)
		ch.silenceRuns += len(pcm)
		if ch.silenceRuns >= vadSilenceSamples {
			emit = ch.flush(elapsed)
		}
	}
	s.mu.Unlock()

	if fireBargeIn {
		s.bargeMu.RLock()
		fn := s.onBargeIn
		s.bargeMu.RUnlock()
		if fn != nil {
			fn()
		}
	}
	if emit != nil {
		s.enqueue(*emit)
	}
}

func (ch *vadChannel) flush(endSec float64) *SpeechSegment {
	ch.inSpeech = false
	ch.silenceRuns = 0
	if len(ch.samples) < vadMinSamples {
		ch.samples = ch.samples[:0]
		return nil
	}
	wav := encodeMonoWAV(ch.samples, pcmuSampleRate)
	seg := SpeechSegment{
		Speaker:  ch.speaker,
		StartSec: math.Round(startOrZero(ch.startSec)*100) / 100,
		EndSec:   math.Round(endSec*100) / 100,
		WAV:      wav,
	}
	ch.samples = ch.samples[:0]
	return &seg
}

func startOrZero(v float64) float64 {
	if v < 0 {
		return 0
	}
	return v
}

func (s *LiveStreamer) enqueue(seg SpeechSegment) {
	select {
	case s.queue <- seg:
	default:
		// Never block RTP relay if downstream ASR is temporarily congested.
	}
}

// Close flushes any pending speech on both legs and waits for queued handlers to finish.
func (s *LiveStreamer) Close() {
	if s == nil {
		return
	}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.closed = true
	elapsed := 0.0
	if !s.start.IsZero() {
		elapsed = time.Since(s.start).Seconds()
	}
	a := s.agent.flush(elapsed)
	r := s.remote.flush(elapsed)
	s.mu.Unlock()

	if a != nil {
		s.enqueue(*a)
	}
	if r != nil {
		s.enqueue(*r)
	}
	close(s.queue)
	s.wg.Wait()
}

func encodeMonoWAV(samples []int16, sampleRate int) []byte {
	dataBytes := uint32(len(samples) * 2)
	byteRate := uint32(sampleRate * 2)
	buf := make([]byte, 44+dataBytes)
	copy(buf[0:4], "RIFF")
	binary.LittleEndian.PutUint32(buf[4:8], 36+dataBytes)
	copy(buf[8:12], "WAVE")
	copy(buf[12:16], "fmt ")
	binary.LittleEndian.PutUint32(buf[16:20], 16)
	binary.LittleEndian.PutUint16(buf[20:22], 1) // PCM
	binary.LittleEndian.PutUint16(buf[22:24], 1) // mono
	binary.LittleEndian.PutUint32(buf[24:28], uint32(sampleRate))
	binary.LittleEndian.PutUint32(buf[28:32], byteRate)
	binary.LittleEndian.PutUint16(buf[32:34], 2)  // blockAlign
	binary.LittleEndian.PutUint16(buf[34:36], 16) // bitsPerSample
	copy(buf[36:40], "data")
	binary.LittleEndian.PutUint32(buf[40:44], dataBytes)
	off := 44
	for _, sample := range samples {
		binary.LittleEndian.PutUint16(buf[off:off+2], uint16(sample))
		off += 2
	}
	return buf
}
