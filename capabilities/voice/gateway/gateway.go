package gateway

import (
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/emiago/sipgo"
	"github.com/emiago/sipgo/sip"
	"platformvoice/transcribe"
)

const (
	defaultRingTimeout = 45 * time.Second
	defaultExpires     = 3600
	minExpires         = 60
)

type Config struct {
	Realm           string
	Host            string
	PublicIP        string
	ICEServers      []string
	RecordDir       string
	Captions        *CaptionHub
	CaptionPipeline *transcribe.Pipeline
	Trunks          map[string]string
	Dialing         map[string]TrunkDialing
	TrunkLimits     map[string]int
	DialPrefixes    []string
	RingTimeout     time.Duration
	Logger          *slog.Logger
}

// TrunkDialing is how a trunk wants to be told what to dial, for trunks that do not read
// the number from the Request-URI alone: a header that repeats the number, and fixed
// headers sent with every call, such as the SIM slot a phone should dial from.
type TrunkDialing struct {
	NumberHeader string            `json:"numberHeader"`
	Headers      map[string]string `json:"headers"`
}

// reservedHeaders are the headers the gateway writes itself; a trunk's dialing
// settings cannot replace them.
var reservedHeaders = []string{"via", "from", "to", "call-id", "cseq", "contact", "content-type", "content-length", "max-forwards", "route", "record-route", "authorization", "proxy-authorization"}

func (d TrunkDialing) check(trunk string) error {
	names := []string{}
	if d.NumberHeader != "" {
		names = append(names, d.NumberHeader)
	}
	for name, value := range d.Headers {
		if strings.ContainsAny(value, "\r\n") {
			return fmt.Errorf("voice gateway: trunk %s: header %s has a line break", trunk, name)
		}
		names = append(names, name)
	}
	for _, name := range names {
		if !headerName(name) {
			return fmt.Errorf("voice gateway: trunk %s: %q is not a header name", trunk, name)
		}
		if slices.Contains(reservedHeaders, strings.ToLower(name)) {
			return fmt.Errorf("voice gateway: trunk %s: the gateway writes %s itself", trunk, name)
		}
	}
	return nil
}

func headerName(name string) bool {
	if name == "" {
		return false
	}
	for _, r := range name {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("-.!%*_+`'~", r)) {
			return false
		}
	}
	return true
}

type Registration struct {
	Trunk   string
	Contact string
	Source  string
	Expires time.Time
}

type Gateway struct {
	cfg        Config
	log        *slog.Logger
	now        func() time.Time
	auth       *authenticator
	ua         *sipgo.UserAgent
	server     *sipgo.Server
	dialogs    *sipgo.DialogServerCache
	outgoing   *sipgo.DialogClientCache
	onCall     func(*Call)
	mu         sync.Mutex
	regs       map[string]Registration
	active     map[string]map[*Call]struct{}
	limits     map[string]int
	health     map[string]trunkHealth
	listenAddr string
	media      net.IP
}

type trunkHealth struct {
	EverRegistered   bool
	LastRegisteredAt time.Time
	LastAuthFailure  time.Time
	AuthFailures     int
}

func New(cfg Config, onCall func(*Call)) (*Gateway, error) {
	if cfg.Realm == "" {
		return nil, errors.New("voice gateway: a realm is required")
	}
	if onCall == nil {
		return nil, errors.New("voice gateway: a call handler is required")
	}
	if err := checkTrunks(cfg.Trunks, cfg.Dialing); err != nil {
		return nil, err
	}
	if cfg.RingTimeout <= 0 {
		cfg.RingTimeout = defaultRingTimeout
	}
	log := cfg.Logger
	if log == nil {
		log = slog.Default()
	}
	ua, err := sipgo.NewUA(sipgo.WithUserAgent("platform-voice"))
	if err != nil {
		return nil, fmt.Errorf("voice gateway: user agent: %w", err)
	}
	server, err := sipgo.NewServer(ua)
	if err != nil {
		ua.Close()
		return nil, fmt.Errorf("voice gateway: server: %w", err)
	}
	g := &Gateway{cfg: cfg, log: log, now: time.Now, ua: ua, server: server, onCall: onCall, regs: map[string]Registration{}, active: map[string]map[*Call]struct{}{}, limits: maps.Clone(cfg.TrunkLimits), health: map[string]trunkHealth{}}
	if g.limits == nil {
		g.limits = map[string]int{}
	}
	g.cfg.Trunks, g.cfg.Dialing = maps.Clone(cfg.Trunks), maps.Clone(cfg.Dialing)
	g.auth = newAuthenticator(cfg.Realm, g.cfg.Trunks, func() time.Time { return g.now() })
	server.OnRegister(g.register)
	server.OnInvite(g.invite)
	server.OnAck(g.ack)
	server.OnBye(g.bye)
	server.OnOptions(g.options)
	return g, nil
}

