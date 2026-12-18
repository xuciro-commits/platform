package host

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"platformserver/kernel/protocol"
	"platformserver/platform"
	"platformserver/services/actions"
	automation "platformserver/services/automate/runtime"
	dataowner "platformserver/services/data"
	"platformserver/services/ontology"
	build "platformserver/services/resources/authoring"
	controlowner "platformserver/services/security/control"
	"platformserver/services/work"
)

func TestWorkspaceDevicesNativeObservationDispatchAndAutomationInvariants(t *testing.T) {
	const tenantID = "devices-native-inv"
	seats := []protocol.Seat{
		{Subjects: []string{"admin"}, Member: platform.Member{ID: "admin", Roles: map[string]string{"platform": "admin", build.ID: ontology.BuilderRole, "shop": "member"}}},
		{Subjects: []string{"operator"}, Member: platform.Member{ID: "operator", Roles: map[string]string{"shop": "member"}}},
	}
	live := newInvariantTenantWithApps(t, tenantID, []platform.Service{
		work.New(tenantID, actions.NewAuthority),
		automation.New(tenantID, actions.NewAuthority, PublicationResolver()),
	}, seats...)

	live.accept(t, "build.app.create", "build.app", "shop", map[string]any{"name": "shop", "title": "Production Ops"})
	live.accept(t, "build.object.create", build.ObjectType, "SHOP_ORDER", map[string]any{
		"project": "shop",
		"name":    "order",
		"title":   "Production Order",
		"fields": []map[string]any{
			{"name": "title", "title": "Title", "type": "text"},
		},
		"states": []ontology.State{{Name: "released", Title: "Released"}},
	})
	live.accept(t, "build.object.publish", build.ObjectType, "SHOP_ORDER", nil)

	controlowner.UseTokenKey([]byte("0123456789abcdef0123456789abcdef"))
	now := invariantClock
	host := NewHost(Tokens(map[string]string{
		"admin-token":    "admin",
		"operator-token": "operator",
	}), live.Tenant)
	host.Now = func() time.Time { return now }
	handler := host.Handler()

	callJSON := func(method, path, bearer string, body any) *httptest.ResponseRecorder {
		t.Helper()
		var raw []byte
		if body != nil {
			var err error
			raw, err = json.Marshal(body)
			if err != nil {
				t.Fatalf("marshal %s %s: %v", method, path, err)
			}
		}
		req := httptest.NewRequest(method, path, bytes.NewReader(raw))
		req.Header.Set(TenantHeader, tenantID)
		if bearer != "" {
			req.Header.Set("Authorization", "Bearer "+bearer)
		}
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}

	adminMember, _ := live.Member("admin")
	operatorMember, _ := live.Member("operator")
	submitAs := func(m platform.Member, schema, targetType, targetID string, payload map[string]any) {
		t.Helper()
		sub := live.submission(schema, targetType, targetID, payload)
		sub.PrincipalId = m.ID
		if _, refusal := live.Submit(m, sub, now); refusal != nil {
			t.Fatalf("submit %s on %s/%s as %s failed: %v", schema, targetType, targetID, m.ID, refusal)
		}
	}

	// 0. Verify parallel bespoke entities (build.devicewire, build.devicejob) do NOT exist in catalog
	if res := callJSON(http.MethodGet, "/v1/entities", "admin-token", nil); res.Code != http.StatusOK {
		t.Fatalf("GET /v1/entities: %d %s", res.Code, res.Body.String())
	} else {
		var entities []map[string]any
		_ = json.Unmarshal(res.Body.Bytes(), &entities)
		names := make([]string, 0, len(entities))
		for _, e := range entities {
			if typ, _ := e["type"].(string); typ != "" {
				names = append(names, typ)
			}
		}
		if !slices.Contains(names, "build.device") || !slices.Contains(names, protocol.DispatchType) {
			t.Fatalf("expected native build.device and build.dispatch in entities, got %v", names)
		}
		if slices.Contains(names, "build.devicewire") || slices.Contains(names, "build.devicejob") {
			t.Fatalf("bespoke parallel types must not exist in entities: %v", names)
		}
	}

	// 1. Register shared IoT devices under Data -> Devices (build.device) + built-in Observation source (build.observation)
	submitAs(operatorMember, "build.device.create", dataowner.DeviceType, "DEV-ASSY-PRINTER", map[string]any{
		"name": "printerassy01", "title": "总装产线工单打印机", "area": "总装一车间", "category": "printer", "protocol": "ipp",
	})
	submitAs(operatorMember, "build.device.create", dataowner.DeviceType, "DEV-QC-PRINTER", map[string]any{
		"name": "printerqc01", "title": "质检标签打印机", "area": "质检实验室", "category": "printer", "protocol": "tspl2",
	})
	submitAs(operatorMember, "build.device.create", dataowner.DeviceType, "DEV-WH-SCALE", map[string]any{
		"name": "scalewh01", "title": "收货月台电子台秤", "area": "原料仓收货区", "category": "meter", "protocol": "sbi", "dimension": "mass", "unit": "kg",
	})
	submitAs(operatorMember, "build.device.create", dataowner.DeviceType, "DEV-ENV-SENSOR", map[string]any{
		"name": "sensorenv01", "title": "总装车间温湿度传感终端", "area": "总装一车间", "category": "sensor", "protocol": "mqtt_http", "dimension": "temperature", "unit": "°C",
	})
	submitAs(operatorMember, "build.device.create", dataowner.DeviceType, "DEV-GATE-PLC", map[string]any{
		"name": "plcgate01", "title": "总装过站联锁控制器", "area": "总装一车间", "category": "actuator", "protocol": "modbus_tcp",
	})

	submitAs(adminMember, "build.connection.create", "build.connection", "CONN-DEVICE-RING", map[string]any{
		"name":    "devicering",
		"title":   "Built-in IoT Telemetry Ring",
		"kind":    "http",
		"address": dataowner.InternalTelemetryAddress,
	})
	submitAs(adminMember, "build.connection.check", "build.connection", "CONN-DEVICE-RING", map[string]any{})
	live.CheckConnections(now)
	for _, fn := range live.dispatches(now) {
		fn()
	}
	submitAs(adminMember, "build.observation.create", "build.observation", "OBS-WORKSHOP-TEMP", map[string]any{
		"name":                       "workshoptemp",
		"title":                      "Workshop Temperature Telemetry",
		"connection":                 "CONN-DEVICE-RING",
		"object":                     "build.device",
		"deviceField":                "name",
		"signal":                     "temperature",
		"unit":                       "C",
		"path":                       "/internal/temp",
		"windowSeconds":              300,
		"expectedRetentionSeconds":   3600,
		"expectedGranularitySeconds": 5,
		"roles":                      []string{"builder"},
	})
	submitAs(adminMember, "build.observation.publish", "build.observation", "OBS-WORKSHOP-TEMP", map[string]any{})
	submitAs(operatorMember, "build.device.edit", dataowner.DeviceType, "DEV-ENV-SENSOR", map[string]any{
		"name":        "sensorenv01",
		"title":       "总装车间温湿度传感终端",
		"area":        "总装一车间",
		"category":    "sensor",
		"protocol":    "mqtt_http",
		"observation": "OBS-WORKSHOP-TEMP",
		"dimension":   "temperature",
		"unit":        "C",
	})

	// 2. Pair printer via independent dev_* credential (decoupled from personal avatar/account)
	pairRes := callJSON(http.MethodPost, "/v1/devices/DEV-ASSY-PRINTER/pair", "operator-token", map[string]any{})
	if pairRes.Code != http.StatusOK {
		t.Fatalf("pair device failed: %d %s", pairRes.Code, pairRes.Body.String())
	}
	var pairBody map[string]string
	_ = json.Unmarshal(pairRes.Body.Bytes(), &pairBody)
	claimRes := callJSON(http.MethodPost, "/v1/devices/claim", "", map[string]string{
		"tenant": tenantID,
		"code":   pairBody["code"],
	})
	if claimRes.Code != http.StatusOK {
		t.Fatalf("claim device credential failed: %d %s", claimRes.Code, claimRes.Body.String())
	}
	var claimBody map[string]string
	_ = json.Unmarshal(claimRes.Body.Bytes(), &claimBody)
	printerCred := claimBody["credential"]
	if len(printerCred) < 12 || printerCred[:4] != "dev_" {
		t.Fatalf("expected independent dev_* credential, got %q", printerCred)
	}

	// 3. Multi-printer fan-out & strict FIFO queue in native build.dispatch
	submitAs(operatorMember, "shop.order.create", "shop.order", "SO-2026-019", map[string]any{"title": "客户订单 #SO-2026-019"})
	submitAs(operatorMember, "build.device.enqueue", dataowner.DeviceType, "DEV-ASSY-PRINTER", map[string]any{
		"devices":    []string{"DEV-ASSY-PRINTER", "DEV-QC-PRINTER"},
		"kind":       "document",
		"title":      "客户订单派工单 #SO-2026-019",
		"sourceType": "shop.order",
		"sourceId":   "SO-2026-019",
		"content":    "料号: XH-400 · 数量: 120 台",
		"copies":     1,
	})
	submitAs(operatorMember, "build.device.enqueue", dataowner.DeviceType, "DEV-ASSY-PRINTER", map[string]any{
		"devices": []string{"DEV-ASSY-PRINTER"},
		"kind":    "card",
		"title":   "工序流转卡 #LOT-8801",
		"copies":  2,
	})

	poll1 := callJSON(http.MethodPost, "/v1/devices/channel", printerCred, map[string]any{"kind": "poll"})
	if poll1.Code != http.StatusOK {
		t.Fatalf("printer poll #1 failed: %d %s", poll1.Code, poll1.Body.String())
	}
	var pollAns1 dataowner.DeviceChannelAnswer
	_ = json.Unmarshal(poll1.Body.Bytes(), &pollAns1)
	if pollAns1.QueueDepth != 2 || pollAns1.HeadDispatch == nil || pollAns1.HeadDispatch.Sequence != 1 {
		t.Fatalf("expected FIFO head sequence=1 and depth=2, got %+v (head=%+v)", pollAns1, pollAns1.HeadDispatch)
	}

	dispatchesRes := callJSON(http.MethodGet, "/v1/records/build.dispatch?limit=50", "operator-token", nil)
	if dispatchesRes.Code != http.StatusOK {
		t.Fatalf("operator read build.dispatch failed: %d %s", dispatchesRes.Code, dispatchesRes.Body.String())
	}
	var dispatchesPage struct {
		Records []map[string]any `json:"records"`
	}
	_ = json.Unmarshal(dispatchesRes.Body.Bytes(), &dispatchesPage)
	var dspSeq1, dspSeq2 string
	for _, rec := range dispatchesPage.Records {
		if rec["device"] == "DEV-ASSY-PRINTER" {
			seq, _ := rec["sequence"].(float64)
			if int(seq) == 1 {
				dspSeq1, _ = rec["id"].(string)
			} else if int(seq) == 2 {
				dspSeq2, _ = rec["id"].(string)
			}
		}
	}
	if dspSeq1 == "" || dspSeq2 == "" {
		t.Fatalf("missing FIFO build.dispatch records: %+v", dispatchesPage.Records)
	}
	outSub := live.submission("build.dispatch.complete", protocol.DispatchType, dspSeq2, map[string]any{"receipt": "SKIP"})
	outSub.PrincipalId = operatorMember.ID
	if _, refusal := live.Submit(operatorMember, outSub, now); refusal == nil {
		t.Fatalf("FIFO violated: sequence 2 completed while sequence 1 was still pending!")
	}

	// Paper-out hold -> release -> sequential completion via dev_* channel
	if holdRes := callJSON(http.MethodPost, "/v1/devices/channel", printerCred, map[string]any{
		"kind":       "hold",
		"dispatchId": dspSeq1,
		"reason":     "缺纸待补充",
	}); holdRes.Code != http.StatusOK {
		t.Fatalf("hold dispatch failed: %d %s", holdRes.Code, holdRes.Body.String())
	}
	submitAs(operatorMember, "build.dispatch.release", protocol.DispatchType, dspSeq1, map[string]any{})
	if ack1 := callJSON(http.MethodPost, "/v1/devices/channel", printerCred, map[string]any{
		"kind":       "complete",
		"dispatchId": dspSeq1,
		"receipt":    "IPP-JOB-101",
	}); ack1.Code != http.StatusOK {
		t.Fatalf("complete seq 1 failed: %d %s", ack1.Code, ack1.Body.String())
	}
	if ack2 := callJSON(http.MethodPost, "/v1/devices/channel", printerCred, map[string]any{
		"kind":       "complete",
		"dispatchId": dspSeq2,
		"receipt":    "IPP-JOB-102",
	}); ack2.Code != http.StatusOK {
		t.Fatalf("complete seq 2 failed: %d %s", ack2.Code, ack2.Body.String())
	}

	// 4. Scale sequential placement SampleSeq tracking (1x / Nx continuous entry)
	sigScale1 := callJSON(http.MethodPost, "/v1/devices/DEV-WH-SCALE/ingest", "operator-token", map[string]any{
		"value":  "24.80",
		"unit":   "kg",
		"stable": true,
	})
	if sigScale1.Code != http.StatusOK {
		t.Fatalf("scale sample 1 failed: %d %s", sigScale1.Code, sigScale1.Body.String())
	}
	var scaleAns1 dataowner.DeviceSignalAnswer
	_ = json.Unmarshal(sigScale1.Body.Bytes(), &scaleAns1)
	_ = callJSON(http.MethodPost, "/v1/devices/DEV-WH-SCALE/ingest", "operator-token", map[string]any{"value": "0", "unit": "kg", "stable": true})
	sigScale2 := callJSON(http.MethodPost, "/v1/devices/DEV-WH-SCALE/ingest", "operator-token", map[string]any{
		"value":  "25.15",
		"unit":   "kg",
		"stable": true,
	})
	var scaleAns2 dataowner.DeviceSignalAnswer
	_ = json.Unmarshal(sigScale2.Body.Bytes(), &scaleAns2)
	if scaleAns1.SampleSeq != 1 || scaleAns2.SampleSeq != 2 {
		t.Fatalf("expected SampleSeq 1 -> 2 across distinct placements, got %d -> %d", scaleAns1.SampleSeq, scaleAns2.SampleSeq)
	}

	// 5. Native 1-to-Many Automation (Logic -> Automations: build.process)
	//    (A) Business order released -> fan-out print to both printers
	submitAs(adminMember, "build.process.create", protocol.ProcessType, "AUTO-ORDER-PRINT", map[string]any{
		"name":   "orderreleaseprint",
		"title":  "生产工单下达自动派发车间与质检打印队列",
		"kind":   "automation",
		"object": "shop.order",
		"when":   "released",
		"steps": []map[string]any{
			{
				"name":   "fanoutprint",
				"kind":   "action",
				"act":    "build.device.enqueue",
				"target": map[string]any{"source": "literal", "value": "DEV-ASSY-PRINTER"},
				"inputs": map[string]any{
					"devices": map[string]any{"source": "literal", "value": []string{"DEV-ASSY-PRINTER", "DEV-QC-PRINTER"}},
					"kind":    map[string]any{"source": "literal", "value": "document"},
					"title":   map[string]any{"source": "subject", "path": []string{"title"}},
				},
			},
		},
	})
	submitAs(adminMember, protocol.SchemaProcess, protocol.ProcessType, "AUTO-ORDER-PRINT", map[string]any{})
	submitAs(operatorMember, "shop.order.create", "shop.order", "ORD-001", map[string]any{"title": "新订单自动下发双车间打印单"})
	live.Work(now.Add(time.Second))

	//    (B) Sensor temperature > 38 -> 1-to-many: notify + print alert + lock gate actuator
	submitAs(adminMember, "build.process.create", protocol.ProcessType, "AUTO-ENV-HIGH-TEMP", map[string]any{
		"name":   "envhightempalert",
		"title":  "车间高温越限联动告警与工站联锁",
		"kind":   "automation",
		"object": "build.device",
		"repeat": true,
		"trigger": map[string]any{
			"op":   "and",
			"kind": "boolean",
			"args": []any{
				map[string]any{
					"op":   "=",
					"kind": "boolean",
					"args": []any{
						map[string]any{"kind": "json", "ref": "subject.name"},
						map[string]any{"kind": "json", "lit": map[string]any{"value": "sensorenv01"}},
					},
				},
				map[string]any{
					"op":   ">",
					"kind": "boolean",
					"args": []any{
						map[string]any{"kind": "json", "ref": "subject.lastNumericValue"},
						map[string]any{"kind": "json", "lit": map[string]any{"value": 38}},
					},
				},
			},
		},
		"steps": []map[string]any{
			{
				"name": "notifyteam",
				"kind": "notify",
				"notify": map[string]any{
					"title": "环境温度超阈值预警",
					"body":  "总装一车间温湿度传感终端温度超过 38°C，已自动下发打印预警单与联锁控制指令。",
					"field": "pairedBy",
				},
				"next": "printalert",
			},
			{
				"name":   "printalert",
				"kind":   "action",
				"act":    "build.device.enqueue",
				"target": map[string]any{"source": "literal", "value": "DEV-ASSY-PRINTER"},
				"inputs": map[string]any{
					"kind":  map[string]any{"source": "literal", "value": "document"},
					"title": map[string]any{"source": "literal", "value": "车间环境温度越限预警单"},
				},
				"next": "lockgate",
			},
			{
				"name":   "lockgate",
				"kind":   "action",
				"act":    "build.device.enqueue",
				"target": map[string]any{"source": "literal", "value": "DEV-GATE-PLC"},
				"inputs": map[string]any{
					"kind":    map[string]any{"source": "literal", "value": "command"},
					"title":   map[string]any{"source": "literal", "value": "INTERLOCK_HOLD"},
					"content": map[string]any{"source": "subject", "path": []string{"lastValue"}},
				},
			},
		},
	})
	submitAs(adminMember, protocol.SchemaProcess, protocol.ProcessType, "AUTO-ENV-HIGH-TEMP", map[string]any{})
	_ = callJSON(http.MethodPost, "/v1/devices/DEV-ENV-SENSOR/pair", "operator-token", map[string]any{})

	now = now.Add(5 * time.Second)
	sigTemp := callJSON(http.MethodPost, "/v1/devices/DEV-ENV-SENSOR/ingest", "operator-token", map[string]any{
		"value":  "41.6",
		"unit":   "°C",
		"stable": true,
	})
	if sigTemp.Code != http.StatusOK {
		t.Fatalf("sensor ingest failed: %d %s", sigTemp.Code, sigTemp.Body.String())
	}
	var tempAns dataowner.DeviceSignalAnswer
	_ = json.Unmarshal(sigTemp.Body.Bytes(), &tempAns)
	if tempAns.ObservationRevision == "" {
		t.Fatalf("expected native TelemetryStore revision on observation-linked device, got %+v", tempAns)
	}
	live.Work(now.Add(time.Second))

	obsRead := callJSON(http.MethodPost, "/v1/observations/build/workshoptemp/read", "admin-token", map[string]any{
		"record": "DEV-ENV-SENSOR",
		"since":  now.Add(-time.Minute).UTC().Format(time.RFC3339),
		"until":  now.Add(time.Minute).UTC().Format(time.RFC3339),
		"mode":   "summary",
	})
	if obsRead.Code != http.StatusOK {
		t.Fatalf("native observation read failed: %d %s", obsRead.Code, obsRead.Body.String())
	}
	var obsResult platform.ObservationResult
	_ = json.Unmarshal(obsRead.Body.Bytes(), &obsResult)
	if obsResult.Window.Last != "41.6" {
		t.Fatalf("expected native observation window last=41.6, got %+v", obsResult)
	}

	afterDispatchesRes := callJSON(http.MethodGet, "/v1/records/build.dispatch?limit=50", "operator-token", nil)
	var afterDispatches struct {
		Records []map[string]any `json:"records"`
	}
	_ = json.Unmarshal(afterDispatchesRes.Body.Bytes(), &afterDispatches)
	foundOrderAssy, foundOrderQC, foundPrinterAlert, foundGateInterlock := false, false, false, false
	for _, rec := range afterDispatches.Records {
		if rec["device"] == "DEV-ASSY-PRINTER" && rec["title"] == "新订单自动下发双车间打印单" {
			foundOrderAssy = true
		}
		if rec["device"] == "DEV-QC-PRINTER" && rec["title"] == "新订单自动下发双车间打印单" {
			foundOrderQC = true
		}
		if rec["device"] == "DEV-ASSY-PRINTER" && rec["title"] == "车间环境温度越限预警单" && rec["state"] == "pending" {
			foundPrinterAlert = true
		}
		if rec["device"] == "DEV-GATE-PLC" && rec["title"] == "INTERLOCK_HOLD" && rec["state"] == "pending" {
			foundGateInterlock = true
		}
	}
	if !foundOrderAssy || !foundOrderQC || !foundPrinterAlert || !foundGateInterlock {
		t.Fatalf("expected native build.process business-to-device & 1-to-many dispatches, got %+v", afterDispatches.Records)
	}
	if notes := live.Notices.ForMember("operator"); len(notes) == 0 {
		t.Fatalf("expected native notification from build.process automation")
	}

	// 6. Rotating device credential revokes dev_* immediately without invalidating member session token
	submitAs(operatorMember, "build.device.rotate", dataowner.DeviceType, "DEV-ASSY-PRINTER", map[string]any{})
	if revoked := callJSON(http.MethodPost, "/v1/devices/channel", printerCred, map[string]any{"kind": "poll"}); revoked.Code != http.StatusForbidden && revoked.Code != http.StatusUnauthorized {
		t.Fatalf("expected rotated dev_* credential to be rejected, got %d", revoked.Code)
	}
	if meCheck := callJSON(http.MethodGet, "/v1/me", "operator-token", nil); meCheck.Code != http.StatusOK {
		t.Fatalf("rotating device credential must not affect member session, got %d", meCheck.Code)
	}
}
