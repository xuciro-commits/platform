package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"platformserver/services/ontology"
	"slices"
	"strings"
	"unicode"

	"platformserver/platform"
	packagedesc "platformserver/services/devops/descriptor"
	computeauthoring "platformserver/services/functions/authoring"
	"platformserver/services/resources/publication"
)

const localesDir = "locales"

func objectFields(body *object) map[string]exprField {
	out := map[string]exprField{"id": {kind: "text"}, "state": {kind: "choice"}}
	list, _ := body.get("fields")
	items, _ := list.([]any)
	for _, item := range items {
		f := asObject(item)
		if f == nil {
			continue
		}
		out[text(f, "name")] = exprField{kind: fieldKind(text(f, "type")), ref: text(f, "ref"), inverse: text(f, "inverse"), live: f.has("live")}
	}
	return out
}

func compileAt(value any, s exprScope, want, at string) (any, error) {
	src, ok := value.(string)
	if !ok {
		return value, nil
	}
	out, err := compileExpr(src, s, want)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", at, err)
	}
	return out, nil
}

func expandSets(body *object) {
	value, ok := body.get("sets")
	declared := asObject(value)
	if !ok || declared == nil {
		return
	}
	list := []any{}
	collections := &object{}
	for _, name := range declared.order() {
		entry := &object{}
		spec := asObject(declared.values[name])
		target, _ := declared.values[name].(string)
		from, limit := name, any(float64(200))
		if spec != nil {
			target = text(spec, "object")
			if f := text(spec, "from"); f != "" {
				from = f
			}
			if l, ok := spec.get("limit"); ok {
				limit = l
			}
		}
		order := &object{}
		id := exprObject("", "text")
		id.set("ref", "id")
		order.set("expr", id)
		entry.set("direction", "inverse")
		entry.set("from", from)
		entry.set("limit", limit)
		entry.set("name", name)
		entry.set("object", target)
		entry.set("order", []any{order})
		list = append(list, entry)
		read := &object{}
		read.set("app", "build")
		read.set("object", target)
		read.set("policy", "complete")
		read.set("query", "")
		read.set("set", name)
		read.set("version", float64(0))
		collections.set(name, read)
	}
	body.set("sets", list)
	if _, ok := body.get("reads"); !ok {
		reads := &object{}
		reads.set("collections", collections)
		body.set("reads", reads)
	}
}

func expandCollections(body *object) {
	value, ok := body.get("collections")
	declared := asObject(value)
	if !ok || declared == nil {
		return
	}
	body.remove("collections")
	reads := asObject(body.values["reads"])
	if reads == nil {
		reads = &object{}
		body.set("reads", reads)
	}
	collections := asObject(reads.values["collections"])
	if collections == nil {
		collections = &object{}
		reads.set("collections", collections)
	}
	for _, name := range declared.order() {
		spec := asObject(declared.values[name])
		if spec == nil {
			continue
		}
		read := &object{}
		read.set("app", "build")
		read.set("policy", "complete")
		if proto := text(spec, "protocol"); proto != "" {
			read.set("protocol", proto)
			if fieldsVal, hasFields := spec.get("fields"); hasFields {
				read.set("fields", fieldsVal)
			}
			read.set("object", "protocol:"+proto)
			read.set("query", "")
			read.set("version", float64(0))
			collections.set(name, read)
			continue
		}
		if queryName := text(spec, "query"); queryName != "" {
			read.set("object", text(spec, "object"))
			read.set("query", queryName)
			ver := float64(1)
			if v, ok := spec.values["version"].(float64); ok && v > 0 {
				ver = v
			}
			read.set("version", ver)
			if of := text(spec, "of"); of != "" {
				if of != "$subject" && !strings.HasPrefix(of, "$subject.") && !strings.HasPrefix(of, "input.") {
					of = "$subject." + of
				}
				read.set("of", of)
			}
			collections.set(name, read)
			continue
		}
		setName := text(spec, "set")
		if setName == "" {
			setName = name
		}
		of := text(spec, "of")
		if of != "" && of != "$subject" && !strings.HasPrefix(of, "$subject.") && !strings.HasPrefix(of, "input.") {
			of = "$subject." + of
		}
		read.set("object", text(spec, "object"))
		if of != "" {
			read.set("of", of)
		}
		read.set("query", "")
		read.set("set", setName)
		read.set("version", float64(0))
		collections.set(name, read)
	}
}

func setNames(body *object) map[string]string {
	out := map[string]string{}
	value, _ := body.get("sets")
	list, _ := value.([]any)
	for _, item := range list {
		if set := asObject(item); set != nil {
			out[text(set, "name")] = text(set, "object")
		}
	}
	if reads := asObject(body.values["reads"]); reads != nil {
		if cols := asObject(reads.values["collections"]); cols != nil {
			for _, name := range cols.order() {
				if col := asObject(cols.values[name]); col != nil {
					target := text(col, "object")
					if proto := text(col, "protocol"); proto != "" {
						target = "protocol:" + proto
						col.set("object", "")
					}
					out[name] = target
				}
			}
		}
	}
	return out
}

