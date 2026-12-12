#!/bin/bash
# Fetches the upstream sources this demo builds on into references/ (not kept in
# this repository): flightctl (used unmodified by deploy/20-flightctl.sh) and the
# Margo specification. Both are pinned to the commits the demo was built with.
# Usage: tools/fetch-references.sh
set -euo pipefail
cd "$(dirname "$0")/.."
fetch() { # dir url commit
  if [ -d "references/$1/.git" ]; then echo "references/$1 exists"; return; fi
  git clone -q "$2" "references/$1"
  git -C "references/$1" -c advice.detachedHead=false checkout -q "$3"
  echo "references/$1 at $3"
}
mkdir -p references
fetch flightctl https://github.com/flightctl/flightctl.git 21e74d5bb363b7407d70811c7e6f6d9f178b040e
fetch specification https://github.com/margo/specification.git eb955b9c1acf82934c8eee3e7be580af839f137f
