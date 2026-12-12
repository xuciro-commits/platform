package actions

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"math/big"
	ruleprotocol "platformserver/kernel/protocol"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	pb "platformkernel/gen/platform/kernel/v1alpha1"
	"platformserver/kernel/records"
	"platformserver/platform"
	"platformserver/services/ontology"
)

func (b *Runtime) txnPost(c platform.Caller, r *pb.ChangeRecord, step platform.TxnStep, frame string, scope platform.RuleReadSpec, subject any, inputs map[string]any, proposal ruleprotocol.TransactionProposal, now time.Time, reserve func(string) *platform.Error) (string, *platform.Error) {
	p := step.Post
	if p.ReverseBy != "" {
		return b.txnPostReverseBy(c, r, step, scope, subject, inputs, now, reserve)
	}
	if len(p.Legs) > 0 {
		return b.txnPostDoubleEntry(c, r, step, frame, scope, subject, inputs, proposal, now, reserve)
	}
	entity, found := b.Entities[step.Target.Type]
	if !found {
		return "", platform.Refuse(pb.ErrorCode_ERROR_CODE_CONFLICT, "Transaction balance object is unavailable")
	}
	info, _ := records.Describe(b.App, entity, func(reflect.Type) string { return "" })
	patch := map[string]any{}
	keys := []string{}
	for _, match := range p.Match {
		field, _ := info.Field(match.Field)
		expr, err := ontology.AssignmentExpr(field.Type, match, scope)
		if err != nil {
			return "", platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "{why}", err.Error())
		}
		value, problem := ruleprotocol.RuleAssignment(expr, scope, c, subject, inputs, now, b.Lookup)
		if problem != nil {
			return "", problem
		}
		patch[match.Field] = value
		keys = append(keys, constructionText(value))
	}
	sum := sha256.Sum256([]byte(entity.Type + "\x00" + strings.Join(keys, "\x00")))
	id := "bal-" + hex.EncodeToString(sum[:12])
	if err := reserve(entity.Type + "/" + id); err != nil {
		return "", err
	}
	rows, _, problem := c.FindOf(reflect.TypeOf(entity.Model), platform.Query{Domain: platform.Raw([]any{[]any{"id", "=", id}}), Limit: 1})
	if problem != nil {
		return "", problem
	}
	kind := platform.RuleFieldKind(func() string { field, _ := info.Field(p.Field); return field.Type }())
	verb := "create"
	current := platform.ExprPresent(kind, json.Number("0"))
	if len(rows) > 0 {
		verb = "edit"
		raw, problem := c.ReadRecord(entity.Type, id, now)
		if problem != nil {
			return "", problem
		}
		var values map[string]json.RawMessage
		_ = json.Unmarshal(raw, &values)
		if value := values[p.Field]; len(value) > 0 && string(value) != "null" {
			current = platform.ExprValue{Kind: kind, Status: "value", Data: value}
		}
	}
	amount, problem := ruleprotocol.EvaluateRule(p.Amount, scope, c, subject, inputs, now, b.Lookup)
	if problem != nil {
		return "", problem
	}
	if kind == "money" && verb == "create" {
		var money map[string]json.RawMessage
		_ = json.Unmarshal(amount.Value.Data, &money)
		current = platform.ExprPresent("money", map[string]any{"amount": 0, "currency": json.RawMessage(money["currency"])})
	} else if kind == "quantity" && verb == "create" {
		var q platform.Quantity
		_ = json.Unmarshal(amount.Value.Data, &q)
		q.Amount, q.BaseAmount = "0", "0"
		current = platform.ExprPresent("quantity", q)
	}
	op := "+"
	if p.Subtract {
		op = "-"
	}
	next, problem := txnMath(c.Rules(), kind, op, current, amount.Value, now)
	if problem != nil {
		return "", problem
	}
	if p.Floor {
		zero := platform.ExprPresent(kind, 0)
		if kind == "money" {
			var money map[string]json.RawMessage
			_ = json.Unmarshal(next.Data, &money)
			zero = platform.ExprPresent("money", map[string]any{"amount": 0, "currency": json.RawMessage(money["currency"])})
		} else if kind == "quantity" {
			var q platform.Quantity
			_ = json.Unmarshal(next.Data, &q)
			q.Amount, q.BaseAmount = "0", "0"
			zero = platform.ExprPresent("quantity", q)
		}
		comparison, err := c.Rules().CompareExprValues(next, zero)
		if err != nil || comparison < 0 {
			return "", platform.Refuse(pb.ErrorCode_ERROR_CODE_CONFLICT, "The balance cannot fall below zero")
		}
	}
	value, err := ruleprotocol.ExprGoValue(next)
	if err != nil {
		return "", platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "{why}", err.Error())
	}
	patch[p.Field] = value
	return id, b.Ledger.ApplyTxnRecord(c, r, entity, verb, id, platform.Raw(patch), now)
}

