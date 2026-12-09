package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/emiago/sipgo"
	"github.com/emiago/sipgo/sip"
)

func newNamedTrunk(t *testing.T, name string, gw sip.Uri) *trunk {
	t.Helper()
	ua, err := sipgo.NewUA(sipgo.WithUserAgent(name))
	if err != nil {
		t.Fatal(err)
	}
	conn, port := listen(t)
	server, err := sipgo.NewServer(ua)
	if err != nil {
		t.Fatal(err)
	}
	client, err := sipgo.NewClient(ua, sipgo.WithClientConnectionAddr(conn.LocalAddr().String()), sipgo.WithClientHostname("127.0.0.1"), sipgo.WithClientPort(port))
	if err != nil {
		t.Fatal(err)
	}
	contact := sip.ContactHeader{Address: sip.Uri{Scheme: "sip", User: name, Host: "127.0.0.1", Port: port}}
	dialogs := sipgo.NewDialogClientCache(client, contact)
	incoming := sipgo.NewDialogServerCache(client, contact)
	offers := make(chan offered, 4)
	server.OnInvite(func(req *sip.Request, tx sip.ServerTransaction) {
		session, err := incoming.ReadInvite(req, tx)
		if err != nil {
			tx.Respond(sip.NewResponseFromRequest(req, sip.StatusBadRequest, "Bad Request", nil))
			return
		}
		o := offered{session: session, req: req, done: make(chan struct{})}
		select {
		case offers <- o:
			<-o.done
		case <-time.After(5 * time.Second):
			session.Respond(sip.StatusTemporarilyUnavailable, "Temporarily Unavailable", nil)
		}
	})
	server.OnAck(func(req *sip.Request, tx sip.ServerTransaction) { incoming.ReadAck(req, tx) })
	server.OnBye(func(req *sip.Request, tx sip.ServerTransaction) {
		if incoming.ReadBye(req, tx) == nil || dialogs.ReadBye(req, tx) == nil {
			return
		}
		tx.Respond(sip.NewResponseFromRequest(req, sip.StatusCallTransactionDoesNotExists, "Call/Transaction Does Not Exist", nil))
	})
	go server.ServeUDP(conn)
	t.Cleanup(func() {
		ua.Close()
		conn.Close()
	})
	ready(t, ua, conn)
	return &trunk{client: client, dialogs: dialogs, incoming: incoming, offers: offers, contact: contact, gateway: gw}
}

