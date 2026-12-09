package ontology

import (
	"encoding/json"
	"fmt"
	"platformserver/kernel/protocol"
	"reflect"
	"slices"
	"time"

	pb "platformkernel/gen/platform/kernel/v1alpha1"
	"platformserver/platform"
)

type ObjectRuntimeEnvironment struct {
	Lookup      func(string) (platform.RecordTypeInfo, bool)
	Member      func(string) (platform.Member, bool)
	Transaction func(platform.Caller, *pb.ChangeRecord, *platform.BusinessTxn, time.Time) *platform.Error
	Touch       func(platform.Caller, *pb.ChangeRecord, string, string, time.Time) *platform.Error
}

func CompileObjectEntity(o Object, env ObjectRuntimeEnvironment) platform.RecordType {
	entity := CompileObjectShape(o, AppID, BuilderRole)
	std, scope, roles := CompileAccess(o, BuilderRole, UserRole)
	std.Restore = std.Archive && !slices.ContainsFunc(o.Actions, func(action Action) bool { return action.Name == "restore" })
	if o.Ledger {
		std.Edit, std.Archive, std.Restore = false, false, false
	}
	if len(o.Ask) > 0 {
		std.Ask = map[string]string{}
		for verb, spec := range o.Ask {
			if spec.Enabled {
				std.Ask[verb] = spec.Reason
			}
		}
	}
	entity.Standard, entity.Scope = std, scope
	entity.Lifecycle = compileLifecycle(o, roles, env)
	entity.TransactionDestination = TransactionDestination
	entity.Validate = validateObject(o, entity.Model, env)
	entity.CreateTxn = o.CreateTransaction
	entity.EnterpriseUse = o.EnterpriseUse
	parents := slices.DeleteFunc(slices.Clone(o.Fields), func(f Field) bool { return f.Type != "reference" || f.Inverse == "" })
	if o.CreateTransaction != nil || len(parents) > 0 {
		entity.Follow = func(c platform.Caller, r *pb.ChangeRecord, verb string, before any, now time.Time) *platform.Error {
			if verb == "create" && o.CreateTransaction != nil {
				if env.Transaction == nil {
					return platform.Refuse(pb.ErrorCode_ERROR_CODE_CONFLICT, "Creation transactions need their original owner")
				}
				if err := env.Transaction(c, r, o.CreateTransaction, now); err != nil {
					return err
				}
			}
			return rollUp(c, r, o, reflect.TypeOf(entity.Model), parents, env, before, now)
		}
	}
	return entity
}

func rollUp(c platform.Caller, r *pb.ChangeRecord, o Object, model reflect.Type, parents []Field, env ObjectRuntimeEnvironment, before any, now time.Time) *platform.Error {
	if env.Touch == nil || env.Lookup == nil {
		return nil
	}
	after, found := c.RecordValue(model, c.TransactionInput(r).GetTarget().GetId())
	if !found {
		return nil
	}
	var records []map[string]json.RawMessage
	for _, value := range []any{before, after} {
		var record map[string]json.RawMessage
		if raw, err := json.Marshal(value); value != nil && err == nil && json.Unmarshal(raw, &record) == nil {
			records = append(records, record)
		}
	}
	for _, f := range parents {
		info, ok := env.Lookup(f.Ref)
		if !ok || len(info.LocalRules) == 0 || !slices.ContainsFunc(info.Sets, func(set platform.RecordSet) bool { return set.Object == o.Type() && set.From == f.Inverse }) {
			continue
		}
		var touched []string
		for _, record := range records {
			var parent string
			if json.Unmarshal(record[f.Name], &parent) != nil || parent == "" || slices.Contains(touched, parent) {
				continue
			}
			touched = append(touched, parent)
			if err := env.Touch(c, r, f.Ref, parent, now); err != nil {
				return err
			}
		}
	}
	return nil
}

