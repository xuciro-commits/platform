#!/usr/bin/env bash
set -euo pipefail

cd "$(dirname "${BASH_SOURCE[0]}")/../.."
if [[ -f deploy/local/.env ]]; then
  set -a
  source deploy/local/.env
  set +a
fi

pg_container="${PLATFORM_LOAD_PG_CONTAINER:-platform-postgres-1}"
pg_mode="${PLATFORM_LOAD_PG_MODE:-auto}"
port="${PLATFORM_LOAD_PORT:-20296}"
pg_port="${PLATFORM_LOAD_PG_PORT:-25496}"
db="platform_load_$(date +%s)_$$"
tenant="load$(date +%s)$$"
work="$(mktemp -d)"
output="${PLATFORM_LOAD_OUTPUT:-$PWD/.build/load/$(date +%Y%m%d-%H%M%S)-$$}"
binary="${PLATFORM_LOAD_BINARY:-$PWD/.build/host/platform-server}"
rounds="${PLATFORM_LOAD_ROUNDS:-1}"
pid=""
sampler_pid=""
pg_started=""
pg_bin=""
mkdir -p "$output" "$work/files"

resolve_pg_bin() {
  local candidate
  for candidate in "${PLATFORM_LOAD_PG_BIN:-}" "/opt/homebrew/opt/postgresql@18/bin" "/usr/local/opt/postgresql@18/bin" "$(dirname "$(command -v initdb 2>/dev/null || true)")"; do
    if [[ -n "$candidate" && -x "$candidate/initdb" && -x "$candidate/pg_ctl" && -x "$candidate/psql" && -x "$candidate/createdb" ]]; then
      pg_bin="$candidate"
      return 0
    fi
  done
  return 1
}

if [[ "$pg_mode" == "auto" ]]; then
  if resolve_pg_bin; then
    pg_mode="native"
  else
    pg_mode="docker"
  fi
elif [[ "$pg_mode" == "native" ]]; then
  resolve_pg_bin || { echo "Native PostgreSQL requested, but initdb/pg_ctl/psql were not found" >&2; exit 1; }
fi

runner=(node scripts/check-load.mjs --run)
seed_runner=(node scripts/check-load.mjs --seed)
if [[ "${PLATFORM_LOAD_CORE_SUITE:-}" == "1" && -z "${PLATFORM_TEST_PACKAGES_DIR:-}" ]]; then
  seed_runner=(node scripts/package-fixtures.mjs --lazy -- node scripts/check-load.mjs --seed)
  runner=(node scripts/package-fixtures.mjs --lazy -- node scripts/check-load.mjs --run)
fi
run_alarm=1800
if [[ -n "${PLATFORM_LOAD_IMPORT_ROWS:-}" ]]; then
  export PLATFORM_LOAD_ROWS="${PLATFORM_LOAD_ROWS:-100}"
  runner=(node scripts/check-import.mjs)
  run_alarm="${PLATFORM_LOAD_IMPORT_ALARM:-5400}"
fi

pg_sql() {
  local target_db="$1" sql="$2"
  if [[ "$pg_mode" == "native" ]]; then
    "$pg_bin/psql" -h "$work" -p "$pg_port" -U platform -d "$target_db" -tAc "$sql"
  else
    docker exec "$pg_container" sh -ec 'psql -U "$POSTGRES_USER" -d "$1" -tAc "$2"' _ "$target_db" "$sql"
  fi
}

cleanup() {
  if [[ -n "$sampler_pid" ]]; then
    kill "$sampler_pid" 2>/dev/null || true
    wait "$sampler_pid" 2>/dev/null || true
  fi
  if [[ -n "$pid" ]]; then
    kill "$pid" 2>/dev/null || true
    wait "$pid" 2>/dev/null || true
  fi
  if [[ -f "$work/seed-server.log" && ! -f "$output/seed-server.log" ]]; then cp "$work/seed-server.log" "$output/seed-server.log"; fi
  if [[ -f "$work/postgres.log" && ! -f "$output/postgres.log" ]]; then cp "$work/postgres.log" "$output/postgres.log"; fi
  if [[ "$pg_mode" == "native" ]]; then
    if [[ -n "$pg_started" ]]; then
      "$pg_bin/pg_ctl" -D "$work/pgdata" -m immediate stop >/dev/null 2>&1 || true
    fi
  else
    docker exec "$pg_container" sh -ec 'dropdb --if-exists -U "$POSTGRES_USER" "$1"' _ "$db" >/dev/null 2>&1 || true
  fi
  rm -rf "$work"
}
trap cleanup EXIT

