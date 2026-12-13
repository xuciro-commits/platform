package records

import (
	"platformserver/platform"
	"reflect"
	"strconv"
	"testing"
)

func BenchmarkRecordsAggregate10k(b *testing.B) {
	type row struct {
		platform.Record
		Label  string
		Amount int64
	}
	rows := make([]reflect.Value, 10000)
	for i := range rows {
		item := &row{Label: strconv.Itoa(i % 50), Amount: int64(i)}
		item.ID = strconv.Itoa(10000 + i)
		rows[i] = reflect.ValueOf(item).Elem()
	}
	et := &Type{info: &platform.RecordTypeInfo{Fields: []platform.FieldInfo{{Name: "label", Type: "text", Index: []int{1}}, {Name: "amount", Type: "integer", Index: []int{2}}}}}
	s := NewStore()
	for _, tc := range []struct {
		name string
		q    AggregateQuery
	}{{"count", AggregateQuery{Groups: []string{"label"}}}, {"histogram", AggregateQuery{Histogram: &HistogramQuery{Field: "amount", Bins: 10}}}} {
		b.Run(tc.name, func(b *testing.B) {
			if tc.q.Histogram != nil {
				got, err := s.Aggregate(et, tc.q, rows, false)
				if err != nil || got.Histogram.Valid != len(rows) || len(got.Histogram.Buckets) != 10 {
					b.Fatal(got, err)
				}
				for _, bucket := range got.Histogram.Buckets {
					if bucket.Count != 1000 {
						b.Fatal(bucket)
					}
				}
			}
			b.ReportAllocs()
			for b.Loop() {
				if _, err := s.Aggregate(et, tc.q, rows, false); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func BenchmarkRecordsPage10k(b *testing.B) {
	type row struct {
		platform.Record
		Label string
	}
	rows := make([]reflect.Value, 10000)
	for i := range rows {
		r := &row{Label: strconv.Itoa((i*7919)%10000 + 10000)}
		r.ID = strconv.Itoa(i + 10000)
		rows[i] = reflect.ValueOf(r).Elem()
	}
	info := platform.RecordTypeInfo{Fields: []platform.FieldInfo{{Name: "label", Type: "text", Index: []int{1}}}}
	order, err := CompileOrder(info, []string{"label"})
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	for b.Loop() {
		p := order.Page(0, 25)
		for _, r := range rows {
			p.Add(r)
		}
		got, total := p.Result()
		if total != 10000 || len(got) != 25 {
			b.Fatal(total, len(got))
		}
		for i, r := range got {
			if r.Field(1).String() != strconv.Itoa(10000+i) {
				b.Fatal(i, r)
			}
		}
	}
}
