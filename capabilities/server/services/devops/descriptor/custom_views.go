package descriptor

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"platformserver/kernel/protocol"
	"platformserver/platform"
)

func CheckCustomViews(p platform.PackageDescriptor) error {
	if p.Blueprint == nil {
		return nil
	}
	views, err := protocol.DecodePackageCustomViews(p.Blueprint.Views)
	if err != nil {
		return err
	}
	knownObjects := map[string]bool{}
	knownActions := map[string]bool{}
	for _, need := range p.Requires {
		reqID, _ := PackageDependency(need)
		if reqID != "" {
			knownObjects[reqID+".*"] = true
			knownActions[reqID+".*"] = true
		}
	}
	for _, asset := range p.Blueprint.Assets {
		switch asset.Ref.Kind {
		case platform.AssetObject:
			objType := asset.Ref.Name
			knownObjects[objType] = true
			knownActions[objType+".create"] = true
			knownActions[objType+".edit"] = true
			var objBody struct {
				Ledger   bool `json:"ledger"`
				Balances []struct {
					Name string `json:"name"`
				} `json:"balances"`
				Actions []struct {
					Name string `json:"name"`
				} `json:"actions"`
			}
			if json.Unmarshal(asset.Body, &objBody) == nil {
				for _, bal := range objBody.Balances {
					if bal.Name != "" {
						knownObjects[objType+"."+bal.Name] = true
					}
				}
				for _, act := range objBody.Actions {
					if act.Name != "" {
						knownActions[objType+"."+act.Name] = true
					}
				}
			}
		case platform.AssetAction:
			knownActions[asset.Ref.Name] = true
		}
	}
	objectAllowed := func(typ string) bool {
		if knownObjects[typ] {
			return true
		}
		head, _, ok := strings.Cut(typ, ".")
		return ok && knownObjects[head+".*"]
	}
	actionAllowed := func(schema string) bool {
		if knownActions[schema] {
			return true
		}
		head, _, ok := strings.Cut(schema, ".")
		return ok && knownActions[head+".*"]
	}

	viewsByName := make(map[string]protocol.PackageCustomView, len(views))
	for _, v := range views {
		viewsByName[v.Name] = v
		if obj := strings.TrimSpace(v.Object); obj != "" && !objectAllowed(obj) {
			return fmt.Errorf("custom view %q binds undeclared object %q", v.Name, obj)
		}
		for _, r := range v.Reads {
			r = strings.TrimSpace(r)
			if r == "" || !objectAllowed(r) {
				return fmt.Errorf("custom view %q declares unknown read object %q", v.Name, r)
			}
		}
		for _, a := range v.Actions {
			a = strings.TrimSpace(a)
			if a == "" || !actionAllowed(a) {
				return fmt.Errorf("custom view %q declares unknown action %q", v.Name, a)
			}
		}
	}

	for _, asset := range p.Blueprint.Assets {
		if asset.Ref.Kind != platform.AssetApp {
			continue
		}
		var app platform.Application
		if json.Unmarshal(asset.Body, &app) != nil {
			continue
		}
		var checkGroups func([]platform.AppGroup) error
		checkGroups = func(groups []platform.AppGroup) error {
			for _, g := range groups {
				var entries []protocol.AppMenuEntry
				if len(g.Entries) > 0 {
					_ = json.Unmarshal(g.Entries, &entries)
				}
				for _, entry := range entries {
					if entry.Kind != "canvas" {
						continue
					}
					cv, ok := viewsByName[strings.TrimSpace(entry.View)]
					if !ok {
						return fmt.Errorf("application %q canvas entry %q references undeclared custom view %q", app.Name, entry.ID, entry.View)
					}
					if !slices.Contains(cv.Surfaces, "canvas") {
						return fmt.Errorf("application %q canvas entry %q references custom view %q without canvas surface", app.Name, entry.ID, entry.View)
					}
					if entry.Object != "" && !objectAllowed(entry.Object) {
						return fmt.Errorf("application %q canvas entry %q references undeclared object %q", app.Name, entry.ID, entry.Object)
					}
				}
				if err := checkGroups(g.Groups); err != nil {
					return err
				}
			}
			return nil
		}
		if err := checkGroups(app.Groups); err != nil {
			return err
		}
	}
	return nil
}