[[ -x "$binary" ]] || { echo "Build the load host first, or set PLATFORM_LOAD_BINARY" >&2; exit 1; }
if lsof -nP -iTCP:"$port" -sTCP:LISTEN >/dev/null 2>&1; then
  echo "SQL load port $port is occupied" >&2
  exit 1
fi

if [[ "$pg_mode" == "native" ]]; then
  while lsof -nP -iTCP:"$pg_port" -sTCP:LISTEN >/dev/null 2>&1; do
    pg_port=$((pg_port + 1))
  done
  "$pg_bin/initdb" -D "$work/pgdata" -U postgres -A trust --encoding=UTF8 --no-locale >/dev/null
  cat >>"$work/pgdata/postgresql.conf" <<PGCONF
listen_addresses = '127.0.0.1'
port = ${pg_port}
unix_socket_directories = '${work}'
max_connections = 200
shared_buffers = 512MB
synchronous_commit = on
PGCONF
  "$pg_bin/pg_ctl" -D "$work/pgdata" -l "$work/postgres.log" -w start >/dev/null
  pg_started=1
  "$pg_bin/createuser" -h "$work" -p "$pg_port" -U postgres -s platform
  "$pg_bin/createdb" -h "$work" -p "$pg_port" -U platform "$db"
  database_base="postgres://platform@127.0.0.1:${pg_port}"
  export PLATFORM_LOAD_DATABASE_LABEL="isolated native PostgreSQL after restart"
else
  command -v docker >/dev/null || { echo "SQL load verification needs native PostgreSQL or Docker" >&2; exit 1; }
  docker exec "$pg_container" sh -ec 'createdb -U "$POSTGRES_USER" "$1"' _ "$db" >/dev/null
  database_base="postgres://platform:${POSTGRES_PASSWORD}@127.0.0.1:${PG_PORT}"
  export PLATFORM_LOAD_DATABASE_LABEL="isolated PostgreSQL after restart"
fi

export PLATFORM_LOAD_BASE="http://127.0.0.1:${port}"
export PLATFORM_LOAD_TENANT="$tenant"
export PLATFORM_LOAD_OUTPUT="$output"
export PLATFORM_LOAD_DATABASE="$db"
python3 - "$tenant" >"$work/tenants.json" <<'PY'
import json
import os
import sys

count = max(int(value) for value in os.environ.get("PLATFORM_LOAD_USERS", "500,1000,5000").split(","))
assert 1 <= count <= 5000
seats = [{"id": "loadadmin", "subjects": ["loadadmin"], "roles": {"platform": "admin", "build": "builder"},
          "grants": [{"app": "platform", "role": "admin"}, {"app": "build", "role": "builder"}, {"app": "build", "role": "user"}]}]
seats.extend({"id": f"load{i + 1:05}", "subjects": [f"load{i + 1:05}"], "roles": {"build": "user"}} for i in range(count))
print(json.dumps([{"id": sys.argv[1], "settings": {"language": "en", "timezone": "UTC", "currency": "USD"}, "seats": seats}]))
PY

cpu_seconds() {
  local target_pid="$1"
  ps -o time= -p "$target_pid" 2>/dev/null | python3 -c '
import sys
raw = sys.stdin.read().strip()
if not raw:
    print("0")
    sys.exit(0)
days = 0
if "-" in raw:
    d, raw = raw.split("-", 1)
    days = int(d)
parts = [float(x) for x in raw.split(":")]
sec = parts[0] * 3600 + parts[1] * 60 + parts[2] if len(parts) == 3 else parts[0] * 60 + parts[1]
print(f"{days * 86400 + sec:.2f}")
'
}