func checkTrunks(trunks map[string]string, dialing map[string]TrunkDialing) error {
	for trunk, password := range trunks {
		if !headerName(trunk) || password == "" {
			return fmt.Errorf("voice gateway: trunk %q needs a plain account name and a password", trunk)
		}
	}
	for trunk, d := range dialing {
		if _, ok := trunks[trunk]; !ok {
			return fmt.Errorf("voice gateway: dialing settings for %s, which has no account", trunk)
		}
		if err := d.check(trunk); err != nil {
			return err
		}
	}
	return nil
}

// SetTrunks replaces the trunk accounts and their dialing settings while the gateway
// runs. A trunk that is gone or has a new password loses its registration and must
// register again; calls already on a line go on until they end.
func (g *Gateway) SetTrunks(trunks map[string]string, dialing map[string]TrunkDialing) error {
	if err := checkTrunks(trunks, dialing); err != nil {
		return err
	}
	trunks, dialing = maps.Clone(trunks), maps.Clone(dialing)
	g.mu.Lock()
	old := g.cfg.Trunks
	g.cfg.Trunks, g.cfg.Dialing = trunks, dialing
	for trunk := range g.regs {
		if password, ok := trunks[trunk]; !ok || password != old[trunk] {
			delete(g.regs, trunk)
		}
	}
	g.mu.Unlock()
	g.auth.set(trunks)
	g.log.Info("trunk accounts updated", "trunks", len(trunks))
	return nil
}

// SetTrunkLimits updates per-device concurrency limits keyed by SIP trunk.
func (g *Gateway) SetTrunkLimits(limits map[string]int) {
	g.mu.Lock()
	g.limits = maps.Clone(limits)
	if g.limits == nil {
		g.limits = map[string]int{}
	}
	g.mu.Unlock()
}

func (g *Gateway) limitFor(trunk string) int {
	if n := g.limits[trunk]; n > 0 {
		return n
	}
	return 1
}

func (g *Gateway) ActiveCount(trunk string) int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return len(g.active[trunk])
}

func (g *Gateway) dialingFor(trunk string) TrunkDialing {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.cfg.Dialing[trunk]
}

func (g *Gateway) Serve(conn net.PacketConn) error {
	host, portText, err := net.SplitHostPort(conn.LocalAddr().String())
	if err != nil {
		return fmt.Errorf("voice gateway: listen address: %w", err)
	}
	port, err := strconv.Atoi(portText)
	if err != nil {
		return fmt.Errorf("voice gateway: listen port: %w", err)
	}
	if g.cfg.Host != "" {
		host = g.cfg.Host
	}
	if ip := net.ParseIP(host); ip != nil && ip.IsUnspecified() {
		return errors.New("voice gateway: listening on all interfaces needs the address trunks reach the gateway at")
	}
	client, err := sipgo.NewClient(g.ua, sipgo.WithClientConnectionAddr(conn.LocalAddr().String()), sipgo.WithClientHostname(host), sipgo.WithClientPort(port))
	if err != nil {
		return fmt.Errorf("voice gateway: client: %w", err)
	}
	contact := sip.ContactHeader{Address: sip.Uri{Scheme: "sip", User: gatewayUser, Host: host, Port: port}}
	g.mu.Lock()
	g.dialogs, g.outgoing = sipgo.NewDialogServerCache(client, contact), sipgo.NewDialogClientCache(client, contact)
	g.listenAddr = net.JoinHostPort(host, portText)
	g.media = mediaAddress(host)
	trunks := len(g.cfg.Trunks)
	g.mu.Unlock()
	g.log.Info("voice gateway listening", "address", net.JoinHostPort(host, portText), "realm", g.cfg.Realm, "trunks", trunks)
	return g.server.ServeUDP(conn)
}

