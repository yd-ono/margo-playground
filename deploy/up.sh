#!/bin/bash
# One-shot bring-up of the whole Margo demo system.
#   deploy/up.sh                       standalone mode (default): Margo only
#   MARGO_MODE=flightctl deploy/up.sh  Margo gateway on top of flightctl
# To switch modes, run deploy/uninstall.sh first.
# The demo is registered to start at boot (deploy/autostart.sh; disable with deploy/autostart.sh disable),
# and the mode can then be switched from the UI (deploy/mode-switch.sh). Container devices
# (deploy/container-devices.sh) that exist are powered on again and onboard in this mode.
set -euo pipefail
D="$(dirname "$0")"
source "$D/env.sh"
case "$MARGO_MODE" in standalone|flightctl) ;; *) echo "MARGO_MODE must be standalone or flightctl" >&2; exit 1 ;; esac
if [ -n "$INSTALLED_MODE" ] && [ "$INSTALLED_MODE" != "$MARGO_MODE" ]; then
  echo "The $INSTALLED_MODE mode is installed. Run deploy/uninstall.sh first, then MARGO_MODE=$MARGO_MODE deploy/up.sh" >&2
  exit 1
fi
log "deployment mode: $MARGO_MODE"
"$D/10-networks.sh"
[ "$MARGO_MODE" = flightctl ] && "$D/20-flightctl.sh"
"$D/30-margo.sh"
echo "$MARGO_MODE" | sudo tee "${STATE_DIR}/mode" >/dev/null
"$D/50-edge-vms.sh" "$@"
[ "$MARGO_MODE" = standalone ] && "$D/60-standalone-devices.sh" "$@"
"$D/autostart.sh" enable --mode "$MARGO_MODE"   # start again after a host reboot
"$D/mode-switch.sh" install                      # let the UI switch the mode
"$D/container-devices.sh" helper install         # let the UI add container devices (zero-touch onboarding)
"$D/container-devices.sh" restore                # container devices onboard again in this mode
log "Demo ready ($MARGO_MODE mode). Open http://$(hostname -I | awk '{print $1}'):${PORT_UI}"
