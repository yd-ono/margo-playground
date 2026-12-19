[日本語](wfm-client.md) | **English**

# Margo management client

This design document is for anyone modifying `src/internal/client`. The package implements the Margo management client that runs on the device (the Workload Fleet Manager Client, in the specification's terms). When you finish reading, you will be able to trace how the client receives deployment instructions, how it distrusts them, and how it turns them into workloads.

Note that the client is used only in standalone mode (the reference setup that fully reproduces the Margo specification). Devices in flightctl mode do not get the client. Its role is played instead by the gateway's flightctl adapter ([gateway.en.md](gateway.en.md#flightctl-adapter)).

## Design goals

Edge devices run in places where the network can drop and the power can fail. Instructions from the management server (Workload Fleet Manager) that delivers apps might also be tampered with on the way, or stale ones might arrive. So the client is built on these principles.

- The device fetches instructions. The management server never pushes them.
- Received instructions are not trusted until they are verified. The client checks the ETag against the digest of the body, checks that `manifestVersion` does not roll back, and checks the digests of the YAML.
- If communication is lost, the device keeps running in the last accepted state.
- The only signal for deletion is disappearing from the State Manifest.

The last principle may look surprising at first. But if there were a separate "delete" command, the state would diverge whenever that one command failed to arrive. With the single rule "run what is in the list, remove what is not", the device returns to the correct state at the next poll, no matter where communication was cut off.

## Configuration and startup

The client reads `/etc/margo/client.yaml`. You can change the location with `-config`. When the file's modification time changes, the client rereads it inside its loop.

The configuration file is delivered by the bootstrap script in standalone mode. Its contents are built from the gateway's `gateway.ClientFileConfig` (`translate.go`). The following table lists the configuration items.

| Item | Contents |
|---|---|
| `clientId`, `workloadTargetId`, `role` | Client ID, workload target ID, `device` or `gateway`. In the common image for zero-touch onboarding, `clientId` is empty ([Identity](#identity)) |
| `wfmUrl`, `discoveryUrl`, `trustDomain` | Workload Management API (`https://192.168.150.2:443`), discovery document of the certificate issuing service (Margo Identity Service), trust domain |
| `initialTrust`, `trustBundle` | Initial trust anchor for verifying the certificate issuing service, statically provided trust bundle |
| `acquisitionMode`, `enrollmentUrl`, `enrollmentToken`, `csrPath`, `importChain` | How the identity certificate is acquired ([identity-and-trust.en.md](identity-and-trust.en.md)) |
| `idevidCert`, `idevidKey` | The manufacturer's factory certificate used for zero-touch onboarding (only in the common image; `/etc/margo/idevid/`) |
| `settings` | Polling interval, polling window, downtime, children of a see-thru gateway |
| `flightctlManaged` | A leftover from the earlier flightctl mode (a setup in which flightctl delivered the client). The gateway always writes `false` |
| `stateDir` | Location of the persistent state (`/var/lib/margo`) |

## Run loop

All of the client's processing happens inside a single loop in `Client.Run()` (`client.go`). `Run()` waits every 5 seconds until it can read the configuration, loads the persistent state and then enters an infinite loop. The diagram below shows one round of the loop.

```mermaid
flowchart TD
    S(["Start"]) --> S1["Read configuration (every 5 s until readable)<br/>read persistent state"]
    S1 --> S2["Reapply accepted deployments<br/>(Adopt / removeHost)"]
    S2 --> A["Reload configuration and applyExt"]
    A --> B{"In downtime?<br/>(Extended Downtime)"}
    B -- "Yes" --> B1["Aggregate status locally and wait"] --> A
    B -- "No" --> C["refreshBundle<br/>refresh trust bundle"]
    C -- "Failed and no anchor" --> W10a["Wait 10 s"] --> A
    C --> D["ensureIdentity<br/>acquire and renew identity certificate"]
    D -- "Failed and no identity certificate" --> W10b["Wait 10 s"] --> A
    D --> D1{"Is clientId set?"}
    D1 -- "No (waiting for zero-touch onboarding acceptance)" --> W10c["Wait 10 s"] --> A
    D1 -- "Yes" --> E{"Before notBefore?<br/>(Retry-After, etc.)"}
    E -- "Yes" --> E1["Wait until notBefore"] --> A
    E -- "No" --> F["syncExt and applyPlatform<br/>(standalone only)"]
    F --> G["Report profile<br/>on change or every 5 min"]
    G --> H{"Inside polling window?"}
    H -- "Yes" --> I["poll<br/>fetch State Manifest and reconcile"]
    H -- "No" --> J
    I --> J["reportStatuses<br/>report status"]
    J --> K["Wait for the polling interval"] --> A
    G -. "Failure" .-> HF["handleFailure"]
    I -. "Failure" .-> HF
```

Reading the diagram from the top, you can see that the client checks step by step whether it is in a position to talk. It checks the foundation of trust (the trust bundle), its identity certificate (SPIFFE Verifiable Identity Document), its own ID and any instruction from the management server to wait, and only when all of them are in place does it talk to the management server.

Right after startup, the client reapplies the deployments it had accepted before the restart, using `Adopt` or `removeHost`. This keeps the installed state intact after a power failure, even before the client asks the management server anything.

The frequency of each step follows the specification. The trust bundle is refreshed according to `spiffe_refresh_hint`, with an upper limit of 1 hour by default ([Selecting and Refreshing the Bundle](https://docs.margo.org/specification/identity/trust-bundle-and-discovery/#selecting-and-refreshing-the-bundle)). When a downtime ends, it is refetched early, with random jitter.

Device capabilities ([Profiles](https://docs.margo.org/specification/margo-management-interface/profiles/#route-and-http-methods)) are reported when their contents change and every 5 minutes. Small fluctuations in free memory and free storage alone, however, are not reported right away; they wait for the 5-minute report. `profileChanged` makes this decision using `ProfileSig`, a hash that excludes those values.

Polling of the [State Manifest](https://docs.margo.org/specification/margo-management-interface/desired-state/#endpoints-state-manifest) happens at each configured polling interval, and only inside the polling window. During a downtime ([Extended Workload Fleet Manager Client Downtime](https://docs.margo.org/specification/margo-management-interface/api-requirements-and-security/#extended-wfm-client-downtime)), the client does not communicate with the management server at all.

### Handling failures

When something fails anywhere in the loop, `handleFailure` is called. It follows Margo's retry rules ([Retry Semantics](https://docs.margo.org/specification/margo-management-interface/api-requirements-and-security/#retry-semantics)). The diagram below shows the branches for each kind of error.

```mermaid
flowchart TD
    A["Error"] --> B{"In downtime?"}
    B -- "Yes" --> Z0["Ignore"]
    B -- "No" --> C{"Problem response?"}
    C -- "No (communication error)" --> Z1["Record only; keep running in the last applied state"]
    C -- "Yes" --> D{"retryable is true?"}
    D -- "Yes" --> E["Wait until Retry-After<br/>double it if exponential (max 10 min)"]
    D -- "No" --> F{"403?"}
    F -- "No" --> Z2["Do nothing"]
    F -- "Yes" --> G{"Has a factory certificate and<br/>not in the accepted-client policy?"}
    G -- "Yes" --> H["decommission()<br/>start over from zero-touch onboarding"]
    G -- "No" --> I["Treat as revoked acceptance, wait 60 s<br/>do not stop workloads"]
```

The part built with the most care is the handling of 403. Even when the management server refuses the device, running workloads are not stopped. An app running on a factory line must not suddenly stop because of something on the management side. This behavior follows [Identity Failure and Deployed Workloads](https://docs.margo.org/specification/identity/wfm-identity-profile/#identity-failure-and-deployed-workloads) in the specification.

The exception is a device that joined through zero-touch onboarding and was then removed from the management server. In that case `decommission()` returns the device to a state close to factory defaults. This is the path used by the demo reset.

`decommission()` first runs `Remove` on every deployment to clean up the apps, and deletes their records. Next it rolls back the State Manifest version (`manifestVersion` to 0, ETag to empty). It also deletes the client-config extension document received from the management server (including the identity certificate chain inside it) and the profile hash. The profile is reported again in full at the next onboarding.

Finally, it deletes the identity certificate and the certificate chain for import (`importChain`), and empties `clientId`. From the next round on, the client repeats zero-touch onboarding with its factory certificate.

## Polling and validation

`poll()` fetches the State Manifest and proceeds to reconciliation (the process of converging on the desired state) only when it has confirmed the manifest is safe to accept. The validation rules are [Client Validation Rules](https://docs.margo.org/specification/margo-management-interface/desired-state/#client-validation-rules) in the specification. The diagram below shows the exchange in a single poll.

```mermaid
sequenceDiagram
    autonumber
    participant CL as Management client
    participant GW as Management server (Workload Management API)
    participant RT as Runtime
    CL->>GW: GET /api/v1/deployments<br/>Accept, If-None-Match
    alt No change
        GW-->>CL: 304
    else Changed
        GW-->>CL: 200 State Manifest + ETag
        CL->>CL: ETag = sha256(body)? manifestVersion increased? digest format?
        alt Many changes or first time
            CL->>GW: GET /api/v1/bundles/{digest}
        else Few changes
            CL->>GW: GET /api/v1/deployments/{id}/{digest} (gzip)
        end
        CL->>CL: Verify the digest of each YAML
        CL->>RT: reconcile (Adopt / Remove)
        CL->>CL: Save manifestVersion and ETag
    end
    RT-->>CL: Observe (container and Pod state)
    CL->>GW: POST /api/v1/deployments/{id}/status (when changed)
```

Most polls end at the first branch of the diagram with a 304. Only when the contents have changed does the client go on to validation and fetching, in this order.

1. Fetch. Send `Accept: application/vnd.margo.manifest.v1+json` and put the stored ETag in `If-None-Match`. If 304 comes back, stop here.
2. Check the ETag. If it does not match the sha256 of the body, record `[SECURITY] manifest-etag-mismatch` and reject.
3. Check the version. If `manifestVersion` is not greater than the stored value, record `manifest-rollback-rejected` and reject. This prevents attacks that roll back the state by sending old deployment instructions.
4. Check the digest format. Reject if it does not start with `sha256:`.
5. Fetch the YAML. If there are no accepted deployments or more than half of them changed, fetch the bundle; otherwise fetch the individual YAML files. For a bundle, check that it contains exactly the referenced deployments and check the digest of each file. If anything fails here, abort and keep the previous state.
6. Reconcile. Run `reconcile` and save the new `manifestVersion` and ETag.

## Reconciliation (reconcile)

`reconcile` compares the State Manifest with the local records (`DepState`). There are only three things it can do for each deployment.

When a new deployment appears or its digest changes, it reads the YAML as an `ApplicationDeployment`. It updates `DepState` and calls `Runtime.Adopt`. If the version changed, it removes the components that are not in the new version with `retireComponents`.

For a deployment that disappeared from the list, it sets `Removing` and calls `Runtime.Remove`. The only signal for deletion is absence from the list. Deployments that did not change are left alone.

`DepState.AdoptedVersion` holds the `manifestVersion` at which the deployment was accepted. The `adoptedManifestVersion` in status reports ([specification](https://docs.margo.org/specification/margo-management-interface/deployment-status/#adopted-manifest-version)) uses this value. From it, the management server learns which version of the instructions the device has caught up with.

## Runtime: Adopt, Observe, Remove

Where `reconcile` decides *what* to do, `Runtime` (`runtime.go`, `standalone.go`) handles *how*. It has three operations: applying, observing and removing workloads. To observe containers, it uses the host's podman API socket (`/run/podman/podman.sock`).

`Adopt` first checks whether the deployment is addressed to this device. If so, it evaluates the placement constraints with `hostCharacteristics()`; if they are not met, it records `PLACEMENT_CONSTRAINTS_NOT_SATISFIED` and stops. If they are met, it runs `applyHost` in a separate goroutine. If the deployment is addressed to a child target (`workloadTargetId` contains `/`), it goes on to the [see-thru gateway](#see-thru-gateway) processing.

`Remove` deletes with `removeHost`. For a deployment addressed to a child target, it runs `podman-compose down` on the child's project.

`Observe` builds the `DeploymentStatusManifest` of one deployment. For Compose components, it finds containers by the Compose project label and decides their state with `componentState`. The project name is `AppName()` as is.

There are three main errors with Compose: `CONTAINER_EXITED` when a container exits, `UNHEALTHY` when a health check fails, and `TIMEOUT` when it is still not running after `timeout` (10 minutes by default). For Helm components, it inspects the Pods in the namespace `margo-<first 8 characters of id>` with `kubectl` (`helmState`). The state of the whole deployment is set by `margo.AggregateState` to the state of its most severe component.

### Leftovers from the earlier flightctl mode

The code still contains branches for when `flightctlManaged` is true. They are for an old setup in which flightctl delivered the client. The current gateway always writes `false`, so these branches are never taken.

Specifically, `applyHost` does nothing in `Adopt`. `Observe` observes using the same naming as the flightctl agent (`flightctlProject`), and `Remove` leaves the work to the agent. If you come across these branches while reading the code, treat them as unused.

## Installation in standalone mode

In standalone mode, the client installs workloads itself. The implementation is in `standalone.go`.

### applyHost

`applyHost` applies components one by one in the order they are declared. It uses `busy` for mutual exclusion so the same deployment is never run twice at the same time.

For a Compose (`margo.org/deployment/compose`) component, it first fetches the Compose archive from the registry with `fetchCompose`. It checks `artifactType` and the layer format, and validates the archive with `gateway.ValidateComposeArchive` ([Compose Archive Structure](https://github.com/margo/deployment-specification-compose/blob/pre-draft/specification/applications/application-registry.md#compose-archive-structure)).

Once validation passes, it extracts the archive to `/var/lib/margo/workloads/<id>/<comp>/`. It writes `MARGO_DEPLOYMENT_ID`, `MARGO_COMPONENT`, `MARGO_APPLICATION_ID` and the parameters to `.env`, and runs `podman-compose -p <project> up -d`. For a new version it adds `--force-recreate`. If `wait` is enabled, it waits until the component is running or has failed before moving on to the next one ([meaning of wait](https://github.com/margo/deployment-specification-compose/blob/pre-draft/specification/applications/application-description.md#application-description-property-handling)).

For a Helm (`margo.org/deployment/helm`) component, it fails if there is no `KUBECONFIG`. It collects the parameters into `values.json` using dot-separated paths and runs the following command.

```bash
helm upgrade --install <AppName> oci://<chart> --version <revision> -n margo-<first 8 chars of id> --create-namespace
```

If `wait` is enabled, it adds `--wait --timeout`. It uses `initialTrust` as the registry's CA.

With either method, on failure it records `INSTALL_FAILED` and does not apply the remaining components.

### removeHost

`removeHost` removes components in the reverse order of `applyHost`.

For Compose, it runs `podman-compose down` and then also removes any remaining containers by the project label. For Helm, it runs `helm uninstall` and then deletes the namespace. Finally, it deletes `/var/lib/margo/workloads/<id>`.

### Device settings and platform

Device settings managed by the management server arrive through a vendor extension. `syncExt` fetches `GET /api/v1/x-margo-demo-extensions/client-config` with an ETag and saves it in the persistent state.

`applyExt` puts the received settings into effect. It overlays polling, downtime, child targets, acquisition mode, the role `role`, `renewAfter` and a manually signed certificate chain on top of the delivered `client.yaml`.

`applyPlatform` sets up the device owner's observability. When the collector configuration changes, it rewrites `/var/lib/margo/otel/otel-collector.yaml` and restarts `margo-otel-collector`. On Kubernetes devices, it reinstalls the `margo-otel-k8s` chart with `helm upgrade --install`.

## see-thru gateway

Factories have equipment that cannot run a management client by itself. A see-thru gateway manages such equipment on its behalf ([See-thru gateways](https://docs.margo.org/specification/margo-management-interface/profiles/#see-thru-gateways)). A client with `role: gateway` reports the `children` in its configuration as child workload targets and applies deployments addressed to them on their behalf. The diagram below shows the example of `gw-01` in this demo.

```mermaid
flowchart LR
    wfm["Management server"] -- "Deployment for a child<br/>workloadTargetId = gw-01/child-a" --> gw["gw-01<br/>management client (role: gateway)"]
    gw -- "Applies on its behalf" --> ca["child-a"]
    gw -- "Applies on its behalf" --> cb["child-b"]
    gw -- "Profile: itself, gw-01/child-a, gw-01/child-b" --> wfm
```

From the management server, a child appears as a target with a name like `gw-01/child-a`. Profiles are reported for the gateway itself first, followed by `<gateway>/<child>`. When a child ID goes into the URL, `margo.TargetRouteParam` turns `/` into `%2F` ([Route Parameters](https://docs.margo.org/specification/margo-management-interface/profiles/#route-parameters)). The `workloadTargetId` of a status report carries the child ID as it is (`gw-01/child-a`). The gateway's own profile has empty capabilities if `gatewayHostsWorkloads` is false.

When the `workloadTargetId` of a child deployment is `<gateway>/*`, it means autonomous placement. The gateway picks the first child that satisfies the placement constraints and is reachable. If there is no such child, the result is `NO_ELIGIBLE_CHILD`. Only Compose can be delivered to children; any other method results in `UNSUPPORTED_TECHNOLOGY`. A child's workload is extracted to `/var/lib/margo/children/<child>/<id>/<comp>/`, with the project name `child-<child>-<id>-<comp>`.

For errors the gateway generates itself, it uses the codes reserved by the specification (`pkg/margo/types.go`).

- `101` (`ErrCodeUnknownChild`) is used when an unknown child ID arrives, when the parent is not this gateway, or when a deployment for a child reaches a client that is not a gateway.
- `102` (`ErrCodeChildUnreachable`) is used when a child is unreachable (`reachable: false`).
- `103` (`ErrCodeAutonomousNotSupported`) is the code for not supporting autonomous placement. The constant is defined, but this client supports autonomous placement, so it is not used.

The `source` of these errors is the gateway's `workloadTargetId`. The `source` of a component error, on the other hand, is the component name.

## Identity

To talk to the Workload Management API, the client needs an identity certificate. `identity.go` implements the ways of acquiring one ([Acquisition Modes](https://docs.margo.org/specification/identity/credential-provisioning/#acquisition-modes)). For the overall design, see [identity-and-trust.en.md](identity-and-trust.en.md).

The default acquisition mode is enrolled. The client creates an ECDSA P-256 key on the device and sends a certificate signing request (Certificate Signing Request) in PKCS#10 format to `/enroll/v1/svid` of the certificate issuing service. The first time, it authenticates with a one-time enrollment token; on renewal, with its current identity certificate. On renewal it creates the new key at `svid.key.next` and swaps it in only after receiving the chain. That way, the old key and identity certificate survive even if something fails midway.

The other mode, installed, has the operator place a key and identity certificate they created at `svidKey` and `svidCert` through the distribution channel. The client does nothing. The code remains, but it cannot be used on devices. In standalone mode there is no channel for delivering keys securely, so the gateway refuses the switch with 409.

The third is zero-touch onboarding, a custom extension of standalone mode ([zero-touch-and-fleet.en.md](zero-touch-and-fleet.en.md#zero-touch-onboarding)). It is used the first time, when there is no enrollment token and `idevidCert` is present. The client presents the manufacturer's factory certificate (Initial Device Identifier: a certificate the manufacturer installs at the factory) as its TLS client certificate and sends the certificate signing request without a token.

Several functions work together in the zero-touch onboarding flow. `initialTrustClient` presents the factory certificate when there is no valid identity certificate. If `clientId` is empty, `adoptIdentity` determines `clientId` and `workloadTargetId` from the SPIFFE ID of the received identity certificate. This also happens when the configuration is loaded.

Until onboarding completes, `Run` retries onboarding every 10 seconds and does not proceed to the Workload Management API. The role is overridden by `role` in the `client-config` extension (`applyExt`). From the second time on, renewal uses the identity certificate, just as in normal enrolled mode.

There are four triggers for renewing the identity certificate: when there is none (the first time), when it has expired (after a long downtime), when more than half of its validity period has passed (normal renewal), and when the operator requests it with `renewAfter`. The last one is used by `rotate-svid` in the UI and by switchovers during rotation.

A received chain is not imported right away. The client first confirms that it certifies its own key, that it carries the SPIFFE ID of a management client in the trust domain, and that it can be verified up to the trust bundle. Only then does it import the chain.

## Profile

`profile.go` collects the device capabilities and reports them with `PUT /api/v1/profile/{workloadTargetId}`. It collects the key of each supported deployment technology (Compose, Helm) and what those two specifications require: CPUs, memory, storage, peripherals, and network interfaces. Peripherals are reported as an empty list when there are none. The nameplate (`x-margo-demo/nameplate`) and the presence of a collector (`x-margo-demo/services`) are characteristics of this Playground. Profiles of children that have disappeared are removed with `DELETE`.

The device's own profile includes the OS, kernel, host name, addresses and mode as the vendor extension `x-margo-demo-extensions.host` (`hostExtension`). This is used for display in the UI and as the target of the SSH terminal, not for placement decisions.

## Metrics

`metricsLoop` in `metrics.go` sends the client's own metrics every 30 seconds. They go to `/v1/metrics` at `otlpEndpoint` (`http://127.0.0.1:4318`) in OTLP/HTTP (JSON) format ([observability requirements for the management client](https://docs.margo.org/specification/observability/collecting-workload-observability-data/#workload-fleet-management-client-observability-requirements)).

The following table lists the metrics sent. Names ending in `_total` are monotonically increasing totals; all others are gauges.

| Name | Type | Contents |
|---|---|---|
| `margo.wfm_client.polls_total` | Total | Number of polls |
| `margo.wfm_client.errors_total` | Total | Number of errors |
| `margo.wfm_client.enrollments_total` | Total | Number of successful enrollments and renewals |
| `margo.wfm_client.enrollment_failures_total` | Total | Number of failed enrollments and renewals |
| `margo.wfm_client.manifest_version` | Gauge | The accepted `manifestVersion` |
| `margo.wfm_client.deployments_<state>` | Gauge | Number of deployments per state |
| `margo.wfm_client.svid_expiry_seconds` | Gauge | Remaining lifetime of the identity certificate |
| `margo.wfm_client.trust_bundle_sequence`, `trust_bundle_anchors`, `trust_bundle_age_seconds`, `trust_bundle_stale` | Gauge | Trust bundle sequence number, number of anchors, age, whether it is stale |
| `margo.wfm_client.downtime` | Gauge | 1 during a downtime |

## Persistent state

`Persisted` is saved to `<stateDir>/client-state.json` (`/var/lib/margo/client-state.json`). It is written to a temporary file and then swapped in, so a power failure in the middle of a write does not corrupt it. Because `manifestVersion` and the ETag survive a restart, the client can still reject a rollback to an old State Manifest.

The following are saved: the `manifestVersion` and `etag` of the last accepted State Manifest; `deployments`, the list of `DepState` entries (ID, digest, accepted version, document, being deleted, child assignment, error); and `bundleSequence`, which holds the `spiffe_sequence` of the accepted trust bundle.

It also keeps `profileHash`, the hash of the reported profile, and `profileSig`, the hash that excludes free memory and free storage. The `client-config` document and its ETag go into `ext` and `extEtag`, and the version of the applied in-cluster collector chart goes into `otelK8sRevision`.

## Tips for modifying the code

Finally, here are points to keep in mind when changing this package.

Do not change the order of validation. ETag, version and digest checks must all be finished before reconciliation. If you call `Runtime` before validation, even forged deployment instructions would get workloads running.

If you feel like adding a new signal for deletion, stop and think. This client works by the single rule "remove what is not in the list". Creating another path for deletion means that, whenever that signal fails to arrive, the management server and the device drift out of sync.

Do not add processing that stops running workloads on failure. Whether it is a 403 or a communication error, the specification requires the device to keep running in the last accepted state. The only exception is `decommission()` for devices onboarded through zero-touch onboarding.

When you add a field to the persistent state, also consider what `decommission()` should delete. If you forget, a device that redoes zero-touch onboarding will keep information from its previous owner.

The `flightctlManaged` branches are an old path that is no longer taken. You do not need to shape new features around them.
