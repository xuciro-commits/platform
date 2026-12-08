package host

import (
	"context"
	"io"
	"net/http"
	"time"

	pb "platformkernel/gen/platform/kernel/v1alpha1"
	"platformserver/kernel/protocol"
	"platformserver/kernel/transport"
	"platformserver/platform"
	resources "platformserver/services/data/blobs"
)

type Upload = resources.Upload

func (t *Tenant) Upload(_ platform.Member, name, contentType string, body io.Reader, now time.Time) (Upload, int, error) {
	return resources.ReceiveUpload(func() (int, *platform.Error) {
		return recordRead(t, context.Background(), func(t *Tenant) (int, *platform.Error) {
			if t.App(platform.FileApp) == nil {
				return 0, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_NOT_FOUND}
			}
			return platform.MaxFileSize(t.automation(platform.FileApp, false)), nil
		})
	}, &t.uploads, t.files(), t.ID, name, contentType, body, now)
}

func (t *Tenant) SweepUploads(now time.Time) {
	t.uploads.Sweep(t.files(), t.ID, now, func() { t.StateEpoch.Add(1) }, func(prepare func(bool) (map[string]bool, *platform.Error), finish func(map[string]bool, *platform.Error) (map[string]bool, *platform.Error)) (map[string]bool, *platform.Error) {
		return decideOnImage(t, context.Background(), "uploads:reserve", func(t *Tenant) (map[string]bool, *platform.Error) {
			return prepare(t.readOrigin == nil)
		}, func(_ *Tenant, _ preparedAccepted, retained map[string]bool, refusal *platform.Error) (map[string]bool, *platform.Error) {
			return finish(retained, refusal)
		})
	}, func() resources.Retention {
		return resources.Retention{
			File: func() (platform.Caller, bool) {
				return t.automation(platform.FileApp, false), t.App(platform.FileApp) != nil
			},
			Build: func() (platform.Caller, bool) { return t.automation("build", false), t.App("build") != nil },
			Work: func() (platform.Caller, bool) {
				return t.automation(protocol.WorkApp, false), t.App(protocol.WorkApp) != nil
			},
		}
	})
}

func (t *Tenant) downloadBytes(w http.ResponseWriter, hash, name, contentType string) {
	files := t.files()
	transport.OutsideLane(w, func(w http.ResponseWriter) { resources.Stream(w, files, t.ID+"/"+hash, name, contentType) })
}

func (t *Tenant) downloadMediaItem(w http.ResponseWriter, r *http.Request, member platform.Member, now time.Time) {
	view, refusal := t.recordOf(member, platform.MediaSetType, r.PathValue("id"), now)
	if refusal == nil {
		refusal = resources.StreamMediaItem(w, t.files(), t.ID, r.PathValue("id"), r.URL.Query().Get("version"), r.PathValue("hash"), view.Record.(platform.MediaSet), t.automation("build", false), transport.OutsideLane)
	}
	if refusal != nil {
		Reply(w, nil, refusal)
	}
}