// ServeTLS listens for SIP over TLS (SIPS) connections alongside UDP.
func (g *Gateway) ServeTLS(ln net.Listener) error {
	g.log.Info("voice gateway TLS listening", "address", ln.Addr().String(), "realm", g.cfg.Realm)
	return g.server.ServeTLS(ln)
}

func (g *Gateway) Close() error { return g.ua.Close() }

func (g *Gateway) Registrations() []Registration {
	g.mu.Lock()
	defer g.mu.Unlock()
	now := g.now()
	out := make([]Registration, 0, len(g.regs))
	for trunk, reg := range g.regs {
		if !now.Before(reg.Expires) {
			delete(g.regs, trunk)
			continue
		}
		out = append(out, reg)
	}
	slices.SortFunc(out, func(a, b Registration) int { return strings.Compare(a.Trunk, b.Trunk) })
	return out
}

func (g *Gateway) registration(trunk string) (Registration, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	reg, ok := g.regs[trunk]
	return reg, ok && g.now().Before(reg.Expires)
}

func (g *Gateway) claim(c *Call) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	set := g.active[c.Trunk]
	if len(set) >= g.limitFor(c.Trunk) {
		return false
	}
	if set == nil {
		set = map[*Call]struct{}{}
		g.active[c.Trunk] = set
	}
	set[c] = struct{}{}
	c.onEnd = func() {
		g.mu.Lock()
		defer g.mu.Unlock()
		if cur := g.active[c.Trunk]; cur != nil {
			delete(cur, c)
			if len(cur) == 0 {
				delete(g.active, c.Trunk)
			}
		}
	}
	return true
}

func (g *Gateway) noteAuthFailure(req *sip.Request) {
	from := req.From()
	if from == nil || from.Address.User == "" {
		return
	}
	user := from.Address.User
	g.mu.Lock()
	h := g.health[user]
	h.AuthFailures++
	h.LastAuthFailure = g.now()
	g.health[user] = h
	g.mu.Unlock()
}

func (g *Gateway) register(req *sip.Request, tx sip.ServerTransaction) {
	trunk, v := g.auth.check(req)
	if v != allowed {
		if v == forbidden {
			g.noteAuthFailure(req)
		}
		g.auth.refuse(req, tx, v)
		return
	}
	contact := req.Contact()
	expires := requestedExpiry(req, contact)
	res := sip.NewResponseFromRequest(req, sip.StatusOK, "OK", nil)
	switch {
	case contact == nil:
	case contact.Address.Wildcard || expires == 0:
		g.mu.Lock()
		delete(g.regs, trunk)
		g.mu.Unlock()
		g.log.Info("trunk unregistered", "trunk", trunk)
	case expires < minExpires:
		res = sip.NewResponseFromRequest(req, sip.StatusIntervalToBrief, "Interval Too Brief", nil)
		res.AppendHeader(sip.NewHeader("Min-Expires", strconv.Itoa(minExpires)))
	default:
		expires = min(expires, defaultExpires)
		address := contact.Address.String()
		now := g.now()
		g.mu.Lock()
		g.regs[trunk] = Registration{Trunk: trunk, Contact: address, Source: req.Source(), Expires: now.Add(time.Duration(expires) * time.Second)}
		h := g.health[trunk]
		h.EverRegistered = true
		h.LastRegisteredAt = now
		h.AuthFailures = 0
		g.health[trunk] = h
		g.mu.Unlock()
		res.AppendHeader(sip.NewHeader("Contact", fmt.Sprintf("<%s>;expires=%d", address, expires)))
		res.AppendHeader(sip.NewHeader("Expires", strconv.Itoa(expires)))
		g.log.Info("trunk registered", "trunk", trunk, "source", req.Source(), "expires", expires)
	}
	tx.Respond(res)
}

func requestedExpiry(req *sip.Request, contact *sip.ContactHeader) int {
	if contact != nil {
		if value, ok := contact.Params.Get("expires"); ok {
			if n, err := strconv.Atoi(value); err == nil && n >= 0 {
				return n
			}
		}
	}
	if h := req.GetHeader("Expires"); h != nil {
		if n, err := strconv.Atoi(strings.TrimSpace(h.Value())); err == nil && n >= 0 {
			return n
		}
	}
	return defaultExpires
}

