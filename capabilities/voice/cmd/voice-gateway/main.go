package main

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"maps"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"platformvoice/gateway"
	"platformvoice/records"
	"platformvoice/transcribe"
)

type settings struct {
	Realm        string                          `json:"realm"`
	PublicIP     string                          `json:"publicIp"`
	ICEServers   []string                        `json:"iceServers"`
	Trunks       map[string]string               `json:"trunks"`
	Dialing      map[string]gateway.TrunkDialing `json:"dialing"`
	Devices      []gateway.Device                `json:"devices"`
	Lines        []gateway.Line                  `json:"lines"`
	DialPrefixes []string                        `json:"dialPrefixes"`
	RingSeconds  int                             `json:"ringSeconds"`
	Owners       []records.Owner                 `json:"owners"`
	PreferSecs   int                             `json:"preferSeconds"`
}

type options struct {
	addr, host, statusAddr, config string
	tlsAddr, tlsCert, tlsKey       string
	publicIP, stun, controlToken   string
	platform, tenant, cred         string
	recordDir                      string
	asrURL, asrKey, asrModel       string
	llmURL, llmKey, llmModel       string
}

func main() {
	var o options
	flag.StringVar(&o.addr, "addr", "0.0.0.0:5060", "UDP address to listen on")
	flag.StringVar(&o.host, "host", "", "address the trunks and browsers reach the gateway at; required when listening on all interfaces")
	flag.StringVar(&o.tlsAddr, "tls-addr", "", "optional TLS (SIPS) TCP address to listen on, e.g. 0.0.0.0:5061")
	flag.StringVar(&o.tlsCert, "tls-cert", "", "PEM certificate file for -tls-addr")
	flag.StringVar(&o.tlsKey, "tls-key", "", "PEM private key file for -tls-addr")
	flag.StringVar(&o.publicIP, "public-ip", "", "optional public NAT 1:1 IP advertised in WebRTC ICE candidates")
	flag.StringVar(&o.stun, "stun", "", "optional comma-separated STUN/TURN URLs, e.g. stun:stun.l.google.com:19302")
	flag.StringVar(&o.statusAddr, "status-addr", "", "optional HTTP address exposing /healthz, /status and /v1/voice/* control endpoints")
	flag.StringVar(&o.controlToken, "control-token", "", "optional bearer token required for /v1/voice/* control endpoints")
	flag.StringVar(&o.config, "config", "", "JSON file with the realm, the trunk accounts and the ring time")
	flag.StringVar(&o.platform, "platform", "", "the platform's address, e.g. http://127.0.0.1:18511; without it every call is answered 480")
	flag.StringVar(&o.tenant, "tenant", "", "the tenant whose phone app records the calls")
	flag.StringVar(&o.cred, "token-file", "", "file holding the access token of the gateway's member, who holds the phone app's gateway role; read again on every request")
	flag.StringVar(&o.recordDir, "record-dir", "", "optional directory to save stereo PCMU call recordings (.wav)")
	flag.StringVar(&o.asrURL, "asr-url", "", "optional OpenAI-compatible ASR base URL, e.g. http://192.168.31.59:8090/v1")
	flag.StringVar(&o.asrKey, "asr-key", "", "optional bearer key for -asr-url")
	flag.StringVar(&o.asrModel, "asr-model", "sensevoice-small", "ASR model ID on -asr-url")
	flag.StringVar(&o.llmURL, "llm-url", "", "optional OpenAI-compatible LLM base URL for call summary, e.g. http://127.0.0.1:3425/v1")
	flag.StringVar(&o.llmKey, "llm-key", "", "optional bearer key for -llm-url")
	flag.StringVar(&o.llmModel, "llm-model", "", "optional LLM model ID for call summary")
	flag.Parse()
	logger := slog.New(slog.NewJSONHandler(os.Stderr, nil))
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, logger, o); err != nil {
		logger.Error("voice gateway stopped", "error", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, logger *slog.Logger, o options) error {
	if o.config == "" {
		return errors.New("-config is required")
	}
	raw, err := os.ReadFile(o.config)
	if err != nil {
		return fmt.Errorf("read %s: %w", o.config, err)
	}
	var s settings
	if err := json.Unmarshal(raw, &s); err != nil {
		return fmt.Errorf("parse %s: %w", o.config, err)
	}
	dir, err := gateway.NewDirectory(s.Devices, s.Lines)
	if err != nil {
		return err
	}
	trunkLimits := dir.DeviceLimits()

	publicIP := strings.TrimSpace(o.publicIP)
	if publicIP == "" {
		publicIP = strings.TrimSpace(s.PublicIP)
	}
	iceServers := append([]string(nil), s.ICEServers...)
	if strings.TrimSpace(o.stun) != "" {
		for _, part := range strings.Split(o.stun, ",") {
			if part = strings.TrimSpace(part); part != "" {
				iceServers = append(iceServers, part)
			}
		}
	}

	onCall := func(c *gateway.Call) {
		if err := c.Unavailable(context.Background()); err != nil && !errors.Is(err, gateway.ErrDecided) {
			logger.Warn("could not refuse the call", "call", c.ID, "error", err)
		}
	}
	intelStore := gateway.NewIntelligenceStore()
	asrURL := strings.TrimSpace(o.asrURL)
	if asrURL == "" {
		asrURL = strings.TrimSpace(os.Getenv("PLATFORM_VOICE_ASR_URL"))
	}
	asrKey := strings.TrimSpace(o.asrKey)
	if asrKey == "" {
		asrKey = strings.TrimSpace(os.Getenv("PLATFORM_VOICE_ASR_KEY"))
	}
	llmURL := strings.TrimSpace(o.llmURL)
	if llmURL == "" {
		llmURL = strings.TrimSpace(os.Getenv("PLATFORM_VOICE_LLM_URL"))
	}
	llmKey := strings.TrimSpace(o.llmKey)
	if llmKey == "" {
		llmKey = strings.TrimSpace(os.Getenv("PLATFORM_VOICE_LLM_KEY"))
	}
	llmModel := strings.TrimSpace(o.llmModel)
	if llmModel == "" {
		llmModel = strings.TrimSpace(os.Getenv("PLATFORM_VOICE_LLM_MODEL"))
	}
	pipeCfg := transcribe.Config{
		ASRBaseURL: asrURL, ASRAPIKey: asrKey, ASRModel: o.asrModel,
		LLMBaseURL: llmURL, LLMAPIKey: llmKey, LLMModel: llmModel,
	}
	if o.platform != "" && o.tenant != "" && o.cred != "" {
		pipeCfg.PlatformBaseURL = o.platform
		pipeCfg.PlatformTenant = o.tenant
		pipeCfg.PlatformToken = tokenFrom(o.cred)
	}
	pipeline := transcribe.NewPipeline(pipeCfg)
	if intelStore.Captions != nil {
		intelStore.Captions.SetOnPublish(func(evt gateway.CaptionEvent) {
			pctx, cancel := context.WithTimeout(ctx, 5*time.Second)
			defer cancel()
			_ = pipeline.PushConversationUtterance(pctx, evt.CallID, evt.Speaker, evt.Text)
		})
	}
	var desk *gateway.Desk
	var client *records.Client
	if o.platform != "" {
		if o.tenant == "" || o.cred == "" {
			return errors.New("-platform needs -tenant and -token-file")
		}
		client = records.New(o.platform, o.tenant, tokenFrom(o.cred), logger)
		client.OwnedBy(s.Owners)
		desk = gateway.NewDesk(client, logger)
		desk.PreferFor(time.Duration(s.PreferSecs) * time.Second)
		desk.SetIntelligence(intelStore, pipeline)
		if len(s.Devices) > 0 || len(s.Lines) > 0 || o.statusAddr != "" {
			desk.SetDirectory(dir)
		}
		onCall = desk.Incoming
		go client.Follow(ctx)
	}
	g, err := gateway.New(gateway.Config{
		Realm: s.Realm, Host: o.host, PublicIP: publicIP, ICEServers: iceServers, RecordDir: strings.TrimSpace(o.recordDir), Captions: intelStore.Captions, CaptionPipeline: pipeline,
		Trunks: s.Trunks, Dialing: s.Dialing, TrunkLimits: trunkLimits,
		DialPrefixes: s.DialPrefixes, RingTimeout: time.Duration(s.RingSeconds) * time.Second, Logger: logger,
	}, onCall)
	if err != nil {
		return err
	}
	conn, err := net.ListenPacket("udp", o.addr)
	if err != nil {
		g.Close()
		return err
	}

	transport := "udp"
	var tlsLn net.Listener
	if o.tlsAddr != "" {
		if o.tlsCert == "" || o.tlsKey == "" {
			g.Close()
			conn.Close()
			return errors.New("-tls-addr requires -tls-cert and -tls-key")
		}
		cert, err := tls.LoadX509KeyPair(o.tlsCert, o.tlsKey)
		if err != nil {
			g.Close()
			conn.Close()
			return fmt.Errorf("load TLS certificate: %w", err)
		}
		tlsLn, err = tls.Listen("tcp", o.tlsAddr, &tls.Config{
			Certificates: []tls.Certificate{cert},
			MinVersion:   tls.VersionTLS12,
		})
		if err != nil {
			g.Close()
			conn.Close()
			return fmt.Errorf("listen TLS %s: %w", o.tlsAddr, err)
		}
		transport = "tls"
		go func() {
			if err := g.ServeTLS(tlsLn); err != nil && ctx.Err() == nil {
				logger.Warn("TLS listener stopped", "error", err)
			}
		}()
	}

	if o.statusAddr != "" {
		statusLn, err := net.Listen("tcp", o.statusAddr)
		if err != nil {
			if tlsLn != nil {
				tlsLn.Close()
			}
			g.Close()
			conn.Close()
			return fmt.Errorf("listen status %s: %w", o.statusAddr, err)
		}
		controlToken := strings.TrimSpace(o.controlToken)
		if controlToken == "" {
			controlToken = strings.TrimSpace(os.Getenv("PLATFORM_VOICE_CONTROL_TOKEN"))
		}
		pairServer := ""
		if o.host != "" {
			_, port, _ := net.SplitHostPort(o.addr)
			if o.tlsAddr != "" {
				_, tlsPort, _ := net.SplitHostPort(o.tlsAddr)
				if tlsPort != "" {
					port = tlsPort
				}
			}
			if port != "" {
				pairServer = net.JoinHostPort(o.host, port)
			}
		}
		pm := gateway.NewPairingManager(g, dir, pairServer, transport)
		srv := &http.Server{Handler: gateway.ControlHandlerWithIntelligence(g, dir, pm, intelStore, controlToken), ReadHeaderTimeout: 5 * time.Second}
		logger.Info("voice gateway control listening", "address", statusLn.Addr().String(), "transport", transport)
		go func() {
			if err := srv.Serve(statusLn); err != nil && !errors.Is(err, http.ErrServerClosed) {
				logger.Warn("control server stopped", "error", err)
			}
		}()
		go func() {
			<-ctx.Done()
			shutCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			_ = srv.Shutdown(shutCtx)
		}()
	}
	if desk != nil {
		desk.Attach(g)
		go desk.Run(ctx)
		go followLines(ctx, client, g, s, logger)
	}
	go func() {
		<-ctx.Done()
		if tlsLn != nil {
			tlsLn.Close()
		}
		g.Close()
		conn.Close()
	}()
	if err := g.Serve(conn); err != nil && ctx.Err() == nil {
		return err
	}
	return nil
}

// followLines keeps the gateway's trunk accounts in step with the phone lines on the
// platform. Lines from the config file stay; a line on the platform with the same
// account replaces the file's. A failed read keeps the accounts the gateway has.
func followLines(ctx context.Context, client *records.Client, g *gateway.Gateway, s settings, logger *slog.Logger) {
	apply := func() {
		read, cancel := context.WithTimeout(ctx, 15*time.Second)
		trunks, dialing, err := client.Lines(read)
		cancel()
		if err != nil {
			logger.Warn("could not read the phone lines", "error", err)
			return
		}
		merged, settings := maps.Clone(s.Trunks), maps.Clone(s.Dialing)
		if merged == nil {
			merged = map[string]string{}
		}
		if settings == nil {
			settings = map[string]gateway.TrunkDialing{}
		}
		for account, password := range trunks {
			merged[account] = password
			delete(settings, account)
		}
		maps.Copy(settings, dialing)
		if err := g.SetTrunks(merged, settings); err != nil {
			logger.Warn("the phone lines on the platform cannot be used", "error", err)
		}
	}
	apply()
	tick := time.NewTicker(time.Minute)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-client.LineChanges():
		case <-tick.C:
		}
		apply()
	}
}

func tokenFrom(path string) func() (string, error) {
	return func() (string, error) {
		raw, err := os.ReadFile(path)
		if err != nil {
			return "", fmt.Errorf("read the gateway's token: %w", err)
		}
		token := strings.TrimSpace(string(raw))
		if token == "" {
			return "", fmt.Errorf("%s holds no token", path)
		}
		return token, nil
	}
}