func expandObject(body *object, path string, definitions map[string]*object, types map[string]map[string]exprField) error {
	self := refName("object", body)
	if !body.has("type") {
		body.set("type", self)
	}
	expandSets(body)
	expandCollections(body)
	if reads := asObject(body.values["reads"]); reads != nil {
		if cols := asObject(reads.values["collections"]); cols != nil {
			for _, cname := range cols.order() {
				col := asObject(cols.values[cname])
				proto := text(col, "protocol")
				if col != nil && proto != "" && !col.has("fields") {
					if pfields, ok := types["protocol:"+proto]; ok {
						flist := []any{}
						fnames := make([]string, 0, len(pfields))
						for fn := range pfields {
							if fn != "id" {
								fnames = append(fnames, fn)
							}
						}
						slices.Sort(fnames)
						for _, fn := range fnames {
							pf := pfields[fn]
							fo := &object{}
							fo.set("name", fn)
							fo.set("readOnly", true)
							fo.set("title", fn)
							fo.set("type", pf.kind)
							if pf.ref != "" {
								fo.set("ref", pf.ref)
							}
							flist = append(flist, fo)
						}
						col.set("fields", flist)
					}
				}
			}
		}
	}
	s := exprScope{objects: types, self: self, sets: setNames(body)}
	var priorBals map[string]map[string]string
	if isLedger, _ := body.values["ledger"].(bool); isLedger {
		priorBals = map[string]map[string]string{}
		if bList, ok := body.get("balances"); ok {
			bs, _ := bList.([]any)
			for _, elem := range bs {
				if b := asObject(elem); b != nil {
					mm := map[string]string{}
					ms, _ := b.values["measures"].([]any)
					for _, raw := range ms {
						if mName, ok := raw.(string); ok {
							mm[mName] = types[self][mName].kind
						}
					}
					priorBals[text(b, "name")] = mm
				}
			}
		}
	}
	list, _ := body.get("fields")
	fields, _ := list.([]any)
	for _, item := range fields {
		f := asObject(item)
		if f == nil {
			continue
		}
		kind := fieldKind(text(f, "type"))
		if formula, ok := f.get("formula"); ok {
			f.remove("formula")
			f.set("formulaExpr", formula)
		}
		for _, key := range []string{"from", "formulaExpr", "live"} {
			if value, ok := f.get(key); ok {
				fieldScope := s
				if key == "from" && priorBals != nil {
					fieldScope.priorBalances = priorBals
				}
				compiled, err := compileAt(value, fieldScope, kind, path+": field "+text(f, "name")+" "+key)
				if err != nil {
					return err
				}
				f.set(key, compiled)
			}
		}
	}
	if dep := asObject(body.values["depletion"]); dep != nil {
		if l := text(dep, "ledger"); l != "" && !strings.Contains(l, ".") && text(body, "namespace") != "" {
			dep.set("ledger", text(body, "namespace")+"."+l)
		}
		if when, ok := dep.get("when"); ok {
			compiled, err := compileAt(when, s, "boolean", path+": depletion when")
			if err != nil {
				return err
			}
			dep.set("when", compiled)
		}
	}
	// Balance constraints share the expression compiler.
	if list, ok := body.get("balances"); ok {
		balances, _ := list.([]any)
		for _, item := range balances {
			b := asObject(item)
			if b == nil {
				continue
			}
			if bfList, ok := b.get("fields"); ok {
				bfs, _ := bfList.([]any)
				balScope := exprScope{objects: types, self: self + "." + text(b, "name")}
				for _, bfElem := range bfs {
					if bf := asObject(bfElem); bf != nil {
						if liveVal, ok := bf.get("live"); ok {
							compiled, err := compileAt(liveVal, balScope, fieldKind(text(bf, "type")), path+": balance "+text(b, "name")+" field "+text(bf, "name")+" live")
							if err != nil {
								return err
							}
							bf.set("live", compiled)
						}
					}
				}
			}
			cs, _ := b.get("constraints")
			constraints, _ := cs.([]any)
			for _, item := range constraints {
				c := asObject(item)
				if c == nil {
					continue
				}
				if value, ok := c.get("expr"); ok {
					compiled, err := compileAt(value, s, "boolean", path+": balance "+text(b, "name")+" constraint "+text(c, "name"))
					if err != nil {
						return err
					}
					c.set("expr", compiled)
				}
			}
		}
	}
	list, _ = body.get("constraints")
	constraints, _ := list.([]any)
	for _, item := range constraints {
		if c := asObject(item); c != nil {
			if value, ok := c.get("expr"); ok {
				compiled, err := compileAt(value, s, "boolean", path+": constraint "+text(c, "name"))
				if err != nil {
					return err
				}
				c.set("expr", compiled)
			}
		}
	}
	if value, ok := body.get("createTransaction"); ok {
		creation := &object{}
		creation.set("transaction", value)
		if err := expandAction(creation, s, path+": createTransaction"); err != nil {
			return err
		}
		compiled, _ := creation.get("transaction")
		body.set("createTransaction", compiled)
	}
	value, declared := body.get("actions")
	actions, _ := value.([]any)
	if !declared {
		names := make([]string, 0, len(definitions))
		for name := range definitions {
			names = append(names, name)
		}
		slices.Sort(names)
		for _, name := range names {
			actions = append(actions, name)
		}
	}
	used := map[string]bool{}
	for i, item := range actions {
		if name, ok := item.(string); ok {
			definition, found := definitions[name]
			if !found {
				return fmt.Errorf("%s: action %s has no file actions/%s.yaml", path, name, name)
			}
			if !definition.has("name") {
				definition.set("name", name)
			}
			actions[i], used[name] = definition, true
		}
		action := asObject(actions[i])
		if action == nil {
			continue
		}
		if err := expandAction(action, s, path+": action "+text(action, "name")); err != nil {
			return err
		}
	}
	for name := range definitions {
		if !used[name] {
			return fmt.Errorf("%s: actions/%s.yaml is not listed in actions", path, name)
		}
	}
	if len(actions) > 0 {
		body.set("actions", actions)
	}
	var declaredObject ontology.Object
	if err := json.Unmarshal([]byte(stringify(body)), &declaredObject); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	lookup := func(typ string) (platform.RecordTypeInfo, bool) {
		fields, ok := types[typ]
		info := platform.RecordTypeInfo{Type: typ}
		for name, f := range fields {
			field := platform.FieldInfo{Name: name, Type: f.kind, Ref: f.ref, Inverse: f.inverse}
			if f.live {
				field.Provenance = "live"
			}
			info.Fields = append(info.Fields, field)
		}
		return info, ok
	}
	if err := ontology.NormalizeLedger(&declaredObject); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	if declaredObject.Ledger {
		raw, err := json.Marshal(declaredObject.Fields)
		if err != nil {
			return err
		}
		fields, err := parseJSON(raw)
		if err != nil {
			return err
		}
		body.set("fields", fields)
	}
	if err := ontology.CheckLedger(declaredObject, platform.NativeRules{}); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	if err := ontology.CheckLedgerCloseSource(declaredObject, lookup); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	if err := ontology.CheckStoredFormulas(declaredObject, lookup); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}

	return nil
}

