package ontology

import (
	"fmt"
	ruleprotocol "platformserver/kernel/protocol"
	"reflect"
	"slices"
	"strings"

	"platformserver/kernel/records"
	"platformserver/platform"
)

type InstallDraft struct {
	Records      *records.Store
	Install      func() error
	CheckSets    func(info platform.RecordTypeInfo, engine platform.RuleEngine) error
	Entity       func(typ string) (platform.RecordTypeInfo, bool)
	App          func(id string) platform.Service
	LinkType     func(owner string, l platform.LinkType) error
	Query        func(owner string, q platform.NamedQuery) error
	Function     func(owner string, f platform.AIFunction) error
	CheckQueries func(p platform.Page) error
	InstallPage  func(owner platform.Service, p platform.Page) error
}

type InstallDependents struct {
	App                   string
	Entity                platform.RecordType
	Actions               []platform.Action
	GeneratedPage         string
	Engine                platform.RuleEngine
	CheckReferenceChanges bool
	Definitions           []platform.Definition
	Bindings              map[string]string
	Provisions            func(provider string) []platform.Provision
	ProjectPage           func(platform.Page) (platform.Page, error)
	ApplicationPage       func(platform.Application) platform.Page
	QueryReferences       func(platform.Page) []platform.AssetRef
	Begin                 func() InstallDraft
}

func (c InstallDependents) Validate() error {
	e := c.Entity
	for protocol, provider := range c.Bindings {
		if provider != c.App {
			continue
		}
		belongs := false
		for _, provision := range c.Provisions(provider) {
			for _, schema := range provision.Actions {
				belongs = belongs || provision.Protocol.ID() == protocol && strings.HasPrefix(schema, e.Type+".")
			}
		}
		if belongs && !slices.ContainsFunc(e.Protocols, func(p platform.Provision) bool { return p.Protocol.ID() == protocol }) {
			return fmt.Errorf("protocol %s is bound to this object; retain its provider declaration", protocol)
		}
	}
	draft := c.Begin()
	if current := draft.Records.Type(e.Type); current != nil && current.Info().Go != reflect.TypeOf(e.Model) {
		if c.CheckReferenceChanges {
			next, err := records.Describe(c.App, e, func(reflect.Type) string { return "" })
			if err != nil {
				return err
			}
			for _, field := range next.Fields {
				old, exists := current.Info().Field(field.Name)
				if !exists || field.Type != "reference" || old.Type == field.Type && old.Ref == field.Ref {
					continue
				}
				for _, row := range current.Rows().All() {
					if !row.Value.FieldByIndex(old.Index).IsZero() {
						return fmt.Errorf("field %s.%s contains existing values; changing its reference needs an explicit migration", e.Type, field.Name)
					}
				}
			}
		}
		current.SetRows(records.Index[*records.Row]{})
	}
	if err := draft.Install(); err != nil {
		return err
	}
	for _, et := range draft.Records.SortedTypes() {
		info := et.Info()
		if err := draft.CheckSets(info, c.Engine); err != nil {
			return err
		}
		if err := ruleprotocol.CheckConstraints(info, draft.Entity, true, c.Engine); err != nil {
			return err
		}
	}
	for _, def := range c.Definitions {
		if def.LinkType != nil {
			if err := draft.LinkType(def.Ref.App, *def.LinkType); err != nil {
				return err
			}
			for _, l := range def.LinkVersions {
				if err := draft.LinkType(def.Ref.App, l); err != nil {
					return err
				}
			}
		}
		if def.Application != nil {
			for _, q := range def.Application.Queries {
				if q.Object.Name == e.Type {
					if err := draft.CheckQueries(c.ApplicationPage(*def.Application)); err != nil {
						return err
					}
					break
				}
			}
		}
		if def.Query != nil && def.Query.Object == e.Type {
			if err := draft.Query(def.Ref.App, *def.Query); err != nil {
				return err
			}
			for _, q := range def.QueryVersions {
				if err := draft.Query(def.Ref.App, q); err != nil {
					return err
				}
			}
		}
		if def.Function != nil && def.Function.Object == e.Type {
			if err := draft.Function(def.Ref.App, *def.Function); err != nil {
				return err
			}
		}
	}
	removedAction := func(ref platform.AssetRef) bool {
		owned := ref.App == c.App && slices.ContainsFunc(c.Definitions, func(d platform.Definition) bool {
			return d.Ref == ref && d.Action != nil && d.Action.Target == e.Type
		})
		return owned && !slices.ContainsFunc(c.Actions, func(a platform.Action) bool { return a.Schema == ref.Name })
	}
	for _, def := range c.Definitions {
		if def.Ref.Kind != platform.AssetPage || def.Page == nil ||
			def.Ref.App == c.App && def.Ref.Name == c.GeneratedPage {
			continue
		}
		p, err := c.ProjectPage(*def.Page)
		if err != nil {
			return err
		}
		if p.Object.Name != e.Type && !slices.ContainsFunc(c.QueryReferences(p), func(ref platform.AssetRef) bool { return ref.Kind == platform.AssetObject && ref.Name == e.Type }) && !slices.ContainsFunc(p.DataBindings, func(s platform.PageDataBinding) bool {
			return s.Object.Name == e.Type
		}) {
			continue
		}
		for _, trigger := range p.ActionTriggers {
			for _, ref := range trigger.Actions {
				if removedAction(ref) {
					return fmt.Errorf("page %s: removed action %s", p.Name, ref.Name)
				}
			}
		}
		owner := draft.App(def.Ref.App)
		if owner == nil {
			return fmt.Errorf("page %s has no owner %s", def.Ref, def.Ref.App)
		}
		if err := draft.InstallPage(owner, p); err != nil {
			return fmt.Errorf("release dependent %s: %w", def.Ref, err)
		}
	}
	return nil
}
