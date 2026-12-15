#!/bin/bash
# Lets the Margo Playground UI switch the deployment mode (standalone <-> flightctl).
#
#   deploy/mode-switch.sh [install]   install the host-side helper (deploy/up.sh does this)
#   deploy/mode-switch.sh remove      remove it (the UI then shows the switch as unavailable)
#   deploy/mode-switch.sh status      show the helper state and the last switch
#
# The UI asks the gateway (POST /wfm/v1/mode-switch); the gateway drops a request file into
# its data directory; the systemd path unit margo-mode-switch.path starts
# margo-mode-switch.service, which runs deploy/margo-switch-mode.sh
# (deploy/uninstall.sh, then deploy/up.sh in the requested mode).
set -euo pipefail
source "$(dirname "$0")/env.sh"
LIBEXEC=/usr/local/libexec/margo-mode-switch
ENVF=/etc/margo-mode-switch.env
D="${STATE_DIR}/margo/data/mode-switch"

case "${1:-install}" in
  install)
    # a running switch reinstalls nothing (deploy/up.sh is called from it)
    [ "${MARGO_MODE_SWITCH_RUNNING:-}" = 1 ] && exit 0
    sudo install -D -m 755 "$(dirname "$0")/margo-switch-mode.sh" "$LIBEXEC/switch-mode.sh"
    echo "MARGO_ROOT=$MARGO_ROOT" | sudo tee "$ENVF" >/dev/null
    sudo mkdir -p "$D"
    sudo tee /etc/systemd/system/margo-mode-switch.path >/dev/null <<U
[Unit]
Description=Margo demo: deployment mode switch requests from the UI

[Path]
PathExists=$D/request.json
Unit=margo-mode-switch.service

[Install]
WantedBy=multi-user.target
U
    sudo tee /etc/systemd/system/margo-mode-switch.service >/dev/null <<U
[Unit]
Description=Margo demo: switch the deployment mode
After=margo-demo.service

[Service]
Type=oneshot
ExecStart=$LIBEXEC/switch-mode.sh
# the containers started by deploy/up.sh outlive the script
KillMode=process
TimeoutStartSec=90min
U
    sudo restorecon -R "$LIBEXEC" "$ENVF" /etc/systemd/system/margo-mode-switch.* 2>/dev/null || true
    sudo systemctl daemon-reload
    sudo systemctl enable -q --now margo-mode-switch.path
    sudo touch "$D/helper-installed"
    log "UI mode switch enabled (margo-mode-switch.path)"
    ;;
  remove)
    sudo systemctl disable -q --now margo-mode-switch.path 2>/dev/null || true
    sudo rm -f /etc/systemd/system/margo-mode-switch.path /etc/systemd/system/margo-mode-switch.service "$ENVF" "$D/helper-installed"
    sudo rm -rf "$LIBEXEC"
    sudo systemctl daemon-reload
    log "UI mode switch removed"
    ;;
  status)
    systemctl is-enabled margo-mode-switch.path 2>/dev/null || true
    sudo cat "$D/status.json" 2>/dev/null && echo || true
    sudo tail -20 "$D/log.txt" 2>/dev/null || true
    ;;
  *) sed -n '2,11p' "$0"; exit 1 ;;
esac
