#!/usr/bin/env bash
set -euo pipefail

cd "$(dirname "${BASH_SOURCE[0]}")/../.."

binary="${PLATFORM_LOAD_BINARY:-$PWD/.build/host/platform-server}"
if [[ ! -x "$binary" ]]; then
  mkdir -p .build/host
  (cd capabilities/server && go build -trimpath -o ../../.build/host/platform-server ./cmd/platform-server)
fi

pg_image="${PLATFORM_PG_IMAGE:-platform-postgres:18-vector}"
free_port() {
  python3 -c 'import socket; s = socket.socket(); s.bind(("127.0.0.1", 0)); print(s.getsockname()[1]); s.close()'
}
src_port="${PLATFORM_PITR_SRC_PORT:-$(free_port)}"
dst_port="${PLATFORM_PITR_DST_PORT:-$(free_port)}"
api_port="${PLATFORM_PITR_API_PORT:-$(free_port)}"
pg_user="platform"
pg_password="pitr-drill-secret-$$"
db_name="platform_pitr"
tenant="pitr$(date +%s)"
src_container="platform-pitr-src-$$"
dst_container="platform-pitr-dst-$$"
src_vol="${src_container}_pgdata"
dst_vol="${dst_container}_pgdata"
work="$(mktemp -d)"
out_file="${PLATFORM_PITR_OUTPUT:-$PWD/.build/pitr/latest.json}"
server_pid=""

cleanup() {
  if [[ -n "$server_pid" ]]; then
    kill "$server_pid" 2>/dev/null || true
    wait "$server_pid" 2>/dev/null || true
  fi
  docker rm -f "$src_container" "$dst_container" >/dev/null 2>&1 || true
  docker volume rm -f "$src_vol" "$dst_vol" >/dev/null 2>&1 || true
  chmod -R u+rwx "$work" 2>/dev/null || true
  rm -rf "$work"
}
trap cleanup EXIT

mkdir -p "$(dirname "$out_file")" "$work/backup"

python3 - "$tenant" >"$work/tenants.json" <<'PY2'
import json, sys
print(json.dumps([{
    "id": sys.argv[1],
    "settings": {"language": "en", "timezone": "UTC", "currency": "USD"},
    "seats": [{
        "id": "pitradmin",
        "subjects": ["pitradmin"],
        "roles": {"platform": "admin", "build": "builder"},
        "grants": [{"app": "platform", "role": "admin"}, {"app": "build", "role": "builder"}, {"app": "build", "role": "user"}],
    }],
}]))
PY2

docker volume create "$src_vol" >/dev/null
docker run -d \
  --name "$src_container" \
  -p "127.0.0.1:${src_port}:5432" \
  -v "${src_vol}:/var/lib/postgresql" \
  -e POSTGRES_USER="$pg_user" \
  -e POSTGRES_PASSWORD="$pg_password" \
  -e POSTGRES_DB="$db_name" \
  "$pg_image" \
  postgres \
    -c wal_level=replica \
    -c max_wal_senders=8 \
    -c archive_mode=on \
    -c archive_timeout=60 \
    -c "archive_command=mkdir -p /var/lib/postgresql/wal-archive && test ! -f /var/lib/postgresql/wal-archive/%f && cp %p /var/lib/postgresql/wal-archive/%f" >/dev/null

for _ in $(seq 1 150); do
  if docker exec "$src_container" pg_isready -U "$pg_user" -d "$db_name" >/dev/null 2>&1; then
    break
  fi
  sleep 0.1
done

src_url="postgres://${pg_user}:${pg_password}@127.0.0.1:${src_port}/${db_name}"
dst_url="postgres://${pg_user}:${pg_password}@127.0.0.1:${dst_port}/${db_name}"
replay_url="postgres://${pg_user}:${pg_password}@127.0.0.1:${dst_port}/${db_name}_replay"

