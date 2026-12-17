#!/usr/bin/env bash
# Take the manual's screenshots from the running UI (deploy/up.sh first).
#   tools/manual-screenshots/run.sh                 every shot, Japanese and English
#   ONLY=fleet,devices tools/manual-screenshots/run.sh
# Output: docs/images/screens/<ja|en>/<id>.png. Rebuild the UI afterwards
# (deploy/30-margo.sh --only ui) so the manual pane serves the new pictures.
set -euo pipefail
ROOT=$(cd "$(dirname "$0")/../.." && pwd)
URL=${URL:-http://localhost:8800} ONLY=${ONLY:-} LANGS=${LANGS:-ja,en}
IMG=mcr.microsoft.com/playwright:v1.49.1-noble
mkdir -p "$ROOT/docs/images/screens"
sudo podman run --rm --network host -e URL="$URL" -e ONLY="$ONLY" -e LANGS="$LANGS" -e OUT=/out -e UI_SRC=/ui-src \
  -v "$ROOT/tools/manual-screenshots:/work:ro,z" -v "$ROOT/ui/src:/ui-src:ro,z" -v "$ROOT/docs/images/screens:/out:z" \
  -v margo-screenshot-npm:/npm "$IMG" sh -c '
    [ -d /npm/node_modules/playwright ] || npm i --prefix /npm --no-save --no-audit --no-fund playwright@1.49.1 >/dev/null
    ln -s /npm/node_modules /tmp/node_modules && cp /work/shoot.mjs /tmp/ && node /tmp/shoot.mjs
    # smaller files: 256-colour palettes keep UI text sharp
    command -v pngquant >/dev/null || { apt-get update -qq && apt-get install -y -qq pngquant; } >/dev/null 2>&1
    if [ -n "$ONLY" ]; then files=$(for i in $(echo "$ONLY" | tr , " "); do ls /out/*/"$i".png; done); else files=$(ls /out/*/*.png); fi
    pngquant --force --skip-if-larger --ext .png --quality 65-90 $files || true'
sudo chown -R "$(id -u):$(id -g)" "$ROOT/docs/images/screens"
