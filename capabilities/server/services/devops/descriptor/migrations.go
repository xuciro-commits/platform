package descriptor

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	"platformserver/kernel/protocol"
	"platformserver/platform"
)

type migFieldShape struct {
	Name        string          `json:"name"`
	Type        string          `json:"type"`
	Ref         string          `json:"ref"`
	Dimension   string          `json:"dimension"`
	Choices     any             `json:"choices"`
	Required    bool            `json:"required"`
	AliasOf     string          `json:"aliasOf"`
	Formula     string          `json:"formula"`
	FormulaExpr json.RawMessage `json:"formulaExpr"`
	Live        json.RawMessage `json:"live"`
	ChoiceList  []string        `json:"-"`
}

func (f migFieldShape) isComputed() bool {
	return f.AliasOf != "" || strings.TrimSpace(f.Formula) != "" ||
		(len(f.FormulaExpr) > 0 && string(f.FormulaExpr) != "null") ||
		(len(f.Live) > 0 && string(f.Live) != "null")
}

type migStateShape struct {
	Name string `json:"name"`
}

type migActionShape struct {
	Name     string          `json:"name"`
	Approval json.RawMessage `json:"approval"`
}

type migObjectShape struct {
	Name   string
	Ledger bool
	Fields map[string]migFieldShape
	States []string
}

type migBlueprintAssets struct {
	objects         map[string]migObjectShape
	actions         map[string]bool
	approvalActions map[string]bool
	flows           map[string]bool
}

func parseChoiceCodes(raw any) []string {
	switch v := raw.(type) {
	case string:
		var out []string
		for _, item := range strings.Split(v, ",") {
			item = strings.TrimSpace(item)
			if item == "" {
				continue
			}
			code, _, _ := strings.Cut(item, ":")
			code = strings.TrimSpace(code)
			if code != "" && !slices.Contains(out, code) {
				out = append(out, code)
			}
		}
		return out
	case []any:
		var out []string
		for _, elem := range v {
			if s, ok := elem.(string); ok {
				code, _, _ := strings.Cut(strings.TrimSpace(s), ":")
				if code != "" && !slices.Contains(out, code) {
					out = append(out, code)
				}
			} else if m, ok := elem.(map[string]any); ok {
				for _, key := range []string{"value", "name", "id"} {
					if s, ok := m[key].(string); ok && strings.TrimSpace(s) != "" {
						code := strings.TrimSpace(s)
						if !slices.Contains(out, code) {
							out = append(out, code)
						}
						break
					}
				}
			}
		}
		return out
	case []string:
		var out []string
		for _, item := range v {
			code, _, _ := strings.Cut(strings.TrimSpace(item), ":")
			if code != "" && !slices.Contains(out, code) {
				out = append(out, code)
			}
		}
		return out
	}
	return nil
}

func exprKindOfField(fieldType string) string {
	switch fieldType {
	case "longtext", "member":
		return "text"
	}
	return fieldType
}

func parseMigBlueprint(b *platform.PackageBlueprint) (migBlueprintAssets, error) {
	out := migBlueprintAssets{
		objects:         map[string]migObjectShape{},
		actions:         map[string]bool{},
		approvalActions: map[string]bool{},
		flows:           map[string]bool{},
	}
	if b == nil {
		return out, nil
	}
	for _, asset := range b.Assets {
		switch asset.Ref.Kind {
		case platform.AssetFlow:
			out.flows[asset.Ref.Name] = true
		case platform.AssetAction:
			out.actions[asset.Ref.Name] = true
			var act struct {
				Definition struct {
					Approval json.RawMessage `json:"approval"`
				} `json:"definition"`
				Approval json.RawMessage `json:"approval"`
			}
			if json.Unmarshal(asset.Body, &act) == nil {
				if (len(act.Approval) > 0 && string(act.Approval) != "null") ||
					(len(act.Definition.Approval) > 0 && string(act.Definition.Approval) != "null") {
					out.approvalActions[asset.Ref.Name] = true
				}
			}
		case platform.AssetObject:
			var raw struct {
				Ledger  bool             `json:"ledger"`
				Fields  []migFieldShape  `json:"fields"`
				States  []migStateShape  `json:"states"`
				Actions []migActionShape `json:"actions"`
			}
			if err := json.Unmarshal(asset.Body, &raw); err != nil {
				return out, fmt.Errorf("object %s: %w", asset.Ref.Name, err)
			}
			shape := migObjectShape{
				Name:   asset.Ref.Name,
				Ledger: raw.Ledger,
				Fields: make(map[string]migFieldShape, len(raw.Fields)),
			}
			for _, f := range raw.Fields {
				f.ChoiceList = parseChoiceCodes(f.Choices)
				shape.Fields[f.Name] = f
			}
			for _, st := range raw.States {
				if name := strings.TrimSpace(st.Name); name != "" && !slices.Contains(shape.States, name) {
					shape.States = append(shape.States, name)
				}
			}
			out.objects[asset.Ref.Name] = shape
			for _, act := range raw.Actions {
				if strings.TrimSpace(act.Name) == "" {
					continue
				}
				fullAct := asset.Ref.Name + "." + strings.TrimSpace(act.Name)
				out.actions[fullAct] = true
				if len(act.Approval) > 0 && string(act.Approval) != "null" {
					out.approvalActions[fullAct] = true
				}
			}
		}
	}
	return out, nil
}

