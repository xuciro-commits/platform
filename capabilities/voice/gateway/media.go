package gateway

import (
	"bytes"
	"context"
	"fmt"
	"net"
	"path/filepath"
	"strings"
	"time"

	"platformvoice/media"
	"platformvoice/transcribe"
)

func newCallRecorder(recordDir, callID string) (*media.StereoRecorder, string) {
	if strings.TrimSpace(recordDir) == "" {
		return nil, ""
	}
	name := strings.Map(func(r rune) rune {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			return r
		}
		return '_'
	}, callID)
	if name == "" {
		name = "call"
	}
	path := filepath.Join(recordDir, name+".wav")
	return media.NewStereoRecorder(path), path
}

// Connect answers an incoming call for a browser: the phone's 200 OK carries the
// codec both sides share, and the returned answer goes back to the browser.
func (c *Call) Connect(ctx context.Context, browserOffer []byte) ([]byte, error) {
	if c.Direction != Inbound {
		return nil, ErrDecided
	}
	rec, recPath := newCallRecorder(c.recordDir, c.ID)
	captionID := c.RecordID
	if captionID == "" {
		captionID = c.ID
	}
	streamer := newLiveCaptionStreamer(captionID, c.captions, c.captionPipeline, c.log)
	br, err := media.NewWithConfig(media.Config{Address: c.media, PublicIP: c.publicIP, ICEServers: c.iceServers, Recorder: rec, Streamer: streamer}, browserOffer)
	if err != nil {
		return nil, err
	}
	phone, browser, err := br.Answer(ctx, c.Remote)
	if err == nil {
		err = c.Answer(ctx, phone)
	}
	if err != nil {
		br.Close()
		return nil, err
	}
	if recPath != "" {
		c.mu.Lock()
		c.recordingPath = recPath
		c.mu.Unlock()
	}
	c.logSessions(c.Remote, phone)
	c.join(br)
	return browser, nil
}

// logSessions records where each side of the phone leg sends its audio and with which payload types.
func (c *Call) logSessions(remote, local []byte) {
	if c.log != nil {
		c.log.Info("phone media", "phone", sessionLines(remote), "gateway", sessionLines(local))
	}
}

func sessionLines(sdp []byte) string {
	var keep []string
	for _, line := range strings.Split(strings.ReplaceAll(string(sdp), "\r\n", "\n"), "\n") {
		if strings.HasPrefix(line, "c=") || strings.HasPrefix(line, "m=") || strings.HasPrefix(line, "a=rtpmap") ||
			line == "a=sendrecv" || line == "a=sendonly" || line == "a=recvonly" || line == "a=inactive" {
			keep = append(keep, line)
		}
	}
	return strings.Join(keep, " | ")
}

// DialBrowser dials out for a browser: the phone is offered the browser's codecs,
// and the returned answer goes back to the browser once the far end picks up.
func (g *Gateway) DialBrowser(ctx context.Context, r DialRequest, browserOffer []byte) (*Call, []byte, error) {
	g.mu.Lock()
	address := g.media
	publicIP := g.cfg.PublicIP
	iceServers := append([]string(nil), g.cfg.ICEServers...)
	recordDir := g.cfg.RecordDir
	captions := g.cfg.Captions
	captionPipeline := g.cfg.CaptionPipeline
	g.mu.Unlock()
	recKey := r.RecordID
	if recKey == "" {
		recKey = fmt.Sprintf("out-%d", time.Now().UnixNano())
	}
	rec, recPath := newCallRecorder(recordDir, recKey)
	streamer := newLiveCaptionStreamer(recKey, captions, captionPipeline, g.log)
	br, err := media.NewWithConfig(media.Config{Address: address, PublicIP: publicIP, ICEServers: iceServers, Recorder: rec, Streamer: streamer}, browserOffer)
	if err != nil {
		return nil, nil, err
	}
	r.Offer = br.Offer()
	call, err := g.Dial(ctx, r)
	if err != nil {
		br.Close()
		return call, nil, err
	}
	browser, err := br.Accept(ctx, call.Remote)
	if err != nil {
		br.Close()
		call.Hangup(context.WithoutCancel(ctx))
		return call, nil, err
	}
	if recPath != "" {
		call.mu.Lock()
		call.recordingPath = recPath
		call.mu.Unlock()
	}
	call.logSessions(call.Remote, r.Offer)
	call.join(br)
	return call, browser, nil
}

// join ties the call and its media: the media stops when the call ends, and the
// call hangs up when the browser's connection is lost.
func (c *Call) join(br *media.Bridge) {
	go func() {
		tick := time.NewTicker(5 * time.Second)
		defer tick.Stop()
		for {
			select {
			case <-c.done:
				br.Close()
				c.logMedia("call media closed", br.Stats())
				return
			case <-br.Done():
				c.logMedia("browser media closed", br.Stats())
				c.Hangup(context.Background())
				return
			case <-tick.C:
				c.logMedia("call media", br.Stats())
			}
		}
	}()
}

func (c *Call) logMedia(msg string, s media.Stats) {
	if c.log == nil {
		return
	}
	c.log.Info(msg, "phone", s.Phone, "browser", s.Browser, "fromPhone", s.FromPhone, "strangers", s.Strangers, "unknownPhone", s.UnknownPhone,
		"fromBrowser", s.FromBrowser, "unknownBrowser", s.UnknownBrowser, "toPhone", s.ToPhone,
		"phoneBytes", s.PhoneBytes, "browserBytes", s.BrowserBytes, "browserLoud", s.BrowserLoud, "toBrowser", s.ToBrowser)
}

func mediaAddress(host string) net.IP {
	ip := net.ParseIP(host)
	if ip == nil {
		if addrs, err := net.LookupIP(host); err == nil && len(addrs) > 0 {
			ip = addrs[0]
		}
	}
	return ip
}

func newLiveCaptionStreamer(callID string, hub *CaptionHub, pipe *transcribe.Pipeline, log interface{ Warn(string, ...any) }) *media.LiveStreamer {
	if hub == nil || pipe == nil || !pipe.Enabled() || callID == "" {
		return nil
	}
	return media.NewLiveStreamer(func(seg media.SpeechSegment) {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		tr, err := pipe.TranscribeReader(ctx, "chunk.wav", bytes.NewReader(seg.WAV), "")
		if err != nil {
			if log != nil {
				log.Warn("live caption chunk failed", "call", callID, "speaker", seg.Speaker, "error", err)
			}
			return
		}
		text := strings.TrimSpace(tr.Text)
		if text == "" {
			return
		}
		speaker := "员工"
		if seg.Speaker == "remote" {
			speaker = "对方"
		}
		hub.Publish(CaptionEvent{
			CallID:    callID,
			Speaker:   speaker,
			Start:     seg.StartSec,
			End:       seg.EndSec,
			Text:      text,
			Model:     tr.Model,
			ElapsedMs: tr.ElapsedMs,
		})
	})
}