func (g *Gateway) invite(req *sip.Request, tx sip.ServerTransaction) {
	trunk, v := g.auth.check(req)
	if v != allowed {
		if v == forbidden {
			g.noteAuthFailure(req)
		}
		g.auth.refuse(req, tx, v)
		return
	}
	session, err := g.dialogs.ReadInvite(req, tx)
	if err != nil {
		tx.Respond(sip.NewResponseFromRequest(req, sip.StatusBadRequest, "Bad Request", nil))
		return
	}
	number, name := identity(req)
	call := newCall(Inbound, trunk, Ringing)
	call.ID, call.Caller, call.Name, call.Dialed, call.Remote = req.CallID().Value(), number, name, req.Recipient.User, req.Body()
	if h := req.GetHeader(SimSlotHeader); h != nil {
		call.SimSlot = strings.TrimSpace(h.Value())
	}
	call.bye = session.Bye
	g.mu.Lock()
	call.media = g.media
	call.publicIP = g.cfg.PublicIP
	call.iceServers = append([]string(nil), g.cfg.ICEServers...)
	call.recordDir = g.cfg.RecordDir
	call.captions = g.cfg.Captions
	call.captionPipeline = g.cfg.CaptionPipeline
	g.mu.Unlock()
	log := g.log.With("call", call.ID, "trunk", trunk)
	call.log = log
	if !g.claim(call) {
		session.Respond(sip.StatusBusyHere, "Busy Here", nil)
		session.Close()
		log.Info("incoming call refused: the trunk is on another call")
		return
	}
	if err := session.Respond(sip.StatusTrying, "Trying", nil); err == nil {
		err = session.Respond(sip.StatusRinging, "Ringing", nil)
	}
	if err != nil {
		call.settle()
		call.end(Failed)
		session.Close()
		log.Warn("incoming call failed before ringing", "error", err)
		return
	}
	log.Info("incoming call ringing", "caller", redact(number), "dialed", redact(call.Dialed))
	go g.onCall(call)
	timer := time.NewTimer(g.cfg.RingTimeout)
	defer timer.Stop()
	select {
	case d := <-call.decided:
		call.settle()
		if d.answer == nil {
			err := session.Respond(d.code, d.reason, nil)
			call.end(d.cause)
			session.Close()
			d.result <- err
			log.Info("incoming call refused", "status", d.code)
			return
		}
		if err := session.RespondSDP(d.answer); err != nil {
			cause := Failed
			if session.Context().Err() != nil {
				cause = Canceled
			}
			call.end(cause)
			session.Close()
			d.result <- err
			log.Warn("incoming call could not be answered", "error", err)
			return
		}
		call.connect()
		d.result <- nil
		log.Info("incoming call connected")
		go func() {
			<-session.Context().Done()
			session.Close()
			call.end(Completed)
			log.Info("call ended")
		}()
	case <-timer.C:
		call.settle()
		session.Respond(sip.StatusTemporarilyUnavailable, "Temporarily Unavailable", nil)
		call.end(Unanswered)
		session.Close()
		log.Info("incoming call was not answered in time")
	case <-session.Context().Done():
		call.settle()
		call.end(Canceled)
		session.Close()
		log.Info("caller hung up while ringing")
	}
}

func (g *Gateway) ack(req *sip.Request, tx sip.ServerTransaction) {
	g.dialogs.ReadAck(req, tx)
}

func (g *Gateway) bye(req *sip.Request, tx sip.ServerTransaction) {
	if g.dialogs.ReadBye(req, tx) == nil || g.outgoing.ReadBye(req, tx) == nil {
		return
	}
	tx.Respond(sip.NewResponseFromRequest(req, sip.StatusCallTransactionDoesNotExists, "Call/Transaction Does Not Exist", nil))
}

func (g *Gateway) options(req *sip.Request, tx sip.ServerTransaction) {
	res := sip.NewResponseFromRequest(req, sip.StatusOK, "OK", nil)
	res.AppendHeader(sip.NewHeader("Allow", "INVITE, ACK, CANCEL, BYE, OPTIONS, REGISTER"))
	tx.Respond(res)
}
