package objects

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	pb "platformkernel/gen/platform/kernel/v1alpha1"
	ruleexpr "platformserver/expr"
	"platformserver/kernel/protocol"
	"platformserver/kernel/records"
	"platformserver/platform"
	"slices"
	"strings"
	"time"
)

type printLayoutConfig struct {
	Title  string   `json:"title"`
	Fields []string `json:"fields"`
	Footer string   `json:"footer"`
}

func parsePrintConfig(raw json.RawMessage) printLayoutConfig {
	if len(raw) == 0 {
		return printLayoutConfig{}
	}
	var wrapper struct {
		Print *printLayoutConfig `json:"print"`
	}
	if json.Unmarshal(raw, &wrapper) == nil && wrapper.Print != nil {
		return *wrapper.Print
	}
	return printLayoutConfig{}
}

func isNumericPrintField(f platform.FieldInfo) bool {
	switch f.Type {
	case "integer", "decimal", "float", "money", "quantity":
		return true
	}
	return false
}

func formatGroupedInt64(v int64) string {
	neg := v < 0
	if neg {
		v = -v
	}
	raw := fmt.Sprint(v)
	var b strings.Builder
	if neg {
		b.WriteByte('-')
	}
	for i := 0; i < len(raw); i++ {
		if i > 0 && (len(raw)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteByte(raw[i])
	}
	return b.String()
}

func formatPrintMoney(m map[string]any) string {
	cur, _ := m["currency"].(string)
	cur = strings.ToUpper(strings.TrimSpace(cur))
	var minor int64
	var ok bool
	switch a := m["amount"].(type) {
	case string:
		if parsed, err := fmt.Sscan(strings.TrimSpace(a), &minor); err == nil && parsed == 1 {
			ok = true
		}
	case json.Number:
		if v, err := a.Int64(); err == nil {
			minor, ok = v, true
		}
	case float64:
		minor, ok = int64(a), true
	case int64:
		minor, ok = a, true
	case int:
		minor, ok = int64(a), true
	}
	if !ok {
		return ""
	}
	sign := ""
	absMinor := minor
	if absMinor < 0 {
		sign = "-"
		absMinor = -absMinor
	}
	major := absMinor / 100
	cents := absMinor % 100
	formatted := fmt.Sprintf("%s%s.%02d", sign, formatGroupedInt64(major), cents)
	if cur != "" {
		return cur + " " + formatted
	}
	return formatted
}

func formatPrintChoice(f platform.FieldInfo, val string, say func(string) string) string {
	idx := slices.Index(f.Choices, val)
	if idx >= 0 && idx < len(f.ChoiceTitles) && strings.TrimSpace(f.ChoiceTitles[idx]) != "" {
		return say(f.ChoiceTitles[idx])
	}
	return say(val)
}

func formatPrintFieldValue(
	f platform.FieldInfo,
	val any,
	refs map[string]map[string]string,
	people map[string]string,
	say func(string) string,
) string {
	if val == nil {
		return ""
	}
	switch v := val.(type) {
	case ruleexpr.DecimalValue:
		return strings.TrimSpace(v.Value)
	case ruleexpr.NumberValue:
		return fmt.Sprint(v.Value)
	case json.Number:
		return v.String()
	case bool:
		if v {
			return say("Yes")
		}
		return say("No")
	case string:
		clean := strings.TrimSpace(v)
		if clean == "" {
			return ""
		}
		if f.Type == "reference" {
			if refMap := refs[f.Name]; refMap != nil && strings.TrimSpace(refMap[clean]) != "" {
				return strings.TrimSpace(refMap[clean])
			}
			return clean
		}
		if f.Type == "member" {
			if people != nil && strings.TrimSpace(people[clean]) != "" {
				return strings.TrimSpace(people[clean])
			}
			return clean
		}
		if f.Type == "choice" {
			return formatPrintChoice(f, clean, say)
		}
		if f.Type == "datetime" {
			if ts, err := time.Parse(time.RFC3339, clean); err == nil {
				return ts.UTC().Format("2006-01-02 15:04 UTC")
			}
		}
		return clean
	case []string:
		return strings.Join(v, ", ")
	case []any:
		parts := make([]string, 0, len(v))
		for _, item := range v {
			s := strings.TrimSpace(fmt.Sprint(item))
			if s != "" {
				parts = append(parts, s)
			}
		}
		return strings.Join(parts, ", ")
	case map[string]any:
		if f.Type == "money" {
			return formatPrintMoney(v)
		}
		if f.Type == "quantity" {
			amt, _ := v["amount"].(string)
			unit, _ := v["unit"].(string)
			amt, unit = strings.TrimSpace(amt), strings.TrimSpace(unit)
			if amt == "" {
				return ""
			}
			if unit != "" {
				return amt + " " + say(unit)
			}
			return amt
		}
		if kind, _ := v["kind"].(string); kind == "decimal" {
			if s, _ := v["value"].(string); s != "" {
				return s
			}
		}
		raw, _ := json.Marshal(v)
		return string(raw)
	default:
		return strings.TrimSpace(fmt.Sprint(v))
	}
}

func formatRawTableCell(
	f platform.FieldInfo,
	raw json.RawMessage,
	refs map[string]map[string]string,
	say func(string) string,
) string {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return ""
	}
	var decoded any
	dec := json.NewDecoder(bytes.NewReader(trimmed))
	dec.UseNumber()
	if dec.Decode(&decoded) != nil {
		return ""
	}
	return formatPrintFieldValue(f, decoded, refs, nil, say)
}