func (o *object) has(key string) bool {
	_, ok := o.get(key)
	return ok
}

func expandAction(action *object, base exprScope, at string) error {
	s := base
	s.inputs, s.steps = map[string]exprField{}, map[string]string{}
	list, _ := action.get("inputs")
	inputs, _ := list.([]any)
	for _, item := range inputs {
		if input := asObject(item); input != nil {
			s.inputs[text(input, "name")] = exprField{kind: fieldKind(text(input, "type")), ref: text(input, "ref")}
		}
	}
	value, ok := action.get("transaction")
	txn := asObject(value)
	if !ok || txn == nil {
		return nil
	}
	if !txn.has("subject") {
		txn.set("subject", s.self)
	}
	expandCollections(txn)
	if reads := asObject(txn.values["reads"]); reads != nil {
		if cols := asObject(reads.values["collections"]); cols != nil {
			if s.sets == nil {
				s.sets = map[string]string{}
			}
			cloned := map[string]string{}
			for k, v := range s.sets {
				cloned[k] = v
			}
			for _, cname := range cols.order() {
				if col := asObject(cols.values[cname]); col != nil {
					target := text(col, "object")
					if proto := text(col, "protocol"); proto != "" {
						target = "protocol:" + proto
						col.set("object", "")
						if !col.has("fields") {
							if pfields, ok := s.objects[target]; ok {
								flist := []any{}
								fnames := make([]string, 0, len(pfields))
								for fn := range pfields {
									if fn != "id" {
										fnames = append(fnames, fn)
									}
								}
								slices.Sort(fnames)
								for _, fn := range fnames {
									pf := pfields[fn]
									fo := &object{}
									fo.set("name", fn)
									fo.set("readOnly", true)
									fo.set("title", fn)
									fo.set("type", pf.kind)
									if pf.ref != "" {
										fo.set("ref", pf.ref)
									}
									flist = append(flist, fo)
								}
								col.set("fields", flist)
							}
						}
					}
					cloned[cname] = target
				}
			}
			s.sets = cloned
		}
	}
	if guard, ok := txn.get("guard"); ok {
		compiled, err := compileAt(guard, s, "boolean", at+" guard")
		if err != nil {
			return err
		}
		txn.set("guard", compiled)
	}
	list, _ = txn.get("steps")
	steps, _ := list.([]any)
	return expandSteps(steps, &s, at)
}