heap_alloc_mb() {
  if [[ "${PLATFORM_PPROF:-}" != "1" ]]; then
    echo "null"
    return 0
  fi
  curl -fsS --max-time 30 "${PLATFORM_LOAD_BASE}/debug/pprof/heap?gc=1&debug=1" 2>/dev/null | python3 -c '
import re, sys
m = re.search(r"#\s*HeapAlloc\s*=\s*(\d+)", sys.stdin.read())
print(f"{int(m.group(1)) / (1024 * 1024):.2f}" if m else "null")
' || echo "null"
}

start_host() {
  local target_db="$1" files_dir="$2" rss_file="$3" log_file="$4"
  local db_url="${database_base}/${target_db}"
  [[ "$pg_mode" == "native" ]] && db_url="${db_url}?sslmode=disable"
  mkdir -p "$files_dir"
  "$binary" -addr "127.0.0.1:${port}" -tenants "$work/tenants.json" -database "$db_url" -files "file://${files_dir}" -allow-loopback-packages -project ${PLATFORM_LOAD_SNAPSHOT_EVERY:+-snapshot-every="$PLATFORM_LOAD_SNAPSHOT_EVERY"} >>"$log_file" 2>&1 &
  pid=$!
  (
    while kill -0 "$pid" 2>/dev/null; do
      ps -o rss= -p "$pid" >>"$rss_file" || break
      sleep 1
    done
  ) &
  sampler_pid=$!
  for _ in $(seq 1 240); do
    if curl --max-time 2 -fsS "${PLATFORM_LOAD_BASE}/healthz" >/dev/null 2>&1; then return 0; fi
    if ! kill -0 "$pid" 2>/dev/null; then
      echo "Load host exited; see $log_file" >&2
      return 1
    fi
    sleep 0.5
  done
  echo "Load host did not become healthy; see $log_file" >&2
  return 1
}

stop_host() {
  if [[ -n "$sampler_pid" ]]; then
    kill "$sampler_pid" 2>/dev/null || true
    wait "$sampler_pid" 2>/dev/null || true
    sampler_pid=""
  fi
  if [[ -n "$pid" ]]; then
    kill "$pid"
    wait "$pid" 2>/dev/null || true
    pid=""
  fi
}

