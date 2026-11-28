#!/usr/bin/env bash
set -euo pipefail

mode="full"
if [[ "${1:-}" == "--sync-wal" ]]; then
  mode="sync"
  shift
fi

out="${1:?usage: pg-backup.sh [--sync-wal] <output-dir>}"
container="${PLATFORM_PG_CONTAINER:-platform-postgres-1}"
pg_user="${PLATFORM_PG_USER:-platform}"
pg_db="${PLATFORM_PG_DB:-postgres}"
wal_dir="${PLATFORM_WAL_ARCHIVE_DIR:-/var/lib/postgresql/wal-archive}"

umask 077
mkdir -p "$out/base" "$out/wal"

started_ms="$(python3 -c 'import time; print(int(time.time() * 1000))')"

if [[ "$mode" == "full" ]]; then
  rm -rf "$out/base"
  mkdir -p "$out/base"
  start_lsn="$(docker exec "$container" psql -U "$pg_user" -d "$pg_db" -tAc 'SELECT pg_current_wal_lsn()' | tr -d '[:space:]')"
  remote_tmp="/tmp/platform-basebackup-$$"
  docker exec -u postgres "$container" sh -ec 'rm -rf "$1" && mkdir -p "$1" && pg_basebackup -U "$2" -D "$1" -Ft -z -X stream --checkpoint=fast' _ "$remote_tmp" "$pg_user"
  docker exec -u postgres "$container" tar -C "$remote_tmp" -cf - . | tar -C "$out/base" -xf -
  docker exec "$container" rm -rf "$remote_tmp"
  find "$out/base" -type d -exec chmod 0700 {} +
  find "$out/base" -type f -exec chmod 0600 {} +
else
  start_lsn="$(python3 -c 'import json,sys; print(json.load(open(sys.argv[1]))["startLsn"])' "$out/manifest.json")"
fi

switched_wal="$(docker exec "$container" psql -U "$pg_user" -d "$pg_db" -tAc 'SELECT pg_walfile_name(pg_switch_wal())' | tr -d '[:space:]')"
end_lsn="$(docker exec "$container" psql -U "$pg_user" -d "$pg_db" -tAc 'SELECT pg_current_wal_lsn()' | tr -d '[:space:]')"

for _ in $(seq 1 50); do
  if docker exec "$container" test -s "${wal_dir}/${switched_wal}"; then
    break
  fi
  sleep 0.1
done

docker exec -u postgres "$container" tar -C "$wal_dir" -cf - . | tar -C "$out/wal" -xf -
find "$out/wal" -type d -exec chmod 0700 {} +
find "$out/wal" -type f -exec chmod 0600 {} +

elapsed_ms="$(python3 - "$started_ms" <<'PY2'
import sys, time
print(int(time.time() * 1000) - int(sys.argv[1]))
PY2
)"

python3 - "$out" "$container" "$start_lsn" "$end_lsn" "$switched_wal" "$elapsed_ms" "$mode" <<'PY2'
from datetime import datetime, timezone
import hashlib
import json
import os
from pathlib import Path
import sys

out = Path(sys.argv[1]).resolve()
files = {}
for sub in ("base", "wal"):
    folder = out / sub
    for item in sorted(folder.iterdir()):
        if item.is_file():
            rel = f"{sub}/{item.name}"
            files[rel] = hashlib.sha256(item.read_bytes()).hexdigest()
if "base/base.tar.gz" not in files:
    raise SystemExit("missing base/base.tar.gz in physical backup")
manifest_path = out / "manifest.json"
prior_ms = 0
if sys.argv[7] == "sync" and manifest_path.is_file():
    prior_ms = int(json.loads(manifest_path.read_text()).get("baseBackupMs", 0))
manifest = {
    "format": "platform.pg-pitr-backup.v1",
    "takenAt": datetime.now(timezone.utc).isoformat().replace("+00:00", "Z"),
    "container": sys.argv[2],
    "startLsn": sys.argv[3],
    "endLsn": sys.argv[4],
    "lastArchivedWal": sys.argv[5],
    "baseBackupMs": prior_ms if sys.argv[7] == "sync" else int(sys.argv[6]),
    "walSyncMs": int(sys.argv[6]) if sys.argv[7] == "sync" else 0,
    "files": files,
}
tmp = out / "manifest.json.new"
with tmp.open("w", encoding="utf-8") as fh:
    os.chmod(tmp, 0o600)
    json.dump(manifest, fh, indent=2)
    fh.write("\n")
os.replace(tmp, manifest_path)
PY2
