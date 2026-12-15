package objects

import (
	"encoding/json"
	ruleexpr "platformserver/expr"
	"platformserver/platform"
	"reflect"
	"slices"
	"strconv"
	"strings"
)

func PropertyValueType(field platform.FieldInfo) string {
	switch field.Type {
	case "text", "longtext", "choice", "member":
		return "string"
	case "boolean":
		return "boolean"
	case "integer", "decimal":
		return "decimal"
	}
	return ""
}

func propertyValues(info platform.RecordTypeInfo, record any) (map[string]any, map[string]string) {
	values, errors := map[string]any{}, map[string]string{}
	row := reflect.ValueOf(record)
	for _, field := range info.Fields {
		typ := PropertyValueType(field)
		value := row.FieldByIndex(field.Index)
		if value.Kind() == reflect.Pointer {
			if value.IsNil() {
				continue
			}
			value = value.Elem()
		}
		names := (field.Type == "tags" || field.Type == "json") && value.Kind() == reflect.Slice && value.Type().Elem().Kind() == reflect.String && !value.IsNil()
		if typ == "" && !names && !slices.Contains([]string{"reference", "date", "datetime", "money", "quantity", "attachment", "float"}, field.Type) || (field.Type == "datetime" || field.Type == "quantity") && value.IsZero() {
			continue
		}
		if typ == "" {
			raw, err := json.Marshal(value.Interface())
			if err != nil {
				errors[field.Name] = "Property value is unavailable."
				continue
			}
			var decoded any
			decoder := json.NewDecoder(strings.NewReader(string(raw)))
			decoder.UseNumber()
			if decoder.Decode(&decoded) != nil {
				errors[field.Name] = "Property value is unavailable."
				continue
			}
			if field.Type == "money" {
				switch object := decoded.(type) {
				case map[string]any:
					switch amount := object["amount"].(type) {
					case json.Number:
						object["amount"] = amount.String()
					}
				}
			}
			values[field.Name] = decoded
			continue
		}
		if typ == "decimal" {
			raw, err := json.Marshal(value.Interface())
			if err != nil {
				errors[field.Name] = "Property value is unavailable."
				continue
			}
			text := string(raw)
			if at := strings.IndexAny(text, "eE"); at >= 0 {
				exponent, err := strconv.Atoi(text[at+1:])
				if err != nil || exponent < -308 || exponent > 308 {
					errors[field.Name] = "Property value exceeds its budget."
					continue
				}
				mantissa := text[:at]
				sign := ""
				if strings.HasPrefix(mantissa, "-") {
					sign = "-"
					mantissa = mantissa[1:]
				}
				parts := strings.Split(mantissa, ".")
				digits := strings.Join(parts, "")
				point := len(parts[0]) + exponent
				if point <= 0 {
					text = sign + "0." + strings.Repeat("0", -point) + digits
				} else if point >= len(digits) {
					text = sign + digits + strings.Repeat("0", point-len(digits))
				} else {
					text = sign + digits[:point] + "." + digits[point:]
				}
			}
			parsed, err := ruleexpr.ParseDecimal(text)
			if err != nil {
				errors[field.Name] = "Property value exceeds its budget."
			} else {
				values[field.Name] = parsed
			}
			continue
		}
		if typ == "string" && value.Kind() == reflect.String {
			values[field.Name] = value.String()
		} else if typ == "boolean" && value.Kind() == reflect.Bool {
			values[field.Name] = value.Bool()
		} else {
			errors[field.Name] = "Property value is unavailable."
		}
	}
	return values, errors
}
