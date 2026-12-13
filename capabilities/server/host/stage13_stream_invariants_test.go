package host

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"platformserver/platform"
	dataowner "platformserver/services/data"
)

type ssePipeResponseWriter struct {
	header  http.Header
	pw      *io.PipeWriter
	mu      sync.Mutex
	code    int
	started chan int
	once    sync.Once
}

func newSSEPipeResponseWriter() (*ssePipeResponseWriter, *io.PipeReader) {
	pr, pw := io.Pipe()
	return &ssePipeResponseWriter{
		header:  make(http.Header),
		pw:      pw,
		code:    http.StatusOK,
		started: make(chan int, 1),
	}, pr
}

func (w *ssePipeResponseWriter) Header() http.Header { return w.header }

func (w *ssePipeResponseWriter) WriteHeader(statusCode int) {
	w.mu.Lock()
	w.code = statusCode
	w.mu.Unlock()
	w.once.Do(func() { w.started <- statusCode })
}

func (w *ssePipeResponseWriter) Write(p []byte) (int, error) {
	w.once.Do(func() {
		w.mu.Lock()
		c := w.code
		w.mu.Unlock()
		w.started <- c
	})
	return w.pw.Write(p)
}

func (w *ssePipeResponseWriter) Flush() {}

func TestInvariantK86ObservationStreamAuthorizedAndOutOfLane(t *testing.T) {
	var clockMu sync.Mutex
	clockNow := time.Date(2026, 10, 12, 10, 0, 15, 0, time.UTC)
	getNow := func() time.Time {
		clockMu.Lock()
		defer clockMu.Unlock()
		return clockNow
	}
	setNow := func(next time.Time) {
		clockMu.Lock()
		clockNow = next
		clockMu.Unlock()
	}

	th := newStage13TestHarness(t, "s13k86", getNow)

	rev0 := uint32(0)
	th.mustSubmit("build.app.create", "build.app", "s13", map[string]any{"name": "s13", "title": "Stage 13 Stream"}, &rev0)

	th.mustSubmit("build.object.create", "build.object", "S13-SUBJECT", map[string]any{
		"project": "s13", "name": "subject", "title": "Stream Subject", "plural": "Stream Subjects", "display": "title",
		"fields": []map[string]any{
			{"name": "title", "title": "Title", "type": "text", "required": true, "search": true},
			{"name": "status", "title": "Status", "type": "text"},
		},
	}, nil)
	th.mustSubmit("build.object.publish", "build.object", "S13-SUBJECT", map[string]any{}, nil)

	th.mustSubmit("build.object.create", "build.object", "S13-BINDING", map[string]any{
		"project": "s13", "name": "binding", "title": "Stream Binding", "plural": "Stream Bindings", "display": "device",
		"fields": []map[string]any{
			{"name": "subject", "title": "Subject", "type": "reference", "ref": "s13.subject", "required": true},
			{"name": "device", "title": "Device", "type": "text", "required": true, "search": true, "read": []string{"builder"}},
			{"name": "validfrom", "title": "Valid from", "type": "datetime", "required": true},
			{"name": "validuntil", "title": "Valid until", "type": "datetime"},
		},
	}, nil)
	th.mustSubmit("build.object.publish", "build.object", "S13-BINDING", map[string]any{}, nil)

	th.mustSubmit("s13.subject.create", "s13.subject", "SUBJ-A", map[string]any{"title": "Unit Alpha", "status": "assigned"}, nil)
	th.mustSubmit("s13.subject.create", "s13.subject", "SUBJ-B", map[string]any{"title": "Unit Bravo", "status": "assigned"}, nil)

	th.mustSubmit("s13.binding.create", "s13.binding", "BIND-A1", map[string]any{
		"subject": "SUBJ-A", "device": "TAG-01", "validfrom": "2026-10-12T09:00:00Z",
	}, nil)

	th.mustSubmit("build.connection.create", "build.connection", "CONN-RING", map[string]any{
		"project": "s13", "name": "internalring", "title": "Internal Ring", "kind": "http", "address": "https://telemetry.platform.internal",
	}, nil)
	th.mustSubmit("build.connection.check", "build.connection", "CONN-RING", map[string]any{}, nil)
	th.drainDispatches(getNow())

	th.mustSubmit("build.observation.create", "build.observation", "OBS-STREAMPOSE", map[string]any{
		"project":    "s13",
		"name":       "streampose",
		"title":      "Live spatial stream",
		"connection": "CONN-RING",
		"object":     "s13.subject",
		"subjectBinding": map[string]any{
			"object":          map[string]any{"app": "build", "kind": "object", "name": "s13.binding"},
			"subjectField":    "subject",
			"deviceField":     "device",
			"validFromField":  "validfrom",
			"validUntilField": "validuntil",
		},
		"signal":                     "pose",
		"unit":                       "m",
		"path":                       "/internal/pose",
		"windowSeconds":              300,
		"expectedRetentionSeconds":   86400,
		"expectedGranularitySeconds": 5,
		"roles":                      []string{"*"},
		"intervals": map[string]any{
			"valueKind": "pose",
			"fence": map[string]any{
				"frame": "site-plan",
				"minX":  0.0,
				"minY":  0.0,
				"maxX":  10.0,
				"maxY":  10.0,
			},
			"when":            platform.Expr{Op: "=", Kind: "boolean", Args: []platform.Expr{{Kind: "boolean", Ref: "sample.inside"}, platform.ExprLiteralValue("boolean", true)}},
			"maxGapSeconds":   60,
			"latePolicy":      "correct",
			"latenessSeconds": 120,
			"maxIntervals":    32,
		},
	}, nil)
	th.mustSubmit("build.observation.publish", "build.observation", "OBS-STREAMPOSE", map[string]any{}, nil)

	viewerToken := th.accounts.Mint("user:restricted@stage13.test", getNow())
	th.mustSubmit("platform.member.add", "platform.member", "restricted-s13", map[string]any{"subject": "user:restricted@stage13.test", "name": "Restricted Viewer"}, nil)
	th.mustSubmit("platform.member.grant", "platform.member", "restricted-s13", map[string]any{"app": "build", "role": "viewer"}, nil)

	denyCode, denyRaw := th.callAs(viewerToken, http.MethodGet, "/v1/observations/stream?app=build&name=streampose&records=SUBJ-A", th.workspace, nil, nil)
	if denyCode != http.StatusForbidden {
		t.Fatalf("expected 403 when D5 withholds binding#device on SSE stream, got %d: %s", denyCode, denyRaw)
	}

	ingestOne := func(device, atISO string, x, y, accuracy float64) {
		t.Helper()
		code, raw := th.call(http.MethodPost, "/v1/observations/build/streampose/samples", map[string]any{
			"samples": []map[string]any{
				{
					"device":     device,
					"at":         atISO,
					"receivedAt": getNow().Format(time.RFC3339),
					"value":      map[string]any{"frame": "site-plan", "x": x, "y": y, "accuracy": accuracy},
				},
			},
		}, nil)
		if code != http.StatusOK {
			t.Fatalf("ingest sample failed (%d): %s", code, raw)
		}
	}

	ingestOne("TAG-01", "2026-10-12T10:00:10Z", 5.0, 5.0, 0.5)

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	req := httptest.NewRequest(http.MethodGet, "/v1/observations/stream?app=build&name=streampose&records=SUBJ-A,SUBJ-B", nil).WithContext(ctx)
	req.RemoteAddr = "127.0.0.1:54321"
	req.Header.Set("Authorization", "Bearer "+th.token)
	req.Header.Set(TenantHeader, th.workspace)

	rw, pr := newSSEPipeResponseWriter()
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer rw.pw.Close()
		th.handler.ServeHTTP(rw, req)
	}()

	select {
	case status := <-rw.started:
		if status != http.StatusOK {
			t.Fatalf("expected SSE stream status 200, got %d", status)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for SSE stream start")
	}

	type sseFrame struct {
		Event string
		Frame dataowner.ObservationStreamFrame
	}
	frames := make(chan sseFrame, 32)
	go func() {
		scanner := bufio.NewScanner(pr)
		var curEvent string
		var dataLines []string
		for scanner.Scan() {
			line := scanner.Text()
			if line == "" {
				if curEvent != "" && len(dataLines) > 0 {
					var f dataowner.ObservationStreamFrame
					if json.Unmarshal([]byte(strings.Join(dataLines, "\n")), &f) == nil {
						frames <- sseFrame{Event: curEvent, Frame: f}
					}
				}
				curEvent = ""
				dataLines = nil
				continue
			}
			if after, ok := strings.CutPrefix(line, "event:"); ok {
				curEvent = strings.TrimSpace(after)
			} else if after, ok := strings.CutPrefix(line, "data:"); ok {
				dataLines = append(dataLines, strings.TrimSpace(after))
			}
		}
	}()

	nextFrame := func(wait time.Duration) sseFrame {
		t.Helper()
		select {
		case f := <-frames:
			return f
		case <-time.After(wait):
			t.Fatalf("timed out waiting for SSE frame after %s", wait)
			return sseFrame{}
		}
	}

	snap1 := nextFrame(3 * time.Second)
	snap2 := nextFrame(3 * time.Second)
	snaps := map[string]dataowner.ObservationStreamFrame{snap1.Frame.Record: snap1.Frame, snap2.Frame.Record: snap2.Frame}
	if snap1.Event != "snapshot" || snap2.Event != "snapshot" {
		t.Fatalf("expected two initial snapshot events, got %s and %s", snap1.Event, snap2.Event)
	}
	if snaps["SUBJ-A"].Status != "ok" || snaps["SUBJ-A"].Containment != "inside" || snaps["SUBJ-A"].Sample == nil {
		t.Fatalf("expected SUBJ-A initial snapshot ok/inside with latest sample, got %+v", snaps["SUBJ-A"])
	}
	if snaps["SUBJ-B"].Status != "unbound" {
		t.Fatalf("expected unbound SUBJ-B initial snapshot status=unbound, got %+v", snaps["SUBJ-B"])
	}

	setNow(time.Date(2026, 10, 12, 10, 0, 35, 0, time.UTC))
	ingestOne("TAG-01", "2026-10-12T10:00:30Z", 9.7, 5.0, 0.9)
	edgeLive := nextFrame(3 * time.Second)
	if edgeLive.Event != "sample" || edgeLive.Frame.Record != "SUBJ-A" || edgeLive.Frame.Status != "uncertain" || edgeLive.Frame.Containment != "uncertain" {
		t.Fatalf("expected boundary-straddling live sample on SUBJ-A to emit uncertain, got %+v", edgeLive)
	}

	setNow(time.Date(2026, 10, 12, 10, 1, 0, 0, time.UTC))
	th.mustSubmit("s13.binding.edit", "s13.binding", "BIND-A1", map[string]any{"validuntil": "2026-10-12T10:01:00Z"}, nil)
	th.mustSubmit("s13.binding.create", "s13.binding", "BIND-B1", map[string]any{
		"subject": "SUBJ-B", "device": "TAG-01", "validfrom": "2026-10-12T10:01:00Z",
	}, nil)
	th.mustSubmit("s13.subject.edit", "s13.subject", "SUBJ-A", map[string]any{"status": "cancelled"}, nil)

	setNow(time.Date(2026, 10, 12, 10, 1, 10, 0, time.UTC))
	ingestOne("TAG-01", "2026-10-12T10:01:05Z", 3.0, 4.0, 0.4)
	reboundLive := nextFrame(3 * time.Second)
	if reboundLive.Event != "sample" || reboundLive.Frame.Record != "SUBJ-B" || reboundLive.Frame.Status != "ok" || reboundLive.Frame.Containment != "inside" {
		t.Fatalf("after 10:01:00 rebind, TAG-01 live sample MUST route strictly to SUBJ-B (never SUBJ-A), got %+v", reboundLive)
	}

	setNow(time.Date(2026, 10, 12, 10, 2, 45, 0, time.UTC))
	var sawGapA, sawGapB bool
	deadline := time.After(3 * time.Second)
	for !sawGapA || !sawGapB {
		select {
		case f := <-frames:
			if f.Event == "gap" && f.Frame.Status == "gap" {
				if f.Frame.Record == "SUBJ-A" {
					sawGapA = true
				}
				if f.Frame.Record == "SUBJ-B" {
					sawGapB = true
				}
			}
		case <-deadline:
			t.Fatalf("expected automatic gap transitions past MaxGapSeconds (sawGapA=%v sawGapB=%v)", sawGapA, sawGapB)
		}
	}

	cancel()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("SSE handler did not exit promptly on context cancel")
	}
}