func expandSteps(steps []any, s *exprScope, at string) error {
	for _, item := range steps {
		step := asObject(item)
		if step == nil {
			continue
		}
		if when, ok := step.get("when"); ok {
			compiled, err := compileAt(when, *s, "boolean", at+" step "+text(step, "name")+" when")
			if err != nil {
				return err
			}
			step.set("when", compiled)
		}
		if fe := asObject(step.values["forEach"]); fe != nil {
			if !step.has("name") {
				step.set("name", "each")
			}
			step.set("kind", "for-each")
			setName := text(fe, "set")
			rowType := s.sets[setName]
			if of := text(fe, "of"); of != "" {
				f, _, _, err := s.resolve(of)
				if err != nil || f.kind != "reference" {
					return fmt.Errorf("%s step %s: invalid forEach of %s", at, text(step, "name"), of)
				}
				rowType = ""
				for candidate, fields := range s.objects {
					for _, cf := range fields {
						if cf.ref == f.ref && cf.inverse == setName {
							rowType = candidate
						}
					}
				}
			}
			if rowType == "" {
				return fmt.Errorf("%s step %s: unknown forEach set %s", at, text(step, "name"), setName)
			}
			inner := *s
			inner.row = rowType
			subList, _ := fe.get("steps")
			subSteps, _ := subList.([]any)
			if err := expandSteps(subSteps, &inner, at+" step "+text(step, "name")); err != nil {
				return err
			}
			continue
		}
		if work := asObject(step.values["work"]); work != nil {
			if err := expandWorkStep(step, work, *s, at); err != nil {
				return err
			}
			continue
		}
		if use, ok := step.values["request"].(string); ok {
			if err := expandRequest(step, use, *s, at); err != nil {
				return err
			}
			continue
		}
		if prop := asObject(step.values["propagate"]); prop != nil {
			if !step.has("name") {
				step.set("name", "propagate")
			}
			step.set("kind", "propagate")
			for _, key := range []string{"branch", "leaf"} {
				tgt := asObject(prop.values[key])
				if tgt == nil {
					continue
				}
				tgtType := text(tgt, "type")
				if setObj := asObject(tgt.values["set"]); setObj != nil {
					changes := []any{}
					for _, field := range setObj.order() {
						ch := &object{}
						ch.set("field", field)
						if src, _ := setObj.values[field].(string); src == "$subject" {
							ch.set("from", "$subject")
						} else if strings.ReplaceAll(src, " ", "") == "me()" {
							ch.set("from", "$me")
						} else {
							want := s.objects[tgtType][field].kind
							raw := setObj.values[field]
							if _, isText := raw.(string); !isText {
								raw = literalSource(raw)
							}
							compiled, err := compileAt(raw, *s, want, at+" step "+text(step, "name")+" "+key+" "+field)
							if err != nil {
								return err
							}
							ch.set("expr", compiled)
						}
						changes = append(changes, ch)
					}
					tgt.remove("set")
					tgt.set("changes", changes)
				}
			}
			continue
		}
		if postObj := asObject(step.values["post"]); postObj != nil {
			if !step.has("name") {
				step.set("name", "post")
			}
			step.set("kind", "post")
			target, err := stepTarget(step, *s)
			if err != nil {
				return fmt.Errorf("%s step %s: %w", at, text(step, "name"), err)
			}
			if onVal, ok := postObj.get("on"); ok {
				compiled, err := compileAt(onVal, *s, "date", at+" step "+text(step, "name")+" post on")
				if err != nil {
					return err
				}
				postObj.set("on", compiled)
			}
			if amtVal, ok := postObj.get("amount"); ok {
				want := s.objects[target][text(postObj, "field")].kind
				compiled, err := compileAt(amtVal, *s, want, at+" step "+text(step, "name")+" post amount")
				if err != nil {
					return err
				}
				postObj.set("amount", compiled)
			}
			if legsVal, ok := postObj.get("legs"); ok {
				legs, _ := legsVal.([]any)
				for li, legElem := range legs {
					leg := asObject(legElem)
					if leg == nil {
						continue
					}
					legTarget := text(leg, "target")
					if legTarget == "" {
						legTarget = target
					}
					if setObj := asObject(leg.values["set"]); setObj != nil {
						changes := []any{}
						for _, field := range setObj.order() {
							ch := &object{}
							ch.set("field", field)
							if src, _ := setObj.values[field].(string); src == "$subject" {
								ch.set("from", "$subject")
							} else if strings.ReplaceAll(src, " ", "") == "me()" {
								ch.set("from", "$me")
							} else {
								want := s.objects[legTarget][field].kind
								raw := setObj.values[field]
								if _, isText := raw.(string); !isText {
									raw = literalSource(raw)
								}
								compiled, err := compileAt(raw, *s, want, fmt.Sprintf("%s step %s leg %d %s", at, text(step, "name"), li, field))
								if err != nil {
									return err
								}
								ch.set("expr", compiled)
							}
							changes = append(changes, ch)
						}
						leg.remove("set")
						leg.set("changes", changes)
					}
				}
			}
			continue
		}
		target, err := stepTarget(step, *s)
		if err != nil {
			return fmt.Errorf("%s step %s: %w", at, text(step, "name"), err)
		}
		if set := asObject(step.values["set"]); set != nil {
			changes := []any{}
			for _, field := range set.order() {
				change := &object{}
				change.set("field", field)
				if src, _ := set.values[field].(string); src == "$subject" {
					change.set("from", "$subject")
				} else if strings.ReplaceAll(src, " ", "") == "me()" {
					change.set("from", "$me")
				} else {
					want := s.objects[target][field].kind
					raw := set.values[field]
					if _, isText := raw.(string); !isText {
						raw = literalSource(raw)
					}
					compiled, err := compileAt(raw, *s, want, at+" step "+text(step, "name")+" "+field)
					if err != nil {
						return err
					}
					change.set("expr", compiled)
				}
				changes = append(changes, change)
			}
			step.remove("set")
			step.set("changes", changes)
		}
		s.steps[text(step, "name")] = target
	}
	return nil
}

func expandRequest(step *object, use string, s exprScope, at string) error {
	if !step.has("name") {
		step.set("name", "request")
	}
	payload := []any{}
	if with := asObject(step.values["with"]); with != nil {
		for _, field := range with.order() {
			raw := with.values[field]
			if _, isText := raw.(string); !isText {
				raw = literalSource(raw)
			}
			compiled, err := compileAt(raw, s, "", at+" step "+text(step, "name")+" "+field)
			if err != nil {
				return err
			}
			set := &object{}
			set.set("field", field)
			set.set("expr", compiled)
			payload = append(payload, set)
		}
		step.remove("with")
	}
	request := &object{}
	request.set("use", use)
	for _, flag := range []string{"deferred", "optional"} {
		if v, ok := step.get(flag); ok {
			request.set(flag, v)
			step.remove(flag)
		}
	}
	if reply := text(step, "reply"); reply != "" {
		reply = strings.TrimPrefix(reply, s.self+".")
		request.set("reply", reply)
		step.remove("reply")
	}
	if key, ok := step.get("key"); ok {
		compiled, err := compileAt(key, s, "text", at+" step "+text(step, "name")+" key")
		if err != nil {
			return err
		}
		request.set("key", compiled)
		step.remove("key")
	}
	request.set("payload", payload)
	step.set("kind", "request")
	step.set("request", request)
	return nil
}

