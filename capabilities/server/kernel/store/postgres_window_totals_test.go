package store

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"sync"
	"testing"
	"time"
)

func TestPostgresListTotalsFollowThePosition(t *testing.T) {
	url := os.Getenv("PLATFORM_BENCH_DATABASE")
	if url == "" {
		t.Skip("requires isolated PostgreSQL")
	}
	ctx := context.Background()
	j, err := OpenPostgres(ctx, url, benchmarkIdentity)
	if err != nil {
		t.Fatal(err)
	}
	defer j.Close()
	tenant := fmt.Sprintf("window-totals-%d", time.Now().UnixNano())
	if _, err := j.Entries(ctx, tenant, 0); err != nil {
		t.Fatal(err)
	}
	if err := j.InitializeState(ctx, tenant, 0, StateDelta{}); err != nil {
		t.Fatal(err)
	}
	live, archived := json.RawMessage(`{"value":{}}`), json.RawMessage(`{"value":{"archived":true}}`)
	j.Delta = func(raw []byte) (StateDelta, error) {
		id, err := benchmarkIdentity(raw)
		delta := StateDelta{Records: []StateRecord{{Type: "object", ID: "r" + id.Key, Image: live, HistoryBase: -1, History: []json.RawMessage{live}}}}
		if id.Key == "3" {
			delta.Records = append(delta.Records, StateRecord{Type: "object", ID: "r1", Image: archived, HistoryBase: -1, History: []json.RawMessage{live, archived}})
		}
		return delta, err
	}
	appendKey := func(key string) {
		t.Helper()
		if _, err := j.AppendAccepted(ctx, tenant, benchmarkEntry(tenant, "submission", key, "h"), key, "h"); err != nil {
			t.Fatal(err)
		}
	}
	total := func(view StateReadView, all bool) int {
		t.Helper()
		result, err := view.StateWindow(ctx, tenant, "object", StateWindow{Archived: all, Limit: 10})
		if err != nil {
			t.Fatal(err)
		}
		if len(result.IDs) != result.Total {
			t.Fatalf("window lists %d rows of a total %d", len(result.IDs), result.Total)
		}
		return result.Total
	}
	at := func(position int64, all bool) int {
		t.Helper()
		view, err := j.BeginStateRead(ctx, tenant, position)
		if err != nil {
			t.Fatal(err)
		}
		defer view.Close()
		return total(view, all)
	}
	appendKey("1")
	if first, again := at(1, false), at(1, false); first != 1 || again != 1 {
		t.Fatalf("totals at position 1: %d then %d, want 1", first, again)
	}
	older, err := j.BeginStateRead(ctx, tenant, 1)
	if err != nil {
		t.Fatal(err)
	}
	defer older.Close()
	appendKey("2")
	if got := at(2, false); got != 2 {
		t.Fatalf("total after a create is %d, want 2", got)
	}
	if got := total(older, false); got != 1 {
		t.Fatalf("a view still at position 1 counted %d, want 1", got)
	}
	if got := at(2, false); got != 2 {
		t.Fatalf("an older view's count replaced the newer total: %d", got)
	}
	appendKey("3")
	if visible, all := at(3, false), at(3, true); visible != 2 || all != 3 {
		t.Fatalf("after archiving r1: visible %d, all %d, want 2 and 3", visible, all)
	}
	appendKey("4")
	var wait sync.WaitGroup
	totals := make([]int, 8)
	for i := range totals {
		wait.Go(func() {
			view, err := j.BeginStateRead(ctx, tenant, 4)
			if err != nil {
				t.Error(err)
				return
			}
			defer view.Close()
			result, err := view.StateWindow(ctx, tenant, "object", StateWindow{Archived: i%2 == 1})
			if err != nil {
				t.Error(err)
			}
			totals[i] = result.Total
		})
	}
	wait.Wait()
	for i, got := range totals {
		if want := 3 + i%2; got != want {
			t.Fatalf("concurrent view %d at position 4 counted %d, want %d", i, got, want)
		}
	}
}
