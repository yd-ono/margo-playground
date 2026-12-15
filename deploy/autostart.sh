#!/bin/bash
# Starts the Margo demo automatically when the host boots (systemd unit margo-demo.service).
#
#   deploy/autostart.sh [enable]       install + enable for the installed mode
#                                      (default flightctl when no mode is recorded)
#   deploy/autostart.sh enable --mode standalone|flightctl
#   deploy/autostart.sh enable --no-vms   start only the containers, not the edge VMs
#   deploy/autostart.sh disable        disable + remove the unit
#   deploy/autostart.sh status         show the unit state and the last boot log
#
# deploy/up.sh runs "enable"; deploy/uninstall.sh and deploy/down.sh run "disable".
set -euo pipefail
source "$(dirname "$0")/env.sh"
UNIT=margo-demo.service
LIBEXEC=/usr/local/libexec/margo-demo
CONF=/etc/margo-demo

ACTION=${1:-enable}; [ $# -gt 0 ] && shift
MODE="${INSTALLED_MODE:-flightctl}"; VMS=true
while [ $# -gt 0 ]; do
  case $1 in
    --mode) MODE=$2; shift ;;
    --no-vms) VMS=false ;;
    *) sed -n '2,11p' "$0"; exit 1 ;;
  esac
  shift
done

case "$ACTION" in
  enable)
    case "$MODE" in standalone|flightctl) ;; *) echo "unknown mode $MODE" >&2; exit 1 ;; esac
    # zero-touch VMs (MARGO_ZTP_VMS) onboard only in standalone mode: do not boot them in flightctl mode
    SKIP=""
    if [ "$MODE" = flightctl ]; then
      for spec in "${MARGO_ZTP_VMS[@]}"; do SKIP+="margo-${spec%% *} "; done
    fi
    sudo install -D -m 755 "$(dirname "$0")/margo-autostart.sh" "$LIBEXEC/start.sh"
    sudo mkdir -p "$CONF"
    sudo tee "$CONF/autostart.env" >/dev/null <<E
MARGO_MODE=$MODE
EDGE_NET=$EDGE_NET
EDGE_BRIDGE=$EDGE_BRIDGE
PORT_GW_ADMIN=$PORT_GW_ADMIN
START_VMS=$VMS
SKIP_VMS="$SKIP"
E
    sudo tee /etc/systemd/system/$UNIT >/dev/null <<U
[Unit]
Description=Margo demo (control-plane containers and edge VMs)
Wants=network-online.target virtqemud.socket virtnetworkd.socket
After=network-online.target firewalld.service libvirtd.service virtqemud.socket virtnetworkd.socket

[Service]
Type=oneshot
RemainAfterExit=yes
ExecStart=$LIBEXEC/start.sh
# containers (conmon) and VMs started here outlive the script: never kill them as unit processes
KillMode=process
ExecStop=$LIBEXEC/start.sh stop
TimeoutStartSec=15min
TimeoutStopSec=5min

[Install]
WantedBy=multi-user.target
U
    sudo restorecon -R "$LIBEXEC" "$CONF" /etc/systemd/system/$UNIT 2>/dev/null || true
    # VMs are started by the unit after the servers, not by libvirt directly
    for d in $(sudo virsh list --all --name | grep '^margo-' || true); do
      sudo virsh autostart --disable "$d" >/dev/null 2>&1 || true
    done
    sudo systemctl daemon-reload
    sudo systemctl enable -q "$UNIT"
    log "autostart enabled ($MODE mode$($VMS || echo ', containers only')): $UNIT"
    ;;
  disable)
    sudo systemctl disable -q "$UNIT" 2>/dev/null || true
    sudo rm -f /etc/systemd/system/$UNIT
    sudo rm -rf "$LIBEXEC" "$CONF"
    sudo systemctl daemon-reload
    log "autostart disabled"
    ;;
  status)
    systemctl is-enabled "$UNIT" 2>/dev/null || true
    sudo cat "$CONF/autostart.env" 2>/dev/null || true
    sudo journalctl -b -u "$UNIT" --no-pager -o short-iso 2>/dev/null | grep -E 'margo-autostart|systemd\[1\]' | tail -40 || true
    ;;
  *) sed -n '2,11p' "$0"; exit 1 ;;
esac
