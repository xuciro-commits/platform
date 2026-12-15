package authoring

import (
	"encoding/json"
	"fmt"
	"maps"
	"reflect"
	"strconv"
	"strings"
	"time"

	pb "platformkernel/gen/platform/kernel/v1alpha1"
	runtimeprotocol "platformserver/kernel/protocol"
	"platformserver/kernel/records"
	"platformserver/platform"
)

func parseBuildChangeSeq(changeID string) (int64, bool) {
	numStr, ok := strings.CutPrefix(strings.TrimSpace(changeID), "chg-")
	if !ok || numStr == "" {
		return 0, false
	}
	n, err := strconv.ParseInt(numStr, 10, 64)
	if err != nil || n < 0 {
		return 0, false
	}
	return n, true
}

func MigrationRecordImageFromStore(store *records.Store, typ, id, baseChange string, rollback bool, startedAt time.Time) (json.RawMessage, bool, error) {
	if store == nil {
		return nil, false, nil
	}
	baseSeq, hasBase := parseBuildChangeSeq(baseChange)
	store.Lock()
	et := store.Type(typ)
	if et == nil {
		store.Unlock()
		return nil, false, nil
	}
	row := et.Rows().Get(id)
	store.Unlock()
	if row == nil {
		return nil, false, nil
	}
	history := row.RecordHistory()
	firstMigIdx := -1
	for i, item := range history {
		if item.Schema != runtimeprotocol.SchemaBuildPackageMigrate {
			continue
		}
		seq, hasSeq := parseBuildChangeSeq(item.Change)
		if hasBase && hasSeq {
			if seq > baseSeq {
				firstMigIdx = i
				break
			}
			continue
		}
		if startedAt.IsZero() || !item.At.Before(startedAt) {
			firstMigIdx = i
			break
		}
	}
	if rollback {
		if firstMigIdx <= 0 {
			return nil, false, nil
		}
		img, ok := row.ImageAt(history[firstMigIdx-1].Change)
		if !ok {
			return nil, false, fmt.Errorf("pre-migration image for %s/%s at change %s is unavailable", typ, id, history[firstMigIdx-1].Change)
		}
		return img, true, nil
	}
	if firstMigIdx >= 0 {
		// Already migrated in an earlier committed batch of this upgrade run.
		return nil, false, nil
	}
	raw, err := row.Image()
	return raw, err == nil, err
}

func exprValueFromRaw(kind string, raw json.RawMessage) platform.ExprValue {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		switch kind {
		case "boolean":
			return platform.ExprValue{Kind: "boolean", Status: "value", Data: json.RawMessage("false")}
		case "integer", "decimal", "float", "number":
			return platform.ExprValue{Kind: kind, Status: "value", Data: json.RawMessage("0")}
		case "text", "choice":
			return platform.ExprValue{Kind: kind, Status: "value", Data: json.RawMessage(`""`)}
		default:
			if trimmed == "null" {
				return platform.ExprValue{Kind: kind, Status: "null"}
			}
			return platform.ExprValue{Kind: kind, Status: "missing"}
		}
	}
	if (kind == "date" || kind == "datetime" || kind == "reference") && trimmed == `""` {
		return platform.ExprValue{Kind: kind, Status: "missing"}
	}
	return platform.ExprValue{Kind: kind, Status: "value", Data: raw}
}

