package ontology

import (
	"reflect"
	"strings"
	"testing"

	"platformserver/kernel/records"
	"platformserver/platform"
)

func TestOntologyAuthorityDomainAllowsCrossReadsAndBlocksCrossAuthorityWrites(t *testing.T) {
	lit := func(v any, kind string) *platform.Expr {
		return &platform.Expr{Kind: kind, Lit: &platform.ExprLiteral{Value: platform.Raw(v)}}
	}
	ref := func(name, kind string) *platform.Expr {
		e := platform.ExprReference(kind, name)
		return &e
	}

	partnerObj := Object{
		Namespace:       "party",
		AuthorityDomain: "party",
		Name:            "organization",
		Title:           "Organization",
		Export:          true,
		Fields: []Field{
			{Name: "name", Title: "Name", Type: "text", Required: true, Search: true},
			{Name: "credittier", Title: "Credit Tier", Type: "text"},
		},
	}
	stockObj := Object{
		Namespace:       "inventory",
		AuthorityDomain: "inventory",
		Name:            "warehouse",
		Title:           "Warehouse",
		Export:          true,
		States:          []State{{Name: "open", Title: "Open"}, {Name: "closed", Title: "Closed"}},
		Fields: []Field{
			{Name: "title", Title: "Title", Type: "text", Required: true, Search: true},
			{Name: "qty", Title: "Qty", Type: "decimal"},
		},
	}
	stockLedgerObj := Object{
		Namespace:       "inventory",
		AuthorityDomain: "inventory",
		Name:            "entry",
		Title:           "Stock Entry",
		Ledger:          true,
		Fields: []Field{
			{Name: "warehouse", Title: "Warehouse", Type: "text", Required: true},
			{Name: "qty", Title: "Qty", Type: "decimal", Required: true},
			{Name: "on", Title: "On", Type: "date", Required: true},
			{Name: "reverses", Title: "Reverses", Type: "reference", Ref: "inventory.entry", ReadOnly: true},
			{Name: "reversed", Title: "Reversed", Type: "boolean", ReadOnly: true},
		},
		Balances: []Balance{{
			LedgerBalance: platform.LedgerBalance{Name: "balance", Keys: []string{"warehouse"}, Measures: []string{"qty"}},
			Title:         "Balance",
		}},
	}
	accountFacetObj := Object{
		Namespace:       "sales",
		AuthorityDomain: "sales",
		Name:            "account",
		Title:           "Customer Account",
		Extends:         "party.organization",
		Fields: []Field{
			{Name: "base", Title: "Organization", Type: "reference", Ref: "party.organization", Required: true},
			{Name: "segment", Title: "Segment", Type: "text"},
		},
	}

	describeObj := func(o Object) platform.RecordTypeInfo {
		t.Helper()
		info, err := records.Describe(AppID, CompileObjectEntity(o, ObjectRuntimeEnvironment{}), func(reflect.Type) string { return "" })
		if err != nil {
			t.Fatalf("describe %s: %v", o.Type(), err)
		}
		return info
	}

	catalog := map[string]platform.RecordTypeInfo{
		"party.organization":  describeObj(partnerObj),
		"inventory.warehouse": describeObj(stockObj),
		"inventory.entry":     describeObj(stockLedgerObj),
		"sales.account":       describeObj(accountFacetObj),
	}
	for _, bal := range LedgerBalances(stockLedgerObj) {
		info, err := records.Describe(AppID, bal, func(reflect.Type) string { return "" })
		if err != nil {
			t.Fatal(err)
		}
		catalog[info.Type] = info
	}

	lookup := func(typ string) (platform.RecordTypeInfo, bool) {
		info, ok := catalog[typ]
		return info, ok
	}

	// 0. Object spoofing another authority domain must be rejected.
	spoofObj := Object{
		Namespace:       "sales",
		AuthorityDomain: "inventory",
		Name:            "order",
		Title:           "Order",
	}
	if err := CheckObjectAuthorityDomain(spoofObj); err == nil || !strings.Contains(err.Error(), "cannot spoof foreign authority") {
		t.Fatalf("expected authorityDomain spoofing rejection, got %v", err)
	}

	// 1. Cross-authority ontology reference reads, live derivations, paired extends base create, and request.deferred MUST succeed!
	liveTier := platform.Expr{
		Op:   "path",
		Kind: "text",
		Path: []string{"credittier"},
		Args: []platform.Expr{platform.ExprReference("reference", "customer")},
	}
	keyExpr := lit("REQ-1", "text")
	validOrder := Object{
		Namespace:       "sales",
		AuthorityDomain: "sales",
		Name:            "order",
		Title:           "Sales Order",
		States:          []State{{Name: "draft", Title: "Draft"}, {Name: "confirmed", Title: "Confirmed"}},
		Fields: []Field{
			{Name: "title", Title: "Title", Type: "text", Required: true, Search: true},
			{Name: "customer", Title: "Customer", Type: "reference", Ref: "party.organization"},
			{Name: "warehouse", Title: "Warehouse", Type: "reference", Ref: "inventory.warehouse"},
			{Name: "customertier", Title: "Customer Tier", Type: "text", Live: &liveTier, ReadOnly: true},
		},
		Actions: []Action{
			{
				Name:  "confirm",
				Title: "Confirm",
				From:  []string{"draft"},
				Uses:  []string{"stock.reserve/1#reserve"},
				Transaction: &platform.BusinessTxn{
					Subject: "sales.order",
					Steps: []platform.TxnStep{
						{
							Name:   "mark",
							Kind:   "update",
							Target: platform.TxnRef{Type: "sales.order", ID: "$subject"},
							Changes: []platform.TxnSet{
								{Field: "state", Expr: lit("confirmed", "choice")},
							},
						},
						{
							Name: "reserve",
							Kind: "request",
							Request: &platform.TxnRequest{
								Use:      "stock.reserve/1#reserve",
								Deferred: true,
								Optional: true,
								Key:      keyExpr,
								Payload:  []platform.TxnSet{{Field: "order", Expr: ref("title", "text")}},
							},
						},
					},
				},
			},
			{
				Name:  "onboard",
				Title: "Onboard Customer",
				From:  []string{"draft"},
				Transaction: &platform.BusinessTxn{
					Subject: "sales.order",
					Steps: []platform.TxnStep{
						{
							Name:   "org",
							Kind:   "create",
							Target: platform.TxnRef{Type: "party.organization"},
							Changes: []platform.TxnSet{
								{Field: "name", Expr: ref("title", "text")},
							},
						},
						{
							Name:   "acct",
							Kind:   "create",
							Target: platform.TxnRef{Type: "sales.account"},
							Changes: []platform.TxnSet{
								{Field: "base", From: "step.org"},
								{Field: "segment", Expr: lit("industrial", "text")},
							},
						},
					},
				},
			},
		},
	}

	makeCtx := func(obj Object) TransactionContext {
		return TransactionContext{
			App:         AppID,
			BuilderRole: BuilderRole,
			Lookup:      lookup,
			ObjectInfo: func() (platform.RecordTypeInfo, error) {
				return describeObj(obj), nil
			},
			Saved: func(typ string) bool {
				_, ok := catalog[typ]
				return ok
			},
			Link: func(b platform.AssetBinding) (platform.LinkType, error) {
				return platform.LinkType{
					Name:        b.Ref.Name,
					Parent:      platform.AssetRef{App: AppID, Kind: platform.AssetObject, Name: "sales.order"},
					Child:       platform.AssetRef{App: AppID, Kind: platform.AssetObject, Name: "inventory.warehouse"},
					Storage:     "edge",
					Cardinality: "many-to-many",
				}, nil
			},
		}
	}

	if err := CheckProcess(validOrder, AppID, validOrder.Type(), BuilderRole, UserRole, "build.functioncall", lookup); err != nil {
		t.Fatalf("valid cross-authority read/request.deferred process rejected: %v", err)
	}
	if err := CheckTransactions(validOrder, makeCtx(validOrder)); err != nil {
		t.Fatalf("valid cross-authority read/request.deferred transaction rejected: %v", err)
	}

	// 2. Synchronous cross-authority writes MUST be rejected with authority domain diagnostics!
	cases := []struct {
		name string
		step platform.TxnStep
		want string
	}{
		{
			name: "cross-authority update via reference",
			step: platform.TxnStep{
				Name:    "mutatestock",
				Kind:    "update",
				Target:  platform.TxnRef{Type: "inventory.warehouse", Via: "warehouse"},
				Changes: []platform.TxnSet{{Field: "qty", Expr: lit(10, "decimal")}},
			},
			want: "authority domain",
		},
		{
			name: "unpaired cross-authority create",
			step: platform.TxnStep{
				Name:    "newwh",
				Kind:    "create",
				Target:  platform.TxnRef{Type: "inventory.warehouse"},
				Changes: []platform.TxnSet{{Field: "title", Expr: lit("Illegal WH", "text")}},
			},
			want: "authority domain",
		},
		{
			name: "cross-authority archive",
			step: platform.TxnStep{
				Name:   "droporg",
				Kind:   "archive",
				Target: platform.TxnRef{Type: "party.organization", Via: "customer"},
			},
			want: "authority domain",
		},
		{
			name: "cross-authority balance post",
			step: platform.TxnStep{
				Name:   "poststock",
				Kind:   "post",
				Target: platform.TxnRef{Type: "inventory.warehouse"},
				Post: &platform.TxnPost{
					Field:  "qty",
					Amount: *lit(5, "decimal"),
					Match:  []platform.TxnSet{{Field: "title", Expr: lit("WH-1", "text")}},
				},
			},
			want: "authority domain",
		},
		{
			name: "cross-authority link write",
			step: platform.TxnStep{
				Name: "linkwh",
				Kind: "link",
				Link: &platform.TxnLink{
					Binding: platform.AssetBinding{Ref: platform.AssetRef{App: AppID, Kind: platform.AssetLinkType, Name: "sales.orderwarehouse"}, SourceVersion: "1.link-1"},
					Parent:  platform.TxnRef{Type: "sales.order", ID: "$subject"},
					Child:   platform.TxnRef{Type: "inventory.warehouse", Via: "warehouse"},
				},
			},
			want: "authority domain",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			bad := validOrder
			bad.Actions = []Action{{
				Name:  "badwrite",
				Title: "Bad Write",
				From:  []string{"draft"},
				Transaction: &platform.BusinessTxn{
					Subject: "sales.order",
					Steps:   []platform.TxnStep{tc.step},
				},
			}}
			err := CheckTransactions(bad, makeCtx(bad))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("case %q: expected cross-authority write error containing %q, got %v", tc.name, tc.want, err)
			}
		})
	}

	// 3. Stored formula aggregating an inverse set across authority domains MUST be rejected!
	var foreignAgg platform.Expr
	if err := platform.DecodeJSON(platform.Raw(map[string]any{"op": "count", "kind": "integer", "agg": map[string]any{"source": "warehouses"}}), &foreignAgg, "foreignAgg"); err != nil {
		t.Fatal(err)
	}
	catalog["inventory.whchild"] = describeObj(Object{
		Namespace:       "inventory",
		AuthorityDomain: "inventory",
		Name:            "whchild",
		Title:           "WH Child",
		Fields: []Field{
			{Name: "order", Title: "Order", Type: "reference", Ref: "sales.order", Inverse: "warehouses"},
		},
	})
	badStoredFormulaObj := Object{
		Namespace:       "sales",
		AuthorityDomain: "sales",
		Name:            "order",
		Title:           "Sales Order",
		Sets: []platform.RecordSet{{
			Name:      "warehouses",
			Object:    "inventory.whchild",
			Direction: "inverse",
			From:      "warehouses",
		}},
		Reads: &platform.RuleReadSpec{
			Collections: map[string]platform.RuleCollection{
				"warehouses": {App: AppID, Object: "inventory.whchild", Set: "warehouses", Policy: "complete"},
			},
		},
		Fields: []Field{
			{Name: "title", Title: "Title", Type: "text", Required: true, Search: true},
			{Name: "whcount", Title: "WH Count", Type: "integer", FormulaExpr: &foreignAgg, ReadOnly: true},
		},
	}
	if err := CheckStoredFormulas(badStoredFormulaObj, lookup); err == nil || !strings.Contains(err.Error(), "stored formula") {
		t.Fatalf("expected stored formula across authority domains to be rejected, got %v", err)
	}
}