last_host_ms=0
start_host() {
  local db_url="$1"
  local started
  started="$(python3 -c 'import time; print(int(time.time() * 1000))')"
  "$binary" -addr "127.0.0.1:${api_port}" -tenants "$work/tenants.json" -database "$db_url" -files "file://${work}/files" -allow-loopback-packages -project -snapshot-every=10 >"$work/server.log" 2>&1 &
  server_pid=$!
  for _ in $(seq 1 200); do
    if curl --max-time 2 -fsS "http://127.0.0.1:${api_port}/healthz" >/dev/null 2>&1; then
      last_host_ms="$(python3 - "$started" <<'PY2'
import sys, time
print(int(time.time() * 1000) - int(sys.argv[1]))
PY2
)"
      return 0
    fi
    if ! kill -0 "$server_pid" 2>/dev/null; then
      cat "$work/server.log" >&2
      return 1
    fi
    sleep 0.05
  done
  cat "$work/server.log" >&2
  return 1
}

stop_host() {
  if [[ -n "$server_pid" ]]; then
    kill "$server_pid" 2>/dev/null || true
    wait "$server_pid" 2>/dev/null || true
    server_pid=""
  fi
}

sql_digest() {
  local container="$1" db="$2" out_json="$3"
  docker exec -i "$container" psql -U "$pg_user" -d "$db" -X -v ON_ERROR_STOP=1 -tAc "
    SELECT json_build_object(
      'journalCount', (SELECT count(*) FROM journal WHERE tenant = '${tenant}'),
      'lastJournalAt', (SELECT to_char(max(at) AT TIME ZONE 'UTC', 'YYYY-MM-DD\"T\"HH24:MI:SS.US\"Z\"') FROM journal WHERE tenant = '${tenant}'),
      'journalSha256', (
        SELECT encode(sha256(convert_to(coalesce(string_agg(
          seq::text || '|' || app || '|' || kind || '|' || principal::text || '|' || body::text || '|' ||
          to_char(at AT TIME ZONE 'UTC', 'YYYY-MM-DD\"T\"HH24:MI:SS.US\"Z\"') || '|' || coalesce(versions::text, '') || '|' || epoch::text,
          E'\n' ORDER BY seq
        ), ''), 'UTF8')), 'hex')
        FROM journal WHERE tenant = '${tenant}'
      ),
      'recordsCount', (SELECT count(*) FROM runtime_records WHERE tenant = '${tenant}'),
      'recordsSha256', (
        SELECT encode(sha256(convert_to(coalesce(string_agg(
          type || '|' || id || '|' || encode(image, 'hex') || '|' || query::text || '|' || history_count::text || '|' || history_head,
          E'\n' ORDER BY type, id
        ), ''), 'UTF8')), 'hex')
        FROM runtime_records WHERE tenant = '${tenant}'
      ),
      'replayedAppRecordsSha256', (
        SELECT encode(sha256(convert_to(coalesce(string_agg(
          type || '|' || id || '|' || query::text || '|' || history_count::text,
          E'\n' ORDER BY type, id
        ), ''), 'UTF8')), 'hex')
        FROM runtime_records WHERE tenant = '${tenant}' AND (type LIKE 'build.%' OR type LIKE 'pitrproject.%' OR type = 'platform.project')
      ),
      'uniqueSha256', (
        SELECT encode(sha256(convert_to(coalesce(string_agg(
          type || '|' || id || '|' || rule || '|' || key,
          E'\n' ORDER BY type, id, rule, key
        ), ''), 'UTF8')), 'hex')
        FROM runtime_unique WHERE tenant = '${tenant}'
      ),
      'valuesSha256', (
        SELECT encode(sha256(convert_to(coalesce(string_agg(
          owner || '|' || key || '|' || encode(image, 'hex') || '|' || query::text,
          E'\n' ORDER BY owner, key
        ), ''), 'UTF8')), 'hex')
        FROM runtime_values WHERE tenant = '${tenant}'
      ),
      'historySha256', (
        SELECT encode(sha256(convert_to(coalesce(string_agg(
          type || '|' || id || '|' || pos::text || '|' || encode(image, 'hex') || '|' || query::text,
          E'\n' ORDER BY type, id, pos
        ), ''), 'UTF8')), 'hex')
        FROM runtime_history WHERE tenant = '${tenant}'
      ),
      'resultsSha256', (
        SELECT encode(sha256(convert_to(coalesce(string_agg(
          app || '|' || scope || '|' || key || '|' || hash || '|' || seq::text || '|' || encode(body, 'hex'),
          E'\n' ORDER BY app, scope, key
        ), ''), 'UTF8')), 'hex')
        FROM runtime_results WHERE tenant = '${tenant}'
      ),
      'changesSha256', (
        SELECT encode(sha256(convert_to(coalesce(string_agg(
          app || '|' || num::text || '|' || id || '|' || key || '|' || encode(image, 'hex'),
          E'\n' ORDER BY app, num
        ), ''), 'UTF8')), 'hex')
        FROM runtime_changes WHERE tenant = '${tenant}'
      )
    );
  " >"$out_json"
}

