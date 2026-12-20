#!/bin/bash
# Container devices: Margo devices that run as bootc containers (podman) on the edge
# network, next to the VM devices. They are added through zero-touch onboarding (both modes):
# the factory issues a device certificate (IDevID), the device boots with the generic
# software image and onboards itself. They accept SSH logins (device terminal) and run
# applications with their own podman; OS updates need a boot disk and are not available.
#
#   deploy/container-devices.sh add [--count N] [--claim] [--site S] [--line L]
#                                     buy N devices and power them on (default 1)
#                                     --claim: claim them in advance (they join without an operator)
#   deploy/container-devices.sh remove NAME... | --all
#   deploy/container-devices.sh list
#   deploy/container-devices.sh restore     create the containers of known devices that are missing
#                                           (deploy/up.sh: after a mode switch they onboard again)
#   deploy/container-devices.sh teardown    remove the containers, keep the devices' factory data
#                                           (deploy/uninstall.sh)
#   deploy/container-devices.sh start-all | stop-all
#   deploy/container-devices.sh build       build the device image (images/device)
#   deploy/container-devices.sh helper install|remove
#                                           requests from the UI: the gateway drops request files, the systemd
#                                           path unit margo-container-devices.path runs
#                                           deploy/margo-container-devices-request.sh (deploy/up.sh installs it)
#
# Names: ztp-01 .. ztp-10, containers margo-ztp-NN, addresses ${EDGE_SUBNET_PREFIX}.31-40
# on the podman network margo-edge-direct (the edge VMs' bridge).
set -euo pipefail
source "$(dirname "$0")/env.sh"
source "$(dirname "$0")/fctl-device-owner.sh"   # FCTL_OWNER
DEP="$(cd "$(dirname "$0")" && pwd)"
IMG=localhost/margo/device:1.0.0
GW_IMG=localhost/margo/gateway:1.0.0
MAX=10
DEVS="${STATE_DIR}/devices"                      # per device: device.env, idevid/, factory/
UI_DIR="${STATE_DIR}/margo/data/container-devices"   # shared with the gateway (/data)
MFR="Northstar Industrial Devices"
MODEL="NS-EC300 Edge Controller"
FD="${STATE_DIR}/factory/northstar"
LIBEXEC=/usr/local/libexec/margo-container-devices
ENVF=/etc/margo-container-devices.env
P="sudo podman"

mode() { cat "${STATE_DIR}/mode" 2>/dev/null || echo "$MARGO_MODE"; }
names() { { sudo find "$DEVS" -mindepth 1 -maxdepth 1 -type d -printf '%f\n' 2>/dev/null || true; } | sort; }
dev_env() { sudo cat "$DEVS/$1/device.env"; }
state_of() { $P inspect -f '{{.State.Status}}' "margo-$1" 2>/dev/null || echo missing; }

inventory() { # for the gateway / UI
  sudo mkdir -p "$UI_DIR"
  local tmp; tmp=$(mktemp)
  {
    echo '['
    local first=true
    for n in $(names); do
      ( eval "$(dev_env "$n")"
        $first || echo ','
        python3 -c 'import json,sys; k=["name","address","serial","site","line","claimed","mode","state","createdAt"]; v=sys.argv[1:]; d=dict(zip(k,v)); d["claimed"]=d["claimed"]=="true"; print(json.dumps(d))' \
          "$n" "${EDGE_SUBNET_PREFIX}.${IPSUF}" "$SERIAL" "${SITE:-}" "${LINE:-}" "${CLAIM:-false}" "$(mode)" "$(state_of "$n")" "${CREATED:-}" )
      first=false
    done
    echo ']'
  } > "$tmp"
  # tee + mv: the new file inherits the directory's SELinux label (install would not), so the gateway can read it
  sudo tee "$UI_DIR/.inventory.tmp" < "$tmp" >/dev/null && sudo mv -f "$UI_DIR/.inventory.tmp" "$UI_DIR/inventory.json"; rm -f "$tmp"
}

build() {
  log "building the container device image $IMG (bootc base image, images/device)"
  $P build -q --build-arg FEDORA_MIRROR="${FEDORA_MIRROR:-}" \
    -f "$MARGO_ROOT/images/device/Containerfile" -t "$IMG" "$MARGO_ROOT" >/dev/null
}

