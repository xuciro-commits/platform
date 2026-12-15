package packages

import (
	"encoding/json"
	"maps"
	"slices"
	"strings"

	"platformserver/kernel/protocol"
	"platformserver/kernel/records"
	"platformserver/platform"
)

func PackageTranslator(chosen *protocol.PackageView, lang string, hostSay func(string) string) func(string) string {
	dict := map[string]string{}
	if chosen != nil && lang != "" && chosen.Descriptor.Blueprint != nil {
		for _, asset := range chosen.Descriptor.Blueprint.Assets {
			if asset.Ref.Kind != platform.AssetApp || len(asset.Body) == 0 {
				continue
			}
			var appBody struct {
				Languages map[string]map[string]string `json:"languages"`
			}
			if json.Unmarshal(asset.Body, &appBody) == nil {
				for k, v := range appBody.Languages[lang] {
					if v != "" {
						dict[k] = v
					}
				}
			}
		}
		if chosen.Descriptor.Languages != nil {
			for k, v := range chosen.Descriptor.Languages[lang] {
				if v != "" {
					dict[k] = v
				}
			}
		}
	}
	return func(text string) string {
		if text == "" {
			return ""
		}
		if translated, ok := dict[text]; ok && translated != "" {
			return translated
		}
		if hostSay != nil {
			return hostSay(text)
		}
		return text
	}
}

func flowNameMatches(flowField, target, ns string) bool {
	flowField = strings.TrimSpace(flowField)
	target = strings.TrimSpace(target)
	if flowField == "" || target == "" {
		return false
	}
	if flowField == target || flowField == "build."+target || "build."+flowField == target {
		return true
	}
	bareFlow := strings.TrimPrefix(flowField, "build.")
	bareTarget := strings.TrimPrefix(target, "build.")
	if ns != "" {
		bareFlow = strings.TrimPrefix(bareFlow, ns+".")
		bareTarget = strings.TrimPrefix(bareTarget, ns+".")
	}
	return bareFlow != "" && bareFlow == bareTarget
}

