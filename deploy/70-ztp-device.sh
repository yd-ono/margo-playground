#!/bin/bash
# Zero-touch onboarding of a real device.
#
#   device manufacturer: issues the device identity (IDevID) at the "factory"
#                        and ships the device with a generic software image
#   plant operator:      trusts the manufacturer's CA in the WFM and (optionally)
#                        claims the device's serial number in advance
#   device:              boots, presents its IDevID to the MIS, receives its
#                        X.509-SVID and name, and starts working — nobody logs in
#
# Usage: deploy/70-ztp-device.sh [--claim] [--site S] [--line L] [--count N]
#          a container device (bootc image as a podman container, both modes):
#          same as deploy/container-devices.sh add
#        deploy/70-ztp-device.sh --vm [--claim] [--site S] [--line L] [edge-03]
#          a VM device (MARGO_ZTP_VMS in deploy/env.sh), standalone mode only
#   --claim   claim the serial in the WFM before the device boots (default: the
#             device shows up under "unclaimed devices" and the operator accepts it in the UI)
set -euo pipefail
source "$(dirname "$0")/env.sh"
VM=false
case " $* " in *" -h "*|*" --help "*) sed -n "2,17p" "$0"; exit 0 ;; esac
for a in "$@"; do [ "$a" = --vm ] && VM=true; done
$VM || exec "$(dirname "$0")/container-devices.sh" add "$@"
[ "$MARGO_MODE" = standalone ] || { echo "zero-touch onboarding of a VM is a standalone-mode feature (use a container device in flightctl mode)" >&2; exit 1; }
CLAIM=false; SITE="Tokyo"; LINE=""; NAME=edge-03
while [ $# -gt 0 ]; do
  case $1 in
    --vm) ;;
    --claim) CLAIM=true ;;
    --site) SITE=$2; shift ;;
    --line) LINE=$2; shift ;;
    -h|--help) sed -n "2,17p" "$0"; exit 0 ;;
    *) NAME=$1 ;;
  esac
  shift
done
SPEC=""; for s in "${MARGO_ZTP_VMS[@]}"; do [ "${s%% *}" = "$NAME" ] && SPEC=$s; done
[ -n "$SPEC" ] || { echo "$NAME is not a zero-touch VM (MARGO_ZTP_VMS in deploy/env.sh)" >&2; exit 1; }
sudo virsh dominfo "margo-$NAME" >/dev/null 2>&1 && { echo "margo-$NAME already exists (deploy/uninstall.sh --vms, or virsh undefine it first)" >&2; exit 1; }

GW_IMG=localhost/margo/gateway:1.0.0
MFR="Northstar Industrial Devices"
FD="${STATE_DIR}/factory/northstar"
V="${STATE_DIR}/vms"
sudo mkdir -p "$FD"
factory() { sudo podman run --rm -v "$FD:/factory:Z" $GW_IMG factory "$@" -dir /factory -name "$MFR"; }

# 1. device manufacturer: IDevID at the factory
SERIAL="NS-EC300-$(od -An -N3 -tx1 /dev/urandom | tr -d ' \n' | tr a-f A-F)"
factory idevid -serial "$SERIAL" -model "NS-EC300 Edge Controller" -out "/factory/devices/$SERIAL" >/dev/null
log "factory: IDevID for $SERIAL issued by $MFR"

# 2. plant operator: trust the manufacturer (and claim the device)
CA=$(sudo cat "$FD/ca.crt")
MID=$(gw_api POST /ztp/manufacturers "$(python3 -c 'import json,sys; print(json.dumps({"name": sys.argv[1], "certPem": sys.argv[2]}))' "$MFR" "$CA")" | python3 -c 'import json,sys; print(json.load(sys.stdin)["id"])')
log "WFM: manufacturer '$MFR' trusted for zero-touch onboarding ($MID)"
if $CLAIM; then
  LABELS=$(python3 -c 'import json,sys; d={"site": sys.argv[1]}; d.update({"line": sys.argv[2]} if sys.argv[2] else {}); print(json.dumps(d))' "$SITE" "$LINE")
  gw_api POST /ztp/claims "{\"manufacturer\":\"$MID\",\"serials\":[\"$SERIAL\"],\"clientId\":\"$NAME\",\"labels\":$LABELS}" >/dev/null
  log "WFM: serial $SERIAL claimed as $NAME ($LABELS)"
fi

# 3. the device's software image: generic (same for every device) + the IDevID
IMG=$(gw_api GET /ztp/image)
{
  echo '#!/bin/bash'
  echo '# factory-installed software image of a Margo device (zero-touch onboarding)'
  echo 'set -e'
  echo 'mkdir -p /etc/margo/idevid && chmod 700 /etc/margo/idevid'
  echo "cat > /etc/margo/idevid/device.crt <<'IDEV'"; sudo cat "$FD/devices/$SERIAL/device.crt"; echo 'IDEV'
  echo "cat > /etc/margo/idevid/device.key <<'IDEV'"; sudo cat "$FD/devices/$SERIAL/device.key"; echo 'IDEV'
  echo 'chmod 600 /etc/margo/idevid/device.key'
  echo "cat > /usr/local/sbin/margo-image-setup.sh <<'IMGEOF'"; echo "$IMG"; echo 'IMGEOF'
  echo 'bash /usr/local/sbin/margo-image-setup.sh'
} > "$V/$NAME-firstboot.sh"
chmod 600 "$V/$NAME-firstboot.sh"

# 4. power on
"$(dirname "$0")/50-edge-vms.sh" "$NAME"
log "margo-$NAME boots and onboards itself (serial $SERIAL)."
$CLAIM || log "It appears in the UI under Devices › Zero-touch onboarding › unclaimed devices: accept it there."
