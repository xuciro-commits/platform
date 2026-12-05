package control

import (
	"encoding/json"
	"hash/fnv"
	"maps"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	pb "platformkernel/gen/platform/kernel/v1alpha1"
	"platformserver/platform"
	"time"
)

type Settings struct {
	mu       sync.Mutex
	values   atomic.Pointer[map[string]string]
	defaults map[string]string
}

func (s *Settings) Defaults(tenantWide map[string]string) {
	s.defaults = map[string]string{}
	for name, value := range tenantWide {
		s.defaults[PlatformApp+"/"+name] = value
	}
}

func (s *Settings) Mirror(from *Settings) {
	s.Restore(from.Snapshot())
	s.defaults = from.defaults
}

func (s *Settings) fallback(key, declared string) string {
	if v, ok := s.defaults[key]; ok {
		return v
	}
	return declared
}

func (s *Settings) Get(key string) (string, bool) {
	if values := s.values.Load(); values != nil {
		v, ok := (*values)[key]
		return v, ok
	}
	return "", false
}

func (s *Settings) Set(key, value string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := map[string]string{}
	if current := s.values.Load(); current != nil {
		next = maps.Clone(*current)
	}
	next[key] = value
	s.values.Store(&next)
}

func (s *Settings) Snapshot() map[string]string {
	if current := s.values.Load(); current != nil {
		return maps.Clone(*current)
	}
	return map[string]string{}
}

func (s *Settings) Restore(values map[string]string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if values == nil {
		values = map[string]string{}
	}
	s.values.Store(&values)
}

type Words struct {
	mu          sync.Mutex
	words       map[string]map[string]string
	fingerprint uint64
	dirty       bool
}

func (w *Words) Set(lang, text, translation string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.dirty = true
	if w.words == nil {
		w.words = map[string]map[string]string{}
	}
	if translation == "" {
		delete(w.words[lang], text)
		if len(w.words[lang]) == 0 {
			delete(w.words, lang)
		}
		return
	}
	if w.words[lang] == nil {
		w.words[lang] = map[string]string{}
	}
	w.words[lang][text] = translation
}

func (w *Words) Clone() map[string]map[string]string {
	w.mu.Lock()
	defer w.mu.Unlock()
	out := map[string]map[string]string{}
	for lang, d := range w.words {
		out[lang] = maps.Clone(d)
	}
	return out
}

func (w *Words) Restore(words map[string]map[string]string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.dirty = true
	w.words = words
	if w.words == nil {
		w.words = map[string]map[string]string{}
	}
}

func (w *Words) Decide(s *pb.Submission, reset func()) (func(*pb.ChangeRecord), *platform.Error) {
	lang := strings.TrimSpace(s.GetTarget().GetId())
	var p struct{ Text, Translation string }
	json.Unmarshal(s.GetPayload(), &p)
	if lang == "" || strings.ContainsAny(lang, " /") || strings.TrimSpace(p.Text) == "" {
		return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT}
	}
	return func(*pb.ChangeRecord) {
		w.Set(lang, p.Text, strings.TrimSpace(p.Translation))
		reset()
	}, nil
}

func (w *Words) TranslationDecider(reset func()) Decider {
	return func(_ platform.Caller, s *pb.Submission, _ time.Time) (func(*pb.ChangeRecord), *platform.Error) {
		return w.Decide(s, reset)
	}
}

func (w *Words) Fingerprint() uint64 {
	w.mu.Lock()
	defer w.mu.Unlock()
	if !w.dirty && w.fingerprint != 0 {
		return w.fingerprint
	}
	h := fnv.New64a()
	for _, lang := range slices.Sorted(maps.Keys(w.words)) {
		_, _ = h.Write([]byte(lang))
		_, _ = h.Write([]byte{0})
		dict := w.words[lang]
		for _, k := range slices.Sorted(maps.Keys(dict)) {
			_, _ = h.Write([]byte(k))
			_, _ = h.Write([]byte{0})
			_, _ = h.Write([]byte(dict[k]))
			_, _ = h.Write([]byte{0})
		}
	}
	w.fingerprint = h.Sum64() | 1
	w.dirty = false
	return w.fingerprint
}
