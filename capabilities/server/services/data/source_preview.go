package data

import (
	"cmp"
	"context"
	"time"

	pb "platformkernel/gen/platform/kernel/v1alpha1"
	"platformserver/platform"
)

type SourcePreviewPlan struct {
	source     Source
	connection Connection
}

type SourcePreview struct {
	Rows []map[string]any `json:"rows"`
}

func (o *Owner) PrepareSourcePreview(c platform.Caller, id string, authorize func([]string) *platform.Error) (SourcePreviewPlan, *platform.Error) {
	source, ok := platform.Get[Source](c, id)
	if !ok || source.Archived {
		return SourcePreviewPlan{}, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_NOT_FOUND}
	}
	if source.Profile != "table" || source.Connection == "" || source.Entity == "" {
		return SourcePreviewPlan{}, platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "Choose a connection and source table to preview rows")
	}
	if refusal := authorize([]string{SourceType + "/" + id, ConnectionType + "/" + source.Connection}); refusal != nil {
		return SourcePreviewPlan{}, refusal
	}
	if refusal := o.checkSourceConnection(c, source); refusal != nil {
		return SourcePreviewPlan{}, refusal
	}
	connection, err := o.ExecutionConnectionByID(c, source.Connection)
	if err != nil {
		return SourcePreviewPlan{}, platform.Refuse(pb.ErrorCode_ERROR_CODE_CONFLICT, "Check the source connection before previewing rows")
	}
	return SourcePreviewPlan{source: source, connection: connection}, nil
}

func (r Client) PreviewSource(ctx context.Context, plan SourcePreviewPlan) (SourcePreview, *platform.Error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	source := plan.source
	source.Since, source.Cursor = cmp.Or(source.Key, source.Since), ""
	rows, err := r.readTable(ctx, source, plan.connection, 20, nil, true)
	if err != nil {
		return SourcePreview{}, platform.Refuse(pb.ErrorCode_ERROR_CODE_CONFLICT, "The source table could not be read. Check the connection and table.")
	}
	if rows == nil {
		rows = []map[string]any{}
	}
	return SourcePreview{Rows: rows}, nil
}