export_digest() {
  local db_url="$1" archive_path="$2"
  "$binary" -tenants "$work/tenants.json" -database "$db_url" -export-tenant "$tenant" -backup "$archive_path" >/dev/null 2>&1
  python3 - "$archive_path" <<'PY2'
import gzip, json, sys
env = json.loads(gzip.decompress(open(sys.argv[1], "rb").read()).decode("utf-8"))
print(env["sha256"])
PY2
}

start_host "$src_url"

python3 - "http://127.0.0.1:${api_port}" "$tenant" "phase1" >"$work/phase1.json" <<'PY2'
import base64, json, sys, urllib.request

base, tenant, phase = sys.argv[1], sys.argv[2], sys.argv[3]
seq = 0

def call(path, body=None, extra=None):
    headers = {"Authorization": "Bearer pitradmin", "Platform-Tenant": tenant, "Accept-Language": "en"}
    if extra:
        headers.update(extra)
    data = None
    if body is not None:
        data = json.dumps(body).encode("utf-8")
        headers["Content-Type"] = "application/json"
    req = urllib.request.Request(base + path, data=data, headers=headers, method="POST" if data is not None else "GET")
    with urllib.request.urlopen(req, timeout=30) as resp:
        return json.loads(resp.read().decode("utf-8"))

me = call("/v1/me")
principal = me["principalId"]

def submit(type_name, target_id, action, payload, rev, schemas=None):
    global seq
    seq += 1
    schema_name = f"{type_name}.{action}"
    ver = (schemas or {}).get(schema_name)
    sub = {
        "tenantId": tenant,
        "principalId": principal,
        "authority": "platform" if type_name.startswith("platform.") else "build",
        "target": {"type": type_name, "id": target_id},
        "schema": {"name": schema_name, "version": ver["family"] if ver else 1},
        "expectedRevision": rev,
        "idempotencyKey": f"pitr-{phase}-{seq}",
        "payload": base64.b64encode(json.dumps(payload).encode("utf-8")).decode("ascii"),
    }
    extra = {"Platform-Schema-Version": ver["version"]} if ver else None
    ans = call("/v1/submissions", sub, extra)
    assert ans.get("record", {}).get("changeId"), ans
    return ans

submit("build.app", "pitrproject", "create", {"name": "pitrproject", "title": "PITR Drill"}, 0)
submit("platform.project", "pitrproject", "save", {"title": "PITR Drill", "members": [{"member": principal, "role": "owner"}]}, 0)
submit("build.object", "PITROBJ", "create", {
    "name": "pitritem",
    "title": "PITR Item",
    "project": "pitrproject",
    "fields": [
        {"name": "note", "title": "Note", "type": "text", "required": True},
        {"name": "amount", "title": "Amount", "type": "integer"},
    ],
    "access": [{"role": "user", "read": "all", "create": True, "edit": True, "archive": True}],
}, 0)
preview = call("/v1/releases/preview", {"drafts": [{"kind": "object", "id": "PITROBJ"}]})
assert preview.get("candidateId") and not preview.get("diagnostic"), preview
call("/v1/releases/candidates", {"drafts": [{"kind": "object", "id": "PITROBJ"}], "candidateId": preview["candidateId"], "key": "pitr-cand-1"})
call("/v1/releases/active", {"candidateId": preview["candidateId"], "key": "pitr-act-1"})
schemas = {a["schema"]: a["schemaVersion"] for a in call("/v1/actions")}
for i in range(1, 16):
    submit("pitrproject.pitritem", f"r{i:03d}", "create", {"note": f"base-row-{i}", "amount": i * 10}, 0, schemas)
print(json.dumps({"principal": principal, "createdBeforeBackup": 15}))
PY2