func (b *Build) migratePackageRecords(c platform.Caller, submission *pb.Submission, now time.Time) (*pb.ChangeRecord, *platform.Error) {
	if !c.Automation && !c.Replaying {
		return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_POLICY_DENIED}
	}
	var payload runtimeprotocol.BuildPackageMigratePayload
	if err := json.Unmarshal(submission.GetPayload(), &payload); err != nil || payload.Object == "" {
		return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT}
	}
	if len(payload.RecordIDs) > 64 {
		return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "A package migration batch handles at most 64 records")
	}
	info, ok := b.lookupEntity(payload.Object)
	if !ok {
		return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_NOT_FOUND, Message: fmt.Sprintf("object %s is not installed", payload.Object)}
	}
	if info.Ledger != nil {
		return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_CONFLICT, "Immutable ledger object {object} cannot be mutated by package migrations", payload.Object)
	}
	return b.authority.Receive(c, submission, now, nil, func() (func(*pb.ChangeRecord), *platform.Error) {
		toWrite := make([]any, 0, len(payload.RecordIDs))
		for _, id := range payload.RecordIDs {
			rollback := payload.Mode == "rollback"
			raw, needed, err := b.host.MigrationRecordImage(payload.Object, id, payload.BaseChange, rollback, payload.StartedAt)
			if err != nil {
				return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_CONFLICT, "{reason}", err.Error())
			}
			if !needed {
				continue
			}
			var targetRaw json.RawMessage
			if rollback {
				pruned, pErr := records.PruneImage(info, raw)
				if pErr != nil {
					return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_CONFLICT, "{reason}", pErr.Error())
				}
				targetRaw = pruned
			} else {
				transformed, tErr := transformMigratedRecordJSON(info, id, raw, payload, now)
				if tErr != nil {
					return nil, tErr
				}
				targetRaw = transformed
			}
			valPtr := reflect.New(info.Go)
			if err := json.Unmarshal(targetRaw, valPtr.Interface()); err != nil {
				return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "Record {record} failed schema decode: {reason}", payload.Object+"/"+id, err.Error())
			}
			if refusal := c.Check(valPtr.Elem().Interface()); refusal != nil {
				return nil, refusal
			}
			toWrite = append(toWrite, valPtr.Elem().Interface())
		}
		return func(receipt *pb.ChangeRecord) {
			for _, item := range toWrite {
				if refusal := c.Put(receipt, item); refusal != nil {
					c.FailDecision(refusal)
					return
				}
			}
		}, nil
	})
}

