package transport

import (
	"net/http"
	"platformserver/kernel/protocol"

	"google.golang.org/protobuf/encoding/protojson"

	pb "platformkernel/gen/platform/kernel/v1alpha1"
	"platformserver/platform"
)

func Answering[M, T, R any](f func(*http.Request, M, T) (R, *platform.Error)) func(http.ResponseWriter, *http.Request, M, T) {
	return func(w http.ResponseWriter, r *http.Request, m M, t T) {
		out, refusal := f(r, m, t)
		Answer(w, out, refusal)
	}
}

func AnsweringOr[M, T, R any](failure int, f func(*http.Request, M, T) (R, error)) func(http.ResponseWriter, *http.Request, M, T) {
	return func(w http.ResponseWriter, r *http.Request, m M, t T) {
		out, err := f(r, m, t)
		AnswerOr(w, failure, out, err)
	}
}

func Bounded[M, T, B, R any](limit int64, message string, f func(*http.Request, M, T, B) (R, *platform.Error)) func(http.ResponseWriter, *http.Request, M, T) {
	return func(w http.ResponseWriter, r *http.Request, m M, t T) {
		var body B
		if DecodeBodyLimit(r, &body, limit) != nil {
			Reply(w, nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, message))
			return
		}
		out, refusal := f(r, m, t, body)
		Answer(w, out, refusal)
	}
}

func DecodeSubmission(body []byte, correctionOf string) (*pb.Submission, *platform.Error) {
	sub := &pb.Submission{}
	if protojson.Unmarshal(body, sub) != nil {
		return sub, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT}
	}
	if correctionOf != "" {
		correlation := "correction:" + correctionOf
		if sub.CorrelationId != "" && sub.CorrelationId != correlation {
			return sub, platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "The correction source differs from the submitted identity")
		}
		sub.CorrelationId = correlation
	}
	return sub, nil
}

func SignInOf(issuer, client string, development bool, identities func() []protocol.LoginIdentity, mint func(string) string, localAuth ...bool) SignIn {
	out := SignIn{}
	if len(localAuth) > 0 && localAuth[0] {
		out.LocalAuth = true
	}
	if issuer != "" {
		out.Issuer, out.Client = issuer, client
	} else if development {
		out.Identities = append([]protocol.LoginIdentity{}, identities()...)
		if mint != nil {
			minted := map[string]string{}
			for i := range out.Identities {
				subject := out.Identities[i].Token
				tok, ok := minted[subject]
				if !ok {
					tok = mint(subject)
					minted[subject] = tok
				}
				out.Identities[i].Token = tok
			}
		}
	}
	return out
}

func CommandOr[M, T, B, R any](limit int64, failure int, f func(*http.Request, M, T, B) (R, error)) func(http.ResponseWriter, *http.Request, M, T) {
	return func(w http.ResponseWriter, r *http.Request, m M, t T) {
		var body B
		if err := DecodeBodyLimit(r, &body, limit); err != nil {
			AnswerOr(w, http.StatusBadRequest, nil, err)
			return
		}
		out, err := f(r, m, t, body)
		AnswerOr(w, failure, out, err)
	}
}

func Checked[M, T, B, R any](limit int, message string, valid func(B) bool, failure int, f func(*http.Request, M, T, B) (R, error)) func(http.ResponseWriter, *http.Request, M, T) {
	return func(w http.ResponseWriter, r *http.Request, m M, t T) {
		var body B
		if !DecodeCommand(w, r, &body, limit, func() bool { return valid(body) }, message) {
			return
		}
		out, err := f(r, m, t, body)
		AnswerOr(w, failure, out, err)
	}
}

func Unavailable(w http.ResponseWriter, r *http.Request, quarantined bool, lifecycle string) bool {
	if quarantined && (r.Method != http.MethodGet || r.URL.Path != "/v1/health" && r.Pattern != "GET /v1/applications/{app}/{name}/runtime") &&
		(r.Method != http.MethodPost || r.URL.Path != "/v1/recovery/retry") {
		WriteJSON(w, http.StatusServiceUnavailable, map[string]any{"error": map[string]string{"code": "TENANT_QUARANTINED"}})
		return true
	}
	if lifecycle != "" && lifecycle != "open" && (r.Method != http.MethodGet || r.URL.Path != "/v1/health") {
		code := "TENANT_SUSPENDED"
		if lifecycle == "deleted" {
			code = "TENANT_DELETED"
		}
		WriteJSON(w, http.StatusServiceUnavailable, map[string]any{"error": map[string]string{"code": code}})
		return true
	}
	return false
}

func HostAnswer[T any](f func(subject string, t T) any) func(http.ResponseWriter, *http.Request, string, T) {
	return func(w http.ResponseWriter, _ *http.Request, subject string, t T) {
		WriteJSON(w, http.StatusOK, f(subject, t))
	}
}

func HostTransfer[B any, T comparable](lookup func(string) T, required string, complete func(B) bool, source func(B) string, f func(*http.Request, T, T, B) (any, int, error)) func(http.ResponseWriter, *http.Request, string, T) {
	return func(w http.ResponseWriter, r *http.Request, _ string, to T) {
		var body B
		if err := DecodeBodyLimit(r, &body, 1<<20); err != nil || !complete(body) {
			WriteJSON(w, http.StatusBadRequest, map[string]any{"error": required})
			return
		}
		from := lookup(source(body))
		var zero T
		if from == zero {
			WriteJSON(w, http.StatusNotFound, map[string]any{"error": "no such source tenant"})
			return
		}
		out, failure, err := f(r, from, to, body)
		AnswerOr(w, failure, out, err)
	}
}
