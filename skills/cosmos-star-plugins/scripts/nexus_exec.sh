#!/usr/bin/env bash
set -euo pipefail

# Safely fetch nexus_admin_token from Cosmos-Star Dapr SecretStore (cosmos-secrets)
# into memory only, then execute `cosmos-cli nexus "$@"`.
# Never prints the secret value and does not persist credentials to ~/.config.

SECRET_KEY="${NEXUS_SECRET_KEY:-nexus_admin_token}"
NEXUS_SERVER="${NEXUS_URL:-${NEXUS_SERVER:-https://domour.space/nexus}}"
CORE_DAPR_ADDR="${COSMOS_CORE_DAPR_ADDR:-http://192.168.50.189:3500}"
CLI_TIMEOUT="${COSMOS_CLI_TIMEOUT:-30s}"

CANDIDATE_DAPR_ADDRS=()
if [ -n "${COSMOS_DAPR_ADDR:-}" ]; then
  CANDIDATE_DAPR_ADDRS+=("${COSMOS_DAPR_ADDR%/}")
else
  CANDIDATE_DAPR_ADDRS+=("http://localhost:3500" "${CORE_DAPR_ADDR%/}")
fi

fetch_token() {
  local base="$1"
  local body
  body=$(curl -sSf --max-time 5 "${base}/v1.0/secrets/cosmos-secrets/${SECRET_KEY}" 2>/dev/null) || return 1
  SECRET_KEY="$SECRET_KEY" python3 -c '
import json, os, sys
key = os.environ["SECRET_KEY"]
data = json.load(sys.stdin)
val = str(data.get(key, "")).strip()
if not val:
    sys.exit(1)
sys.stdout.write(val)
' <<<"$body"
}

TOK=""
USED_ADDR=""
for addr in "${CANDIDATE_DAPR_ADDRS[@]}"; do
  if TOK=$(fetch_token "$addr"); then
    USED_ADDR="$addr"
    break
  fi
done

if [ -z "$TOK" ]; then
  echo "error: failed to fetch secret '${SECRET_KEY}' from cosmos-secrets (${CANDIDATE_DAPR_ADDRS[*]})" >&2
  exit 1
fi

TMPHOME=$(mktemp -d)
trap 'rm -rf "$TMPHOME"' EXIT
mkdir -p "$TMPHOME/.config/cosmos-nexus"
printf '{"server":"%s","role":"admin"}\n' "$NEXUS_SERVER" > "$TMPHOME/.config/cosmos-nexus/config.json"

echo "[cosmos-cluster-ops] fetched '${SECRET_KEY}' from ${USED_ADDR} (len=${#TOK})" >&2
exec env HOME="$TMPHOME" NEXUS_TOKEN="$TOK" NEXUS_URL="$NEXUS_SERVER" cosmos-cli --timeout "$CLI_TIMEOUT" nexus "$@"