func validateVersionOrConstraint(raw string) (exact bool, err error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return false, fmt.Errorf("migration from version cannot be empty")
	}
	base := strings.Split(trimmed, "+")[0]
	if !strings.ContainsAny(base, "<>=^~| ") {
		_, err := ParsePackageVersion(base)
		return err == nil, err
	}
	for _, alt := range strings.Split(base, "||") {
		terms := strings.Fields(alt)
		if len(terms) == 0 {
			return false, fmt.Errorf("invalid version constraint %q", raw)
		}
		for _, term := range terms {
			clean := strings.TrimLeft(term, "<>=^~")
			if clean == "" {
				return false, fmt.Errorf("invalid version constraint term %q", term)
			}
			if _, err := ParsePackageVersion(clean); err != nil {
				return false, err
			}
		}
	}
	return false, nil
}

func CheckMigrations(p platform.PackageDescriptor) error {
	if p.Blueprint == nil || len(p.Blueprint.Migrations) == 0 {
		return nil
	}
	migrations, err := protocol.DecodePackageMigrations(p.Blueprint.Migrations)
	if err != nil {
		return err
	}
	after, err := parseMigBlueprint(p.Blueprint)
	if err != nil {
		return err
	}
	pkgBaseVer := strings.Split(p.Version, "+")[0]
	seenPairs := map[[2]string]bool{}
	for idx, m := range migrations {
		fromExact, err := validateVersionOrConstraint(m.From)
		if err != nil {
			return fmt.Errorf("package %s migration %d: %w", p.ID, idx+1, err)
		}
		toVer := strings.TrimSpace(m.To)
		if toVer == "" {
			toVer = p.Version
		}
		toBase := strings.Split(toVer, "+")[0]
		if _, err := ParsePackageVersion(toBase); err != nil {
			return fmt.Errorf("package %s migration %d to %q: %w", p.ID, idx+1, toVer, err)
		}
		if ComparePackageVersions(toBase, pkgBaseVer) > 0 {
			return fmt.Errorf("package %s migration %d target version %s exceeds package version %s", p.ID, idx+1, toVer, p.Version)
		}
		fromBase := strings.Split(strings.TrimSpace(m.From), "+")[0]
		if fromExact && ComparePackageVersions(toBase, fromBase) <= 0 {
			return fmt.Errorf("package %s migration %d target version %s must be newer than from version %s", p.ID, idx+1, toVer, m.From)
		}
		pair := [2]string{strings.TrimSpace(m.From), toBase}
		if seenPairs[pair] {
			return fmt.Errorf("package %s declares duplicate migration %s -> %s", p.ID, m.From, toVer)
		}
		seenPairs[pair] = true
		if len(m.Objects) == 0 && len(m.Work) == 0 {
			return fmt.Errorf("package %s migration %s -> %s must declare at least one object or work migration rule", p.ID, m.From, toVer)
		}

		targetsCurrent := toBase == pkgBaseVer
		seenObjects := map[string]bool{}
		for _, om := range m.Objects {
			objName := strings.TrimSpace(om.Object)
			if objName == "" || seenObjects[objName] {
				return fmt.Errorf("package %s migration %s -> %s has empty or duplicate object %q", p.ID, m.From, toVer, objName)
			}
			seenObjects[objName] = true
			afterObj, existsAfter := after.objects[objName]
			if targetsCurrent && !existsAfter {
				return fmt.Errorf("package %s migration %s -> %s targets unknown object %s", p.ID, m.From, toVer, objName)
			}
			if existsAfter && afterObj.Ledger {
				return fmt.Errorf("package %s migration %s -> %s cannot mutate immutable ledger object %s", p.ID, m.From, toVer, objName)
			}
			dropSet := map[string]bool{}
			for _, dropped := range om.DropFields {
				dropped = strings.TrimSpace(dropped)
				if dropped == "" || protocol.IsReservedMigrationField(dropped) || dropSet[dropped] {
					return fmt.Errorf("object %s migration has invalid or duplicate dropFields entry %q", objName, dropped)
				}
				if targetsCurrent {
					if af, stillThere := afterObj.Fields[dropped]; stillThere && !af.isComputed() {
						return fmt.Errorf("object %s migration drops field %s that is still present as a stored field", objName, dropped)
					}
				}
				dropSet[dropped] = true
			}
			renamedTargets := map[string]string{}
			for oldName, newName := range om.RenameFields {
				oldName, newName = strings.TrimSpace(oldName), strings.TrimSpace(newName)
				if oldName == "" || newName == "" || oldName == newName || protocol.IsReservedMigrationField(oldName) || protocol.IsReservedMigrationField(newName) {
					return fmt.Errorf("object %s migration has invalid renameFields %q -> %q", objName, oldName, newName)
				}
				if dropSet[oldName] {
					return fmt.Errorf("object %s migration cannot both rename and drop field %s", objName, oldName)
				}
				if priorOld, dup := renamedTargets[newName]; dup {
					return fmt.Errorf("object %s migration renames both %s and %s to %s", objName, priorOld, oldName, newName)
				}
				renamedTargets[newName] = oldName
				if targetsCurrent {
					af, ok := afterObj.Fields[newName]
					if !ok || af.isComputed() {
						return fmt.Errorf("object %s migration renames %s to unknown or computed target field %s", objName, oldName, newName)
					}
					if oldStill, ok := afterObj.Fields[oldName]; ok && !oldStill.isComputed() {
						return fmt.Errorf("object %s migration renames %s -> %s while %s still exists as a stored field", objName, oldName, newName, oldName)
					}
				}
			}
			seenFields := map[string]bool{}
			for _, fm := range om.Fields {
				fName := strings.TrimSpace(fm.Field)
				if fName == "" || protocol.IsReservedMigrationField(fName) || seenFields[fName] {
					return fmt.Errorf("object %s migration has invalid or duplicate field transform %q", objName, fName)
				}
				seenFields[fName] = true
				if err := protocol.CheckDeterministicMigrationExpr(fm.Expr); err != nil {
					return fmt.Errorf("object %s field %s migration: %w", objName, fName, err)
				}
				if targetsCurrent {
					af, ok := afterObj.Fields[fName]
					if !ok || af.isComputed() {
						return fmt.Errorf("object %s migration targets unknown or computed field %s", objName, fName)
					}
					wantKind := exprKindOfField(af.Type)
					if fm.Expr.Kind != wantKind {
						return fmt.Errorf("object %s field %s migration expression has kind %q, target field expects %q", objName, fName, fm.Expr.Kind, wantKind)
					}
					if af.Type == "choice" {
						if err := protocol.CheckMigrationChoiceLiterals(fm.Expr, af.ChoiceList); err != nil {
							return fmt.Errorf("object %s field %s migration: %w", objName, fName, err)
						}
					}
				}
			}
			for oldState, newState := range om.States {
				if strings.TrimSpace(oldState) == "" || strings.TrimSpace(newState) == "" {
					return fmt.Errorf("object %s migration state mapping requires non-empty old and new state names", objName)
				}
				if targetsCurrent && !slices.Contains(afterObj.States, strings.TrimSpace(newState)) {
					return fmt.Errorf("object %s migration maps state %q to unknown target state %q", objName, oldState, newState)
				}
			}
			for fieldName, cmap := range om.Choices {
				if len(cmap) == 0 {
					return fmt.Errorf("object %s migration choice mapping for %q cannot be empty", objName, fieldName)
				}
				var allowed []string
				if targetsCurrent {
					af, ok := afterObj.Fields[fieldName]
					if !ok || af.Type != "choice" {
						return fmt.Errorf("object %s migration declares choices mapping on non-choice field %s", objName, fieldName)
					}
					allowed = af.ChoiceList
				}
				for oldOpt, newOpt := range cmap {
					if strings.TrimSpace(oldOpt) == "" || strings.TrimSpace(newOpt) == "" {
						return fmt.Errorf("object %s field %s choice mapping requires non-empty values", objName, fieldName)
					}
					if targetsCurrent && !slices.Contains(allowed, strings.TrimSpace(newOpt)) {
						return fmt.Errorf("object %s field %s maps choice %q to unknown choice %q", objName, fieldName, oldOpt, newOpt)
					}
				}
			}
		}

		seenWork := map[[2]string]bool{}
		for _, wm := range m.Work {
			kind := strings.TrimSpace(wm.Kind)
			policy := strings.TrimSpace(wm.Policy)
			from := strings.TrimSpace(wm.From)
			to := strings.TrimSpace(wm.To)
			if !slices.Contains([]string{"approval", "flow", "job", "work"}, kind) {
				return fmt.Errorf("package %s migration work rule has unsupported kind %q", p.ID, wm.Kind)
			}
			if !slices.Contains([]string{"keep", "suspend", "rebind", "cancel"}, policy) {
				return fmt.Errorf("package %s migration work rule %s has unsupported policy %q", p.ID, from, wm.Policy)
			}
			if from == "" || seenWork[[2]string{kind, from}] {
				return fmt.Errorf("package %s migration has empty or duplicate work rule (%s, %s)", p.ID, kind, from)
			}
			seenWork[[2]string{kind, from}] = true
			if policy == "rebind" {
				if to == "" || to == from {
					return fmt.Errorf("package %s migration rebind rule for %s requires a distinct target `to`", p.ID, from)
				}
				if targetsCurrent {
					switch kind {
					case "flow":
						if !flowRuleMatches(after.flows, p.Namespace, to) {
							return fmt.Errorf("package %s migration rebinds flow %s to unknown target flow %s", p.ID, from, to)
						}
					case "approval", "work", "job":
						if !after.actions[to] && !after.flows[to] {
							return fmt.Errorf("package %s migration rebinds %s %s to unknown target %s", p.ID, kind, from, to)
						}
					}
				}
			} else if to != "" {
				return fmt.Errorf("package %s migration work rule %s with policy %s cannot declare `to`", p.ID, from, policy)
			}
		}
	}
	return nil
}

