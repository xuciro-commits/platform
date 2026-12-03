package store

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"testing"
	"time"

	"platformserver/kernel/protocol"
)

func TestPostgresSnapshotTailChecksCompleteState(t *testing.T) {
	url := os.Getenv("PLATFORM_BENCH_DATABASE")
	if url == "" {
		t.Skip("requires isolated PostgreSQL")
	}
	ctx := t.Context()
	j, err := OpenPostgres(ctx, url, benchmarkIdentity)
	if err != nil {
		t.Fatal(err)
	}
	defer j.Close()
	tenant := fmt.Sprintf("snapshot-tail-%d", time.Now().UnixNano())
	if _, err = j.Entries(ctx, tenant, 0); err != nil {
		t.Fatal(err)
	}
	if err = j.InitializeState(ctx, tenant, 0, StateDelta{}); err != nil {
		t.Fatal(err)
	}
	raw := func(s string) json.RawMessage { return json.RawMessage(s) }
	old := raw(`{"value":{"id":"r","revision":1,"note":"old"}}`)
	next := raw(`{"value":{"id":"r","revision":2,"note":"new"}}`)
	replaceOld := raw(`{"id":"p","revision":1,"note":"old"}`)
	replaceImage := raw(`{"value":{"id":"p","revision":1,"note":"old"}}`)
	digest, err := protocol.CanonicalDigest(replaceOld)
	if err != nil {
		t.Fatal(err)
	}
	initial := StateDelta{Records: []StateRecord{{Type: "object", ID: "r", Image: old, HistoryBase: -1, History: []json.RawMessage{old}}, {Type: "object", ID: "p", Image: replaceImage, HistoryBase: -1}, {Type: "object", ID: "unchanged", Image: raw(`{}`), HistoryBase: -1}}, Unique: []StateUnique{{Type: "object", ID: "r", Keys: map[string]string{"u": "old"}}, {Type: "object", ID: "p", Keys: map[string]string{"u": "keep"}}}, Values: []StateValue{{Owner: "app-state", Key: "counter", Image: raw(`1`)}, {Owner: "answer", Key: "keep", Image: raw(`{"a":1}`)}}, Changes: []StateChange{{App: "app", ID: "first", Key: "k1", Index: 1, Image: []byte(`{}`)}}}
	// Use incompressible historical answers to exercise TOAST and the temporary-buffer boundary.
	for i := 0; i < 128; i++ {
		b := make([]byte, 128*1024)
		if _, err = rand.Read(b); err != nil {
			t.Fatal(err)
		}
		initial.Values = append(initial.Values, StateValue{Owner: "answer", Key: fmt.Sprintf("large-%03d", i), Image: raw(`"` + hex.EncodeToString(b) + `"`)})
	}
	increment := func(want, after string) StateValueUpdate {
		return StateValueUpdate{Owner: "app-state", Key: "counter", Apply: func(prior json.RawMessage) (json.RawMessage, error) {
			if string(prior) != want {
				return nil, fmt.Errorf("counter prior %s, want %s", prior, want)
			}
			return raw(after), nil
		}}
	}
	tail1 := StateDelta{Records: []StateRecord{{Type: "object", ID: "r", Image: next, HistoryBase: 1, History: []json.RawMessage{next}}}, Replacements: []StateReplacement{{Type: "object", ID: "p", Before: digest, Value: raw(`{"id":"p","revision":1,"note":"replaced"}`)}}, Unique: []StateUnique{{Type: "object", ID: "r", Keys: map[string]string{"u": "new"}}}, Values: []StateValue{{Owner: "answer", Key: "new", Image: raw(`{"a":2}`)}}, ValueUpdates: []StateValueUpdate{increment("1", "2")}, Changes: []StateChange{{App: "app", ID: "second", Key: "k2", Index: 2, Image: []byte(`{"ok":true}`)}}}
	tail2 := StateDelta{Unique: []StateUnique{{Type: "object", ID: "r", Keys: map[string]string{}}}, ValueUpdates: []StateValueUpdate{increment("2", "3")}, Changes: []StateChange{{App: "app", ID: "third", Key: "k3", Index: 3, Image: []byte(`{}`)}}}
	deltas := map[string]StateDelta{"1": initial, "2": tail1, "3": tail2}
	j.Delta = func(body []byte) (StateDelta, error) { id, e := benchmarkIdentity(body); return deltas[id.Key], e }
	appendKey := func(key string) {
		t.Helper()
		if _, err := j.AppendAccepted(ctx, tenant, benchmarkEntry(tenant, "submission", key, "h"), key, "h"); err != nil {
			t.Fatal(err)
		}
	}
	appendKey("1")
	checkpoint, err := stateCheckpoint(ctx, j.pool, tenant, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err = j.SaveStateSnapshot(ctx, tenant, 1, "test", []byte(`{}`), checkpoint); err != nil {
		t.Fatal(err)
	}
	verify := func(position int64, d []StateDelta) error { return j.VerifyStateSnapshot(ctx, tenant, 1, position, d) }
	if err = verify(1, nil); err != nil {
		t.Fatalf("empty tail: %v", err)
	}
	appendKey("2")
	appendKey("3")
	tail := []StateDelta{tail1, tail2}
	start := time.Now()
	if err = verify(3, tail); err != nil {
		t.Fatal(err)
	}
	t.Logf("verify 32 MiB answers and 2 tail entries: %s", time.Since(start))
	for _, tc := range []struct{ name, change, undo string }{
		{"untouched bytes", `update runtime_values set image=convert_to('{"a":9}','UTF8') where tenant=$1 and owner='answer' and key='keep'`, `update runtime_values set image=convert_to('{"a":1}','UTF8') where tenant=$1 and owner='answer' and key='keep'`},
		{"untouched query", `update runtime_values set query='{"a":9}' where tenant=$1 and owner='answer' and key='keep'`, `update runtime_values set query='{"a":1}' where tenant=$1 and owner='answer' and key='keep'`},
		{"changed value", `update runtime_values set image=convert_to('4','UTF8') where tenant=$1 and owner='app-state' and key='counter'`, `update runtime_values set image=convert_to('3','UTF8') where tenant=$1 and owner='app-state' and key='counter'`},
		{"extra value", `insert into runtime_values(tenant,owner,key,image,query) values($1,'answer','extra',convert_to('{}','UTF8'),'{}')`, `delete from runtime_values where tenant=$1 and owner='answer' and key='extra'`},
		{"same-count substituted key", `update runtime_values set key='substituted' where tenant=$1 and owner='answer' and key='keep'`, `update runtime_values set key='keep' where tenant=$1 and owner='answer' and key='substituted'`},
		{"missing value", `delete from runtime_values where tenant=$1 and owner='answer' and key='keep'`, `insert into runtime_values(tenant,owner,key,image,query,seq) select tenant,owner,key,image,query,seq from runtime_snapshot_values where tenant=$1 and snapshot_seq=1 and owner='answer' and key='keep'`},
		{"unchanged record", `update runtime_records set query='{"bad":true}' where tenant=$1 and type='object' and id='unchanged'`, `update runtime_records set query='{}' where tenant=$1 and type='object' and id='unchanged'`},
		{"removed unique rule", `insert into runtime_unique(tenant,type,id,rule,key,key_hash,seq) select tenant,type,id,rule,key,key_hash,seq from runtime_snapshot_unique where tenant=$1 and snapshot_seq=1 and type='object' and id='r'`, `delete from runtime_unique where tenant=$1 and type='object' and id='r'`},
		{"tail receipt", `update runtime_changes set image=convert_to('{"bad":true}','UTF8') where tenant=$1 and app='app' and id='third'`, `update runtime_changes set image=convert_to('{}','UTF8') where tenant=$1 and app='app' and id='third'`},
		{"deleted snapshot receipt", `delete from runtime_changes where tenant=$1 and app='app' and id='first'`, `insert into runtime_changes(tenant,app,id,key,num,image) values($1,'app','first','k1',1,convert_to('{}','UTF8'))`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := j.pool.Exec(ctx, tc.change, tenant); err != nil {
				t.Fatal(err)
			}
			defer func() {
				if _, err := j.pool.Exec(ctx, tc.undo, tenant); err != nil {
					t.Fatal(err)
				}
			}()
			if err := verify(3, tail); err == nil {
				t.Fatal("corruption accepted")
			}
		})
	}
	if err = verify(3, tail); err != nil {
		t.Fatalf("restored fixture: %v", err)
	}
}
