package main

import (
	"fmt"
	"maps"
	"path/filepath"
	"strings"

	"platformserver/platform"
)

const migrationsFile = "migrations.yaml"

func readAndExpandMigrations(
	dir string,
	manifest *object,
	previous *platform.PackageDescriptor,
	currentTypes map[string]map[string]exprField,
) ([]any, map[string]bool, error) {
	path := filepath.Join(dir, migrationsFile)
	if !exists(path) {
		return nil, nil, nil
	}
	rawVal, err := readYAML(path)
	if err != nil {
		return nil, nil, err
	}
	doc := asObject(rawVal)
	if doc == nil {
		return nil, nil, fmt.Errorf("%s: expected a mapping with migrations list", migrationsFile)
	}
	rawList, ok := doc.get("migrations")
	if !ok {
		return nil, nil, fmt.Errorf("%s: migrations is a list", migrationsFile)
	}
	items, ok := rawList.([]any)
	if !ok {
		return nil, nil, fmt.Errorf("%s: migrations is a list", migrationsFile)
	}
	ns := ""
	if manifest != nil {
		ns = strings.TrimSpace(text(manifest, "namespace"))
	}
	qualify := func(name string) string {
		trimmed := strings.TrimSpace(name)
		if trimmed != "" && ns != "" && !strings.Contains(trimmed, ".") {
			return ns + "." + trimmed
		}
		return trimmed
	}

	words := map[string]bool{}
	prevFields := map[string]map[string]exprField{}
	if previous != nil && previous.Blueprint != nil {
		for _, asset := range previous.Blueprint.Assets {
			if asset.Ref.Kind != platform.AssetObject {
				continue
			}
			if prevObj := previousObject(previous, asset.Ref); prevObj != nil {
				fm := map[string]exprField{"id": {kind: "text"}, "state": {kind: "choice"}}
				for _, f := range prevObj.Fields {
					fm[f.Name] = exprField{
						kind:    fieldKind(f.Type),
						ref:     f.Ref,
						inverse: f.Inverse,
						live:    f.Live != nil,
					}
				}
				prevFields[asset.Ref.Name] = fm
			}
		}
	}

	// Evolve virtual types across steps in migrations.yaml so multi-step chains resolve intermediate fields cleanly.
	evolvedTypes := make(map[string]map[string]exprField, len(currentTypes)+len(prevFields))
	for k, v := range currentTypes {
		evolvedTypes[k] = maps.Clone(v)
	}
	for k, v := range prevFields {
		merged := maps.Clone(evolvedTypes[k])
		if merged == nil {
			merged = map[string]exprField{}
		}
		for fn, ff := range v {
			merged[fn] = ff
		}
		evolvedTypes[k] = merged
	}

	for idx, elem := range items {
		step := asObject(elem)
		if step == nil {
			return nil, nil, fmt.Errorf("%s: migration %d must be a mapping", migrationsFile, idx+1)
		}
		if step.has("to") && strings.TrimSpace(text(step, "to")) == "" {
			step.remove("to")
		} else if !step.has("to") && manifest != nil && text(manifest, "version") != "" {
			step.set("to", text(manifest, "version"))
		}
		if title := strings.TrimSpace(text(step, "title")); title != "" {
			words[text(step, "title")] = true
		}

		if objListVal, hasObjs := step.get("objects"); hasObjs {
			objList, ok := objListVal.([]any)
			if !ok {
				return nil, nil, fmt.Errorf("%s: migration %d objects must be a list", migrationsFile, idx+1)
			}
			for _, objElem := range objList {
				om := asObject(objElem)
				if om == nil {
					return nil, nil, fmt.Errorf("%s: migration %d object entry must be a mapping", migrationsFile, idx+1)
				}
				fullObj := qualify(text(om, "object"))
				om.set("object", fullObj)

				scopeFields := maps.Clone(evolvedTypes[fullObj])
				if scopeFields == nil {
					scopeFields = map[string]exprField{"id": {kind: "text"}, "state": {kind: "choice"}}
				}
				if hints := asObject(om.values["fromFields"]); hints != nil {
					for _, hn := range hints.order() {
						if hSpec := asObject(hints.values[hn]); hSpec != nil {
							scopeFields[hn] = exprField{kind: fieldKind(text(hSpec, "type")), ref: text(hSpec, "ref")}
						} else if hType, isStr := hints.values[hn].(string); isStr {
							scopeFields[hn] = exprField{kind: fieldKind(strings.TrimSpace(hType))}
						}
					}
					om.remove("fromFields")
				}
				if ren := asObject(om.values["renameFields"]); ren != nil {
					for _, oldName := range ren.order() {
						newName := strings.TrimSpace(text(ren, oldName))
						if oldF, exists := scopeFields[oldName]; exists && newName != "" {
							scopeFields[newName] = oldF
						}
					}
				}

				scopeMap := make(map[string]map[string]exprField, len(evolvedTypes)+1)
				for k, v := range evolvedTypes {
					scopeMap[k] = v
				}
				scopeMap[fullObj] = scopeFields
				scope := exprScope{objects: scopeMap, self: fullObj}

				if fListVal, hasFields := om.get("fields"); hasFields {
					fList, ok := fListVal.([]any)
					if !ok {
						return nil, nil, fmt.Errorf("%s: object %s fields must be a list", migrationsFile, fullObj)
					}
					for _, fElem := range fList {
						fm := asObject(fElem)
						if fm == nil {
							return nil, nil, fmt.Errorf("%s: object %s field migration must be a mapping", migrationsFile, fullObj)
						}
						targetField := strings.TrimSpace(text(fm, "field"))
						wantKind := ""
						if curObjFields, ok := currentTypes[fullObj]; ok {
							if tf, ok := curObjFields[targetField]; ok {
								wantKind = tf.kind
							}
						}
						exprVal, hasExpr := fm.get("expr")
						if !hasExpr {
							return nil, nil, fmt.Errorf("%s: object %s field %s needs expr", migrationsFile, fullObj, targetField)
						}
						if _, isObj := exprVal.(*object); !isObj {
							if _, isText := exprVal.(string); !isText {
								exprVal = literalSource(exprVal)
							}
						}
						compiled, err := compileAt(exprVal, scope, wantKind, fmt.Sprintf("%s: object %s field %s", migrationsFile, fullObj, targetField))
						if err != nil {
							return nil, nil, err
						}
						fm.set("expr", compiled)
						if compObj := asObject(compiled); compObj != nil && text(compObj, "kind") != "" {
							scopeFields[targetField] = exprField{kind: text(compObj, "kind")}
						}
					}
				}
				evolvedTypes[fullObj] = scopeFields
			}
		}

		qualifyWork := func(name string) string {
			trimmed := strings.TrimSpace(name)
			if trimmed == "" || ns == "" || strings.HasPrefix(trimmed, ns+".") {
				return trimmed
			}
			if !strings.Contains(trimmed, ".") {
				return ns + "." + trimmed
			}
			if prefix, rest, ok := strings.Cut(trimmed, "."); ok && rest != "" {
				if evolvedTypes[ns+"."+prefix] != nil {
					return ns + "." + prefix + "." + rest
				}
			}
			return trimmed
		}
		if workListVal, hasWork := step.get("work"); hasWork {
			workList, ok := workListVal.([]any)
			if !ok {
				return nil, nil, fmt.Errorf("%s: migration %d work must be a list", migrationsFile, idx+1)
			}
			for _, wElem := range workList {
				wm := asObject(wElem)
				if wm == nil {
					return nil, nil, fmt.Errorf("%s: migration %d work entry must be a mapping", migrationsFile, idx+1)
				}
				if from := strings.TrimSpace(text(wm, "from")); from != "" {
					wm.set("from", qualifyWork(from))
				}
				if to := strings.TrimSpace(text(wm, "to")); to != "" {
					wm.set("to", qualifyWork(to))
				}
				if reason := strings.TrimSpace(text(wm, "reason")); reason != "" {
					words[text(wm, "reason")] = true
				}
			}
		}
	}
	return items, words, nil
}