func stepTarget(step *object, s exprScope) (string, error) {
	value, _ := step.get("target")
	if raw, ok := value.(string); ok {
		target := &object{}
		switch {
		case raw == "$subject":
			target.set("type", s.self)
			target.set("id", "$subject")
		case raw == "$item":
			if s.row == "" {
				return "", fmt.Errorf("$item is used outside a forEach step")
			}
			target.set("type", s.row)
			target.set("id", "$item")
		case strings.HasPrefix(raw, "row."):
			if s.row == "" {
				return "", fmt.Errorf("%s is used outside a forEach step", raw)
			}
			via := strings.TrimPrefix(raw, "row.")
			f, ok := s.objects[s.row][via]
			if !ok || f.kind != "reference" {
				return "", fmt.Errorf("%s is not a reference of %s", via, s.row)
			}
			target.set("type", f.ref)
			target.set("via", raw)
		case strings.HasPrefix(raw, "$subject."):
			via := strings.TrimPrefix(raw, "$subject.")
			f, ok := s.objects[s.self][via]
			if !ok || f.kind != "reference" {
				return "", fmt.Errorf("%s is not a reference of %s", via, s.self)
			}
			target.set("type", f.ref)
			target.set("via", via)
		default:
			target.set("type", raw)
		}
		step.set("target", target)
		if !step.has("kind") {
			if target.has("id") || target.has("via") {
				step.set("kind", "update")
			} else {
				step.set("kind", "create")
			}
		}
		if !step.has("name") && raw == "$subject" {
			step.set("name", "subject")
		}
		value = target
	}
	if target := asObject(value); target != nil {
		return text(target, "type"), nil
	}
	return "", nil
}

func expandFlow(body *object, types map[string]map[string]exprField, at string) error {
	definition := asObject(body.values["definition"])
	if definition == nil {
		return nil
	}
	if trigger, ok := definition.get("trigger"); ok {
		compiled, err := compileAt(trigger, exprScope{objects: types, json: true}, "boolean", at+" trigger")
		if err != nil {
			return err
		}
		definition.set("trigger", compiled)
	}
	return nil
}

func expandCompute(body *object, at string) (*object, error) {
	if !body.has("rows") {
		return body, nil
	}
	var tb computeauthoring.Table
	if err := json.Unmarshal([]byte(stringify(body)), &tb); err != nil {
		return nil, fmt.Errorf("%s: %w", at, err)
	}
	if tb.Proposal && len(tb.Outputs) == 0 {
		tb.Outputs = []computeauthoring.TableColumn{{Name: "proposal", Type: "text"}}
	}
	if err := tb.NormalizeRules(); err != nil {
		return nil, fmt.Errorf("%s: %w", at, err)
	}
	return asObject(toValue(tb.Definition())), nil
}

func expandObservation(body *object, types map[string]map[string]exprField, at string) error {
	refObj := func(kind, name string) *object {
		o := &object{}
		o.set("app", "build")
		o.set("kind", kind)
		o.set("name", name)
		return o
	}
	if conn := text(body, "connection"); conn != "" {
		body.set("connection", refObj("connection", conn))
	}
	objName := text(body, "object")
	if objName != "" {
		body.set("object", refObj("object", objName))
	} else if objRef := asObject(body.values["object"]); objRef != nil {
		objName = text(objRef, "name")
	}
	if sb := asObject(body.values["subjectBinding"]); sb != nil {
		if sbObj := text(sb, "object"); sbObj != "" {
			sb.set("object", refObj("object", sbObj))
		}
	}
	if iv := asObject(body.values["intervals"]); iv != nil {
		if when, ok := iv.get("when"); ok {
			valKind := "decimal"
			switch text(iv, "valueKind") {
			case "float":
				valKind = "float"
			case "choice":
				valKind = "choice"
			case "boolean":
				valKind = "boolean"
			case "text":
				valKind = "text"
			}
			sampleVars := map[string]exprField{
				"sample.inside":   {kind: "boolean"},
				"sample.x":        {kind: "decimal"},
				"sample.y":        {kind: "decimal"},
				"sample.accuracy": {kind: "decimal"},
				"sample.value":    {kind: valKind},
			}
			compiled, err := compileAt(when, exprScope{objects: map[string]map[string]exprField{"$obs:sample": sampleVars}, self: "$obs:sample"}, "boolean", at+" intervals when")
			if err != nil {
				return err
			}
			iv.set("when", compiled)
		}
	}
	if dec := asObject(body.values["decision"]); dec != nil {
		if act := text(dec, "action"); act != "" {
			dec.set("action", refObj("action", act))
		}
		decVars := map[string]exprField{
			"record.id":          {kind: "text"},
			"observation.latest": {kind: "decimal"},
			"observation.lastat": {kind: "datetime"},
			"intervals.count":    {kind: "integer"},
			"intervals.since":    {kind: "datetime"},
			"intervals.until":    {kind: "datetime"},
		}
		for fn, ff := range types[objName] {
			decVars["record."+fn] = ff
		}
		decScope := exprScope{objects: map[string]map[string]exprField{"$obs:decision": decVars}, self: "$obs:decision"}
		if when, ok := dec.get("when"); ok {
			compiled, err := compileAt(when, decScope, "boolean", at+" decision when")
			if err != nil {
				return err
			}
			dec.set("when", compiled)
		}
		if inObj := asObject(dec.values["inputs"]); inObj != nil {
			for _, k := range inObj.order() {
				compiled, err := compileAt(inObj.values[k], decScope, "", at+" decision input "+k)
				if err != nil {
					return err
				}
				inObj.set(k, compiled)
			}
		}
	}
	return nil
}

