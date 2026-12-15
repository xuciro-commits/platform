package transport

import (
	"context"
	"encoding/json"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"io"
	"net/http"
	"strconv"
)

func DecodeOne[T any](w http.ResponseWriter, r *http.Request, limit int64) (*T, bool) {
	var value *T
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&value) != nil || value == nil || decoder.Decode(new(any)) != io.EOF {
		return nil, false
	}
	return value, true
}

func OptionalNonNegativeQueryInt(r *http.Request, key string) (int, bool) {
	text := r.URL.Query().Get(key)
	if text == "" {
		return 0, true
	}
	n, err := strconv.Atoi(text)
	return n, err == nil && n >= 0
}

func MarshalProtoJSONSlice[T proto.Message](items []T) []json.RawMessage {
	out := make([]json.RawMessage, 0, len(items))
	for _, item := range items {
		raw, _ := protojson.Marshal(item)
		out = append(out, raw)
	}
	return out
}

type laneHolderKey struct{}

func WithLaneHolder(ctx context.Context, holder string) context.Context {
	return context.WithValue(ctx, laneHolderKey{}, holder)
}

func LaneHolderOf(ctx context.Context, fallback string) string {
	if holder, ok := ctx.Value(laneHolderKey{}).(string); ok && holder != "" {
		return holder
	}
	return fallback
}

func WriteCSV(w http.ResponseWriter, name string, body []byte) {
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", "attachment; filename="+name+".csv")
	w.Write(body)
}
