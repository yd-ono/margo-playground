#!/bin/bash
# Deploys the Margo layer: PKI, Application/Component Registry (OCI), the WFM
# gateway, central observability backend, sample Application Packages and the UI.
set -euo pipefail
source "$(dirname "$0")/env.sh"

ONLY=""
[ "${1:-}" = "--only" ] && ONLY="${2:-}"   # --only gateway|ui|client|charts|sim : rebuild + restart one component
M="${STATE_DIR}/margo"
sudo mkdir -p "$M"/{data,registry,otel,prometheus}
REGISTRY="${EDGE_HOST_IP}:${PORT_REGISTRY}"
GW_IMG=localhost/margo/gateway:1.0.0

build() { # name containerfile
  if [ "${SKIP_BUILD:-0}" = 1 ] && sudo podman image exists "$1"; then return; fi
  log "building $1"
  sudo podman build -q -f "$2" -t "$1" "$MARGO_ROOT" >/dev/null
}
run() {
  local n=$1; shift
  if sudo podman container exists "$n"; then sudo podman rm -f "$n" >/dev/null; fi
  sudo podman run -d --name "$n" --network "$PODMAN_NET" --restart=always "$@" >/dev/null
  log "started $n"
}
F="${STATE_DIR}/flightctl"

start_gateway() {
  # The Margo WM API MUST use port 443. The gateway gets its own address on the
  # edge bridge (WFM_IP) so that edge traffic to :443 never depends on the host's
  # own port 443 (which may be claimed by other software on a shared host).
  sudo tee /etc/containers/networks/margo-edge-direct.json >/dev/null <<J
{"name": "margo-edge-direct", "id": "6d6172676f656467656469726563746e6574776f726b0000000000000000aa01",
 "driver": "bridge", "network_interface": "${EDGE_BRIDGE}", "created": "2026-12-11T00:00:00Z",
 "subnets": [{"subnet": "${EDGE_SUBNET_PREFIX}.0/24", "gateway": "${EDGE_HOST_IP}", "lease_range": {"start_ip": "${WFM_IP}", "end_ip": "${WFM_IP}"}}],
 "ipv6_enabled": false, "internal": false, "dns_enabled": false, "options": {"mode": "unmanaged"}, "ipam_options": {"driver": "host-local"}}
J
  local SB=()
  if [ "$MARGO_MODE" = flightctl ]; then
    SB=(-e SOUTHBOUND=flightctl -e FLIGHTCTL_API=https://margo-flightctl-api:3443 -e FLIGHTCTL_CA=/flightctl/ca.crt
        -e FLIGHTCTL_AGENT="https://${EDGE_HOST_IP}:${PORT_FCTL_AGENT}" -v "$F/pki/ca.crt:/flightctl/ca.crt:ro,z")
  else
    # standalone: no fleet manager; the device owner's maintenance key backs the UI terminal
    SB=(-e SOUTHBOUND=none -v "${STATE_DIR}/vms/id_ed25519:/ssh/id_ed25519:ro,z")
    mkdir -p "${STATE_DIR}/vms"; [ -f "${STATE_DIR}/vms/id_ed25519" ] || ssh-keygen -q -t ed25519 -N '' -f "${STATE_DIR}/vms/id_ed25519" -C margo-demo
  fi
  run margo-gateway --network margo-edge-direct:ip=${WFM_IP} \
    -p ${PORT_MARGO_MIS}:9443 -p 127.0.0.1:${PORT_GW_ADMIN}:8080 \
    -e EXTERNAL_HOST="$EDGE_HOST_IP" -e WFM_HOST="$WFM_IP" -e TRUST_DOMAIN="$MARGO_TRUST_DOMAIN" -e WFM_ID="$MARGO_WFM_ID" \
    -e WFM_PORT="$PORT_MARGO_WFM" -e MIS_PORT="$PORT_MARGO_MIS" \
    -e REGISTRY_HOST="$REGISTRY" -e REGISTRY_API=margo-registry:5000 \
    "${SB[@]}" \
    -e CENTRAL_OTLP="http://${EDGE_HOST_IP}:${PORT_OTEL}" -e PROMETHEUS_URL=http://margo-prometheus:9090 \
    -e UI_URL="http://${EDGE_HOST_IP}:${PORT_UI}" -e SIMULATOR_URL=http://margo-device-sim:8099 \
    -v "$M/data:/data:Z" \
    $GW_IMG serve
  for i in $(seq 1 30); do curl -sf http://127.0.0.1:${PORT_GW_ADMIN}/wfm/v1/info >/dev/null && break; sleep 1; done
}
start_ui() { run margo-ui -p ${PORT_UI}:8080 localhost/margo/ui:1.0.0; }
# device simulator (standalone mode): simulated Margo devices that onboard zero-touch
start_sim() {
  [ "$MARGO_MODE" = standalone ] || { sudo podman rm -f margo-device-sim >/dev/null 2>&1 || true; return; }
  sudo mkdir -p "$M/sim"
  run margo-device-sim -e POLL_SECONDS=10 -v "$M/sim:/state:Z" -v "$M/margo-infra-ca.crt:/pki/margo-infra-ca.crt:ro,z" \
    --entrypoint /usr/local/bin/margo-device-sim $GW_IMG
}
# device-owner platform charts (in-cluster OTEL collector for Kubernetes devices)
push_platform_charts() {
  local W; W=$(mktemp -d)
  helm package "$MARGO_ROOT/platform/charts/margo-otel-k8s" -d "$W" >/dev/null
  helm push "$W"/margo-otel-k8s-*.tgz "oci://${REGISTRY}/margo/platform/charts" --ca-file "$M/margo-infra-ca.crt" 2>&1 | grep -i digest || true
  rm -rf "$W"
}

