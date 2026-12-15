package records

import (
	"bytes"
	"encoding/json"
	"fmt"
	"platformserver/kernel/protocol"
	"platformserver/platform"
	"reflect"
	"slices"
	"time"
)

type Row struct {
	Value         reflect.Value
	HistoryParent *Row
	HistoryHead   string
	Format        string
	History       []RecordChange
	LoadHistory   func(int) []RecordChange
	HistoryCount  int
	original      json.RawMessage
	sqlOriginal   json.RawMessage
	Projection    *Projection
	Extraction    *Extraction
}

type Extraction struct {
	Migration string `json:"migration"`
	Source    string `json:"source"`
	Step      int    `json:"step"`
}

type Projection struct {
	Format string          `json:"format,omitempty"`
	From   string          `json:"from"`
	Shape  string          `json:"shape"`
	Value  json.RawMessage `json:"value"`
	Prior  []Projection    `json:"prior,omitempty"`
}

func CloneProjection(p *Projection) *Projection {
	if p == nil {
		return nil
	}
	copy := &Projection{Format: p.Format, From: p.From, Shape: p.Shape, Value: slices.Clone(p.Value)}
	for _, prior := range p.Prior {
		copy.Prior = append(copy.Prior, *CloneProjection(&prior))
	}
	return copy
}

func ProjectionFor(p *Projection, release string) *Projection {
	if p == nil {
		return nil
	}
	if p.From == release {
		return p
	}
	for i := range p.Prior {
		if p.Prior[i].From == release {
			return &p.Prior[i]
		}
	}
	return nil
}

func RefreshProjection(p *Projection, value any) error {
	if p == nil {
		return nil
	}
	var header map[string]json.RawMessage
	if json.Unmarshal(rowJSON(value), &header) != nil {
		return fmt.Errorf("versioned record header is invalid")
	}
	refresh := func(image *Projection) error {
		var fields map[string]json.RawMessage
		if json.Unmarshal(image.Value, &fields) != nil {
			return fmt.Errorf("versioned source image is invalid")
		}
		for _, name := range []string{"id", "revision", "created", "changed", "archived", "versionPins"} {
			if value, present := header[name]; present {
				fields[name] = value
			} else {
				delete(fields, name)
			}
		}
		raw, err := json.Marshal(fields)
		image.Value = raw
		return err
	}
	if err := refresh(p); err != nil {
		return err
	}
	for i := range p.Prior {
		if err := refresh(&p.Prior[i]); err != nil {
			return err
		}
	}
	return nil
}

func DecodeImage(info platform.RecordTypeInfo, value json.RawMessage, projection *Projection, release string) (json.RawMessage, error) {
	if projection == nil {
		return value, nil
	}
	shape, err := protocol.CanonicalDigest(info.Fields)
	if err != nil {
		return nil, err
	}
	var actual platform.Record
	if json.Unmarshal(value, &actual) != nil {
		return nil, fmt.Errorf("versioned record identity is invalid")
	}
	seen := map[string]bool{}
	images := append([]Projection{*projection}, projection.Prior...)
	for i, image := range images {
		if image.From == "" || image.Shape == "" || len(image.Value) == 0 || seen[image.From] || i > 0 && len(image.Prior) != 0 {
			return nil, fmt.Errorf("incomplete or duplicate versioned record projection")
		}
		seen[image.From] = true
		var view platform.Record
		if json.Unmarshal(image.Value, &view) != nil || !reflect.DeepEqual(actual, view) {
			return nil, fmt.Errorf("versioned record projection identity differs")
		}
	}
	if selected := ProjectionFor(projection, release); selected != nil && shape == selected.Shape {
		return selected.Value, nil
	}
	return value, nil
}

func (r *Row) Image() (json.RawMessage, error) {
	if len(r.original) > 0 {
		return slices.Clone(r.original), nil
	}
	decoded, err := json.Marshal(r.Value.Interface())
	if err == nil && len(r.sqlOriginal) > 0 && differentImage(r.sqlOriginal, decoded) {
		return slices.Clone(r.sqlOriginal), nil
	}
	return decoded, err
}

func (r *Row) RetainOriginal(raw json.RawMessage) {
	decoded, err := json.Marshal(r.Value.Interface())
	if err == nil && differentImage(raw, decoded) {
		r.original = slices.Clone(raw)
	}
}

func differentImage(raw, decoded json.RawMessage) bool {
	if bytes.Equal(raw, decoded) {
		return false
	}
	before, beforeErr := protocol.CanonicalDigest(raw)
	after, afterErr := protocol.CanonicalDigest(decoded)
	return beforeErr == nil && afterErr == nil && before != after
}

type RecordChange struct {
	Change string        `json:"change"`
	Schema string        `json:"schema"`
	By     string        `json:"by"`
	At     time.Time     `json:"at"`
	Fields []FieldChange `json:"fields"`
}

