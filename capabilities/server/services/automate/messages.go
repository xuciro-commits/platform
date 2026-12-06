package automate

import (
	"cmp"
	"encoding/json"
	"fmt"
	"platformserver/kernel/protocol"
	"slices"
	"strings"

	"platformserver/platform"
)

func MessageTargetID(runID, step string, seq int) string {
	digest, _ := protocol.CanonicalDigest([]any{"flow-message", runID, step, seq})
	if len(digest) > 16 {
		digest = digest[:16]
	}
	return "msg-flow-" + digest
}

func MessagePayload(run *platform.Run, step string, m protocol.MessageEffect, object, display string, subject json.RawMessage) json.RawMessage {
	var record map[string]any
	if len(subject) > 0 {
		_ = json.Unmarshal(subject, &record)
	}
	refs := slices.Clone(m.Refs)
	body := strings.TrimSpace(m.Body)
	if object != "" {
		id, _ := record["id"].(string)
		if id != "" && (m.IncludeRecord || len(refs) == 0) {
			ref := object + "/" + id
			if !slices.Contains(refs, ref) {
				refs = append([]string{ref}, refs...)
			}
		}
		if body != "" && display != "" && display != "id" {
			if title, ok := record[display].(string); ok && strings.TrimSpace(title) != "" && !strings.Contains(body, title) {
				body = body + " (" + strings.TrimSpace(title) + ")"
			}
		}
		if body == "" && id != "" {
			label := id
			if display != "" && display != "id" {
				if title, ok := record[display].(string); ok && strings.TrimSpace(title) != "" {
					label = strings.TrimSpace(title)
				}
			}
			body = fmt.Sprintf("Updated %s: %s", object, label)
		}
	}
	batchKey := fmt.Sprintf("automation:%s:%s:%d", cmp.Or(run.ID, run.Key), step, run.Sequence)
	payload := map[string]any{
		"channel":       strings.TrimSpace(m.Channel),
		"body":          body,
		"refs":          refs,
		"mentions":      m.Mentions,
		"clientBatchId": batchKey,
	}
	return platform.Raw(payload)
}
