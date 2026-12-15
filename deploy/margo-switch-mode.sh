#!/bin/bash
# Switches the deployment mode on request of the UI (run by margo-mode-switch.service as root).
# Installed to /usr/local/libexec/margo-mode-switch/ by deploy/mode-switch.sh.
#
# The gateway writes <data>/mode-switch/request.json ({"mode": "standalone"|"flightctl"});
# this script removes it, then runs
#   deploy/uninstall.sh --mode <current> -y      remove the installed mode (Margo layer is kept)
#   MARGO_MODE=<new> SKIP_BUILD=1 deploy/up.sh   deploy the requested mode
# and reports progress in status.json and log.txt in the same directory (the gateway
# is replaced during the switch, so the files carry the progress across its restart).
set -uo pipefail
source /etc/margo-mode-switch.env   # MARGO_ROOT
export PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin HOME=/root MARGO_MODE_SWITCH_RUNNING=1
D="$MARGO_ROOT/.state/margo/data/mode-switch"
REQ="$D/request.json"
[ -f "$REQ" ] || exit 0
TO=$(python3 -c 'import json,sys; print(json.load(open(sys.argv[1])).get("mode", ""))' "$REQ" 2>/dev/null || true)
rm -f "$REQ"
FROM=$(cat "$MARGO_ROOT/.state/mode" 2>/dev/null || true)
START=$(date -u +%FT%TZ)

status() { # state step [message]
  python3 - "$D/status.json" "$1" "$2" "${3:-}" "$FROM" "$TO" "$START" <<'PY'
import datetime, json, os, sys
p, state, step, msg, frm, to, start = sys.argv[1:]
d = {"state": state, "step": step, "message": msg, "from": frm, "to": to, "startedAt": start}
if state != "running":
    d["finishedAt"] = datetime.datetime.utcnow().strftime("%Y-%m-%dT%H:%M:%SZ")
with open(p + ".tmp", "w") as f:
    json.dump(d, f)
os.replace(p + ".tmp", p)
PY
}
step() { status running "$1"; echo "=== $2"; }
fail() { status failed "$1" "$2"; echo "!!! $2"; exit 1; }

: > "$D/log.txt"
exec >>"$D/log.txt" 2>&1
echo "mode switch requested: ${FROM:-none} -> $TO ($START)"
case "$TO" in standalone|flightctl) ;; *) fail validate "unknown mode '$TO'" ;; esac
[ "$TO" = "$FROM" ] && fail validate "already in $TO mode"

DEP="$MARGO_ROOT/deploy"
source "$DEP/env.sh"
running() { virsh domid "$1" 2>/dev/null | grep -q '^[0-9]'; }   # locale independent
boot_vm() { # name ip-suffix: start the VM and wait for SSH
  local dom="margo-$1" ip="${EDGE_SUBNET_PREFIX}.$2"
  virsh dominfo "$dom" >/dev/null 2>&1 || return 1
  running "$dom" || { virsh start "$dom" >/dev/null && echo "started VM $dom"; }
  for _ in $(seq 1 60); do vm_ssh "$ip" true 2>/dev/null && return 0; sleep 3; done
  echo "WARNING: $dom does not answer over SSH"; return 1
}

# 1. remove the installed mode (deployments are removed; catalog, PKI and identities are kept)
if [ -n "$FROM" ]; then
  step uninstall "removing the $FROM mode (deploy/uninstall.sh --mode $FROM -y)"
  bash "$DEP/uninstall.sh" --mode "$FROM" -y || fail uninstall "deploy/uninstall.sh failed"
fi

# 2. the devices must be running to be reconfigured
step vms "starting the edge VMs"
for spec in "${MARGO_VMS[@]}"; do
  read -r NAME _ _ _ _ _ _ IPSUF <<<"$spec"
  boot_vm "$NAME" "$IPSUF" || true
done

# 3. deploy the requested mode (images are reused: rebuild with deploy/30-margo.sh --only ...)
step up "deploying the $TO mode (MARGO_MODE=$TO deploy/up.sh)"
MARGO_MODE=$TO SKIP_BUILD=1 bash "$DEP/up.sh" || fail up "deploy/up.sh failed"

# 4. zero-touch devices (MARGO_ZTP_VMS) onboard only in standalone mode
for spec in "${MARGO_ZTP_VMS[@]}"; do
  read -r NAME _ _ _ _ _ _ IPSUF <<<"$spec"
  virsh dominfo "margo-$NAME" >/dev/null 2>&1 || continue
  if [ "$TO" = standalone ]; then
    step ztp "margo-$NAME: re-running its factory software image (zero-touch onboarding)"
    if boot_vm "$NAME" "$IPSUF"; then
      vm_ssh "${EDGE_SUBNET_PREFIX}.$IPSUF" 'sudo test -x /usr/local/sbin/margo-firstboot.sh && sudo /usr/local/sbin/margo-firstboot.sh' \
        | tail -3 || echo "WARNING: margo-$NAME has no factory image (recreate it with deploy/70-ztp-device.sh)"
    fi
  else
    step ztp "margo-$NAME: shutting down (zero-touch onboarding needs standalone mode)"
    running "margo-$NAME" && virsh shutdown "margo-$NAME" >/dev/null
  fi
done

status done done "switched to $TO mode"
echo "=== switched to $TO mode"
