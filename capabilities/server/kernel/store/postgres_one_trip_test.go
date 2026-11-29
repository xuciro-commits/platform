package store

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"testing"
	"time"
)

func TestPostgresAppendInOneTripFallsBackOnStaleTips(t *testing.T) {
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
	tenant := fmt.Sprintf("one-trip-%d", time.Now().UnixNano())
	if _, err := j.Entries(ctx, tenant, 0); err != nil {
		t.Fatal(err)
	}
	if err := j.InitializeState(ctx, tenant, 0, StateDelta{}); err != nil {
		t.Fatal(err)
	}
	image := func(k int) json.RawMessage { return json.RawMessage(`{"v":` + strconv.Itoa(k) + `}`) }
	j.Delta = func(raw []byte) (StateDelta, error) {
		id, err := benchmarkIdentity(raw)
		k, _ := strconv.Atoi(id.Key)
		record := StateRecord{Type: "object", ID: "fixed", Image: image(k), HistoryBase: -1}
		for i := 1; i <= k; i++ {
			record.History = append(record.History, image(i))
		}
		return StateDelta{Records: []StateRecord{record}}, err
	}
	appendKey := func(k int) {
		t.Helper()
		key := strconv.Itoa(k)
		write, err := j.AppendAccepted(ctx, tenant, benchmarkEntry(tenant, "submission", key, "h"), key, "h")
		if err != nil {
			t.Fatal(err)
		}
		var stored string
		var count int
		var current []byte
		if err := j.pool.QueryRow(ctx, `select j.body::text, r.history_count, r.image from journal j, runtime_records r
			where j.tenant=$1 and j.seq=$2 and r.tenant=$1 and r.type='object' and r.id='fixed'`, tenant, k).Scan(&stored, &count, &current); err != nil {
			t.Fatal(err)
		}
		if stored != string(write.Body) || count != k || string(current) != string(image(k)) {
			t.Fatalf("append %d: body %q stored %q, history %d, image %s", k, write.Body, stored, count, current)
		}
	}
	appendKey(1)
	appendKey(2)
	appendKey(3)
	if got := j.committedInOneTrip.Load(); got != 2 {
		t.Fatalf("updates of a row this journal wrote committed in one trip %d times, want 2", got)
	}
	if _, err := j.pool.Exec(ctx, `update runtime_records set image=$2 where tenant=$1 and type='object' and id='fixed'`, tenant, []byte(image(0))); err != nil {
		t.Fatal(err)
	}
	appendKey(4)
	if got := j.committedInOneTrip.Load(); got != 2 {
		t.Fatalf("a stale prior row committed in one trip")
	}
	appendKey(5)
	if got := j.committedInOneTrip.Load(); got != 3 {
		t.Fatalf("one trip did not resume after the fallback wrote fresh tips: %d", got)
	}
}
