package host

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"

	pb "platformkernel/gen/platform/kernel/v1alpha1"
	"platformserver/kernel/protocol"
	"platformserver/kernel/transport"
	"platformserver/platform"
	"platformserver/services/devops/packages"
)

func (h *Host) routesPackageDirectory(rt *routes) {
	const app = "platform"
	rt.authorized(transport.Route{Pattern: "POST /v1/packages/listings", Summary: "Submit a frozen product file and SHA-256 to this directory workspace using Idempotency-Key", Body: packages.ListingUpload{}, Answer: SubmissionAnswer{}}, app, []string{platform.AnyMember}, func(w http.ResponseWriter, r *http.Request, m platform.Member, t *Tenant) {
		var upload packages.ListingUpload
		if !transport.DecodeLimited(w, r, &upload, packages.MaxPackageImportBytes/3*4+4096) {
			return
		}
		prior, refusal := recordRead(t, r.Context(), func(t *Tenant) (packages.ListingApplication, *platform.Error) {
			c := t.automation(app, false)
			if refusal := packages.RequireDirectory(c); refusal != nil {
				return packages.ListingApplication{}, refusal
			}
			listing, _ := platform.Get[packages.ListingApplication](c, upload.ListingID())
			return listing, nil
		})
		lang := t.Language(m, r)
		if refusal != nil {
			Reply(w, nil, t.i18n.Said(refusal, lang))
			return
		}
		s, refusal := upload.Stage(r.Context(), m, t.files(), strings.TrimSpace(r.Header.Get("Idempotency-Key")), prior, PublicationResolver().WithDependencies)
		if refusal != nil {
			Reply(w, nil, t.i18n.Said(refusal, lang))
			return
		}
		receipt, refusal, issues := t.submit(r.Context(), m, s, h.Now(), submitOptions{})
		Reply(w, receipt, t.i18n.Said(refusal, lang), issues...)
	})
	rt.handle(transport.Route{Pattern: "GET /v1/packages/listings/{listing}/artifact", Summary: "Download the exact file submitted for a visible listing application", Answer: json.RawMessage{}}, func(w http.ResponseWriter, r *http.Request, m platform.Member, t *Tenant) {
		t.serveListingArtifact(w, r, &m, h.Now())
	})
	rt.public(transport.Route{Pattern: "GET /v1/package-catalogs/{tenant}/catalog.json", Summary: "Read a directory workspace's approved product versions", Answer: packages.CatalogDocument{}}, func(w http.ResponseWriter, r *http.Request) {
		t := h.packageDirectoryTenant(w, r)
		if t == nil {
			return
		}
		directory, refusal := recordRead(t, r.Context(), func(t *Tenant) (packages.ApprovedDirectory, *platform.Error) {
			return packages.ReadApprovedDirectory(t.automation(app, false))
		})
		w.Header().Set("Cache-Control", "no-store")
		if refusal != nil {
			Reply(w, nil, refusal)
			return
		}
		WriteJSON(w, http.StatusOK, directory.Catalog(r.Context(), t.ID, t.files()))
	})
	rt.public(transport.Route{Pattern: "GET /v1/package-catalogs/{tenant}/artifacts/{listing}", Summary: "Download an approved product version at its original SHA-256", Answer: json.RawMessage{}}, func(w http.ResponseWriter, r *http.Request) {
		if t := h.packageDirectoryTenant(w, r); t != nil {
			t.serveListingArtifact(w, r, nil, time.Time{})
		}
	})
}

func (h *Host) packageDirectoryTenant(w http.ResponseWriter, r *http.Request) *Tenant {
	t := h.tenantByID(r.PathValue("tenant"))
	if t == nil {
		http.NotFound(w, r)
		return nil
	}
	if transport.Unavailable(w, r, t.quarantined(), t.console.State()) {
		return nil
	}
	return t
}

func (t *Tenant) serveListingArtifact(w http.ResponseWriter, r *http.Request, m *platform.Member, now time.Time) {
	id := r.PathValue("listing")
	listing, refusal := recordRead(t, r.Context(), func(t *Tenant) (packages.ListingApplication, *platform.Error) {
		c := t.automation("platform", false)
		if refusal := packages.RequireDirectory(c); refusal != nil {
			return packages.ListingApplication{}, refusal
		}
		listing, found := platform.Get[packages.ListingApplication](c, id)
		if !found || m == nil && listing.State != "approved" || m != nil && !t.readableIn(t.Projection, *m, protocol.PackageListingType+"/"+id, now) {
			return packages.ListingApplication{}, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_NOT_FOUND}
		}
		return listing, nil
	})
	if refusal != nil {
		Reply(w, nil, refusal)
		return
	}
	raw, err := listing.ReadArtifact(r.Context(), t.ID, t.files())
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Content-Disposition", "attachment")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write(raw)
}
