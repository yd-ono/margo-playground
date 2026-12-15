#!/bin/bash
# Boot-time start of the Margo demo (run by margo-demo.service as root).
# Installed to /usr/local/libexec/margo-demo/ by deploy/autostart.sh; settings come from
# /etc/margo-demo/autostart.env. Starts the existing containers and edge VMs in dependency
# order: edge network -> flightctl control plane -> Margo layer -> container devices -> edge VMs.
# "start.sh stop" stops the containers (ExecStop). Only margo-* objects are touched (the host is shared with other demos).
set -uo pipefail
ENV=/etc/margo-demo/autostart.env
[ -f "$ENV" ] || { echo "$ENV missing (deploy/autostart.sh enable)" >&2; exit 1; }
source "$ENV"   # MARGO_MODE EDGE_NET EDGE_BRIDGE PORT_GW_ADMIN START_VMS SKIP_VMS
log() { echo "[margo-autostart] $*"; }
start() {
  for c in "$@"; do
    podman container exists "$c" || continue
    if [ "$(podman inspect -f '{{.State.Running}}' "$c")" = true ]; then continue; fi
    podman start "$c" >/dev/null && log "started $c" || log "WARNING: could not start $c"
  done
}
waitfor() { # seconds description command...
  local t=$1 what=$2; shift 2
  for _ in $(seq 1 "$t"); do "$@" >/dev/null 2>&1 && return 0; sleep 1; done
  log "WARNING: timed out waiting for $what"; return 1
}

if [ "${1:-}" = stop ]; then # unit stop / host shutdown: stop the containers in reverse order (VMs: libvirt)
  for c in $(podman ps --filter label=margo.device=container --format '{{.Names}}'); do
    podman stop -t 20 "$c" >/dev/null 2>&1 && log "stopped container device $c"
  done
  for c in margo-ui margo-device-sim margo-gateway margo-prometheus margo-otel-central margo-registry \
           margo-flightctl-periodic margo-flightctl-delta-worker margo-flightctl-worker margo-flightctl-api \
           margo-flightctl-kv margo-flightctl-db; do
    podman container exists "$c" && podman stop -t 20 "$c" >/dev/null 2>&1 && log "stopped $c"
  done
  exit 0
fi
log "mode: $MARGO_MODE"

# 1. edge network (the gateway's margo-edge-direct network sits on its bridge)
virsh net-start "$EDGE_NET" >/dev/null 2>&1 || true
waitfor 60 "bridge $EDGE_BRIDGE" ip link show "$EDGE_BRIDGE"

# 2. flightctl control plane
if [ "$MARGO_MODE" = flightctl ]; then
  start margo-flightctl-db margo-flightctl-kv
  waitfor 120 postgres podman exec margo-flightctl-db pg_isready -U postgres
  start margo-flightctl-api margo-flightctl-worker margo-flightctl-delta-worker margo-flightctl-periodic
fi

# 3. Margo layer
start margo-registry margo-otel-central margo-prometheus margo-gateway
[ "$MARGO_MODE" = standalone ] && start margo-device-sim
start margo-ui
waitfor 120 "gateway" curl -sf "http://127.0.0.1:${PORT_GW_ADMIN}/wfm/v1/info"

# 4. container devices and edge VMs (after the servers, so agents/clients connect at once)
for c in $(podman ps -a --filter label=margo.device=container --format '{{.Names}}'); do
  start "$c"
done
if [ "${START_VMS:-true}" = true ]; then
  for d in $(virsh list --all --name | grep '^margo-'); do
    [[ " ${SKIP_VMS:-} " == *" $d "* ]] && { log "skipped VM $d (zero-touch onboarding needs standalone mode)"; continue; }
    virsh domid "$d" 2>/dev/null | grep -q '^[0-9]' && continue   # already running (locale independent)
    virsh start "$d" >/dev/null && log "started VM $d" || log "WARNING: could not start VM $d"
  done
fi
log "done"
