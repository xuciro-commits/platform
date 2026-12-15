package ontology

import (
	"fmt"
	"strings"

	"platformserver/platform"
)

func ValidAuthorityDomainToken(domain string) bool {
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

func (o Object) EffectiveAuthorityDomain() string {
	if d := strings.TrimSpace(o.AuthorityDomain); d != "" {
		return d
	}
	if ns := strings.TrimSpace(o.Namespace); ns != "" {
		return ns
	}
	return AppID
}

func CheckObjectAuthorityDomain(o Object) error {
	raw := strings.TrimSpace(o.AuthorityDomain)
	if raw == "" {
		return nil
	}
	if !ValidAuthorityDomainToken(raw) {
		return fmt.Errorf("object %s authorityDomain %q must use lower-case letters, digits, dots, underscores or hyphens", o.Type(), o.AuthorityDomain)
	}
	if ns := strings.TrimSpace(o.Namespace); ns != "" && raw != ns {
		return fmt.Errorf("object %s authorityDomain %q cannot spoof foreign authority outside namespace %q", o.Type(), raw, ns)
	}
	return nil
}

func AuthorityDomainOf(typ string, info platform.RecordTypeInfo) string {
	if d := strings.TrimSpace(info.AuthorityDomain); d != "" {
		return d
	}
	if ns, _, ok := strings.Cut(typ, "."); ok && ns != "" {
		return ns
	}
	if app := strings.TrimSpace(info.App); app != "" {
		return app
	}
	return AppID
}

func exprReferencesStep(e *platform.Expr, stepRef string) bool {
	if e == nil {
		return false
	}
	if e.Ref == stepRef {
		return true
	}
	for i := range e.Args {
		if exprReferencesStep(&e.Args[i], stepRef) {
			return true
		}
	}
	return e.In != nil && exprReferencesStep(e.In, stepRef)
}

func isPairedExtensionBaseCreate(
	txn *platform.BusinessTxn,
	baseStep platform.TxnStep,
	subjectDomain string,
	lookup func(string) (platform.RecordTypeInfo, bool),
) bool {
	if txn == nil || baseStep.Kind != "create" || baseStep.Name == "" || baseStep.Target.Type == "" || baseStep.Target.Type == "enterprise.element" {
		return false
	}
	baseInfo, ok := lookup(baseStep.Target.Type)
	if !ok || baseInfo.Ledger != nil || baseInfo.ReadOnlyProjection() {
		return false
	}
	wantRef := "step." + baseStep.Name
	paired := false
	WalkTxnSteps(txn.Steps, func(candidate platform.TxnStep) {
		if paired || candidate.Kind != "create" || candidate.Target.Type == "" {
			return
		}
		facetInfo, exists := lookup(candidate.Target.Type)
		if !exists || AuthorityDomainOf(candidate.Target.Type, facetInfo) != subjectDomain {
			return
		}
		if facetInfo.Extends != baseStep.Target.Type {
			return
		}
		for _, ch := range candidate.Changes {
			if ch.Field != BaseField {
				continue
			}
			if ch.From == wantRef || exprReferencesStep(ch.Expr, wantRef) {
				paired = true
				return
			}
		}
	})
	return paired
}
