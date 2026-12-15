#!/bin/bash
# Handles container device requests from the UI (run by margo-container-devices.service as root).
# Installed to /usr/local/libexec/margo-container-devices/ by deploy/container-devices.sh helper install.
#
# The gateway writes <data>/container-devices/requests/<time>.json:
#   {"action": "add", "count": N, "site": S, "line": L, "claim": true|false}
#   {"action": "remove", "name": "ztp-01" | "all"}
# Each request is removed and passed to deploy/container-devices.sh; progress goes to
# status.json and log.txt in the same directory.
set -uo pipefail
source /etc/margo-container-devices.env   # MARGO_ROOT
export PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin HOME=/root
D="$MARGO_ROOT/.state/margo/data/container-devices"
CD="$MARGO_ROOT/deploy/container-devices.sh"
touch "$D/log.txt"
exec >>"$D/log.txt" 2>&1

status() { # state message
  python3 - "$D/status.json" "$1" "$2" <<'PY'
import datetime, json, os, sys
p, state, msg = sys.argv[1:]
d = {"state": state, "message": msg, "at": datetime.datetime.now(datetime.timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ")}
with open(p + ".tmp", "w") as f:
    json.dump(d, f)
os.replace(p + ".tmp", p)
PY
}

while :; do
  REQ=$(ls "$D/requests/"*.json 2>/dev/null | sort | head -1)
  [ -n "$REQ" ] || break
  ARGS=$(python3 - "$REQ" <<'PY'
import json, shlex, sys
r = json.load(open(sys.argv[1]))
a = r.get("action")
if a == "add":
    out = ["add", "--count", str(int(r.get("count") or 1))]
    if r.get("claim"): out.append("--claim")
    if r.get("site"): out += ["--site", r["site"]]
    if r.get("line"): out += ["--line", r["line"]]
elif a == "remove":
    out = ["remove", "--all"] if r.get("name") == "all" else ["remove", r.get("name", "")]
else:
    out = []
print(shlex.join(out))
PY
)
  rm -f "$REQ"
  [ -n "$ARGS" ] || { echo "!!! invalid request"; status failed "invalid request"; continue; }
  echo "=== $(date -u +%FT%TZ) container-devices.sh $ARGS"
  status running "$ARGS"
  if eval bash "\"$CD\"" "$ARGS"; then status done "$ARGS"; else echo "!!! failed: $ARGS"; status failed "$ARGS"; fi
done
# keep the log short
tail -n 400 "$D/log.txt" > "$D/log.tmp" && mv "$D/log.tmp" "$D/log.txt"