type MigrationCoverage struct {
	Chain                []protocol.PackageMigration
	BeforeObjects        map[string]bool
	BeforeActions        map[string]bool
	PriorObjectFields    map[string]map[string]platform.ExprType
	TargetObjectFields   map[string]map[string]platform.ExprType
	CoveredAddedRequired map[string]map[string]bool
	CoveredChangedFields map[string]map[string]bool
	CoveredRemovedFields map[string]map[string]bool
	Problems             []string
}

func (c MigrationCoverage) HasGovernedPlan() bool {
	return len(c.Chain) > 0 && len(c.Problems) == 0
}

func isCompilerProvenanceField(name string) bool {
	return name == "rulewithheld" || strings.HasPrefix(name, "rulesources") || strings.HasPrefix(name, "aisources")
}

func (c MigrationCoverage) CoversStoredShape(before, after platform.RecordTypeInfo) bool {
	if !c.HasGovernedPlan() || !c.BeforeObjects[before.Type] {
		return false
	}
	for _, next := range after.Fields {
		if isCompilerProvenanceField(next.Name) {
			continue
		}
		old, existed := before.Field(next.Name)
		if !existed {
			if next.Required && !c.CoveredAddedRequired[before.Type][next.Name] && !c.CoveredChangedFields[before.Type][next.Name] {
				return false
			}
			continue
		}
		if old.Type != next.Type || old.Ref != next.Ref || (next.Required && !old.Required) || !slices.Equal(old.Choices, next.Choices) {
			if c.CoveredChangedFields[before.Type][next.Name] {
				continue
			}
			// Widening choices on an unchanged field type is always compatible.
			if old.Type == next.Type && old.Ref == next.Ref && (!next.Required || old.Required) {
				widened := true
				for _, ch := range old.Choices {
					if !slices.Contains(next.Choices, ch) {
						widened = false
						break
					}
				}
				if widened {
					continue
				}
			}
			return false
		}
	}
	for _, old := range before.Fields {
		if isCompilerProvenanceField(old.Name) {
			continue
		}
		if _, stillThere := after.Field(old.Name); !stillThere {
			if !c.CoveredRemovedFields[before.Type][old.Name] {
				return false
			}
		}
	}
	return true
}