type preparedPostLeg struct {
	name    string
	id      string
	entity  platform.RecordType
	info    platform.RecordTypeInfo
	patch   map[string]any
	sources []string
	raw     map[string]json.RawMessage
}

func isEntityBalanceMeasure(entity platform.RecordType, field string) bool {
	if entity.Ledger == nil {
		return false
	}
	for _, bal := range entity.Ledger.Balances {
		if slices.Contains(bal.Measures, field) {
			return true
		}
	}
	return false
}

func applyLegDirection(kind, direction, legName, fieldName string, val any) (any, json.RawMessage, *platform.Error) {
	raw := platform.Raw(val)
	if direction == "" {
		return val, raw, nil
	}
	negErr := func() *platform.Error {
		return platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT,
			"Double-entry {direction} leg {leg} measure {measure} cannot be negative",
			direction, legName, fieldName)
	}
	switch kind {
	case "quantity":
		q, amt, base, empty, err := ruleprotocol.ParseSealedQuantityRat(raw, "")
		if err != nil || empty {
			return nil, nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "Invalid quantity measure on leg {leg}", legName)
		}
		if amt.Sign() < 0 || base.Sign() < 0 {
			return nil, nil, negErr()
		}
		if direction == "credit" {
			neg, nErr := ruleprotocol.NegateSealedQuantity(q)
			if nErr != nil {
				return nil, nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "{why}", nErr.Error())
			}
			return neg, platform.Raw(neg), nil
		}
		return q, platform.Raw(q), nil
	case "money":
		var m platform.Money
		if json.Unmarshal(raw, &m) != nil || m.Currency == "" {
			return nil, nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "Invalid money measure on leg {leg}", legName)
		}
		if m.Amount < 0 {
			return nil, nil, negErr()
		}
		if direction == "credit" {
			m.Amount = -m.Amount
		}
		return m, platform.Raw(m), nil
	case "integer":
		r, err := records.ParseLedgerDecimal(raw)
		if err != nil || !r.IsInt() || !r.Num().IsInt64() {
			return nil, nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "Invalid integer measure on leg {leg}", legName)
		}
		if r.Sign() < 0 {
			return nil, nil, negErr()
		}
		n := r.Num().Int64()
		if direction == "credit" {
			n = -n
		}
		return n, platform.Raw(n), nil
	default:
		r, err := records.ParseLedgerDecimal(raw)
		if err != nil {
			return nil, nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "Invalid decimal measure on leg {leg}", legName)
		}
		if r.Sign() < 0 {
			return nil, nil, negErr()
		}
		if direction == "credit" {
			r.Neg(r)
		}
		text, fErr := records.FormatLedgerDecimal(r)
		if fErr != nil {
			return nil, nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "{why}", fErr.Error())
		}
		num := json.Number(text)
		return num, platform.Raw(num), nil
	}
}

