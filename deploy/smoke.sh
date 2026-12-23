#!/usr/bin/env bash
# Hearth post-deploy smoke test (plan Appendix B).
# Requires: curl, jq, openssl; websocat (https://github.com/vi/websocat) optional.
# Compose checks (service state, restart persistence, cleanup) run only when the docker daemon is reachable.
# Usage: BASE_URL=https://hearth.example.org deploy/smoke.sh [--insecure]
# Create your own account first (the first account becomes the server admin). Needs REGISTRATION=open.
set -uo pipefail
BASE_URL="${BASE_URL:-http://127.0.0.1:8080}"
API="${BASE_URL}/api/v1"
COMPOSE_FILE="${COMPOSE_FILE:-$(dirname "$0")/../docker-compose.yml}"
CURL=(curl -fsS --max-time 10)
[[ "${1:-}" == "--insecure" ]] && CURL=(curl -kfsS --max-time 10)
PASS=0; FAIL=0; TMP="$(mktemp -d)"; trap 'rm -rf "${TMP}"' EXIT

ok()   { PASS=$((PASS+1)); printf '  PASS  %s\n' "$*"; }
bad()  { FAIL=$((FAIL+1)); printf '  FAIL  %s\n' "$*"; }
check(){ if "$@" >/dev/null 2>&1; then ok "$*"; else bad "$*"; fi; }
suffix="$(date +%s)-$$"

req() { "${CURL[@]}" "$@"; }

echo "== Hearth smoke: ${BASE_URL}"

# 1. healthz
if req "${BASE_URL}/healthz" | jq -e '.status == "ok"' >/dev/null; then ok "healthz"; else bad "healthz"; fi

# 2. compose service states (only when docker is available locally)
if docker info >/dev/null 2>&1; then
  if docker compose -f "${COMPOSE_FILE}" ps --format json 2>/dev/null | grep -q '"hearth"'; then
    ok "compose has hearth service"
  else
    bad "compose ps"
  fi
fi