func compileLifecycle(o Object, roles []string, env ObjectRuntimeEnvironment) *platform.Lifecycle {
	if len(o.States) == 0 && len(o.Actions) == 0 {
		return nil
	}
	life := &platform.Lifecycle{}
	if len(o.States) > 0 {
		life.Field, life.Initial = "state", o.States[0].Name
		for _, state := range o.States {
			life.States = append(life.States, platform.State{Name: state.Name, Title: state.Title, Tone: state.Tone, Description: state.Description})
		}
	}
	for _, action := range o.Actions {
		payload := []platform.Field{}
		for _, input := range action.Inputs {
			payload = append(payload, input.Field())
		}
		takers := slices.Clone(roles)
		if len(action.Roles) > 0 {
			takers = append([]string{BuilderRole}, action.Roles...)
		}
		var approval *platform.Approval
		if action.Approval != nil {
			approval = &platform.Approval{Pending: action.Approval.Pending, Rejected: action.Approval.Rejected}
			for _, level := range action.Approval.Levels {
				next := platform.ApprovalLevel{Title: level.Title, AppRole: level.Role, All: level.All}
				if level.Manager {
					next.Role = platform.ManagerRole
				}
				approval.Levels = append(approval.Levels, next)
			}
		}
		criteria, _ := ActionCriteria(o, AppID, BuilderRole, action, env.Lookup)
		description := action.Description
		if description == "" {
			description = "Apply this business transaction."
		}
		var stateCriteria *platform.FieldCondition
		if life.Field != "" {
			stateCriteria = &platform.FieldCondition{Field: life.Field, In: slices.Clone(action.From)}
		}
		life.Actions = append(life.Actions, platform.ActionType{ConfirmationOnly: action.ConfirmationOnly, Ask: action.Ask.Enabled, AskReason: action.Ask.Reason, Adoption: action.Adoption, Open: action.Open,
			Criteria: platform.ActionCriteria{State: stateCriteria, Business: criteria},
			Name:     action.Name, Title: action.Title, Description: description, Roles: takers, Capability: o.Name, Parameters: payload, Approval: approval, DeferRequired: true,
			Rules: []platform.ActionRule{{Transaction: &platform.TransactionRule{Spec: action.Transaction, Run: func(c platform.Caller, r *pb.ChangeRecord, now time.Time) *platform.Error {
				if env.Transaction == nil {
					return platform.Refuse(pb.ErrorCode_ERROR_CODE_CONFLICT, "Business transactions need their original owner")
				}
				return env.Transaction(c, r, action.Transaction, now)
			}}}}})
	}
	return life
}

func validateObject(o Object, model any, env ObjectRuntimeEnvironment) func(platform.Caller, any) *platform.Error {
	typ := reflect.TypeOf(model)
	var members [][]int
	if env.Member != nil {
		for _, field := range o.Fields {
			if field.Type == "member" {
				column, _ := typ.FieldByName(GoName(field.Name))
				members = append(members, column.Index)
			}
		}
	}
	type filteredReference struct {
		field   Field
		index   []int
		sources map[string][]int
	}
	var filters []filteredReference
	for _, field := range o.Fields {
		if len(field.RefWhere) == 0 {
			continue
		}
		column, _ := typ.FieldByName(GoName(field.Name))
		var sources map[string][]int
		for _, condition := range field.RefWhere {
			if condition.FromField != "" {
				if sources == nil {
					sources = map[string][]int{}
				}
				if srcCol, ok := typ.FieldByName(GoName(condition.FromField)); ok {
					sources[condition.FromField] = srcCol.Index
				}
			}
		}
		filters = append(filters, filteredReference{field, column.Index, sources})
	}
	if o.Extends == "" && len(members) == 0 && len(filters) == 0 {
		return nil
	}
	return func(c platform.Caller, record any) *platform.Error {
		value := reflect.ValueOf(record).Elem()
		if !c.Replaying {
			for _, column := range members {
				if id := value.FieldByIndex(column).String(); id != "" {
					if _, found := env.Member(id); !found {
						return &platform.Error{Code: pb.ErrorCode_ERROR_CODE_INVALID_REFERENCE}
					}
				}
			}
		}
		if !c.Replaying && len(filters) > 0 {
			id := value.Field(0).Interface().(platform.Record).ID
			prior, exists := c.RecordValue(typ, id)
			for _, filter := range filters {
				ref := value.FieldByIndex(filter.index).String()
				sameSources := exists
				var priorVal reflect.Value
				if exists {
					priorVal = reflect.ValueOf(prior)
					for _, srcIdx := range filter.sources {
						if priorVal.FieldByIndex(srcIdx).String() != value.FieldByIndex(srcIdx).String() {
							sameSources = false
							break
						}
					}
				}
				if ref == "" || sameSources && priorVal.FieldByIndex(filter.index).String() == ref {
					continue
				}
				raw, refusal := c.ReadRecord(filter.field.Ref, ref, time.Time{})
				var target map[string]json.RawMessage
				if refusal != nil || json.Unmarshal(raw, &target) != nil || slices.ContainsFunc(filter.field.RefWhere, func(condition platform.FieldCondition) bool {
					var candidate any
					if json.Unmarshal(target[condition.Field], &candidate) != nil || candidate == nil {
						return true
					}
					if condition.FromField != "" {
						srcIdx, ok := filter.sources[condition.FromField]
						expected := ""
						if ok {
							expected = value.FieldByIndex(srcIdx).String()
						}
						return expected == "" || fmt.Sprint(candidate) != expected
					}
					return !condition.Holds(fmt.Sprint(candidate), c.Rules())
				}) {
					return c.RefuseFields([]platform.FieldIssue{{Code: "reference_filter", Path: []string{filter.field.Name}, Message: "The selected record does not meet the reference filter."}})
				}
			}
		}
		if o.Extends == "" {
			return nil
		}
		if !c.Replaying && env.Lookup != nil && o.Extends != protocol.EnterpriseBase {
			base, exists := env.Lookup(o.Extends)
			if !exists {
				return platform.Refuse(pb.ErrorCode_ERROR_CODE_CONFLICT, "Extension base {type} is unavailable", o.Extends)
			}
			shape := platform.RecordTypeInfo{Type: o.Type(), Extends: o.Extends, ExtensionSource: o.ExtensionSource}
			for _, field := range o.Fields {
				shape.Fields = append(shape.Fields, platform.FieldInfo{Name: field.Name, Type: field.Type, Ref: field.Ref, Required: field.Required, ReadOnly: field.ReadOnly, AliasOf: field.AliasOf})
			}
			if err := protocol.CheckExtension(shape, base); err != nil {
				return platform.Refuse(pb.ErrorCode_ERROR_CODE_CONFLICT, err.Error())
			}
		}
		base := value.FieldByName(GoName(BaseField))
		if !base.IsValid() || base.String() == "" {
			return nil
		}
		id := value.Field(0).Interface().(platform.Record).ID
		if prior, exists := c.RecordValue(typ, id); exists && reflect.ValueOf(prior).FieldByName(GoName(BaseField)).String() != base.String() {
			return platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "{object} records stay with the record they were created for", o.Title)
		}
		domain, _ := json.Marshal([][]any{{BaseField, "=", base.String()}})
		found, _, err := c.FindOf(typ, platform.Query{Domain: domain})
		if err != nil {
			return nil
		}
		for _, record := range found {
			if other := reflect.ValueOf(record).Field(0).Interface().(platform.Record); other.ID != id && !other.Archived {
				return platform.Refuse(pb.ErrorCode_ERROR_CODE_CONFLICT, "{base} already has its {object} record", base.String(), o.Title)
			}
		}
		return nil
	}
}

