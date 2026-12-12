#!/bin/bash
# App Developer side: publishes the sample Application Packages and their
# components to the OCI registry, then communicates the repository names to
# the WFM (registers them in the catalog).
set -euo pipefail
source "$(dirname "$0")/env.sh"
M="${STATE_DIR}/margo"
REGISTRY="${EDGE_HOST_IP}:${PORT_REGISTRY}"
GW_IMG=localhost/margo/gateway:1.0.0
WORK=$(mktemp -d)
trap 'rm -rf "$WORK"' EXIT
cp -r "$MARGO_ROOT/packages/." "$WORK/"
# resolve the ${REGISTRY} placeholder used in the sample documents
find "$WORK" -type f \( -name '*.yaml' -o -name '*.env' \) -exec sed -i "s#\${REGISTRY}#${REGISTRY}#g" {} +

# Hello World 1.1.0 (newer version for the upgrade scenario)
cp -r "$WORK/hello-world/package" "$WORK/hello-world/package-1.1.0"
sed -i 's/version: "1.0.0"/version: "1.1.0"/; s/tagline: .*/tagline: Greets the plant floor — now with a configurable subtitle./' "$WORK/hello-world/package-1.1.0/margo.yaml"
printf '## 1.1.0\n\n- Default banner color changed to blue.\n\n## 1.0.0\n\n- Initial release.\n' > "$WORK/hello-world/package-1.1.0/resources/release-notes.md"
sed -i 's/    value: "#ee0000"/    value: "#0066cc"/' "$WORK/hello-world/package-1.1.0/margo.yaml"
# Line Monitor 2.2.0 (the vendor's next release, for the fleet upgrade scenario)
cp -r "$WORK/line-monitor/package" "$WORK/line-monitor/package-2.2.0"
sed -i 's/version: "2.1.0"/version: "2.2.0"/; s/^    value: 60$/    value: 30/' "$WORK/line-monitor/package-2.2.0/margo.yaml"
printf '## 2.2.0\n\n- Faster OEE refresh (default polling every 30 seconds).\n\n## 2.1.0\n\n- Helm chart and Compose components.\n' > "$WORK/line-monitor/package-2.2.0/resources/release-notes.md"

tool() { sudo podman run --rm --network "$PODMAN_NET" -v "$M/data:/data:ro,z" -v "$WORK:/work:ro,z" $GW_IMG "$@"; }

tool push-compose -repo margo/components/hello-web -version 1.0.0 -dir /work/hello-world/components/hello-web -name hello-web -description "Hello World web page"
tool push-compose -repo margo/components/monitor-db -version 2.1.0 -dir /work/line-monitor/components/monitor-db -name monitor-db -description "Line Monitor cache"
tool push-compose -repo margo/components/monitor-web -version 2.1.0 -dir /work/line-monitor/components/monitor-web -name monitor-web -description "Line Monitor dashboard"
tool push-compose -repo margo/components/inspector -version 1.0.0 -dir /work/vision-inspector/components/inspector -name inspector -description "Vision Inspector"

# Helm chart (OCI) for the Helm deployment profile
helm package "$WORK/line-monitor/charts/line-monitor" -d "$WORK" >/dev/null
helm push "$WORK/line-monitor-2.1.0.tgz" "oci://${REGISTRY}/margo/charts" --ca-file "$M/margo-infra-ca.crt" 2>&1 | grep -i digest || true

tool publish -repo margo/apps/hello-world -dir /work/hello-world/package
tool publish -repo margo/apps/hello-world -dir /work/hello-world/package-1.1.0
tool publish -repo margo/apps/line-monitor -dir /work/line-monitor/package
tool publish -repo margo/apps/line-monitor -dir /work/line-monitor/package-2.2.0
tool publish -repo margo/apps/vision-inspector -dir /work/vision-inspector/package

for r in margo/apps/hello-world margo/apps/line-monitor margo/apps/vision-inspector; do
  curl -sf -X POST -H 'Content-Type: application/json' -d "{\"repository\":\"$r\"}" \
    "http://127.0.0.1:${PORT_GW_ADMIN}/wfm/v1/catalog" >/dev/null && log "registered $r with the WFM"
done
