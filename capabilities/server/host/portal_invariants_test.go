package host

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	pb "platformkernel/gen/platform/kernel/v1alpha1"
	runtimeprotocol "platformserver/kernel/protocol"
	"platformserver/platform"
	"platformserver/services/ontology"
	build "platformserver/services/resources/authoring"
	controlowner "platformserver/services/security/control"
)

type emptyPortalGlossary struct{}

func (emptyPortalGlossary) Terms(string) []platform.KnowledgeTerm { return nil }
func (emptyPortalGlossary) TermsFor(string) []string              { return nil }

func portalReviewerSeats() []runtimeprotocol.Seat {
	return []runtimeprotocol.Seat{
		{
			Subjects: []string{"portal-author"},
			Member:   platform.Member{ID: "portal-author", Roles: map[string]string{"platform": "admin", "build": ontology.BuilderRole, "portal": ontology.BuilderRole}},
		},
		{
			Subjects: []string{"portal-reviewer"},
			Member:   platform.Member{ID: "portal-reviewer", Roles: map[string]string{"platform": "admin", "build": ontology.BuilderRole, "portal": ontology.BuilderRole}},
		},
	}
}

func submitPortalAs(t *testing.T, live *invariantTenant, memberID, schema, typ, id string, payload any) *platform.Error {
	t.Helper()
	who, ok := live.Member(memberID)
	if !ok {
		t.Fatalf("missing seated member %s", memberID)
	}
	sub := live.submission(schema, typ, id, payload)
	sub.PrincipalId = who.ID
	if schema == controlowner.SchemaProtocolBind {
		sub.Authority = controlowner.PlatformApp
	} else if auth := live.AuthorityOf(typ); auth != "" {
		sub.Authority = auth
	}
	_, refusal := live.Submit(who, sub, invariantClock)
	return refusal
}

func mustPortalAs(t *testing.T, live *invariantTenant, memberID, schema, typ, id string, payload any) {
	t.Helper()
	if refusal := submitPortalAs(t, live, memberID, schema, typ, id, payload); refusal != nil {
		t.Fatalf("%s %s/%s as %s failed: %s (%s)", schema, typ, id, memberID, refusal.Code, refusal.Message)
	}
}

