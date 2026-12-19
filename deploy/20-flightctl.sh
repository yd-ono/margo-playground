#!/bin/bash
# Deploys the flightctl control plane (the Margo WFM back-end) from the upstream,
# unmodified images. Only configuration is supplied; no flightctl source is changed.
set -euo pipefail
source "$(dirname "$0")/env.sh"

F="${STATE_DIR}/flightctl"
sudo mkdir -p "$F"/{pki,encryption,api,worker,periodic,migrate,delta-worker,registries.conf.d,certs-trust}

# --- PKI: generated with flightctl's own scripts --------------------------------
if [ ! -f "$F/pki/ca.crt" ]; then
  log "generating flightctl PKI (upstream generate-certificates.sh)"
  sudo bash "$FCTL_SRC/deploy/helm/flightctl/scripts/generate-certificates.sh" --cert-dir "$F/pki" \
    --api-san "$EDGE_HOST_IP" --api-san margo-flightctl-api --api-san flightctl-api \
    --api-san localhost --api-san 127.0.0.1 --api-san "$(hostname)" >/dev/null
fi
if [ ! -f "$F/encryption/key" ]; then
  sudo bash "$FCTL_SRC/deploy/helm/flightctl/scripts/generate-encryption-key.sh" --encryption-dir "$F/encryption" >/dev/null
fi

# --- secrets ----------------------------------------------------------------------
if [ ! -f "$F/secrets.env" ]; then
  gen() { openssl rand -hex 16; }
  sudo tee "$F/secrets.env" >/dev/null <<S
PG_MASTER_PASSWORD=$(gen)
PG_USER_PASSWORD=$(gen)
PG_MIGRATOR_PASSWORD=$(gen)
KV_PASSWORD=$(gen)
S
  sudo chmod 600 "$F/secrets.env"
fi
eval "$(sudo cat "$F/secrets.env")"

# --- service configuration ---------------------------------------------------------
sudo tee "$F/api/config.yaml" >/dev/null <<Y
database:
  hostname: margo-flightctl-db
  type: pgsql
  port: 5432
  name: flightctl
service:
  address: ":3443"
  agentEndpointAddress: ":7443"
  baseUrl: https://${EDGE_HOST_IP}:${PORT_FCTL_API}/
  baseAgentEndpointUrl: https://${EDGE_HOST_IP}:${PORT_FCTL_AGENT}/
  baseUIUrl: http://${EDGE_HOST_IP}:${PORT_UI}
  altNames: ["${EDGE_HOST_IP}", "margo-flightctl-api", "localhost"]
  rateLimit:
    enabled: false
kv:
  hostname: margo-flightctl-kv
  port: 6379
auth:
  insecureSkipTlsVerify: true
  oidc:
    providerType: oidc
    displayName: Margo WFM Gateway
    issuer: http://margo-gateway:8090/oidc
    clientId: flightctl-client
    enabled: true
    usernameClaim: ["preferred_username"]
    organizationAssignment:
      type: static
      organizationName: default
    roleAssignment:
      type: static
      roles: ["flightctl-admin"]
encryption:
  activeKeyID: default
  keys:
    - id: default
      path: /root/.flightctl/encryption/key
Y
sudo tee "$F/worker/config.yaml" >/dev/null <<Y
database: {hostname: margo-flightctl-db, type: pgsql, port: 5432, name: flightctl}
ca:
  internalConfig:
    certStore: /root/.flightctl/certs/enrollment
kv: {hostname: margo-flightctl-kv, port: 6379}
service: {}
worker: {}
encryption:
  activeKeyID: default
  keys: [{id: default, path: /root/.flightctl/encryption/key}]
Y
sudo tee "$F/periodic/config.yaml" >/dev/null <<Y
database: {hostname: margo-flightctl-db, type: pgsql, port: 5432, name: flightctl}
kv: {hostname: margo-flightctl-kv, port: 6379}
service: {}
encryption:
  activeKeyID: default
  keys: [{id: default, path: /root/.flightctl/encryption/key}]
