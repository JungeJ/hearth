# Shared helpers for backup.sh / restore.sh / watchdog.sh (sourced, not executed).
#
# HEARTH_DIR  directory holding docker-compose.yml, .env and data/ (default: the repository root)
# SERVICE     compose service name of the server (default: hearth)

HEARTH_DIR="${HEARTH_DIR:-$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)}"
COMPOSE_FILE="${COMPOSE_FILE:-${HEARTH_DIR}/docker-compose.yml}"
[[ -f "${COMPOSE_FILE}" ]] || { echo "no compose file at ${COMPOSE_FILE} (set HEARTH_DIR)" >&2; exit 2; }

dc() { docker compose --project-directory "${HEARTH_DIR}" -f "${COMPOSE_FILE}" "$@"; }

SERVICE="${SERVICE:-hearth}"

# healthz from inside the container: works whether or not port 8080 is published on the host.
healthz() { dc exec -T "${SERVICE}" wget -qO- -T 5 http://127.0.0.1:8080/healthz 2>/dev/null | grep -q '"ok"'; }