entries_before_backup="$(docker exec "$src_container" psql -U "$pg_user" -d "$db_name" -tAc "SELECT count(*) FROM journal WHERE tenant = '${tenant}'" | tr -d '[:space:]')"

PLATFORM_PG_CONTAINER="$src_container" PLATFORM_PG_USER="$pg_user" PLATFORM_PG_DB="$db_name" \
  deploy/local/pg-backup.sh "$work/backup"

python3 - "http://127.0.0.1:${api_port}" "$tenant" "phase2" >"$work/phase2.json" <<'PY2'
import base64, json, sys, urllib.request

base, tenant, phase = sys.argv[1], sys.argv[2], sys.argv[3]
seq = 0

def call(path, body=None, extra=None):
    headers = {"Authorization": "Bearer pitradmin", "Platform-Tenant": tenant, "Accept-Language": "en"}
    if extra:
        headers.update(extra)
    data = None
    if body is not None:
        data = json.dumps(body).encode("utf-8")
        headers["Content-Type"] = "application/json"
    req = urllib.request.Request(base + path, data=data, headers=headers, method="POST" if data is not None else "GET")
    with urllib.request.urlopen(req, timeout=30) as resp:
        return json.loads(resp.read().decode("utf-8"))

principal = call("/v1/me")["principalId"]
schemas = {a["schema"]: a["schemaVersion"] for a in call("/v1/actions")}

def submit(target_id, action, payload, rev):
    global seq
    seq += 1
    schema_name = f"pitrproject.pitritem.{action}"
    ver = schemas.get(schema_name)
    sub = {
        "tenantId": tenant,
        "principalId": principal,
        "authority": "build",
        "target": {"type": "pitrproject.pitritem", "id": target_id},
        "schema": {"name": schema_name, "version": ver["family"] if ver else 1},
        "expectedRevision": rev,
        "idempotencyKey": f"pitr-{phase}-{seq}",
        "payload": base64.b64encode(json.dumps(payload).encode("utf-8")).decode("ascii"),
    }
    ans = call("/v1/submissions", sub, {"Platform-Schema-Version": ver["version"]} if ver else None)
    assert ans.get("record", {}).get("changeId"), ans

for i in range(16, 26):
    submit(f"r{i:03d}", "create", {"note": f"wal-row-{i}", "amount": i * 10}, 0)
for i in range(1, 6):
    submit(f"r{i:03d}", "edit", {"note": f"before-target-v2-{i}", "amount": i * 100}, 1)
print(json.dumps({"walCreates": 10, "walEdits": 5}))
PY2

sleep 0.1
target_time="$(docker exec "$src_container" psql -U "$pg_user" -d "$db_name" -tAc "SELECT to_char(clock_timestamp() AT TIME ZONE 'UTC', 'YYYY-MM-DD HH24:MI:SS.US+00')" | tr -d '\n\r')"

curl -fsS -H "Authorization: Bearer pitradmin" -H "Platform-Tenant: ${tenant}" \
  "http://127.0.0.1:${api_port}/v1/records/pitrproject.pitritem?limit=100" >"$work/src_http.json"
sql_digest "$src_container" "$db_name" "$work/src_sql.json"
src_backup_sha="$(export_digest "$src_url" "$work/src_target.backup.gz")"

sleep 0.25
python3 - "http://127.0.0.1:${api_port}" "$tenant" "phase3" >"$work/phase3.json" <<'PY2'
import base64, json, sys, urllib.request

base, tenant, phase = sys.argv[1], sys.argv[2], sys.argv[3]
seq = 0

def call(path, body=None, extra=None):
    headers = {"Authorization": "Bearer pitradmin", "Platform-Tenant": tenant, "Accept-Language": "en"}
    if extra:
        headers.update(extra)
    data = None
    if body is not None:
        data = json.dumps(body).encode("utf-8")
        headers["Content-Type"] = "application/json"
    req = urllib.request.Request(base + path, data=data, headers=headers, method="POST" if data is not None else "GET")
    with urllib.request.urlopen(req, timeout=30) as resp:
        return json.loads(resp.read().decode("utf-8"))

principal = call("/v1/me")["principalId"]
schemas = {a["schema"]: a["schemaVersion"] for a in call("/v1/actions")}