func sanitizePDFFileName(stem, fallbackID string) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(stem) {
		switch r {
		case '/', '\\', ':', '*', '?', '"', '<', '>', '|', '\n', '\r', '\t':
			b.WriteRune('-')
		default:
			b.WriteRune(r)
		}
	}
	clean := strings.Trim(b.String(), " .-")
	if clean == "" {
		clean = strings.TrimSpace(fallbackID)
	}
	if !strings.HasSuffix(strings.ToLower(clean), ".pdf") {
		clean += ".pdf"
	}
	return clean
}

func fieldWhenMatches(f platform.FieldInfo, values map[string]any, rules platform.RuleEngine) bool {
	if f.When == nil {
		return true
	}
	raw, exists := values[f.When.Field]
	if !exists || raw == nil {
		return false
	}
	var text string
	switch v := raw.(type) {
	case string:
		text = v
	case bool:
		if v {
			text = "true"
		} else {
			text = "false"
		}
	default:
		text = fmt.Sprint(v)
	}
	return f.When.Holds(text, rules)
}

func (t *Owner) BuildDocumentRenderSnapshot(
	m platform.Member,
	target string,
	titleOverride string,
	renderedBy string,
	say func(string) string,
	now time.Time,
) (protocol.DocumentRenderSnapshot, *platform.Error) {
	if say == nil {
		say = func(s string) string { return s }
	}
	typ, id, ok := strings.Cut(strings.TrimSpace(target), "/")
	if !ok || strings.TrimSpace(typ) == "" || strings.TrimSpace(id) == "" {
		return protocol.DocumentRenderSnapshot{}, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT}
	}
	base, refusal := t.readRecordBase(m, typ, id, now)
	if refusal != nil {
		return protocol.DocumentRenderSnapshot{}, refusal
	}
	info := base.entity.Info()
	refs, _ := t.referenceNames(m, typ, []any{base.view.Record}, now)
	people := t.people(base.view.Record)
	hdr := records.Header(base.row.Value)
	cfg := parsePrintConfig(info.View)

	restricted := map[string]bool{}
	for _, name := range base.view.Restricted {
		restricted[name] = true
	}
	var allowed map[string]bool
	if len(cfg.Fields) > 0 {
		allowed = make(map[string]bool, len(cfg.Fields))
		for _, name := range cfg.Fields {
			if trimmed := strings.TrimSpace(name); trimmed != "" {
				allowed[trimmed] = true
			}
		}
	}

	rules := t.caller(m, info.App).Rules()
	displayName := id
	if info.Display != "" && info.Display != "id" && !restricted[info.Display] {
		if df, found := info.Field(info.Display); found {
			if formatted := formatPrintFieldValue(df, base.view.Values[df.Name], refs, people, say); formatted != "" {
				displayName = formatted
			}
		}
	}

	statusLabel := ""
	if hdr.Archived {
		statusLabel = say("Archived")
	} else if info.Lifecycle != nil && info.Lifecycle.Field != "" && !restricted[info.Lifecycle.Field] {
		rawState, _ := base.view.Values[info.Lifecycle.Field].(string)
		if rawState != "" {
			statusLabel = say(rawState)
			for _, st := range info.Lifecycle.States {
				if st.Name == rawState && st.Title != "" {
					statusLabel = say(st.Title)
					break
				}
			}
		}
	}

	heading := displayName
	subtitle := ""
	if trimmedOverride := strings.TrimSpace(titleOverride); trimmedOverride != "" {
		heading = trimmedOverride
		if heading != displayName {
			subtitle = displayName
		}
	} else if trimmedTitle := strings.TrimSpace(cfg.Title); trimmedTitle != "" {
		heading = say(trimmedTitle)
		if heading != displayName {
			subtitle = displayName
		}
	}

	type sectionBucket struct {
		title  string
		fields []protocol.DocumentRenderField
	}
	var sectionOrder []string
	byGroup := map[string]*sectionBucket{}
	var asideFields []protocol.DocumentRenderField

	for _, f := range info.Fields {
		if f.Internal || f.Supplemental || f.Name == "id" {
			continue
		}
		if info.Lifecycle != nil && f.Name == info.Lifecycle.Field && allowed == nil {
			continue
		}
		if restricted[f.Name] {
			continue
		}
		if allowed != nil && !allowed[f.Name] {
			continue
		}
		if !fieldWhenMatches(f, base.view.Values, rules) {
			continue
		}
		formatted := formatPrintFieldValue(f, base.view.Values[f.Name], refs, people, say)
		if formatted == "" {
			continue
		}
		entry := protocol.DocumentRenderField{
			Label: say(cmp.Or(f.Title, f.Name)),
			Value: formatted,
		}
		if f.Aside {
			asideFields = append(asideFields, entry)
			continue
		}
		grp := cmp.Or(strings.TrimSpace(f.Group), "Details")
		bucket := byGroup[grp]
		if bucket == nil {
			bucket = &sectionBucket{title: say(grp)}
			byGroup[grp] = bucket
			sectionOrder = append(sectionOrder, grp)
		}
		bucket.fields = append(bucket.fields, entry)
	}

	sections := make([]protocol.DocumentRenderSection, 0, len(sectionOrder)+1)
	for _, grp := range sectionOrder {
		if b := byGroup[grp]; b != nil && len(b.fields) > 0 {
			sections = append(sections, protocol.DocumentRenderSection{Title: b.title, Fields: b.fields})
		}
	}
	if len(asideFields) > 0 {
		sections = append(sections, protocol.DocumentRenderSection{Title: say("Properties"), Fields: asideFields})
	}

	var tables []protocol.DocumentRenderTable
	for _, set := range info.Sets {
		if set.Direction != "inverse" {
			continue
		}
		t.Store.Lock()
		childEt := t.Store.Type(set.Object)
		t.Store.Unlock()
		if childEt == nil {
			continue
		}
		seenChild, hiddenChild := ViewOf(m, childEt)
		childInfo := seenChild.Info()
		hiddenChildNames := make(map[string]bool, len(hiddenChild))
		for _, hf := range hiddenChild {
			hiddenChildNames[hf.Name] = true
		}
		page, setErr := t.RecordSetPage(m, info, id, set.Name, now)
		if setErr != nil || len(page.Records) == 0 {
			continue
		}
		viaName := ""
		for _, cf := range childEt.Info().Fields {
			if cf.Ref == typ && cf.Inverse == set.From {
				viaName = cf.Name
				break
			}
		}
		withheldByRow := map[string]map[string]bool{}
		if page.Authorization != nil {
			for _, elem := range page.Authorization.Elements {
				if len(elem.Decision.Withheld) > 0 {
					wmap := make(map[string]bool, len(elem.Decision.Withheld))
					for _, wn := range elem.Decision.Withheld {
						wmap[wn] = true
					}
					withheldByRow[elem.Record] = wmap
				}
			}
		}
		decodedRows := make([]map[string]json.RawMessage, 0, len(page.Records))
		rowIDs := make([]string, 0, len(page.Records))
		for _, rawRow := range page.Records {
			var mrow map[string]json.RawMessage
			if json.Unmarshal(rawRow, &mrow) != nil {
				continue
			}
			var rid string
			_ = json.Unmarshal(mrow["id"], &rid)
			decodedRows = append(decodedRows, mrow)
			rowIDs = append(rowIDs, rid)
		}
		if len(decodedRows) == 0 {
			continue
		}
		childCaller := t.caller(m, childInfo.App)
		var cols []platform.FieldInfo
		for _, cf := range childInfo.Fields {
			if hiddenChildNames[cf.Name] || cf.Internal || cf.Supplemental || cf.Aside || cf.Name == viaName || cf.Name == "id" || cf.Type == "longtext" || cf.Type == "json" || cf.Type == "lines" {
				continue
			}
			anyVisible := false
			for i := range decodedRows {
				if withheldByRow[rowIDs[i]][cf.Name] {
					continue
				}
				dec := childCaller.Authorize(platform.AuthzRequest{Principal: m.ID, Tenant: t.TenantID, Kind: "read", Type: childInfo.Type, Record: rowIDs[i], Fields: []string{cf.Name}}, now)
				if !dec.Allow || len(dec.Withheld) > 0 {
					if withheldByRow[rowIDs[i]] == nil {
						withheldByRow[rowIDs[i]] = map[string]bool{}
					}
					withheldByRow[rowIDs[i]][cf.Name] = true
					continue
				}
				anyVisible = true
			}
			if anyVisible {
				cols = append(cols, cf)
			}
		}
		if len(cols) == 0 {
			continue
		}
		tableCols := make([]protocol.DocumentRenderColumn, len(cols))
		for i, cf := range cols {
			tableCols[i] = protocol.DocumentRenderColumn{
				Label:   say(cmp.Or(cf.Title, cf.Name)),
				Numeric: isNumericPrintField(cf),
			}
		}
		tableRows := make([][]string, 0, len(decodedRows))
		for i, mrow := range decodedRows {
			hidden := withheldByRow[rowIDs[i]]
			cells := make([]string, len(cols))
			for j, cf := range cols {
				if hidden[cf.Name] {
					cells[j] = ""
				} else {
					cells[j] = formatRawTableCell(cf, mrow[cf.Name], page.Refs, say)
				}
			}
			tableRows = append(tableRows, cells)
		}
		var totals []string
		hasTotals := false
		if len(page.Sums) > 0 || len(page.SumErrors) > 0 {
			totals = make([]string, len(cols))
			for j, cf := range cols {
				if sumErr := page.SumErrors[cf.Name]; sumErr != "" {
					totals[j] = say(sumErr)
					hasTotals = true
				} else if sumRaw, hasSum := page.Sums[cf.Name]; hasSum && len(sumRaw) > 0 {
					totals[j] = formatRawTableCell(cf, sumRaw, page.Refs, say)
					if totals[j] != "" {
						hasTotals = true
					}
				}
			}
		}
		tables = append(tables, protocol.DocumentRenderTable{
			Title:     say(cmp.Or(childInfo.Plural, childInfo.Title, set.Name)),
			Columns:   tableCols,
			Rows:      tableRows,
			Totals:    totals,
			HasTotals: hasTotals,
		})
	}

	footerText := ""
	if strings.TrimSpace(cfg.Footer) != "" {
		footerText = say(strings.TrimSpace(cfg.Footer))
	}
	fileStem := heading
	if subtitle != "" || !strings.Contains(heading, id) {
		fileStem = heading + "-" + id
	}

	return protocol.DocumentRenderSnapshot{
		Target:        typ + "/" + id,
		RecordID:      id,
		Revision:      hdr.Revision,
		FileName:      sanitizePDFFileName(fileStem, id),
		Heading:       heading,
		Subtitle:      subtitle,
		Status:        statusLabel,
		Sections:      sections,
		Tables:        tables,
		Footer:        footerText,
		RenderedBy:    strings.TrimSpace(renderedBy),
		RenderedAt:    now.UTC().Format("2006-01-02 15:04 UTC"),
		LabelRecordID: say("Record ID"),
		LabelRevision: say("Revision"),
		LabelBy:       say("Printed by"),
		LabelAt:       say("Printed at"),
		LabelTotals:   say("Totals"),
		LabelPage:     say("Page"),
	}, nil
}
