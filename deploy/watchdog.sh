#!/usr/bin/env bash
# Healthz watchdog for cron (every 5 min). Alerts once when Hearth goes unhealthy and once when it
# recovers — no repeat spam. Docker's `restart: unless-stopped` handles crashes; this catches the rest
# (stuck DB, container stopped, compose down).
#
# Usage: NTFY_URL=https://ntfy.sh/<secret-topic> deploy/watchdog.sh
# Without NTFY_URL the alert goes to stderr (cron mails it if MAILTO is set).
set -uo pipefail
source "$(dirname "${BASH_SOURCE[0]}")/lib.sh"

STATE="${HEARTH_DIR}/data/.watchdog-down"
alert() {
  if [[ -n "${NTFY_URL:-}" ]]; then
    curl -fsS --max-time 10 -H "Title: Hearth" -d "$1" "${NTFY_URL}" >/dev/null || echo "$1" >&2
  else
    echo "$1" >&2
  fi
}

ok=0
for _ in 1 2 3; do healthz && { ok=1; break; }; sleep 10; done

if [[ $ok -eq 1 ]]; then
  if [[ -f "${STATE}" ]]; then rm -f "${STATE}"; alert "Hearth is healthy again ($(hostname))."; fi
else
  if [[ ! -f "${STATE}" ]]; then
    date -u +%FT%TZ > "${STATE}" 2>/dev/null || true
    alert "Hearth healthz failing on $(hostname) — check: docker compose -f ${COMPOSE_FILE} logs --tail 50 ${SERVICE}"
  fi
  exit 1
fi
