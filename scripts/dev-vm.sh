#!/usr/bin/env bash
# Start/stop the NAS stack on an OMV8 VM in real PAM mode (no dev authentication).
#
# Usage (on the VM, as root):
#   sudo ./scripts/dev-vm.sh          # start helper + core + all data modules
#   sudo ./scripts/dev-vm.sh stop     # stop everything and clean stale sockets
#   sudo ./scripts/dev-vm.sh status   # show port, sockets and core log
#
# Only nas-core listens on TCP (0.0.0.0:9100); all modules talk over Unix sockets.
# Frontend dev server stays on the developer machine (pnpm run dev -> Vite proxy).
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
HELPER="/usr/libexec/nas/nas-auth-helper"
LOG_DIR="${NAS_LOG_DIR:-/tmp}"
MODULES=(network storage activity files transfers integrations)

die() { printf 'dev-vm: %s\n' "$*" >&2; exit 1; }

stop() {
  pkill -x nas-core 2>/dev/null || true
  pkill -x nas-module 2>/dev/null || true
  pkill -x nas-auth-helper 2>/dev/null || true
  sleep 1
  rm -f /run/nas-*/api.sock /run/nas-auth/auth.sock
}

status() {
  printf '=== nas-core (porta 9100) ===\n'
  ss -tlnp 2>/dev/null | grep 9100 || printf 'porta 9100 livre\n'
  printf '=== sockets ===\n'
  ls -la /run/nas-*/api.sock /run/nas-auth/auth.sock 2>/dev/null || printf 'nenhum socket\n'
  printf '=== log do core ===\n'
  tail -5 "$LOG_DIR/nas-core.log" 2>/dev/null || true
}

prepare() {
  [[ "$(id -u)" -eq 0 ]] || die "execute como root: sudo ./scripts/dev-vm.sh"
  command -v go >/dev/null 2>&1 || die "Go 1.23+ nao encontrado no PATH"

  mkdir -p /etc/nas/modules.d /usr/libexec/nas /run/nas-auth /run/nas-core /var/lib/nas-core

  # Defaults de configuracao e stack PAM (so copia se ainda nao existirem)
  if [[ ! -f /etc/nas/branding.json ]]; then
    cp -f "$ROOT"/deploy/etc/*.json /etc/nas/
  fi
  if [[ -z "$(ls -A /etc/nas/modules.d 2>/dev/null)" ]]; then
    cp -f "$ROOT"/deploy/etc/modules.d/*.json /etc/nas/modules.d/
  fi
  if [[ ! -f /etc/pam.d/relieve ]]; then
    cp -f "$ROOT"/deploy/pam/relieve /etc/pam.d/relieve
  fi
  if [[ ! -x "$HELPER" ]]; then
    make -C "$ROOT/cmd/nas-auth-helper" BIN="$HELPER" >/dev/null
  fi
}

start() {
  prepare
  stop

  # Helper PAM: unico processo root da stack
  nohup "$HELPER" /run/nas-auth/auth.sock \
    > "$LOG_DIR/nas-auth-helper.log" 2>&1 < /dev/null &

  # Gateway em modo real (PAM), forcando NAS_AUTH_MODE=helper mesmo que o shell
  # tenha alguma variavel de dev exportada
  NAS_AUTH_MODE=helper \
  NAS_LISTEN="${NAS_LISTEN:-0.0.0.0:9100}" \
    nohup go run ./cmd/nas-core > "$LOG_DIR/nas-core.log" 2>&1 < /dev/null &

  # Modulos de dados (dados reais do OMV via /etc/nas e /proc)
  for m in "${MODULES[@]}"; do
    mkdir -p "/var/lib/nas-$m" "/run/nas-$m"
    NAS_ETC_DIR=/etc/nas NAS_RUN_DIR=/run NAS_EVENTS_SOCKET=/run/nas-core/events.sock \
      nohup go run ./cmd/nas-module serve "$m" \
        > "$LOG_DIR/nas-$m.log" 2>&1 < /dev/null &
  done

  # Aguarda o core ficar pronto (go run compila na primeira execucao)
  local i=0
  while (( i < 40 )); do
    if grep -q 'nas-core listening' "$LOG_DIR/nas-core.log" 2>/dev/null; then
      break
    fi
    sleep 1
    ((i++))
  done

  status
  printf '\nNAS pronto em modo real (PAM). Login: usuario/senha do OMV.\n'
  printf 'Frontend: na sua maquina rode "cd web && pnpm run dev" e abra http://localhost:5173/nas/\n'
  printf 'Encerrar: sudo ./scripts/dev-vm.sh stop\n'
}

case "${1:-start}" in
  start)  cd "$ROOT" && start ;;
  stop)   stop ;;
  status) status ;;
  *)      die "uso: $0 [start|stop|status]" ;;
esac