func objectPublished(value Object) string {
	value.Published = ""
	return string(platform.Raw(value))
}

type ObjectEntityEnvironment struct {
	NormalizeRules       func(*Object) error
	BindActions          func(platform.Caller, *Object) error
	CaptureExtension     func(*Object) error
	CaptureSchema        func(*Object) error
	Check                func(Object, string, platform.RuleEngine) error
	ValidateInstallation func(platform.Caller, Object) error
	Install              func(platform.Caller, Object) *platform.Error
}

func ObjectEntity(env ObjectEntityEnvironment) platform.RecordType {
	return platform.RecordType{Type: ObjectType, Title: "Object type", Plural: "Object types", Model: Object{}, Display: "title",
		Description: "An object this organisation defines itself: its name, what people call it and its fields. Publishing it installs it, and records of it are kept like any other app's.",
		Validate: func(c platform.Caller, record any) *platform.Error {
			if c.Replaying {
				return nil
			}
			object := record.(*Object)
			if err := checkDefaultView(object.View); err != nil {
				return platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, err.Error())
			}
			if refusal := CheckReferenceRecords(object); refusal != nil {
				return refusal
			}
			if err := env.NormalizeRules(object); err != nil {
				return platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, err.Error())
			}
			return nil
		},
		Standard: platform.Standard{Create: true, Edit: true, Archive: true, Roles: []string{BuilderRole}, Capability: "objects"},
		Lifecycle: &platform.Lifecycle{Field: "state", Initial: "draft",
			States: []platform.State{{Name: "draft", Title: "Draft", Tone: "warning", Description: "Being defined; nothing is installed yet."},
				{Name: "published", Title: "Published", Tone: "success", Description: "Installed in this tenant: people work with its records."}},
			Actions: []platform.ActionType{{
				Name:        "publish",
				Title:       "Publish",
				Roles:       []string{BuilderRole},
				Capability:  "objects",
				Parameters:  []platform.Field{},
				Description: "Install the object as it stands. Published again, it takes its new fields, and records keep the values of the fields that remain.",
				Criteria:    platform.ActionCriteria{State: &platform.FieldCondition{Field: "state", In: []string{"draft", "published"}}},
				Rules: []platform.ActionRule{{Function: func(c platform.Caller, record any, _ json.RawMessage, now time.Time) *platform.Error {
					var object *Object
					switch value := record.(type) {
					case *Object:
						object = value
					default:
						return &platform.Error{Code: pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT}
					}
					compiled := *object
					if !c.Replaying {
						if err := env.BindActions(c, &compiled); err != nil {
							return platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, err.Error())
						}
					}
					object = &compiled
					if !c.Replaying {
						if err := env.CaptureExtension(object); err != nil {
							return platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, err.Error())
						}
						if err := env.NormalizeRules(object); err != nil {
							return platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, err.Error())
						}
						if err := env.CaptureSchema(object); err != nil {
							return platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, err.Error())
						}
					}
					if c.Staging() {
						if err := env.Check(*object, object.ID, c.Rules()); err != nil {
							return &platform.Error{Code: pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, Message: err.Error()}
						}
						if err := env.ValidateInstallation(c, *object); err != nil {
							return &platform.Error{Code: pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, Message: err.Error()}
						}
					} else if err := env.Install(c, *object); err != nil {
						return err
					}
					object.Installed = object.Type()
					object.Published = objectPublished(*object)
					if len(object.ActionTypes) > 0 {
						object.Actions = nil
						for i := range object.ActionTypes {
							object.ActionTypes[i].SourceVersion = ""
						}
					}
					*record.(*Object) = *object
					return nil
				}}, {Edit: &platform.PropertyRule{Field: "state", Allowed: []string{"published"}}}},
			}}}}
}