run_measured_round() {
  local round_dir="$1" round_db="$2" round_files="$3" round_duration="${4:-}"
  mkdir -p "$round_dir"
  if [[ "$round_dir" != "$output" ]]; then
    cp "$output/fixture.json" "$round_dir/fixture.json"
    cp "$output/binary.sha256" "$round_dir/binary.sha256"
    cp "$output/source-head.txt" "$round_dir/source-head.txt"
  fi
  start_host "$round_db" "$round_files" "$round_dir/run-rss.txt" "$round_dir/server.log"
  PLATFORM_LOAD_OUTPUT="$round_dir" PLATFORM_LOAD_DATABASE="$round_db" node scripts/check-load.mjs --warm >/dev/null
  local cpu_before baseline_heap baseline_rss cpu_after after_heap after_rss r_code=0
  cpu_before="$(cpu_seconds "$pid")"
  baseline_heap="$(heap_alloc_mb)"
  baseline_rss="$(ps -o rss= -p "$pid" | awk '{printf "%.2f", $1/1024}')"
  if [[ -n "$round_duration" ]]; then
    PLATFORM_LOAD_OUTPUT="$round_dir" PLATFORM_LOAD_DATABASE="$round_db" PLATFORM_LOAD_DURATION="$round_duration" perl -e 'alarm shift; exec @ARGV' "$run_alarm" "${runner[@]}" || r_code=$?
  else
    PLATFORM_LOAD_OUTPUT="$round_dir" PLATFORM_LOAD_DATABASE="$round_db" perl -e 'alarm shift; exec @ARGV' "$run_alarm" "${runner[@]}" || r_code=$?
  fi
  sleep 1
  cpu_after="$(cpu_seconds "$pid")"
  after_heap="$(heap_alloc_mb)"
  after_rss="$(ps -o rss= -p "$pid" | awk '{printf "%.2f", $1/1024}')"
  pg_sql "$round_db" "select json_build_object('position',(select seq from runtime_tenants where tenant='${tenant}'),'records',(select count(*) from runtime_records where tenant='${tenant}' and type='loadproject.loaditem'),'packages',(select count(*) from runtime_records where tenant='${tenant}' and type='platform.package'),'databaseBytes',pg_database_size('${round_db}'))" >"$round_dir/sql-state.json"
  stop_host
  python3 - "$round_dir/run-rss.txt" "$cpu_before" "$cpu_after" "$baseline_heap" "$after_heap" "$baseline_rss" "$after_rss" "$pg_mode" >"$round_dir/resource-telemetry.json" <<'PY'
import json, sys
rss_vals = [int(line.strip()) / 1024.0 for line in open(sys.argv[1]) if line.strip().isdigit()]
cpu0, cpu1 = float(sys.argv[2]), float(sys.argv[3])
h0 = None if sys.argv[4] == "null" else float(sys.argv[4])
h1 = None if sys.argv[5] == "null" else float(sys.argv[5])
r0, r1 = float(sys.argv[6]), float(sys.argv[7])
doc = {
    "pgMode": sys.argv[8],
    "cpuSeconds": round(max(0.0, cpu1 - cpu0), 2),
    "baselineRssMB": round(r0, 2),
    "peakRssMB": round(max([r0, r1, *rss_vals]), 2) if rss_vals else round(max(r0, r1), 2),
    "afterDisconnectRssMB": round(r1, 2),
    "baselineHeapAllocMB": h0,
    "afterDisconnectHeapAllocMB": h1,
    "postDisconnectHeapRatio": round(h1 / h0, 3) if (h0 and h1 and h0 > 0) else None,
}
print(json.dumps(doc, indent=2))
PY
  return "$r_code"
}

shasum -a 256 "$binary" | awk '{print $1}' >"$output/binary.sha256"
git rev-parse HEAD >"$output/source-head.txt"
if [[ -n "${PLATFORM_LOAD_USE_SEED_DIR:-}" && -d "${PLATFORM_LOAD_USE_SEED_DIR}/pgdata" && "$pg_mode" == "native" ]]; then
  "$pg_bin/pg_ctl" -D "$work/pgdata" -m immediate stop >/dev/null 2>&1 || true
  rm -rf "$work/pgdata" "$work/files_seed"
  cp -R "${PLATFORM_LOAD_USE_SEED_DIR}/pgdata" "$work/pgdata"
  cp -R "${PLATFORM_LOAD_USE_SEED_DIR}/files_seed" "$work/files_seed"
  cp "${PLATFORM_LOAD_USE_SEED_DIR}/tenants.json" "$work/tenants.json"
  cp "${PLATFORM_LOAD_USE_SEED_DIR}/fixture.json" "$output/fixture.json"
  cat >>"$work/pgdata/postgresql.conf" <<PGCONF2
port = ${pg_port}
unix_socket_directories = '${work}'
PGCONF2
  "$pg_bin/pg_ctl" -D "$work/pgdata" -l "$work/postgres.log" -w start >/dev/null
  tenant="$(python3 -c 'import json,sys; print(json.load(open(sys.argv[1]))["tenant"])' "$output/fixture.json")"
  db="$(cat "${PLATFORM_LOAD_USE_SEED_DIR}/db-name.txt")"
  export PLATFORM_LOAD_TENANT="$tenant"
  export PLATFORM_LOAD_DATABASE="$db"
