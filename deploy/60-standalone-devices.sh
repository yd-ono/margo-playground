#!/bin/bash
# Standalone mode: installs the Margo WFM client on the edge VMs (device-owner
# provisioning without a fleet manager). For each VM the WFM registers the
# device (accepted-client policy) and issues a bootstrap script with a one-time
# enrollment authorization; the script installs the client and the OpenTelemetry
# collector as systemd (Quadlet) services. The client then enrolls (device key +
# CSR), reports its profile and polls its State Manifest.
# Usage: deploy/60-standalone-devices.sh [--update] [edge-01 edge-02 gw-01]
#   --update   restart the clients so that they pull a newly pushed client image
set -euo pipefail
source "$(dirname "$0")/env.sh"
UPDATE=false
SELECT=()
for a in "$@"; do case $a in --update) UPDATE=true ;; *) SELECT+=("$a") ;; esac; done
[ "$MARGO_MODE" = standalone ] || { echo "MARGO_MODE is $MARGO_MODE: this script is for the standalone mode" >&2; exit 1; }
gw_api GET /info >/dev/null || { echo "the WFM gateway is not running (deploy/30-margo.sh)" >&2; exit 1; }

for spec in "${MARGO_VMS[@]}"; do
  read -r NAME OS RAM CPUS MAC ROLE K8S IPSUF <<<"$spec"
  if [ ${#SELECT[@]} -gt 0 ] && [[ ! " ${SELECT[*]} " =~ " ${NAME} " ]]; then continue; fi
  DOM="margo-${NAME}"; IP="${EDGE_SUBNET_PREFIX}.${IPSUF}"
  sudo virsh dominfo "$DOM" >/dev/null 2>&1 || { log "$DOM does not exist (deploy/50-edge-vms.sh)"; continue; }
  if $UPDATE; then vm_ssh "$IP" 'sudo systemctl restart margo-wfm-client' && log "$DOM: client restarted (pulls the newer image)"; continue; fi

  log "$DOM: waiting for the VM provisioning to complete"
  deadline=$(( $(date +%s) + 3600 ))
  # ready = cloud-init finished and podman (with its API socket) installed
  until vm_ssh "$IP" 'command -v podman >/dev/null && systemctl is-enabled -q podman.socket && ! cloud-init status 2>/dev/null | grep -q running' 2>/dev/null; do
    [ "$(date +%s)" -lt "$deadline" ] || { echo "$DOM: provisioning did not complete" >&2; exit 1; }
    sleep 15
  done
  if vm_ssh "$IP" 'systemctl is-active -q flightctl-agent'; then
    echo "$DOM runs the flightctl agent: run deploy/uninstall.sh first" >&2; exit 1
  fi
  gw_api POST /clients "{\"clientId\":\"$NAME\",\"role\":\"$ROLE\",\"k8s\":$K8S,\"address\":\"$IP\"}" >/dev/null
  gw_api GET "/clients/$NAME/bootstrap" | vm_ssh "$IP" 'sudo bash -s' | sed "s/^/[$NAME] /"
done

$UPDATE && exit 0
log "waiting for the WFM clients to enroll and report their profiles"
for i in $(seq 1 60); do
  n=$(gw_api GET /devices | python3 -c 'import json,sys; print(sum(1 for d in json.load(sys.stdin) if d["role"]!="virtual" and d.get("targets") and d.get("host")))')
  [ "$n" -ge "${#MARGO_VMS[@]}" ] && break
  sleep 5
done
log "standalone devices ready ($n reporting)"
