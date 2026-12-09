package ontology

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"time"

	pb "platformkernel/gen/platform/kernel/v1alpha1"
	"platformserver/kernel/protocol"
	"platformserver/platform"
)

const referenceLimit = 500

const ReferenceGroup = 64

var referenceEvents = []string{SchemaPublish, "platform.package.install", "platform.package.upgrade", "platform.package.downgrade", "platform.package.rollback"}

var packageDemoEvents = []string{"platform.package.install", "platform.package.clear-demo", "platform.package.load-demo"}

func PeopleSeeded(e platform.Event) (string, string, bool, bool) {
	s := e.Record.GetSubmission()
	key := strings.TrimSuffix(s.GetIdempotencyKey(), protocol.ContinuationSuffix)
	var rest string
	var restore, seeded bool
	if r, ok := strings.CutPrefix(key, "seed:"); ok {
		rest, seeded = r, true
	} else if r, ok := strings.CutPrefix(key, "load-demo:"); ok {
		rest, restore, seeded = r, true, true
	}
	pkg, _, found := strings.Cut(rest, ":")
	_, installer, by := strings.Cut(rest, "?by=")
	schema := s.GetSchema().GetName()
	validSchema := schema == "enterprise.element.add" || schema == "enterprise.element.reinstate"
	return pkg, installer, restore, seeded && found && by && validSchema && protocol.Continues(s.GetIdempotencyKey())
}

func DataContinues(e platform.Event) (pkg string, install, ok bool) {
	key := e.Record.GetSubmission().GetIdempotencyKey()
	kind, rest, _ := strings.Cut(key, ":")
	if e.App != AppID || (kind != "data" && kind != "data-install") || !protocol.Continues(key) {
		return "", false, false
	}
	pkg, _, ok = strings.Cut(rest, ":")
	ok = ok && pkg != ""
	return pkg, ok && kind == "data-install", ok
}

func ReferenceContinues(e platform.Event) bool {
	key := e.Record.GetSubmission().GetIdempotencyKey()
	return strings.HasPrefix(key, "reference:") && protocol.Continues(key)
}

func ReferenceSeed(e platform.Event) (string, bool, bool) {
	key := strings.TrimSuffix(e.Record.GetSubmission().GetIdempotencyKey(), protocol.ContinuationSuffix)
	if !strings.HasPrefix(key, "reference:") || !protocol.Continues(e.Record.GetSubmission().GetIdempotencyKey()) {
		return "", false, false
	}
	if _, pkg, ok := strings.Cut(key, "?install="); ok && pkg != "" {
		return pkg, true, true
	}
	if _, pkg, ok := strings.Cut(key, "?seed="); ok && pkg != "" {
		return pkg, false, true
	}
	return "", false, false
}

func FillsReference(names []string) bool {
	return slices.ContainsFunc(names, func(name string) bool { return slices.Contains(referenceEvents, name) })
}

func HandlesPackageDemo(names []string) bool {
	return slices.ContainsFunc(names, func(name string) bool { return slices.Contains(packageDemoEvents, name) })
}

func CheckReferenceRecords(o *Object) *platform.Error {
	invalid := pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT
	if len(o.Records) > referenceLimit {
		return platform.Refuse(invalid, "An object type ships at most {count} reference records", referenceLimit)
	}
	seen := map[string]bool{}
	for _, raw := range o.Records {
		var row map[string]json.RawMessage
		var id string
		if json.Unmarshal(raw, &row) != nil || json.Unmarshal(row["id"], &id) != nil || id == "" || seen[id] {
			return platform.Refuse(invalid, "Each reference record is an object with its own id")
		}
		seen[id] = true
		for key, raw := range row {
			if key == "id" {
				continue
			}
			k := slices.IndexFunc(o.Fields, func(f Field) bool { return f.Name == key })
			if k < 0 {
				return platform.Refuse(invalid, "Reference record {id} names the unknown field {field}", id, key)
			}
			if !referenceValueFits(o.Fields[k].Type, raw) {
				return platform.Refuse(invalid, "Reference record {id} gives {field} a value that is not a {type}", id, key, o.Fields[k].Type)
			}
		}
	}
	return nil
}

