package records

import (
	"context"
	"fmt"
	"os"
	persistence "platformserver/kernel/store"
	"testing"
	"time"
)

func BenchmarkPostgresRowsLen10k(b *testing.B) {
	url := os.Getenv("PLATFORM_BENCH_DATABASE")
	if url == "" {
		b.Skip("requires isolated PostgreSQL")
	}
	ctx := context.Background()
	journal, err := persistence.OpenPostgres(ctx, url, func([]byte) (persistence.Identity, error) { return persistence.Identity{}, nil })
	if err != nil {
		b.Fatal(err)
	}
	defer journal.Close()
	tenant := "count-" + fmt.Sprint(time.Now().UnixNano())
	if _, err = journal.Entries(ctx, tenant, 0); err != nil {
		b.Fatal(err)
	}
	var delta persistence.StateDelta
	for i := 0; i < 10000; i++ {
		id := fmt.Sprintf("R%05d", i)
		delta.Records = append(delta.Records, persistence.StateRecord{Type: "count.row", ID: id, Image: []byte(fmt.Sprintf("{\"value\":{\"id\":%q,\"archived\":%t}}", id, i%2 == 0))})
	}
	if err = journal.InitializeState(ctx, tenant, 0, delta); err != nil {
		b.Fatal(err)
	}
	store := NewStore()
	scope := store.Current()
	scope.Configure(journal, tenant, 0, func() int64 { return 0 })
	view, err := scope.Open(ctx)
	if err != nil {
		b.Fatal(err)
	}
	defer view.Close()
	base := SourceRows(scope.Source("count.row", nil))
	if n := base.Len(); n != 10000 {
		b.Fatal(n)
	}
	overlay := base
	overlay.Remove("R00000")
	overlay.Remove("missing")
	overlay.Set("R00001", &Row{})
	overlay.Set("new", &Row{})
	if n := overlay.Len(); n != 10000 {
		b.Fatal("overlay", n)
	}
	b.Run("plain", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if n := base.Len(); n != 10000 {
				b.Fatal(n)
			}
		}
	})
	b.Run("overlay", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if n := overlay.Len(); n != 10000 {
				b.Fatal(n)
			}
		}
	})
}