func standardPage(source *object, title string) *object {
	full := refName("object", source)
	fields := []any{}
	list, _ := source.get("fields")
	items, _ := list.([]any)
	for _, item := range items {
		f := &object{}
		f.set("name", text(asObject(item), "name"))
		fields = append(fields, f)
	}
	value := func(raw string) any {
		parsed, err := parseJSON([]byte(raw))
		if err != nil {
			panic(err)
		}
		return parsed
	}
	ref := value(`{"app":"build","kind":"object","name":` + quoteJSON(full) + `}`)
	binding := func(id, widget, mode string) any {
		ports := &object{}
		ports.set("selectionMode", mode)
		ports.set("widget", widget)
		if widget == "table" {
			ports.set("parentable", "true")
		}
		model := &object{}
		model.set("fields", fields)
		model.set("type", full)
		b := &object{}
		b.set("fields", fields)
		b.set("id", id)
		b.set("kind", "record")
		b.set("model", model)
		b.set("object", ref)
		b.set("owner", "binding:"+id)
		b.set("ports", ports)
		return b
	}
	page := &object{}
	page.set("actionTriggers", value(`[{"actions":[{"app":"build","kind":"action","name":`+quoteJSON(full+".create")+`},{"app":"build","kind":"action","name":`+quoteJSON(full+".edit")+`}],"binding":"page","id":"page"},{"binding":"list","id":"list","owner":"binding:list"},{"binding":"detail","id":"detail","owner":"binding:detail"}]`))
	if ledger, _ := source.values["ledger"].(bool); ledger {
		page.set("actionTriggers", value(`[{"actions":[{"app":"build","kind":"action","name":`+quoteJSON(full+".create")+`}],"binding":"page","id":"page"},{"binding":"list","id":"list","owner":"binding:list"},{"binding":"detail","id":"detail","owner":"binding:detail"}]`))
	}
	page.set("dataBindings", []any{binding("list", "table", "write"), binding("detail", "detail", "read")})
	page.set("format", float64(4))
	page.set("inputSchema", &object{})
	page.set("name", full)
	page.set("object", ref)
	page.set("scopeVisibility", value(`{"owners":{"detail":"binding:detail","list":"binding:list"},"root":"page","scopes":[{"id":"page","kind":"page"},{"binding":"list","id":"binding:list","kind":"page","parent":"page"},{"binding":"detail","id":"binding:detail","kind":"page","parent":"page"}]}`))
	page.set("title", title)
	page.set("widgetSpec", value(`{"body":{"document":null,"layout":"list-detail","sections":[{"binding":"list","id":"list","triggers":["list"]},{"binding":"detail","id":"detail","triggers":["detail"]}]},"format":"platform.page.web.v1"}`))
	return page
}

func quoteJSON(s string) string {
	var b strings.Builder
	quote(&b, s)
	return b.String()
}

func readLocales(dir string) (map[string]*object, error) {
	entries, err := os.ReadDir(filepath.Join(dir, localesDir))
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	out := map[string]*object{}
	for _, entry := range entries {
		if entry.IsDir() || filepath.Ext(entry.Name()) != ".yaml" {
			return nil, fmt.Errorf("%s/%s: a locale is <language>.yaml", localesDir, entry.Name())
		}
		value, err := readYAML(filepath.Join(dir, localesDir, entry.Name()))
		if err != nil {
			return nil, err
		}
		words := asObject(value)
		if words == nil {
			return nil, fmt.Errorf("%s/%s: a mapping from source text to translation", localesDir, entry.Name())
		}
		out[strings.TrimSuffix(entry.Name(), ".yaml")] = words
	}
	return out, nil
}

