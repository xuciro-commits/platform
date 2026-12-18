package host

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"platformserver/kernel/protocol"
	"platformserver/platform"
	dataowner "platformserver/services/data"
	"platformserver/services/ontology"
	build "platformserver/services/resources/authoring"
	controlowner "platformserver/services/security/control"
)

func TestWorkspaceDevicesPlatformHubFIFOAndWiringInvariants(t *testing.T) {
	seats := []protocol.Seat{
		{Subjects: []string{"admin"}, Member: platform.Member{ID: "admin", Roles: map[string]string{"platform": "admin", build.ID: ontology.BuilderRole}}},
		{Subjects: []string{"operator"}, Member: platform.Member{ID: "operator", Roles: map[string]string{"shop": "member"}}},
	}
	live := newInvariantTenant(t, "workspace-devices-hub", seats...)

	// Author two minimal business objects ("shop.order" and "shop.ticket") to verify
	// system_to_device auto-printing and signal_to_system 1-to-many business triggers.
	live.accept(t, "build.app.create", "build.app", "shop", map[string]any{"name": "shop", "title": "Workshop Ops"})
	live.accept(t, "build.object.create", build.ObjectType, "SHOP_ORDER", map[string]any{
		"project": "shop",
		"name":    "order",
		"title":   "Customer Demand",
		"fields": []map[string]any{
			{"name": "title", "title": "Title", "type": "text"},
			{"name": "workshop", "title": "Workshop", "type": "text"},
		},
	})
	live.accept(t, "build.object.publish", build.ObjectType, "SHOP_ORDER", nil)
	live.accept(t, "build.object.create", build.ObjectType, "SHOP_TICKET", map[string]any{
		"project": "shop",
		"name":    "ticket",
		"title":   "Workshop Alert",
		"fields": []map[string]any{
			{"name": "title", "title": "Title", "type": "text"},
			{"name": "reading", "title": "Reading", "type": "text"},
		},
	})
	live.accept(t, "build.object.publish", build.ObjectType, "SHOP_TICKET", nil)

	controlowner.UseTokenKey([]byte("0123456789abcdef0123456789abcdef"))
	clock := invariantClock
	host := NewHost(Tokens(map[string]string{
		"admin-token":    "admin",
		"operator-token": "operator",
	}), live.Tenant)
	host.Now = func() time.Time { return clock }
	server := httptest.NewServer(host.Handler())
	defer server.Close()

	doJSON := func(token, method, path, body string) (int, string) {
		t.Helper()
		var reader io.Reader
		if body != "" {
			reader = strings.NewReader(body)
		}
		req, err := http.NewRequestWithContext(t.Context(), method, server.URL+path, reader)
		if err != nil {
			t.Fatal(err)
		}
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		req.Header.Set(TenantHeader, live.ID)
		resp, err := server.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		raw, err := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if err != nil {
			t.Fatal(err)
		}
		return resp.StatusCode, string(raw)
	}

	operatorMember, _ := live.Member("operator")
	submitAs := func(m platform.Member, schema, targetType, targetID string, payload map[string]any) {
		t.Helper()
		sub := live.submission(schema, targetType, targetID, payload)
		sub.PrincipalId = m.ID
		if _, refusal := live.Submit(m, sub, clock); refusal != nil {
			t.Fatalf("submit %s on %s/%s as %s failed: %v", schema, targetType, targetID, m.ID, refusal)
		}
	}

	// 1. Any workspace member (without builder/admin privileges) can register shared platform devices,
	//    and AI (/mcp) automatically sees build.device / build.devicejob / build.devicewire tools.
	submitAs(operatorMember, "build.device.create", dataowner.DeviceType, "DEV-WS3-PRINTER", map[string]any{
		"name": "ws3-printer", "title": "3号车间主打印机", "space": "3号车间", "organ": "output",
		"formats": []string{"document", "card", "label"}, "deliveryMode": "standby", "protocol": "ipp",
	})
	submitAs(operatorMember, "build.device.create", dataowner.DeviceType, "DEV-QC-PRINTER", map[string]any{
		"name": "qc-printer", "title": "质检室标签打印机", "space": "质检室", "organ": "output",
		"formats": []string{"label", "card"}, "deliveryMode": "standby", "protocol": "tspl2",
	})
	submitAs(operatorMember, "build.device.create", dataowner.DeviceType, "DEV-WH-SCALE", map[string]any{
		"name": "wh-scale-1", "title": "原料仓1号电子秤", "space": "原料仓", "organ": "meter",
		"dimension": "mass", "unit": "kg", "protocol": "sics",
	})
	submitAs(operatorMember, "build.device.create", dataowner.DeviceType, "DEV-WS3-ENV", map[string]any{
		"name": "ws3-env", "title": "3号车间温湿度气味监测仪", "space": "3号车间", "organ": "sensor",
		"dimension": "temperature", "unit": "C", "protocol": "http",
	})
	submitAs(operatorMember, "build.device.create", dataowner.DeviceType, "DEV-WS3-GATE", map[string]any{
		"name": "ws3-gate", "title": "3号车间警示声光执行器", "space": "3号车间", "organ": "actuator",
		"formats": []string{"alert", "command"}, "deliveryMode": "standby",
	})

	status, mcpTools := doJSON("operator-token", http.MethodPost, "/mcp", `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`)
	if status != http.StatusOK || !strings.Contains(mcpTools, "query_build_device") || !strings.Contains(mcpTools, "build_device_print") || !strings.Contains(mcpTools, "build_devicewire_create") {
		t.Fatalf("expected /mcp catalog to expose shared device tools for AI & members, got %d: %s", status, mcpTools)
	}

	// 2. Independent dev_* credential pairing, one-time claim, channel poll, and instant rotation revocation.
	status, pairRaw := doJSON("operator-token", http.MethodPost, "/v1/devices/DEV-WS3-PRINTER/pair", `{}`)
	if status != http.StatusOK {
		t.Fatalf("pair device failed: %d %s", status, pairRaw)
	}
	var pairAns struct {
		Code     string `json:"code"`
		DeviceID string `json:"deviceId"`
	}
	if err := json.Unmarshal([]byte(pairRaw), &pairAns); err != nil || len(pairAns.Code) != 12 {
		t.Fatalf("unexpected pairing answer: %s (%v)", pairRaw, err)
	}
	status, claimRaw := doJSON("", http.MethodPost, "/v1/devices/claim", `{"tenant":"`+live.ID+`","code":"`+pairAns.Code+`"}`)
	if status != http.StatusOK {
		t.Fatalf("claim device code failed: %d %s", status, claimRaw)
	}
	var claimAns struct {
		Token string `json:"credential"`
	}
	if err := json.Unmarshal([]byte(claimRaw), &claimAns); err != nil || !strings.HasPrefix(claimAns.Token, "dev_") {
		t.Fatalf("expected independent dev_* token, got %s (%v)", claimRaw, err)
	}
	// Second claim of the same one-time code must fail.
	if replayStatus, _ := doJSON("", http.MethodPost, "/v1/devices/claim", `{"tenant":"`+live.ID+`","code":"`+pairAns.Code+`"}`); replayStatus == http.StatusOK {
		t.Fatal("replayed device pairing code must be rejected")
	}

	// 3. Simultaneous multi-printer dispatch & strict per-printer FIFO ordering (#1 before #2).
	submitAs(operatorMember, dataowner.SchemaDevicePrint, dataowner.DeviceType, "DEV-WS3-PRINTER", map[string]any{
		"devices": []string{"DEV-WS3-PRINTER", "DEV-QC-PRINTER"},
		"kind":    "document", "title": "客户需求单 #A1", "content": "Order A1", "copies": 1,
	})
	submitAs(operatorMember, dataowner.SchemaDevicePrint, dataowner.DeviceType, "DEV-WS3-PRINTER", map[string]any{
		"devices": []string{"DEV-WS3-PRINTER", "DEV-QC-PRINTER"},
		"kind":    "card", "title": "生产批量卡 #A2", "content": "Batch A2", "copies": 2,
	})

	jobsOf := func(devID string) []dataowner.DeviceJob {
		t.Helper()
		jobs, err := live.deviceHost().ReadDeviceJobs(t.Context(), operatorMember, devID, clock)
		if err != nil {
			t.Fatal(err)
		}
		return jobs
	}
	ws3Jobs := jobsOf("DEV-WS3-PRINTER")
	qcJobs := jobsOf("DEV-QC-PRINTER")
	if len(ws3Jobs) != 2 || len(qcJobs) != 2 {
		t.Fatalf("expected 2 FIFO jobs per printer, got ws3=%d qc=%d", len(ws3Jobs), len(qcJobs))
	}
	var ws3Job1, ws3Job2, qcJob1, qcJob2 dataowner.DeviceJob
	for _, j := range ws3Jobs {
		if j.Sequence == 1 {
			ws3Job1 = j
		} else if j.Sequence == 2 {
			ws3Job2 = j
		}
	}
	for _, j := range qcJobs {
		if j.Sequence == 1 {
			qcJob1 = j
		} else if j.Sequence == 2 {
			qcJob2 = j
		}
	}
	if ws3Job1.ID == "" || ws3Job2.ID == "" || qcJob1.ID == "" || qcJob2.ID == "" {
		t.Fatalf("missing monotonic sequence #1/#2 across printers: ws3=%+v qc=%+v", ws3Jobs, qcJobs)
	}

	// Out-of-order completion (#2 before #1) MUST be refused.
	outOfOrder := live.submission(dataowner.SchemaDeviceJobComplete, dataowner.DeviceJobType, ws3Job2.ID, map[string]any{"receipt": "SKIP-1"})
	outOfOrder.PrincipalId = operatorMember.ID
	if _, refusal := live.Submit(operatorMember, outOfOrder, clock); refusal == nil {
		t.Fatal("FIFO violation: completing job #2 before job #1 must be refused")
	}

	// Paper-out block on WS3 printer #1 must NOT block QC printer from finishing #1 and #2 in FIFO order.
	submitAs(operatorMember, dataowner.SchemaDeviceJobBlock, dataowner.DeviceJobType, ws3Job1.ID, map[string]any{"reason": "3号车间缺纸"})
	submitAs(operatorMember, dataowner.SchemaDeviceJobComplete, dataowner.DeviceJobType, qcJob1.ID, map[string]any{"receipt": "QC-OK-1"})
	submitAs(operatorMember, dataowner.SchemaDeviceJobComplete, dataowner.DeviceJobType, qcJob2.ID, map[string]any{"receipt": "QC-OK-2"})

	// Device channel poll on WS3 while blocked returns empty jobs; once resumed, returns #1 at head of queue.
	status, pollBlocked := doJSON(claimAns.Token, http.MethodPost, "/v1/devices/channel", `{"kind":"poll"}`)
	if status != http.StatusOK || strings.Contains(pollBlocked, ws3Job1.ID) {
		t.Fatalf("blocked head job must pause WS3 printer channel poll, got %d: %s", status, pollBlocked)
	}
	submitAs(operatorMember, dataowner.SchemaDeviceJobResume, dataowner.DeviceJobType, ws3Job1.ID, map[string]any{})
	status, pollReleased := doJSON(claimAns.Token, http.MethodPost, "/v1/devices/channel", `{"kind":"poll"}`)
	if status != http.StatusOK || !strings.Contains(pollReleased, ws3Job1.ID) {
		t.Fatalf("resumed head job #1 must appear first in poll, got %d: %s", status, pollReleased)
	}
	status, ack1 := doJSON(claimAns.Token, http.MethodPost, "/v1/devices/channel", `{"kind":"ack","jobId":"`+ws3Job1.ID+`","receipt":"IPP-001"}`)
	if status != http.StatusOK {
		t.Fatalf("channel ack #1 failed: %d %s", status, ack1)
	}
	status, ack2 := doJSON(claimAns.Token, http.MethodPost, "/v1/devices/channel", `{"kind":"complete","jobId":"`+ws3Job2.ID+`","receipt":"IPP-002"}`)
	if status != http.StatusOK {
		t.Fatalf("channel ack #2 failed after #1 done: %d %s", status, ack2)
	}

	// Rotating the device key immediately revokes old dev_* token without affecting operator-token.
	submitAs(operatorMember, dataowner.SchemaDeviceRotate, dataowner.DeviceType, "DEV-WS3-PRINTER", map[string]any{})
	if rotStatus, _ := doJSON(claimAns.Token, http.MethodPost, "/v1/devices/channel", `{"kind":"poll"}`); rotStatus == http.StatusOK {
		t.Fatal("rotated device tokenGeneration must reject old dev_* token")
	}

	// 4. Shared scale live stream & placementSeq zero-reset edge detection (1x vs Nx continuous weighing).
	streamCtx, cancelStream := context.WithCancel(t.Context())
	defer cancelStream()
	streamReq, err := http.NewRequestWithContext(streamCtx, http.MethodGet, server.URL+"/v1/devices/stream?ids=DEV-WH-SCALE", nil)
	if err != nil {
		t.Fatal(err)
	}
	streamReq.Header.Set("Authorization", "Bearer operator-token")
	streamReq.Header.Set(TenantHeader, live.ID)
	streamResp, err := server.Client().Do(streamReq)
	if err != nil {
		t.Fatal(err)
	}
	defer streamResp.Body.Close()
	if streamResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 SSE stream, got %d", streamResp.StatusCode)
	}

	pushScale := func(val string, stable bool) dataowner.DeviceSignalAnswer {
		t.Helper()
		clock = clock.Add(500 * time.Millisecond)
		stableLit := "true"
		if !stable {
			stableLit = "false"
		}
		st, raw := doJSON("operator-token", http.MethodPost, "/v1/devices/DEV-WH-SCALE/signal", `{"value":"`+val+`","unit":"kg","stable":`+stableLit+`}`)
		if st != http.StatusOK {
			t.Fatalf("push scale signal failed: %d %s", st, raw)
		}
		var ans dataowner.DeviceSignalAnswer
		if err := json.Unmarshal([]byte(raw), &ans); err != nil {
			t.Fatal(err)
		}
		return ans
	}
	s1 := pushScale("12.50", true)
	s1Repeat := pushScale("12.50", true)
	if s1.Sample.PlacementSeq != 1 || s1Repeat.Sample.PlacementSeq != 1 || !strings.HasPrefix(s1.Sample.Proof, "devproof_") {
		t.Fatalf("static load must stay at placementSeq=1 with signed proof, got s1=%+v repeat=%+v", s1.Sample, s1Repeat.Sample)
	}
	_ = pushScale("0.00", true)
	s2 := pushScale("12.80", true)
	if s2.Sample.PlacementSeq != 2 {
		t.Fatalf("zero-reset + new stable load must advance placementSeq to 2, got %+v", s2.Sample)
	}

	sseReader := bufio.NewReader(streamResp.Body)
	line, err := sseReader.ReadString('\n')
	if err != nil || !strings.HasPrefix(line, "data: ") {
		t.Fatalf("expected SSE data frame from /v1/devices/stream, got %q (%v)", line, err)
	}

	// 5. 1-to-Many sensor signal fan-out (signal_to_system) + system_to_device auto-printing on record submit.
	submitAs(operatorMember, "build.devicewire.create", dataowner.DeviceWireType, "WIRE-ENV-ALERT", map[string]any{
		"title":         "3号车间高温超限联动声光与打印预警单",
		"space":         "3号车间",
		"direction":     "signal_to_system",
		"sourceDevice":  "DEV-WS3-ENV",
		"operator":      "gt",
		"threshold":     "35",
		"enabled":       true,
		"targetDevices": []string{"DEV-WS3-PRINTER", "DEV-WS3-GATE"},
		"targetActions": []map[string]any{
			{
				"kind":       "action",
				"schema":     "shop.ticket.create",
				"targetType": "shop.ticket",
				"payload":    map[string]any{"title": "高温预警:{{deviceTitle}}", "reading": "{{value}} {{unit}}"},
			},
		},
	})
	submitAs(operatorMember, "build.devicewire.create", dataowner.DeviceWireType, "WIRE-ORDER-PRINT", map[string]any{
		"title":         "新客户需求直打3号车间与质检室",
		"space":         "3号车间",
		"direction":     "system_to_device",
		"triggerObject": "shop.order",
		"triggerField":  "create",
		"enabled":       true,
		"targetDevices": []string{"DEV-WS3-PRINTER", "DEV-QC-PRINTER"},
	})

	// Below threshold (26°C) must NOT trigger WIRE-ENV-ALERT.
	stBelow, rawBelow := doJSON("operator-token", http.MethodPost, "/v1/devices/DEV-WS3-ENV/signal", `{"value":"26.0","unit":"C","stable":true}`)
	if stBelow != http.StatusOK || strings.Contains(rawBelow, "WIRE-ENV-ALERT") {
		t.Fatalf("26C should not trigger >35C wire: %d %s", stBelow, rawBelow)
	}
	// Above threshold (38.5°C) fans out to BOTH devices AND creates the shop.ticket record!
	stAbove, rawAbove := doJSON("operator-token", http.MethodPost, "/v1/devices/DEV-WS3-ENV/signal", `{"value":"38.5","unit":"C","stable":true}`)
	if stAbove != http.StatusOK || !strings.Contains(rawAbove, "WIRE-ENV-ALERT") {
		t.Fatalf("38.5C must trigger WIRE-ENV-ALERT: %d %s", stAbove, rawAbove)
	}
	gateJobs := jobsOf("DEV-WS3-GATE")
	if len(gateJobs) != 1 || gateJobs[0].Sequence != 1 {
		t.Fatalf("expected 1 actuator command job on DEV-WS3-GATE, got %+v", gateJobs)
	}
	tickets, refusal := live.Records(t.Context(), live.member(t), "shop.ticket", platform.Query{Limit: 10}, clock)
	if refusal != nil || len(tickets.Records) != 1 || !strings.Contains(string(platform.Raw(tickets.Records[0])), "38.5 C") {
		t.Fatalf("expected signal_to_system to create 1 shop.ticket with interpolated reading, got %d (%v)", len(tickets.Records), refusal)
	}

	// Creating a new customer demand ("shop.order.create") automatically dispatches FIFO print jobs to WS3 + QC!
	live.accept(t, "shop.order.create", "shop.order", "ORD-2026-01", map[string]any{
		"title":    "星河精密转子急单 500 件",
		"workshop": "3号车间",
	})
	if gotWS3 := len(jobsOf("DEV-WS3-PRINTER")); gotWS3 != 4 {
		t.Fatalf("expected DEV-WS3-PRINTER to have 4 cumulative FIFO jobs (2 manual + 1 sensor alert + 1 auto order), got %d", gotWS3)
	}
	if gotQC := len(jobsOf("DEV-QC-PRINTER")); gotQC != 3 {
		t.Fatalf("expected DEV-QC-PRINTER to have 3 cumulative FIFO jobs (2 manual + 1 auto order), got %d", gotQC)
	}
}