func (tr *trunk) registerAs(t *testing.T, user, password string, expires int) *sip.Response {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	aor := sip.Uri{Scheme: "sip", User: user, Host: tr.gateway.Host, Port: tr.gateway.Port}
	req := sip.NewRequest(sip.REGISTER, sip.Uri{Scheme: "sip", Host: tr.gateway.Host, Port: tr.gateway.Port})
	from := &sip.FromHeader{Address: aor, Params: sip.NewParams()}
	from.Params.Add("tag", sip.GenerateTagN(16))
	req.AppendHeader(from)
	req.AppendHeader(&sip.ToHeader{Address: aor, Params: sip.NewParams()})
	req.AppendHeader(tr.contact.Clone())
	req.AppendHeader(sip.NewHeader("Expires", decimalInt(expires)))
	res, err := tr.client.Do(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	if res.StatusCode == sip.StatusUnauthorized {
		if res, err = tr.client.DoDigestAuth(ctx, req, res, sipgo.DigestAuth{Username: user, Password: password}); err != nil {
			t.Fatal(err)
		}
	}
	return res
}

func decimalInt(n int) string {
	if n == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}

// V1: Cross-member and cross-tenant refusal (no silent fallback on explicit line).
func TestV1RoutingRejectsCrossMemberAndCrossTenant(t *testing.T) {
	dir, err := NewDirectory(
		[]Device{
			{ID: "dev-alice", Tenant: "tenant-a", Trunk: "alice-phone", MaxConcurrent: 1},
			{ID: "dev-bob", Tenant: "tenant-a", Trunk: "bob-phone", MaxConcurrent: 1},
			{ID: "dev-other", Tenant: "tenant-b", Trunk: "other-phone", MaxConcurrent: 1},
		},
		[]Line{
			{ID: "line-alice-personal", Tenant: "tenant-a", DeviceID: "dev-alice", Number: "13800001111", SimSlot: "0", Scope: ScopePersonal, Owner: "alice", Enabled: true},
			{ID: "line-sales-shared", Tenant: "tenant-a", DeviceID: "dev-alice", Number: "13800002222", SimSlot: "1", Scope: ScopeShared, Members: []string{"alice", "bob"}, Enabled: true},
			{ID: "line-bob-personal", Tenant: "tenant-a", DeviceID: "dev-bob", Number: "13900003333", Scope: ScopePersonal, Owner: "bob", Enabled: true},
			{ID: "line-tenant-b", Tenant: "tenant-b", DeviceID: "dev-other", Number: "13700004444", Scope: ScopeShared, Members: []string{"alice", "carol"}, Enabled: true},
		},
	)
	if err != nil {
		t.Fatal(err)
	}

	// Bob explicitly requests Alice's personal line -> ErrForbidden (never falls back to Bob's own line).
	if _, err := dir.OutboundRoutes("tenant-a", "bob", "line-alice-personal"); !errors.Is(err, ErrForbidden) {
		t.Fatalf("bob using alice's personal line got %v, want ErrForbidden", err)
	}
	// Outsider without grants cannot dial with default selection (never steals Alice/Bob personal line).
	if _, err := dir.OutboundRoutes("tenant-a", "outsider", ""); !errors.Is(err, ErrForbidden) {
		t.Fatalf("outsider default dial got %v, want ErrForbidden", err)
	}
	// Tenant A member cannot use Tenant B line even if member ID matches.
	if _, err := dir.OutboundRoutes("tenant-a", "alice", "line-tenant-b"); !errors.Is(err, ErrForbidden) {
		t.Fatalf("cross-tenant explicit line got %v, want ErrForbidden", err)
	}
	// Default ordering for Alice in tenant-a: personal first, then shared, never tenant-b.
	routes, err := dir.OutboundRoutes("tenant-a", "alice", "")
	if err != nil {
		t.Fatalf("alice default routes failed: %v", err)
	}
	if len(routes) != 2 || routes[0].Line.ID != "line-alice-personal" || routes[1].Line.ID != "line-sales-shared" {
		t.Fatalf("unexpected default route order for alice: %+v", routes)
	}
}

// V2 & V5: Dual-SIM single-channel device concurrency lease + X-VSA-SIMSLOT injection + multi-port gateway N concurrency.
func TestV2AndV5DualSIMDeviceLeaseAndSlotHeaders(t *testing.T) {
	dir, err := NewDirectory(
		[]Device{
			{ID: "dev-dual", Tenant: "tenant-a", Trunk: "dual1", MaxConcurrent: 1},
			{ID: "dev-multi", Tenant: "tenant-a", Trunk: "goip2", MaxConcurrent: 2},
		},
		[]Line{
			{ID: "line-sim0", Tenant: "tenant-a", DeviceID: "dev-dual", Number: "13800001111", SimSlot: "0", Scope: ScopePersonal, Owner: "alice", Enabled: true},
			{ID: "line-sim1", Tenant: "tenant-a", DeviceID: "dev-dual", Number: "13800002222", SimSlot: "1", Scope: ScopeShared, Members: []string{"alice", "bob"}, Enabled: true},
			{ID: "line-goip", Tenant: "tenant-a", DeviceID: "dev-multi", Number: "4001001000", Scope: ScopeShared, Members: []string{"alice", "bob", "carol"}, Enabled: true},
		},
	)
	if err != nil {
		t.Fatal(err)
	}

	recs := newFakeRecords()
	d := NewDesk(recs, slog.New(slog.DiscardHandler))
	d.poll = 50 * time.Millisecond
	d.SetDirectory(dir)

	g, err := New(Config{
		Realm:       testRealm,
		Trunks:      map[string]string{"dual1": testPassword, "goip2": testPassword},
		TrunkLimits: dir.DeviceLimits(),
		RingTimeout: 5 * time.Second,
		Logger:      slog.New(slog.DiscardHandler),
	}, d.Incoming)
	if err != nil {
		t.Fatal(err)
	}
	conn, port := listen(t)
	go g.Serve(conn)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(func() {
		cancel()
		g.Close()
		conn.Close()
	})
	ready(t, g.ua, conn)
	d.Attach(g)
	go d.Run(ctx)

	gwURI := sip.Uri{Scheme: "sip", Host: "127.0.0.1", Port: port}
	dualTrunk := newNamedTrunk(t, "dual1", gwURI)
	if res := dualTrunk.registerAs(t, "dual1", testPassword, 300); res.StatusCode != sip.StatusOK {
		t.Fatalf("dual1 register failed: %d", res.StatusCode)
	}

	// Call 1: Alice dials on SIM0 (line-sim0) and establishes real two-way WebRTC<->SIP media.
	l1, a1 := newLine(t), newAgent(t)
	recs.put(Record{ID: "CALL-SIM0", Tenant: "tenant-a", State: "ringing", Direction: "outbound", Number: testNumber, Line: "line-sim0", Agent: "alice", Offer: string(a1.offer), CalledAt: time.Now()})
	o1 := dualTrunk.offer(t)
	if h := o1.req.GetHeader(SimSlotHeader); h == nil || strings.TrimSpace(h.Value()) != "0" {
		t.Fatalf("SIM0 invite header %v, want 0", h)
	}
	if err := o1.session.RespondSDP(l1.sdp()); err != nil {
		t.Fatal(err)
	}
	conn1 := recs.wait(t, "CALL-SIM0 connected", func(r Record) bool { return r.ID == "CALL-SIM0" && r.State == "connected" && r.Answer != "" })
	a1.accept(t, []byte(conn1.Answer))
	talk(t, a1, l1, mediaOf(t, o1.req.Body()))

	// Call 2: While SIM0 is active on dev-dual (maxConcurrent=1), Bob dials SIM1 -> must get busy!
	a2 := newAgent(t)
	recs.put(Record{ID: "CALL-SIM1-BUSY", Tenant: "tenant-a", State: "ringing", Direction: "outbound", Number: testNumber, Line: "line-sim1", Agent: "bob", Offer: string(a2.offer), CalledAt: time.Now()})
	recs.wait(t, "CALL-SIM1-BUSY missed:busy", func(r Record) bool { return r.ID == "CALL-SIM1-BUSY" && r.State == "missed:busy" })

	// End Call 1 -> device lease released immediately.
	recs.change("CALL-SIM0", func(r *Record) { r.Ended = true })
	recs.wait(t, "CALL-SIM0 completed", func(r Record) bool { return r.ID == "CALL-SIM0" && r.State == "completed" })

	// Call 3: Bob retries SIM1 -> succeeds with X-VSA-SIMSLOT: 1 (no slot pollution).
	l3, a3 := newLine(t), newAgent(t)
	recs.put(Record{ID: "CALL-SIM1-OK", Tenant: "tenant-a", State: "ringing", Direction: "outbound", Number: testNumber, Line: "line-sim1", Agent: "bob", Offer: string(a3.offer), CalledAt: time.Now()})
	o3 := dualTrunk.offer(t)
	if h := o3.req.GetHeader(SimSlotHeader); h == nil || strings.TrimSpace(h.Value()) != "1" {
		t.Fatalf("SIM1 invite header %v, want 1", h)
	}
	if err := o3.session.RespondSDP(l3.sdp()); err != nil {
		t.Fatal(err)
	}
	conn3 := recs.wait(t, "CALL-SIM1-OK connected", func(r Record) bool { return r.ID == "CALL-SIM1-OK" && r.State == "connected" && r.Answer != "" })
	a3.accept(t, []byte(conn3.Answer))
	talk(t, a3, l3, mediaOf(t, o3.req.Body()))
	recs.change("CALL-SIM1-OK", func(r *Record) { r.Ended = true })
	recs.wait(t, "CALL-SIM1-OK completed", func(r Record) bool { return r.ID == "CALL-SIM1-OK" && r.State == "completed" })

	// Multi-port gateway (maxConcurrent=2) allows 2 concurrent calls and refuses the 3rd with ErrBusy.
	goipTrunk := newNamedTrunk(t, "goip2", gwURI)
	if res := goipTrunk.registerAs(t, "goip2", testPassword, 300); res.StatusCode != sip.StatusOK {
		t.Fatalf("goip2 register failed: %d", res.StatusCode)
	}
	goipCalls := make([]*Call, 0, 2)
	for i := 0; i < 2; i++ {
		answered := make(chan struct{})
		go func() {
			o := goipTrunk.offer(t)
			_ = o.session.RespondSDP(answer)
			close(answered)
		}()
		c, dialErr := g.Dial(ctx, DialRequest{Trunk: "goip2", Number: testNumber, Offer: offer})
		if dialErr != nil {
			t.Fatalf("call %d on goip2 (maxConcurrent=2) failed: %v", i+1, dialErr)
		}
		<-answered
		goipCalls = append(goipCalls, c)
	}
	if _, thirdErr := g.Dial(ctx, DialRequest{Trunk: "goip2", Number: testNumber, Offer: offer}); !errors.Is(thirdErr, ErrBusy) {
		t.Fatalf("3rd concurrent call on maxConcurrent=2 got %v, want ErrBusy", thirdErr)
	}
	for _, c := range goipCalls {
		_ = c.Hangup(ctx)
	}
}

// V3: Offline / reconnect visibility via /healthz & /status without leaking secrets.
func TestV3OfflineReconnectAndRedactedStatus(t *testing.T) {
	dir, err := NewDirectory(
		[]Device{{ID: "dev-1", Tenant: "tenant-a", Trunk: testTrunk, MaxConcurrent: 1}},
		[]Line{{ID: "line-1", Tenant: "tenant-a", DeviceID: "dev-1", Number: "13800001111", Scope: ScopePersonal, Owner: "alice", Enabled: true}},
	)
	if err != nil {
		t.Fatal(err)
	}
	g, gw, _ := startGateway(t, 5*time.Second)
	g.SetTrunkLimits(dir.DeviceLimits())
	handler := StatusHandler(g, dir)

	checkStatus := func(wantOnline bool) {
		t.Helper()
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/status", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("/status returned %d", rec.Code)
		}
		raw := rec.Body.String()
		if strings.Contains(raw, testPassword) {
			t.Fatalf("/status leaked SIP password: %s", raw)
		}
		var snap StatusSnapshot
		if err := json.Unmarshal([]byte(raw), &snap); err != nil {
			t.Fatal(err)
		}
		if len(snap.Devices) != 1 || snap.Devices[0].Online != wantOnline {
			t.Fatalf("devices=%+v, want online=%v", snap.Devices, wantOnline)
		}
		if len(snap.Lines) != 1 || snap.Lines[0].Online != wantOnline {
			t.Fatalf("lines=%+v, want online=%v", snap.Lines, wantOnline)
		}
	}

	// /healthz always returns ok.
	hrec := httptest.NewRecorder()
	handler.ServeHTTP(hrec, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if hrec.Code != http.StatusOK || !strings.Contains(hrec.Body.String(), `"ok"`) {
		t.Fatalf("/healthz unexpected: %d %s", hrec.Code, hrec.Body.String())
	}

	// Initially offline.
	checkStatus(false)

	// Register -> online.
	tr := newTrunk(t, gw)
	if res := tr.register(t, testPassword, 300); res.StatusCode != sip.StatusOK {
		t.Fatalf("register failed: %d", res.StatusCode)
	}
	checkStatus(true)

	// Unregister -> offline again.
	if res := tr.register(t, testPassword, 0); res.StatusCode != sip.StatusOK {
		t.Fatalf("unregister failed: %d", res.StatusCode)
	}
	checkStatus(false)

	// Re-register -> online again.
	if res := tr.register(t, testPassword, 300); res.StatusCode != sip.StatusOK {
		t.Fatalf("re-register failed: %d", res.StatusCode)
	}
	checkStatus(true)
}

// V4: Inbound privacy (personal private call never enters pool; personal business call never widens;
// shared line filters candidates before applying CRM owner preference).
func TestV4InboundPrivacyAndAuthorizedCandidates(t *testing.T) {
	dir, err := NewDirectory(
		[]Device{{ID: "dev-1", Tenant: "tenant-a", Trunk: testTrunk, MaxConcurrent: 1}},
		[]Line{
			{ID: "line-priv", Tenant: "tenant-a", DeviceID: "dev-1", SimSlot: "0", Scope: ScopePersonal, Owner: "alice", Enabled: true, AllowInboundBusiness: false},
			{ID: "line-pers-biz", Tenant: "tenant-a", DeviceID: "dev-1", SimSlot: "1", Scope: ScopePersonal, Owner: "alice", Enabled: true, AllowInboundBusiness: true},
			{ID: "line-shared", Tenant: "tenant-a", DeviceID: "dev-1", SimSlot: "2", Scope: ScopeShared, Members: []string{"alice", "bob"}, Enabled: true},
		},
	)
	if err != nil {
		t.Fatal(err)
	}

	// 1. Personal private line (SIM0): must NOT create any platform call record.
	recs, tr := deskGateway(t, func(d *Desk, f *fakeRecords) {
		d.PreferFor(200 * time.Millisecond)
		d.SetDirectory(dir)
		f.party = Party{Contact: "C1", Owner: "outsider"}
	})
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	recipient := sip.Uri{Scheme: "sip", User: "100", Host: tr.gateway.Host, Port: tr.gateway.Port}
	sPriv, err := tr.dialogs.Invite(ctx, recipient, offer,
		sip.NewHeader("Content-Type", "application/sdp"),
		sip.NewHeader("P-Asserted-Identity", "<tel:"+testCaller+">"),
		sip.NewHeader(SimSlotHeader, "0"))
	if err != nil {
		t.Fatal(err)
	}
	if err := sPriv.WaitAnswer(ctx, answerOptions(testPassword, nil)); err == nil {
		t.Fatal("private personal call should not be answered by platform pool")
	}
	recs.mu.Lock()
	count := len(recs.recs)
	recs.mu.Unlock()
	if count != 0 {
		t.Fatalf("private personal call leaked %d record(s) into platform", count)
	}

	// 2. Personal business-authorized line (SIM1): rings only owner, never widens after prefer timeout.
	ringCtx, hangUp := context.WithCancel(ctx)
	sBiz, err := tr.dialogs.Invite(ringCtx, recipient, offer,
		sip.NewHeader("Content-Type", "application/sdp"),
		sip.NewHeader("P-Asserted-Identity", "<tel:"+testCaller+">"),
		sip.NewHeader(SimSlotHeader, "1"))
	if err != nil {
		t.Fatal(err)
	}
	waited := make(chan error, 1)
	go func() { waited <- sBiz.WaitAnswer(ringCtx, answerOptions(testPassword, nil)) }()
	bizRec := recs.wait(t, "personal business ringing", func(r Record) bool { return r.Direction == "inbound" && r.Preferred == "alice" })
	time.Sleep(400 * time.Millisecond)
	gotBiz, _ := recs.Read(ctx, bizRec.ID)
	if gotBiz.Widened {
		t.Fatal("personal business call widened to company pool")
	}
	hangUp()
	<-waited

	// 3. Shared line (SIM2): CRM owner is "outsider" (not in Members) -> Preferred must be empty.
	decUnauthorizedOwner := dir.DecideInbound(testTrunk, "2", "", "outsider")
	if !decUnauthorizedOwner.Matched || decUnauthorizedOwner.Preferred != "" || decUnauthorizedOwner.CanWiden {
		t.Fatalf("unauthorized CRM owner should not become preferred: %+v", decUnauthorizedOwner)
	}
	// When CRM owner is "bob" (in Members) -> Preferred is "bob" and CanWiden is true within Members.
	decAuthorizedOwner := dir.DecideInbound(testTrunk, "2", "", "bob")
	if !decAuthorizedOwner.Matched || decAuthorizedOwner.Preferred != "bob" || !decAuthorizedOwner.CanWiden || len(decAuthorizedOwner.Candidates) != 2 {
		t.Fatalf("authorized CRM owner decision unexpected: %+v", decAuthorizedOwner)
	}
}
