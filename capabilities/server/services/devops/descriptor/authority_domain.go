package descriptor

import (
	"cmp"
	"encoding/json"
	"fmt"
	"strings"

	"platformserver/kernel/protocol"
	"platformserver/platform"
)

const baseFieldName = "base"

type authorityObject struct {
	Namespace         string                 `json:"namespace"`
	AuthorityDomain   string                 `json:"authorityDomain"`
	Name              string                 `json:"name"`
	Extends           string                 `json:"extends"`
	Ledger            bool                   `json:"ledger"`
	Sets              []platform.RecordSet   `json:"sets"`
	Reads             *platform.RuleReadSpec `json:"reads"`
	CreateTransaction *platform.BusinessTxn  `json:"createTransaction"`
	Balances          []struct {
		Name string `json:"name"`
	} `json:"balances"`
	Fields []struct {
		Name        string         `json:"name"`
		FormulaExpr *platform.Expr `json:"formulaExpr"`
	} `json:"fields"`
	Actions []struct {
		Name        string                `json:"name"`
		Transaction *platform.BusinessTxn `json:"transaction"`
	} `json:"actions"`
}

func validAuthorityDomainToken(domain string) bool {
	if len(domain) == 0 || len(domain) > 128 {
		return false
	}
	if domain[0] < 'a' || domain[0] > 'z' {
		return false
	}
	for i := 0; i < len(domain); i++ {
		c := domain[i]
		if (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '_' || c == '-' {
			continue
		}
		return false
	}
	return true
}

func walkTxnSteps(steps []platform.TxnStep, visit func(platform.TxnStep)) {
	for _, step := range steps {
		visit(step)
		if step.ForEach != nil {
			walkTxnSteps(step.ForEach.Steps, visit)
		}
	}
}

// EffectiveAuthorityDomain resolves the transaction authority domain owned by a package descriptor.
func EffectiveAuthorityDomain(p platform.PackageDescriptor) string {
	return cmp.Or(strings.TrimSpace(p.AuthorityDomain), strings.TrimSpace(p.Namespace), strings.TrimSpace(p.ID))
}

func packageHasRecordObjects(p platform.PackageDescriptor) bool {
	if p.Blueprint == nil {
		return false
	}
	for _, a := range p.Blueprint.Assets {
		if a.Ref.Kind == platform.AssetObject {
			return true
		}
	}
	return false
}

// CheckAuthorityDomainGovernance enforces unique record authority-domain ownership across packages
// and validates every package's internal static cross-authority write guards.
func CheckAuthorityDomainGovernance(packages []platform.PackageDescriptor, kinds map[string]string) error {
	owners := make(map[string]string, len(packages))
	for _, p := range packages {
		if err := CheckPackageAuthorityDomain(p); err != nil {
			return err
		}
		if kinds[p.ID] == KindCapability && strings.TrimSpace(p.AuthorityDomain) == "" && !packageHasRecordObjects(p) {
			continue
		}
		domain := EffectiveAuthorityDomain(p)
		if domain == "" {
			continue
		}
		if prior, collision := owners[domain]; collision && prior != p.ID {
			return fmt.Errorf("packages %s and %s cannot claim the same authority domain %q", prior, p.ID, domain)
		}
		owners[domain] = p.ID
	}
	return nil
}

// CheckPackageAuthorityDomain validates a package's explicit or namespace-derived authorityDomain
// and statically blocks synchronous cross-authority writes that bypass versioned capability contracts.
func CheckPackageAuthorityDomain(p platform.PackageDescriptor) error {
	if raw := strings.TrimSpace(p.AuthorityDomain); raw != "" {
		if !validAuthorityDomainToken(raw) {
			return fmt.Errorf("package %s authorityDomain %q must use lower-case letters, digits, dots, underscores or hyphens", p.ID, p.AuthorityDomain)
		}
		if ns := strings.TrimSpace(p.Namespace); ns != "" && raw != ns {
			return fmt.Errorf("package %s authorityDomain %q cannot spoof foreign authority outside namespace %q", p.ID, raw, ns)
		}
	}
	if p.Blueprint == nil {
		return nil
	}
	pkgDomain := EffectiveAuthorityDomain(p)
	explicitPkgDomain := strings.TrimSpace(p.AuthorityDomain)
	blueprintDomain := ""
	localObjects := map[string]authorityObject{}
	localTypes := map[string]bool{}

	for _, asset := range p.Blueprint.Assets {
		if asset.Ref.Kind != platform.AssetObject {
			continue
		}
		var obj authorityObject
		if err := json.Unmarshal(asset.Body, &obj); err != nil {
			return fmt.Errorf("package %s object %s: %w", p.ID, asset.Ref.Name, err)
		}
		rawObjDomain := strings.TrimSpace(obj.AuthorityDomain)
		if rawObjDomain != "" {
			if !validAuthorityDomainToken(rawObjDomain) {
				return fmt.Errorf("package %s: object %s authorityDomain %q must use lower-case letters, digits, dots, underscores or hyphens", p.ID, asset.Ref.Name, obj.AuthorityDomain)
			}
			if ns := strings.TrimSpace(obj.Namespace); ns != "" && rawObjDomain != ns {
				return fmt.Errorf("package %s: object %s authorityDomain %q cannot spoof foreign authority outside namespace %q", p.ID, asset.Ref.Name, rawObjDomain, ns)
			}
		}
		objNs := cmp.Or(rawObjDomain, strings.TrimSpace(obj.Namespace))
		if objNs != "" {
			if explicitPkgDomain != "" && objNs != explicitPkgDomain {
				return fmt.Errorf("package %s (authority domain %q) cannot define object %s in foreign authority domain %q", p.ID, explicitPkgDomain, asset.Ref.Name, objNs)
			}
			if blueprintDomain == "" {
				blueprintDomain = objNs
			} else if blueprintDomain != objNs {
				return fmt.Errorf("package %s cannot mix objects across distinct authority domains %q and %q (%s)", p.ID, blueprintDomain, objNs, asset.Ref.Name)
			}
		}
		localObjects[asset.Ref.Name] = obj
		localTypes[asset.Ref.Name] = true
		for _, bal := range obj.Balances {
			if bal.Name != "" {
				localTypes[asset.Ref.Name+"."+bal.Name] = true
			}
		}
	}
	localDomain := cmp.Or(blueprintDomain, pkgDomain)

	typeDomain := func(typ string) string {
		if localTypes[typ] {
			return localDomain
		}
		if ns, _, ok := strings.Cut(typ, "."); ok && ns != "" {
			return ns
		}
		return ""
	}

	for _, asset := range p.Blueprint.Assets {
		switch asset.Ref.Kind {
		case platform.AssetObject:
			obj := localObjects[asset.Ref.Name]
			if err := checkStaticStoredFormulaAuthority(p.ID, localDomain, asset.Ref.Name, obj, typeDomain); err != nil {
				return err
			}
			if obj.CreateTransaction != nil {
				if err := checkStaticTxnAuthorityDomain(p.ID, localDomain, asset.Ref.Name, "createTransaction", obj.Sets, obj.CreateTransaction, localObjects, typeDomain); err != nil {
					return err
				}
			}
			for _, act := range obj.Actions {
				if act.Transaction != nil {
					if err := checkStaticTxnAuthorityDomain(p.ID, localDomain, asset.Ref.Name, act.Name, obj.Sets, act.Transaction, localObjects, typeDomain); err != nil {
						return err
					}
				}
			}
		case platform.AssetAction:
			var actionBody struct {
				Schema string `json:"schema"`
				Target string `json:"target"`
				Action *struct {
					Schema string `json:"schema"`
					Target string `json:"target"`
				} `json:"action"`
				Definition *struct {
					Transaction *platform.BusinessTxn `json:"transaction"`
				} `json:"definition"`
				Transaction *platform.BusinessTxn `json:"transaction"`
			}
			if err := json.Unmarshal(asset.Body, &actionBody); err != nil {
				return fmt.Errorf("package %s action %s: %w", p.ID, asset.Ref.Name, err)
			}
			schema, target := actionBody.Schema, actionBody.Target
			if actionBody.Action != nil {
				schema = cmp.Or(actionBody.Action.Schema, schema)
				target = cmp.Or(actionBody.Action.Target, target)
			}
			if target != "" && typeDomain(target) != localDomain {
				return fmt.Errorf("package %s (authority domain %q) cannot define action %s targeting %s in foreign authority domain %q", p.ID, localDomain, asset.Ref.Name, target, typeDomain(target))
			}
			txnSpec := actionBody.Transaction
			if txnSpec == nil && actionBody.Definition != nil {
				txnSpec = actionBody.Definition.Transaction
			}
			if txnSpec != nil {
				var sets []platform.RecordSet
				if ownerObj, ok := localObjects[target]; ok {
					sets = ownerObj.Sets
				}
				if err := checkStaticTxnAuthorityDomain(p.ID, localDomain, target, cmp.Or(schema, asset.Ref.Name), sets, txnSpec, localObjects, typeDomain); err != nil {
					return err
				}
			}
		case platform.AssetLinkType:
			var link platform.LinkType
			if err := json.Unmarshal(asset.Body, &link); err != nil {
				return fmt.Errorf("package %s link-type %s: %w", p.ID, asset.Ref.Name, err)
			}
			for _, endpoint := range []string{link.Parent.Name, link.Child.Name} {
				if endpoint != "" && typeDomain(endpoint) != localDomain {
					return fmt.Errorf("package %s (authority domain %q) link-type %s cannot couple %s in foreign authority domain %q", p.ID, localDomain, asset.Ref.Name, endpoint, typeDomain(endpoint))
				}
			}
		case platform.AssetFlow:
			var flow protocol.FlowReleaseDescriptor
			if err := json.Unmarshal(asset.Body, &flow); err != nil {
				return fmt.Errorf("package %s flow %s: %w", p.ID, asset.Ref.Name, err)
			}
			if len(flow.Definition) > 0 {
				var proc protocol.Process
				if json.Unmarshal(flow.Definition, &proc) == nil {
					for _, step := range proc.Steps {
						if step.Act == "" || strings.TrimSpace(step.Protocol) != "" {
							continue
						}
						lastDot := strings.LastIndexByte(step.Act, '.')
						if lastDot <= 0 {
							continue
						}
						targetObj := step.Act[:lastDot]
						if targetObj == protocol.EnterpriseBase {
							continue
						}
						if d := typeDomain(targetObj); d != "" && d != localDomain {
							return fmt.Errorf("package %s flow %s step %s cannot directly invoke action %s in authority domain %q from %q; collaborate through a versioned capability contract", p.ID, asset.Ref.Name, step.Name, step.Act, d, localDomain)
						}
					}
				}
			}
		case platform.AssetObservation:
			var obs struct {
				Decision *struct {
					Action platform.AssetRef `json:"action"`
				} `json:"decision"`
			}
			if json.Unmarshal(asset.Body, &obs) == nil && obs.Decision != nil && obs.Decision.Action.Name != "" {
				if lastDot := strings.LastIndexByte(obs.Decision.Action.Name, '.'); lastDot > 0 {
					targetObj := obs.Decision.Action.Name[:lastDot]
					if targetObj != protocol.EnterpriseBase {
						if d := typeDomain(targetObj); d != "" && d != localDomain {
							return fmt.Errorf("package %s observation %s cannot directly trigger action %s in authority domain %q from %q", p.ID, asset.Ref.Name, obs.Decision.Action.Name, d, localDomain)
						}
					}
				}
			}
		}
	}

	views, err := protocol.DecodePackageCustomViews(p.Blueprint.Views)
	if err != nil {
		return err
	}
	for _, v := range views {
		for _, schema := range v.Actions {
			schema = strings.TrimSpace(schema)
			lastDot := strings.LastIndexByte(schema, '.')
			if lastDot <= 0 {
				continue
			}
			targetObj := schema[:lastDot]
			if d := typeDomain(targetObj); d != "" && d != localDomain {
				return fmt.Errorf("package %s custom view %q cannot declare write action %s in foreign authority domain %q from %q", p.ID, v.Name, schema, d, localDomain)
			}
		}
	}
	return nil
}

func checkStaticStoredFormulaAuthority(pkgID, pkgDomain, objName string, obj authorityObject, typeDomain func(string) string) error {
	inverseSets := map[string]string{}
	for _, set := range obj.Sets {
		if set.Direction == "inverse" && set.Name != "" && set.Object != "" {
			inverseSets[set.Name] = set.Object
		}
	}
	if obj.Reads != nil {
		for colName, col := range obj.Reads.Collections {
			if col.Set != "" {
				if target, ok := inverseSets[col.Set]; ok {
					inverseSets[colName] = target
				}
			}
		}
	}
	if len(inverseSets) == 0 {
		return nil
	}
	var walkExpr func(*platform.Expr, string) error
	walkExpr = func(e *platform.Expr, fieldName string) error {
		if e == nil {
			return nil
		}
		if e.Agg != nil && e.Agg.Source != "" {
			if target, ok := inverseSets[e.Agg.Source]; ok {
				if d := typeDomain(target); d != "" && d != pkgDomain {
					return fmt.Errorf("package %s object %s stored formula %s cannot aggregate inverse set %q on %s in authority domain %q from %q; use a live derivation instead", pkgID, objName, fieldName, e.Agg.Source, target, d, pkgDomain)
				}
			}
		}
		for i := range e.Args {
			if err := walkExpr(&e.Args[i], fieldName); err != nil {
				return err
			}
		}
		return walkExpr(e.In, fieldName)
	}
	for _, f := range obj.Fields {
		if f.FormulaExpr != nil {
			if err := walkExpr(f.FormulaExpr, f.Name); err != nil {
				return err
			}
		}
	}
	return nil
}

func exprMentionsStep(e *platform.Expr, stepRef string) bool {
	if e == nil {
		return false
	}
	if e.Ref == stepRef {
		return true
	}
	for i := range e.Args {
		if exprMentionsStep(&e.Args[i], stepRef) {
			return true
		}
	}
	return e.In != nil && exprMentionsStep(e.In, stepRef)
}

func isStaticPairedExtensionBaseCreate(txn *platform.BusinessTxn, baseStep platform.TxnStep, localObjects map[string]authorityObject) bool {
	if txn == nil || baseStep.Kind != "create" || baseStep.Name == "" || baseStep.Target.Type == "" || baseStep.Target.Type == protocol.EnterpriseBase {
		return false
	}
	wantRef := "step." + baseStep.Name
	paired := false
	walkTxnSteps(txn.Steps, func(candidate platform.TxnStep) {
		if paired || candidate.Kind != "create" || candidate.Target.Type == "" {
			return
		}
		facet, isLocal := localObjects[candidate.Target.Type]
		if !isLocal || facet.Ledger || facet.Extends != baseStep.Target.Type {
			return
		}
		for _, ch := range candidate.Changes {
			if ch.Field != baseFieldName {
				continue
			}
			if ch.From == wantRef || exprMentionsStep(ch.Expr, wantRef) {
				paired = true
				return
			}
		}
	})
	return paired
}

func checkStaticTxnAuthorityDomain(
	pkgID, pkgDomain, ownerName, txnName string,
	sets []platform.RecordSet,
	txn *platform.BusinessTxn,
	localObjects map[string]authorityObject,
	typeDomain func(string) string,
) error {
	if txn == nil {
		return nil
	}
	checkRefusals := func(refusals []platform.Refusal, where string) error {
		for _, r := range refusals {
			if r.Record != nil && r.Record.Target.Type != "" {
				if d := typeDomain(r.Record.Target.Type); d != "" && d != pkgDomain {
					return fmt.Errorf("package %s (%s %s) refusal record %s belongs to authority domain %q, not %q", pkgID, ownerName, where, r.Record.Target.Type, d, pkgDomain)
				}
			}
		}
		return nil
	}
	if err := checkRefusals(txn.Refusals, txnName); err != nil {
		return err
	}
	setByName := make(map[string]platform.RecordSet, len(sets))
	for _, s := range sets {
		setByName[s.Name] = s
	}
	var checkSteps func([]platform.TxnStep) error
	checkSteps = func(steps []platform.TxnStep) error {
		for _, step := range steps {
			where := fmt.Sprintf("%s step %s", txnName, step.Name)
			if err := checkRefusals(step.Refusals, where); err != nil {
				return err
			}
			switch step.Kind {
			case "for-each":
				if step.ForEach != nil {
					if step.ForEach.Set != "" && step.ForEach.Of == "" {
						if set, ok := setByName[step.ForEach.Set]; ok && set.Object != "" && !strings.HasPrefix(set.Object, "protocol:") {
							if d := typeDomain(set.Object); d != "" && d != pkgDomain {
								return fmt.Errorf("package %s (%s %s) cannot iterate synchronous writes on %s in authority domain %q from %q; collaborate through a versioned capability contract (request.deferred)", pkgID, ownerName, where, set.Object, d, pkgDomain)
							}
						}
					}
					if err := checkSteps(step.ForEach.Steps); err != nil {
						return err
					}
				}
			case "create":
				if d := typeDomain(step.Target.Type); d != "" && d != pkgDomain {
					if !isStaticPairedExtensionBaseCreate(txn, step, localObjects) {
						return fmt.Errorf("package %s (%s %s) cannot synchronously create %s in authority domain %q from %q; collaborate through a versioned capability contract (request.deferred)", pkgID, ownerName, where, step.Target.Type, d, pkgDomain)
					}
				}
			case "update", "archive", "reverse":
				if d := typeDomain(step.Target.Type); d != "" && d != pkgDomain {
					return fmt.Errorf("package %s (%s %s) cannot synchronously %s %s in authority domain %q from %q; collaborate through a versioned capability contract (request.deferred)", pkgID, ownerName, where, step.Kind, step.Target.Type, d, pkgDomain)
				}
			case "post":
				if step.Target.Type != "" {
					if d := typeDomain(step.Target.Type); d != "" && d != pkgDomain {
						return fmt.Errorf("package %s (%s %s) cannot synchronously post to %s in authority domain %q from %q; collaborate through a versioned capability contract (request.deferred)", pkgID, ownerName, where, step.Target.Type, d, pkgDomain)
					}
				}
				if step.Post != nil {
					for _, leg := range step.Post.Legs {
						legTarget := cmp.Or(leg.Target, step.Target.Type)
						if legTarget != "" {
							if d := typeDomain(legTarget); d != "" && d != pkgDomain {
								return fmt.Errorf("package %s (%s %s) cannot synchronously post leg to %s in authority domain %q from %q; collaborate through a versioned capability contract (request.deferred)", pkgID, ownerName, where, legTarget, d, pkgDomain)
							}
						}
					}
				}
			case "intervals":
				if step.Intervals != nil && step.Intervals.Set != "" {
					if set, ok := setByName[step.Intervals.Set]; ok && set.Object != "" {
						if d := typeDomain(set.Object); d != "" && d != pkgDomain {
							return fmt.Errorf("package %s (%s %s) interval projection output %s belongs to authority domain %q, not %q", pkgID, ownerName, where, set.Object, d, pkgDomain)
						}
					}
				}
			case "propagate":
				if step.Propagate != nil {
					for _, tgt := range []*platform.TxnPropagateTarget{step.Propagate.Branch, step.Propagate.Leaf} {
						if tgt != nil && tgt.Type != "" {
							if d := typeDomain(tgt.Type); d != "" && d != pkgDomain {
								return fmt.Errorf("package %s (%s %s) propagate output %s belongs to authority domain %q, not %q", pkgID, ownerName, where, tgt.Type, d, pkgDomain)
							}
						}
					}
				}
			case "link", "unlink":
				if step.Link != nil {
					for _, ep := range []platform.TxnRef{step.Link.Parent, step.Link.Child} {
						if ep.Type != "" {
							if d := typeDomain(ep.Type); d != "" && d != pkgDomain {
								return fmt.Errorf("package %s (%s %s) cannot synchronously %s %s in authority domain %q from %q", pkgID, ownerName, where, step.Kind, ep.Type, d, pkgDomain)
							}
						}
					}
				}
			case "effect", "work":
				if step.Target.Type != "" {
					if d := typeDomain(step.Target.Type); d != "" && d != pkgDomain {
						return fmt.Errorf("package %s (%s %s) cannot target %s in authority domain %q from %q", pkgID, ownerName, where, step.Target.Type, d, pkgDomain)
					}
				}
			}
		}
		return nil
	}
	return checkSteps(txn.Steps)
}
