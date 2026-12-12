package protocol

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	pb "platformkernel/gen/platform/kernel/v1alpha1"
	"platformserver/kernel/values"
	"platformserver/platform"
)

func unitFieldString(row map[string]any, keys ...string) string {
	for _, k := range keys {
		v, exists := row[k]
		if !exists || v == nil {
			continue
		}
		switch x := v.(type) {
		case string:
			if s := strings.TrimSpace(x); s != "" {
				return s
			}
		case json.Number:
			if s := strings.TrimSpace(x.String()); s != "" {
				return s
			}
		case float64:
			return strings.TrimSpace(fmt.Sprint(x))
		case int:
			return fmt.Sprint(x)
		case int64:
			return fmt.Sprint(x)
		}
	}
	return ""
}

func ValidDimension(dim string) bool { return values.ValidDimension(dim) }

func ValidUnitCode(code string) bool { return values.ValidUnitCode(code) }

func ValidateSealedQuantity(q platform.Quantity, expectedDim string) error {
	return values.ValidateSealedQuantity(q, expectedDim)
}

func StandardUnitsForDimension(dim string) []platform.UnitSpec {
	return values.StandardUnitsForDimension(dim)
}

func ResolveUnitSpec(c platform.Caller, unitRef, unitCode string, now time.Time) (values.UnitSpec, bool, *platform.Error) {
	code := strings.TrimSpace(unitCode)
	if !values.ValidUnitCode(code) {
		return values.UnitSpec{}, false, nil
	}
	if unitRef == "" {
		spec, ok := values.StandardUnit(code)
		return spec, ok, nil
	}
	if !c.HasRuntime() {
		return values.UnitSpec{}, false, nil
	}
	raw, readErr := c.ReadRecord(unitRef, code, now)
	if readErr != nil {
		if readErr.Code == pb.ErrorCode_ERROR_CODE_NOT_FOUND || readErr.Code == pb.ErrorCode_ERROR_CODE_POLICY_DENIED {
			return values.UnitSpec{}, false, nil
		}
		return values.UnitSpec{}, false, readErr
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var row map[string]any
	if dec.Decode(&row) != nil || row == nil {
		return values.UnitSpec{}, false, nil
	}
	if archived, _ := row["archived"].(bool); archived {
		return values.UnitSpec{}, false, nil
	}
	dim := unitFieldString(row, "dimension")
	baseUnit := unitFieldString(row, "baseunit", "baseUnit")
	if baseUnit == "" {
		baseUnit = code
	}
	fNum := unitFieldString(row, "factornum", "factorNum")
	if fNum == "" {
		fNum = "1"
	}
	fDen := unitFieldString(row, "factorden", "factorDen")
	if fDen == "" {
		fDen = "1"
	}
	return values.UnitSpec{
		Unit:      code,
		Dimension: dim,
		BaseUnit:  baseUnit,
		FactorNum: fNum,
		FactorDen: fDen,
	}, true, nil
}

func DecodeRawQuantity(raw any) (platform.Quantity, bool, error) {
	if raw == nil {
		return platform.Quantity{}, true, nil
	}
	switch v := raw.(type) {
	case platform.Quantity:
		return v, v.IsZero(), nil
	case json.RawMessage:
		trimmed := bytes.TrimSpace(v)
		if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
			return platform.Quantity{}, true, nil
		}
		dec := json.NewDecoder(bytes.NewReader(trimmed))
		dec.UseNumber()
		var m map[string]any
		if err := dec.Decode(&m); err != nil {
			return platform.Quantity{}, false, fmt.Errorf("quantity must be an object with amount and unit")
		}
		return DecodeRawQuantity(m)
	case map[string]any:
		if len(v) == 0 {
			return platform.Quantity{}, true, nil
		}
		amt := unitFieldString(v, "amount")
		unit := unitFieldString(v, "unit")
		if amt == "" && unit == "" {
			return platform.Quantity{}, true, nil
		}
		return platform.Quantity{
			Amount:     amt,
			Unit:       unit,
			Dimension:  unitFieldString(v, "dimension"),
			BaseAmount: unitFieldString(v, "baseAmount"),
			BaseUnit:   unitFieldString(v, "baseUnit"),
			FactorNum:  unitFieldString(v, "factorNum"),
			FactorDen:  unitFieldString(v, "factorDen"),
		}, false, nil
	default:
		return platform.Quantity{}, false, fmt.Errorf("quantity must be an object with amount and unit")
	}
}

func SealQuantityAny(c platform.Caller, raw any, dimension, unitRef string, forceReseal bool, now time.Time) (platform.Quantity, *platform.Error) {
	q, empty, err := DecodeRawQuantity(raw)
	if err != nil {
		return platform.Quantity{}, platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "{reason}", err.Error())
	}
	if empty {
		return platform.Quantity{}, nil
	}
	if !forceReseal && q.FactorNum != "" {
		if err := values.ValidateSealedQuantity(q, dimension); err != nil {
			return platform.Quantity{}, platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "{reason}", err.Error())
		}
		return q, nil
	}
	q.Dimension, q.BaseAmount, q.BaseUnit, q.FactorNum, q.FactorDen = "", "", "", "", ""
	var resolveErr *platform.Error
	sealed, sealErr := values.SealQuantity(q, dimension, func(code string) (values.UnitSpec, bool) {
		spec, ok, rErr := ResolveUnitSpec(c, unitRef, code, now)
		if rErr != nil {
			resolveErr = rErr
			return values.UnitSpec{}, false
		}
		return spec, ok
	})
	if resolveErr != nil {
		return platform.Quantity{}, resolveErr
	}
	if sealErr != nil {
		return platform.Quantity{}, platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "{reason}", sealErr.Error())
	}
	return sealed, nil
}
