[日本語](gateway.md) | **English**

# Margo Gateway

This design document is for anyone modifying `src/internal/gateway`. The package implements Margo's management server (Workload Fleet Manager), the management side that delivers apps. When you finish reading, you will be able to trace where requests come in, which loop drives what, and where state is kept.

## Design goals

The gateway deals with three kinds of counterparts with very different characters: devices that talk to it through the Workload Management API, the UI and scripts that call the admin API, and flightctl, which sits underneath only in flightctl mode. To handle all three in one process, the design follows these principles.

- On the north side (devices and the UI), expose Margo's Workload Management API, the certificate issuing service (Margo Identity Service) and the admin API for the UI.
- On the south side (flightctl mode only), drive flightctl and also play the role of the management client for each flightctl device. This part is called the flightctl adapter.
- Keep all state in `Store` and save it to `/data/state.json`.
- Identify the caller solely by the SPIFFE ID in the client certificate.

State lives in one place because every listener and loop reads and writes the same data. Authorization is decided by the certificate alone because the Margo specification requires it ([Authorization](https://docs.margo.org/specification/identity/wfm-identity-profile/#authorization)).

## Internal structure

The gateway is a single process with five listeners and five background loops. The diagram below shows how they relate to their callers.

```mermaid
flowchart LR
    subgraph clients["Callers"]
        dev["Management client<br/>simulated devices"]
        ui["UI, scripts"]
        fc["flightctl"]
    end
    subgraph gw["margo-gateway serve"]
        wfm["Workload Management API :443 / :8443<br/>wfmapi.go"]
        mis["Certificate issuing service :9443<br/>mis.go, identity.go"]
        north["Admin API :8080<br/>north.go and others"]
        oidc["OIDC :8090<br/>oidc.go"]
        store[("Store<br/>state.json, blobs")]
        ev["EventLog<br/>(3000 entries in memory)"]
        subgraph loops["Background loops"]
            sync["syncLoop 30 s"]
            enr["enrollmentLoop 10 s"]
            ad["adapterLoop 10 s"]
            fleet["fleetLoop 8 s"]
            mnt["maintenanceLoop 1 h"]
        end
    end
    dev --> wfm
    dev --> mis
    ui --> north
    fc -- "Token verification" --> oidc
    wfm & mis & north --> store
    wfm & mis & north --> ev
    fleet --> store
    sync -- "Device spec (PUT)" --> fc
    ad -- "Device status (GET)" --> fc
    enr -- "Approve enrollment requests" --> fc
    ad --> store
    sync --> store
```

At the center of the diagram is `Store`. Every listener and every loop ends up reading and writing `Store`. The only lines to flightctl come from three loops and OIDC, so in standalone mode that whole part lies dormant.

## Process and listeners

`margo-gateway serve` reads its configuration from environment variables with `ConfigFromEnv()`. `Gateway.Run()` then starts the listeners and loops.

There are four kinds of listeners. `:443` and `:8443` are the Workload Management API, handled by `serveWFM` (`wfmapi.go`); they accept only TLS 1.3 and require a client certificate (identity certificate, SPIFFE Verifiable Identity Document). `:9443` is the certificate issuing service of `serveMIS` (`mis.go`), which speaks HTTPS with a server certificate from the infrastructure CA.

`:8080` is the admin API (`/wfm/v1/...`) of `northHandler` (`north.go`). It has no authentication; instead, it is exposed only on the host's `127.0.0.1:8480`. `:8090` is `oidcIssuer.handler` (`oidc.go`), an OIDC issuer that lets flightctl authenticate the gateway. Every listener starts in both modes, but only flightctl uses OIDC.

There are five loops.

- `syncLoop` (`translate.go`) synchronizes with flightctl. It runs every 30 seconds and whenever it is `kick`ed. In standalone mode, `SyncClient` returns immediately.
- `enrollmentLoop` (`north.go`) automatically approves flightctl enrollment requests. It runs every 10 seconds, and only works when the setting is enabled. flightctl mode only.
- `adapterLoop` (`adapter.go`) is the flightctl adapter. Every 10 seconds it builds the Profile and Deployment Status from the device status. flightctl mode only.
- `maintenanceLoop` (`conformance.go`) checks the management server's own identity certificate every hour and renews it before it expires.
- `fleetLoop` (`fleet.go`) reconciles fleet policies every 8 seconds.

### Main environment variables

The configuration defaults are in `ConfigFromEnv()` in `server.go`. The following table lists the variables you will touch most often when modifying or debugging.

| Variable | Default | Contents |
|---|---|---|
| `SOUTHBOUND` | `none` | `none` (standalone) or `flightctl` |
| `TRUST_DOMAIN` | `margo.demo` | SPIFFE trust domain |
| `WFM_ID` | `flightctl-wfm` | The management server's ID, used in SPIFFE IDs |
| `EXTERNAL_HOST` | `192.168.150.1` | Host address on which the certificate issuing service, registry and so on are exposed |
| `WFM_HOST` | Same as `EXTERNAL_HOST` | Address of the Workload Management API (`192.168.150.2` in the deployment) |
| `REGISTRY_HOST` | `<EXTERNAL_HOST>:5050` | The registry as seen from devices |
| `REGISTRY_API` | `margo-registry:5000` | The registry as seen from the gateway |
| `SSH_KEY`, `SSH_USER` | `/ssh/id_ed25519`, `margo` | SSH terminal in standalone mode |
| `FLIGHTCTL_API` | `https://margo-flightctl-api:3443` | flightctl's API |
| `SIMULATOR_URL` | `http://margo-device-sim:8099` | Device simulator (read directly by `simulator.go`) |

## Persistent state

All of the gateway's state is held by `Store` (`store.go`). It is written to `state.json` on every change. From the host, the file is `.state/margo/data/state.json`.

The biggest parts are the catalog, clients and deployments. `packages` (`AppPackage`) holds the packages registered in the catalog, with the application description and resources of each version. `clients` (`ClientRecord`) are the accepted clients, with their SPIFFE ID, status, role, settings, labels, identity certificate information, manifest and the hash of their enrollment token. The manufacturer and serial number for zero-touch onboarding (`ztp`) and the flightctl device name are stored here too.

`deployments` (`DeploymentRecord`) holds the `ApplicationDeployment` and its YAML, the history of digests, and the status with its history. The synchronization state with flightctl (`SouthboundState`) and the policy that created the deployment (`PolicyID`) are kept here as well. `targets` (`TargetRecord`) are the workload targets and their reported profiles. Their keys have the form `clientId|workloadTargetId`.

The rest is per-feature data. `manufacturers`, `claims` and `attempts` (`Manufacturer`, `DeviceClaim`, `OnboardAttempt`) are the manufacturers trusted for zero-touch onboarding, the acceptance reservations and the devices waiting for acceptance ([zero-touch-and-fleet.en.md](zero-touch-and-fleet.en.md)). `policies` (`FleetPolicy`) are the fleet policies and their state (`status`). `settings` (`GlobalSettings`) holds automatic approval, maintenance, rate limits, the trust bundle sequence number (`misSequence`) and refresh interval, the default acquisition mode and validity period of identity certificates, and rotation.

One thing worth remembering makes the code easier to read. For a client that has a `FlightctlDevice`, `Adapted()` is true. For such a client the adapter plays the role of the management client, so its SPIFFE ID is empty.

Deployment YAML and bundles are stored not in `state.json` but under `/data/blobs`, named by digest (`blobCache`).

State saved by an older version of the Playground still loads. Before Preview Release 4, the Workload Target was stored under the name `deviceId`. `OpenStore` renames it to `workloadTargetId` on load (`margo.UpgradeStoredJSON`). At startup, `rerenderLegacyDeployments` renders again the ApplicationDeployment YAML that was written with the old name. The digest of the YAML changes, so the State Manifest version goes up and the devices receive the re-rendered documents. This only concerns the saved files; the API does not accept the old name.

In the catalog, a package version can be published again under the same version. When `RegisterPackage` notices that the manifest digest of a version has changed, it rebuilds the ApplicationDeployments made from that version with the new application description.

## Request flow in the Workload Management API

A request to the Workload Management API passes four gates in order. The diagram below shows that order and the response returned when a request fails at each gate.

```mermaid
flowchart TD
    A["Request (:443 / :8443)"] --> B{"TLS 1.3 and<br/>client certificate verification<br/>(VerifyPeerCertificate)"}
    B -- "Fail" --> X1["Rejected in TLS<br/>(recorded in the margo-wm channel)"]
    B -- "Pass" --> C{"Accepted and active?<br/>SPIFFE ID matches?"}
    C -- "No" --> X2["403 not-authorized"]
    C -- "Yes" --> D{"Under maintenance?"}
    D -- "Yes" --> X3["503 + Retry-After"]
    D -- "No" --> E{"Rate exceeded?"}
    E -- "Yes" --> X4["429 + Retry-After"]
    E -- "No" --> F["Handler<br/>Profile, State Manifest, YAML,<br/>bundle, Deployment Status"]
    F --> G["Update Store<br/>record event"]
```

The `{workloadTargetId}` in the Profile and Profile mapping paths is a single path segment. A child device's ID arrives with `/` as `%2F`, as in `gw-01%2Fsensor-a`, so `targetSegment` decodes it before passing it to the handler (see [Route Parameters](https://docs.margo.org/specification/margo-management-interface/profiles/#route-parameters) in the specification). A path that still contains a literal `/` matches no endpoint and returns `404`. The `instance` of problem details and the interface monitor record the path as it arrived (still with `%2F`).

By the time a request reaches a handler, the caller's identity is already settled. So the handler never has to work out the caller from the contents of the request. The next section, "Authentication and authorization", explains each gate in detail.

## Authentication and authorization

The caller of the Workload Management API is determined solely by the SPIFFE ID in the client certificate verified by TLS. It is never taken from the request body or path ([Authorization](https://docs.margo.org/specification/identity/wfm-identity-profile/#authorization)). If the gateway trusted an ID in the body, one device could impersonate another and read its deployment instructions.

Verification proceeds in four stages.

1. `VerifyPeerCertificate` verifies the certificate chain against the current trust anchors. During a rotation, it uses both the old and new anchors.
2. The same function checks the shape of the ID. It must have the form `spiffe://<td>/margo/wfm/<wfm-id>/client/<client-id>` and belong to this gateway's trust domain and `wfm-id`.
3. `wfmHandler` looks up `clients`. Unless `status == "active"` and the SPIFFE ID matches, it returns 403 `not-authorized`.
4. `wfmHandler` also applies limits. It returns 503 during maintenance and 429 when the rate is exceeded, adding `Retry-After` to both ([Retry Semantics](https://docs.margo.org/specification/margo-management-interface/api-requirements-and-security/#retry-semantics)).

The rate limit is counted per client. The mechanism lives in `util.go`.

## How the State Manifest is built

The State Manifest (the list of a device's ApplicationDeployments) is the per-device list of deployment instructions ([specification](https://docs.margo.org/specification/margo-management-interface/desired-state/#endpoints-state-manifest)). It is built by `recomputeManifestLocked(clientID)` (`deployments.go`). It is called every time a deployment is created, updated or deleted, and every time a client is approved or registered. The diagram below shows its decision flow.

```mermaid
flowchart TD
    A["Sort deployments with phase == active<br/>by ID"] --> B{"Is the key made by joining ID@digest<br/>the same as last time?"}
    B -- "Same" --> Z["Do nothing<br/>(manifestVersion does not increase)"]
    B -- "Different" --> C["Increment manifestVersion by 1<br/>list deploymentId, digest, sizeBytes, url"]
    C --> D{"At least one deployment?"}
    D -- "Yes" --> E["Build the tar.gz bundle<br/>(margo.BuildBundle)"]
    D -- "No" --> F
    E --> F["Serialize with JCS<br/>use the sha256 as a strong ETag"]
```

The first branch is the important one. If the contents have not changed, `manifestVersion` does not increase. This way, no matter how many times the function is called, devices are not handed pointless polling results.

The `url` of each list element has the form `/api/v1/deployments/{id}/{digest}` ([Individual Deployment YAML](https://docs.margo.org/specification/margo-management-interface/desired-state/#endpoints-individual-deployment-yaml)). The digest of a deployment YAML is the sha256 of the output of `yaml.Marshal` (`renderDoc`, [Digest](https://docs.margo.org/specification/margo-management-interface/desired-state/#protocol-digest)).

The bundle ([Deployment Bundle](https://docs.margo.org/specification/margo-management-interface/desired-state/#endpoints-deployment-bundle)) is a tar.gz containing each YAML as `<id>.yaml`. Files are ordered by name and their modification times are zeroed, so the same contents always produce the same digest. The latest 50 are kept in an allow list per client.

The ETag is `"sha256:..."` of the body serialized with `margo.CanonicalJSON` (RFC 8785 JCS) ([ETag and Caching](https://docs.margo.org/specification/margo-management-interface/desired-state/#protocol-etag-and-caching)). JCS is used so that the ETag stays the same even if key order or whitespace differ.

### Delivery through the Workload Management API

The State Manifest is delivered through four endpoints.

`GET /api/v1/deployments` returns the list itself. If `Accept` does not match, it returns 406. It adds `ETag` and `Cache-Control: private`, and returns 304 if `If-None-Match` matches.

`GET /api/v1/deployments/{id}/{digest}` returns an individual YAML. It only returns digests it has issued in the past for the caller's deployments. Anything out of scope also gets 404 `deployment-not-found`, so it is indistinguishable from something that does not exist. The response can be cached as `immutable` and supports gzip.

`GET /api/v1/bundles/{digest}` returns a bundle. Only digests in the client's allow list are served; anything else gets 404 `invalid-bundle`.

`POST /api/v1/deployments/{id}/status` receives the deployment status (Deployment Status). It validates the body and returns 201 the first time and 200 from then on. It returns 422 when `adoptedManifestVersion` is greater than any issued value, or when components are missing or extra ([Deployment Status](https://docs.margo.org/specification/margo-management-interface/deployment-status/#response-codes)).

When `removed` is reported for a deployment that is being deleted (`deleting`), the record becomes `deleted`. If `AutoPurge` is set by a demo reset, the record itself is removed as well.

## Translation to flightctl

From here on, the topic is flightctl mode. In this mode, `SyncClient` (`translate.go`) translates a client's desired state into a flightctl device spec. It then replaces the spec wholesale with `PUT /api/v1/devices/{name}`. No Margo management client is delivered to the device. The diagram below shows two inputs merging into one device spec.

```mermaid
flowchart LR
    subgraph in["Margo side"]
        dep["The client's<br/>active deployments"]
        plat["Device owner's<br/>platform configuration"]
    end
    subgraph conv["SyncClient"]
        wa["workloadApps<br/>component → app"]
        ps["platformSpec<br/>collector, configuration files"]
        chk{"Check placement constraints,<br/>child targets, retirement"}
    end
    spec["flightctl device spec<br/>(PUT /api/v1/devices/{name})"]
    dep --> chk -- "Pass" --> wa --> spec
    chk -- "Hold back" --> err["SouthboundState.Error"]
    plat --> ps --> spec
```

One input is the device owner's platform. `platformSpec` places two files through inline config: `/etc/margo/otel-collector.yaml`, and `/etc/containers/containers.conf.d/50-margo-otel.conf`, which holds the environment variables that tell containers where to send OTLP. On top of that, it delivers the collector as the compose app `margo-otel-collector`. Kubernetes devices (label `margo.org/k8s=true`) also get the Helm app `margo-otel-k8s`. Images are pinned by digest (`pinned`).

Conversely, what is *not* delivered is clearly defined too: `client.yaml`, identity certificates, enrollment tokens and trust bundles. The device's identity comes from flightctl, so Margo credentials are not needed.

The other input is the deployment's workloads. `workloadApps` turns components into flightctl apps. App names come from `AppName()` and take the form `m-<first 8 characters of id>-<component name>`. For Compose components, files other than `compose.yaml` are delivered to `/var/lib/margo/components/<app>/`, and references are rewritten to absolute paths. Helm components install the OCI chart into the namespace `margo-<first 8 characters of id>`.

### What translation holds back

Not every deployment is passed to flightctl as is. In the following cases, the deployment is held back or handled differently.

A deployment addressed to a child of a see-thru gateway (`workloadTargetId` contains `/`) gets the error `child workload targets need a see-thru gateway WFM client (standalone mode)`. Delivering to a child requires a management client running on the gateway device.

A deployment that was forced even though its placement constraints are not met (`Placement.Eligible` is false) is held back and not passed to flightctl (`withheld: the placement constraints are not satisfied by ...`). It is treated as if the adapter, acting as the device's management client, evaluated the placement and declined.

Retired (`retired`) clients are not synchronized. Management simply stops, so the running workloads remain.

When flightctl returns 400, the gateway removes deployments one at a time to isolate the cause. It drops only the bad deployment and applies the rest. If the spec is the same as last time, it is not sent; the sha256 of the spec is remembered in `lastSpecHash` for comparison.

### Synchronization result

The result is kept in each deployment's `SouthboundState` (`Synced`, `Error`, app names). The first time a new version (`Digest`) of a deployment is evaluated, the `manifestVersion` at that moment is recorded in `SouthboundState.ManifestVersion`. The adapter reports this as `adoptedManifestVersion`.

In standalone mode, `SyncClient` returns immediately and the client installs things itself ([deployment-modes.en.md](deployment-modes.en.md)).

## flightctl adapter

On a device in flightctl mode, only the flightctl agent runs. That leaves nobody to do the client's job in the Margo specification, namely reporting the Profile and the deployment status. The flightctl adapter in `adapter.go` fills this gap. It plays the role of the management client on behalf of each device. For the history of this design, see [design proposal 002](../enhancements/mep-002-flightctl-adapter.en.md).

`Run()` starts `adapterLoop` only when `g.Fctl != nil` (`SOUTHBOUND=flightctl`). `adapterLoop` calls `adaptAll` every 10 seconds. One round looks like the diagram below.

```mermaid
sequenceDiagram
    autonumber
    participant AL as adapterLoop (every 10 s)
    participant FC as flightctl API
    participant AD as adaptDevice
    participant ST as Store
    loop For each client with a FlightctlDevice
        AL->>FC: Get the device
        FC-->>AL: status.systemInfo, applications, updated
        AL->>AD: Build the Profile with adapterProfile
        AD->>ST: Save TargetRecord only when changed (Revision+1)
        AD->>AD: Build per-deployment status with appState
        AD->>ST: Record with applyStatusLocked only when changed
        AD->>ST: Event (flightctl channel, ADAPT)
    end
```

The "only when changed" that appears twice in the diagram is the crux. Writing the same contents every 10 seconds would fill the history and the event log with meaningless lines.

### Building the Profile

`adapterProfile` builds Margo's device capabilities (Profile; the [Compose](https://github.com/margo/deployment-specification-compose/blob/pre-draft/specification/margo-management-interface/compose-profile-characteristics.md) and [Helm](https://github.com/margo/deployment-specification-helm/blob/pre-draft/specification/margo-management-interface/helm-profile-characteristics.md) deployment technology specifications) from the `status.systemInfo` of the flightctl device.

The nameplate information `x-margo-demo/nameplate` (a characteristic of this Playground) gets `biosVendor` (or `Unknown` if absent), `productName` and `productSerial`. If there is no `productSerial`, `productUuid` is used, and failing that, the device name.

The CPU entry `margo.org/resource/cpu` is built from the larger of `cpuCores` and `cpuProcessors`, plus `architecture`. Architectures are mapped from `x86_64` to `amd64` and from `aarch64` to `arm64`. The memory entry `margo.org/resource/memory` uses `customInfo.margoMemoryAvailableGiB`, falling back to `memoryTotalKb`. The storage entry `margo.org/resource/storage` is `customInfo.margoStorageAvailableGiB`.

The rest are presence checks. If `netInterfaceDefault` exists, one `ethernet` is added to `margo.org/interfaces`. The peripherals `margo.org/peripherals` are reported as an empty list, because flightctl does not know them. If the flightctl app `margo-otel-collector` is `Running`, the Playground characteristic `x-margo-demo/services` is set to `otelCollector: true`. For deployment types, Compose is always supported, and Helm is supported when the label `margo.org/k8s=true` is present.

Host information (`hostname`, `kernel`, `distroName`, `distroVersion`, `netIpDefault`, `agentVersion` and so on) goes into the Profile extension `x-margo-demo-extensions.host`. `agent` is `flightctl-agent (via Margo Gateway adapter)` and `mode` is `flightctl`.

The Profile is saved only when its contents change. It is saved to the target (`TargetRecord`) in the same form as `PUT /api/v1/profile`, and `Revision` is incremented. No child targets are created, so any target other than the device itself is deleted. If `lastSeen` is newer, the client's last-connected time is advanced as well.

The device owner makes the flightctl agent report these values through its configuration. `deploy/50-edge-vms.sh` places `/etc/flightctl/conf.d/50-margo-system-info.yaml`, which lists the `system-info` items. It also places the custom-info scripts `/usr/lib/flightctl/custom-info.d/margoStorageAvailableGiB` and `margoMemoryAvailableGiB`. All of these are configuration files, so the flightctl source is not modified.

### Building the Deployment Status

`adaptDevice` builds the per-deployment deployment status ([specification](https://docs.margo.org/specification/margo-management-interface/deployment-status/#status-attributes)) from the device's `status.applications` and `status.updated`. Components are matched with flightctl apps by the name `AppName(deploymentId, component)`.

A component's state is decided by checking the following conditions from the top and taking the first one that matches. The order matters, so be careful where you put any condition you add.

1. If the deployment is being deleted and the app still exists (or is updating): `removing`.
2. If the deployment is being deleted and the app is gone: `removed`.
3. If translation to flightctl held it back because of placement constraints: `failed` (`PLACEMENT_CONSTRAINTS_NOT_SATISFIED`).
4. If flightctl did not accept the spec (any other `SouthboundState.Error`): `failed` (`FLEET_MANAGER_REJECTED`).
5. If it has not been passed to flightctl yet (`Synced` is false): `pending`.
6. If the app is `Running` or `Completed`: `installed`.
7. If the app is `Preparing`, `Starting` or `Unknown`: `installing`.
8. If the app is `Error`, `Stopped` and so on: `failed` (`CONTAINER_EXITED`).
9. If there is no app and the device update failed (`updated.status` is `OutOfDate` and `info` contains fail): `failed` (`INSTALL_FAILED`).
10. If the app does not exist yet: `installing`.

The state of the whole deployment is decided by aggregating the component states with `margo.AggregateState`. When it is `failed`, the first error is attached.

`adoptedManifestVersion` uses `SouthboundState.ManifestVersion`, which is the `manifestVersion` at the time that version was passed to flightctl. Only for a deployment being deleted is the current `manifestVersion` used instead, because deletion is communicated by disappearing from the State Manifest ([Adopted Manifest Version](https://docs.margo.org/specification/margo-management-interface/deployment-status/#adopted-manifest-version)).

If the result is the same as last time, nothing is recorded. When it changes, it is recorded with `applyStatusLocked` (`wfmapi.go`), the same function the Workload Management API uses. Appending to the history and turning `removed` into `deleted` follow exactly the same path as when a device sends a report. This keeps the meaning of states from splitting in two when the adapter is added. The mapping table for users is in [deployment-statuses.en.md](../../user/references/deployment-statuses.en.md#status-mapping-in-flightctl-mode).

### Restrictions in the admin API

`Adapted()` clients have neither Margo credentials nor client settings. For that reason, some admin API operations are restricted (`north.go`).

Approving an enrollment request (`ApproveEnrollment`) always sets the role to `device`. It leaves the SPIFFE ID empty and creates no enrollment token. When the flightctl device changes, the old targets are deleted.

Among `POST /clients/{id}/{action}`, `rotate-svid`, `acquisition`, `reenroll` and `sign-csr` return 409. `PUT /clients/{id}/settings` (polling, downtime, child targets) also returns 409. The flightctl agent follows its own update policy. These clients are also left out when counting the progress of a certificate rotation (`identity.go`).

## Event log

`EventLog` (`util.go`) is the record of communication shown in the UI's "Interface monitor". It keeps the latest 3000 entries in memory. Each event carries a sequence number `seq`, so you can fetch only the difference with `GET /wfm/v1/events?since=<seq>&channel=<name>&limit=<count>`.

Records are divided into channels.

- `margo-wm`: every request and response of the Workload Management API (method, path, status, headers, the first 4000 characters of the body) and rejections in mutual TLS.
- `mis`: fetching of the discovery document and trust bundle, signing of certificate signing requests (Certificate Signing Request), issuing of identity certificates, zero-touch onboarding (method `ZTP`) and its rejections.
- `registry`: requests from the gateway to the registry.
- `flightctl`: calls to the flightctl API, console sessions, and the adapter's derivation of Profile and deployment status (method `ADAPT`, path `profile/<id>` or `deployments/<id>/status`).
- `gateway`: internal processing (issuing manifests, creating deployments, changing settings, SSH terminals and so on).

The comment on the `Event` type also mentions a `north` channel, but the current code does not use it.

## Source code map

This section collects the explanations so far by file. Use it to find which file holds the behavior you want to change.

| Category | File | Responsibility |
|---|---|---|
| Foundation | `server.go` | `Config`, the `Gateway` struct, `New()`, `InitPKI()`, `Run()`, `Standalone()`, writing JSON and RFC 9457 Problems |
| Foundation | `store.go` | Types of the persistent state and `Store`. Writes atomically to `/data/state.json` |
| Foundation | `util.go` | Event log, content-addressed blob cache, per-client rate limits |
| Margo API | `wfmapi.go` | Workload Management API. Mutual TLS verification, authorization by accepted clients, maintenance (503) and rate limits (429), Profile, Profile mapping, State Manifest, deployment YAML, bundles, Deployment Status |
| Margo API | `mis.go` | Certificate issuing service. `/.well-known/margo`, `/.well-known/spiffe/bundle.json`, `/enroll/v1/svid` |
| Margo API | `identity.go` | Loading the certificate infrastructure, the management server's identity certificate, issuing identity certificates to clients (installed / enrolled), signing certificate signing requests, rotating trust anchors |
| Admin API | `north.go` | Routing of the admin API (`northHandler`) and its handlers. Catalog, devices, enrollment requests, client actions, deployments, certificates, events, metrics |
| Admin API | `catalog.go` | Registering application packages (tag list → manifest → blobs) and publishing them (`PublishPackage`) |
| Admin API | `deployments.go` | Creating, updating and deleting deployments, importing from YAML, validating parameters, recomputing the State Manifest |
| Admin API | `ports.go` | Detecting host port conflicts on the same device (an add-on outside the Margo specification) |
| standalone | `standalone.go` | Device registration, bootstrap script, the vendor extension `client-config`. When a device that was used in flightctl mode is registered again, it deletes the derived targets, and when the role changes it resets the settings to their defaults |
| standalone | `console_ssh.go` | SSH relay for the UI terminal |
| flightctl | `translate.go` | Validation of Compose archives, translation to flightctl apps, the device platform spec, `SyncClient`, `syncLoop` |
| flightctl | `adapter.go` | flightctl adapter (`adapterLoop`, `adapterProfile`, `appState`, `adaptDevice`) |
| flightctl | `flightctl.go` | Client for the flightctl REST API (v1beta1). Devices, enrollment requests, approval, spec replacement, agent configuration |
| flightctl | `console.go` | WebSocket relay for the UI terminal (flightctl console) |
| flightctl | `oidc.go` | Minimal OIDC issuer (discovery, key set of signing keys, token issuance) |
| User stories | `ztp.go` | Zero-touch onboarding (custom extension, standalone). Trusting manufacturers, acceptance reservations, recording devices waiting for acceptance, verifying factory certificates (Initial Device Identifier) (`verifyIDevIDLocked`) and creating clients (`ztpOnboardLocked`), the common image (`apiZTPImage`) |
| User stories | `fleet.go` | Fleet management (a feature of the management server). Policies and the reconciliation loop (`fleetLoop`, `reconcilePolicy`, `removeOrphans`), per-site state (`apiFleet`), site settings (`apiFleetSettings`), deployment patterns, labels (`apiClientLabels`) |
| User stories | `simulator.go` | Integration with the device simulator. Trusting the simulated manufacturer, reservations, power-on, delete all |
| Demo tools | `conformance.go` | Built-in conformance tests (`POST /wfm/v1/conformance/run`) and `maintenanceLoop` |
| Demo tools | `playground.go` | API playground. Sends real mutual TLS requests to the Workload Management API as the virtual client `ui-playground` |
| Demo tools | `demo.go` | Demo reset (`POST /wfm/v1/demo/reset`). Deletes fleet policies before deployments. Devices onboarded through zero-touch onboarding are deleted right away if simulated, and after their apps are removed if real |

## Admin API reference

The following table lists the endpoints registered by `northHandler` in `north.go`. All of them are under `/wfm/v1`. When you add a feature to the UI, first check here whether an API you can use already exists.

| Category | Endpoints |
|---|---|
| General | `GET /info` (includes `mode`), `GET /overview`, `GET`/`PUT /settings` |
| Catalog | `GET /registry/repositories`, `POST /registry/publish`, `GET`/`POST /catalog`, `GET`/`DELETE /catalog/{repo...}`, `GET /resources/{digest}`, `POST /evaluate` |
| Devices | `GET /devices`, `GET /enrollments`, `POST /enrollments/{name}/approve`, `POST /enrollments/{name}/reject`, `GET /clients/{id}`, `POST /clients`, `GET /clients/{id}/bootstrap`, `PUT /clients/{id}/settings`, `POST /clients/{id}/{action}`, `DELETE /clients/{id}`, `GET /clients/{id}/console`, `PUT /clients/{id}/labels` |
| Zero-touch onboarding | `GET /ztp`, `GET /ztp/image`, `POST /ztp/manufacturers`, `PUT`/`DELETE /ztp/manufacturers/{id}`, `POST /ztp/claims`, `DELETE /ztp/claims/{key}` |
| Fleet | `GET /fleet`, `POST /fleet/policies`, `PUT`/`DELETE /fleet/policies/{id}`, `POST /fleet/policies/{id}/{action}` (`pause`, `resume`), `GET /fleet/policies/{id}/export`, `POST /fleet/import`, `PUT /fleet/settings`, `GET /simulator`, `POST`/`DELETE /simulator/devices` |
| Deployments | `GET`/`POST /deployments`, `POST /deployments/yaml`, `GET`/`PUT`/`DELETE /deployments/{id}`, `POST /playground` |
| Certificates | `GET /identity`, `GET /identity/rotation`, `POST /identity/rotation/{step}`, `PUT /identity/settings` |
| Other | `GET /events`, `GET /metrics` (proxy to Prometheus), `GET /provisioning/agent-config`, `POST /conformance/run`, `POST /demo/reset` |

The `action` of `POST /clients/{id}/{action}` can be `retire`, `reinstate`, `rotate-svid`, `acquisition`, `reenroll`, `sign-csr` or `observability`.

## Tips for modifying the code

Finally, here are the pitfalls you are most likely to hit when changing this package.

The most common one is locking. Every handler serializes access with `Store.Lock()` or `RLock()`. Functions whose names end in `...Locked` assume the caller already holds the lock. Calling them without the lock can corrupt data. Conversely, calling a function that takes the lock while you already hold it causes a deadlock.

Next, whenever you change the state of a deployment or a client, you must call `recomputeManifestLocked` to rebuild the State Manifest. If you forget, the record changes but nothing reaches the device. In flightctl mode, also schedule synchronization of that client with `kick`. `syncLoop` runs every 30 seconds even without `kick`, but changes take that much longer to arrive.

When you change the meaning of a state, look at both the Workload Management API and the adapter. They share `applyStatusLocked`, so a change there affects both modes. If, on the other hand, you build a separate recording path just for the adapter, the meaning of states will drift between the modes.

For changes involving flightctl, keep to the rule of not changing the flightctl source. Fill in missing information with the agent configuration and custom-info scripts that `50-edge-vms.sh` places.

Lastly, the event log exists only in memory. It is lost when the gateway restarts, so keep anything you need to trace across restarts in the logs (`sudo podman logs margo-gateway`) or in `Store`.