func (c MigrationCoverage) CoversRetiredAction(action string) bool {
	if !c.HasGovernedPlan() {
		return false
	}
	if c.BeforeActions[action] {
		return true
	}
	for _, suffix := range []string{platform.ApprovalHeld, platform.ApprovalRejected, platform.ApprovalReturned} {
		if base, ok := strings.CutSuffix(action, suffix); ok && c.BeforeActions[base] {
			return true
		}
	}
	return false
}

func flowRuleMatches(flows map[string]bool, ns, ref string) bool {
	if flows[ref] || flows["build."+ref] {
		return true
	}
	if bare, ok := strings.CutPrefix(ref, "build."); ok {
		if flows[bare] || (ns != "" && flows[ns+"."+bare]) {
			return true
		}
	}
	if ns != "" {
		if bare, ok := strings.CutPrefix(ref, ns+"."); ok {
			if flows[bare] || flows["build."+bare] {
				return true
			}
		}
	}
	return false
}

func ResolveMigrationChain(prev *platform.PackageDescriptor, current platform.PackageDescriptor) ([]protocol.PackageMigration, error) {
	if prev == nil || prev.Blueprint == nil || current.Blueprint == nil {
		return nil, nil
	}
	prevBase := strings.Split(prev.Version, "+")[0]
	currBase := strings.Split(current.Version, "+")[0]
	if ComparePackageVersions(currBase, prevBase) <= 0 {
		return nil, nil
	}
	migrations, err := protocol.DecodePackageMigrations(current.Blueprint.Migrations)
	if err != nil {
		return nil, err
	}
	return protocol.SelectPackageMigrations(migrations, current.Version, prevBase, currBase, PackageVersionMatches, ComparePackageVersions)
}

