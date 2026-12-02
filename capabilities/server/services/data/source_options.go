package data

import (
	"encoding/json"

	pb "platformkernel/gen/platform/kernel/v1alpha1"
	"platformserver/platform"
)

const (
	ReadSourceTables  = "source-tables"
	ReadSourceColumns = "source-columns"
	ReadSourceFields  = "source-fields"
)

var OptionReads = []string{ReadSourceTables, ReadSourceColumns, ReadSourceFields}

var OptionReadInputs = map[string][]platform.Field{
	ReadSourceTables:  {{Name: "connection", Type: "string", Description: "Connection ID"}},
	ReadSourceColumns: {{Name: "connection", Type: "string", Description: "Connection ID"}, {Name: "entity", Type: "string", Description: "schema.table"}},
	ReadSourceFields:  {{Name: "object", Type: "string", Description: "Target object type"}},
}

type Option struct {
	Value string `json:"value" source:"record"`
	Label string `json:"label" source:"record"`
}

func sourceOptionFields(payload []platform.Field) []platform.Field {
	payload = append([]platform.Field(nil), payload...)
	columns := "/v1/" + ReadSourceColumns + "?connection={connection}&entity={entity}"
	for i := range payload {
		switch payload[i].Name {
		case "entity":
			payload[i].From = "/v1/" + ReadSourceTables + "?connection={connection}"
		case "object":
			payload[i].From, payload[i].Key = "/v1/entities", "type"
		case "key", "since":
			payload[i].From = columns
		case "mapping":
			payload[i].Fields = append([]platform.Field(nil), payload[i].Fields...)
			for j := range payload[i].Fields {
				switch payload[i].Fields[j].Name {
				case "from":
					payload[i].Fields[j].From = columns
				case "to":
					payload[i].Fields[j].From = "/v1/" + ReadSourceFields + "?object={object}"
				}
			}
		}
	}
	return payload
}

func (o *Owner) ReadOptions(c platform.Caller, name string, inputs json.RawMessage) (any, *platform.Error) {
	if !c.Holds(c.App, Builder) && !c.Holds(c.App, Integrator) {
		return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_POLICY_DENIED}
	}
	var in struct{ Connection, Entity, Object string }
	if len(inputs) > 0 && json.Unmarshal(inputs, &in) != nil {
		return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "Read inputs are not valid")
	}
	out := []Option{}
	if name == ReadSourceFields {
		info, ok := o.lookupEntity(in.Object)
		roles := c.Member.RolesIn(in.Object)
		for _, field := range info.Fields {
			if ok && !field.ReadOnly && !field.Supplemental && !field.Internal && field.Type != "lines" && field.ReadableFor(c.Member, roles) && field.WritesAny(roles) {
				out = append(out, Option{Value: field.Name, Label: field.Title})
			}
		}
		return out, nil
	}
	conn, ok := platform.Get[Connection](c, in.Connection)
	if !ok || conn.Last == nil || !c.Readable(ConnectionType+"/"+in.Connection) {
		return out, nil
	}
	for _, table := range conn.Last.Tables {
		if name == ReadSourceTables {
			out = append(out, Option{Value: table.Name, Label: table.Name})
			continue
		}
		for _, column := range table.Columns {
			if table.Name == in.Entity {
				out = append(out, Option{Value: column.Name, Label: column.Name + " · " + column.Type})
			}
		}
	}
	return out, nil
}