Y
# flightctl 1.5 holds renders of standalone devices until the delta worker has
# prepared image deltas (none are configured here, so it completes at once).
sudo tee "$F/delta-worker/config.yaml" >/dev/null <<Y
database: {hostname: margo-flightctl-db, type: pgsql, port: 5432, name: flightctl}
kv: {hostname: margo-flightctl-kv, port: 6379}
service: {}
worker: {}
deltaGeneration:
  maxConcurrentDeltaGenerations: 2
  timeout: 30m
  completionTimeout: 10m
  maxWaitForDelta: 0s
encryption:
  activeKeyID: default
  keys: [{id: default, path: /root/.flightctl/encryption/key}]
Y
sudo tee "$F/migrate/config.yaml" >/dev/null <<Y
database: {hostname: margo-flightctl-db, type: pgsql, port: 5432, name: flightctl}
Y

run() { # name, args...
  local n=$1; shift
  if sudo podman container exists "$n"; then sudo podman rm -f "$n" >/dev/null; fi
  sudo podman run -d --name "$n" --network "$PODMAN_NET" --restart=always "$@" >/dev/null
  log "started $n"
}

# --- database & key/value store ----------------------------------------------------------
sudo podman volume exists margo-flightctl-db || sudo podman volume create margo-flightctl-db >/dev/null
if ! sudo podman container exists margo-flightctl-db; then
  run margo-flightctl-db \
    -e POSTGRESQL_DATABASE=flightctl -e POSTGRESQL_USER=flightctl_app -e POSTGRESQL_MASTER_USER=admin \
    -e POSTGRESQL_MAX_CONNECTIONS=200 -e PGPASSWORD="$PG_MASTER_PASSWORD" \
    -e POSTGRESQL_MASTER_PASSWORD="$PG_MASTER_PASSWORD" -e POSTGRESQL_PASSWORD="$PG_USER_PASSWORD" \
    -v margo-flightctl-db:/var/lib/pgsql/data:Z \
    -v "$FCTL_SRC/deploy/podman/flightctl-db/flightctl-db-config/enable-superuser.sh:/usr/share/container-scripts/postgresql/start/enable-superuser.sh:ro,z" \
    "$PG_IMAGE"
fi
if ! sudo podman container exists margo-flightctl-kv; then
  run margo-flightctl-kv -e KV_PASSWORD="$KV_PASSWORD" \
    -v "$FCTL_SRC/deploy/podman/flightctl-kv/flightctl-kv-config/valkey.conf:/usr/local/etc/valkey/valkey.conf:ro,z" \
    "$KV_IMAGE" /bin/sh -c 'exec valkey-server /usr/local/etc/valkey/valkey.conf --requirepass ${KV_PASSWORD}'
fi

log "waiting for postgres"
# The image first runs a temporary server (Unix socket only) for its setup scripts, stops it
# and then starts the real one as the container's main process. Readiness is checked on that
# one, over TCP, so that the database setup below does not start during the restart.
for i in $(seq 1 90); do
  [ "$(sudo podman exec margo-flightctl-db cat /proc/1/comm 2>/dev/null)" = postgres ] && \
  sudo podman exec margo-flightctl-db pg_isready -h 127.0.0.1 -U postgres >/dev/null 2>&1 && \
  sudo podman exec margo-flightctl-db psql -U postgres -tAc "select 1 from pg_roles where rolname='flightctl_app'" 2>/dev/null | grep -q 1 && break
  sleep 2
done

# --- database users + schema migration (one-shot, upstream db-setup image) --------------------------
log "initializing database users and running migrations"
sudo podman run --rm --network "$PODMAN_NET" \
  -e DB_HOST=margo-flightctl-db -e DB_PORT=5432 -e DB_NAME=flightctl -e DB_APP_USER=flightctl_app \
  -e DB_MIGRATION_USER=flightctl_migrator -e DB_ADMIN_USER=admin \
  -e DB_ADMIN_PASSWORD="$PG_MASTER_PASSWORD" -e DB_MIGRATION_PASSWORD="$PG_MIGRATOR_PASSWORD" -e DB_APP_PASSWORD="$PG_USER_PASSWORD" \
  "$FCTL_REG/flightctl-db-setup-el9:$FCTL_TAG" /bin/bash -c 'set -euo pipefail; envsubst < /app/deploy/scripts/setup_database_users.sql > /tmp/u.sql && PGPASSWORD="$DB_ADMIN_PASSWORD" psql -q -v ON_ERROR_STOP=1 -h "$DB_HOST" -p "$DB_PORT" -U "$DB_ADMIN_USER" -d "$DB_NAME" -f /tmp/u.sql' >/dev/null 2>&1
