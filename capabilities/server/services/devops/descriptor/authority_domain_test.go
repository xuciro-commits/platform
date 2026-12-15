package descriptor

import (
	"encoding/json"
	"strings"
	"testing"

	"platformserver/kernel/protocol"
	"platformserver/platform"
)

func TestPackageAuthorityDomainStaticWriteGuardAndGovernance(t *testing.T) {
	lit := func(v any, kind string) *platform.Expr {
		return &platform.Expr{Kind: kind, Lit: &platform.ExprLiteral{Value: platform.Raw(v)}}
	}

	partyPkg := platform.PackageDescriptor{
		ID:              "party",
		Version:         "0.1.0",
		Namespace:       "party",
		AuthorityDomain: "party",
		Title:           "Party",
		Blueprint: &platform.PackageBlueprint{
			Roots: []platform.AssetRef{{App: "build", Kind: platform.AssetObject, Name: "party.organization"}},
			Assets: []platform.ReleaseAsset{{
				Ref:             platform.AssetRef{App: "build", Kind: platform.AssetObject, Name: "party.organization"},
				ContractVersion: 1,
				SourceVersion:   "1",
				Body: platform.Raw(map[string]any{
					"name":            "organization",
					"namespace":       "party",
					"authorityDomain": "party",
					"title":           "Organization",
					"export":          true,
					"fields": []map[string]any{
						{"name": "name", "title": "Name", "type": "text", "required": true},
					},
				}),
			}},
		},
	}

	// 1. Spoofing a foreign authorityDomain at package or object level must fail static check.
	spoofPkg := partyPkg
	spoofPkg.AuthorityDomain = "inventory"
	if err := CheckPackageAuthorityDomain(spoofPkg); err == nil || !strings.Contains(err.Error(), "cannot spoof foreign authority") {
		t.Fatalf("expected package authorityDomain spoofing rejection, got %v", err)
	}

	// 2. Two distinct record-owning packages claiming the same authority domain must fail multi-package governance.
	dupParty := partyPkg
	dupParty.ID = "party-shadow"
	kinds := map[string]string{"party": KindMasterData, "party-shadow": KindMasterData}
	if err := CheckAuthorityDomainGovernance([]platform.PackageDescriptor{partyPkg, dupParty}, kinds); err == nil || !strings.Contains(err.Error(), "cannot claim the same authority domain") {
		t.Fatalf("expected duplicate authority domain collision rejection, got %v", err)
	}
	if err := CheckGovernance([]platform.PackageDescriptor{partyPkg, dupParty}, kinds, nil); err == nil || !strings.Contains(err.Error(), "cannot claim the same authority domain") {
		t.Fatalf("expected CheckGovernance duplicate authority domain rejection, got %v", err)
	}

	// 3. Cross-authority read + paired extends base create + deferred capability request must pass!
	validSales := platform.PackageDescriptor{
		ID:              "sales",
		Version:         "0.1.0",
		Namespace:       "sales",
		AuthorityDomain: "sales",
		Requires:        []string{"party@^0.1.0"},
		Blueprint: &platform.PackageBlueprint{
			Roots: []platform.AssetRef{{App: "build", Kind: platform.AssetObject, Name: "sales.order"}},
			Assets: []platform.ReleaseAsset{
				{
					Ref:             platform.AssetRef{App: "build", Kind: platform.AssetObject, Name: "sales.account"},
					ContractVersion: 1,
					SourceVersion:   "1",
					Body: platform.Raw(map[string]any{
						"name":      "account",
						"namespace": "sales",
						"title":     "Account",
						"extends":   "party.organization",
						"fields": []map[string]any{
							{"name": "base", "title": "Organization", "type": "reference", "ref": "party.organization", "required": true},
						},
					}),
				},
				{
					Ref:             platform.AssetRef{App: "build", Kind: platform.AssetObject, Name: "sales.order"},
					ContractVersion: 1,
					SourceVersion:   "1",
					Body: platform.Raw(map[string]any{
						"name":            "order",
						"namespace":       "sales",
						"authorityDomain": "sales",
						"title":           "Order",
						"states":          []map[string]any{{"name": "draft", "title": "Draft"}},
						"fields": []map[string]any{
							{"name": "customer", "title": "Customer", "type": "reference", "ref": "party.organization"},
						},
						"actions": []map[string]any{
							{
								"name":  "onboard",
								"title": "Onboard",
								"from":  []string{"draft"},
								"transaction": platform.BusinessTxn{
									Subject: "sales.order",
									Steps: []platform.TxnStep{
										{
											Name:    "org",
											Kind:    "create",
											Target:  platform.TxnRef{Type: "party.organization"},
											Changes: []platform.TxnSet{{Field: "name", Expr: lit("Acme", "text")}},
										},
										{
											Name:    "acct",
											Kind:    "create",
											Target:  platform.TxnRef{Type: "sales.account"},
											Changes: []platform.TxnSet{{Field: "base", From: "step.org"}},
										},
										{
											Name: "reserve",
											Kind: "request",
											Request: &platform.TxnRequest{
												Use:      "stock.reserve/1#reserve",
												Deferred: true,
											},
										},
									},
								},
							},
						},
					}),
				},
			},
		},
	}
	if err := CheckPackageAuthorityDomain(validSales); err != nil {
		t.Fatalf("expected valid cross-authority read/paired-extends/deferred-request package to pass, got %v", err)
	}

	// 4. Direct synchronous update to foreign authority domain must be blocked statically.
	badTxnSales := validSales
	badTxnSales.Blueprint = &platform.PackageBlueprint{
		Roots: validSales.Blueprint.Roots,
		Assets: []platform.ReleaseAsset{{
			Ref:             platform.AssetRef{App: "build", Kind: platform.AssetObject, Name: "sales.order"},
			ContractVersion: 1,
			SourceVersion:   "1",
			Body: platform.Raw(map[string]any{
				"name":      "order",
				"namespace": "sales",
				"title":     "Order",
				"states":    []map[string]any{{"name": "draft", "title": "Draft"}},
				"actions": []map[string]any{{
					"name":  "mutateforeign",
					"title": "Mutate Foreign",
					"from":  []string{"draft"},
					"transaction": platform.BusinessTxn{
						Subject: "sales.order",
						Steps: []platform.TxnStep{{
							Name:    "touchparty",
							Kind:    "update",
							Target:  platform.TxnRef{Type: "party.organization", Via: "customer"},
							Changes: []platform.TxnSet{{Field: "name", Expr: lit("Tampered", "text")}},
						}},
					},
				}},
			}),
		}},
	}
	if err := CheckPackageAuthorityDomain(badTxnSales); err == nil || !strings.Contains(err.Error(), "cannot synchronously update party.organization in authority domain") {
		t.Fatalf("expected static synchronous cross-authority update error, got %v", err)
	}

	// 5. Flow step directly invoking a foreign authority action without protocol must be blocked statically.
	flowDef := protocol.Process{
		Name:  "sales.illegal_flow",
		Title: "Illegal Flow",
		Steps: []protocol.ProcessStep{{
			Name: "call_inventory",
			Kind: "action",
			Act:  "inventory.warehouse.close",
		}},
	}
	badFlowSales := validSales
	badFlowSales.Blueprint = &platform.PackageBlueprint{
		Roots: validSales.Blueprint.Roots,
		Assets: append([]platform.ReleaseAsset{}, append(validSales.Blueprint.Assets, platform.ReleaseAsset{
			Ref:             platform.AssetRef{App: "build", Kind: platform.AssetFlow, Name: "sales.illegal_flow"},
			ContractVersion: 1,
			SourceVersion:   "1",
			Body: platform.Raw(protocol.FlowReleaseDescriptor{
				Name:       "sales.illegal_flow",
				Definition: platform.Raw(flowDef),
			}),
		})...),
	}
	if err := CheckPackageAuthorityDomain(badFlowSales); err == nil || !strings.Contains(err.Error(), "cannot directly invoke action inventory.warehouse.close") {
		t.Fatalf("expected static cross-authority flow direct action rejection, got %v", err)
	}

	// 6. Custom view declaring write action in foreign authority domain must be blocked statically.
	code := `window.XirangView.onContext(() => {});`
	badViewSales := validSales
	badViewSales.Blueprint = &platform.PackageBlueprint{
		Roots:  validSales.Blueprint.Roots,
		Assets: validSales.Blueprint.Assets,
		Views: []json.RawMessage{platform.Raw(protocol.PackageCustomView{
			Name:     "board",
			Title:    "Board",
			Surfaces: []string{"canvas"},
			Reads:    []string{"party.organization"},
			Actions:  []string{"party.organization.edit"},
			Digest:   protocol.CustomViewModuleDigest(code),
			Module:   code,
		})},
	}
	if err := CheckPackageAuthorityDomain(badViewSales); err == nil || !strings.Contains(err.Error(), "cannot declare write action party.organization.edit in foreign authority domain") {
		t.Fatalf("expected custom view cross-authority write action rejection, got %v", err)
	}
}
