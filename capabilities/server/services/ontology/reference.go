package ontology

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	pb "platformkernel/gen/platform/kernel/v1alpha1"
	"platformserver/kernel/protocol"
	"platformserver/platform"
)

const referenceLimit = 500

const ReferenceGroup = 64

const SeedGroup = 64

func SeedContinues(e platform.Event) (pkg, installer, runKey string, restore bool, startAt int, ok bool) {
	rawKey := e.Record.GetSubmission().GetIdempotencyKey()
	if e.App != AppID || !protocol.Continues(rawKey) {
		return "", "", "", false, 0, false
	}
	key := strings.TrimSuffix(rawKey, protocol.ContinuationSuffix)
	_, tail, found := strings.Cut(key, "?seed-continue=")
	if !found || tail == "" {
		return "", "", "", false, 0, false
	}
	parts := strings.Split(tail, "|")
	if len(parts) != 5 || parts[0] == "" {
		return "", "", "", false, 0, false
	}
	n, err := strconv.Atoi(parts[4])
	if err != nil || n < 0 {
		return "", "", "", false, 0, false
	}
	return parts[0], parts[1], parts[2], parts[3] == "true", n, true
}

func ClearContinues(e platform.Event) (pkg, installer, runKey string, fromIdx int, ok bool) {
	rawKey := e.Record.GetSubmission().GetIdempotencyKey()
	if e.App != AppID || !protocol.Continues(rawKey) {
		return "", "", "", 0, false
	}
	key := strings.TrimSuffix(rawKey, protocol.ContinuationSuffix)
	_, tail, found := strings.Cut(key, "?clear-continue=")
	if !found || tail == "" {
		return "", "", "", 0, false
	}
	parts := strings.Split(tail, "|")
	if len(parts) != 4 || parts[0] == "" {
		return "", "", "", 0, false
	}
	n, err := strconv.Atoi(parts[3])
	if err != nil {
		return "", "", "", 0, false
	}
	return parts[0], parts[1], parts[2], n, true
}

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