func BuildMigrationPreview(store *records.Store, ns, fromVersion, toVersion string, chain []protocol.PackageMigration) *protocol.PackageMigrationPreview {
	if len(chain) == 0 {
		return nil
	}
	preview := &protocol.PackageMigrationPreview{
		FromVersion: fromVersion,
		ToVersion:   toVersion,
		Steps:       len(chain),
	}

	var objectOrder []string
	seenObj := map[string]bool{}
	for _, step := range chain {
		for _, om := range step.Objects {
			name := strings.TrimSpace(om.Object)
			if name != "" && !seenObj[name] {
				seenObj[name] = true
				objectOrder = append(objectOrder, name)
			}
		}
	}

	for _, objName := range objectOrder {
		impact := protocol.PackageObjectMigrationImpact{
			Object:       objName,
			RenameFields: map[string]string{},
		}
		seenFields := map[string]bool{}
		seenDrops := map[string]bool{}
		stateChain := map[string]string{}
		choiceChains := map[string]map[string]string{}

		for _, step := range chain {
			for _, om := range step.Objects {
				if strings.TrimSpace(om.Object) != objName {
					continue
				}
				for oldF, newF := range om.RenameFields {
					impact.RenameFields[oldF] = newF
				}
				for _, fm := range om.Fields {
					if !seenFields[fm.Field] {
						seenFields[fm.Field] = true
						impact.Fields = append(impact.Fields, fm.Field)
					}
				}
				for _, df := range om.DropFields {
					if !seenDrops[df] {
						seenDrops[df] = true
						impact.DropFields = append(impact.DropFields, df)
					}
				}
				// Compose multi-step state mappings.
				for k, cur := range stateChain {
					if next, ok := om.States[cur]; ok {
						stateChain[k] = strings.TrimSpace(next)
					}
				}
				for oldSt, newSt := range om.States {
					if _, exists := stateChain[oldSt]; !exists {
						stateChain[oldSt] = strings.TrimSpace(newSt)
					}
				}
				// Compose multi-step choice mappings.
				for fName, cmap := range om.Choices {
					if choiceChains[fName] == nil {
						choiceChains[fName] = map[string]string{}
					}
					fc := choiceChains[fName]
					for k, cur := range fc {
						if next, ok := cmap[cur]; ok {
							fc[k] = strings.TrimSpace(next)
						}
					}
					for oldOpt, newOpt := range cmap {
						if _, exists := fc[oldOpt]; !exists {
							fc[oldOpt] = strings.TrimSpace(newOpt)
						}
					}
				}
			}
		}
		if len(impact.RenameFields) == 0 {
			impact.RenameFields = nil
		}
		slices.Sort(impact.Fields)
		slices.Sort(impact.DropFields)

		stateCounts := map[string]int{}
		choiceCounts := map[string]map[string]int{}
		if store != nil {
			store.Lock()
			et := store.Type(objName)
			var rawImages []json.RawMessage
			if et != nil {
				for _, row := range et.Rows().All() {
					if row == nil {
						continue
					}
					if raw, err := row.Image(); err == nil {
						rawImages = append(rawImages, raw)
					}
				}
			}
			store.Unlock()
			impact.TotalRecords = len(rawImages)
			preview.AffectedRecords += len(rawImages)
			for _, raw := range rawImages {
				var doc map[string]json.RawMessage
				if json.Unmarshal(raw, &doc) != nil {
					continue
				}
				var st string
				if json.Unmarshal(doc["state"], &st) == nil && st != "" {
					stateCounts[st]++
				}
				for fName := range choiceChains {
					var opt string
					if json.Unmarshal(doc[fName], &opt) == nil && opt != "" {
						if choiceCounts[fName] == nil {
							choiceCounts[fName] = map[string]int{}
						}
						choiceCounts[fName][opt]++
					}
				}
			}
		}

		for _, fromSt := range slices.Sorted(maps.Keys(stateChain)) {
			impact.States = append(impact.States, protocol.PackageValueMappingImpact{
				From:    fromSt,
				To:      stateChain[fromSt],
				Records: stateCounts[fromSt],
			})
		}
		for _, fName := range slices.Sorted(maps.Keys(choiceChains)) {
			fc := choiceChains[fName]
			var mappings []protocol.PackageValueMappingImpact
			for _, fromOpt := range slices.Sorted(maps.Keys(fc)) {
				mappings = append(mappings, protocol.PackageValueMappingImpact{
					From:    fromOpt,
					To:      fc[fromOpt],
					Records: choiceCounts[fName][fromOpt],
				})
			}
			impact.Choices = append(impact.Choices, protocol.PackageFieldChoiceImpact{
				Field:    fName,
				Mappings: mappings,
			})
		}
		preview.Objects = append(preview.Objects, impact)
	}

	// Compose work dispositions across the chain.
	type workKey struct{ kind, from string }
	var workOrder []workKey
	workMap := map[workKey]protocol.PackageWorkMigration{}
	for _, step := range chain {
		for _, wm := range step.Work {
			k := workKey{strings.TrimSpace(wm.Kind), strings.TrimSpace(wm.From)}
			if _, seen := workMap[k]; !seen {
				workOrder = append(workOrder, k)
			}
			workMap[k] = wm
		}
	}

	var activeApprovals []protocol.ApprovalRequest
	var activeFlows []protocol.FlowInstance
	if store != nil {
		store.Lock()
		if et := store.Type(protocol.WorkApprovalType); et != nil {
			for _, row := range et.Rows().All() {
				if row == nil {
					continue
				}
				switch a := row.Value.Interface().(type) {
				case protocol.ApprovalRequest:
					if a.State == "pending" || a.State == "suspended" {
						activeApprovals = append(activeApprovals, a)
					}
				}
			}
		}
		if et := store.Type(protocol.FlowInstanceType); et != nil {
			for _, row := range et.Rows().All() {
				if row == nil {
					continue
				}
				switch inst := row.Value.Interface().(type) {
				case protocol.FlowInstance:
					if !slices.Contains([]string{"done", "compensated", "canceled"}, inst.State) {
						activeFlows = append(activeFlows, inst)
					}
				}
			}
		}
		store.Unlock()
	}

	for _, k := range workOrder {
		wm := workMap[k]
		count := 0
		switch k.kind {
		case "approval", "work":
			for _, a := range activeApprovals {
				if a.Action == k.from {
					count++
				}
			}
		case "flow":
			for _, inst := range activeFlows {
				if flowNameMatches(inst.Flow, k.from, ns) {
					count++
				}
			}
		}
		preview.InFlightWork += count
		preview.Work = append(preview.Work, protocol.PackageWorkMigrationImpact{
			Kind:     k.kind,
			From:     k.from,
			Policy:   strings.TrimSpace(wm.Policy),
			To:       strings.TrimSpace(wm.To),
			Reason:   wm.Reason,
			InFlight: count,
		})
	}
	return preview
}