else
  start_host "$db" "$work/files_seed" "$output/seed-rss.txt" "$work/seed-server.log"
  perl -e 'alarm 1800; exec @ARGV' "${seed_runner[@]}"
  stop_host
  cp "$work/seed-server.log" "$output/seed-server.log"
  if [[ -n "${PLATFORM_LOAD_SAVE_SEED_DIR:-}" && "$pg_mode" == "native" ]]; then
    "$pg_bin/pg_ctl" -D "$work/pgdata" -m fast -w stop >/dev/null
    rm -rf "${PLATFORM_LOAD_SAVE_SEED_DIR}"
    mkdir -p "${PLATFORM_LOAD_SAVE_SEED_DIR}"
    cp -R "$work/pgdata" "${PLATFORM_LOAD_SAVE_SEED_DIR}/pgdata"
    cp -R "$work/files_seed" "${PLATFORM_LOAD_USE_SEED_DIR:-$PLATFORM_LOAD_SAVE_SEED_DIR}/files_seed"
    cp "$work/tenants.json" "${PLATFORM_LOAD_SAVE_SEED_DIR}/tenants.json"
    cp "$output/fixture.json" "${PLATFORM_LOAD_SAVE_SEED_DIR}/fixture.json"
    printf '%s' "$db" >"${PLATFORM_LOAD_SAVE_SEED_DIR}/db-name.txt"
    "$pg_bin/pg_ctl" -D "$work/pgdata" -l "$work/postgres.log" -w start >/dev/null
  fi
fi

clone_db() {
  local target_db="$1"
  if [[ "$pg_mode" == "native" ]]; then
    "$pg_bin/createdb" -h "$work" -p "$pg_port" -U platform -T "$db" "$target_db"
  else
    docker exec "$pg_container" sh -ec 'createdb -U "$POSTGRES_USER" -T "$1" "$2"' _ "$db" "$target_db" >/dev/null
  fi
}

drop_cloned_db() {
  local target_db="$1"
  if [[ "$pg_mode" == "native" ]]; then
    "$pg_bin/dropdb" --if-exists -h "$work" -p "$pg_port" -U platform "$target_db" >/dev/null 2>&1 || true
  else
    docker exec "$pg_container" sh -ec 'dropdb --if-exists -U "$POSTGRES_USER" "$1"' _ "$target_db" >/dev/null 2>&1 || true
  fi
}

result=0
if [[ "${PLATFORM_LOAD_WARMUP:-0}" == "1" ]]; then
  warm_db="${db}_warm"
  clone_db "$warm_db"
  cp -R "$work/files_seed" "$work/files_warm"
  PLATFORM_LOAD_LIST_P99_MAX_MS="" run_measured_round "$output/warmup" "$warm_db" "$work/files_warm" "${PLATFORM_LOAD_WARMUP_DURATION:-15}" || true
  drop_cloned_db "$warm_db"
  rm -rf "$work/files_warm"
fi

if [[ "$rounds" -gt 1 ]]; then
  for r in $(seq 1 "$rounds"); do
    rdb="${db}_r${r}"
    clone_db "$rdb"
    cp -R "$work/files_seed" "$work/files_r${r}"
    echo "=== Measured round ${r}/${rounds} ==="
    run_measured_round "$output/round-${r}" "$rdb" "$work/files_r${r}" || result=$?
    drop_cloned_db "$rdb"
    rm -rf "$work/files_r${r}"
  done
  python3 - "$output" "$rounds" >"$output/summary.json" <<'PY'
import json, os, statistics, sys
out_dir, count = sys.argv[1], int(sys.argv[2])
rounds = []
for r in range(1, count + 1):
    res = json.load(open(os.path.join(out_dir, f"round-{r}", "results.json")))
    tel = json.load(open(os.path.join(out_dir, f"round-{r}", "resource-telemetry.json")))
    sql = json.load(open(os.path.join(out_dir, f"round-{r}", "sql-state.json")))
    st = res["stages"][0]
    ma = next((e for e in res.get("endpoints", []) if e["name"] == "platform.member.add"), None)
    apps1 = next((e for e in res.get("endpoints", []) if e["name"] == "/v1/apps" and e["concurrency"] == 1), None)
    apps8 = next((e for e in res.get("endpoints", []) if e["name"] == "/v1/apps" and e["concurrency"] == 8), None)
    rounds.append({
        "round": r,
        "failed": st["failed"],
        "list": st["kinds"]["list"],
        "record": st["kinds"]["record"],
        "edit": st["kinds"]["edit"],
        "sse": st["notifications"],
        "appsC1": apps1,
        "appsC8": apps8,
        "memberAdd": ma,
        "telemetry": tel,
        "sql": sql,
    })
