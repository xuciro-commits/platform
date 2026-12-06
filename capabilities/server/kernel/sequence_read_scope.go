package kernel

import (
	"context"
	"errors"
	"fmt"

	persistence "platformserver/kernel/store"
	"platformserver/platform"
)

// OpenReadScope binds the tenant's SQL read view. The live tenant opens it lazily at
// its applied position, where SQL may be ahead only by the lane's own append; a read
// image opens it exactly there; a decision prepared on an image reads at least there,
// since its read set catches any row that moved since.
func (s *Sequence) OpenReadScope(ctx context.Context, apps []platform.Service, copied, decision bool, quarantine func(error)) error {
	behind := func(err error) {
		var mismatch *persistence.StatePositionError
		if !errors.As(err, &mismatch) || copied && mismatch.Position >= mismatch.Applied {
			return
		}
		if !copied && mismatch.Position > mismatch.Applied && s.RuntimePosition != nil && mismatch.Position == s.RuntimePosition() {
			return
		}
		quarantine(err)
	}
	current := s.Projection.Current()
	var view persistence.StateReadView
	var err error
	switch {
	case !copied:
		view = current.OpenLazy(ctx, behind)
	case decision:
		view, err = current.OpenAtLeast(ctx)
	default:
		view, err = current.Open(ctx)
	}
	if err != nil {
		behind(err)
		return err
	}
	if view != nil {
		s.InstallRuntimeHistory(view, view.Position, apps)
	}
	return nil
}

func (s *Sequence) CloseReadScope(apps []platform.Service, original bool, quarantine func(error)) error {
	current := s.Projection.Current()
	if original && current.Position() != nil && current.Position()() != current.Applied() {
		quarantine(fmt.Errorf("SQL commit is at %d before in-memory application at %d", current.Position()(), current.Applied()))
	}
	view := current.Detach()
	if view == nil {
		return nil
	}
	if original && s.StateReader != nil {
		s.InstallRuntimeHistory(s.StateReader, current.Position(), apps)
	}
	return view.Close()
}