# 3. TLS certificate (skip for plain-HTTP local runs)
if [[ "${BASE_URL}" == https://* ]]; then
  host="${BASE_URL#https://}"; host="${host%%/*}"
  if echo | openssl s_client -servername "${host}" -connect "${host}:443" 2>/dev/null | openssl x509 -noout -checkend 1209600 >/dev/null 2>&1; then
    ok "TLS cert valid >14 days"
  else
    bad "TLS cert"
  fi
fi

# 4. Auth: two users, family, invite, join
ALICE="alice-${suffix}"; BOB="bob-${suffix}"
A_TOK=$(req -X POST "${API}/auth/register" -H 'Content-Type: application/json' \
  -d "{\"username\":\"${ALICE}\",\"password\":\"correct horse battery\",\"display_name\":\"Alice\"}" | jq -r '.access_token')
if [[ -n "${A_TOK}" && "${A_TOK}" != null ]]; then ok "register alice"; else bad "register alice"; exit 1; fi
B_TOK=$(req -X POST "${API}/auth/register" -H 'Content-Type: application/json' \
  -d "{\"username\":\"${BOB}\",\"password\":\"correct horse battery\",\"display_name\":\"Bob\"}" | jq -r '.access_token') || bad "register bob"

authA=(-H "Authorization: Bearer ${A_TOK}")
authB=(-H "Authorization: Bearer ${B_TOK}")

ME=$(req "${authA[@]}" "${API}/me") || bad "GET /me"
if echo "${ME}" | jq -e '.user.username' >/dev/null 2>&1; then ok "GET /me"; else bad "GET /me body"; fi

FAM=$(req -X POST "${authA[@]}" -H 'Content-Type: application/json' -d '{"name":"Smoke Family"}' "${API}/families")
FAM_ID=$(echo "${FAM}" | jq -r '.id'); [[ -n "${FAM_ID}" && "${FAM_ID}" != null ]] && ok "create family" || bad "create family"

INV=$(req -X POST "${authA[@]}" "${API}/families/${FAM_ID}/invite" | jq -r '.invite_code')
[[ -n "${INV}" && "${INV}" != null ]] && ok "invite code" || bad "invite code"

if req -X POST "${authB[@]}" -H 'Content-Type: application/json' -d "{\"invite_code\":\"${INV}\"}" "${API}/families/join" | jq -e '.id' >/dev/null 2>&1; then
  ok "bob joins family"
else bad "bob joins family"; fi

# 5. Ingest + last known
NOW=$(date +%s)
BATCH="{\"points\":[{\"lat\":52.3702,\"lon\":4.8952,\"accuracy_m\":12,\"recorded_at\":${NOW},\"source\":\"trip\",\"stationary\":false,\"idempotency_key\":\"smoke-a-${suffix}\"},{\"lat\":52.3712,\"lon\":4.8962,\"accuracy_m\":15,\"recorded_at\":$((NOW-60)),\"source\":\"trip\",\"stationary\":false,\"idempotency_key\":\"smoke-b-${suffix}\"}]}"
ING=$(req -X POST "${authB[@]}" -H 'Content-Type: application/json' -d "${BATCH}" "${API}/locations")
if echo "${ING}" | jq -e '.accepted >= 2' >/dev/null 2>&1; then ok "ingest batch"; else bad "ingest batch: ${ING}"; fi
# replay -> dedupe
ING2=$(req -X POST "${authB[@]}" -H 'Content-Type: application/json' -d "${BATCH}" "${API}/locations")
if echo "${ING2}" | jq -e '.deduped >= 2' >/dev/null 2>&1; then ok "idempotent replay deduped"; else bad "dedupe: ${ING2}"; fi

# Bob's uid for subsequent calls
BOB_UID=$(echo "${ME}" >/dev/null; req "${authB[@]}" "${API}/me" | jq -r '.user.id')
if req "${authA[@]}" "${API}/members/${BOB_UID}/location" | jq -e '.last_location.lat' >/dev/null 2>&1; then
  ok "last known location"
else bad "last known location"; fi

# 6. WebSocket update
if command -v websocat >/dev/null 2>&1; then
  TICKET=$(req -X POST "${authA[@]}" -H 'Content-Type: application/json' -d "{\"family_id\":\"${FAM_ID}\"}" "${API}/ws-ticket" | jq -r '.ticket')
  ( websocat -n1 "${BASE_URL/https/wss}/api/v1/ws?ticket=${TICKET}" > "${TMP}/ws.json" & echo $! > "${TMP}/ws.pid" ) 2>/dev/null || true
  sleep 1
  NOW2=$((NOW+5))
  req -X POST "${authB[@]}" -H 'Content-Type: application/json' \
    -d "{\"points\":[{\"lat\":52.3722,\"lon\":4.8972,\"accuracy_m\":10,\"recorded_at\":${NOW2},\"source\":\"trip\",\"stationary\":false,\"idempotency_key\":\"smoke-c-${suffix}\"}]}" \
    "${API}/locations" >/dev/null
  sleep 2
  kill "$(cat "${TMP}/ws.pid")" 2>/dev/null || true
  if grep -q 'snapshot' "${TMP}/ws.json" 2>/dev/null; then ok "ws snapshot + update"; else bad "ws (websocat: $(head -c 120 "${TMP}/ws.json" 2>/dev/null))"; fi
else
  echo "  SKIP  websocket (websocat not installed)"
fi

# 7. Places + enter event
PLACE=$(req -X POST "${authA[@]}" -H 'Content-Type: application/json' \
  -d '{"name":"Smoke Home","lat":52.3702,"lon":4.8952,"radius_m":100,"icon":"home"}' "${API}/families/${FAM_ID}/places")
PLACE_ID=$(echo "${PLACE}" | jq -r '.id')
NOW3=$((NOW+10))
req -X POST "${authB[@]}" -H 'Content-Type: application/json' \
  -d "{\"points\":[{\"lat\":52.3702,\"lon\":4.8952,\"accuracy_m\":8,\"recorded_at\":${NOW3},\"source\":\"trip\",\"stationary\":true,\"idempotency_key\":\"smoke-d-${suffix}\"}]}" \
  "${API}/locations" >/dev/null
if req "${authA[@]}" "${API}/families/${FAM_ID}/events?limit=20" | jq -e --arg p "${PLACE_ID}" '.entries[] | select(.kind=="place_enter" and .payload.place_id==$p)' >/dev/null 2>&1; then
  ok "place enter event"
else bad "place enter event"; fi

# 8. Ping flow
# Bob's location is seconds old, so the server answers "fresh" and queues nothing (no ping when the
# location is under 2 minutes old); an older location gives "accepted" and the heartbeat flag.
PING_STATUS=$(req -X POST "${authA[@]}" "${API}/members/${BOB_UID}/ping" | jq -r '.status // empty' 2>/dev/null)
if [ -n "${PING_STATUS}" ]; then ok "ping answered (${PING_STATUS})"; else bad "ping answered"; fi
HB=$(req -X POST "${authB[@]}" -H 'Content-Type: application/json' -d '{"battery_pct":42,"battery_charging":false,"app_version":"smoke"}' "${API}/me/heartbeat")
WANT_PING=false; [ "${PING_STATUS}" = "accepted" ] && WANT_PING=true
if echo "${HB}" | jq -e --argjson w "${WANT_PING}" '.ping_requested == $w' >/dev/null 2>&1; then ok "heartbeat ping flag matches (${WANT_PING})"; else bad "heartbeat ping flag: ${HB}"; fi

# 9. Persistence across restart (only when compose available)
if docker info >/dev/null 2>&1; then
  docker compose -f "${COMPOSE_FILE}" restart hearth >/dev/null 2>&1 || true
  for i in $(seq 1 30); do req "${BASE_URL}/healthz" >/dev/null 2>&1 && break; sleep 1; done
  if req "${authA[@]}" "${API}/members/${BOB_UID}/location" | jq -e '.last_location.lat' >/dev/null 2>&1; then
    ok "data persists after restart"
  else bad "persistence after restart"; fi
fi

# 11. Avatar roundtrip (tiny valid PNG generated inline)
python3 - "$TMP/avatar.png" <<'PY'
import sys, zlib, struct
def chunk(t, d):
    c = struct.pack('>I', len(d)) + t + d
    return c + struct.pack('>I', zlib.crc32(t + d) & 0xffffffff)
w=h=256
raw = b''.join(b'\x00' + b'\xe8\x70\x3a' * w for _ in range(h))
png = b'\x89PNG\r\n\x1a\n' + chunk(b'IHDR', struct.pack('>IIBBBBB', w, h, 8, 2, 0, 0, 0)) + chunk(b'IDAT', zlib.compress(raw)) + chunk(b'IEND', b'')
open(sys.argv[1], 'wb').write(png)
PY
if req -X PUT -H "Authorization: Bearer ${A_TOK}" -H 'Content-Type: image/png' --data-binary "@${TMP}/avatar.png" "${API}/me/avatar" >/dev/null 2>&1; then
  ok "avatar upload"
else bad "avatar upload"; fi
A_UID=$(req "${authA[@]}" "${API}/me" | jq -r '.user.id')
if req "${authA[@]}" -o /dev/null -w '%{http_code}' "${API}/avatars/${A_UID}" | grep -q 200; then
  ok "avatar served"; else bad "avatar served"; fi

# 12. Web app served
if req "${BASE_URL}/app/" -o /dev/null -w '%{http_code}' 2>/dev/null | grep -q '200\|301\|302'; then
  ok "web app /app served"
else bad "web app /app"; fi
if req "${BASE_URL}/app/manifest.webmanifest" | jq -e '.start_url == "/app"' >/dev/null 2>&1; then
  ok "PWA manifest"
else bad "PWA manifest"; fi
if req "${BASE_URL}/app/sw.js" -o /dev/null -w '%{http_code}' 2>/dev/null | grep -q 200; then
  ok "service worker served"
else bad "service worker"; fi

# 12b. OwnTracks ingest with a per-device token
OT=$(req -X POST "${authB[@]}" -H 'Content-Type: application/json' -d '{"platform":"android","label":"smoke"}' "${API}/me/device-tokens")
OT_TOK=$(echo "${OT}" | jq -r '.token // empty'); OT_ID=$(echo "${OT}" | jq -r '.device_token.id // empty')
if [[ -n "${OT_TOK}" ]]; then
  ok "OwnTracks device token issued"
  OT_TST=$(date +%s)
  if req -u "${BOB}:${OT_TOK}" -H 'Content-Type: application/json' \
      -d "{\"_type\":\"location\",\"lat\":52.0907,\"lon\":5.1214,\"acc\":12,\"tst\":${OT_TST},\"batt\":77,\"t\":\"u\"}" \
      "${API}/owntracks" | jq -e 'type=="array"' >/dev/null 2>&1; then
    ok "OwnTracks location accepted"
  else bad "OwnTracks location"; fi
  if curl -ksS --max-time 10 -o /dev/null -w '%{http_code}' -u "${BOB}:wrong-token" -d '{}' "${API}/owntracks" 2>/dev/null | grep -q 401; then
    ok "OwnTracks rejects a bad token"
  else bad "OwnTracks bad-token rejection"; fi
  # Change the tracking preset; the next post carries a setConfiguration
  if [[ -n "${OT_ID}" ]] && req -X PUT "${authB[@]}" -H 'Content-Type: application/json' -d '{"preset":"battery"}' \
      "${API}/me/device-tokens/${OT_ID}/settings" | jq -e '.status.state=="pending"' >/dev/null 2>&1 \
    && req -u "${BOB}:${OT_TOK}" -H 'Content-Type: application/json' \
      -d "{\"_type\":\"location\",\"lat\":52.0907,\"lon\":5.1214,\"acc\":12,\"tst\":${OT_TST},\"t\":\"u\"}" \
      "${API}/owntracks" | jq -e 'any(.[]; .action=="setConfiguration" and .configuration.locatorDisplacement==500)' >/dev/null 2>&1; then
    ok "OwnTracks tracking preset delivered as setConfiguration"
  else bad "OwnTracks tracking preset"; fi
  [[ -n "${OT_ID}" ]] && req -X DELETE "${authB[@]}" "${API}/me/device-tokens/${OT_ID}" >/dev/null 2>&1 || true
else bad "OwnTracks device token: ${OT}"; fi

# 12b. Private map (optional): only when the owner generated a map file
if req "${BASE_URL}/api/v1/config" | jq -e '.private_map.available == true' >/dev/null 2>&1; then
  if [[ "$(curl -ksS --max-time 10 -o /dev/null -w '%{http_code}' "${BASE_URL}/map/private/tiles.json")" == 401 ]]; then
    ok "private map requires sign-in"; else bad "private map tiles.json without auth"; fi
  if req "${authA[@]}" "${BASE_URL}/map/private/tiles.json" | jq -e '.tilejson == "3.0.0" and (.tiles | length) > 0' >/dev/null 2>&1; then
    ok "private map tiles.json (authenticated)"; else bad "private map tiles.json"; fi
else
  echo "  SKIP  private map (no maps/private.pmtiles on the server)"
fi

# 13. Cleanup (best effort)
if docker info >/dev/null 2>&1; then
  docker compose -f "${COMPOSE_FILE}" exec -T hearth hearthctl admin delete-user --username "${ALICE}" >/dev/null 2>&1 || true
  docker compose -f "${COMPOSE_FILE}" exec -T hearth hearthctl admin delete-user --username "${BOB}" >/dev/null 2>&1 || true
fi

echo "---------------------------------------------"
echo "PASS=${PASS} FAIL=${FAIL}"
[[ ${FAIL} -eq 0 ]] && echo "ALL SMOKE TESTS PASSED" || { echo "SMOKE FAILURES"; exit 1; }