func FillSeed(c platform.Caller, lang, pkgID string, seeds []json.RawMessage, install, restore bool, runKey string, startAt int, now time.Time, model func(string) (reflect.Type, bool), submit func(*pb.Submission) *platform.Error, stepPending ...func(typ string, val any, action string) bool) *platform.Error {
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
	if startAt < 0 {
		startAt = 0
	}
	memberID := cmp.Or(c.Member.ID, c.ID)
	planned := map[string]bool{}
	var pending []*pb.Submission
	for idx := startAt; idx < len(demos); idx++ {
		seed := demos[idx]
		target, installed := model(seed.Type)
		if !installed {
			continue
		}
		trimmed := bytes.TrimSpace(seed.Values)
		actionOnly := len(trimmed) == 0 || string(trimmed) == "null"
		key := seed.Type + "/" + seed.ID
		val, inStore := c.RecordValue(target, seed.ID)
		exists := inStore || planned[key]
		if !exists {
			if actionOnly {
				continue
			}
			planned[key] = true
			payload := substituteSeedPrincipal(seed.Values, memberID)
			createKey := "seed:" + pkgID + ":" + seed.Type + "/" + seed.ID
			if restore && runKey != "" {
				createKey = "load-demo:" + pkgID + ":" + runKey + ":" + seed.Type + "/" + seed.ID + ":create"
			}
			pending = append(pending, &pb.Submission{TenantId: c.Tenant, PrincipalId: c.ID, Authority: AppID, IdempotencyKey: createKey,
				Target: &pb.EntityRef{Type: seed.Type, Id: seed.ID}, Schema: &pb.SchemaRef{Name: seed.Type + ".create", Version: 1}, Payload: payload})
		} else {
			if inStore {
				rv := reflect.Indirect(reflect.ValueOf(val))
				if rv.IsValid() && rv.Kind() == reflect.Struct {
					if archived := rv.FieldByName("Archived"); restore && archived.IsValid() && archived.Kind() == reflect.Bool && archived.Bool() {
						restoreKey := "load-demo:" + pkgID + ":" + runKey + ":" + seed.Type + "/" + seed.ID + ":restore"
						pending = append(pending, &pb.Submission{TenantId: c.Tenant, PrincipalId: c.ID, Authority: AppID, IdempotencyKey: restoreKey,
							Target: &pb.EntityRef{Type: seed.Type, Id: seed.ID}, Schema: &pb.SchemaRef{Name: seed.Type + ".restore", Version: 1}, Payload: []byte("{}")})
						if len(pending) >= SeedGroup && idx+1 < len(demos) {
							pending[len(pending)-1].IdempotencyKey += fmt.Sprintf("?seed-continue=%s|%s|%s|%t|%d", pkgID, memberID, runKey, restore, idx+1) + protocol.ContinuationSuffix
							break
						}
						continue
					}
				}
			}
			if !actionOnly {
				continue
			}
			if restore && !planned[key] {
				if len(seed.Then) == 0 || len(stepPending) == 0 || stepPending[0] == nil || !stepPending[0](seed.Type, val, seed.Then[0].Action) {
					continue
				}
				planned[key] = true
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
			pending = append(pending, &pb.Submission{TenantId: c.Tenant, PrincipalId: c.ID, Authority: AppID, IdempotencyKey: stepKey,
				Target: &pb.EntityRef{Type: seed.Type, Id: seed.ID}, Schema: &pb.SchemaRef{Name: seed.Type + "." + step.Action, Version: 1}, Payload: payload})
		}
		if len(pending) >= SeedGroup && idx+1 < len(demos) {
			pending[len(pending)-1].IdempotencyKey += fmt.Sprintf("?seed-continue=%s|%s|%s|%t|%d", pkgID, memberID, runKey, restore, idx+1) + protocol.ContinuationSuffix
			break
		}
	}
	for _, s := range pending {
		if refusal := submit(s); refusal != nil {
			return refusal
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

func ClearSeed(c platform.Caller, pkgID, runKey string, seeds []json.RawMessage, fromIdx int, model func(string) (reflect.Type, bool), submit func(*pb.Submission) *platform.Error) *platform.Error {
	type refEdge struct{ field, ref string }
	ledgers := map[string]bool{}
	refsOf := map[string][]refEdge{}
	if found, _, refusal := platform.Find[Object](c, platform.Query{Limit: 500}); refusal == nil {
		for _, obj := range found {
			if obj.Archived || obj.State != "published" {
				continue
			}
			typ := obj.Type()
			if obj.Ledger {
				ledgers[typ] = true
			}
			for _, f := range obj.Fields {
				if f.Type == "reference" && f.Ref != "" {
					refsOf[typ] = append(refsOf[typ], refEdge{field: GoName(f.Name), ref: f.Ref})
				}
			}
		}
	}
	pinned := map[string]bool{}
	var queue [][2]string
	enqueueRefs := func(typ string, val any) {
		rv := reflect.Indirect(reflect.ValueOf(val))
		if !rv.IsValid() || rv.Kind() != reflect.Struct {
			return
		}
		for _, edge := range refsOf[typ] {
			if fv := rv.FieldByName(edge.field); fv.IsValid() && fv.Kind() == reflect.String && fv.String() != "" {
				k := edge.ref + "/" + fv.String()
				if !pinned[k] {
					pinned[k] = true
					queue = append(queue, [2]string{edge.ref, fv.String()})
				}
			}
		}
	}
	for ledgerType := range ledgers {
		if target, ok := model(ledgerType); ok {
			if rows, _, err := c.FindOf(target, platform.Query{Limit: 10000}); err == nil {
				for _, row := range rows {
					enqueueRefs(ledgerType, row)
				}
			}
		}
	}
	for len(queue) > 0 {
		item := queue[0]
		queue = queue[1:]
		if target, ok := model(item[0]); ok {
			if val, exists := c.RecordValue(target, item[1]); exists {
				enqueueRefs(item[0], val)
			}
		}
	}
	memberID := cmp.Or(c.Member.ID, c.ID)
	start := len(seeds) - 1
	if fromIdx >= 0 && fromIdx < start {
		start = fromIdx
	}
	seen := map[string]bool{}
	for j := len(seeds) - 1; j > start; j-- {
		var prior struct {
			Kind string `json:"kind"`
			Type string `json:"type"`
			ID   string `json:"id"`
		}
		if json.Unmarshal(seeds[j], &prior) == nil && prior.Kind != "data" && prior.Type != "" && prior.ID != "" {
			seen[prior.Type+"/"+prior.ID] = true
		}
	}
	var pending []*pb.Submission
	nextIdx := -1
	for i := start; i >= 0; i-- {
		var seed struct {
			Kind string `json:"kind"`
			Type string `json:"type"`
			ID   string `json:"id"`
		}
		if json.Unmarshal(seeds[i], &seed) != nil || seed.Kind == "data" || seed.Type == "" || seed.ID == "" {
			continue
		}
		key := seed.Type + "/" + seed.ID
		if seen[key] || ledgers[seed.Type] || pinned[key] {
			continue
		}
		target, installed := model(seed.Type)
		if !installed {
			seen[key] = true
			continue
		}
		val, exists := c.RecordValue(target, seed.ID)
		if !exists {
			seen[key] = true
			continue
		}
		rv := reflect.Indirect(reflect.ValueOf(val))
		if rv.IsValid() && rv.Kind() == reflect.Struct {
			if archived := rv.FieldByName("Archived"); archived.IsValid() && archived.Kind() == reflect.Bool && archived.Bool() {
				seen[key] = true
				continue
			}
		}
		if len(pending) >= SeedGroup {
			nextIdx = i
			break
		}
		seen[key] = true
		clearKey := "clear-demo:" + pkgID + ":" + seed.Type + "/" + seed.ID
		if runKey != "" {
			clearKey = "clear-demo:" + pkgID + ":" + runKey + ":" + seed.Type + "/" + seed.ID
		}
		pending = append(pending, &pb.Submission{TenantId: c.Tenant, PrincipalId: c.ID, Authority: AppID, IdempotencyKey: clearKey,
			Target: &pb.EntityRef{Type: seed.Type, Id: seed.ID}, Schema: &pb.SchemaRef{Name: seed.Type + ".archive", Version: 1}, Payload: []byte("{}")})
	}
	if nextIdx >= 0 && len(pending) > 0 {
		pending[len(pending)-1].IdempotencyKey += fmt.Sprintf("?clear-continue=%s|%s|%s|%d", pkgID, memberID, runKey, nextIdx) + protocol.ContinuationSuffix
	}
	for _, s := range pending {
		if refusal := submit(s); refusal != nil {
			return refusal
		}
	}
	return nil
}

func referenceValueFits(kind string, raw json.RawMessage) bool {
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.UseNumber()
	var value any
	if dec.Decode(&value) != nil || dec.More() {
		return false
	}
	if value == nil {
		return true
	}
	num, isNum := "", false
	switch x := value.(type) {
	case json.Number:
		num, isNum = string(x), true
	}
	switch kind {
	case "integer":
		_, err := strconv.ParseInt(num, 10, 64)
		return isNum && err == nil
	case "decimal":
		_, err := platform.ParseDecimal(num)
		return isNum && err == nil
	case "float":
		f, err := strconv.ParseFloat(num, 64)
		return isNum && err == nil && !math.IsNaN(f) && !math.IsInf(f, 0)
	case "boolean":
		_, ok := value.(bool)
		return ok
	case "text", "longtext", "choice", "reference", "member", "date", "datetime":
		_, ok := value.(string)
		return ok
	case "money", "quantity":
		_, ok := value.(map[string]any)
		return ok
	}
	return true
}