trust_manufacturer() {
  sudo mkdir -p "$FD"
  local CA; CA=$(sudo cat "$FD/ca.crt")
  gw_api POST /ztp/manufacturers "$(python3 -c 'import json,sys; print(json.dumps({"name": sys.argv[1], "certPem": sys.argv[2]}))' "$MFR" "$CA")" \
    | python3 -c 'import json,sys; print(json.load(sys.stdin)["id"])'
}
factory() { sudo podman run --rm -v "$FD:/factory:Z" $GW_IMG factory "$@" -dir /factory -name "$MFR"; }

# the device-specific files the "factory" puts at /usr/lib/margo-factory, for the current mode
write_factory() { # name
  local n=$1 d="$DEVS/$1" IPSUF SERIAL SITE LINE CLAIM CREATED; eval "$(dev_env "$n")"
  local tmp; tmp=$(mktemp -d)
  sudo cat "${STATE_DIR}/margo/margo-infra-ca.crt" > "$tmp/ca.crt"
  cat "${STATE_DIR}/vms/id_ed25519.pub" > "$tmp/authorized_keys"
  if [ "$(mode)" = flightctl ]; then
    local q="name=${n}&role=device&serial=${SERIAL}"
    [ -n "${SITE:-}" ] && q+="&site=${SITE}"
    [ -n "${LINE:-}" ] && q+="&line=${LINE}"
    local CFG; CFG=$(curl -sf "http://127.0.0.1:${PORT_GW_ADMIN}/wfm/v1/provisioning/agent-config?${q}")
    [ -n "$CFG" ] || { echo "could not obtain an enrollment configuration from the gateway" >&2; return 1; }
    { echo '#!/bin/bash'
      echo '# onboarding step of a container device in flightctl mode: enroll the flightctl agent'
      echo 'set -e'
      echo 'mkdir -p /etc/flightctl'
      echo "cat > /etc/flightctl/config.yaml <<'CFG'"; echo "$CFG"; echo 'CFG'
      echo 'chmod 600 /etc/flightctl/config.yaml'
      echo "$FCTL_OWNER"
      echo 'systemctl enable --now flightctl-agent'
    } > "$tmp/firstboot.sh"
  else
    { echo '#!/bin/bash'
      echo '# factory-installed software image of a Margo device (zero-touch onboarding)'
      echo 'set -e'
      echo 'mkdir -p /etc/margo/idevid && chmod 700 /etc/margo/idevid'
      echo 'install -m 0644 /usr/lib/margo-factory/idevid/device.crt /etc/margo/idevid/device.crt'
      echo 'install -m 0600 /usr/lib/margo-factory/idevid/device.key /etc/margo/idevid/device.key'
      echo "cat > /usr/local/sbin/margo-image-setup.sh <<'IMGEOF'"; gw_api GET /ztp/image; echo 'IMGEOF'
      echo 'bash /usr/local/sbin/margo-image-setup.sh'
    } > "$tmp/firstboot.sh"
  fi
  sudo rm -rf "$d/factory"; sudo mkdir -p "$d/factory"
  sudo cp "$tmp"/* "$d/factory/"; sudo cp -r "$d/idevid" "$d/factory/idevid"
  sudo chmod -R go-rwx "$d/factory"; rm -rf "$tmp"
}

power_on() { # name
  local n=$1 IPSUF SERIAL SITE LINE CLAIM CREATED; eval "$(dev_env "$n")"
  $P image exists "$IMG" || build
  write_factory "$n"
  $P volume exists "margo-$n-storage" || $P volume create "margo-$n-storage" >/dev/null
  $P run -d --name "margo-$n" --hostname "$n" --privileged --systemd=always \
    --label margo.device=container --memory 2g --stop-timeout 20 \
    --network "margo-edge-direct:ip=${EDGE_SUBNET_PREFIX}.${IPSUF}" \
    -v "margo-$n-storage:/var/lib/containers" -v "$DEVS/$n/factory:/usr/lib/margo-factory:ro" \
    "$IMG" >/dev/null
  # systemd in the container stops at once (exit 255, no log) when the host has no inotify instance left
  sleep 3
  if [ "$(state_of "$n")" != running ]; then
    echo "margo-$n stopped right after power-on (state: $(state_of "$n"))." >&2
    echo "Each container device runs systemd and needs about 10 inotify instances of the host's root user" >&2
    echo "(fs.inotify.max_user_instances is $(cat /proc/sys/fs/inotify/max_user_instances)). Remove a container device, or ask the host's" >&2
    echo "administrator to raise the limit, then run: deploy/container-devices.sh restore" >&2
    return 1
  fi
  log "margo-$n powered on (${EDGE_SUBNET_PREFIX}.${IPSUF}, serial $SERIAL, $(mode) mode)"
}

add() {
  local COUNT=1 CLAIM=false SITE="" LINE=""
  while [ $# -gt 0 ]; do
    case $1 in
      --count) COUNT=$2; shift ;;
      --claim) CLAIM=true ;;
      --site) SITE=$2; shift ;;
      --line) LINE=$2; shift ;;
      *) echo "unknown option $1" >&2; exit 1 ;;
    esac
    shift
  done
  for v in "$SITE" "$LINE"; do
    [ -z "$v" ] || [[ "$v" =~ ^[A-Za-z0-9]([A-Za-z0-9._-]{0,61}[A-Za-z0-9])?$ ]] || { echo "site/line must be label values (no spaces): $v" >&2; exit 1; }
  done
  gw_api GET /info >/dev/null || { echo "the gateway is not running (deploy/up.sh)" >&2; exit 1; }
  local have; have=$(names | wc -l)
  [ $((have + COUNT)) -le $MAX ] || { echo "at most $MAX container devices (now $have)" >&2; exit 1; }
  $P image exists "$IMG" || build
  local MID; MID=$(trust_manufacturer)
  log "WFM: manufacturer '$MFR' trusted for zero-touch onboarding ($MID)"
  for _ in $(seq 1 "$COUNT"); do
    local i n=""
    for i in $(seq 1 $MAX); do
      n=$(printf 'ztp-%02d' "$i"); sudo test -d "$DEVS/$n" || break
    done
    # 1. device manufacturer: IDevID at the factory
    local SERIAL; SERIAL="NS-EC300-$(od -An -N3 -tx1 /dev/urandom | tr -d ' \n' | tr a-f A-F)"
    factory idevid -serial "$SERIAL" -model "$MODEL" -out "/factory/devices/$SERIAL" >/dev/null
    sudo mkdir -p "$DEVS/$n/idevid"
    sudo cp "$FD/devices/$SERIAL/device.crt" "$FD/devices/$SERIAL/device.key" "$DEVS/$n/idevid/"
    printf 'IPSUF=%s\nSERIAL=%s\nSITE=%q\nLINE=%q\nCLAIM=%s\nCREATED=%s\n' "$((30 + i))" "$SERIAL" "$SITE" "$LINE" "$CLAIM" "$(date -u +%FT%TZ)" \
      | sudo tee "$DEVS/$n/device.env" >/dev/null
    log "factory: $n — IDevID for $SERIAL issued by $MFR"
    # 2. plant operator: claim the serial (optional)
    if $CLAIM; then
      local L; L=$(python3 -c 'import json,sys; print(json.dumps({k: v for k, v in (("site", sys.argv[1]), ("line", sys.argv[2])) if v}))' "$SITE" "$LINE")
      gw_api POST /ztp/claims "{\"manufacturer\":\"$MID\",\"serials\":[\"$SERIAL\"],\"clientId\":\"$n\",\"labels\":$L}" >/dev/null
      log "WFM: serial $SERIAL claimed as $n"
    fi
    # 3. power on
    power_on "$n" || { inventory; exit 1; }
  done
  inventory
  if $CLAIM; then log "the devices onboard themselves within a minute"
  elif [ "$(mode)" = flightctl ]; then log "approve the enrollment requests in the UI (Devices), or claim them first next time"
  else log "accept them in the UI (Devices > Zero-touch onboarding > unclaimed devices)"; fi
}

forget() { # name: remove the device's records in the WFM (client, claim)
  local n=$1 IPSUF SERIAL SITE LINE CLAIM CREATED; eval "$(dev_env "$n")"
  gw_api GET /info >/dev/null 2>&1 || return 0
  local cid; cid=$(gw_api GET /container-devices | python3 -c '
import json, sys
for d in json.load(sys.stdin)["devices"]:
    if d["name"] == sys.argv[1] and (d.get("onboarded") or d.get("phase") == "onboarded"):  # also a stopped device
        print(d.get("clientId") or "")
' "$n" 2>/dev/null || true)
  [ -n "$cid" ] && gw_api DELETE "/clients/$cid" >/dev/null 2>&1 && log "WFM: client $cid removed"
  gw_api GET /ztp | python3 -c '
import json, sys, urllib.parse
z = json.load(sys.stdin)
for c in z["claims"] + z["attempts"]:
    if c["serial"] == sys.argv[1]:
        print(urllib.parse.quote(c["key"], safe=""))
' "$SERIAL" | while read -r key; do gw_api DELETE "/ztp/claims/$key" >/dev/null 2>&1 || true; done
  return 0
}

rm_container() { # name
  $P container exists "margo-$1" && $P rm -f -t 10 "margo-$1" >/dev/null && log "removed container margo-$1"
  $P volume exists "margo-$1-storage" && $P volume rm -f "margo-$1-storage" >/dev/null
  return 0
}

remove() {
  local list=()
  if [ "${1:-}" = --all ]; then mapfile -t list < <(names); else list=("$@"); fi
  [ ${#list[@]} -gt 0 ] || { log "no container devices"; inventory; return 0; }
  for n in "${list[@]}"; do
    sudo test -d "$DEVS/$n" || { echo "unknown container device $n" >&2; continue; }
    forget "$n"
    rm_container "$n"
    sudo rm -rf "$DEVS/$n"
    log "$n removed"
  done
  inventory
}

restore() {
  local n
  for n in $(names); do
    [ "$(state_of "$n")" = missing ] || continue
    if [ "$(mode)" = standalone ]; then trust_manufacturer >/dev/null; fi
    power_on "$n" || log "WARNING: could not power on $n"
  done
  inventory
}

teardown() {
  local n
  for n in $(names); do rm_container "$n"; done
  $P ps -a --filter label=margo.device=container --format '{{.Names}}' | xargs -r $P rm -f >/dev/null
  inventory
}

list() {
  printf '%-8s %-16s %-17s %-10s %-8s %s\n' NAME ADDRESS SERIAL STATE CLAIMED SITE/LINE
  for n in $(names); do
    ( eval "$(dev_env "$n")"
      printf '%-8s %-16s %-17s %-10s %-8s %s\n' "$n" "${EDGE_SUBNET_PREFIX}.${IPSUF}" "$SERIAL" "$(state_of "$n")" "$CLAIM" "${SITE:-}${LINE:+/$LINE}" )
  done
}

helper() {
  case "${1:-install}" in
    install)
      [ "${MARGO_MODE_SWITCH_RUNNING:-}" = 1 ] && [ -f "$UI_DIR/helper-installed" ] && return 0
      sudo install -D -m 755 "$DEP/margo-container-devices-request.sh" "$LIBEXEC/request.sh"
      echo "MARGO_ROOT=$MARGO_ROOT" | sudo tee "$ENVF" >/dev/null
      sudo mkdir -p "$UI_DIR/requests"
      sudo tee /etc/systemd/system/margo-container-devices.path >/dev/null <<U
[Unit]
Description=Margo demo: container device requests from the UI

[Path]
DirectoryNotEmpty=$UI_DIR/requests
Unit=margo-container-devices.service

[Install]
WantedBy=multi-user.target
U
      sudo tee /etc/systemd/system/margo-container-devices.service >/dev/null <<U
[Unit]
Description=Margo demo: create or remove container devices
After=margo-demo.service

[Service]
Type=oneshot
ExecStart=$LIBEXEC/request.sh
# the device containers outlive the script
KillMode=process
TimeoutStartSec=60min
U
      sudo restorecon -R "$LIBEXEC" "$ENVF" /etc/systemd/system/margo-container-devices.* 2>/dev/null || true
      sudo systemctl daemon-reload
      sudo systemctl enable -q --now margo-container-devices.path
      sudo touch "$UI_DIR/helper-installed"
      inventory
      log "UI container devices enabled (margo-container-devices.path)"
      ;;
    remove)
      sudo systemctl disable -q --now margo-container-devices.path 2>/dev/null || true
      sudo rm -f /etc/systemd/system/margo-container-devices.path /etc/systemd/system/margo-container-devices.service "$ENVF" "$UI_DIR/helper-installed"
      sudo rm -rf "$LIBEXEC"
      sudo systemctl daemon-reload
      log "UI container devices removed"
      ;;
    *) echo "helper install|remove" >&2; exit 1 ;;
  esac
}

case "${1:-}" in
  add) shift; add "$@" ;;
  remove) shift; remove "$@" ;;
  list) list ;;
  restore) restore ;;
  teardown) teardown ;;
  start-all) for n in $(names); do [ "$(state_of "$n")" = running ] || $P start "margo-$n" >/dev/null 2>&1 || true; done; inventory ;;
  stop-all) for n in $(names); do $P stop -t 20 "margo-$n" >/dev/null 2>&1 || true; done; inventory ;;
  inventory) inventory ;;
  build) build ;;
  helper) shift; helper "$@" ;;
  *) sed -n '2,26p' "$0"; exit 1 ;;
esac
