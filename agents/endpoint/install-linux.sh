#!/usr/bin/env bash
# Install the authenticated inventory agent on a systemd Linux host.
set -euo pipefail
set +x
umask 077
if [[ $EUID -ne 0 || $# -ne 2 ]]; then
  echo "Usage: sudo bash install-linux.sh /path/to/reforge-agent EXPECTED_SHA256" >&2
  exit 2
fi
source_binary=$1
expected=$2
[[ -f "$source_binary" && "$expected" =~ ^[[:xdigit:]]{64}$ ]] || { echo "A binary and its verified SHA-256 are required" >&2; exit 2; }
[[ "$(sha256sum -- "$source_binary" | cut -d' ' -f1)" == "${expected,,}" ]] || { echo "Binary checksum mismatch" >&2; exit 1; }
command -v systemctl >/dev/null
[[ -d /run/systemd/system ]] || { echo "A running systemd instance is required" >&2; exit 1; }
account=reforge-agent
state=/var/lib/reforge-agent
binary=/usr/local/bin/reforge-agent
unit=/etc/systemd/system/reforge-agent.service
config="$state/config.json"
for path in "$state" "$binary" "$unit" "$config"; do
  [[ ! -L "$path" ]] || { echo "Refusing symbolic link: $path" >&2; exit 1; }
done
if [[ -e "$binary" ]] && ! cmp -s -- "$source_binary" "$binary"; then
  echo "A different agent binary exists. Review the upgrade manually." >&2
  exit 1
fi
if ! getent passwd "$account" >/dev/null; then
  useradd --system --user-group --no-create-home --home-dir "$state" --shell /usr/sbin/nologin "$account"
fi
[[ "$(id -u "$account")" != 0 ]] || { echo "Agent account must not be root" >&2; exit 1; }
group=$(id -gn "$account")
install -d -m 0700 -o "$account" -g "$group" "$state"
if [[ ! -e "$binary" ]]; then
  install -m 0755 -o root -g root -- "$source_binary" "$binary"
fi
tmp=$(mktemp)
trap 'rm -f -- "$tmp"; unset REFORGE_ENROLLMENT_TOKEN' EXIT
cat >"$tmp" <<'UNIT'
[Unit]
Description=ReForge authenticated endpoint inventory agent
Wants=network-online.target
After=network-online.target
[Service]
Type=simple
User=reforge-agent
ExecStart=/usr/local/bin/reforge-agent run /var/lib/reforge-agent/config.json
Restart=on-failure
RestartPreventExitStatus=3
RestartSec=60
NoNewPrivileges=true
PrivateTmp=true
ProtectSystem=strict
ProtectHome=true
ProtectKernelTunables=true
ProtectKernelModules=true
ProtectControlGroups=true
CapabilityBoundingSet=
RestrictSUIDSGID=true
UMask=0077
[Install]
WantedBy=multi-user.target
UNIT
if [[ -e "$unit" ]] && ! cmp -s -- "$tmp" "$unit"; then
  echo "A different service unit exists; review it before installing." >&2
  exit 1
fi
if [[ ! -e "$config" ]]; then
  read -r -p "Trusted ReForge HTTPS origin: " REFORGE_SERVER </dev/tty
  read -r -s -p "One-use enrollment token: " REFORGE_ENROLLMENT_TOKEN </dev/tty
  printf '\n' >/dev/tty
  export REFORGE_SERVER REFORGE_ENROLLMENT_TOKEN
  runuser -u "$account" -- "$binary" enroll "$config"
  unset REFORGE_ENROLLMENT_TOKEN
else
  [[ -f "$config" && "$(stat -c '%u:%a' -- "$config")" == "$(id -u "$account"):600" ]] || { echo "Existing configuration is not a private agent-owned file" >&2; exit 1; }
fi
install -m 0644 -o root -g root -- "$tmp" "$unit"
systemctl daemon-reload
systemctl enable --now reforge-agent.service
systemctl is-active --quiet reforge-agent.service
echo "Agent service installed. Confirm the first inventory check-in in ReForge."
