package actions

import (
	"time"

	"platformserver/services/objects"
)

func (o *Outbox) RecordDeliveries(target string, _ time.Time) []objects.RecordDelivery {
	matched := o.Select(func(x Queued) bool { return x.Target == target })
	out := make([]objects.RecordDelivery, 0, len(matched))
	for i := len(matched) - 1; i >= 0; i-- {
		effect := matched[i].Effect
		out = append(out, objects.RecordDelivery{ID: effect.ID, Event: effect.Event, State: effect.State, At: effect.At, Message: effect.PublicMessage})
	}
	return out
}

func (o *Outbox) CopyTo(to *Outbox) {
	effects := o.Select(nil)
	if len(effects) == 0 && to.OnChange == nil && len(to.all) == 0 {
		return
	}
	for i, effect := range effects {
		effects[i] = Queued{Effect: effect.Effect, Since: effect.Since}
	}
	to.Restore(effects)
}