func verifyDoubleEntryConservation(stepName string, conserve []string, legs []preparedPostLeg) *platform.Error {
	for _, m := range conserve {
		kind := ""
		var sumRat *big.Rat
		var sumCents *big.Int
		currency, dim, baseUnit := "", "", ""
		participating := 0
		for _, leg := range legs {
			field, ok := leg.info.Field(m)
			raw, has := leg.raw[m]
			if !ok || !has || len(raw) == 0 || string(raw) == "null" {
				if isEntityBalanceMeasure(leg.entity, m) {
					return platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "Double-entry leg {leg} is missing conserved measure {measure}", leg.name, m)
				}
				continue
			}
			fKind := field.Type
			if fKind == "integer" {
				fKind = "decimal"
			}
			if kind == "" {
				kind = fKind
			} else if kind != fKind {
				return platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "Double-entry measure {measure} mixes incompatible types", m)
			}
			switch fKind {
			case "quantity":
				q, _, base, empty, err := ruleprotocol.ParseSealedQuantityRat(raw, field.Dimension)
				if err != nil || empty {
					return platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "Double-entry leg {leg} has invalid quantity on {measure}", leg.name, m)
				}
				if dim == "" {
					dim, baseUnit = q.Dimension, q.BaseUnit
					sumRat = new(big.Rat).Set(base)
				} else {
					if q.Dimension != dim || q.BaseUnit != baseUnit {
						return platform.Refuse(pb.ErrorCode_ERROR_CODE_CONFLICT, "Double-entry posting {step} mixes incompatible quantity dimensions or base units on {measure}", stepName, m)
					}
					sumRat.Add(sumRat, base)
				}
			case "money":
				var mv platform.Money
				if json.Unmarshal(raw, &mv) != nil || mv.Currency == "" {
					return platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "Double-entry leg {leg} has invalid money on {measure}", leg.name, m)
				}
				if currency == "" {
					currency = mv.Currency
					sumCents = big.NewInt(mv.Amount)
				} else {
					if mv.Currency != currency {
						return platform.Refuse(pb.ErrorCode_ERROR_CODE_CONFLICT, "Double-entry posting {step} mixes currencies ({c1} vs {c2}) on {measure}", stepName, currency, mv.Currency, m)
					}
					sumCents.Add(sumCents, big.NewInt(mv.Amount))
				}
			default:
				r, err := records.ParseLedgerDecimal(raw)
				if err != nil {
					return platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "Double-entry leg {leg} has invalid numeric value on {measure}", leg.name, m)
				}
				if sumRat == nil {
					sumRat = new(big.Rat).Set(r)
				} else {
					sumRat.Add(sumRat, r)
				}
			}
			participating++
		}
		if participating < 2 {
			return platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "Double-entry conserved measure {measure} requires at least two legs", m)
		}
		switch kind {
		case "quantity":
			if sumRat.Sign() != 0 {
				netText, err := ruleprotocol.FormatQuantityRat(sumRat)
				if err != nil {
					netText = sumRat.RatString()
				}
				return platform.Refuse(pb.ErrorCode_ERROR_CODE_CONFLICT,
					"Double-entry posting {step} is unbalanced on {measure}: net {net} {unit}",
					stepName, m, netText, baseUnit)
			}
		case "money":
			if sumCents.Sign() != 0 {
				return platform.Refuse(pb.ErrorCode_ERROR_CODE_CONFLICT,
					"Double-entry posting {step} is unbalanced on {measure}: net {net} {currency}",
					stepName, m, sumCents.String(), currency)
			}
		default:
			if sumRat.Sign() != 0 {
				netText, err := records.FormatLedgerDecimal(sumRat)
				if err != nil {
					netText = sumRat.RatString()
				}
				return platform.Refuse(pb.ErrorCode_ERROR_CODE_CONFLICT,
					"Double-entry posting {step} is unbalanced on {measure}: net {net}",
					stepName, m, netText)
			}
		}
	}
	return nil
}