case "$ONLY" in
  gateway) SKIP_BUILD=0 build $GW_IMG images/gateway/Containerfile; start_gateway; start_sim; exit 0 ;;
  sim) start_sim; exit 0 ;;
  ui) SKIP_BUILD=0 build localhost/margo/ui:1.0.0 images/ui/Containerfile; start_ui; exit 0 ;;
  charts) push_platform_charts; exit 0 ;;
  client) SKIP_BUILD=0 build localhost/margo/margo-wfm-client:1.0.0 images/client/Containerfile
          sudo podman push -q localhost/margo/margo-wfm-client:1.0.0 "docker://${REGISTRY}/margo/platform/margo-wfm-client:1.0.0"
          if [ "$MARGO_MODE" = flightctl ]; then log "client image pushed (not used in flightctl mode: devices run only the flightctl agent; it is for standalone mode)"
          else log "client image pushed; restart the clients with deploy/60-standalone-devices.sh --update"; fi; exit 0 ;;
esac

build $GW_IMG images/gateway/Containerfile
build localhost/margo/margo-wfm-client:1.0.0 images/client/Containerfile
build localhost/margo/demo-app:1.0.0 images/demo-app/Containerfile
build localhost/margo/ui:1.0.0 images/ui/Containerfile

# --- PKI (trust domain root + issuing CA, infrastructure TLS CA) -----------------
sudo podman run --rm -v "$M/data:/data:Z" $GW_IMG init-pki -dir /data/pki -td "$MARGO_TRUST_DOMAIN" \
  -hosts "${EDGE_HOST_IP},margo-registry,margo-gateway,localhost,127.0.0.1,$(hostname)" >/dev/null
sudo cp "$M/data/pki/margo-infra-ca.crt" "$M/margo-infra-ca.crt"
sudo chmod 644 "$M/margo-infra-ca.crt"
# host trusts the registry (podman push / helm push)
sudo mkdir -p "/etc/containers/certs.d/${REGISTRY}"
sudo cp "$M/margo-infra-ca.crt" "/etc/containers/certs.d/${REGISTRY}/ca.crt"