func CheckMigrationsAgainstBaseline(prev *platform.PackageDescriptor, current platform.PackageDescriptor) error {
	cov, err := AnalyzeUpgradeMigrations(prev, current)
	if err != nil {
		return err
	}
	if len(cov.Problems) > 0 {
		return fmt.Errorf("%s", strings.Join(cov.Problems, "; "))
	}
	return nil
}

func AnalyzeUpgradeMigrations(prev *platform.PackageDescriptor, current platform.PackageDescriptor) (MigrationCoverage, error) {
	cov := MigrationCoverage{
		CoveredAddedRequired: map[string]map[string]bool{},
		CoveredChangedFields: map[string]map[string]bool{},
		CoveredRemovedFields: map[string]map[string]bool{},
	}
	if err := CheckMigrations(current); err != nil {
		return cov, err
	}
	if prev == nil || prev.Blueprint == nil || current.Blueprint == nil {
		return cov, nil
	}
	prevBase := strings.Split(prev.Version, "+")[0]
	currBase := strings.Split(current.Version, "+")[0]
	if ComparePackageVersions(currBase, prevBase) <= 0 {
		return cov, nil
	}
	before, err := parseMigBlueprint(prev.Blueprint)
	if err != nil {
		return cov, err
	}
	after, err := parseMigBlueprint(current.Blueprint)
	if err != nil {
		return cov, err
	}
	cov.BeforeObjects = make(map[string]bool, len(before.objects))
	cov.PriorObjectFields = make(map[string]map[string]platform.ExprType, len(before.objects))
	for objName, shape := range before.objects {
		cov.BeforeObjects[objName] = true
		fmap := make(map[string]platform.ExprType, len(shape.Fields))
		for fn, ff := range shape.Fields {
			if !ff.isComputed() {
				fmap[fn] = platform.ExprType{Kind: exprKindOfField(ff.Type), Object: ff.Ref, Dimension: ff.Dimension}
			}
		}
		cov.PriorObjectFields[objName] = fmap
	}
	cov.TargetObjectFields = make(map[string]map[string]platform.ExprType, len(after.objects))
	for objName, shape := range after.objects {
		fmap := make(map[string]platform.ExprType, len(shape.Fields))
		for fn, ff := range shape.Fields {
			if !ff.isComputed() {
				fmap[fn] = platform.ExprType{Kind: exprKindOfField(ff.Type), Object: ff.Ref, Dimension: ff.Dimension}
			}
		}
		cov.TargetObjectFields[objName] = fmap
	}
	cov.BeforeActions = maps.Clone(before.actions)
	chain, err := ResolveMigrationChain(prev, current)
	if err != nil {
		return cov, err
	}
	cov.Chain = chain

	// Evolve object shapes step-by-step across the migration chain and check expression type closure.
	evolved := make(map[string]migObjectShape, len(before.objects))
	for name, shape := range before.objects {
		evolved[name] = migObjectShape{
			Name:   shape.Name,
			Ledger: shape.Ledger,
			Fields: maps.Clone(shape.Fields),
			States: slices.Clone(shape.States),
		}
	}
	overriddenChoiceFields := map[string]map[string]bool{}
	governedWork := map[[2]string]protocol.PackageWorkMigration{}

	markMap := func(m map[string]map[string]bool, obj, field string) {
		if m[obj] == nil {
			m[obj] = map[string]bool{}
		}
		m[obj][field] = true
	}

	for _, step := range chain {
		for _, wm := range step.Work {
			governedWork[[2]string{strings.TrimSpace(wm.Kind), strings.TrimSpace(wm.From)}] = wm
		}
		for _, om := range step.Objects {
			objName := strings.TrimSpace(om.Object)
			cur, existed := evolved[objName]
			if !existed {
				cov.Problems = append(cov.Problems, fmt.Sprintf("Object %s migration has no matching object in version %s", objName, prevBase))
				continue
			}
			if cur.Ledger {
				cov.Problems = append(cov.Problems, fmt.Sprintf("Ledger object %s cannot be mutated by package migrations", objName))
				continue
			}

			// Build pre-step ExprSchema from stored fields (plus id, state, and renamed aliases).
			refs := map[string]platform.ExprType{
				"id":    {Kind: "text"},
				"state": {Kind: "choice"},
			}
			for fName, f := range cur.Fields {
				if f.isComputed() {
					continue
				}
				refs[fName] = platform.ExprType{
					Kind:      exprKindOfField(f.Type),
					Object:    f.Ref,
					Dimension: f.Dimension,
				}
			}
			for oldName, newName := range om.RenameFields {
				oldField, ok := cur.Fields[oldName]
				if !ok || oldField.isComputed() {
					cov.Problems = append(cov.Problems, fmt.Sprintf("Object %s migration renames missing or computed field %s -> %s", objName, oldName, newName))
					continue
				}
				refs[newName] = platform.ExprType{
					Kind:      exprKindOfField(oldField.Type),
					Object:    oldField.Ref,
					Dimension: oldField.Dimension,
				}
			}
			schema := platform.ExprSchema{Refs: refs}

			// Validate each field migration expression against pre-step schema.
			stepTransformed := map[string]platform.Expr{}
			for _, fm := range om.Fields {
				if err := protocol.CheckDeterministicMigrationExpr(fm.Expr); err != nil {
					cov.Problems = append(cov.Problems, fmt.Sprintf("Object %s field %s migration is not deterministic: %v", objName, fm.Field, err))
					continue
				}
				if _, err := (platform.NativeRules{}).CompileExpr(fm.Expr, schema); err != nil {
					cov.Problems = append(cov.Problems, fmt.Sprintf("Object %s field %s migration failed type closure: %v", objName, fm.Field, err))
					continue
				}
				if af, ok := after.objects[objName].Fields[fm.Field]; ok {
					wantKind := exprKindOfField(af.Type)
					if fm.Expr.Kind != wantKind {
						cov.Problems = append(cov.Problems, fmt.Sprintf("Object %s field %s migration returns %s, want %s", objName, fm.Field, fm.Expr.Kind, wantKind))
						continue
					}
					if af.Type == "choice" {
						if err := protocol.CheckMigrationChoiceLiterals(fm.Expr, af.ChoiceList); err != nil {
							cov.Problems = append(cov.Problems, fmt.Sprintf("Object %s field %s migration: %v", objName, fm.Field, err))
							continue
						}
					}
					if af.Type == "reference" && af.Ref != "" && fm.Expr.Ref != "" {
						if refInfo, ok := refs[fm.Expr.Ref]; ok && refInfo.Object != "" && refInfo.Object != af.Ref {
							cov.Problems = append(cov.Problems, fmt.Sprintf("Object %s field %s migration references %s, target expects %s", objName, fm.Field, refInfo.Object, af.Ref))
							continue
						}
					}
					if af.Type == "quantity" && af.Dimension != "" && fm.Expr.Ref != "" {
						if refInfo, ok := refs[fm.Expr.Ref]; ok && refInfo.Dimension != "" && refInfo.Dimension != af.Dimension {
							cov.Problems = append(cov.Problems, fmt.Sprintf("Object %s field %s migration has dimension %s, target expects %s", objName, fm.Field, refInfo.Dimension, af.Dimension))
							continue
						}
					}
				}
				stepTransformed[fm.Field] = fm.Expr
			}

			// Apply RenameFields to evolved shape.
			for oldName, newName := range om.RenameFields {
				oldField, ok := cur.Fields[oldName]
				if !ok || oldField.isComputed() {
					continue
				}
				delete(cur.Fields, oldName)
				markMap(cov.CoveredRemovedFields, objName, oldName)
				renamed := oldField
				renamed.Name = newName
				if af, existsAfter := after.objects[objName].Fields[newName]; existsAfter {
					_, hasTransform := stepTransformed[newName]
					sameType := oldField.Type == af.Type && oldField.Ref == af.Ref && oldField.Dimension == af.Dimension
					if !sameType && !hasTransform {
						cov.Problems = append(cov.Problems, fmt.Sprintf("Object %s renames %s (%s) -> %s (%s) with a different type; add a fields transform expression", objName, oldName, oldField.Type, newName, af.Type))
					} else if af.Required && !oldField.Required && !hasTransform {
						cov.Problems = append(cov.Problems, fmt.Sprintf("Object %s renames optional %s -> required %s without a fields transform expression", objName, oldName, newName))
					} else if af.Required {
						markMap(cov.CoveredAddedRequired, objName, newName)
					}
				}
				cur.Fields[newName] = renamed
			}

			// Apply Fields transforms to evolved shape.
			for fName := range stepTransformed {
				if af, existsAfter := after.objects[objName].Fields[fName]; existsAfter {
					cur.Fields[fName] = af
					if af.Required {
						markMap(cov.CoveredAddedRequired, objName, fName)
					}
					markMap(cov.CoveredChangedFields, objName, fName)
				} else {
					cur.Fields[fName] = migFieldShape{Name: fName, Type: stepTransformed[fName].Kind}
				}
				markMap(overriddenChoiceFields, objName, fName)
			}

			// Apply DropFields to evolved shape.
			for _, dropped := range om.DropFields {
				if _, ok := cur.Fields[dropped]; !ok {
					cov.Problems = append(cov.Problems, fmt.Sprintf("Object %s migration drops non-existent field %s", objName, dropped))
					continue
				}
				delete(cur.Fields, dropped)
				markMap(cov.CoveredRemovedFields, objName, dropped)
			}

			// Apply States mapping to evolved states.
			for oldState := range om.States {
				if !slices.Contains(cur.States, oldState) {
					cov.Problems = append(cov.Problems, fmt.Sprintf("Object %s migration maps unknown prior state %q", objName, oldState))
				}
			}
			nextStates := make([]string, 0, len(cur.States))
			for _, st := range cur.States {
				mapped := st
				if target, ok := om.States[st]; ok {
					mapped = strings.TrimSpace(target)
				}
				if !slices.Contains(nextStates, mapped) {
					nextStates = append(nextStates, mapped)
				}
			}
			cur.States = nextStates
			if len(om.States) > 0 {
				markMap(cov.CoveredChangedFields, objName, "state")
			}

			// Apply Choices mapping to evolved choice fields.
			for fName, cmap := range om.Choices {
				cf, ok := cur.Fields[fName]
				if !ok || cf.Type != "choice" {
					cov.Problems = append(cov.Problems, fmt.Sprintf("Object %s migration maps choices on missing or non-choice field %s", objName, fName))
					continue
				}
				var nextChoices []string
				for _, opt := range cf.ChoiceList {
					mapped := opt
					if target, ok := cmap[opt]; ok {
						mapped = strings.TrimSpace(target)
					}
					if !slices.Contains(nextChoices, mapped) {
						nextChoices = append(nextChoices, mapped)
					}
				}
				cf.ChoiceList = nextChoices
				cur.Fields[fName] = cf
				// If all remaining evolved choices are valid in afterObj and type/required didn't break, mark covered!
				if af, ok := after.objects[objName].Fields[fName]; ok && af.Type == "choice" && (!af.Required || cf.Required) {
					allCovered := true
					for _, opt := range nextChoices {
						if !slices.Contains(af.ChoiceList, opt) {
							allCovered = false
							break
						}
					}
					if allCovered {
						markMap(cov.CoveredChangedFields, objName, fName)
					}
				}
			}

			evolved[objName] = cur
		}
	}

	// Verify zero unhandled orphan states and zero unhandled narrowed choices across all retained objects!
	for _, objName := range slices.Sorted(maps.Keys(before.objects)) {
		afterObj, stillExists := after.objects[objName]
		if !stillExists {
			continue
		}
		cur := evolved[objName]
		for _, st := range cur.States {
			if !slices.Contains(afterObj.States, st) {
				cov.Problems = append(cov.Problems, fmt.Sprintf("Object %s removes state %q without a state migration mapping", objName, st))
			}
		}
		for _, fName := range slices.Sorted(maps.Keys(cur.Fields)) {
			cf := cur.Fields[fName]
			if cf.isComputed() || cf.Type != "choice" || overriddenChoiceFields[objName][fName] {
				continue
			}
			af, stillField := afterObj.Fields[fName]
			if !stillField || af.isComputed() || af.Type != "choice" {
				continue
			}
			for _, opt := range cf.ChoiceList {
				if !slices.Contains(af.ChoiceList, opt) {
					cov.Problems = append(cov.Problems, fmt.Sprintf("Field %s.%s removes choice %q without a choice migration mapping", objName, fName, opt))
				}
			}
		}
	}

	// Verify zero unhandled removed approval actions or removed flows!
	for _, act := range slices.Sorted(maps.Keys(before.approvalActions)) {
		objPrefix := act
		if dot := strings.LastIndexByte(act, '.'); dot > 0 {
			objPrefix = act[:dot]
		}
		if _, objStillExists := after.objects[objPrefix]; !objStillExists {
			continue
		}
		if after.actions[act] {
			continue
		}
		_, hasApprovalRule := governedWork[[2]string{"approval", act}]
		_, hasWorkRule := governedWork[[2]string{"work", act}]
		if !hasApprovalRule && !hasWorkRule {
			cov.Problems = append(cov.Problems, fmt.Sprintf("Package %s removes approval action %s without a work migration policy", current.ID, act))
		}
	}
	for _, flowName := range slices.Sorted(maps.Keys(before.flows)) {
		if after.flows[flowName] {
			continue
		}
		hasFlowRule := false
		for key := range governedWork {
			if key[0] == "flow" && flowRuleMatches(map[string]bool{flowName: true}, current.Namespace, key[1]) {
				hasFlowRule = true
				break
			}
		}
		if !hasFlowRule {
			cov.Problems = append(cov.Problems, fmt.Sprintf("Package %s removes flow %s without a work migration policy", current.ID, flowName))
		}
	}

	return cov, nil
}
