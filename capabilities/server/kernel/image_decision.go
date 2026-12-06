package kernel

import (
	"context"

	pb "platformkernel/gen/platform/kernel/v1alpha1"
	"platformserver/platform"
)

type ImageVersion struct {
	Epoch, Definitions, Records, Work uint64
	Position                          int64
}

func (s *Sequence) ImageVersionLocked(extraDefinitions ...uint64) ImageVersion {
	defs := s.DefinitionEpoch.Load()
	for _, extra := range extraDefinitions {
		defs += extra
	}
	return ImageVersion{Epoch: s.StateEpoch.Load(), Definitions: defs, Records: s.Projection.Generation(), Work: s.WorkEpoch.Load(), Position: s.Projection.Current().Applied()}
}

func (v ImageVersion) Conflict(now ImageVersion, work bool) string {
	switch {
	case v.Definitions != now.Definitions:
		return "definitions"
	case v.Records != now.Records:
		return "records"
	case v.Epoch != now.Epoch:
		return "state"
	case v.Position != now.Position:
		return "position"
	case work && v.Work != now.Work:
		return "work"
	}
	return ""
}

type ImageDecision[T, C any] struct {
	Attempts    int
	Stopped     func() bool
	Quarantined func() bool
	Hold        func() error
	Unlock      func()
	Contended   func() bool
	Unavailable func() bool
	Load        func() (read func() (T, C, *platform.Error, error), conflictReason func(C) string)
	Direct      func() (T, C, *platform.Error, error)
	Finish      func(C, T, *platform.Error) (T, *platform.Error)
	Count       func(outcome, reason string)
}

func (r ImageDecision[T, C]) Run(ctx context.Context) (value T, refusal *platform.Error) {
	var zero T
	conflict := func() *platform.Error { return &platform.Error{Code: pb.ErrorCode_ERROR_CODE_CONFLICT} }
	reason := "unpublished"
	direct := func() (T, *platform.Error) {
		r.Count("fallback", reason)
		value, decision, refusal, err := r.Direct()
		if err != nil {
			return value, refusal
		}
		if ctx.Err() != nil {
			return zero, conflict()
		}
		return r.Finish(decision, value, refusal)
	}
	attempts := r.Attempts
	if attempts <= 0 {
		attempts = 3
	}
	for attempt := 0; attempt < attempts; attempt++ {
		if ctx.Err() != nil || r.Stopped() {
			return zero, conflict()
		}
		read, conflictReason := r.Load()
		if read == nil {
			break
		}
		value, decision, refusal, err := read()
		if err != nil {
			reason = "read_scope"
			if ctx.Err() != nil || r.Quarantined() {
				return value, refusal
			}
			break
		}
		if err := r.Hold(); err != nil {
			return zero, conflict()
		}
		if ctx.Err() != nil || r.Unavailable() {
			r.Unlock()
			return zero, conflict()
		}
		reason = conflictReason(decision)
		if reason == "" {
			func() {
				defer r.Unlock()
				value, refusal = r.Finish(decision, value, refusal)
			}()
			return value, refusal
		}
		if r.Contended() || (r.Attempts > 0 && attempt+1 == attempts) {
			defer r.Unlock()
			return direct()
		}
		r.Unlock()
		if attempt+1 < attempts {
			r.Count("retried", reason)
		}
	}
	if err := r.Hold(); err != nil {
		return zero, conflict()
	}
	defer r.Unlock()
	if ctx.Err() != nil || r.Unavailable() {
		return zero, conflict()
	}
	return direct()
}