# --- Application Registry / Component Registry (OCI Distribution) ---------------------
if ! sudo podman container exists margo-registry; then
  run margo-registry -p ${PORT_REGISTRY}:5000 \
    -e REGISTRY_HTTP_TLS_CERTIFICATE=/pki/tls-server.crt -e REGISTRY_HTTP_TLS_KEY=/pki/tls-server.key \
    -e REGISTRY_STORAGE_DELETE_ENABLED=true \
    -v "$M/registry:/var/lib/registry:Z" -v "$M/data/pki:/pki:ro,z" docker.io/library/registry:2
  sleep 2
fi

push() { # local-image registry-path
  sudo podman push -q "$1" "docker://${REGISTRY}/$2" >/dev/null && log "pushed ${REGISTRY}/$2"
}
push localhost/margo/margo-wfm-client:1.0.0 margo/platform/margo-wfm-client:1.0.0
push localhost/margo/demo-app:1.0.0 margo/images/demo-app:1.0.0
sudo podman image exists docker.io/library/redis:7-alpine || sudo podman pull -q docker.io/library/redis:7-alpine >/dev/null
push docker.io/library/redis:7-alpine margo/images/redis:7
sudo podman image exists docker.io/otel/opentelemetry-collector-contrib:0.115.1 || sudo podman pull -q docker.io/otel/opentelemetry-collector-contrib:0.115.1 >/dev/null
push docker.io/otel/opentelemetry-collector-contrib:0.115.1 margo/platform/otel-collector:0.115.1
push_platform_charts

# flightctl worker renders Helm charts from this registry: trust its CA
if [ "$MARGO_MODE" = flightctl ] && ! grep -q "$(sed -n 2p "$M/margo-infra-ca.crt")" "$F/certs-trust/ca-bundle.crt" 2>/dev/null; then
  sudo sh -c "cat /etc/pki/tls/certs/ca-bundle.crt '$M/margo-infra-ca.crt' > '$F/certs-trust/ca-bundle.crt'"
  sudo podman restart margo-flightctl-worker >/dev/null || true
fi

# --- central observability backend (export target the end user may opt into) ----------------
sudo tee "$M/otel/config.yaml" >/dev/null <<Y
receivers:
  otlp:
    protocols:
      http: {endpoint: 0.0.0.0:4318}
      grpc: {endpoint: 0.0.0.0:4317}
processors:
  batch: {}
exporters:
  prometheus:
    endpoint: 0.0.0.0:8889
    resource_to_telemetry_conversion: {enabled: true}
  debug: {verbosity: basic}
service:
  pipelines:
    metrics: {receivers: [otlp], processors: [batch], exporters: [prometheus]}
    logs: {receivers: [otlp], processors: [batch], exporters: [debug]}
    traces: {receivers: [otlp], processors: [batch], exporters: [debug]}
Y
sudo tee "$M/prometheus/prometheus.yml" >/dev/null <<Y
global: {scrape_interval: 15s}
scrape_configs:
  - job_name: margo-edge
    static_configs: [{targets: ["margo-otel-central:8889"]}]
Y
run margo-otel-central -p ${PORT_OTEL}:4318 -v "$M/otel/config.yaml:/etc/otelcol/config.yaml:ro,z" \
  docker.io/otel/opentelemetry-collector-contrib:0.115.1 --config=/etc/otelcol/config.yaml
sudo podman image exists docker.io/prom/prometheus:v2.55.1 || sudo podman pull -q docker.io/prom/prometheus:v2.55.1 >/dev/null
run margo-prometheus -p 127.0.0.1:${PORT_PROM}:9090 -v "$M/prometheus/prometheus.yml:/etc/prometheus/prometheus.yml:ro,z" \
  docker.io/prom/prometheus:v2.55.1

start_gateway
start_sim
start_ui

"$(dirname "$0")/40-publish-samples.sh"
log "Margo layer deployed. UI: http://$(hostname -I | awk '{print $1}'):${PORT_UI}  (also http://${EDGE_HOST_IP}:${PORT_UI})"
