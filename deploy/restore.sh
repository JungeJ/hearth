#!/usr/bin/env bash
# Restore a backup and verify.
# Usage: deploy/restore.sh data/backups/hearth-YYYY….db.gz
# The current DB is kept as data/hearth.db.pre-restore.<epoch> (deleted after 14 days, PRE_RESTORE_KEEP_DAYS). Optional: BASE_URL=https://hearth.… runs smoke.sh.
set -euo pipefail
source "$(dirname "${BASH_SOURCE[0]}")/lib.sh"

SRC="${1:?usage: restore.sh <backup.db.gz>}"
TMP="$(mktemp -d)"
trap 'rm -rf "${TMP}"' EXIT
gunzip -c "${SRC}" > "${TMP}/hearth.db"
DATA="${HEARTH_DIR}/data"
owner="$(stat -c '%u:%g' "${DATA}")"

echo ">> stopping ${SERVICE}"
dc stop "${SERVICE}"
if [[ -f "${DATA}/hearth.db" ]]; then
  keep="${DATA}/hearth.db.pre-restore.$(date +%s)"
  mv "${DATA}/hearth.db" "${keep}"
  echo ">> current DB kept as ${keep}"
fi
# The kept copy still holds everybody's data, including accounts deleted since: do not let them pile up.
# Pre-restore copies older than PRE_RESTORE_KEEP_DAYS (default 14) are deleted; the one just made stays.
find "${DATA}" -maxdepth 1 -name 'hearth.db.pre-restore.*' -type f -mtime "+${PRE_RESTORE_KEEP_DAYS:-14}" -delete 2>/dev/null || true
rm -f "${DATA}/hearth.db-wal" "${DATA}/hearth.db-shm"
install -m 600 "${TMP}/hearth.db" "${DATA}/hearth.db"
chown "${owner}" "${DATA}/hearth.db" 2>/dev/null || true
echo ">> starting ${SERVICE}"
dc start "${SERVICE}"
for _ in $(seq 1 30); do healthz && break; sleep 1; done
healthz || { echo "healthz failed after restore" >&2; exit 1; }
echo ">> healthz ok"
dc exec -T "${SERVICE}" hearthctl db stats --db /data/hearth.db || true
if [[ -n "${BASE_URL:-}" ]]; then
  BASE_URL="${BASE_URL}" COMPOSE_FILE="${COMPOSE_FILE}" "$(dirname "${BASH_SOURCE[0]}")/smoke.sh"
fi