def submit(target_id, action, payload, rev):
    global seq
    seq += 1
    schema_name = f"pitrproject.pitritem.{action}"
    ver = schemas.get(schema_name)
    sub = {
        "tenantId": tenant,
        "principalId": principal,
        "authority": "build",
        "target": {"type": "pitrproject.pitritem", "id": target_id},
        "schema": {"name": schema_name, "version": ver["family"] if ver else 1},
        "expectedRevision": rev,
        "idempotencyKey": f"pitr-{phase}-{seq}",
        "payload": base64.b64encode(json.dumps(payload).encode("utf-8")).decode("ascii"),
    }
    ans = call("/v1/submissions", sub, {"Platform-Schema-Version": ver["version"]} if ver else None)
    assert ans.get("record", {}).get("changeId"), ans

submit("r001", "edit", {"note": "CORRUPTED_AFTER_TARGET", "amount": 999999}, 2)
submit("r999", "create", {"note": "POST_TARGET_ROW", "amount": 999}, 0)
print(json.dumps({"postTargetMutations": 2}))
PY2

entries_after_post_target="$(docker exec "$src_container" psql -U "$pg_user" -d "$db_name" -tAc "SELECT count(*) FROM journal WHERE tenant = '${tenant}'" | tr -d '[:space:]')"

PLATFORM_PG_CONTAINER="$src_container" PLATFORM_PG_USER="$pg_user" PLATFORM_PG_DB="$db_name" \
  deploy/local/pg-backup.sh --sync-wal "$work/backup"

stop_host

PLATFORM_PG_IMAGE="$pg_image" \
PLATFORM_PG_PORT="$dst_port" \
PLATFORM_PG_USER="$pg_user" \
PLATFORM_PG_PASSWORD="$pg_password" \
PLATFORM_PG_DB="$db_name" \
PLATFORM_PG_RESTORE_VOLUME="$dst_vol" \
  deploy/local/pg-restore-pitr.sh "$work/backup" "$dst_container" "$target_time" >"$work/restore_result.json"

docker exec "$dst_container" psql -U "$pg_user" -d postgres -v ON_ERROR_STOP=1 -c "CREATE DATABASE ${db_name}_replay TEMPLATE ${db_name};" >/dev/null
docker exec "$dst_container" psql -U "$pg_user" -d "${db_name}_replay" -v ON_ERROR_STOP=1 -c "
  TRUNCATE snapshots, runtime_tenants, runtime_records, runtime_history, runtime_unique, runtime_values, runtime_changes, runtime_results CASCADE;
" >/dev/null

start_host "$dst_url"
pitr_host_ms="$last_host_ms"
curl -fsS -H "Authorization: Bearer pitradmin" -H "Platform-Tenant: ${tenant}" \
  "http://127.0.0.1:${api_port}/v1/records/pitrproject.pitritem?limit=100" >"$work/dst_http.json"
sql_digest "$dst_container" "$db_name" "$work/dst_sql.json"
dst_backup_sha="$(export_digest "$dst_url" "$work/dst_target.backup.gz")"
stop_host

start_host "$replay_url"
replay_host_ms="$last_host_ms"
curl -fsS -H "Authorization: Bearer pitradmin" -H "Platform-Tenant: ${tenant}" \
  "http://127.0.0.1:${api_port}/v1/records/pitrproject.pitritem?limit=100" >"$work/replay_http.json"
sql_digest "$dst_container" "${db_name}_replay" "$work/replay_sql.json"
replay_backup_sha="$(export_digest "$replay_url" "$work/replay_target.backup.gz")"
stop_host

python3 - "$work" "$out_file" "$target_time" "$entries_before_backup" "$entries_after_post_target" "$src_backup_sha" "$dst_backup_sha" "$replay_backup_sha" "$pitr_host_ms" "$replay_host_ms" <<'PY2'
from datetime import datetime, timezone
import hashlib
import json
from pathlib import Path
import sys

work = Path(sys.argv[1])
out_file = Path(sys.argv[2])
target_time = sys.argv[3]
entries_before_backup = int(sys.argv[4])
entries_after_post = int(sys.argv[5])
src_bsha, dst_bsha, rep_bsha = sys.argv[6], sys.argv[7], sys.argv[8]
pitr_host_ms, replay_host_ms = int(sys.argv[9]), int(sys.argv[10])