func FillReference(c platform.Caller, lang, continuationTag string, model func(string) (reflect.Type, bool), submit func(*pb.Submission) *platform.Error) (bool, *platform.Error) {
	found, _, refusal := platform.Find[Object](c, platform.Query{Limit: 500})
	if refusal != nil {
		return false, refusal
	}
	var pending []*pb.Submission
	for _, object := range found {
		if object.Archived || object.State != "published" || len(object.Records) == 0 {
			continue
		}
		typ := object.Type()
		target, installed := model(typ)
		if !installed {
			continue
		}
		app, _ := platform.Get[protocol.Application](c, object.Namespace)
		words := app.Languages[lang]
		for _, raw := range object.Records {
			var values map[string]any
			if json.Unmarshal(raw, &values) != nil {
				continue
			}
			id, _ := values["id"].(string)
			if _, exists := c.RecordValue(target, id); exists {
				continue
			}
			delete(values, "id")
			for _, field := range object.Fields {
				if text, ok := values[field.Name].(string); ok && words[text] != "" && (field.Type == "text" || field.Type == "longtext") {
					values[field.Name] = words[text]
				}
			}
			pending = append(pending, &pb.Submission{TenantId: c.Tenant, PrincipalId: c.ID, Authority: AppID, IdempotencyKey: "reference:" + typ + "/" + id,
				Target: &pb.EntityRef{Type: typ, Id: id}, Schema: &pb.SchemaRef{Name: typ + ".create", Version: 1}, Payload: platform.Raw(values)})
		}
	}
	more := len(pending) > ReferenceGroup
	if more {
		pending = pending[:ReferenceGroup]
		pending[len(pending)-1].IdempotencyKey += continuationTag + protocol.ContinuationSuffix
	}
	for _, s := range pending {
		if refusal := submit(s); refusal != nil {
			return false, refusal
		}
	}
	return more, nil
}

func substituteSeedPrincipal(raw json.RawMessage, memberID string) json.RawMessage {
	if memberID == "" || (!bytes.Contains(raw, []byte("$member")) && !bytes.Contains(raw, []byte("$installer"))) {
		return raw
	}
	var tree any
	if json.Unmarshal(raw, &tree) != nil {
		return raw
	}
	var walk func(any) any
	walk = func(v any) any {
		switch x := v.(type) {
		case map[string]any:
			for k, item := range x {
				x[k] = walk(item)
			}
			return x
		case []any:
			for i, item := range x {
				x[i] = walk(item)
			}
			return x
		case string:
			if x == "$member" || x == "$installer" {
				return memberID
			}
			return x
		default:
			return v
		}
	}
	out, err := json.Marshal(walk(tree))
	if err != nil {
		return raw
	}
	return out
}