func seedPortalInvariantProject(t *testing.T, live *invariantTenant) {
	t.Helper()
	live.Glossary = emptyPortalGlossary{}
	live.accept(t, "build.app.create", "build.app", "portal", map[string]any{
		"name": "portal", "title": "Portal", "icon": "globe-alt",
	})
	states := []map[string]any{
		{"name": "draft", "title": "Draft"},
		{"name": "review", "title": "In review"},
		{"name": "active", "title": "Active"},
		{"name": "withdrawn", "title": "Withdrawn"},
	}
	pubActions := func(typ string) []map[string]any {
		nonAuthorGuard := map[string]any{
			"kind": "boolean",
			"op":   "!=",
			"args": []map[string]any{
				{
					"kind": "text",
					"op":   "coalesce",
					"args": []map[string]any{
						{"kind": "text", "ref": "submittedby"},
						{"kind": "text", "lit": map[string]any{"value": ""}},
					},
				},
				{"kind": "text", "ref": "caller.id"},
			},
		}
		return []map[string]any{
			{
				"name": "submitreview", "title": "Submit for review", "from": []string{"draft", "withdrawn"},
				"transaction": map[string]any{
					"subject": typ,
					"steps": []map[string]any{{
						"name": "u", "kind": "update", "target": map[string]any{"type": typ, "id": "$subject"},
						"changes": []map[string]any{
							{"field": "state", "expr": map[string]any{"kind": "choice", "lit": map[string]any{"value": "review"}}},
							{"field": "submittedby", "expr": map[string]any{"kind": "text", "ref": "caller.id"}},
						},
					}},
				},
			},
			{
				"name": "activate", "title": "Activate", "from": []string{"review"},
				"transaction": map[string]any{
					"subject": typ,
					"guard":   nonAuthorGuard,
					"message": "Public release requires verification by a reviewer other than the draft author.",
					"steps": []map[string]any{{
						"name": "u", "kind": "update", "target": map[string]any{"type": typ, "id": "$subject"},
						"changes": []map[string]any{
							{"field": "state", "expr": map[string]any{"kind": "choice", "lit": map[string]any{"value": "active"}}},
							{"field": "reviewedby", "expr": map[string]any{"kind": "text", "ref": "caller.id"}},
						},
					}},
				},
			},
			{
				"name": "withdraw", "title": "Withdraw", "from": []string{"active", "review"},
				"transaction": map[string]any{
					"subject": typ,
					"steps": []map[string]any{{
						"name": "u", "kind": "update", "target": map[string]any{"type": typ, "id": "$subject"},
						"changes": []map[string]any{
							{"field": "state", "expr": map[string]any{"kind": "choice", "lit": map[string]any{"value": "withdrawn"}}},
						},
					}},
				},
			},
		}
	}

	publishObject := func(name, title string, knowledge bool, fields []map[string]any, withLifecycle bool, extra map[string]any) {
		full := "portal." + name
		if withLifecycle {
			fields = append(fields,
				map[string]any{"name": "submittedby", "title": "Submitted by", "type": "member", "readOnly": true},
				map[string]any{"name": "reviewedby", "title": "Reviewed by", "type": "member", "readOnly": true},
			)
		}
		payload := map[string]any{
			"project":   "portal",
			"name":      name,
			"title":     title,
			"display":   fields[0]["name"],
			"knowledge": knowledge,
			"fields":    fields,
		}
		for k, v := range extra {
			payload[k] = v
		}
		var acts []map[string]any
		if withLifecycle {
			payload["states"] = states
			acts = pubActions(full)
		}
		live.accept(t, "build.object.create", build.ObjectType, full, payload)
		for _, act := range acts {
			actID := full + "." + act["name"].(string)
			live.accept(t, "build.actiontype.create", build.ActionTypeType, actID, map[string]any{
				"project": "portal", "name": actID, "object": full, "definition": act,
			})
			live.accept(t, "build.actiontype.publish", build.ActionTypeType, actID, map[string]any{})
		}
		live.accept(t, "build.object.publish", build.ObjectType, full, map[string]any{})
	}

	publishObject("site", "Portal site", false, []map[string]any{
		{"name": "title", "title": "Title", "type": "text", "required": true},
		{"name": "tagline", "title": "Tagline", "type": "text"},
		{"name": "defaultpage", "title": "Default page", "type": "text"},
		{"name": "defaultdocspace", "title": "Default doc space", "type": "text"},
	}, true, nil)

	publishObject("page", "Portal page", false, []map[string]any{
		{"name": "slug", "title": "Slug", "type": "text", "required": true, "search": true},
		{"name": "title", "title": "Title", "type": "text", "required": true, "search": true},
		{"name": "summary", "title": "Summary", "type": "longtext"},
		{"name": "protection", "title": "Protection tag", "type": "text"},
	}, true, nil)

	publishObject("docspace", "Doc space", false, []map[string]any{
		{"name": "slug", "title": "Slug", "type": "text", "required": true},
		{"name": "title", "title": "Title", "type": "text", "required": true},
		{"name": "audience", "title": "Audience", "type": "choice", "choices": "internal:Internal,public:Public", "required": true},
	}, false, nil)

	publishObject("article", "Knowledge article", true, []map[string]any{
		{"name": "title", "title": "Title", "type": "text", "required": true, "search": true, "knowledge": true},
		{"name": "slug", "title": "Slug", "type": "text", "required": true, "search": true},
		{"name": "docspace", "title": "Space", "type": "reference", "ref": "portal.docspace", "required": true},
		{"name": "visibility", "title": "Visibility", "type": "choice", "choices": "internal:Internal,public:Public", "required": true},
		{"name": "summary", "title": "Summary", "type": "text", "knowledge": true},
		{"name": "body", "title": "Body", "type": "longtext", "required": true, "knowledge": true},
	}, true, nil)

	publishObject("inquiry", "Public inquiry", false, []map[string]any{
		{"name": "name", "title": "Name", "type": "text", "required": true, "search": true},
		{"name": "email", "title": "Email", "type": "text", "required": true, "search": true},
		{"name": "phone", "title": "Phone", "type": "text"},
		{"name": "company", "title": "Company", "type": "text"},
		{"name": "role", "title": "Role", "type": "text"},
		{"name": "message", "title": "Message", "type": "longtext"},
		{"name": "pageslug", "title": "Page slug", "type": "text"},
		{"name": "source", "title": "Source", "type": "text"},
		{"name": "utmsource", "title": "UTM source", "type": "text"},
		{"name": "utmmedium", "title": "UTM medium", "type": "text"},
		{"name": "utmcampaign", "title": "UTM campaign", "type": "text"},
		{"name": "downstreamreftype", "title": "Downstream type", "type": "text", "readOnly": true},
		{"name": "downstreamref", "title": "Downstream ref", "type": "text", "refType": "downstreamreftype", "readOnly": true},
	}, false, map[string]any{
		"naming": "INQ-{year}-{n:5}",
		"states": []map[string]any{
			{"name": "received", "title": "Received"},
			{"name": "converted", "title": "Converted"},
		},
	})
}

