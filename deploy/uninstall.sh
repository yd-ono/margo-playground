#!/bin/bash
# Uninstalls the Margo demo.
#
#   deploy/uninstall.sh            remove the INSTALLED MODE:
#                                    standalone: the Margo WFM client, collector and workloads on the devices
#                                    flightctl:  the flightctl agent setup, its apps and workloads on the devices
#                                                and the flightctl control plane (containers, database)
#                                  The Margo layer (registry, UI, PKI, catalog, device identities) is kept,
#                                  so the other mode can be deployed next:  MARGO_MODE=<mode> deploy/up.sh
#   --mode standalone|flightctl    uninstall this mode instead of the recorded one
#   --all                          also remove the Margo layer containers (gateway, UI, registry, observability)
#   --vms                          also destroy the edge VMs and the container devices
#   --purge                        --all + --vms + delete every generated file, volume and network
#   -y                             do not ask for confirmation
set -uo pipefail
source "$(dirname "$0")/env.sh"
MODE="$INSTALLED_MODE"; ALL=false; VMS=false; PURGE=false; YES=false
while [ $# -gt 0 ]; do
  case $1 in
    --mode) MODE=$2; shift ;;
    --all) ALL=true ;;
    --vms) VMS=true ;;
    --purge) PURGE=true; ALL=true; VMS=true ;;
    -y) YES=true ;;
    *) sed -n '2,15p' "$0"; exit 1 ;;
  esac
  shift
done
if [ -z "$MODE" ]; then # not recorded: detect
  if sudo podman container exists margo-flightctl-api; then MODE=flightctl; else MODE=standalone; fi
fi
case "$MODE" in standalone|flightctl) ;; *) echo "unknown mode $MODE" >&2; exit 1 ;; esac
echo "Uninstall: mode=$MODE$($ALL && echo ' +Margo layer')$($VMS && echo ' +VMs')$($PURGE && echo ' +all state')"
if ! $YES; then read -r -p "Proceed? [y/N] " a; [[ "$a" =~ ^[yY] ]] || exit 1; fi

# 1. Ask the WFM to remove every deployment, so devices uninstall their workloads cleanly
if gw_api GET /info >/dev/null 2>&1; then
  log "removing all deployments through the WFM (demo reset)"
  [ "$MODE" = standalone ] && gw_api DELETE /simulator/devices >/dev/null 2>&1
  gw_api POST /demo/reset '{"catalog":false,"keepDevices":true}' >/dev/null
  for i in $(seq 1 24); do
    left=$(gw_api GET /deployments | python3 -c 'import json,sys; print(len(json.load(sys.stdin)))' 2>/dev/null || echo 0)
    [ "$left" = 0 ] && break
    sleep 5
  done
fi