func FillSeed(c platform.Caller, lang, pkgID string, seeds []json.RawMessage, install, restore bool, runKey string, now time.Time, model func(string) (reflect.Type, bool), submit func(*pb.Submission) *platform.Error) *platform.Error {
	type seedRecord struct {
		Kind   string                       `json:"kind"`
		Type   string                       `json:"type"`
		ID     string                       `json:"id"`
		Values json.RawMessage              `json:"values"`
		Rows   []map[string]json.RawMessage `json:"rows"`
		Then   []struct {
			Action string          `json:"action"`
			With   json.RawMessage `json:"with"`
		} `json:"then"`
	}
	var demos []seedRecord
	waitingForPeople := false
	for _, raw := range seeds {
		var seed seedRecord
		if json.Unmarshal(raw, &seed) != nil || seed.Type == "" {
			continue
		}
		if seed.Kind == "data" {
			if filled, refusal := fillData(c, lang, pkgID, seed.Type, seed.Rows, install, model, submit); filled || refusal != nil {
				return refusal
			}
			continue
		}
		if !install || seed.ID == "" || seed.Kind == "cleared" {
			continue
		}
		if seed.Type == "enterprise.element" {
			_, live := c.Element(seed.ID, now)
			waitingForPeople = waitingForPeople || !live
			continue
		}
		demos = append(demos, seed)
	}
	if waitingForPeople {
		return nil
	}
	memberID := cmp.Or(c.Member.ID, c.ID)
	createdInPass := map[string]bool{}
	for idx, seed := range demos {
		target, installed := model(seed.Type)
		if !installed {
			continue
		}
		trimmed := bytes.TrimSpace(seed.Values)
		actionOnly := len(trimmed) == 0 || string(trimmed) == "null"
		val, exists := c.RecordValue(target, seed.ID)
		if !exists {
			if actionOnly {
				continue
			}
			payload := substituteSeedPrincipal(seed.Values, memberID)
			createKey := "seed:" + pkgID + ":" + seed.Type + "/" + seed.ID
			if restore && runKey != "" {
				createKey = "load-demo:" + pkgID + ":" + runKey + ":" + seed.Type + "/" + seed.ID + ":create"
			}
			if refusal := submit(&pb.Submission{TenantId: c.Tenant, PrincipalId: c.ID, Authority: AppID, IdempotencyKey: createKey,
				Target: &pb.EntityRef{Type: seed.Type, Id: seed.ID}, Schema: &pb.SchemaRef{Name: seed.Type + ".create", Version: 1}, Payload: payload}); refusal != nil {
				return refusal
			}
			createdInPass[seed.Type+"/"+seed.ID] = true
		} else {
			if archived := reflect.ValueOf(val).FieldByName("Archived"); restore && archived.IsValid() && archived.Kind() == reflect.Bool && archived.Bool() {
				restoreKey := "load-demo:" + pkgID + ":" + runKey + ":" + seed.Type + "/" + seed.ID + ":restore"
				if refusal := submit(&pb.Submission{TenantId: c.Tenant, PrincipalId: c.ID, Authority: AppID, IdempotencyKey: restoreKey,
					Target: &pb.EntityRef{Type: seed.Type, Id: seed.ID}, Schema: &pb.SchemaRef{Name: seed.Type + ".restore", Version: 1}, Payload: []byte("{}")}); refusal != nil {
					return refusal
				}
				continue
			}
			if !actionOnly || (restore && !createdInPass[seed.Type+"/"+seed.ID]) {
				continue
			}
		}
		for stepIdx, step := range seed.Then {
			payload := bytes.TrimSpace(step.With)
			if len(payload) == 0 || string(payload) == "null" {
				payload = []byte("{}")
			} else {
				payload = substituteSeedPrincipal(step.With, memberID)
			}
			stepKey := fmt.Sprintf("seed:%s:%d:%s/%s:%d:%s", pkgID, idx, seed.Type, seed.ID, stepIdx, step.Action)
			if restore && runKey != "" {
				stepKey = fmt.Sprintf("load-demo:%s:%s:%d:%s/%s:%d:%s", pkgID, runKey, idx, seed.Type, seed.ID, stepIdx, step.Action)
			}
			if refusal := submit(&pb.Submission{TenantId: c.Tenant, PrincipalId: c.ID, Authority: AppID, IdempotencyKey: stepKey,
				Target: &pb.EntityRef{Type: seed.Type, Id: seed.ID}, Schema: &pb.SchemaRef{Name: seed.Type + "." + step.Action, Version: 1}, Payload: payload}); refusal != nil {
				return refusal
			}
		}
	}
	return nil
}