manifest = json.loads((work / "backup/manifest.json").read_text())
restore = json.loads((work / "restore_result.json").read_text())
src_sql = json.loads((work / "src_sql.json").read_text())
dst_sql = json.loads((work / "dst_sql.json").read_text())
rep_sql = json.loads((work / "replay_sql.json").read_text())

src_http = (work / "src_http.json").read_bytes()
dst_http = (work / "dst_http.json").read_bytes()
rep_http = (work / "replay_http.json").read_bytes()

assert src_sql == dst_sql, f"PITR SQL state mismatch: src={src_sql} dst={dst_sql}"
for key in ("journalCount", "lastJournalAt", "journalSha256", "recordsCount", "replayedAppRecordsSha256", "uniqueSha256", "historySha256", "resultsSha256", "changesSha256"):
    assert src_sql[key] == rep_sql[key], f"Full replay {key} mismatch: src={src_sql[key]} replay={rep_sql[key]}"
assert src_bsha == dst_bsha == rep_bsha, f"Portable backup SHA256 mismatch: {src_bsha} vs {dst_bsha} vs {rep_bsha}"
assert src_http == dst_http == rep_http, "HTTP /v1/records JSON byte mismatch after PITR/replay"

records = json.loads(src_http.decode("utf-8"))["records"]
by_id = {r["id"]: r for r in records}
assert len(records) == 25, f"expected 25 records at target, got {len(records)}"
assert by_id["r001"]["note"] == "before-target-v2-1", by_id["r001"]
assert by_id["r025"]["note"] == "wal-row-25", by_id["r025"]
assert "r999" not in by_id, "post-target record r999 leaked into PITR state"

entries_at_target = int(src_sql["journalCount"])
assert entries_at_target > entries_before_backup, "no WAL entries replayed after base backup"
assert entries_after_post > entries_at_target, "no post-target entries generated"

pg_restore_ms = int(restore["postgresRestoreMs"])
total_pitr_ms = pg_restore_ms + pitr_host_ms
total_full_replay_ms = pg_restore_ms + replay_host_ms

report = {
    "at": datetime.now(timezone.utc).isoformat().replace("+00:00", "Z"),
    "postgresImage": "platform-postgres:18-vector",
    "recoveryTargetTimeUtc": target_time,
    "lastReplayedJournalAtUtc": src_sql["lastJournalAt"],
    "entriesBeforeBaseBackup": entries_before_backup,
    "entriesReplayedFromWal": entries_at_target - entries_before_backup,
    "entriesAtTarget": entries_at_target,
    "postTargetEntriesExcluded": entries_after_post - entries_at_target,
    "recordsRestored": int(src_sql["recordsCount"]),
    "timingMs": {
        "baseBackupMs": int(manifest["baseBackupMs"]),
        "walSyncMs": int(manifest["walSyncMs"]),
        "postgresPitrRestoreMs": pg_restore_ms,
        "hostSnapshotRecoveryMs": pitr_host_ms,
        "hostFullJournalReplayMs": replay_host_ms,
        "endToEndRecoveryMs": total_pitr_ms,
        "endToEndFullReplayRecoveryMs": total_full_replay_ms,
    },
    "lossWindow": {
        "archivedWalCommittedLossEntries": 0,
        "archivedWalCommittedLossMs": 0,
        "steadyStateArchiveTimeoutSeconds": 60,
    },
    "byteIdenticalDigests": {
        "portableBackupPayloadSha256": src_bsha,
        "journalSha256": src_sql["journalSha256"],
        "recordsSha256": src_sql["recordsSha256"],
        "historySha256": src_sql["historySha256"],
        "resultsSha256": src_sql["resultsSha256"],
        "uniqueSha256": src_sql["uniqueSha256"],
        "valuesSha256": src_sql["valuesSha256"],
        "changesSha256": src_sql["changesSha256"],
        "httpRecordsSha256": hashlib.sha256(src_http).hexdigest(),
    },
    "verifiedByteIdentical": True,
}
out_file.write_text(json.dumps(report, indent=2) + "\n", encoding="utf-8")
print(json.dumps(report, indent=2))
PY2
