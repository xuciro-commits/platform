package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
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
		k, _ := strconv.Atoi(strings.TrimSuffix(id.Key, "x"))
		record := StateRecord{Type: "object", ID: "fixed", Image: image(k), HistoryBase: -1}
		for i := 1; i <= k; i++ {
			record.History = append(record.History, image(i))
		}
		delta := StateDelta{Records: []StateRecord{record}}
		if strings.HasSuffix(id.Key, "x") {
			delta.Changes = []StateChange{{App: "app", ID: "c-" + id.Key, Key: id.Key, Index: 1 << 40, Image: []byte("{}")}}
		}
		return delta, err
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
	_, err = j.AppendAccepted(ctx, tenant, benchmarkEntry(tenant, "submission", "6x", "h"), "6x", "h")
	if err == nil || errors.Is(err, ErrCommitUnknown) {
		t.Fatalf("an argument pgx cannot encode must refuse the append as not committed, got %v", err)
	}
	var latest int64
	if err := j.pool.QueryRow(ctx, `select seq from runtime_tenants where tenant=$1`, tenant).Scan(&latest); err != nil || latest != 5 {
		t.Fatalf("a refused append moved the tenant to %d (%v)", latest, err)
	}
	appendKey(6)

	// Verify ValueUpdates also commit in one round trip and fall back cleanly when runtime_values changes out of band.
	valTenant := tenant + "-values"
	if _, err := j.Entries(ctx, valTenant, 0); err != nil {
		t.Fatal(err)
	}
	if err := j.InitializeState(ctx, valTenant, 0, StateDelta{
		Values: []StateValue{{Owner: "app-state", Key: "platform", Image: json.RawMessage(`{"n":0}`)}},
	}); err != nil {
		t.Fatal(err)
	}
	j.Delta = func(raw []byte) (StateDelta, error) {
		id, err := benchmarkIdentity(raw)
		add, _ := strconv.Atoi(id.Key)
		return StateDelta{
			ValueUpdates: []StateValueUpdate{{
				Owner: "app-state",
				Key:   "platform",
				Apply: func(prior json.RawMessage) (json.RawMessage, error) {
					var s struct {
						N int `json:"n"`
					}
					if uErr := json.Unmarshal(prior, &s); uErr != nil {
						return nil, uErr
					}
					s.N += add
					return json.Marshal(s)
				},
			}},
		}, err
	}
	baseOneTrip := j.committedInOneTrip.Load()
	appendVal := func(seq int, key string, wantN int) {
		t.Helper()
		if _, err := j.AppendAccepted(ctx, valTenant, benchmarkEntry(valTenant, "submission", key, "h"), key, "h"); err != nil {
			t.Fatal(err)
		}
		var raw []byte
		if err := j.pool.QueryRow(ctx, `select image from runtime_values where tenant=$1 and owner='app-state' and key='platform'`, valTenant).Scan(&raw); err != nil {
			t.Fatal(err)
		}
		if string(raw) != fmt.Sprintf(`{"n":%d}`, wantN) {
			t.Fatalf("value seq %d: got %s, want {\"n\":%d}", seq, raw, wantN)
		}
	}
	appendVal(1, "1", 1)
	appendVal(2, "2", 3)
	appendVal(3, "3", 6)
	if got := j.committedInOneTrip.Load() - baseOneTrip; got != 2 {
		t.Fatalf("value updates committed in one trip %d times, want 2", got)
	}
	if _, err := j.pool.Exec(ctx, `update runtime_values set image=$2 where tenant=$1 and owner='app-state' and key='platform'`, valTenant, []byte(`{"n":100}`)); err != nil {
		t.Fatal(err)
	}
	appendVal(4, "4", 104)
	if got := j.committedInOneTrip.Load() - baseOneTrip; got != 2 {
		t.Fatalf("a stale prior value committed in one trip")
	}
	appendVal(5, "5", 109)
	if got := j.committedInOneTrip.Load() - baseOneTrip; got != 3 {
		t.Fatalf("value update one-trip did not resume after fallback refreshed tips: %d", got)
	}
}

func TestTipsStayWithinTheirBounds(t *testing.T) {
	j := &Postgres{}
	wide := map[[2]string]StateCurrent{}
	for i := range tenantTipsLimit + 1 {
		wide[[2]string{"object", strconv.Itoa(i)}] = StateCurrent{Position: 1}
	}
	j.rememberTips("wide", 1, StateDelta{}, wide)
	if j.tips["wide"] != nil {
		t.Fatalf("a commit wider than the tips limit was cached")
	}
	for i := range tipsTenantLimit + 1 {
		j.rememberTips("t"+strconv.Itoa(i), 1, StateDelta{}, map[[2]string]StateCurrent{{"object", "a"}: {Position: 1}})
	}
	if len(j.tips) != tipsTenantLimit || j.tips["t"+strconv.Itoa(tipsTenantLimit)] == nil {
		t.Fatalf("tips hold %d tenants, want %d including the newest", len(j.tips), tipsTenantLimit)
	}
}