func (b *Runtime) txnPostDoubleEntry(c platform.Caller, r *pb.ChangeRecord, step platform.TxnStep, frame string, scope platform.RuleReadSpec, subject any, inputs map[string]any, proposal ruleprotocol.TransactionProposal, now time.Time, reserve func(string) *platform.Error) (string, *platform.Error) {
	p := step.Post
	if len(p.Legs) < 2 {
		return "", platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "Double-entry posting requires at least two legs")
	}
	defaultOn := c.Today(now)
	if p.On != nil {
		val, failure := ruleprotocol.RuleAssignment(*p.On, scope, c, subject, inputs, now, b.Lookup)
		if failure != nil {
			return "", failure
		}
		defaultOn = strings.TrimSpace(constructionText(val))
		if _, err := time.Parse(time.DateOnly, defaultOn); err != nil {
			return "", platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "Double-entry posting requires a valid business date")
		}
	}

	prepared := make([]preparedPostLeg, len(p.Legs))
	for i, leg := range p.Legs {
		legName := leg.Name
		if legName == "" {
			legName = strconv.Itoa(i + 1)
		}
		targetType := leg.Target
		if targetType == "" {
			targetType = step.Target.Type
		}
		entity, found := b.Entities[targetType]
		if !found || entity.Ledger == nil {
			return "", platform.Refuse(pb.ErrorCode_ERROR_CODE_CONFLICT, "Double-entry ledger object is unavailable")
		}
		info, _ := records.Describe(b.App, entity, func(reflect.Type) string { return "" })
		legID := r.GetChangeId() + "-" + step.Name
		if frame != "" {
			legID += "-" + strings.ReplaceAll(frame, "/", "-")
		}
		legID += "-" + legName
		if err := reserve(entity.Type + "/" + legID); err != nil {
			return "", err
		}
		patch := map[string]any{"on": defaultOn}
		rawMap := map[string]json.RawMessage{"on": platform.Raw(defaultOn)}
		var sources []string
		for _, assignment := range leg.Changes {
			field, ok := info.Field(assignment.Field)
			if !ok {
				return "", platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "Double-entry field {field} is undeclared", assignment.Field)
			}
			expr, err := ontology.AssignmentExpr(field.Type, assignment, scope)
			if err != nil {
				return "", platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "{why}", err.Error())
			}
			res, failure := ruleprotocol.EvaluateRule(expr, scope, c, subject, inputs, now, b.Lookup)
			sources = append(sources, res.Sources...)
			if failure != nil {
				return "", failure
			}
			if res.Value.Status == "null" || res.Value.Status == "missing" {
				continue
			}
			val, convErr := ruleprotocol.ExprGoValue(res.Value)
			if convErr != nil {
				return "", platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "{why}", convErr.Error())
			}
			if field.Type == "quantity" {
				sealed, sealErr := ruleprotocol.SealQuantityAny(c, val, field.Dimension, field.UnitRef, false, now)
				if sealErr != nil {
					return "", sealErr
				}
				val = sealed
			}
			rawVal := platform.Raw(val)
			if isEntityBalanceMeasure(entity, field.Name) {
				var dirErr *platform.Error
				val, rawVal, dirErr = applyLegDirection(field.Type, leg.Direction, legName, field.Name, val)
				if dirErr != nil {
					return "", dirErr
				}
			}
			patch[field.Name] = val
			rawMap[field.Name] = rawVal
		}
		prepared[i] = preparedPostLeg{
			name:    legName,
			id:      legID,
			entity:  entity,
			info:    info,
			patch:   patch,
			sources: sources,
			raw:     rawMap,
		}
	}

	conserve := slices.Clone(p.Conserve)
	if len(conserve) == 0 {
		for _, bal := range prepared[0].entity.Ledger.Balances {
			for _, m := range bal.Measures {
				if !slices.Contains(conserve, m) {
					conserve = append(conserve, m)
				}
			}
		}
	}

	if refusal := verifyDoubleEntryConservation(step.Name, conserve, prepared); refusal != nil {
		return "", refusal
	}

	for i := range prepared {
		leg := &prepared[i]
		curEntity, writable := proposal.Apply(leg.entity, leg.info, leg.patch, leg.sources)
		if err := b.Ledger.ApplyTxnRecord(c, r, curEntity, "create", leg.id, platform.Raw(writable), now); err != nil {
			return "", err
		}
		if stored, exists := c.RecordValue(reflect.TypeOf(leg.entity.Model), leg.id); exists {
			var afterMap map[string]json.RawMessage
			_ = json.Unmarshal(platform.Raw(stored), &afterMap)
			if afterMap != nil {
				leg.raw = afterMap
			}
		}
		inputs["step."+step.Name+"."+leg.name] = leg.id
	}

	if refusal := verifyDoubleEntryConservation(step.Name, conserve, prepared); refusal != nil {
		return "", refusal
	}
	return prepared[0].id, nil
}

