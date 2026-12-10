package media

import (
	"encoding/binary"
	"errors"
	"math"
)

var ErrInvalidWAV = errors.New("voice media: invalid or unsupported WAV audio")

// LinearToUlaw encodes a 16-bit signed linear PCM sample into an ITU-T G.711 u-law byte.
func LinearToUlaw(sample int16) byte {
	const (
		bias = 0x84
		clip = 32635
	)
	var sign byte
	s := int(sample)
	if s < 0 {
		sign = 0x80
		s = -s
	}
	if s > clip {
		s = clip
	}
	s += bias

	exponent := byte(7)
	for mask := 0x4000; (s&mask) == 0 && exponent > 0; mask >>= 1 {
		exponent--
	}
	mantissa := byte((s >> (exponent + 3)) & 0x0f)
	return ^(sign | (exponent << 4) | mantissa)
}

// WAVToPCMU8k parses a RIFF/WAVE payload (handling arbitrary intermediate chunks
// such as macOS FLLR/LIST headers), mixes multi-channel audio to mono, resamples
// to 8000 Hz if needed, and encodes 8 kHz G.711 PCMU bytes ready for 20ms RTP framing.
func WAVToPCMU8k(wav []byte) ([]byte, error) {
	if len(wav) < 44 || string(wav[0:4]) != "RIFF" || string(wav[8:12]) != "WAVE" {
		return nil, ErrInvalidWAV
	}
	var (
		audioFormat   uint16
		numChannels   uint16
		sampleRate    uint32
		bitsPerSample uint16
		foundFmt      bool
		pcmData       []byte
	)
	off := 12
	for off+8 <= len(wav) {
		chunkID := string(wav[off : off+4])
		chunkSize := int(binary.LittleEndian.Uint32(wav[off+4 : off+8]))
		off += 8
		if chunkSize < 0 || off > len(wav) {
			break
		}
		end := off + chunkSize
		if end > len(wav) {
			end = len(wav)
		}
		switch chunkID {
		case "fmt ":
			if end-off < 16 {
				return nil, ErrInvalidWAV
			}
			audioFormat = binary.LittleEndian.Uint16(wav[off : off+2])
			numChannels = binary.LittleEndian.Uint16(wav[off+2 : off+4])
			sampleRate = binary.LittleEndian.Uint32(wav[off+4 : off+8])
			bitsPerSample = binary.LittleEndian.Uint16(wav[off+14 : off+16])
			foundFmt = true
		case "data":
			pcmData = wav[off:end]
		}
		// RIFF chunks are word-aligned (padded to even byte boundary).
		if chunkSize%2 == 1 && end < len(wav) {
			end++
		}
		off = end
	}
	if !foundFmt || audioFormat != 1 || numChannels == 0 || sampleRate == 0 || bitsPerSample != 16 {
		return nil, ErrInvalidWAV
	}
	frameBytes := int(numChannels) * 2
	numFrames := len(pcmData) / frameBytes
	if numFrames == 0 {
		return nil, nil
	}

	mono := make([]int16, numFrames)
	for i := 0; i < numFrames; i++ {
		base := i * frameBytes
		if numChannels == 1 {
			mono[i] = int16(binary.LittleEndian.Uint16(pcmData[base : base+2]))
		} else {
			var sum int
			for ch := 0; ch < int(numChannels); ch++ {
				pos := base + ch*2
				sum += int(int16(binary.LittleEndian.Uint16(pcmData[pos : pos+2])))
			}
			mono[i] = int16(sum / int(numChannels))
		}
	}

	if sampleRate != pcmuSampleRate {
		mono = resampleLinear(mono, int(sampleRate), pcmuSampleRate)
	}

	out := make([]byte, len(mono))
	for i, sample := range mono {
		out[i] = LinearToUlaw(sample)
	}
	return out, nil
}

func resampleLinear(in []int16, srcRate, dstRate int) []int16 {
	if len(in) == 0 || srcRate <= 0 || dstRate <= 0 || srcRate == dstRate {
		return in
	}
	outLen := int(math.Round(float64(len(in)) * float64(dstRate) / float64(srcRate)))
	if outLen <= 0 {
		return nil
	}
	out := make([]int16, outLen)
	ratio := float64(srcRate) / float64(dstRate)
	last := len(in) - 1
	for i := 0; i < outLen; i++ {
		pos := float64(i) * ratio
		idx := int(pos)
		if idx >= last {
			out[i] = in[last]
			continue
		}
		frac := pos - float64(idx)
		v := float64(in[idx])*(1.0-frac) + float64(in[idx+1])*frac
		out[i] = int16(math.Round(v))
	}
	return out
}
