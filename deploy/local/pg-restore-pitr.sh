#!/usr/bin/env bash
set -euo pipefail

backup_dir="${1:?usage: pg-restore-pitr.sh <backup-dir> <target-container> [recovery-target-time-utc]}"
target_container="${2:?usage: pg-restore-pitr.sh <backup-dir> <target-container> [recovery-target-time-utc]}"
target_time="${3:-}"

pg_image="${PLATFORM_PG_IMAGE:-platform-postgres:18-vector}"
pg_port="${PLATFORM_PG_PORT:-55439}"
pg_user="${PLATFORM_PG_USER:-platform}"
pg_password="${PLATFORM_PG_PASSWORD:-pitr-drill-secret}"
pg_db="${PLATFORM_PG_DB:-postgres}"
data_vol="${PLATFORM_PG_RESTORE_VOLUME:-${target_container}_pgdata}"

python3 - "$backup_dir" <<'PY2'
import hashlib
import json
from pathlib import Path
import sys

root = Path(sys.argv[1]).resolve()
manifest = json.loads((root / "manifest.json").read_text())
if manifest.get("format") != "platform.pg-pitr-backup.v1":
    raise SystemExit("unexpected backup format")
files = manifest.get("files") or {}
if "base/base.tar.gz" not in files:
    raise SystemExit("backup manifest missing base/base.tar.gz")
for rel, want in files.items():
    path = (root / rel).resolve()
    if not path.is_relative_to(root) or not path.is_file():
        raise SystemExit(f"missing backup file: {rel}")
    got = hashlib.sha256(path.read_bytes()).hexdigest()
    if got != want:
        raise SystemExit(f"sha256 mismatch on {rel}: got {got}, want {want}")
PY2

started_ms="$(python3 -c 'import time; print(int(time.time() * 1000))')"

docker rm -f "$target_container" >/dev/null 2>&1 || true
docker volume rm -f "$data_vol" >/dev/null 2>&1 || true
docker volume create "$data_vol" >/dev/null

backup_abs="$(cd "$backup_dir" && pwd)"

docker run --rm \
  -v "${data_vol}:/var/lib/postgresql" \
  -v "${backup_abs}:/backup:ro" \
  -e TARGET_TIME="$target_time" \
  "$pg_image" \
  sh -ec '
    pgdata="/var/lib/postgresql/18/docker"
    rm -rf "$pgdata"
    mkdir -p "$pgdata"
    tar -xzf /backup/base/base.tar.gz -C "$pgdata"
    if [ -f /backup/base/pg_wal.tar.gz ]; then
      mkdir -p "$pgdata/pg_wal"
      tar -xzf /backup/base/pg_wal.tar.gz -C "$pgdata/pg_wal"
    fi
    touch "$pgdata/recovery.signal"
    {
      printf "\nrestore_command = '\''cp /backup/wal/%%f %%p'\''\n"
      printf "recovery_target_action = '\''promote'\''\n"
      if [ -n "$TARGET_TIME" ]; then
        printf "recovery_target_time = '\''%s'\''\n" "$TARGET_TIME"
        printf "recovery_target_inclusive = '\''on'\''\n"
      fi
    } >> "$pgdata/postgresql.auto.conf"
    chown -R postgres:postgres /var/lib/postgresql
    chmod 0700 "$pgdata"
  '

docker run -d \
  --name "$target_container" \
  -p "127.0.0.1:${pg_port}:5432" \
  -v "${data_vol}:/var/lib/postgresql" \
  -v "${backup_abs}:/backup:ro" \
  -e POSTGRES_USER="$pg_user" \
  -e POSTGRES_PASSWORD="$pg_password" \
  -e POSTGRES_DB="$pg_db" \
  "$pg_image" \
  postgres -c wal_level=replica -c archive_mode=off >/dev/null

promoted=0
for _ in $(seq 1 300); do
  if docker exec "$target_container" pg_isready -U "$pg_user" -d "$pg_db" >/dev/null 2>&1; then
    in_rec="$(docker exec "$target_container" psql -U "$pg_user" -d "$pg_db" -tAc 'SELECT pg_is_in_recovery()' 2>/dev/null | tr -d '[:space:]' || true)"
    if [[ "$in_rec" == "f" ]]; then
      promoted=1
      break
    fi
  fi
  sleep 0.1
done

if [[ "$promoted" -ne 1 ]]; then
  docker logs "$target_container" >&2 || true
  exit 1
fi

restore_ms="$(python3 - "$started_ms" <<'PY2'
import sys, time
print(int(time.time() * 1000) - int(sys.argv[1]))
PY2
)"

replay_lsn="$(docker exec "$target_container" psql -U "$pg_user" -d "$pg_db" -tAc 'SELECT coalesce(pg_last_wal_replay_lsn()::text, pg_current_wal_lsn()::text)' | tr -d '[:space:]')"

python3 - "$target_container" "$pg_port" "$target_time" "$restore_ms" "$replay_lsn" <<'PY2'
import json, sys
print(json.dumps({
    "container": sys.argv[1],
    "port": int(sys.argv[2]),
    "recoveryTargetTime": sys.argv[3] or "latest",
    "postgresRestoreMs": int(sys.argv[4]),
    "replayLsn": sys.argv[5],
}))
PY2
