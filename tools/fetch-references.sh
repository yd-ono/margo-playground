#!/bin/bash
# Fetches the upstream sources this demo builds on into references/ (not kept in
# this repository): flightctl (used unmodified by deploy/20-flightctl.sh), the
# Margo specification (Preview Release 4, API 1.0.0-rc.4) and the two deployment
# technology specifications that were split out of it (Helm and Compose). All
# are pinned to the commits the demo was built with. A checkout that already
# exists is moved to the pinned commit when the pin has changed.
# Usage: tools/fetch-references.sh
set -euo pipefail
cd "$(dirname "$0")/.."
fetch() { # dir url commit
  local d="references/$1"
  if [ -d "$d/.git" ]; then
    if [ "$(git -C "$d" rev-parse HEAD)" = "$3" ]; then echo "$d exists at $3"; return; fi
    git -C "$d" cat-file -e "$3^{commit}" 2>/dev/null || git -C "$d" fetch -q origin
    git -C "$d" -c advice.detachedHead=false checkout -q "$3"
    echo "$d moved to $3"; return
  fi
  git clone -q "$2" "$d"
  git -C "$d" -c advice.detachedHead=false checkout -q "$3"
  echo "$d at $3"
}
mkdir -p references
fetch flightctl https://github.com/flightctl/flightctl.git 21e74d5bb363b7407d70811c7e6f6d9f178b040e
fetch specification https://github.com/margo/specification.git 21f612936f8a62517acd8bfcab96b98ae95df82d
fetch deployment-specification-helm https://github.com/margo/deployment-specification-helm.git 37de1f219867281b08d142289baa882aed5c415b
fetch deployment-specification-compose https://github.com/margo/deployment-specification-compose.git 86b0f849900a86454f1c6969436934f65dcac2b0
