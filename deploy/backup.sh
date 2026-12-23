#!/usr/bin/env bash
# Nightly online backup: consistent SQLite copy via `hearthctl db backup`, gzip, KEEP-day rotation,
# plus a config tarball (docker-compose.yml, .env — so it is chmod 600).
#
# Usage: deploy/backup.sh      (run as a user that may use docker)
# Backups land in ${HEARTH_DIR}/data/backups (the container's /data/backups).
set -euo pipefail
source "$(dirname "${BASH_SOURCE[0]}")/lib.sh"

KEEP="${KEEP:-14}"
STAMP="$(date -u +%Y%m%dT%H%M%SZ)"
BACKUP_DIR="${HEARTH_DIR}/data/backups"

dc exec -T "${SERVICE}" mkdir -p /data/backups
dc exec -T "${SERVICE}" hearthctl db backup --db /data/hearth.db --out "/data/backups/hearth-${STAMP}.db"

f="${BACKUP_DIR}/hearth-${STAMP}.db"
[[ -f "$f" ]] || { echo "backup file missing at $f; aborting" >&2; exit 1; }
gzip -f "$f"
chmod 600 "$f.gz"

files=(docker-compose.yml .env)
(umask 077; tar -czf "${BACKUP_DIR}/config-${STAMP}.tgz" -C "${HEARTH_DIR}" "${files[@]}" 2>/dev/null || true)

find "${BACKUP_DIR}" -name 'hearth-*.db.gz' -mtime "+${KEEP}" -delete
find "${BACKUP_DIR}" -name 'config-*.tgz' -mtime "+${KEEP}" -delete

echo "backup ok: $f.gz"