func fillData(c platform.Caller, lang, pkgID, typ string, rows []map[string]json.RawMessage, install bool, model func(string) (reflect.Type, bool), submit func(*pb.Submission) *platform.Error) (bool, *platform.Error) {
	target, installed := model(typ)
	if !installed {
		return false, nil
	}
	var words map[string]string
	textFields := map[string]bool{}
	if lang != "" {
		ns, _, _ := strings.Cut(typ, ".")
		app, _ := platform.Get[protocol.Application](c, ns)
		words = app.Languages[lang]
		if len(words) > 0 {
			found, _, _ := platform.Find[Object](c, platform.Query{Limit: 500})
			for _, obj := range found {
				if !obj.Archived && obj.State == "published" && obj.Type() == typ {
					for _, f := range obj.Fields {
						if (f.Type == "text" || f.Type == "longtext") && f.Name != "code" {
							textFields[f.Name] = true
						}
					}
					break
				}
			}
		}
	}
	var pending []*pb.Submission
	for _, row := range rows {
		var id string
		if json.Unmarshal(row["id"], &id) != nil || id == "" {
			continue
		}
		if _, exists := c.RecordValue(target, id); exists {
			continue
		}
		values := map[string]json.RawMessage{}
		for name, value := range row {
			if name != "id" {
				if textFields[name] {
					var text string
					if json.Unmarshal(value, &text) == nil && words[text] != "" {
						value = platform.Raw(words[text])
					}
				}
				values[name] = value
			}
		}
		pending = append(pending, &pb.Submission{TenantId: c.Tenant, PrincipalId: c.ID, Authority: AppID, IdempotencyKey: "data:" + pkgID + ":" + typ + "/" + id,
			Target: &pb.EntityRef{Type: typ, Id: id}, Schema: &pb.SchemaRef{Name: typ + ".create", Version: 1}, Payload: platform.Raw(values)})
	}
	if len(pending) == 0 {
		return false, nil
	}
	last := pending[len(pending)-1]
	if install {
		last.IdempotencyKey = "data-install:" + strings.TrimPrefix(last.IdempotencyKey, "data:")
	}
	last.IdempotencyKey += protocol.ContinuationSuffix
	for _, s := range pending {
		if refusal := submit(s); refusal != nil {
			return true, refusal
		}
	}
	return true, nil
}

func ClearSeed(c platform.Caller, pkgID, runKey string, seeds []json.RawMessage, model func(string) (reflect.Type, bool), submit func(*pb.Submission) *platform.Error) *platform.Error {
	ledgers := map[string]bool{}
	if found, _, refusal := platform.Find[Object](c, platform.Query{Limit: 500}); refusal == nil {
		for _, obj := range found {
			if !obj.Archived && obj.Ledger {
				ledgers[obj.Type()] = true
			}
		}
	}
	seen := map[string]bool{}
	for i := len(seeds) - 1; i >= 0; i-- {
		var seed struct {
			Kind string `json:"kind"`
			Type string `json:"type"`
			ID   string `json:"id"`
		}
		if json.Unmarshal(seeds[i], &seed) != nil || seed.Kind == "data" || seed.Type == "" || seed.ID == "" {
			continue
		}
		key := seed.Type + "/" + seed.ID
		if seen[key] || ledgers[seed.Type] {
			continue
		}
		seen[key] = true
		target, installed := model(seed.Type)
		if !installed {
			continue
		}
		val, exists := c.RecordValue(target, seed.ID)
		if !exists {
			continue
		}
		if archived := reflect.ValueOf(val).FieldByName("Archived"); archived.IsValid() && archived.Kind() == reflect.Bool && archived.Bool() {
			continue
		}
		clearKey := "clear-demo:" + pkgID + ":" + seed.Type + "/" + seed.ID
		if runKey != "" {
			clearKey = "clear-demo:" + pkgID + ":" + runKey + ":" + seed.Type + "/" + seed.ID
		}
		if refusal := submit(&pb.Submission{TenantId: c.Tenant, PrincipalId: c.ID, Authority: AppID, IdempotencyKey: clearKey,
			Target: &pb.EntityRef{Type: seed.Type, Id: seed.ID}, Schema: &pb.SchemaRef{Name: seed.Type + ".archive", Version: 1}, Payload: []byte("{}")}); refusal != nil {
			return refusal
		}
	}
	return nil
}

func referenceValueFits(kind string, raw json.RawMessage) bool {
	var value any
	if json.Unmarshal(raw, &value) != nil {
		return false
	}
	if value == nil {
		return true
	}
	switch kind {
	case "integer", "decimal":
		_, ok := value.(float64)
		return ok
	case "boolean":
		_, ok := value.(bool)
		return ok
	case "text", "longtext", "choice", "reference", "member", "date", "datetime":
		_, ok := value.(string)
		return ok
	case "money":
		_, ok := value.(map[string]any)
		return ok
	}
	return true
}
