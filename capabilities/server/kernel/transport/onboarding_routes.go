package transport

import (
	"encoding/json"
	"net/http"

	"platformserver/kernel/protocol"
)

type OnboardingTransport struct {
	Authenticate  func(r *http.Request) (string, bool)
	EmailCode     http.HandlerFunc
	EmailVerify   http.HandlerFunc
	AuthSession   http.HandlerFunc
	Catalog       http.HandlerFunc
	PackageReview http.HandlerFunc
	Create        func(w http.ResponseWriter, r *http.Request, subject string)
	Import        func(w http.ResponseWriter, r *http.Request, subject string)
	DevMailbox    http.HandlerFunc
}

func (o OnboardingTransport) auth(next func(http.ResponseWriter, *http.Request, string)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		subject, ok := o.Authenticate(r)
		if !ok {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnauthorized)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": "Sign in to continue"})
			return
		}
		next(w, r, subject)
	}
}

func (o OnboardingTransport) Register(publicRoute, authRoute func(Route, http.HandlerFunc), mux *http.ServeMux) {
	publicRoute(Route{Pattern: "POST /v1/auth/email/code", Summary: "Send a one-time email verification code for sign-up or sign-in", Body: protocol.EmailCodeRequest{}, Answer: protocol.EmailCodeAnswer{}}, o.EmailCode)
	publicRoute(Route{Pattern: "POST /v1/auth/email/verify", Summary: "Verify a one-time email code and issue a local identity session token", Body: protocol.EmailVerifyRequest{}, Answer: protocol.AuthSession{}}, o.EmailVerify)
	authRoute(Route{Pattern: "GET /v1/auth/session", Summary: "The caller's authenticated account and active workspaces before or after joining a tenant", Answer: protocol.AuthSession{}}, o.AuthSession)
	authRoute(Route{Pattern: "GET /v1/onboarding/packages", Summary: "Available marketplace starter application packages before creating a workspace", Answer: protocol.OnboardingCatalogAnswer{}}, o.auth(func(w http.ResponseWriter, r *http.Request, _ string) { o.Catalog(w, r) }))
	authRoute(Route{Pattern: "POST /v1/onboarding/packages/review", Summary: "Inspect and review a marketplace starter package and its prerequisites before creating a workspace", Body: protocol.OnboardingPackageReviewRequest{}, Answer: protocol.OnboardingPackageReviewAnswer{}}, o.auth(func(w http.ResponseWriter, r *http.Request, _ string) { o.PackageReview(w, r) }))
	authRoute(Route{Pattern: "POST /v1/onboarding/workspaces", Summary: "Idempotently create a workspace, install its starter package and grant administrator access", Body: protocol.CreateWorkspaceRequest{}, Answer: protocol.CreateWorkspaceAnswer{}}, o.auth(o.Create))
	authRoute(Route{Pattern: "POST /v1/onboarding/workspaces/import", Summary: "Import a workspace archive onto this host, replay accepted images and verify records, history and ledger balance digests", Answer: protocol.ImportWorkspaceAnswer{}}, o.auth(o.Import))
	if o.DevMailbox != nil {
		mux.HandleFunc("GET /v1/dev/mailbox", o.DevMailbox)
	}
}
