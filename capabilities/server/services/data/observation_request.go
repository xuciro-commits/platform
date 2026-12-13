package data

import (
	"bytes"
	"encoding/json"
	"io"

	pb "platformkernel/gen/platform/kernel/v1alpha1"
	"platformserver/platform"
)

func DecodeObservationRequest(body io.Reader, value any, maxBytes ...int64) *platform.Error {
	limit := int64(16 << 10)
	if len(maxBytes) > 0 && maxBytes[0] > 0 {
		limit = maxBytes[0]
	}
	raw, err := io.ReadAll(io.LimitReader(body, limit+1))
	if err != nil || int64(len(raw)) > limit {
		return platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "Observation request exceeds its bounded shape")
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if decoder.Decode(value) != nil || decoder.Decode(new(any)) != io.EOF {
		return platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "Observation request has an invalid shape")
	}
	return nil
}
