package main

import (
	"cmp"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"platformserver/kernel/protocol"
)

const viewsDir = "views"

func qualifyCustomViewObject(raw, namespace string, knownTypes map[string]map[string]exprField) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if _, ok := knownTypes[s]; ok {
		return s
	}
	if !strings.Contains(s, ".") && namespace != "" {
		if _, ok := knownTypes[namespace+"."+s]; ok {
			return namespace + "." + s
		}
		return namespace + "." + s
	}
	return s
}

func qualifyCustomViewAction(raw, primaryObj, namespace string, knownTypes map[string]map[string]exprField) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	parts := strings.Split(s, ".")
	switch len(parts) {
	case 1:
		if primaryObj != "" {
			return primaryObj + "." + s
		}
	case 2:
		if namespace != "" {
			if _, ok := knownTypes[namespace+"."+parts[0]]; ok {
				return namespace + "." + s
			}
		}
	}
	return s
}

func readAndExpandViews(dir string, manifest *object, types map[string]map[string]exprField) ([]any, map[string]bool, error) {
	root := filepath.Join(dir, viewsDir)
	entries, err := os.ReadDir(root)
	if os.IsNotExist(err) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	namespace := ""
	if manifest != nil {
		namespace = cmp.Or(strings.TrimSpace(text(manifest, "namespace")), strings.TrimSpace(text(manifest, "id")))
	}
	var yamlFiles []string
	for _, entry := range entries {
		if entry.IsDir() {
			return nil, nil, fmt.Errorf("%s/%s: subdirectories are not supported under %s", viewsDir, entry.Name(), viewsDir)
		}
		ext := filepath.Ext(entry.Name())
		switch ext {
		case ".yaml":
			yamlFiles = append(yamlFiles, entry.Name())
		case ".js", ".mjs":
		default:
			return nil, nil, fmt.Errorf("%s/%s: unsupported file in %s (use <name>.yaml and <name>.js)", viewsDir, entry.Name(), viewsDir)
		}
	}
	slices.Sort(yamlFiles)
	if len(yamlFiles) == 0 {
		return nil, nil, nil
	}

	words := map[string]bool{}
	var out []any
	var rawChecks []json.RawMessage
	for _, fname := range yamlFiles {
		relPath := filepath.ToSlash(filepath.Join(viewsDir, fname))
		val, err := readYAML(filepath.Join(root, fname))
		if err != nil {
			return nil, nil, err
		}
		doc := asObject(val)
		if doc == nil {
			return nil, nil, fmt.Errorf("%s: custom view must be a YAML mapping", relPath)
		}
		stem := strings.TrimSuffix(fname, ".yaml")
		name := cmp.Or(strings.TrimSpace(text(doc, "name")), stem)
		title := strings.TrimSpace(text(doc, "title"))
		desc := strings.TrimSpace(text(doc, "description"))
		if title != "" {
			words[title] = true
		}
		if desc != "" {
			words[desc] = true
		}

		var surfaces []string
		if sVal, ok := doc.get("surfaces"); ok {
			if list, isList := sVal.([]any); isList {
				for _, elem := range list {
					if s, isStr := elem.(string); isStr && strings.TrimSpace(s) != "" {
						surfaces = append(surfaces, strings.TrimSpace(s))
					}
				}
			}
		} else if single := strings.TrimSpace(text(doc, "surface")); single != "" {
			surfaces = []string{single}
		}

		primaryObj := qualifyCustomViewObject(text(doc, "object"), namespace, types)
		var reads []string
		if rVal, ok := doc.get("reads"); ok {
			list, isList := rVal.([]any)
			if !isList {
				return nil, nil, fmt.Errorf("%s: reads must be a list of object names", relPath)
			}
			for _, elem := range list {
				if s, isStr := elem.(string); isStr && strings.TrimSpace(s) != "" {
					reads = append(reads, qualifyCustomViewObject(s, namespace, types))
				}
			}
		} else if primaryObj != "" {
			reads = []string{primaryObj}
		}

		var actions []string
		if aVal, ok := doc.get("actions"); ok {
			list, isList := aVal.([]any)
			if !isList {
				return nil, nil, fmt.Errorf("%s: actions must be a list of action schemas", relPath)
			}
			for _, elem := range list {
				if s, isStr := elem.(string); isStr && strings.TrimSpace(s) != "" {
					actions = append(actions, qualifyCustomViewAction(s, primaryObj, namespace, types))
				}
			}
		}

		moduleSpec := text(doc, "module")
		moduleCode := ""
		if strings.TrimSpace(moduleSpec) == "" {
			jsPath := filepath.Join(root, stem+".js")
			if !exists(jsPath) {
				jsPath = filepath.Join(root, name+".js")
			}
			rawJS, rErr := os.ReadFile(jsPath)
			if rErr != nil {
				return nil, nil, fmt.Errorf("%s: missing module source (provide module inline or %s/%s.js)", relPath, viewsDir, stem)
			}
			moduleCode = string(rawJS)
		} else if !strings.Contains(moduleSpec, "\n") && (strings.HasSuffix(moduleSpec, ".js") || strings.HasSuffix(moduleSpec, ".mjs")) && !strings.ContainsAny(moduleSpec, ";{}()") {
			cleanRel := filepath.Clean(strings.TrimPrefix(filepath.ToSlash(moduleSpec), viewsDir+"/"))
			if strings.HasPrefix(cleanRel, "..") || filepath.IsAbs(cleanRel) {
				return nil, nil, fmt.Errorf("%s: module path %q must stay inside %s/", relPath, moduleSpec, viewsDir)
			}
			rawJS, rErr := os.ReadFile(filepath.Join(root, cleanRel))
			if rErr != nil {
				return nil, nil, fmt.Errorf("%s: cannot read module %q: %w", relPath, moduleSpec, rErr)
			}
			moduleCode = string(rawJS)
		} else {
			moduleCode = moduleSpec
		}

		compiled := protocol.PackageCustomView{
			Name:        name,
			Title:       title,
			Description: desc,
			Surfaces:    surfaces,
			Object:      primaryObj,
			Reads:       reads,
			Actions:     actions,
			Digest:      protocol.CustomViewModuleDigest(moduleCode),
			Module:      moduleCode,
		}
		rawView, mErr := json.Marshal(compiled)
		if mErr != nil {
			return nil, nil, mErr
		}
		rawChecks = append(rawChecks, rawView)
		parsed, pErr := parseJSON(rawView)
		if pErr != nil {
			return nil, nil, pErr
		}
		out = append(out, parsed)
	}

	if _, err := protocol.DecodePackageCustomViews(rawChecks); err != nil {
		return nil, nil, err
	}
	return out, words, nil
}

func splitViews(dir string, blueprint *object) error {
	rawViews, ok := blueprint.get("views")
	if !ok {
		return nil
	}
	items, _ := rawViews.([]any)
	for _, item := range items {
		vo := asObject(item)
		if vo == nil {
			continue
		}
		name := text(vo, "name")
		if name == "" {
			continue
		}
		moduleCode := text(vo, "module")
		jsFile := name + ".js"
		if err := writeFile(filepath.Join(dir, viewsDir, jsFile), moduleCode); err != nil {
			return err
		}
		meta := &object{}
		for _, k := range []string{"name", "title", "description", "surfaces", "object", "reads", "actions"} {
			if val, has := vo.get(k); has {
				meta.set(k, val)
			}
		}
		meta.set("module", jsFile)
		if err := writeYAML(filepath.Join(dir, viewsDir, name+".yaml"), meta); err != nil {
			return err
		}
	}
	return nil
}