func callPublicHTTP(t *testing.T, handler http.Handler, tenant, method, target string, headers map[string]string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var raw []byte
	if body != nil {
		var err error
		raw, err = json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
	}
	req := httptest.NewRequest(method, "http:"+"//localhost:8495"+target, bytes.NewReader(raw))
	req.Header.Set(TenantHeader, tenant)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

func portalReader(t *testing.T, live *invariantTenant) platform.Member {
	t.Helper()
	m := live.member(t)
	roles := make(map[string]string, len(m.Roles)+1)
	for k, v := range m.Roles {
		roles[k] = v
	}
	roles["portal"] = "builder"
	m.Roles = roles
	return m
}

func TestInvariantK81PublicPortalProjectionIsolationAndReplay(t *testing.T) {
	seats := portalReviewerSeats()
	live := newInvariantTenant(t, "invariant-k81-portal", seats...)
	seedPortalInvariantProject(t, live)
	_, handler := observationHost(live.Tenant)

	mustPortalAs(t, live, "portal-author", "portal.site.create", "portal.site", "SITE-1", map[string]any{
		"title": "Platform Portal", "tagline": "Unified Workspace", "defaultpage": "home", "defaultdocspace": "arch",
	})
	mustPortalAs(t, live, "portal-author", "portal.page.create", "portal.page", "PAGE-HOME", map[string]any{
		"slug": "home", "title": "Home Published", "summary": "Live summary",
	})
	mustPortalAs(t, live, "portal-author", "portal.page.create", "portal.page", "PAGE-REVIEW", map[string]any{
		"slug": "roadmap", "title": "Roadmap In Review", "summary": "Unpublished roadmap",
	})
	mustPortalAs(t, live, "portal-author", "portal.page.submitreview", "portal.page", "PAGE-REVIEW", map[string]any{})

	mustPortalAs(t, live, "portal-author", "portal.page.create", "portal.page", "PAGE-MARKED", map[string]any{
		"slug": "classified-partner", "title": "Restricted Partner Page", "summary": "Protected", "protection": "confidential",
	})
	mustPortalAs(t, live, "portal-author", "portal.page.submitreview", "portal.page", "PAGE-MARKED", map[string]any{})
	mustPortalAs(t, live, "portal-reviewer", "portal.page.activate", "portal.page", "PAGE-MARKED", map[string]any{})

	if res := callPublicHTTP(t, handler, live.ID, http.MethodGet, "/v1/public/portal/site", nil, nil); res.Code != http.StatusNotFound {
		t.Fatalf("draft site must return 404, got %d %s", res.Code, res.Body.String())
	}
	if res := callPublicHTTP(t, handler, live.ID, http.MethodGet, "/llms.txt", nil, nil); res.Code != http.StatusNotFound {
		t.Fatalf("llms.txt before site activation must return 404, got %d", res.Code)
	}

	mustPortalAs(t, live, "portal-author", "portal.site.submitreview", "portal.site", "SITE-1", map[string]any{})
	mustPortalAs(t, live, "portal-reviewer", "portal.site.activate", "portal.site", "SITE-1", map[string]any{})
	mustPortalAs(t, live, "portal-author", "portal.page.submitreview", "portal.page", "PAGE-HOME", map[string]any{})
	mustPortalAs(t, live, "portal-reviewer", "portal.page.activate", "portal.page", "PAGE-HOME", map[string]any{})

	if res := callPublicHTTP(t, handler, live.ID, http.MethodGet, "/v1/public/portal/pages/home", nil, nil); res.Code != http.StatusOK || !strings.Contains(res.Body.String(), "Home Published") {
		t.Fatalf("active home page must return 200, got %d %s", res.Code, res.Body.String())
	}
	if res := callPublicHTTP(t, handler, live.ID, http.MethodGet, "/v1/public/portal/pages/roadmap", nil, nil); res.Code != http.StatusNotFound {
		t.Fatalf("review page must stay 404, got %d %s", res.Code, res.Body.String())
	}
	if res := callPublicHTTP(t, handler, live.ID, http.MethodGet, "/v1/public/portal/pages/classified-partner", nil, nil); res.Code != http.StatusNotFound {
		t.Fatalf("protection-marked page must return 404 even when active, got %d %s", res.Code, res.Body.String())
	}
	if res := callPublicHTTP(t, handler, live.ID, http.MethodGet, "/v1/public/portal/media/deadbeef", nil, nil); res.Code != http.StatusNotFound {
		t.Fatalf("unreferenced media hash must return 404, got %d", res.Code)
	}
	sitemap := callPublicHTTP(t, handler, live.ID, http.MethodGet, "/sitemap.xml", nil, nil)
	if sitemap.Code != http.StatusOK || strings.Contains(sitemap.Body.String(), "roadmap") || strings.Contains(sitemap.Body.String(), "classified-partner") {
		t.Fatalf("sitemap leaked non-active or marked page: %d %s", sitemap.Code, sitemap.Body.String())
	}
	llms := callPublicHTTP(t, handler, live.ID, http.MethodGet, "/llms.txt", nil, nil)
	if llms.Code != http.StatusOK || strings.Contains(llms.Body.String(), "classified-partner") || strings.Contains(llms.Body.String(), "roadmap") {
		t.Fatalf("llms.txt leaked non-active or marked page: %d %s", llms.Code, llms.Body.String())
	}

	mustPortalAs(t, live, "portal-reviewer", "portal.page.withdraw", "portal.page", "PAGE-HOME", map[string]any{})
	if res := callPublicHTTP(t, handler, live.ID, http.MethodGet, "/v1/public/portal/pages/home", nil, nil); res.Code != http.StatusNotFound {
		t.Fatalf("withdrawn page must immediately return 404, got %d", res.Code)
	}

	mustPortalAs(t, live, "portal-author", "portal.page.submitreview", "portal.page", "PAGE-HOME", map[string]any{})
	mustPortalAs(t, live, "portal-reviewer", "portal.page.activate", "portal.page", "PAGE-HOME", map[string]any{})
	beforeReplay := callPublicHTTP(t, handler, live.ID, http.MethodGet, "/llms.txt", nil, nil).Body.String()

	replayed := live.restore(t, live.entries, seats...)
	_, replayedHandler := observationHost(replayed.Tenant)
	afterReplay := callPublicHTTP(t, replayedHandler, replayed.ID, http.MethodGet, "/llms.txt", nil, nil).Body.String()
	if beforeReplay == "" || beforeReplay != afterReplay {
		t.Fatalf("replayed public projection drifted:\nbefore=%s\nafter=%s", beforeReplay, afterReplay)
	}
}

func TestInvariantK82SameOriginKnowledgePartition(t *testing.T) {
	seats := portalReviewerSeats()
	live := newInvariantTenant(t, "invariant-k82-portal", seats...)
	seedPortalInvariantProject(t, live)
	_, handler := observationHost(live.Tenant)

	mustPortalAs(t, live, "portal-author", "portal.site.create", "portal.site", "SITE-1", map[string]any{
		"title": "Platform", "defaultpage": "home", "defaultdocspace": "arch",
	})
	mustPortalAs(t, live, "portal-author", "portal.site.submitreview", "portal.site", "SITE-1", map[string]any{})
	mustPortalAs(t, live, "portal-reviewer", "portal.site.activate", "portal.site", "SITE-1", map[string]any{})

	mustPortalAs(t, live, "portal-author", "portal.docspace.create", "portal.docspace", "DSP-PUB", map[string]any{
		"slug": "arch", "title": "Get Started", "audience": "public",
	})
	mustPortalAs(t, live, "portal.docspace.create"[0:0]+"portal-author", "portal.docspace.create", "portal.docspace", "DSP-INT", map[string]any{
		"slug": "sre", "title": "Internal Ops", "audience": "internal",
	})

	mustPortalAs(t, live, "portal-author", "portal.article.create", "portal.article", "ART-INT", map[string]any{
		"title": "Recovery Runbook", "slug": "failover", "docspace": "DSP-INT",
		"visibility": "internal", "summary": "Internal vault runbook", "body": "Rotate primary shard failover sentinel key.",
	})
	mustPortalAs(t, live, "portal-author", "portal.article.submitreview", "portal.article", "ART-INT", map[string]any{})
	mustPortalAs(t, live, "portal-reviewer", "portal.article.activate", "portal.article", "ART-INT", map[string]any{})

	mustPortalAs(t, live, "portal-author", "portal.article.create", "portal.article", "ART-PUB", map[string]any{
		"title": "Data & Transactions", "slug": "transactions", "docspace": "DSP-PUB",
		"visibility": "public", "summary": "Atomic PostgreSQL commits", "body": "Concurrent reads and atomic writes never block each other.",
	})
	mustPortalAs(t, live, "portal-author", "portal.article.submitreview", "portal.article", "ART-PUB", map[string]any{})

	member := portalReader(t, live)
	internalHits := live.Knowledge(&member, "", "sentinel", 10, invariantClock)
	if len(internalHits) == 0 {
		t.Fatalf("authorized workspace member must retrieve active internal article via D5, got 0 hits")
	}

	webchatCaller := runtimeprotocol.WithAICaller(member, &runtimeprotocol.AICaller{
		Kind: "assistant", Name: "conversation-agent", Channel: "WEB-portal-visitor-1",
	})
	if wcInternal := live.SearchModelKnowledge(webchatCaller, "sentinel", 10, invariantClock); len(wcInternal) != 0 {
		t.Fatalf("/webchat assistant must not retrieve internal portal.article, got %+v", wcInternal)
	}
	if wcReview := live.SearchModelKnowledge(webchatCaller, "atomic", 10, invariantClock); len(wcReview) != 0 {
		t.Fatalf("/webchat assistant must not retrieve review-state portal.article, got %+v", wcReview)
	}

	pubLeak := callPublicHTTP(t, handler, live.ID, http.MethodGet, "/v1/public/portal/search?q=sentinel", nil, nil)
	if pubLeak.Code != http.StatusOK || strings.Contains(pubLeak.Body.String(), "ART-INT") || strings.Contains(pubLeak.Body.String(), "Recovery") {
		t.Fatalf("PublicScope search leaked internal article: %d %s", pubLeak.Code, pubLeak.Body.String())
	}
	reviewLeak := callPublicHTTP(t, handler, live.ID, http.MethodGet, "/v1/public/portal/search?q=atomic", nil, nil)
	if reviewLeak.Code != http.StatusOK || strings.Contains(reviewLeak.Body.String(), "ART-PUB") {
		t.Fatalf("PublicScope search leaked review-state article before activation: %d %s", reviewLeak.Code, reviewLeak.Body.String())
	}

	if selfAct := submitPortalAs(t, live, "portal-author", "portal.article.activate", "portal.article", "ART-PUB", map[string]any{}); selfAct == nil || selfAct.Code != pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT {
		t.Fatalf("author self-activation must be refused by non-author guard, got %+v", selfAct)
	}

	mustPortalAs(t, live, "portal-reviewer", "portal.article.activate", "portal.article", "ART-PUB", map[string]any{})
	pubHit := callPublicHTTP(t, handler, live.ID, http.MethodGet, "/v1/public/portal/search?q=atomic", nil, nil)
	var searchAns runtimeprotocol.PublicPortalSearchAnswer
	_ = json.Unmarshal(pubHit.Body.Bytes(), &searchAns)
	if pubHit.Code != http.StatusOK || len(searchAns.Hits) == 0 || searchAns.Hits[0].Title != "Data & Transactions" {
		t.Fatalf("PublicScope search must immediately hit reviewer-activated public article: %d %s", pubHit.Code, pubHit.Body.String())
	}
	if wcPublic := live.SearchModelKnowledge(webchatCaller, "atomic", 10, invariantClock); len(wcPublic) == 0 {
		t.Fatalf("/webchat assistant must immediately hit reviewer-activated public article, got 0 hits")
	}
	rawMD := callPublicHTTP(t, handler, live.ID, http.MethodGet, "/docs/arch/transactions.md", nil, nil)
	if rawMD.Code != http.StatusOK || !strings.Contains(rawMD.Body.String(), "Concurrent reads and atomic writes") {
		t.Fatalf("expected raw markdown mirror for active public article, got %d %s", rawMD.Code, rawMD.Body.String())
	}
	if intMD := callPublicHTTP(t, handler, live.ID, http.MethodGet, "/docs/sre/failover.md", nil, nil); intMD.Code != http.StatusNotFound {
		t.Fatalf("internal article markdown mirror must return 404, got %d", intMD.Code)
	}
}

func TestInvariantK83PublicInquiryIdempotentAcceptanceAndHandoff(t *testing.T) {
	seats := portalReviewerSeats()
	live := newInvariantTenant(t, "invariant-k83-portal", seats...)
	seedPortalInvariantProject(t, live)
	_, handler := observationHost(live.Tenant)

	lit := func(v any, kind string) platform.Expr {
		return platform.Expr{Kind: kind, Lit: &platform.ExprLiteral{Value: platform.Raw(v)}}
	}
	const leadContract = "lead.intake/1"
	const leadStubType = "portal.leadstub"

	live.accept(t, "build.object.create", build.ObjectType, leadStubType, map[string]any{
		"project": "portal", "name": "leadstub", "title": "Lead stub", "plural": "Lead stubs", "display": "name",
		"protocols": []runtimeprotocol.ProtocolBinding{{Name: "lead.intake", Version: 1, Actions: map[string]string{"ingest": "create"}}},
		"fields": []map[string]any{
			{"name": "name", "title": "Name", "type": "text", "required": true, "search": true},
			{"name": "email", "title": "Email", "type": "text", "required": true, "search": true},
			{"name": "company", "title": "Company", "type": "text"},
			{"name": "reference", "title": "Reference", "type": "text", "required": true},
		},
	})
	live.accept(t, "build.object.publish", build.ObjectType, leadStubType, map[string]any{})

	providers := live.router().Providers(leadContract)
	if len(providers) != 1 {
		t.Fatalf("expected 1 lead.intake/1 provider, got %+v", providers)
	}
	var cActs []runtimeprotocol.ContractAction
	for _, a := range providers[0].Provision.Protocol.Actions {
		cActs = append(cActs, runtimeprotocol.ContractAction{Name: a.Schema, Title: a.Title, Payload: a.Payload})
	}
	live.accept(t, "build.contract.create", build.ContractType, "C-LEAD-INTAKE", map[string]any{
		"project": "portal", "name": "lead.intake", "major": 1, "title": "Inbound lead intake", "actions": cActs,
	})
	live.accept(t, "build.contract.publish", build.ContractType, "C-LEAD-INTAKE", map[string]any{})

	inqKey := platform.Expr{Op: "concat", Kind: "text", Args: []platform.Expr{lit("PORTAL-INQ-", "text"), platform.ExprReference("text", "id")}}
	qualifyAct := ontology.Action{
		Name: "qualify", Title: "Convert to commercial lead", From: []string{"received"}, Roles: []string{ontology.BuilderRole},
		Uses: []string{leadContract + "#ingest"},
		Transaction: &platform.BusinessTxn{Subject: runtimeprotocol.PortalInquiryType, Steps: []platform.TxnStep{
			{Name: "conv", Kind: "update", Target: platform.TxnRef{Type: runtimeprotocol.PortalInquiryType, ID: "$subject"}, Changes: []platform.TxnSet{
				{Field: "state", Expr: func() *platform.Expr { e := lit("converted", "choice"); return &e }()},
			}},
			{Name: "handoff", Kind: "request", Request: &platform.TxnRequest{
				Deferred: true, Optional: true, Key: &inqKey, Use: leadContract + "#ingest", Reply: runtimeprotocol.PortalInquiryType + ".leadreply",
				Payload: []platform.TxnSet{
					{Field: "name", Expr: func() *platform.Expr { e := platform.ExprReference("text", "name"); return &e }()},
					{Field: "email", Expr: func() *platform.Expr { e := platform.ExprReference("text", "email"); return &e }()},
					{Field: "company", Expr: func() *platform.Expr { e := platform.ExprReference("text", "company"); return &e }()},
					{Field: "reference", Expr: func() *platform.Expr { e := platform.ExprReference("text", "id"); return &e }()},
				},
			}},
		}},
	}
	okCond := platform.Expr{
		Kind: "boolean", Op: "and",
		Args: []platform.Expr{
			{Kind: "boolean", Op: "=", Args: []platform.Expr{platform.ExprReference("text", "input.outcome"), lit("accepted", "text")}},
			{Kind: "boolean", Op: "!=", Args: []platform.Expr{
				{Kind: "text", Op: "coalesce", Args: []platform.Expr{platform.ExprReference("text", "input.ref"), lit("", "text")}},
				lit("", "text"),
			}},
		},
	}
	typeExpr := platform.Expr{
		Kind: "text", Op: "replace",
		Args: []platform.Expr{
			{Kind: "text", Op: "coalesce", Args: []platform.Expr{platform.ExprReference("text", "input.ref"), lit("", "text")}},
			{Kind: "text", Op: "concat", Args: []platform.Expr{lit("/", "text"), {Kind: "text", Op: "coalesce", Args: []platform.Expr{platform.ExprReference("text", "input.call"), lit("", "text")}}}},
			lit("", "text"),
		},
	}
	callExpr := platform.Expr{Kind: "text", Op: "coalesce", Args: []platform.Expr{platform.ExprReference("text", "input.call"), lit("", "text")}}
	replyAct := ontology.Action{
		Name: "leadreply", Title: "Record converted lead", ConfirmationOnly: true, From: []string{"converted"}, Roles: []string{ontology.BuilderRole},
		Inputs: []ontology.Input{
			{Name: "outcome", Title: "Outcome", Type: "text", Required: true},
			{Name: "ref", Title: "Ref", Type: "text"},
			{Name: "call", Title: "Call", Type: "text"},
		},
		Transaction: &platform.BusinessTxn{Subject: runtimeprotocol.PortalInquiryType, Steps: []platform.TxnStep{
			{Name: "wb", Kind: "update", When: &okCond, Target: platform.TxnRef{Type: runtimeprotocol.PortalInquiryType, ID: "$subject"}, Changes: []platform.TxnSet{
				{Field: "downstreamreftype", Expr: &typeExpr},
				{Field: "downstreamref", Expr: &callExpr},
			}},
		}},
	}
	for _, item := range []struct {
		id  string
		def ontology.Action
	}{{"ACT-INQ-REPLY", replyAct}, {"ACT-INQ-QUALIFY", qualifyAct}} {
		live.accept(t, "build.actiontype.create", build.ActionTypeType, item.id, map[string]any{
			"project": "portal", "name": runtimeprotocol.PortalInquiryType + "." + item.def.Name, "object": runtimeprotocol.PortalInquiryType, "definition": item.def,
		})
		live.accept(t, "build.actiontype.publish", build.ActionTypeType, item.id, map[string]any{})
	}
	live.accept(t, "build.object.publish", build.ObjectType, runtimeprotocol.PortalInquiryType, map[string]any{})

	mustPortalAs(t, live, "portal-author", "portal.site.create", "portal.site", "SITE-1", map[string]any{
		"title": "Platform", "defaultpage": "home",
	})
	mustPortalAs(t, live, "portal-author", "portal.site.submitreview", "portal.site", "SITE-1", map[string]any{})
	mustPortalAs(t, live, "portal-reviewer", "portal.site.activate", "portal.site", "SITE-1", map[string]any{})

	payload := runtimeprotocol.PublicPortalInquiryInput{
		PageSlug: "pricing",
		Name:     "Chen Wei",
		Email:    "chen.wei@meridian.example",
		Company:  "Meridian Precision",
		Message:  "Private cluster assessment for 600 seats.",
		Source:   "portal",
	}
	headers := map[string]string{"Idempotency-Key": "portal-k83-idem-001"}

	first := callPublicHTTP(t, handler, live.ID, http.MethodPost, "/v1/public/portal/inquiries", headers, payload)
	if first.Code != http.StatusOK {
		t.Fatalf("first public inquiry submission failed: %d %s", first.Code, first.Body.String())
	}
	var ans1, ans2 runtimeprotocol.PublicPortalInquiryAnswer
	if err := json.Unmarshal(first.Body.Bytes(), &ans1); err != nil || ans1.ID == "" {
		t.Fatalf("invalid first inquiry answer: err=%v body=%s", err, first.Body.String())
	}

	second := callPublicHTTP(t, handler, live.ID, http.MethodPost, "/v1/public/portal/inquiries", headers, payload)
	if second.Code != http.StatusOK {
		t.Fatalf("idempotent inquiry replay failed: %d %s", second.Code, second.Body.String())
	}
	_ = json.Unmarshal(second.Body.Bytes(), &ans2)
	if ans2.ID != ans1.ID {
		t.Fatalf("idempotent replay produced distinct inquiry IDs: %q vs %q", ans1.ID, ans2.ID)
	}

	reader := portalReader(t, live)
	page, refusal := live.objectOwner(live.Projection).Records(reader, runtimeprotocol.PortalInquiryType, platform.Query{Limit: 20}, invariantClock)
	if refusal != nil || page.Total != 1 {
		t.Fatalf("expected exactly 1 persisted portal.inquiry record, total=%d err=%+v", page.Total, refusal)
	}

	// Unbound lead.intake/1: qualifying preserves original inquiry cleanly without dangling downstream link.
	mustPortalAs(t, live, "portal-reviewer", runtimeprotocol.PortalInquiryType+".qualify", runtimeprotocol.PortalInquiryType, ans1.ID, map[string]any{})
	for range 5 {
		live.Dispatch(invariantClock.Add(time.Second))
		live.Round(invariantClock.Add(time.Second), 4)
	}
	unboundView, refusal := live.objectOwner(live.Projection).RecordOf(reader, runtimeprotocol.PortalInquiryType, ans1.ID, invariantClock)
	if refusal != nil || unboundView.Values["state"] != "converted" || (unboundView.Values["downstreamref"] != nil && unboundView.Values["downstreamref"] != "") {
		t.Fatalf("unbound qualify should retain converted inquiry without dangling ref, got %+v err=%+v", unboundView.Values, refusal)
	}

	// Bound lead.intake/1: qualifying dispatches deferred intake, deduplicates by key, and writes back polymorphic provenance.
	mustPortalAs(t, live, "portal-reviewer", controlowner.SchemaProtocolBind, controlowner.ProtocolType, leadContract, map[string]any{"provider": build.ID})
	boundRes := callPublicHTTP(t, handler, live.ID, http.MethodPost, "/v1/public/portal/inquiries", map[string]string{"Idempotency-Key": "portal-k83-idem-002"}, runtimeprotocol.PublicPortalInquiryInput{
		PageSlug: "architecture", Name: "Linnea Berg", Email: "linnea@northwind.example", Company: "Northwind", Source: "portal",
	})
	if boundRes.Code != http.StatusOK {
		t.Fatalf("second inquiry failed: %d %s", boundRes.Code, boundRes.Body.String())
	}
	var boundAns runtimeprotocol.PublicPortalInquiryAnswer
	_ = json.Unmarshal(boundRes.Body.Bytes(), &boundAns)

	mustPortalAs(t, live, "portal-reviewer", runtimeprotocol.PortalInquiryType+".qualify", runtimeprotocol.PortalInquiryType, boundAns.ID, map[string]any{})
	for range 10 {
		live.Dispatch(invariantClock.Add(2 * time.Second))
		live.Round(invariantClock.Add(2*time.Second), 4)
	}

	boundView, refusal := live.objectOwner(live.Projection).RecordOf(reader, runtimeprotocol.PortalInquiryType, boundAns.ID, invariantClock)
	if refusal != nil {
		t.Fatalf("bound inquiry unreadable: %+v", refusal)
	}
	wantDownstreamID := "PORTAL-INQ-" + boundAns.ID
	if boundView.Values["downstreamreftype"] != leadStubType || boundView.Values["downstreamref"] != wantDownstreamID {
		t.Fatalf("expected polymorphic provenance %s/%s, got %+v", leadStubType, wantDownstreamID, boundView.Values)
	}
	leadsPage, refusal := live.objectOwner(live.Projection).Records(reader, leadStubType, platform.Query{Limit: 20}, invariantClock)
	if refusal != nil || leadsPage.Total != 1 {
		t.Fatalf("expected 1 deduplicated downstream lead record, got total=%d err=%+v", leadsPage.Total, refusal)
	}

	// Deterministic replay must not re-send or duplicate downstream lead records.
	replayed := live.restore(t, live.entries, seats...)
	replayed.Files = live.files()
	replayed.invalidateReadImage()
	if !reflect.DeepEqual(live.recordImage(t), replayed.recordImage(t)) {
		t.Fatal("replayed record image drifted after deferred lead.intake/1 handoff")
	}
}