func expand(dir string, manifest *object, resources []resource, previous *platform.PackageDescriptor, version string, external map[string]map[string]exprField, migrationsOut *[]any, viewsOut ...*[]any) ([]resource, error) {
	released := previous != nil && previous.Version == version
	types := map[string]map[string]exprField{}
	for name, fields := range external {
		types[name] = fields
	}
	types["enterprise.element"] = map[string]exprField{"id": {kind: "text"}, "name": {kind: "text"}, "stereotype": {kind: "text"}, "kind": {kind: "text"}}
	types["files.file"] = map[string]exprField{"target": {kind: "text"}, "contentType": {kind: "text"}, "hash": {kind: "text"}}
	definitions := map[string]map[string]*object{}
	var out []resource
	for _, r := range resources {
		if r.ref.Kind == "action" && strings.HasPrefix(r.ref.Name, "@") {
			parts := strings.Split(strings.TrimPrefix(r.ref.Name, "@"), "/")
			objectDir, verb := parts[1], strings.TrimSuffix(parts[3], ".yaml")
			if definitions[objectDir] == nil {
				definitions[objectDir] = map[string]*object{}
			}
			definitions[objectDir][verb] = asObject(r.body)
			continue
		}
		if r.ref.Kind == "contract" {
			registerContractTypes(asObject(r.body), types)
		}
		if r.ref.Kind == "object" {
			types[r.ref.Name] = objectFields(asObject(r.body))
			body := asObject(r.body)
			if ledger, _ := body.values["ledger"].(bool); ledger {
				fields := types[r.ref.Name]
				fields["on"] = exprField{kind: "date"}
				fields["reverses"] = exprField{kind: "reference", ref: r.ref.Name}
				fields["reversed"] = exprField{kind: "boolean", live: true}
				list, _ := body.values["balances"].([]any)
				for _, item := range list {
					b := asObject(item)
					if b == nil {
						continue
					}
					projected := map[string]exprField{"id": {kind: "text"}}
					for _, part := range []string{"keys", "measures"} {
						items, _ := b.values[part].([]any)
						for _, raw := range items {
							if name, ok := raw.(string); ok {
								projected[name] = fields[name]
							}
						}
					}
					if bfs, ok := b.values["fields"].([]any); ok {
						for _, bfElem := range bfs {
							if bf := asObject(bfElem); bf != nil {
								projected[text(bf, "name")] = exprField{kind: fieldKind(text(bf, "type")), ref: text(bf, "ref"), live: true}
							}
						}
					}
					types[r.ref.Name+"."+text(b, "name")] = projected
				}
			}
			if protos, ok := body.values["protocols"].([]any); ok {
				for _, pElem := range protos {
					pb := asObject(pElem)
					if pb == nil || !pb.has("inFlight") {
						continue
					}
					inf := asObject(pb.values["inFlight"])
					projected := map[string]exprField{
						"id":     {kind: "text"},
						"action": {kind: "text"},
						"state":  {kind: "choice"},
						"error":  {kind: "text"},
					}
					for k, v := range types[r.ref.Name] {
						projected[k] = v
					}
					objectDir := strings.Split(filepath.ToSlash(r.path), "/")[1]
					for _, actBody := range definitions[objectDir] {
						if inList, ok := actBody.values["inputs"].([]any); ok {
							for _, inElem := range inList {
								if inObj := asObject(inElem); inObj != nil {
									projected[text(inObj, "name")] = exprField{kind: fieldKind(text(inObj, "type")), ref: text(inObj, "ref")}
								}
							}
						}
					}
					if inf != nil && text(inf, "by") != "" && text(inf, "ref") != "" {
						projected[text(inf, "by")] = exprField{kind: "reference", ref: text(inf, "ref"), inverse: text(inf, "inverse")}
					}
					types[r.ref.Name+".inflight"] = projected
				}
			}
		}
		out = append(out, r)
	}
	pages := map[string]bool{}
	objects := map[string]*object{}
	var apps []*object
	var contracts []*object
	computeWordings := map[platform.AssetRef]*object{}
	for i := range out {
		r := &out[i]
		body := asObject(r.body)
		if icon := text(body, "icon"); !released && icon != "" && (r.ref.Kind == "object" || r.ref.Kind == "app") && !slices.Contains(packagedesc.Icons, icon) {
			return nil, fmt.Errorf("%s: icon %q is not one of the platform icons (Heroicons outline names, e.g. user-plus, briefcase, building-office-2)", r.path, icon)
		}
		switch r.ref.Kind {
		case "object":
			objectDir := strings.Split(filepath.ToSlash(r.path), "/")[1]
			if err := expandObject(body, r.path, definitions[objectDir], types); err != nil {
				return nil, err
			}
			delete(definitions, objectDir)
			objects[r.ref.Name] = body
		case "flow":
			if err := expandFlow(body, types, r.path); err != nil {
				return nil, err
			}
		case "compute":
			if body.has("rows") {
				authored := &object{}
				for _, k := range []string{"title", "description", "inputs", "outputs", "roles"} {
					if v, ok := body.get(k); ok {
						authored.set(k, v)
					}
				}
				computeWordings[r.ref] = authored
			}
			expanded, err := expandCompute(body, r.path)
			if err != nil {
				return nil, err
			}
			r.body = expanded
		case "observation":
			if err := expandObservation(body, types, r.path); err != nil {
				return nil, err
			}
		case "page":
			pages[r.ref.Name] = true
		case "app":
			apps = append(apps, body)
		case "contract":
			contracts = append(contracts, body)
		}
	}
	for objectDir := range definitions {
		return nil, fmt.Errorf("objects/%s/actions: no object.yaml beside them", objectDir)
	}
	for _, app := range apps {
		list, _ := app.get("pages")
		names, _ := list.([]any)
		for _, item := range names {
			name, _ := item.(string)
			body, isObject := objects[name]
			if pages[name] || !isObject {
				continue
			}
			pages[name] = true
			out = append(out, resource{ref: assetRef("page", name), path: "objects/" + text(body, "name") + "/page.yaml", body: standardPage(body, text(body, "plural"))})
		}
	}
	migrations, migrationWords, err := readAndExpandMigrations(dir, manifest, previous, types)
	if err != nil {
		return nil, err
	}
	if migrationsOut != nil {
		*migrationsOut = migrations
	}
	views, viewWords, err := readAndExpandViews(dir, manifest, types)
	if err != nil {
		return nil, err
	}
	if len(viewsOut) > 0 && viewsOut[0] != nil {
		*viewsOut[0] = views
	}
	for _, app := range apps {
		gList, _ := app.get("groups")
		groups, _ := gList.([]any)
		ns := strings.TrimSpace(text(manifest, "namespace"))
		var qualifyCanvasGroups func([]any)
		qualifyCanvasGroups = func(gs []any) {
			for _, elem := range gs {
				g := asObject(elem)
				if g == nil {
					continue
				}
				eList, _ := g.get("entries")
				es, _ := eList.([]any)
				for _, eElem := range es {
					eObj := asObject(eElem)
					if eObj != nil && (text(eObj, "kind") == "canvas" || text(eObj, "kind") == "report") && text(eObj, "object") != "" {
						eObj.set("object", qualifyCustomViewObject(text(eObj, "object"), ns, types))
					}
				}
				subList, _ := g.get("groups")
				subs, _ := subList.([]any)
				qualifyCanvasGroups(subs)
			}
		}
		qualifyCanvasGroups(groups)
	}
	locales, err := readLocales(dir)
	if err != nil {
		return nil, err
	}
	if len(locales) > 0 {
		names := make([]string, 0, len(locales))
		for name := range locales {
			names = append(names, name)
		}
		slices.Sort(names)
		wanted := map[string]bool{}
		if manifest != nil {
			for _, key := range []string{"title", "description"} {
				if s := strings.TrimSpace(text(manifest, key)); s != "" {
					wanted[s] = true
				}
			}
		}
		for _, r := range out {
			if authored, ok := computeWordings[r.ref]; ok {
				wording(authored, "", "", wanted)
				continue
			}
			wording(r.body, "", "", wanted)
		}
		for w := range migrationWords {
			wanted[w] = true
		}
		for w := range viewWords {
			wanted[w] = true
		}
		pkgLanguages := &object{}
		if manifest != nil {
			if existing := asObject(manifest.values["languages"]); existing != nil {
				pkgLanguages = existing
			}
		}
		for _, name := range names {
			if pkgLanguages.has(name) {
				return nil, fmt.Errorf("%s/%s.yaml and package.yaml both translate %s", localesDir, name, name)
			}
			var missing []string
			for src := range wanted {
				if !localeHas(locales[name], src) {
					missing = append(missing, src)
				}
			}
			if len(missing) > 0 {
				slices.Sort(missing)
				return nil, fmt.Errorf("%s/%s.yaml has no translation for %d texts: %q", localesDir, name, len(missing), missing)
			}
			pkgLanguages.set(name, locales[name])
		}
		if manifest != nil {
			manifest.set("languages", pkgLanguages)
		}
		for _, app := range apps {
			languages := asObject(app.values["languages"])
			if languages == nil {
				languages = &object{}
			}
			for _, name := range names {
				if languages.has(name) {
					return nil, fmt.Errorf("%s/%s.yaml and the application both translate %s", localesDir, name, name)
				}
				languages.set(name, locales[name])
			}
			app.set("languages", languages)
		}
		if len(apps) == 0 {
			for _, contract := range contracts {
				languages := asObject(contract.values["languages"])
				if languages == nil {
					languages = &object{}
				}
				for _, name := range names {
					languages.set(name, locales[name])
				}
				contract.set("languages", languages)
			}
		}
	}
	sortResources(out)
	return out, nil
}