type FieldChange struct {
	Field  string          `json:"field"`
	Before json.RawMessage `json:"before,omitempty"`
	After  json.RawMessage `json:"after,omitempty"`
}

type Image struct {
	Type        string          `json:"type"`
	Format      string          `json:"format,omitempty"`
	HistoryRef  *HistoryRef     `json:"historyRef,omitempty"`
	Predecessor string          `json:"predecessor,omitempty"`
	ID          string          `json:"id"`
	Value       json.RawMessage `json:"value"`
	History     []RecordChange  `json:"history"`
	Projection  *Projection     `json:"projection,omitempty"`
	Extraction  *Extraction     `json:"extraction,omitempty"`
}

func CopyHistory(history []RecordChange) []RecordChange {
	out := slices.Clone(history)
	for i := range out {
		out[i].Fields = slices.Clone(history[i].Fields)
		for j := range out[i].Fields {
			out[i].Fields[j].Before = slices.Clone(history[i].Fields[j].Before)
			out[i].Fields[j].After = slices.Clone(history[i].Fields[j].After)
		}
	}
	return out
}

func Header(v reflect.Value) *platform.Record {
	return v.Field(0).Addr().Interface().(*platform.Record)
}

func FullImage(typ, id string, r *Row) (Image, error) {
	value, err := r.Image()
	return Image{Type: typ, ID: id, Value: value, History: CopyHistory(r.RecordHistory()), Projection: CloneProjection(r.Projection), Extraction: r.Extraction}, err
}

func (r *Row) RecordHistory() []RecordChange { return r.HistoryAfter(0) }

func (r *Row) HistoryLength() int {
	if r.LoadHistory != nil || r.HistoryParent != nil || r.HistoryCount > 0 {
		return r.HistoryCount
	}
	return len(r.History)
}

func (r *Row) HistoryAfter(start int) []RecordChange {
	if start >= r.HistoryLength() {
		return nil
	}
	if start < 0 {
		start = 0
	}
	if r.LoadHistory != nil {
		return r.LoadHistory(start)
	}
	if r.HistoryParent == nil {
		return r.History[start:]
	}
	base := r.HistoryParent.HistoryLength()
	if start >= base {
		return r.History[start-base:]
	}
	out := make([]RecordChange, 0, r.HistoryLength()-start)
	var suffixes [][]RecordChange
	for r.HistoryParent != nil && start < r.HistoryParent.HistoryLength() {
		suffixes = append(suffixes, r.History)
		r = r.HistoryParent
	}
	if r.LoadHistory != nil {
		out = append(out, r.LoadHistory(start)...)
	} else if r.HistoryParent != nil {
		out = append(out, r.History[start-r.HistoryParent.HistoryLength():]...)
	} else {
		out = append(out, r.History[start:]...)
	}
	for i := len(suffixes) - 1; i >= 0; i-- {
		out = append(out, suffixes[i]...)
	}
	return out
}

type HistoryRef struct {
	Version int    `json:"version"`
	Base    int    `json:"base"`
	Prior   string `json:"prior"`
	Head    string `json:"head"`
}

func (r *Row) HistoryDigest() (string, error) {
	if r == nil {
		return platform.EmptyRecordHistory, nil
	}
	if r.HistoryHead != "" {
		return r.HistoryHead, nil
	}
	head := platform.EmptyRecordHistory
	for i, h := range r.RecordHistory() {
		var err error
		head, err = platform.AppendRecordHistory(head, i, rowJSON(h))
		if err != nil {
			return "", err
		}
	}
	return head, nil
}

func AppendRowHistory(r, prior *Row, changes []RecordChange) error {
	head, err := prior.HistoryDigest()
	if err != nil {
		return err
	}
	base := 0
	if prior != nil {
		base = prior.HistoryLength()
	}
	for i, h := range changes {
		head, err = platform.AppendRecordHistory(head, base+i, rowJSON(h))
		if err != nil {
			return err
		}
	}
	r.HistoryHead = head
	r.History = CopyHistory(changes)
	if prior != nil {
		prefix := *prior
		prefix.Value = reflect.Value{}
		prefix.original, prefix.sqlOriginal = nil, nil
		prefix.Projection = nil
		prefix.Extraction = nil
		r.HistoryParent = &prefix
	}
	r.HistoryCount = base + len(changes)
	return nil
}

func ChangeImage(typ, id string, r, prior *Row) (Image, error) {
	value, err := r.Image()
	if err != nil {
		return Image{}, err
	}
	base := 0
	if prior != nil {
		base = prior.HistoryLength()
	}
	changes := r.HistoryAfter(base)
	before, err := prior.HistoryDigest()
	if err != nil {
		return Image{}, err
	}
	head, err := r.HistoryDigest()
	if err != nil {
		return Image{}, err
	}
	out := Image{Type: typ, ID: id, Value: value, Format: r.Format, History: CopyHistory(changes), Projection: CloneProjection(r.Projection), Extraction: r.Extraction,
		HistoryRef: &HistoryRef{Version: 1, Base: base, Prior: before, Head: head}}
	return out, nil
}