def med(vals):
    vals = [v for v in vals if isinstance(v, (int, float))]
    return round(statistics.median(vals), 2) if vals else None
def rng_pct(vals):
    vals = [v for v in vals if isinstance(v, (int, float))]
    if not vals or statistics.median(vals) == 0:
        return 0.0
    return round((max(vals) - min(vals)) / statistics.median(vals) * 100.0, 2)
list_p95s = [x["list"]["p95Ms"] for x in rounds]
list_p99s = [x["list"]["p99Ms"] for x in rounds]
summary = {
    "roundsCount": count,
    "allPassed": all(not x["failed"] for x in rounds),
    "medians": {
        "listP50Ms": med([x["list"]["p50Ms"] for x in rounds]),
        "listP95Ms": med(list_p95s),
        "listP99Ms": med(list_p99s),
        "listP99ToP95Ratio": round(med(list_p99s) / med(list_p95s), 2) if med(list_p95s) else None,
        "recordP50Ms": med([x["record"]["p50Ms"] for x in rounds]),
        "recordP95Ms": med([x["record"]["p95Ms"] for x in rounds]),
        "recordP99Ms": med([x["record"]["p99Ms"] for x in rounds]),
        "editP50Ms": med([x["edit"]["p50Ms"] for x in rounds]),
        "editP95Ms": med([x["edit"]["p95Ms"] for x in rounds]),
        "editP99Ms": med([x["edit"]["p99Ms"] for x in rounds]),
        "ssePushP50Ms": med([x["sse"]["p50Ms"] for x in rounds]),
        "ssePushP95Ms": med([x["sse"]["p95Ms"] for x in rounds]),
        "ssePushP99Ms": med([x["sse"]["p99Ms"] for x in rounds]),
        "sseFrames": med([x["sse"]["frames"] for x in rounds]),
        "appsC1Rps": med([x["appsC1"]["requestsPerSecond"] for x in rounds if x["appsC1"]]),
        "appsC1P50Ms": med([x["appsC1"]["p50Ms"] for x in rounds if x["appsC1"]]),
        "appsC8Rps": med([x["appsC8"]["requestsPerSecond"] for x in rounds if x["appsC8"]]),
        "appsC8P95Ms": med([x["appsC8"]["p95Ms"] for x in rounds if x["appsC8"]]),
        "memberAddRps": med([x["memberAdd"]["requestsPerSecond"] for x in rounds if x["memberAdd"]]),
        "memberAddP50Ms": med([x["memberAdd"]["p50Ms"] for x in rounds if x["memberAdd"]]),
        "memberAddP95Ms": med([x["memberAdd"]["p95Ms"] for x in rounds if x["memberAdd"]]),
        "cpuSeconds": med([x["telemetry"]["cpuSeconds"] for x in rounds]),
        "peakRssMB": med([x["telemetry"]["peakRssMB"] for x in rounds]),
        "baselineHeapAllocMB": med([x["telemetry"]["baselineHeapAllocMB"] for x in rounds]),
        "afterDisconnectHeapAllocMB": med([x["telemetry"]["afterDisconnectHeapAllocMB"] for x in rounds]),
        "postDisconnectHeapRatio": med([x["telemetry"]["postDisconnectHeapRatio"] for x in rounds]),
        "databaseMB": med([x["sql"]["databaseBytes"] / (1024 * 1024) for x in rounds]),
    },
    "stability": {
        "listP95RangePct": rng_pct(list_p95s),
        "listP99RangePct": rng_pct(list_p99s),
    },
    "rounds": rounds,
}
print(json.dumps(summary, indent=2))
PY
  cp "$output/round-1/results.json" "$output/results.json"
  echo "SQL load multi-round verification finished: $output/summary.json"
else
  run_measured_round "$output" "$db" "$work/files_seed" || result=$?
  echo "SQL load verification finished: $output/results.json"
fi
exit "$result"