func TestStage13EmptyHostFourAdversarialGroupsEndToEnd(t *testing.T) {
	clockNow := time.Date(2026, 10, 12, 14, 0, 0, 0, time.UTC)
	th := newStage13TestHarness(t, "stage13e2e", func() time.Time { return clockNow })

	rev0 := uint32(0)
	th.mustSubmit("build.app.create", "build.app", "s13", map[string]any{"name": "s13", "title": "Spatial Twin"}, &rev0)

	th.mustSubmit("build.object.create", "build.object", "S13-ZONE", map[string]any{
		"project": "s13", "name": "zone", "title": "Zone", "plural": "Zones", "display": "title",
		"fields": []map[string]any{
			{"name": "title", "title": "Title", "type": "text", "required": true, "search": true},
			{"name": "frame", "title": "Frame", "type": "text", "required": true},
			{"name": "minx", "title": "Min X", "type": "decimal", "required": true},
			{"name": "miny", "title": "Min Y", "type": "decimal", "required": true},
			{"name": "maxx", "title": "Max X", "type": "decimal", "required": true},
			{"name": "maxy", "title": "Max Y", "type": "decimal", "required": true},
		},
	}, nil)
	th.mustSubmit("build.object.publish", "build.object", "S13-ZONE", map[string]any{}, nil)
	th.mustSubmit("s13.zone.create", "s13.zone", "Z-01", map[string]any{"title": "Zone Alpha", "frame": "floor-1", "minx": 0, "miny": 0, "maxx": 10, "maxy": 10}, nil)
	th.mustSubmit("s13.zone.create", "s13.zone", "Z-02", map[string]any{"title": "Zone Bravo", "frame": "floor-1", "minx": 14, "miny": 0, "maxx": 24, "maxy": 10}, nil)

	th.mustSubmit("build.object.create", "build.object", "S13-VISIT", map[string]any{
		"project": "s13", "name": "visit", "title": "Spatial Assignment", "plural": "Spatial Assignments", "display": "title",
		"view": map[string]any{"version": 1, "layout": "plan", "plan": map[string]any{"zoneField": "zone", "frame": "floor-1"}},
		"states": []map[string]any{
			{"name": "scheduled", "title": "Scheduled", "tone": "info"},
			{"name": "assigned", "title": "Assigned", "tone": "warning"},
			{"name": "arrived", "title": "Arrived", "tone": "success"},
			{"name": "cancelled", "title": "Cancelled", "tone": "neutral"},
		},
		"fields": []map[string]any{
			{"name": "title", "title": "Title", "type": "text", "required": true, "search": true},
			{"name": "zone", "title": "Zone", "type": "reference", "ref": "s13.zone"},
			{"name": "activezone", "title": "Active zone lock", "type": "reference", "ref": "s13.zone"},
			{"name": "reason", "title": "Verification reason", "type": "text"},
		},
		"constraints": []platform.Constraint{{Name: "active_zone_exclusive", Kind: "unique", Fields: []string{"activezone"}, Message: "Zone already holds an active assignment"}},
	}, nil)

	th.mustSubmit("build.actiontype.create", "build.actiontype", "S13-ACT-ASSIGN", map[string]any{
		"project": "s13", "name": "s13.visit.assignzone", "object": "s13.visit",
		"definition": map[string]any{
			"name": "assignzone", "title": "Assign zone", "from": []string{"scheduled"},
			"inputs": []map[string]any{{"name": "zone", "title": "Zone", "type": "reference", "ref": "s13.zone", "required": true}},
			"transaction": map[string]any{
				"subject": "s13.visit",
				"steps": []map[string]any{{
					"name": "lock", "kind": "update", "target": map[string]any{"type": "s13.visit", "id": "$subject"},
					"changes": []map[string]any{{"field": "state", "from": "=assigned"}, {"field": "zone", "from": "zone"}, {"field": "activezone", "from": "zone"}},
				}},
			},
		},
	}, nil)
	th.mustSubmit("build.actiontype.publish", "build.actiontype", "S13-ACT-ASSIGN", map[string]any{}, nil)

	th.mustSubmit("build.actiontype.create", "build.actiontype", "S13-ACT-AUTO", map[string]any{
		"project": "s13", "name": "s13.visit.autoarrive", "object": "s13.visit",
		"definition": map[string]any{
			"name": "autoarrive", "title": "Confirm arrival automatically", "from": []string{"assigned"},
			"transaction": map[string]any{
				"subject": "s13.visit",
				"steps": []map[string]any{{
					"name": "confirm", "kind": "update", "target": map[string]any{"type": "s13.visit", "id": "$subject"},
					"changes": []map[string]any{{"field": "state", "from": "=arrived"}},
				}},
			},
		},
	}, nil)
	th.mustSubmit("build.actiontype.publish", "build.actiontype", "S13-ACT-AUTO", map[string]any{}, nil)

	th.mustSubmit("build.actiontype.create", "build.actiontype", "S13-ACT-MANUAL", map[string]any{
		"project": "s13", "name": "s13.visit.manualverify", "object": "s13.visit",
		"definition": map[string]any{
			"name": "manualverify", "title": "Manual verify arrival", "from": []string{"assigned"},
			"inputs": []map[string]any{{"name": "reason", "title": "Verification reason", "type": "text", "required": true}},
			"transaction": map[string]any{
				"subject": "s13.visit",
				"steps": []map[string]any{{
					"name": "verify", "kind": "update", "target": map[string]any{"type": "s13.visit", "id": "$subject"},
					"changes": []map[string]any{{"field": "state", "from": "=arrived"}, {"field": "reason", "from": "reason"}},
				}},
			},
		},
	}, nil)
	th.mustSubmit("build.actiontype.publish", "build.actiontype", "S13-ACT-MANUAL", map[string]any{}, nil)

	th.mustSubmit("build.actiontype.create", "build.actiontype", "S13-ACT-CANCEL", map[string]any{
		"project": "s13", "name": "s13.visit.cancelvisit", "object": "s13.visit",
		"definition": map[string]any{
			"name": "cancelvisit", "title": "Cancel assignment", "from": []string{"scheduled", "assigned"},
			"transaction": map[string]any{
				"subject": "s13.visit",
				"steps": []map[string]any{{
					"name": "cancel", "kind": "update", "target": map[string]any{"type": "s13.visit", "id": "$subject"},
					"changes": []map[string]any{{"field": "state", "from": "=cancelled"}, {"field": "activezone", "from": "="}},
				}},
			},
		},
	}, nil)
	th.mustSubmit("build.actiontype.publish", "build.actiontype", "S13-ACT-CANCEL", map[string]any{}, nil)
	th.mustSubmit("build.object.edit", "build.object", "S13-VISIT", map[string]any{
		"actionTypes": []map[string]any{
			{"ref": map[string]any{"app": "build", "kind": "action", "name": "s13.visit.assignzone"}},
			{"ref": map[string]any{"app": "build", "kind": "action", "name": "s13.visit.autoarrive"}},
			{"ref": map[string]any{"app": "build", "kind": "action", "name": "s13.visit.manualverify"}},
			{"ref": map[string]any{"app": "build", "kind": "action", "name": "s13.visit.cancelvisit"}},
		},
	}, nil)
	th.mustSubmit("build.object.publish", "build.object", "S13-VISIT", map[string]any{}, nil)

	th.mustSubmit("build.object.create", "build.object", "S13-BINDING", map[string]any{
		"project": "s13", "name": "binding", "title": "Device Binding", "plural": "Device Bindings", "display": "device",
		"fields": []map[string]any{
			{"name": "subject", "title": "Subject", "type": "reference", "ref": "s13.visit", "required": true},
			{"name": "device", "title": "Device", "type": "text", "required": true, "search": true},
			{"name": "validfrom", "title": "Valid from", "type": "datetime", "required": true},
			{"name": "validuntil", "title": "Valid until", "type": "datetime"},
		},
	}, nil)
	th.mustSubmit("build.object.publish", "build.object", "S13-BINDING", map[string]any{}, nil)

	th.mustSubmit("build.connection.create", "build.connection", "CONN-RING", map[string]any{
		"project": "s13", "name": "internalring", "title": "Internal Ring", "kind": "http", "address": "https://telemetry.platform.internal",
	}, nil)
	th.mustSubmit("build.connection.check", "build.connection", "CONN-RING", map[string]any{}, nil)
	th.drainDispatches(clockNow)

	th.mustSubmit("build.observation.create", "build.observation", "OBS-ZONEPOSE", map[string]any{
		"project": "s13", "name": "zonepose", "title": "Zone pose containment", "connection": "CONN-RING", "object": "s13.visit",
		"subjectBinding": map[string]any{
			"object":       map[string]any{"app": "build", "kind": "object", "name": "s13.binding"},
			"subjectField": "subject", "deviceField": "device", "validFromField": "validfrom", "validUntilField": "validuntil",
		},
		"signal": "pose", "unit": "m", "path": "/internal/pose", "windowSeconds": 60, "expectedRetentionSeconds": 86400, "expectedGranularitySeconds": 5, "roles": []string{"*"},
		"intervals": map[string]any{
			"valueKind":     "pose",
			"fence":         map[string]any{"frame": "floor-1", "minX": 0.0, "minY": 0.0, "maxX": 10.0, "maxY": 10.0},
			"when":          platform.Expr{Op: "=", Kind: "boolean", Args: []platform.Expr{{Kind: "boolean", Ref: "sample.inside"}, platform.ExprLiteralValue("boolean", true)}},
			"maxGapSeconds": 35, "latePolicy": "correct", "latenessSeconds": 60, "maxIntervals": 32,
		},
		"decision": map[string]any{
			"mode":   "intervals",
			"when":   platform.Expr{Op: ">", Kind: "boolean", Args: []platform.Expr{{Kind: "integer", Ref: "intervals.count"}, platform.ExprLiteralValue("integer", 0)}},
			"action": map[string]any{"app": "build", "kind": "action", "name": "s13.visit.autoarrive"},
			"inputs": map[string]any{},
		},
	}, nil)
	th.mustSubmit("build.observation.publish", "build.observation", "OBS-ZONEPOSE", map[string]any{}, nil)

	th.mustSubmit("s13.visit.create", "s13.visit", "VIS-1", map[string]any{"title": "Subject Alpha"}, nil)
	th.mustSubmit("s13.visit.create", "s13.visit", "VIS-2", map[string]any{"title": "Subject Bravo"}, nil)

	var wg sync.WaitGroup
	codes := make([]int, 2)
	for idx, id := range []string{"VIS-1", "VIS-2"} {
		wg.Add(1)
		go func(i int, target string) {
			defer wg.Done()
			code, _ := th.submitAs(th.token, "s13.visit.assignzone", "s13.visit", target, map[string]any{"zone": "Z-01"}, nil)
			codes[i] = code
		}(idx, id)
	}
	wg.Wait()
	winner, loser := "VIS-1", "VIS-2"
	if codes[1] == http.StatusOK && codes[0] != http.StatusOK {
		winner, loser = "VIS-2", "VIS-1"
	} else if !(codes[0] == http.StatusOK && codes[1] != http.StatusOK) {
		t.Fatalf("Group 1 concurrent zone contention must accept 1 and refuse 1, got codes=%v", codes)
	}

	th.mustSubmit("s13.binding.create", "s13.binding", "BIND-WIN", map[string]any{
		"subject": winner, "device": "TAG-01", "validfrom": "2026-10-12T13:55:00Z",
	}, nil)
	noShowEvalCode, _ := th.call(http.MethodPost, "/v1/observations/build/zonepose/evaluate", map[string]any{
		"record": winner, "until": "2026-10-12T13:58:00Z", "key": "noshow-1",
	}, nil)
	if noShowEvalCode != http.StatusConflict {
		t.Fatalf("Group 2 assigned no-show with zero telemetry must block auto-confirm (409), got %d", noShowEvalCode)
	}

	code, raw := th.call(http.MethodPost, "/v1/observations/build/zonepose/samples", map[string]any{
		"samples": []map[string]any{{
			"device": "TAG-01", "at": "2026-10-12T13:59:30Z", "receivedAt": "2026-10-12T13:59:31Z",
			"value": map[string]any{"frame": "floor-1", "x": 9.6, "y": 5.0, "accuracy": 1.0},
		}},
	}, nil)
	if code != http.StatusOK {
		t.Fatalf("ingest straddling pose failed (%d): %s", code, raw)
	}
	edgeEvalCode, _ := th.call(http.MethodPost, "/v1/observations/build/zonepose/evaluate", map[string]any{
		"record": winner, "until": "2026-10-12T14:00:00Z", "key": "edge-1",
	}, nil)
	if edgeEvalCode != http.StatusConflict {
		t.Fatalf("Group 3 boundary-straddling pose must block auto-confirm (409), got %d", edgeEvalCode)
	}
	emptyReasonCode, _ := th.submitAs(th.token, "s13.visit.manualverify", "s13.visit", winner, map[string]any{}, nil)
	if emptyReasonCode == http.StatusOK {
		t.Fatal("Group 3 manualverify without required reason must be rejected")
	}
	th.mustSubmit("s13.visit.manualverify", "s13.visit", winner, map[string]any{"reason": "Line-of-sight confirmation at Z-01"}, nil)

	th.mustSubmit("s13.visit.assignzone", "s13.visit", loser, map[string]any{"zone": "Z-02"}, nil)
	th.mustSubmit("s13.binding.create", "s13.binding", "BIND-CANCEL", map[string]any{
		"subject": loser, "device": "TAG-02", "validfrom": "2026-10-12T13:58:00Z", "validuntil": "2026-10-12T13:59:40Z",
	}, nil)
	th.mustSubmit("s13.visit.cancelvisit", "s13.visit", loser, map[string]any{}, nil)
	th.mustSubmit("s13.visit.create", "s13.visit", "VIS-NEXT", map[string]any{"title": "Subject Charlie"}, nil)
	th.mustSubmit("s13.visit.assignzone", "s13.visit", "VIS-NEXT", map[string]any{"zone": "Z-02"}, nil)
	th.mustSubmit("s13.binding.create", "s13.binding", "BIND-NEXT", map[string]any{
		"subject": "VIS-NEXT", "device": "TAG-02", "validfrom": "2026-10-12T13:59:40Z",
	}, nil)

	code, raw = th.call(http.MethodPost, "/v1/observations/build/zonepose/samples", map[string]any{
		"samples": []map[string]any{
			{"device": "TAG-02", "at": "2026-10-12T13:59:00Z", "receivedAt": "2026-10-12T14:00:05Z", "value": map[string]any{"frame": "floor-1", "x": 5.0, "y": 5.0, "accuracy": 0.4}},
			{"device": "TAG-02", "at": "2026-10-12T13:59:50Z", "receivedAt": "2026-10-12T14:00:05Z", "value": map[string]any{"frame": "floor-1", "x": 5.1, "y": 5.0, "accuracy": 0.4}},
		},
	}, nil)
	if code != http.StatusOK {
		t.Fatalf("ingest Group 4 packets failed (%d): %s", code, raw)
	}
	cancelEvalCode, cancelEvalRaw := th.call(http.MethodPost, "/v1/observations/build/zonepose/evaluate", map[string]any{
		"record": loser, "until": "2026-10-12T14:00:00Z", "key": "cancel-resurrect-check",
	}, nil)
	if cancelEvalCode == http.StatusOK && strings.Contains(string(cancelEvalRaw), "\"receipt\":{") {
		t.Fatalf("Group 4 cancelled visit must NEVER resurrect into arrived on late packet: %s", cancelEvalRaw)
	}
	_, recLoser := th.call(http.MethodGet, "/v1/records/s13.visit/"+loser, nil, nil)
	if !strings.Contains(string(recLoser), "\"state\":\"cancelled\"") {
		t.Fatalf("expected cancelled visit to remain cancelled, got %s", recLoser)
	}
}