func Predecessor(typ, id string, r *Row) (string, error) {
	if r == nil {
		return "", nil
	}
	value, err := r.Image()
	if err != nil {
		return "", err
	}
	head, err := r.HistoryDigest()
	if err != nil {
		return "", err
	}
	return protocol.CanonicalDigest(struct {
		Version    int         `json:"version"`
		Type       string      `json:"type"`
		ID         string      `json:"id"`
		Value      any         `json:"value"`
		Format     string      `json:"format,omitempty"`
		Count      int         `json:"count"`
		Head       string      `json:"head"`
		Projection *Projection `json:"projection,omitempty"`
		Extraction *Extraction `json:"extraction,omitempty"`
	}{1, typ, id, value, r.Format, r.HistoryLength(), head, r.Projection, r.Extraction})
}

func ValidateHistoryRef(image Image) error {
	ref := image.HistoryRef
	if ref == nil || ref.Version != 1 || ref.Base < 0 || len(image.History) == 0 {
		return fmt.Errorf("record history reference is incomplete")
	}
	head := ref.Prior
	for i, h := range image.History {
		var err error
		head, err = platform.AppendRecordHistory(head, ref.Base+i, rowJSON(h))
		if err != nil {
			return err
		}
	}
	if head != ref.Head {
		return fmt.Errorf("record history chain differs")
	}
	return nil
}

func CheckHistoryPredecessor(image Image, prior *Row) error {
	if err := ValidateHistoryRef(image); err != nil {
		return err
	}
	head, err := prior.HistoryDigest()
	if err != nil {
		return err
	}
	count := 0
	if prior != nil {
		count = prior.HistoryLength()
	}
	if image.HistoryRef.Base != count || image.HistoryRef.Prior != head {
		return fmt.Errorf("record history predecessor differs")
	}
	return nil
}

func ImageAlreadyApplied(prior *Row, image Image) bool {
	if image.HistoryRef != nil {
		head, err := prior.HistoryDigest()
		return err == nil && prior.HistoryLength() == image.HistoryRef.Base+len(image.History) && head == image.HistoryRef.Head
	}
	a, err := protocol.CanonicalDigest(prior.RecordHistory())
	b, err2 := protocol.CanonicalDigest(image.History)
	return err == nil && err2 == nil && a == b
}

func DecodeFormattedImage(info platform.RecordTypeInfo, value json.RawMessage, projection *Projection, release, format string) (json.RawMessage, error) {
	decoded, err := DecodeImage(info, value, projection, release)
	if err != nil {
		return nil, err
	}
	if selected := ProjectionFor(projection, release); selected != nil {
		shape, err := protocol.CanonicalDigest(info.Fields)
		if err != nil {
			return nil, err
		}
		if shape == selected.Shape {
			format = selected.Format
		}
	}
	return DecodeRecordImage(info, format, decoded)
}

func PruneImage(info platform.RecordTypeInfo, raw json.RawMessage) (json.RawMessage, error) {
	var object map[string]json.RawMessage
	if err := json.Unmarshal(raw, &object); err != nil {
		return nil, err
	}
	kept := map[string]bool{"id": true, "revision": true, "created": true, "changed": true, "archived": true, "versionPins": true}
	fieldsByName := make(map[string]platform.FieldInfo, len(info.Fields))
	for _, field := range info.Fields {
		kept[field.Name] = true
		fieldsByName[field.Name] = field
	}
	for name, val := range object {
		if !kept[name] {
			delete(object, name)
			continue
		}
		if info.Go != nil {
			if f, ok := fieldsByName[name]; ok && len(f.Index) > 0 {
				probe := reflect.New(info.Go.FieldByIndex(f.Index).Type)
				if json.Unmarshal(val, probe.Interface()) != nil {
					delete(object, name)
				}
			}
		}
	}
	return json.Marshal(object)
}

func (r *Row) ImageAt(change string) (json.RawMessage, bool) {
	raw, err := r.Image()
	if err != nil {
		return nil, false
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &fields) != nil {
		return nil, false
	}
	history := r.RecordHistory()
	found := false
	for i := len(history) - 1; i >= 0; i-- {
		item := history[i]
		if item.Change == change {
			found = true
			break
		}
		for _, field := range item.Fields {
			if len(field.Before) == 0 {
				delete(fields, field.Field)
			} else {
				fields[field.Field] = field.Before
			}
		}
	}
	if !found {
		return nil, false
	}
	raw, err = json.Marshal(fields)
	return raw, err == nil
}

func rowJSON(value any) json.RawMessage { raw, _ := json.Marshal(value); return raw }