sudo podman run --rm --network "$PODMAN_NET" \
  -e DB_MIGRATION_USER=flightctl_migrator -e DB_PASSWORD="$PG_MIGRATOR_PASSWORD" -e DB_MIGRATION_PASSWORD="$PG_MIGRATOR_PASSWORD" \
  -v "$F/migrate/config.yaml:/root/.flightctl/config.yaml:ro,z" \
  "$FCTL_REG/flightctl-db-setup-el9:$FCTL_TAG" /usr/local/bin/flightctl-db-migrate 2>&1 | tail -2

# trust bundle for the worker (renders Helm charts from the Margo component registry)
sudo cp /etc/pki/tls/certs/ca-bundle.crt "$F/certs-trust/ca-bundle.crt"
if [ -f "${STATE_DIR}/margo/pki/margo-ca.crt" ]; then
  sudo sh -c "cat '${STATE_DIR}/margo/pki/margo-ca.crt' >> '$F/certs-trust/ca-bundle.crt'"
fi

COMMON=(--security-opt label=disable -e HOME=/root -e DB_USER=flightctl_app -e DB_PASSWORD="$PG_USER_PASSWORD" -e KV_PASSWORD="$KV_PASSWORD"
        -v "$F/encryption:/root/.flightctl/encryption:ro,z")

run margo-flightctl-api "${COMMON[@]}" \
  -p ${PORT_FCTL_API}:3443 -p ${PORT_FCTL_AGENT}:7443 \
  -v "$F/pki/flightctl-api/server.crt:/root/.flightctl/certs/server.crt:ro,z" \
  -v "$F/pki/flightctl-api/server.key:/root/.flightctl/certs/server.key:ro,z" \
  -v "$F/pki/flightctl-api/client-signer.crt:/root/.flightctl/certs/client-signer.crt:ro,z" \
  -v "$F/pki/flightctl-api/client-signer.key:/root/.flightctl/certs/client-signer.key:ro,z" \
  -v "$F/pki/ca-bundle.crt:/root/.flightctl/certs/ca-bundle.crt:ro,z" \
  -v "$F/api/config.yaml:/root/.flightctl/config.yaml:ro,z" \
  "$FCTL_REG/flightctl-api-el9:$FCTL_TAG"

run margo-flightctl-worker "${COMMON[@]}" \
  -v "$F/worker/config.yaml:/root/.flightctl/config.yaml:ro,z" \
  -v "$F/pki/flightctl-api/client-signer.crt:/root/.flightctl/certs/enrollment/client-signer.crt:ro,z" \
  -v "$F/pki/flightctl-api/client-signer.key:/root/.flightctl/certs/enrollment/client-signer.key:ro,z" \
  -v "$F/certs-trust/ca-bundle.crt:/etc/pki/tls/certs/ca-bundle.crt:ro,z" \
  -v "$F/registries.conf.d:/etc/containers/registries.conf.d:ro,z" \
  "$FCTL_REG/flightctl-worker-el9:$FCTL_TAG"

run margo-flightctl-delta-worker "${COMMON[@]}" \
  -v "$F/delta-worker/config.yaml:/root/.flightctl/config.yaml:ro,z" \
  -v "$F/certs-trust/ca-bundle.crt:/etc/pki/tls/certs/ca-bundle.crt:ro,z" \
  -v "$F/registries.conf.d:/etc/containers/registries.conf.d:ro,z" \
  "$FCTL_REG/flightctl-delta-worker-el9:$FCTL_TAG"

run margo-flightctl-periodic "${COMMON[@]}" \
  -v "$F/periodic/config.yaml:/root/.flightctl/config.yaml:ro,z" \
  "$FCTL_REG/flightctl-periodic-el9:$FCTL_TAG"

log "flightctl control plane deployed: https://${EDGE_HOST_IP}:${PORT_FCTL_API} (agent endpoint :${PORT_FCTL_AGENT})"