func transformMigratedRecordJSON(info platform.RecordTypeInfo, id string, raw json.RawMessage, payload runtimeprotocol.BuildPackageMigratePayload, now time.Time) (json.RawMessage, *platform.Error) {
	var doc map[string]json.RawMessage
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_CONFLICT, "Record {record} image is unreadable", payload.Object+"/"+id)
	}
	curFields := maps.Clone(payload.PriorFields)
	if curFields == nil {
		curFields = map[string]platform.ExprType{}
	}
	for _, f := range info.Fields {
		if _, exists := curFields[f.Name]; !exists {
			curFields[f.Name] = platform.ExprType{Kind: platform.RuleFieldKind(f.Type), Object: f.Ref, Dimension: f.Dimension}
		}
	}

	for _, step := range payload.Chain {
		for _, om := range step.Objects {
			if strings.TrimSpace(om.Object) != payload.Object {
				continue
			}
			schemaRefs := map[string]platform.ExprType{
				"id":    {Kind: "text"},
				"state": {Kind: "choice"},
			}
			ctxRefs := map[string]platform.ExprValue{
				"id":    exprValueFromRaw("text", doc["id"]),
				"state": exprValueFromRaw("choice", doc["state"]),
			}
			for fName, ft := range curFields {
				schemaRefs[fName] = ft
				ctxRefs[fName] = exprValueFromRaw(ft.Kind, doc[fName])
			}
			for oldName, newName := range om.RenameFields {
				if ft, ok := curFields[oldName]; ok {
					schemaRefs[newName] = ft
					ctxRefs[newName] = exprValueFromRaw(ft.Kind, doc[oldName])
				}
			}
			evaluated := make(map[string]json.RawMessage, len(om.Fields))
			evalKinds := make(map[string]string, len(om.Fields))
			for _, fm := range om.Fields {
				if err := runtimeprotocol.CheckDeterministicMigrationExpr(fm.Expr); err != nil {
					return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "{reason}", err.Error())
				}
				prog, err := (platform.NativeRules{}).CompileExpr(fm.Expr, platform.ExprSchema{Refs: schemaRefs})
				if err != nil {
					return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "Field {field} migration expression failed to compile: {reason}", fm.Field, err.Error())
				}
				res, err := prog.Eval(platform.ExprContext{Refs: ctxRefs, Now: now})
				if err != nil {
					return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_CONFLICT, "Record {record} field {field} migration failed: {reason}", payload.Object+"/"+id, fm.Field, err.Error())
				}
				if len(res.Reasons) > 0 {
					return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_CONFLICT, "Record {record} field {field} migration refused: {reason}", payload.Object+"/"+id, fm.Field, res.Reasons[0].Message)
				}
				if res.Value.Status == "value" && len(res.Value.Data) > 0 {
					evaluated[fm.Field] = res.Value.Data
				} else {
					evaluated[fm.Field] = json.RawMessage("null")
				}
				evalKinds[fm.Field] = fm.Expr.Kind
			}
			for oldName, newName := range om.RenameFields {
				val, had := doc[oldName]
				delete(doc, oldName)
				if _, overridden := evaluated[newName]; !overridden && had {
					doc[newName] = val
				}
				if ft, ok := curFields[oldName]; ok {
					delete(curFields, oldName)
					curFields[newName] = ft
				}
			}
			for fName, val := range evaluated {
				if string(val) == "null" {
					delete(doc, fName)
				} else {
					doc[fName] = val
				}
				if tf, ok := payload.TargetFields[fName]; ok {
					curFields[fName] = tf
				} else {
					curFields[fName] = platform.ExprType{Kind: evalKinds[fName]}
				}
			}
			for _, dropped := range om.DropFields {
				delete(doc, dropped)
				delete(curFields, dropped)
			}
			if rawSt, ok := doc["state"]; ok && len(om.States) > 0 {
				var st string
				if json.Unmarshal(rawSt, &st) == nil {
					if mapped, found := om.States[st]; found {
						doc["state"] = platform.Raw(strings.TrimSpace(mapped))
					}
				}
			}
			for fName, cmap := range om.Choices {
				if _, overridden := evaluated[fName]; overridden {
					continue
				}
				if rawCh, ok := doc[fName]; ok {
					var ch string
					if json.Unmarshal(rawCh, &ch) == nil {
						if mapped, found := cmap[ch]; found {
							doc[fName] = platform.Raw(strings.TrimSpace(mapped))
						}
					}
				}
			}
		}
	}

	if ovr := payload.Overrides[payload.Object+"/"+id]; len(ovr) > 0 {
		for k, v := range ovr {
			if runtimeprotocol.IsReservedMigrationField(k) {
				return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "Migration override cannot modify reserved field {field}", k)
			}
			if f, ok := info.Field(k); !ok || f.ReadOnly {
				return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "Migration override references unknown or read-only field {field}", k)
			}
			doc[k] = platform.Raw(v)
		}
	}

	allowed := map[string]bool{
		"id": true, "revision": true, "created": true, "changed": true, "archived": true, "versionPins": true,
	}
	for _, f := range info.Fields {
		allowed[f.Name] = true
		if val, has := doc[f.Name]; has && len(val) > 0 {
			var asStr string
			if json.Unmarshal(val, &asStr) == nil {
				switch f.Type {
				case "decimal":
					dec, dErr := platform.ParseDecimal(asStr)
					if dErr != nil {
						return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "Field {field} invalid decimal {val}", f.Name, asStr)
					}
					rawDec, _ := dec.MarshalJSON()
					doc[f.Name] = rawDec
				case "integer":
					n, iErr := strconv.ParseInt(strings.TrimSpace(asStr), 10, 64)
					if iErr != nil {
						return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "Field {field} invalid integer {val}", f.Name, asStr)
					}
					doc[f.Name] = platform.Raw(n)
				case "float":
					fl, fErr := strconv.ParseFloat(strings.TrimSpace(asStr), 64)
					if fErr != nil {
						return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "Field {field} invalid float {val}", f.Name, asStr)
					}
					doc[f.Name] = platform.Raw(fl)
				}
			}
		}
	}
	for k := range doc {
		if !allowed[k] {
			delete(doc, k)
		}
	}
	out, err := json.Marshal(doc)
	if err != nil {
		return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_CONFLICT, "{reason}", err.Error())
	}
	return out, nil
}
