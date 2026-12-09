#!/usr/bin/env bash
# Source from install.sh; no service or credential changes when sourced.
reforge_management_ip() {
  ip -4 route get 1.1.1.1 2>/dev/null | awk '{for(i=1;i<NF;i++)if($i=="src"){print $(i+1);exit}}'
}
reforge_select_port() {
  local port="$1" owned="$2" sockets published
  [[ "$port" =~ ^[1-9][0-9]{3,4}$ ]] && (( port>=1024 && port<=65535 )) || return 1
  if [[ "$owned" =~ :$port$ ]]; then printf '%s\n' "$port"; return; fi
  published="$(docker ps --format '{{.Ports}}')" || return 1
  while :; do
    sockets="$(ss -H -ltn "sport = :$port")" || return 1
    if [[ -z "$sockets" ]] && ! grep -Eq ":$port->" <<<"$published"; then
      printf '%s\n' "$port";return
    fi
    ((port<65535)) || { echo "No free ReForge web port found" >&2; return 1; }
    port=$((port+1))
  done
}
reforge_prepare_tls() (
  set -Eeuo pipefail
  umask 077
  local dir="$1" ip="$2" temp
  [[ "$ip" =~ ^[0-9]{1,3}(\.[0-9]{1,3}){3}$ ]] || { echo "Management IPv4 address required for TLS" >&2;exit 1; }
  [[ ! -L "$dir" ]] || { echo "Refusing symlinked TLS directory" >&2;exit 1; }
  install -d -m 0750 -o root -g 101 "$dir"
  for path in "$dir/server.key" "$dir/server.crt"; do
    [[ ! -L "$path" ]] && { [[ ! -e "$path" ]] || [[ -f "$path" && "$(stat -c %h "$path")" == 1 ]]; } || { echo "Unsafe TLS file path" >&2;exit 1; }
  done
  if [[ ! -e "$dir/server.key" && ! -e "$dir/server.crt" ]]; then
    temp="$(mktemp -d "$dir/.generate.XXXXXX")"
    trap 'rm -f "$temp/server.key" "$temp/server.crt";rmdir "$temp"' EXIT
    openssl req -x509 -newkey rsa:3072 -nodes -sha256 -days 397 \
      -subj "/CN=ReForge Local HTTPS" -addext "subjectAltName=IP:$ip,IP:127.0.0.1,DNS:localhost" \
      -addext "basicConstraints=critical,CA:FALSE" -addext "extendedKeyUsage=serverAuth" \
      -keyout "$temp/server.key" -out "$temp/server.crt" >/dev/null 2>&1
    chown root:101 "$temp/server.key" "$temp/server.crt"
    chmod 0640 "$temp/server.key" "$temp/server.crt"
    mv -n "$temp/server.key" "$dir/server.key"
    mv -n "$temp/server.crt" "$dir/server.crt"
  fi
  [[ -s "$dir/server.key" && -s "$dir/server.crt" ]] || { echo "Incomplete TLS identity; restore the certificate and key" >&2;exit 1; }
  [[ "$(openssl pkey -in "$dir/server.key" -pubout)" == "$(openssl x509 -in "$dir/server.crt" -pubkey -noout)" ]] || { echo "TLS key and certificate mismatch" >&2;exit 1; }
  openssl x509 -in "$dir/server.crt" -checkend 86400 -noout || { echo "TLS certificate expired or about to expire; renew before starting" >&2;exit 1; }
  if [[ -n "${REFORGE_TLS_HEALTH_NAME:-}" ]]; then
    openssl x509 -in "$dir/server.crt" -checkhost "$REFORGE_TLS_HEALTH_NAME" -noout | grep -q "does match certificate"
  else
    openssl x509 -in "$dir/server.crt" -checkip "$ip" -noout | grep -q "does match certificate"
  fi
  chown root:101 "$dir/server.key" "$dir/server.crt"
  chmod 0640 "$dir/server.key" "$dir/server.crt"
)
