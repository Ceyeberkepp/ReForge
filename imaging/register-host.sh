#!/usr/bin/env bash
set -Eeuo pipefail

API="${REFORGE_API_URL:?Set REFORGE_API_URL}"
IFACE="${REFORGE_IFACE:-$(ip route show default | awk '/default/ {print $5; exit}')}"
MAC="$(cat "/sys/class/net/${IFACE}/address")"
SERIAL="$(cat /sys/class/dmi/id/product_serial 2>/dev/null || true)"
MFG="$(cat /sys/class/dmi/id/sys_vendor 2>/dev/null || true)"
MODEL="$(cat /sys/class/dmi/id/product_name 2>/dev/null || true)"

PAYLOAD="$(python3 - "$MAC" "$SERIAL" "$MFG" "$MODEL" <<'PY'
import json
import sys
print(json.dumps({
  "mac_address": sys.argv[1],
  "serial_number": sys.argv[2],
  "manufacturer": sys.argv[3],
  "model": sys.argv[4]
}))
PY
)"
curl -fsS -X POST "${API}/api/hosts/register" -H 'Content-Type: application/json' --data-binary "$PAYLOAD"
echo