func localeHas(words *object, src string) bool {
	if !strings.ContainsFunc(src, unicode.IsLetter) {
		return true
	}
	if strings.TrimSpace(text(words, src)) != "" {
		return true
	}
	upper := strings.ToUpper(src[:1]) + src[1:]
	return strings.TrimSpace(text(words, upper)) != ""
}

func literalSource(value any) string {
	switch v := value.(type) {
	case bool:
		if v {
			return "true"
		}
		return "false"
	case float64:
		return jsNumber(v)
	}
	return fmt.Sprint(value)
}

func assetRef(kind, name string) platform.AssetRef {
	return platform.AssetRef{App: "build", Kind: platform.AssetKind(kind), Name: name}
}

func sortResources(list []resource) {
	slices.SortFunc(list, func(a, b resource) int { return publication.CompareAssetRef(a.ref, b.ref) })
}

var (
	worded      = map[string]bool{"title": true, "plural": true, "description": true, "help": true, "oneOf": true, "message": true, "body": true, "exit": true, "label": true, "ask": true}
	systemRoles = map[string]bool{"": true, "*": true, "builder": true, "admin": true, "auditor": true}
)

func wording(value any, key, within string, into map[string]bool) {
	switch v := value.(type) {
	case *object:
		if key == "levels" && within != "levels" {
			for _, role := range v.order() {
				if !systemRoles[role] {
					into[role] = true
				}
			}
		}
		nextWithin := within
		if key == "ask" {
			nextWithin = "ask"
		}
		for _, k := range v.order() {
			wording(v.values[k], k, nextWithin, into)
		}
	case []any:
		for _, item := range v {
			wording(item, key, key, into)
		}
	case string:
		trimmed := strings.TrimSpace(v)
		switch {
		case (worded[key] || within == "ask" || key == "group" && within == "fields") && trimmed != "":
			into[v] = true
		case (within == "roles" || within == "read" || within == "write" || key == "role" && (within == "access" || within == "levels")) && !systemRoles[trimmed]:
			into[trimmed] = true
		case key == "choices":
			for _, choice := range strings.Split(v, ",") {
				choice = strings.TrimSpace(choice)
				if _, label, ok := strings.Cut(choice, ":"); ok {
					if strings.TrimSpace(label) != "" {
						into[strings.TrimSpace(label)] = true
					}
				} else if choice != "" {
					into[choice] = true
				}
			}
		}
	}
}
