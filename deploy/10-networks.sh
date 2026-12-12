#!/bin/bash
# Creates the container network, the libvirt edge network and opens the
# host ports the edge VMs need to reach (flightctl agent API, Margo APIs, registry, OTLP).
set -euo pipefail
source "$(dirname "$0")/env.sh"

if ! sudo podman network exists "$PODMAN_NET"; then
  log "creating podman network $PODMAN_NET ($PODMAN_SUBNET)"
  sudo podman network create --subnet "$PODMAN_SUBNET" "$PODMAN_NET" >/dev/null
fi

if ! sudo virsh net-info "$EDGE_NET" >/dev/null 2>&1; then
  log "creating libvirt network $EDGE_NET (${EDGE_HOST_IP}/24)"
  cat > "${STATE_DIR}/edge-net.xml" <<XML
<network>
  <name>${EDGE_NET}</name>
  <forward mode='nat'/>
  <bridge name='${EDGE_BRIDGE}' stp='on' delay='0'/>
  <domain name='edge.margo.demo' localOnly='yes'/>
  <ip address='${EDGE_HOST_IP}' netmask='255.255.255.0'>
    <dhcp>
      <range start='${EDGE_SUBNET_PREFIX}.100' end='${EDGE_SUBNET_PREFIX}.199'/>
      <host mac='52:54:00:15:00:11' name='edge-01' ip='${EDGE_SUBNET_PREFIX}.11'/>
      <host mac='52:54:00:15:00:12' name='edge-02' ip='${EDGE_SUBNET_PREFIX}.12'/>
      <host mac='52:54:00:15:00:21' name='gw-01' ip='${EDGE_SUBNET_PREFIX}.21'/>
      <host mac='52:54:00:15:00:13' name='edge-03' ip='${EDGE_SUBNET_PREFIX}.13'/>
    </dhcp>
  </ip>
</network>
XML
  sudo virsh net-define "${STATE_DIR}/edge-net.xml" >/dev/null
  sudo virsh net-autostart "$EDGE_NET" >/dev/null
fi
sudo virsh net-start "$EDGE_NET" >/dev/null 2>&1 || true
# fixed address of the zero-touch device (networks created before it existed)
if ! sudo virsh net-dumpxml "$EDGE_NET" | grep -q "52:54:00:15:00:13"; then
  sudo virsh net-update "$EDGE_NET" add ip-dhcp-host "<host mac='52:54:00:15:00:13' name='edge-03' ip='${EDGE_SUBNET_PREFIX}.13'/>" --live --config >/dev/null
fi

# The libvirt firewalld zone rejects everything except dhcp/dns/ssh: open the demo ports
for p in $PORT_FCTL_AGENT $PORT_FCTL_API $PORT_MARGO_WFM $PORT_MARGO_MIS $PORT_REGISTRY $PORT_OTEL; do
  sudo firewall-cmd -q --zone=libvirt --query-port=${p}/tcp || sudo firewall-cmd -q --zone=libvirt --add-port=${p}/tcp
  sudo firewall-cmd -q --permanent --zone=libvirt --query-port=${p}/tcp || sudo firewall-cmd -q --permanent --zone=libvirt --add-port=${p}/tcp
done
log "networks ready"
