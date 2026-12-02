package monitoring

import (
	pb "platformkernel/gen/platform/kernel/v1alpha1"
	"platformserver/kernel/protocol"
	"platformserver/kernel/records"
	"platformserver/platform"
	"time"
)

type AlertDispatch struct {
	Tenant   string
	Now      time.Time
	Read     func(func(*records.Store))
	Submit   func(platform.Member, *pb.Submission, time.Time) *platform.Error
	Remember func(protocol.AuditEntry)
	Admins   func() []string
}

func (d AlertDispatch) Sync(sig AlertSignals) {
	sig.DiskFreeBytes, _, sig.DiskFreePercent = DiskUsage(".")
	var caller platform.Member
	var subs []*pb.Submission
	d.Read(func(store *records.Store) {
		sig.Backup = CurrentBackup(store)
		caller, subs = ReconcileAlertSubmissions(d.Tenant, store, sig, d.Admins)
	})
	for _, sub := range subs {
		_ = d.Submit(caller, sub, d.Now)
	}
}

func (d AlertDispatch) SetRule(req protocol.AlertRuleRequest, subject string, sync func(time.Time)) ([]protocol.AlertRule, error) {
	var caller platform.Member
	var sub *pb.Submission
	var audit protocol.AuditEntry
	var err error
	d.Read(func(store *records.Store) {
		caller, sub, audit, err = PrepareHostAlertRule(d.Tenant, subject, store, req, d.Now)
	})
	if err != nil {
		return nil, err
	}
	if refusal := d.Submit(caller, sub, d.Now); refusal != nil {
		return nil, refusal
	}
	d.Remember(audit)
	sync(d.Now)
	var rules []protocol.AlertRule
	d.Read(func(store *records.Store) { rules = CurrentAlertRules(store) })
	return rules, nil
}
