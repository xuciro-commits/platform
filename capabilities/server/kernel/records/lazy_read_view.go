package records

import (
	"context"
	"encoding/json"
	"errors"
	"sync"

	persistence "platformserver/kernel/store"
)

var errLazyReadClosed = errors.New("lazy state read is closed")

type lazyStateRead struct {
	mu       sync.Mutex
	views    persistence.StateReadViews
	ctx      context.Context
	tenant   string
	expected int64
	onError  func(error)
	inner    persistence.StateReadView
	err      error
	closed   bool
}

func (l *lazyStateRead) ensure() (persistence.StateReadView, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed {
		return nil, errLazyReadClosed
	}
	if l.inner != nil || l.err != nil {
		return l.inner, l.err
	}
	l.inner, l.err = l.views.BeginStateRead(l.ctx, l.tenant, l.expected)
	if l.err != nil && l.onError != nil {
		l.onError(l.err)
	}
	return l.inner, l.err
}

func (l *lazyStateRead) Position() int64 {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.inner != nil {
		return l.inner.Position()
	}
	return l.expected
}

func (l *lazyStateRead) Close() error {
	l.mu.Lock()
	if l.closed {
		l.mu.Unlock()
		return nil
	}
	l.closed = true
	inner := l.inner
	l.mu.Unlock()
	if inner != nil {
		return inner.Close()
	}
	return nil
}

func (l *lazyStateRead) Checkpoint(ctx context.Context, tenant string) (persistence.StateDigest, error) {
	v, err := l.ensure()
	if err != nil {
		return persistence.StateDigest{}, err
	}
	return v.Checkpoint(ctx, tenant)
}

func (l *lazyStateRead) StateCurrent(ctx context.Context, tenant, typ, id string) (persistence.StateCurrent, error) {
	v, err := l.ensure()
	if err != nil {
		return persistence.StateCurrent{}, err
	}
	return v.StateCurrent(ctx, tenant, typ, id)
}

func (l *lazyStateRead) StateCurrents(ctx context.Context, tenant, typ string, ids []string) (map[string]persistence.StateCurrent, error) {
	v, err := l.ensure()
	if err != nil {
		return nil, err
	}
	return v.StateCurrents(ctx, tenant, typ, ids)
}

func (l *lazyStateRead) StateWindow(ctx context.Context, tenant, typ string, window persistence.StateWindow) (persistence.StateWindowResult, error) {
	v, err := l.ensure()
	if err != nil {
		return persistence.StateWindowResult{}, err
	}
	return v.StateWindow(ctx, tenant, typ, window)
}

func (l *lazyStateRead) StateCount(ctx context.Context, tenant, typ string) (int, error) {
	v, err := l.ensure()
	if err != nil {
		return 0, err
	}
	return v.StateCount(ctx, tenant, typ)
}

func (l *lazyStateRead) StateRecord(ctx context.Context, tenant, typ, id string) (json.RawMessage, error) {
	v, err := l.ensure()
	if err != nil {
		return nil, err
	}
	return v.StateRecord(ctx, tenant, typ, id)
}

func (l *lazyStateRead) StateCandidates(ctx context.Context, tenant, typ string, filters []persistence.StateFilter, after string, limit int, applied int64) ([]string, error) {
	v, err := l.ensure()
	if err != nil {
		return nil, err
	}
	return v.StateCandidates(ctx, tenant, typ, filters, after, limit, applied)
}

func (l *lazyStateRead) StateHistory(ctx context.Context, tenant, typ, id string, after, through int) ([]json.RawMessage, error) {
	v, err := l.ensure()
	if err != nil {
		return nil, err
	}
	return v.StateHistory(ctx, tenant, typ, id, after, through)
}

func (l *lazyStateRead) StateChanges(ctx context.Context, tenant, app, key, id string, through int) ([][]byte, error) {
	v, err := l.ensure()
	if err != nil {
		return nil, err
	}
	return v.StateChanges(ctx, tenant, app, key, id, through)
}

func (l *lazyStateRead) StateValue(ctx context.Context, tenant, owner, key string, through int64) (json.RawMessage, error) {
	v, err := l.ensure()
	if err != nil {
		return nil, err
	}
	return v.StateValue(ctx, tenant, owner, key, through)
}

func (l *lazyStateRead) StateValues(ctx context.Context, tenant, owner string, through int64) (map[string]json.RawMessage, error) {
	v, err := l.ensure()
	if err != nil {
		return nil, err
	}
	return v.StateValues(ctx, tenant, owner, through)
}

func (l *lazyStateRead) StateUnique(ctx context.Context, tenant, typ, rule, key string, applied int64) ([]string, error) {
	v, err := l.ensure()
	if err != nil {
		return nil, err
	}
	return v.StateUnique(ctx, tenant, typ, rule, key, applied)
}

func (l *lazyStateRead) ExportSnapshot(ctx context.Context) (string, error) {
	v, err := l.ensure()
	if err != nil {
		return "", err
	}
	return v.ExportSnapshot(ctx)
}
