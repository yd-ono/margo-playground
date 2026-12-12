# Margo demo — common settings (sourced by all deploy scripts)
export MARGO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
export STATE_DIR="${MARGO_ROOT}/.state"          # generated certs, configs, secrets
export FCTL_SRC="${MARGO_ROOT}/references/flightctl"

# Deployment mode
#   standalone — Margo only: the WFM gateway serves the Margo APIs and the WFM
#                clients on the devices install the workloads themselves (default)
#   flightctl  — the gateway translates the desired state into flightctl device
#                specs; the flightctl agent installs the workloads
# The installed mode is recorded in $STATE_DIR/mode (switch with deploy/uninstall.sh).
INSTALLED_MODE="$(cat "${STATE_DIR}/mode" 2>/dev/null || true)"
export INSTALLED_MODE
export MARGO_MODE="${MARGO_MODE:-${INSTALLED_MODE:-standalone}}"

# Edge VMs: name image ram(MB) vcpus mac role k8s ip-suffix
MARGO_VMS=(
  "edge-01 fedora-44 3072 2 52:54:00:15:00:11 device false 11"
  "edge-02 centos-stream-9 8192 4 52:54:00:15:00:12 device true 12"
  "gw-01 fedora-44 3072 2 52:54:00:15:00:21 gateway false 21"
)
# Zero-touch device (deploy/70-ztp-device.sh): created only on request; it ships with a
# generic software image and a factory IDevID and onboards itself.
MARGO_ZTP_VMS=(
  "edge-03 fedora-44 2048 2 52:54:00:15:00:13 device false 13"
)

# flightctl (upstream, unmodified) images = reference repo commit 21e74d5bb
export FCTL_TAG="1.5.0-main-120-g21e74d5bb"
export FCTL_REG="quay.io/flightctl"
export PG_IMAGE="quay.io/sclorg/postgresql-16-c9s:20250214"
export KV_IMAGE="quay.io/sclorg/valkey-8-c10s:20260121"

# Networks
export PODMAN_NET="margo-net"                    # container network for the control plane
export PODMAN_SUBNET="10.89.150.0/24"
export EDGE_NET="margo-edge"                     # libvirt network for the edge VMs
export EDGE_BRIDGE="virbr-margo"
export EDGE_HOST_IP="192.168.150.1"              # host address as seen from the edge VMs
export EDGE_SUBNET_PREFIX="192.168.150"
export WFM_IP="192.168.150.2"                   # dedicated address of the Margo WFM API (port 443)

# Published host ports
export PORT_FCTL_API=3443        # flightctl user API (south-bound of the gateway)
export PORT_FCTL_AGENT=7443      # flightctl agent endpoint (mTLS)
export PORT_MARGO_WFM=443        # Margo Workload Management API (mTLS, MUST be 443)
export PORT_MARGO_MIS=9443       # Margo MIS: discovery document + SPIFFE trust bundle (HTTPS)
export PORT_REGISTRY=5050        # Margo Application Registry / component registry (OCI, HTTPS)
export PORT_UI=8800              # Application catalog UI (RHDS)
export PORT_GW_ADMIN=8480        # Gateway north-bound REST (debug exposure; UI proxies to it)
export PORT_OTEL=4318            # central OTLP/HTTP collector (opt-in export target)
export PORT_PROM=9095            # Prometheus (metrics backend for exported observability data)

# Margo identity (MIAF / WFM Identity Profile)
export MARGO_TRUST_DOMAIN="margo.demo"
export MARGO_WFM_ID="flightctl-wfm"

sudo_podman() { sudo podman "$@"; }
vm_ssh() { # ip command...  (device owner maintenance access)
  local ip=$1; shift
  ssh -o StrictHostKeyChecking=no -o UserKnownHostsFile=/dev/null -o LogLevel=ERROR -o ConnectTimeout=5 \
    -i "${STATE_DIR}/vms/id_ed25519" "margo@$ip" "$@"
}
gw_api() { # method path [json]   (gateway admin API on localhost)
  curl -sf -X "$1" -H 'Content-Type: application/json' ${3:+-d "$3"} "http://127.0.0.1:${PORT_GW_ADMIN}/wfm/v1$2"
}
log() { printf '\033[1;36m[margo]\033[0m %s\n' "$*"; }