# 2. Device side
DEVICE_CLEANUP=$(cat <<'S'
set +e
systemctl is-enabled -q flightctl-agent 2>/dev/null && systemctl disable --now flightctl-agent >/dev/null 2>&1 && echo "flightctl agent stopped and disabled"
rm -rf /var/lib/flightctl/* /etc/flightctl/config.yaml /etc/systemd/system/flightctl-agent.service.d /etc/flightctl/conf.d/50-margo-system-info.yaml /usr/lib/flightctl/custom-info.d/margo*
systemctl stop margo-wfm-client.service margo-otel-collector.service >/dev/null 2>&1
systemctl reset-failed margo-wfm-client.service margo-otel-collector.service >/dev/null 2>&1
rm -f /etc/containers/systemd/margo-wfm-client.container /etc/containers/systemd/margo-otel-collector.container
systemctl daemon-reload
n=0
for p in $(podman ps -a --format '{{index .Labels "com.docker.compose.project"}}' | sort -u | grep -E '^(m-|child-|margo-wfm-client|margo-otel-collector)'); do
  podman ps -aq --filter "label=com.docker.compose.project=$p" | xargs -r podman rm -f >/dev/null; n=$((n+1))
done
podman rm -f margo-wfm-client margo-otel-collector >/dev/null 2>&1
echo "removed $n Margo container projects"
rm -rf /etc/compose/manifests/m-* /etc/compose/manifests/margo-*
export KUBECONFIG=/var/lib/microshift/resources/kubeadmin/kubeconfig
if [ -f "$KUBECONFIG" ] && command -v helm >/dev/null; then
  for ns in $(kubectl get ns -o name 2>/dev/null | sed -n 's|^namespace/\(margo-.*\)|\1|p'); do
    helm list -n "$ns" -q | xargs -r -n1 helm uninstall -n "$ns" >/dev/null
    kubectl delete ns "$ns" --wait=false >/dev/null
    echo "removed Kubernetes namespace $ns"
  done
fi
# keep the factory-installed device certificate (zero-touch devices onboard with it again)
find /etc/margo -mindepth 1 -maxdepth 1 ! -name idevid -exec rm -rf {} + 2>/dev/null
rm -rf /var/lib/margo /etc/containers/containers.conf.d/50-margo-otel.conf
echo "device cleaned"
S
)
if ! $VMS; then
  for spec in "${MARGO_VMS[@]}" "${MARGO_ZTP_VMS[@]}"; do
    read -r NAME _ _ _ _ _ _ IPSUF <<<"$spec"
    IP="${EDGE_SUBNET_PREFIX}.${IPSUF}"
    sudo virsh domid "margo-$NAME" 2>/dev/null | grep -q "^[0-9]" || continue  # running (locale independent)
    log "margo-$NAME: removing the $MODE device software"
    echo "$DEVICE_CLEANUP" | vm_ssh "$IP" 'sudo bash -s' | sed "s/^/  [$NAME] /"
  done
fi

# container devices: removed and powered on again by deploy/up.sh (factory data is kept), or deleted with --vms
if $VMS; then "$(dirname "$0")/container-devices.sh" remove --all
else "$(dirname "$0")/container-devices.sh" teardown; fi

# 3. Control plane
rmc() { for c in "$@"; do sudo podman container exists "$c" && sudo podman rm -f "$c" >/dev/null 2>&1 && log "removed container $c"; done; }
rmc margo-gateway   # restarted in the next mode by deploy/up.sh (state is kept)
if [ "$MODE" = standalone ]; then
  rmc margo-device-sim
  sudo test -d "${STATE_DIR}/margo/sim" && sudo rm -rf "${STATE_DIR}/margo/sim" && log "removed simulated devices"
fi
if [ "$MODE" = flightctl ]; then
  rmc margo-flightctl-periodic margo-flightctl-delta-worker margo-flightctl-worker margo-flightctl-api margo-flightctl-kv margo-flightctl-db
  sudo podman volume exists margo-flightctl-db && sudo podman volume rm -f margo-flightctl-db >/dev/null && log "removed volume margo-flightctl-db"
  sudo test -d "${STATE_DIR}/flightctl" && sudo rm -rf "${STATE_DIR}/flightctl" && log "removed flightctl state"
  for p in $PORT_FCTL_AGENT $PORT_FCTL_API; do
    sudo firewall-cmd -q --zone=libvirt --remove-port=${p}/tcp 2>/dev/null
    sudo firewall-cmd -q --permanent --zone=libvirt --remove-port=${p}/tcp 2>/dev/null
  done
fi
$ALL && rmc margo-ui margo-prometheus margo-otel-central margo-registry
if $VMS; then
  for d in $(sudo virsh list --all --name | grep '^margo-'); do
    sudo virsh destroy "$d" >/dev/null 2>&1; sudo virsh undefine "$d" --remove-all-storage >/dev/null 2>&1 && log "removed VM $d"
  done
  sudo rm -f /var/lib/libvirt/images/margo/margo-*.qcow2 /var/lib/libvirt/images/margo/margo-*-seed.iso
fi
sudo rm -f "${STATE_DIR}/mode"
"$(dirname "$0")/autostart.sh" disable   # nothing left to start at boot
if $PURGE; then
  "$(dirname "$0")/mode-switch.sh" remove
  "$(dirname "$0")/container-devices.sh" helper remove
  sudo rm -rf "$STATE_DIR" /etc/containers/networks/margo-edge-direct.json
  sudo podman network rm -f "$PODMAN_NET" >/dev/null 2>&1
  sudo virsh net-destroy "$EDGE_NET" >/dev/null 2>&1; sudo virsh net-undefine "$EDGE_NET" >/dev/null 2>&1
  log "all demo state purged"
fi
log "uninstalled ($MODE)"
