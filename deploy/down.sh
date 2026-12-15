#!/bin/bash
# Stops the demo. --vms also destroys the edge VMs and the container devices; --purge
# additionally deletes all generated state (PKI, databases, registry content).
set -uo pipefail
source "$(dirname "$0")/env.sh"
for a in "$@"; do
  case $a in
    --vms|--purge)
      for d in $(sudo virsh list --all --name | grep '^margo-'); do
        sudo virsh destroy "$d" >/dev/null 2>&1; sudo virsh undefine "$d" --remove-all-storage >/dev/null 2>&1 && log "removed VM $d"
      done
      sudo rm -f /var/lib/libvirt/images/margo/margo-*.qcow2 /var/lib/libvirt/images/margo/margo-*-seed.iso ;;
  esac
done
"$(dirname "$0")/autostart.sh" disable   # containers are removed: do not start at boot
if [[ " $* " == *" --vms "* || " $* " == *" --purge "* ]]; then
  "$(dirname "$0")/container-devices.sh" remove --all     # the devices go with the VMs
else
  "$(dirname "$0")/container-devices.sh" teardown         # deploy/up.sh powers them on again
fi
for c in margo-ui margo-device-sim margo-gateway margo-prometheus margo-otel-central margo-registry margo-flightctl-periodic \
         margo-flightctl-delta-worker margo-flightctl-worker margo-flightctl-api margo-flightctl-kv margo-flightctl-db; do
  sudo podman rm -f "$c" >/dev/null 2>&1 && log "removed container $c"
done
if [[ " $* " == *" --purge "* ]]; then
  "$(dirname "$0")/mode-switch.sh" remove
  "$(dirname "$0")/container-devices.sh" helper remove
  sudo podman volume rm -f margo-flightctl-db >/dev/null 2>&1
  sudo rm -rf "$STATE_DIR" /etc/containers/networks/margo-edge-direct.json
  sudo podman network rm -f "$PODMAN_NET" >/dev/null 2>&1
  sudo virsh net-destroy "$EDGE_NET" >/dev/null 2>&1; sudo virsh net-undefine "$EDGE_NET" >/dev/null 2>&1
  log "all demo state purged"
fi
