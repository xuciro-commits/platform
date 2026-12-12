package portal

import (
	"cmp"
	"context"
	"net"
	"net/http"
	pb "platformkernel/gen/platform/kernel/v1alpha1"
	"platformserver/kernel/protocol"
	"platformserver/platform"
	"strings"
	"time"
)

func RequestLanguage(r *http.Request) string {
	if q := strings.TrimSpace(r.URL.Query().Get("lang")); q != "" {
		return normalizeLang(q)
	}
	if al := strings.TrimSpace(r.Header.Get("Accept-Language")); al != "" {
		first, _, _ := strings.Cut(al, ",")
		first, _, _ = strings.Cut(first, ";")
		if lang := normalizeLang(first); lang != "" {
			return lang
		}
	}
	return "en"
}

func normalizeLang(raw string) string {
	lower := strings.ToLower(strings.TrimSpace(raw))
	if strings.HasPrefix(lower, "zh") {
		return "zh-CN"
	}
	if strings.HasPrefix(lower, "en") {
		return "en"
	}
	return ""
}

func hostOnly(hostport string) string {
	if h, _, err := net.SplitHostPort(hostport); err == nil {
		return strings.ToLower(strings.TrimSpace(h))
	}
	return strings.ToLower(strings.Trim(strings.TrimSpace(hostport), "[]"))
}

func SelectTenant(cache *Cache, r *http.Request, tenantHeader string, candidates []TenantAccess) (TenantAccess, string, bool) {
	if len(candidates) == 0 {
		return TenantAccess{}, "", false
	}
	lang := RequestLanguage(r)
	reqHost := hostOnly(r.Host)
	if reqHost != "" && cache != nil {
		for _, cand := range candidates {
			c := cache.GetOrBuild(cand.TenantID, cand.RecordsGen, cand.DefsGen, lang, cand.Store)
			if c.Active && c.Site.HostDomain != "" && strings.EqualFold(hostOnly(c.Site.HostDomain), reqHost) {
				return cand, lang, true
			}
		}
	}
	hint := cmp.Or(strings.TrimSpace(r.Header.Get(tenantHeader)), strings.TrimSpace(r.URL.Query().Get("tenant")))
	if hint != "" {
		for _, cand := range candidates {
			if cand.TenantID == hint {
				return cand, lang, true
			}
		}
		return TenantAccess{}, "", false
	}
	if len(candidates) == 1 {
		return candidates[0], lang, true
	}
	if cache != nil {
		for _, cand := range candidates {
			if cache.GetOrBuild(cand.TenantID, cand.RecordsGen, cand.DefsGen, lang, cand.Store).Active {
				return cand, lang, true
			}
		}
	}
	return candidates[0], lang, true
}

func HostPrincipal(m platform.Member) platform.Member {
	roles := make(map[string]string, len(m.Roles)+1)
	for k, v := range m.Roles {
		roles[k] = v
	}
	roles[protocol.PortalApp] = "builder"
	m.Roles = roles
	return m
}

func BuildInquirySubmission(tenantID, principalID, idempotencyKey string, in protocol.PublicPortalInquiryInput) *pb.Submission {
	payload := map[string]any{
		"name":        strings.TrimSpace(in.Name),
		"email":       strings.TrimSpace(in.Email),
		"phone":       strings.TrimSpace(in.Phone),
		"company":     strings.TrimSpace(in.Company),
		"role":        strings.TrimSpace(in.Role),
		"message":     strings.TrimSpace(in.Message),
		"pageslug":    strings.TrimSpace(in.PageSlug),
		"source":      cmp.Or(strings.TrimSpace(in.Source), "portal"),
		"utmsource":   strings.TrimSpace(in.UTMSource),
		"utmmedium":   strings.TrimSpace(in.UTMMedium),
		"utmcampaign": strings.TrimSpace(in.UTMCampaign),
	}
	return &pb.Submission{
		TenantId:       tenantID,
		PrincipalId:    principalID,
		Authority:      platform.OwnerOfType(protocol.PortalInquiryType),
		IdempotencyKey: idempotencyKey,
		Target:         &pb.EntityRef{Type: protocol.PortalInquiryType},
		Schema:         &pb.SchemaRef{Name: protocol.PortalInquiryType + ".create", Version: 1},
		Payload:        platform.Raw(payload),
	}
}

func NewInquirySubmitter(
	tenantID string,
	hostMember func() platform.Member,
	now func() time.Time,
	submit func(context.Context, platform.Member, *pb.Submission, time.Time) (*pb.ChangeRecord, *platform.Error),
) func(context.Context, string, protocol.PublicPortalInquiryInput) (protocol.PublicPortalInquiryAnswer, *platform.Error) {
	return func(ctx context.Context, idem string, in protocol.PublicPortalInquiryInput) (protocol.PublicPortalInquiryAnswer, *platform.Error) {
		op := HostPrincipal(hostMember())
		at := now()
		rec, err := submit(ctx, op, BuildInquirySubmission(tenantID, op.ID, idem, in), at)
		return ParseInquiryAnswer(rec, at), err
	}
}

func ParseInquiryAnswer(rec *pb.ChangeRecord, now time.Time) protocol.PublicPortalInquiryAnswer {
	ans := protocol.PublicPortalInquiryAnswer{State: "received", CreatedAt: now}
	if rec == nil {
		return ans
	}
	ans.ID = rec.GetSubmission().GetTarget().GetId()
	return ans
}
