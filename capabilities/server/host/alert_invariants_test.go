package host

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"platformserver/kernel/protocol"
	"platformserver/platform"
	"platformserver/services/actions"
	filesowner "platformserver/services/resources/files"
	"platformserver/services/resources/monitoring"
	controlowner "platformserver/services/security/control"
	"platformserver/services/work"
	"slices"
	"testing"
	"time"
)

func TestInvariantK64OperationalAlertsFireNotifyAndAutoClose(t *testing.T) {
	id := "alerts-first"
	seats := []protocol.Seat{
		{Subjects: []string{"admin-1"}, Member: platform.Member{ID: "admin-1", Roles: map[string]string{controlowner.PlatformApp: controlowner.Admin}}},
	}
	apps := []platform.Service{
		work.New(id, actions.NewAuthority),
		filesowner.New(id, actions.NewAuthority),
		monitoring.New(id, actions.NewAuthority),
	}
	live := newInvariantTenantWithApps(t, id, apps, seats...)

	host := NewHost(Tokens(map[string]string{
		"host-op": "host-op",
		"admin-1": "admin-1",
	}), live.Tenant)
	host.HostAdmins = map[string]bool{"host-op": true}
	currentNow := time.Now().UTC().Add(time.Minute)
	host.Now = func() time.Time { return currentNow }
	handler := host.Handler()

	rulesReq := httptest.NewRequest(http.MethodGet, "/v1/host/tenants/"+id+"/alert-rules", nil)
	rulesReq.Header.Set("Authorization", "Bearer host-op")
	rulesRes := httptest.NewRecorder()
	handler.ServeHTTP(rulesRes, rulesReq)
	if rulesRes.Code != http.StatusOK {
		t.Fatalf("GET alert-rules HTTP %d: %s", rulesRes.Code, rulesRes.Body.String())
	}
	var rules []protocol.AlertRule
	if err := json.Unmarshal(rulesRes.Body.Bytes(), &rules); err != nil || len(rules) < 4 {
		t.Fatalf("expected 4 builtin data-driven alert rules, got %+v (err=%v)", rules, err)
	}

	live.Monitoring.RecordLaneHold("submit crm.deal.create", 18*time.Millisecond, currentNow)

	if err := live.Log().SaveObservations([]protocol.Observation{
		{ID: "obs-1", Tenant: id, At: currentNow.Add(-10 * time.Second), Level: "error", Source: "request", Message: "500 error"},
		{ID: "obs-2", Tenant: id, At: currentNow.Add(-5 * time.Second), Level: "info", Source: "request", Message: "200 ok"},
	}); err != nil {
		t.Fatalf("append observations: %v", err)
	}

	failBackupBody, _ := json.Marshal(protocol.BackupRequest{Status: "failed", Error: "wal archive timeout", Reason: "alert test"})
	failBackupReq := httptest.NewRequest(http.MethodPost, "/v1/host/tenants/"+id+"/backup", bytes.NewReader(failBackupBody))
	failBackupReq.Header.Set("Authorization", "Bearer host-op")
	failBackupReq.Header.Set("Content-Type", "application/json")
	failBackupRes := httptest.NewRecorder()
	handler.ServeHTTP(failBackupRes, failBackupReq)
	if failBackupRes.Code != http.StatusOK {
		t.Fatalf("POST failed backup HTTP %d: %s", failBackupRes.Code, failBackupRes.Body.String())
	}

	highDisk := 99.9
	diskRuleBody, _ := json.Marshal(protocol.AlertRuleRequest{ID: "disk-free", Threshold: &highDisk, Reason: "simulate tight disk threshold"})
	diskRuleReq := httptest.NewRequest(http.MethodPost, "/v1/host/tenants/"+id+"/alert-rules", bytes.NewReader(diskRuleBody))
	diskRuleReq.Header.Set("Authorization", "Bearer host-op")
	diskRuleReq.Header.Set("Content-Type", "application/json")
	diskRuleRes := httptest.NewRecorder()
	handler.ServeHTTP(diskRuleRes, diskRuleReq)
	if diskRuleRes.Code != http.StatusOK {
		t.Fatalf("POST disk-free rule HTTP %d: %s", diskRuleRes.Code, diskRuleRes.Body.String())
	}

	ovReq := httptest.NewRequest(http.MethodGet, "/v1/host/overview", nil)
	ovReq.Header.Set("Authorization", "Bearer host-op")
	ovRes := httptest.NewRecorder()
	handler.ServeHTTP(ovRes, ovReq)
	if ovRes.Code != http.StatusOK {
		t.Fatalf("GET /v1/host/overview HTTP %d: %s", ovRes.Code, ovRes.Body.String())
	}
	var ov controlowner.HostOverview
	if err := json.Unmarshal(ovRes.Body.Bytes(), &ov); err != nil {
		t.Fatalf("decode overview: %v", err)
	}
	for _, wantID := range []string{"lane-hold", "error-rate", "backup-failed", "disk-free"} {
		if !slices.ContainsFunc(ov.Alerts, func(a protocol.OperationalAlert) bool { return a.ID == wantID }) {
			t.Fatalf("expected %q in host console alerts, got %+v", wantID, ov.Alerts)
		}
	}

	monReq := httptest.NewRequest(http.MethodGet, "/v1/monitoring/alerts", nil)
	monReq.Header.Set("Authorization", "Bearer admin-1")
	monReq.Header.Set(TenantHeader, id)
	monRes := httptest.NewRecorder()
	handler.ServeHTTP(monRes, monReq)
	if monRes.Code != http.StatusOK {
		t.Fatalf("GET /v1/monitoring/alerts HTTP %d: %s", monRes.Code, monRes.Body.String())
	}
	var monAlerts []monitoring.MonitoringAlert
	if err := json.Unmarshal(monRes.Body.Bytes(), &monAlerts); err != nil || len(monAlerts) < 4 {
		t.Fatalf("expected >=4 alerts in /v1/monitoring/alerts, got %+v (err=%v)", monAlerts, err)
	}

	notReq := httptest.NewRequest(http.MethodGet, "/v1/notifications", nil)
	notReq.Header.Set("Authorization", "Bearer admin-1")
	notReq.Header.Set(TenantHeader, id)
	notRes := httptest.NewRecorder()
	handler.ServeHTTP(notRes, notReq)
	if notRes.Code != http.StatusOK {
		t.Fatalf("GET /v1/notifications HTTP %d: %s", notRes.Code, notRes.Body.String())
	}
	var notices []platform.Notification
	if err := json.Unmarshal(notRes.Body.Bytes(), &notices); err != nil {
		t.Fatalf("decode notifications: %v", err)
	}
	unreadAlerts := 0
	for _, n := range notices {
		if !n.Read && n.Category == protocol.NotificationSystem {
			unreadAlerts++
		}
	}
	if unreadAlerts < 4 {
		t.Fatalf("expected >=4 unread alert notifications for admin-1, got %d (%+v)", unreadAlerts, notices)
	}

	currentNow = currentNow.Add(75 * time.Second)
	live.SyncAlerts(currentNow)
	brief := monitoring.CurrentOperationalAlerts(id, live.Projection)
	if !slices.ContainsFunc(brief, func(a protocol.OperationalAlert) bool { return a.ID == "lane-hold" }) {
		t.Fatal("lane incident closed during the recovery quiet window")
	}
	currentNow = currentNow.Add(10 * time.Minute)
	okBackupBody, _ := json.Marshal(protocol.BackupRequest{Reason: "recovery backup"})
	okBackupReq := httptest.NewRequest(http.MethodPost, "/v1/host/tenants/"+id+"/backup", bytes.NewReader(okBackupBody))
	okBackupReq.Header.Set("Authorization", "Bearer host-op")
	okBackupReq.Header.Set("Content-Type", "application/json")
	okBackupRes := httptest.NewRecorder()
	handler.ServeHTTP(okBackupRes, okBackupReq)
	if okBackupRes.Code != http.StatusOK {
		t.Fatalf("POST ok backup HTTP %d: %s", okBackupRes.Code, okBackupRes.Body.String())
	}

	lowDisk := 1.0
	recoverDiskBody, _ := json.Marshal(protocol.AlertRuleRequest{ID: "disk-free", Threshold: &lowDisk, Reason: "restore threshold"})
	recoverDiskReq := httptest.NewRequest(http.MethodPost, "/v1/host/tenants/"+id+"/alert-rules", bytes.NewReader(recoverDiskBody))
	recoverDiskReq.Header.Set("Authorization", "Bearer host-op")
	recoverDiskReq.Header.Set("Content-Type", "application/json")
	recoverDiskRes := httptest.NewRecorder()
	handler.ServeHTTP(recoverDiskRes, recoverDiskReq)
	if recoverDiskRes.Code != http.StatusOK {
		t.Fatalf("POST recover disk rule HTTP %d: %s", recoverDiskRes.Code, recoverDiskRes.Body.String())
	}

	ovRes2 := httptest.NewRecorder()
	handler.ServeHTTP(ovRes2, ovReq)
	var ov2 controlowner.HostOverview
	if err := json.Unmarshal(ovRes2.Body.Bytes(), &ov2); err != nil {
		t.Fatalf("decode overview after recovery: %v", err)
	}
	if len(ov2.Alerts) != 0 {
		t.Fatalf("all 4 operational alerts must auto-close on recovery, got %+v", ov2.Alerts)
	}

	notRes2 := httptest.NewRecorder()
	handler.ServeHTTP(notRes2, notReq)
	var notices2 []platform.Notification
	if err := json.Unmarshal(notRes2.Body.Bytes(), &notices2); err != nil {
		t.Fatalf("decode notifications after recovery: %v", err)
	}
	for _, n := range notices2 {
		if !n.Read {
			t.Fatalf("resolved alert notification must be marked read, got unread %+v", n)
		}
	}
}
