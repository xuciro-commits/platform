package host

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	runtimeprotocol "platformserver/kernel/protocol"
	"platformserver/platform"
	"platformserver/services/actions"
	"platformserver/services/ai/conversation"
	automation "platformserver/services/automate/runtime"
	fileowner "platformserver/services/data/blobs"
	"platformserver/services/resources/files"
	controlowner "platformserver/services/security/control"
	"platformserver/services/security/idp"
	enterprise "platformserver/services/security/organization"
	"platformserver/services/work"
)

func TestStage12EmptyHostEndToEndHTTPFlow(t *testing.T) {
	const workspace = "stage12"
	const project = "s12"
	t.Cleanup(func() { conversation.EvictInMemoryCache(workspace) })

	workDir := t.TempDir()
	tenantsPath := filepath.Join(workDir, "tenants.json")
	if err := os.WriteFile(tenantsPath, []byte("[]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	key, err := idp.NewKey()
	if err != nil {
		t.Fatal(err)
	}
	signer, err := idp.NewLocal(key)
	if err != nil {
		t.Fatal(err)
	}
	accounts := idp.NewAccounts(signer, idp.AccountOptions{
		Path:     filepath.Join(workDir, "idp-accounts.json"),
		TokenTTL: 12 * time.Hour,
	})
	filesURI := "file://" + filepath.Join(workDir, "files")
	blobStore, err := fileowner.NewFiles(t.Context(), filesURI)
	if err != nil {
		t.Fatal(err)
	}

	deploy := &Deployment{}
	deploy.TenantsFile = tenantsPath
	deploy.Files = filesURI
	deploy.Rebuild = func(id string) (*Tenant, error) {
		seats := deploy.SeatsFor(id)
		svc := []platform.Service{
			enterprise.New(id, actions.NewAuthority, platform.OrgSeed{Memberships: controlowner.Memberships(seats)}),
			work.New(id, actions.NewAuthority),
			files.New(id, actions.NewAuthority),
			automation.New(id, actions.NewAuthority, PublicationResolver()),
		}
		tn := newInvariantTenantSetup(t, id, svc, seats...).Tenant
		tn.Files = blobStore
		return tn, nil
	}
	_ = deploy.Tenants(runtimeprotocol.TenantSpec{})
	h, err := newOnboardingTestHost(t, deploy, accounts, runtimeprotocol.MailChannel{})
	if err != nil {
		t.Fatal(err)
	}
	handler := h.Handler()
	token := accounts.Mint("user:founder@stage12.test", time.Now().UTC())

	callHTTP := func(method, path, tenantHdr string, body any, extra map[string]string) (int, []byte) {
		t.Helper()
		var raw []byte
		if body != nil {
			raw, _ = json.Marshal(body)
		}
		req := httptest.NewRequest(method, path, bytes.NewReader(raw))
		req.RemoteAddr = "127.0.0.1:54321"
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		if tenantHdr != "" {
			req.Header.Set(TenantHeader, tenantHdr)
		}
		for k, v := range extra {
			req.Header.Set(k, v)
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec.Code, rec.Body.Bytes()
	}

	code, raw := callHTTP(http.MethodPost, "/v1/onboarding/workspaces", "", runtimeprotocol.CreateWorkspaceRequest{
		IdempotencyKey: "ws-stage12",
		ID:             workspace,
		Name:           "星河智造",
		Language:       "en",
		Timezone:       "UTC",
	}, nil)
	if code != http.StatusCreated && code != http.StatusOK {
		t.Fatalf("createBlankWorkspace failed: %d %s", code, raw)
	}

	code, meRaw := callHTTP(http.MethodGet, "/v1/me", workspace, nil, nil)
	if code != http.StatusOK {
		t.Fatalf("GET /v1/me: %d %s", code, meRaw)
	}
	var actor struct {
		TenantID    string `json:"tenantId"`
		PrincipalID string `json:"principalId"`
	}
	_ = json.Unmarshal(meRaw, &actor)

	seq := 0
	e2eSubmit := func(schema, targetType, targetID string, payload map[string]any, rev *uint32) (int, []byte) {
		t.Helper()
		seq++
		_, catRaw := callHTTP(http.MethodGet, "/v1/actions", workspace, nil, nil)
		_, idRaw := callHTTP(http.MethodGet, "/v1/me", workspace, nil, nil)
		_, declRaw := callHTTP(http.MethodGet, "/v1/declarations", workspace, nil, nil)

		var catalog []struct {
			Schema        string `json:"schema"`
			SchemaVersion struct {
				Family  int32  `json:"family"`
				Version string `json:"version"`
			} `json:"schemaVersion"`
		}
		_ = json.Unmarshal(catRaw, &catalog)
		var found *struct {
			Schema        string `json:"schema"`
			SchemaVersion struct {
				Family  int32  `json:"family"`
				Version string `json:"version"`
			} `json:"schemaVersion"`
		}
		for i := range catalog {
			if catalog[i].Schema == schema {
				found = &catalog[i]
				break
			}
		}
		if found == nil {
			t.Fatalf("missing action %s", schema)
		}

		var ident struct {
			TenantID    string `json:"tenantId"`
			PrincipalID string `json:"principalId"`
		}
		_ = json.Unmarshal(idRaw, &ident)

		var decls []struct {
			DataClass   string `json:"dataClass"`
			AuthorityID string `json:"authorityId"`
		}
		_ = json.Unmarshal(declRaw, &decls)
		authority := "build"
		for _, d := range decls {
			if d.DataClass == targetType && d.AuthorityID != "" {
				authority = d.AuthorityID
				break
			}
		}

		pRaw, _ := json.Marshal(payload)
		body := map[string]any{
			"tenantId":       ident.TenantID,
			"principalId":    ident.PrincipalID,
			"authority":      authority,
			"target":         map[string]any{"type": targetType, "id": targetID},
			"schema":         map[string]any{"name": schema, "version": found.SchemaVersion.Family},
			"idempotencyKey": fmt.Sprintf("idem-%s-%s-%d", schema, targetID, seq),
			"payload":        base64.StdEncoding.EncodeToString(pRaw),
		}
		if rev != nil {
			body["expectedRevision"] = *rev
		}
		return callHTTP(http.MethodPost, "/v1/submissions", workspace, body, map[string]string{
			"Platform-Schema-Version": found.SchemaVersion.Version,
		})
	}
	mustSubmit := func(schema, targetType, targetID string, payload map[string]any, rev *uint32) {
		t.Helper()
		c, b := e2eSubmit(schema, targetType, targetID, payload, rev)
		if c != http.StatusOK {
			t.Fatalf("submit %s(%s) failed (%d): %s", schema, targetID, c, b)
		}
	}
	rev0 := uint32(0)

	mustSubmit("platform.member.grant", "platform.member", actor.PrincipalID, map[string]any{"app": "build", "role": "builder"}, nil)
	mustSubmit("platform.protocol.bind", "platform.protocol", "document.render/1", map[string]any{"provider": "files"}, nil)
	mustSubmit("build.app.create", "build.app", project, map[string]any{"name": project, "title": "Stage 12 Manufacturing"}, &rev0)

	unitType := project + ".unit"
	quoteType := project + ".quote"
	voucherType := project + ".voucher"
	movType := project + ".movement"
	woType := project + ".workorder"
	resType := project + ".reservation"

	mustSubmit("build.object.create", "build.object", "S12-UNIT", map[string]any{
		"project": project, "name": "unit", "title": "Unit", "plural": "Units", "display": "title",
		"fields": []map[string]any{
			{"name": "title", "title": "Title", "type": "text", "required": true, "search": true},
			{"name": "dimension", "title": "Dimension", "type": "text", "required": true},
			{"name": "baseunit", "title": "Base unit", "type": "text", "required": true},
			{"name": "factornum", "title": "Factor numerator", "type": "text", "required": true},
			{"name": "factorden", "title": "Factor denominator", "type": "text", "required": true},
		},
	}, nil)
	mustSubmit("build.object.publish", "build.object", "S12-UNIT", map[string]any{}, nil)

	for _, row := range [][4]string{
		{"kg", "Kilogram", "1", "1"},
		{"box", "Box (10kg)", "10", "1"},
		{"bag", "Bag (2.5kg)", "5", "2"},
		{"g", "Gram", "1", "1000"},
	} {
		mustSubmit(unitType+".create", unitType, row[0], map[string]any{
			"title": row[1], "dimension": "mass", "baseunit": "kg", "factornum": row[2], "factorden": row[3],
		}, nil)
	}

	mustSubmit("build.object.create", "build.object", "S12-QUOTE", map[string]any{
		"project": project, "name": "quote", "title": "Quotation", "plural": "Quotations", "display": "title",
		"view": map[string]any{
			"version": 1,
			"print": map[string]any{
				"title":  "星河特种合金型材正式报价单",
				"fields": []string{"title", "customer", "quantity", "total"},
			},
		},
		"fields": []map[string]any{
			{"name": "title", "title": "Title", "type": "text", "required": true, "search": true},
			{"name": "customer", "title": "Customer", "type": "text", "required": true, "search": true},
			{"name": "quantity", "title": "Quantity", "type": "quantity", "dimension": "mass", "unitRef": unitType, "required": true},
			{"name": "total", "title": "Total", "type": "money", "required": true},
		},
	}, nil)
	mustSubmit("build.object.publish", "build.object", "S12-QUOTE", map[string]any{}, nil)
	mustSubmit(quoteType+".create", quoteType, "Q-1001", map[string]any{
		"title":    "星河特种合金型材正式报价单",
		"customer": "云帆装备",
		"quantity": map[string]any{"amount": "5", "unit": "box"},
		"total":    map[string]any{"amount": 50000, "currency": "CNY"},
	}, nil)

	reqStart := httptest.NewRequest(http.MethodPost, "/v1/webchat/sessions", bytes.NewReader(platform.Raw(map[string]any{
		"tenant":         workspace,
		"visitorName":    "林宁",
		"organization":   "云帆装备",
		"initialMessage": "请发送星河特种合金型材正式报价单 PDF",
	})))
	reqStart.Header.Set("Content-Type", "application/json")
	recStart := httptest.NewRecorder()
	handler.ServeHTTP(recStart, reqStart)
	if recStart.Code != http.StatusOK {
		t.Fatalf("webchat start: %d %s", recStart.Code, recStart.Body.String())
	}
	var wcStart struct {
		SessionID    string `json:"sessionId"`
		VisitorToken string `json:"visitorToken"`
	}
	_ = json.Unmarshal(recStart.Body.Bytes(), &wcStart)

	reqHandoff := httptest.NewRequest(http.MethodPost, "/v1/webchat/sessions/"+wcStart.SessionID+"/messages?tenant="+workspace, bytes.NewReader([]byte(`{"requestHuman":true}`)))
	reqHandoff.Header.Set("Content-Type", "application/json")
	reqHandoff.Header.Set("X-Webchat-Token", wcStart.VisitorToken)
	recHandoff := httptest.NewRecorder()
	handler.ServeHTTP(recHandoff, reqHandoff)
	if recHandoff.Code != http.StatusOK {
		t.Fatalf("webchat handoff: %d %s", recHandoff.Code, recHandoff.Body.String())
	}

	code, opsRaw := callHTTP(http.MethodGet, "/v1/ai/conversation-operations?window=7d", workspace, nil, nil)
	if code != http.StatusOK {
		t.Fatalf("operations read: %d %s", code, opsRaw)
	}
	var opsView struct {
		AttentionQueue []struct {
			ChannelID string `json:"channelId"`
		} `json:"attentionQueue"`
	}
	_ = json.Unmarshal(opsRaw, &opsView)
	if len(opsView.AttentionQueue) == 0 || opsView.AttentionQueue[0].ChannelID == "" {
		t.Fatalf("empty attention queue: %s", opsRaw)
	}

	code, renderRaw := callHTTP(http.MethodPost, "/v1/protocols/document.render/1/render/PDF-S12-Q1001", workspace, map[string]any{
		"target":  quoteType + "/Q-1001",
		"title":   "星河特种合金型材正式报价单",
		"channel": opsView.AttentionQueue[0].ChannelID,
		"body":    "请查收正式盖章版 PDF 报价单。",
	}, map[string]string{"Idempotency-Key": "stage12-quote-pdf-1"})
	if code != http.StatusOK {
		t.Fatalf("document.render/1 failed: %d %s", code, renderRaw)
	}

	wcPollReq := httptest.NewRequest(http.MethodGet, "/v1/webchat/sessions/"+wcStart.SessionID+"?tenant="+workspace, nil)
	wcPollReq.Header.Set("X-Webchat-Token", wcStart.VisitorToken)
	wcPollRec := httptest.NewRecorder()
	handler.ServeHTTP(wcPollRec, wcPollReq)
	if !bytes.Contains(wcPollRec.Body.Bytes(), []byte("application/pdf")) {
		t.Fatalf("visitor webchat transcript missing PDF attachment: %s", wcPollRec.Body.String())
	}

	mustSubmit("build.object.create", "build.object", "S12-VOUCHER", map[string]any{
		"project": project, "name": "voucher", "title": "Posting voucher", "plural": "Posting vouchers", "display": "title",
		"states": []map[string]any{
			{"name": "draft", "title": "Draft", "tone": "info"},
			{"name": "posted", "title": "Posted", "tone": "success"},
			{"name": "voided", "title": "Voided", "tone": "danger"},
		},
		"fields": []map[string]any{
			{"name": "title", "title": "Title", "type": "text", "required": true},
			{"name": "item", "title": "Item", "type": "text", "required": true},
		},
		"actionTypes": []map[string]any{{"ref": map[string]any{"app": "build", "kind": "action", "name": voucherType + ".postinbound"}}},
	}, nil)

	mustSubmit("build.object.create", "build.object", "S12-MOVEMENT", map[string]any{
		"project": project, "name": "movement", "title": "Dual-unit ledger movement", "plural": "Dual-unit ledger movements",
		"ledger": true, "closedBefore": "2026-10-01",
		"fields": []map[string]any{
			{"name": "voucher", "title": "Voucher", "type": "reference", "ref": voucherType, "required": true},
			{"name": "node", "title": "Account or warehouse", "type": "text", "required": true},
			{"name": "item", "title": "Item", "type": "text", "required": true},
			{"name": "qty", "title": "Quantity", "type": "quantity", "dimension": "mass", "unitRef": unitType, "required": true},
			{"name": "amt", "title": "Amount", "type": "money", "required": true},
		},
		"balances": []map[string]any{{
			"name": "pool", "title": "Pool balance", "keys": []string{"node", "item"}, "measures": []string{"qty", "amt"},
		}},
	}, nil)
	mustSubmit("build.object.publish", "build.object", "S12-MOVEMENT", map[string]any{}, nil)

	mustSubmit("build.actiontype.create", "build.actiontype", "S12-ACT-POST", map[string]any{
		"project": project, "name": voucherType + ".postinbound", "object": voucherType,
		"definition": map[string]any{
			"name": "postinbound", "title": "Post conserved inbound", "from": []string{"draft"},
			"inputs": []map[string]any{
				{"name": "on", "title": "Posting date", "type": "date", "required": true},
				{"name": "clearqty", "title": "Clearing quantity", "type": "quantity", "dimension": "mass", "unitRef": unitType, "required": true},
				{"name": "whqty", "title": "Warehouse quantity", "type": "quantity", "dimension": "mass", "unitRef": unitType, "required": true},
				{"name": "amt", "title": "Amount", "type": "money", "required": true},
			},
			"transaction": map[string]any{
				"subject": voucherType,
				"steps": []map[string]any{
					{
						"name": "doubleentry", "kind": "post", "target": map[string]any{"type": movType},
						"post": map[string]any{
							"on":       map[string]any{"op": "", "kind": "date", "ref": "input.on"},
							"conserve": []string{"qty", "amt"},
							"legs": []map[string]any{
								{
									"name": "clearing", "direction": "credit",
									"changes": []map[string]any{
										{"field": "voucher", "from": "$subject"},
										{"field": "node", "from": "=GR-IR-CLEARING"},
										{"field": "item", "expr": map[string]any{"op": "", "kind": "text", "ref": "item"}},
										{"field": "qty", "from": "clearqty"},
										{"field": "amt", "from": "amt"},
									},
								},
								{
									"name": "warehouse", "direction": "debit",
									"changes": []map[string]any{
										{"field": "voucher", "from": "$subject"},
										{"field": "node", "from": "=WH-ALLOY"},
										{"field": "item", "expr": map[string]any{"op": "", "kind": "text", "ref": "item"}},
										{"field": "qty", "from": "whqty"},
										{"field": "amt", "from": "amt"},
									},
								},
							},
						},
					},
					{
						"name": "markposted", "kind": "update", "target": map[string]any{"type": voucherType, "id": "$subject"},
						"changes": []map[string]any{{"field": "state", "from": "=posted"}},
					},
				},
			},
		},
	}, nil)
	mustSubmit("build.actiontype.publish", "build.actiontype", "S12-ACT-POST", map[string]any{}, nil)
	mustSubmit("build.object.publish", "build.object", "S12-VOUCHER", map[string]any{}, nil)

	mustSubmit(voucherType+".create", voucherType, "V-101", map[string]any{"title": "Alloy Ingot Receipt #101", "item": "ALLOY-7075"}, nil)
	unbalCode, unbalRaw := e2eSubmit(voucherType+".postinbound", voucherType, "V-101", map[string]any{
		"on":       "2026-10-08",
		"clearqty": map[string]any{"amount": "50000", "unit": "g"},
		"whqty":    map[string]any{"amount": "4", "unit": "box"},
		"amt":      map[string]any{"amount": 50000, "currency": "CNY"},
	}, nil)
	if unbalCode == http.StatusOK {
		t.Fatalf("expected unbalanced refusal, got 200: %s", unbalRaw)
	}
	mustSubmit(voucherType+".postinbound", voucherType, "V-101", map[string]any{
		"on":       "2026-10-08",
		"clearqty": map[string]any{"amount": "50000", "unit": "g"},
		"whqty":    map[string]any{"amount": "5", "unit": "box"},
		"amt":      map[string]any{"amount": 50000, "currency": "CNY"},
	}, nil)

	mustSubmit("build.object.create", "build.object", "S12-WO", map[string]any{
		"project": project, "name": "workorder", "title": "Work Order", "plural": "Work Orders", "display": "title",
		"states": []map[string]any{
			{"name": "draft", "title": "Draft", "tone": "info"},
			{"name": "scheduled", "title": "Scheduled", "tone": "success"},
		},
		"fields": []map[string]any{
			{"name": "title", "title": "Title", "type": "text", "required": true, "search": true},
			{"name": "machine", "title": "Machine", "type": "text", "required": true},
			{"name": "qty", "title": "Quantity", "type": "quantity", "dimension": "mass", "unitRef": unitType, "required": true},
			{"name": "due", "title": "Due date", "type": "date", "required": true},
			{"name": "note", "title": "Schedule note", "type": "longtext"},
		},
		"actionTypes": []map[string]any{{"ref": map[string]any{"app": "build", "kind": "action", "name": woType + ".schedule"}}},
	}, nil)
	mustSubmit("build.actiontype.create", "build.actiontype", "S12-ACT-SCHED", map[string]any{
		"project": project, "name": woType + ".schedule", "object": woType,
		"definition": map[string]any{
			"name": "schedule", "title": "Schedule work order", "from": []string{"draft"},
			"inputs": []map[string]any{
				{"name": "machine", "title": "Machine", "type": "text", "required": true},
				{"name": "due", "title": "Due date", "type": "date", "required": true},
			},
			"transaction": map[string]any{
				"subject": woType,
				"steps": []map[string]any{{
					"name": "upd", "kind": "update", "target": map[string]any{"type": woType, "id": "$subject"},
					"changes": []map[string]any{
						{"field": "state", "from": "=scheduled"},
						{"field": "machine", "from": "machine"},
						{"field": "due", "from": "due"},
					},
				}},
			},
		},
	}, nil)
	mustSubmit("build.actiontype.publish", "build.actiontype", "S12-ACT-SCHED", map[string]any{}, nil)
	mustSubmit("build.object.publish", "build.object", "S12-WO", map[string]any{}, nil)

	mustSubmit("build.object.create", "build.object", "S12-RES", map[string]any{
		"project": project, "name": "reservation", "title": "Material reservation", "plural": "Material reservations",
		"ledger": true,
		"fields": []map[string]any{
			{"name": "bucket", "title": "Bucket", "type": "text", "required": true},
			{"name": "order", "title": "Order", "type": "reference", "ref": woType, "required": true},
			{"name": "qty", "title": "Quantity", "type": "quantity", "dimension": "mass", "unitRef": unitType, "required": true},
		},
		"balances": []map[string]any{{
			"name": "hold", "title": "Hold balance", "keys": []string{"bucket"}, "measures": []string{"qty"},
		}},
	}, nil)
	mustSubmit("build.object.publish", "build.object", "S12-RES", map[string]any{}, nil)

	mustSubmit(woType+".create", woType, "WO-1", map[string]any{
		"title": "Extrusion Lot A", "machine": "M-01", "qty": map[string]any{"amount": "5", "unit": "box"}, "due": "2026-10-12",
	}, nil)
	mustSubmit(woType+".create", woType, "WO-2", map[string]any{
		"title": "Extrusion Lot B", "machine": "M-01", "qty": map[string]any{"amount": "8", "unit": "bag"}, "due": "2026-10-14",
	}, nil)
	mustSubmit(woType+".schedule", woType, "WO-2", map[string]any{"machine": "M-01", "due": "2026-10-14"}, nil)
	mustSubmit(resType+".create", resType, "RES-1", map[string]any{
		"bucket": "ALLOY-7075", "order": "WO-1", "qty": map[string]any{"amount": "10", "unit": "kg"}, "on": "2026-10-08",
	}, nil)

	buildLargeProposal := func(prefix string, wo1Rev int) string {
		pad := ""
		for range 28 {
			pad += "finite-capacity-gantt-slot-verified;"
		}
		var edits []map[string]any
		for i := 1; i <= 14; i++ {
			p, _ := json.Marshal(map[string]any{
				"title":   fmt.Sprintf("Planned Order %s-%02d", prefix, i),
				"machine": fmt.Sprintf("M-0%d", (i%3)+1),
				"qty":     map[string]any{"amount": "2", "unit": "box"},
				"due":     "2026-10-20",
				"note":    pad,
			})
			edits = append(edits, map[string]any{
				"schema": woType + ".create", "type": woType, "id": fmt.Sprintf("%s-WO-%02d", prefix, i),
				"payload": string(p), "revision": 0,
			})
		}
		resP, _ := json.Marshal(map[string]any{"bucket": "ALLOY-7075", "order": "WO-2", "qty": map[string]any{"amount": "15000", "unit": "g"}, "on": "2026-10-09"})
		schedP, _ := json.Marshal(map[string]any{"machine": "M-02", "due": "2026-10-15"})
		updP, _ := json.Marshal(map[string]any{"machine": "M-03", "due": "2026-10-18"})
		revP, _ := json.Marshal(map[string]any{"on": "2026-10-09"})
		edits = append(edits,
			map[string]any{"schema": resType + ".create", "type": resType, "id": prefix + "-RES-NEW", "payload": string(resP), "revision": 0},
			map[string]any{"schema": woType + ".schedule", "type": woType, "id": "WO-1", "payload": string(schedP), "revision": wo1Rev},
			map[string]any{"schema": woType + ".edit", "type": woType, "id": "WO-2", "payload": string(updP), "revision": 2},
			map[string]any{"schema": resType + ".reverse", "type": resType, "id": "RES-1", "payload": string(revP), "revision": 1},
		)
		raw, _ := json.Marshal(map[string]any{"kind": "edit-proposal/v1", "edits": edits})
		return string(raw)
	}

	mustSubmit("build.table.create", "build.table", "S12-SOLVER", map[string]any{
		"project": project, "name": "capacitatedsolver", "title": "Capacitated MRP Solver", "proposal": true,
		"inputs":  []map[string]any{{"name": "prefix", "type": "text"}, {"name": "rev", "type": "number"}},
		"outputs": []map[string]any{{"name": "proposal", "type": "text"}},
		"rows": []map[string]any{
			{"when": []string{"B1", "1"}, "then": []string{buildLargeProposal("B1", 1)}},
			{"when": []string{"B2", "2"}, "then": []string{buildLargeProposal("B2", 2)}},
		},
	}, nil)
	mustSubmit("build.table.publish", "build.table", "S12-SOLVER", map[string]any{}, nil)

	code, inv1Raw := callHTTP(http.MethodPost, "/v1/capabilities/invoke", workspace, map[string]any{
		"ref":    map[string]any{"app": "build", "kind": "compute", "name": "capacitatedsolver"},
		"key":    "stage12-solve-1",
		"inputs": map[string]any{"prefix": "B1", "rev": 1},
	}, nil)
	if code != http.StatusOK {
		t.Fatalf("invoke solver 1 failed: %d %s", code, inv1Raw)
	}
	var inv1 struct {
		Call string `json:"call"`
	}
	_ = json.Unmarshal(inv1Raw, &inv1)
	for _, tn := range h.currentTenants() {
		if tn.ID == workspace {
			for _, fn := range tn.dispatches(time.Now().UTC()) {
				fn()
			}
		}
	}

	code, inbox1 := callHTTP(http.MethodGet, "/v1/inbox/items?tab=todo&limit=20", workspace, nil, nil)
	if code != http.StatusOK || !bytes.Contains(inbox1, []byte("read:proposal:compute:"+inv1.Call)) || !bytes.Contains(inbox1, []byte("Review batch proposal: Capacitated MRP Solver")) || bytes.Contains(inbox1, []byte("Restricted item")) {
		t.Fatalf("inbox missing visible solver 1 proposal task title (%d): %s", code, inbox1)
	}

	mustSubmit(woType+".edit", woType, "WO-1", map[string]any{"note": "Manual planner slot override"}, nil)

	code, prev1 := callHTTP(http.MethodGet, "/v1/capabilities/calls/compute/"+inv1.Call+"/edits", workspace, nil, nil)
	if code != http.StatusOK || !bytes.Contains(prev1, []byte(`"conflicts":1`)) {
		t.Fatalf("expected 1 conflict on drifted WO-1 (%d): %s", code, prev1)
	}

	mustSubmit("build.function-call.review", "build.function-call", inv1.Call, map[string]any{"decision": "rejected"}, nil)

	code, inv2Raw := callHTTP(http.MethodPost, "/v1/capabilities/invoke", workspace, map[string]any{
		"ref":    map[string]any{"app": "build", "kind": "compute", "name": "capacitatedsolver"},
		"key":    "stage12-solve-2",
		"inputs": map[string]any{"prefix": "B2", "rev": 2},
	}, nil)
	if code != http.StatusOK {
		t.Fatalf("invoke solver 2 failed: %d %s", code, inv2Raw)
	}
	var inv2 struct {
		Call string `json:"call"`
	}
	_ = json.Unmarshal(inv2Raw, &inv2)
	for _, tn := range h.currentTenants() {
		if tn.ID == workspace {
			for _, fn := range tn.dispatches(time.Now().UTC()) {
				fn()
			}
		}
	}

	code, inbox2 := callHTTP(http.MethodGet, "/v1/inbox/items?tab=todo&limit=20", workspace, nil, nil)
	if code != http.StatusOK || bytes.Contains(inbox2, []byte(inv1.Call)) || !bytes.Contains(inbox2, []byte("read:proposal:compute:"+inv2.Call)) {
		t.Fatalf("expected todo inbox to contain ONLY inv2 (%s) and not rejected inv1 (%s): %s", inv2.Call, inv1.Call, inbox2)
	}

	code, applyRaw := callHTTP(http.MethodPost, "/v1/capabilities/calls/compute/"+inv2.Call+"/edits", workspace, map[string]any{"key": "approve-b2"}, nil)
	if code != http.StatusOK {
		t.Fatalf("applyEditProposal failed (%d): %s", code, applyRaw)
	}

	code, holdsRaw := callHTTP(http.MethodGet, "/v1/records/"+resType+".hold", workspace, nil, nil)
	if code != http.StatusOK || !bytes.Contains(holdsRaw, []byte(`"baseAmount":"15"`)) {
		t.Fatalf("unexpected hold balance (%d): %s", code, holdsRaw)
	}
}