func (b *Runtime) txnPostReverseBy(c platform.Caller, r *pb.ChangeRecord, step platform.TxnStep, scope platform.RuleReadSpec, subject any, inputs map[string]any, now time.Time, reserve func(string) *platform.Error) (string, *platform.Error) {
	p := step.Post
	entity, found := b.Entities[step.Target.Type]
	if !found || entity.Ledger == nil {
		return "", platform.Refuse(pb.ErrorCode_ERROR_CODE_CONFLICT, "Ledger group reversal target is unavailable")
	}
	revOn := c.Today(now)
	if p.On != nil {
		val, failure := ruleprotocol.RuleAssignment(*p.On, scope, c, subject, inputs, now, b.Lookup)
		if failure != nil {
			return "", failure
		}
		revOn = strings.TrimSpace(constructionText(val))
		if _, err := time.Parse(time.DateOnly, revOn); err != nil {
			return "", platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "Ledger group reversal requires a valid business date")
		}
	}
	subjectID, _ := inputs["$subject"].(string)
	if subjectID == "" {
		return "", platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_REFERENCE, "Ledger group reversal subject is unavailable")
	}
	rows, total, problem := c.FindOf(reflect.TypeOf(entity.Model), platform.Query{
		Domain: platform.Raw([][]any{{p.ReverseBy, "=", subjectID}}),
		Sort:   []string{"id"},
		Limit:  platform.TxnMaxIterations,
	})
	if problem != nil {
		return "", problem
	}
	if total > len(rows) {
		return "", platform.Refuse(pb.ErrorCode_ERROR_CODE_CONFLICT, "Transaction iteration exceeds its limit")
	}
	type factMeta struct {
		id, reverses string
	}
	metas := make([]factMeta, 0, len(rows))
	reversedSet := map[string]bool{}
	for _, row := range rows {
		var m map[string]json.RawMessage
		_ = json.Unmarshal(platform.Raw(row), &m)
		var id, rev string
		_ = json.Unmarshal(m["id"], &id)
		_ = json.Unmarshal(m["reverses"], &rev)
		if rev != "" {
			reversedSet[rev] = true
		}
		metas = append(metas, factMeta{id: id, reverses: rev})
	}
	var activeIDs []string
	for _, fm := range metas {
		if fm.id != "" && fm.reverses == "" && !reversedSet[fm.id] {
			activeIDs = append(activeIDs, fm.id)
		}
	}
	if len(activeIDs) == 0 {
		return "", platform.Refuse(pb.ErrorCode_ERROR_CODE_CONFLICT, "No active ledger postings to reverse")
	}
	for _, id := range activeIDs {
		if err := reserve(entity.Type + "/" + id); err != nil {
			return "", err
		}
		if err := b.Ledger.ApplyTxnRecord(c, r, entity, "reverse", id, platform.Raw(map[string]any{"on": revOn}), now); err != nil {
			return "", err
		}
	}
	return activeIDs[0], nil
}

func constructionText(value any) string {
	switch v := value.(type) {
	case string:
		return v
	case json.Number:
		return v.String()
	default:
		raw, _ := json.Marshal(v)
		return string(raw)
	}
}

func txnCallValue(call platform.TxnCall, raw json.RawMessage) (platform.ExprValue, *platform.Error) {
	var value any
	decoder := json.NewDecoder(strings.NewReader(string(raw)))
	decoder.UseNumber()
	if decoder.Decode(&value) != nil {
		return platform.ExprValue{}, platform.Refuse(pb.ErrorCode_ERROR_CODE_CONFLICT, "The transaction query returned an invalid result")
	}
	for _, part := range call.ResultPath {
		switch current := value.(type) {
		case map[string]any:
			value = current[part]
		case []any:
			index, err := strconv.Atoi(part)
			if err != nil || index < 0 || index >= len(current) {
				value = nil
			} else {
				value = current[index]
			}
		default:
			value = nil
		}
	}
	if value == nil {
		return platform.ExprValue{}, platform.Refuse(pb.ErrorCode_ERROR_CODE_CONFLICT, "The transaction query result path is missing")
	}
	return platform.ExprPresent(call.ResultType.Kind, value), nil
}

func (b *Runtime) txnParameters(c platform.Caller, sets []platform.TxnSet, scope platform.RuleReadSpec, subject any, inputs map[string]any, now time.Time) (json.RawMessage, *platform.Error) {
	values := map[string]any{}
	for _, set := range sets {
		expr, err := ontology.DispatchParameter(set, scope)
		if err != nil {
			return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "{why}", err.Error())
		}
		value, problem := ruleprotocol.RuleAssignment(expr, scope, c, subject, inputs, now, b.Lookup)
		if problem != nil {
			return nil, problem
		}
		values[set.Field] = value
	}
	return platform.Raw(values), nil
}
