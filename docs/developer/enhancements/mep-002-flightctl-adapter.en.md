[日本語](mep-002-flightctl-adapter.md) | **English**

# Design proposal 002: switch flightctl mode to the flightctl adapter approach

<!-- Design proposal (Margo Playground Enhancement Proposal). The format follows the Enhancement Proposals in references/flightctl/docs/developer/enhancements/ -->

- Status: implemented (2026-12-11)
- Created: 2026-12-11
- Related documents: [design proposal 001](mep-001-standalone-mode.en.md), [deployment-modes.md](../architecture/deployment-modes.en.md), [gateway.md](../architecture/gateway.en.md), [Deployment statuses](../../user/references/deployment-statuses.en.md#status-mapping-in-flightctl-mode)

## Summary

This design proposal (Margo Playground Enhancement Proposal) records the decision to remove the Margo management client from devices in flightctl mode.

After the change, only the flightctl agent runs on devices. The role of the management client (Workload Fleet Manager Client) is taken over by the "flightctl adapter" inside the gateway (`src/internal/gateway/adapter.go`). From flightctl's device status, the adapter builds the device capabilities (Profile) and the deployment status (Deployment Status). It then records them in the same form as when a client reports them in standalone mode.

## Motivation

First, the roles of the two modes were defined as follows (a decision by the user).

standalone (the default) is the reference setup that fully reproduces the Margo specification. The management server (Workload Fleet Manager) and the Margo management client on the device talk to each other through Margo's Workload Management API. They communicate over mutual TLS using identity certificates (SPIFFE Verifiable Identity Document). The client installs workloads by itself (`podman-compose`, `helm`). This setup stays as it is.

flightctl is a setup that makes existing software (flightctl) conform to the Margo specification. The Margo Gateway sits on top, and below it the server and agent are flightctl only.

However, in flightctl mode until now, the gateway distributed `margo-wfm-client` to devices through flightctl. The diagram below puts the setup before and after the change side by side.

```mermaid
flowchart LR
    subgraph before["Before"]
        g1["Margo Gateway"] --> s1["flightctl server"]
        s1 <--> a1["flightctl agent"]
        a1 --> c1["margo-wfm-client<br/>(distributed by flightctl)"]
        a1 --> w1["Workloads"]
        c1 -- "Profile, status (Workload Management API)" --> g1
    end
    subgraph after["After"]
        g2["Margo Gateway<br/>+ flightctl adapter"] --> s2["flightctl server"]
        s2 -- "Device status" --> g2
        s2 <--> a2["flightctl agent"]
        a2 --> w2["Workloads"]
        a2 --> o2["OTEL collector"]
    end
```

In the "before" diagram, the arrow returning from the device to the Margo Gateway starts at the Margo client. After the change, that arrow starts at the flightctl server. Margo software disappearing from the device is the heart of this design proposal.

The previous setup had three problems.

First, it was not an example of conformance. Two things ran on the device: the flightctl agent and the Margo client. In reality, flightctl was merely distributing the Margo client.

Second, it was complicated. The client configuration, enrollment token, and identity certificate all had to be carried in flightctl configuration files.

Third, it differed little from standalone mode. Even with the two modes side by side, there was hardly anything different to show.

### Goals

The goals of this design proposal are:

- On flightctl-mode devices, workloads run with the flightctl agent alone
- The north side (UI, north API, catalog, meaning of deployment statuses) is the same in both modes
- Margo's semantics (the kinds of states and how they are aggregated, `adoptedManifestVersion`, error codes, "delete when removed from the deployment instruction") are preserved ([Deployment Status](https://docs.margo.org/specification/margo-management-interface/deployment-status/#request-body-attributes))
- The Profile is built from flightctl's device status and can be used to evaluate placement constraints ([Profiles](https://docs.margo.org/specification/margo-management-interface/profiles/))
- The flightctl source (`references/flightctl`) is not modified. The agent is tuned only through the device owner's configuration

### Non-goals

Because there is no longer a Margo client on the device, features that cannot work without a client are not covered in flightctl mode.

One is child targets of a see-thru gateway. Deploying to children requires the Margo management client running on the device acting as the gateway.

Another is the Extended downtime settings (polling interval, time windows, downtime, [specification](https://docs.margo.org/specification/margo-management-interface/api-requirements-and-security/#extended-wfm-client-downtime)). The flightctl agent follows flightctl's update policy.

In addition, no Margo client identity certificate is issued to flightctl-mode devices, because the device's identity belongs to flightctl.

## Proposal

Add a flightctl adapter to the gateway. `server.go` starts `adapterLoop` only when `SOUTHBOUND=flightctl`.

Instead of the client that used to live on the device, the adapter produces the reports from inside the gateway. The diagram below shows the work the adapter repeats every 10 seconds.

```mermaid
sequenceDiagram
    autonumber
    participant AD as flightctl adapter (every 10 seconds)
    participant FC as flightctl API
    participant ST as Management server records
    loop Each registered flightctl device
        AD->>FC: Get the device
        AD->>ST: Save the Profile (same form as PUT /api/v1/profile)
        AD->>ST: Record the Deployment Status (applyStatusLocked)
        AD->>ST: ADAPT event on change (flightctl channel)
    end
```

The records take the same form that a standalone client sends through the Workload Management API. So north-side code such as the UI and catalog can read the same records without caring which mode is active.

Handing over the desired state works as before. `SyncClient` in `translate.go` converts the State Manifest (the list of a device's ApplicationDeployments) into a flightctl device spec and passes it on. Only the contents being passed change. The overall picture looks like this:

```mermaid
flowchart TB
    ui["Application catalog UI"] --> gw["Margo Gateway<br/>(management server, flightctl adapter)"]
    gw -- "Device spec (platform, workloads)" --> fs["flightctl server"]
    fs -- "Device status, app status" --> gw
    fs <--> fa["flightctl agent"]
    fa --> wl["Workloads (Compose / Helm)"]
    fa --> oc["OTEL collector"]
```

## Design details

### Deriving the Profile

Evaluating placement constraints requires the device capabilities (Profile). In standalone mode the client reports them, but flightctl mode has no client. So the adapter (`adapterProfile`) builds the Profile from the flightctl device's `status.systemInfo`.

The table below lists, for each Margo characteristic, the flightctl information it is derived from.

| Margo characteristic | Source flightctl information |
|---|---|
| `x-margo-demo/nameplate` (a Playground characteristic) | `biosVendor` (`Unknown` if absent), `productName`, `productSerial` (`productUuid` if absent, or the device name if that is also absent) |
| `margo.org/resource/cpu` | `architecture` (`x86_64` → `amd64`, `aarch64` → `arm64`), the larger of `cpuCores` and `cpuProcessors` |
| `margo.org/resource/memory` | `customInfo.margoMemoryAvailableGiB`, or `memoryTotalKb` if absent |
| `margo.org/resource/storage` | `customInfo.margoStorageAvailableGiB` |
| `margo.org/interfaces` | One ethernet interface if `netInterfaceDefault` is present |
| `margo.org/peripherals` | An empty list (flightctl does not know them) |
| `x-margo-demo/services` (a Playground characteristic) | `otelCollector`: `true` if the flightctl app `margo-otel-collector` is `Running` |
| Compose deployment type | Always present (the agent installs with podman) |
| Helm deployment type | Present only on devices labeled `margo.org/k8s=true` |

Host information (`hostname`, `kernel`, `distroName`, `distroVersion`, `netIpDefault`, `agentVersion`, and so on) goes into the Profile extension `x-margo-demo-extensions.host`. `agent` is `flightctl-agent (via Margo Gateway adapter)`.

Also, flightctl mode has no see-thru gateway children. So the adapter deletes any child targets of the device.

### Mapping the Deployment Status

flightctl's app states differ from Margo's states in both kind and meaning. For each component, the adapter translates the state of the corresponding flightctl app (`AppName(deployment ID, component name)`) into a Margo state.

The table below shows the mapping. Rows are evaluated from top to bottom, and the first matching row is used.

| Condition | Margo state | Error code |
|---|---|---|
| The deployment is being deleted and the app still exists (or the device is updating) | `removing` | |
| The deployment is being deleted and the app is gone | `removed` | |
| A forced deployment that does not satisfy placement constraints was held back | `failed` | `PLACEMENT_CONSTRAINTS_NOT_SATISFIED` |
| flightctl rejected the device spec (including child targets) | `failed` | `FLEET_MANAGER_REJECTED` |
| Not yet handed to flightctl | `pending` | |
| App is `Preparing`, `Starting`, or `Unknown` | `installing` | |
| App is `Running` or `Completed` | `installed` | |
| App is `Error`, `Stopped`, etc. | `failed` | `CONTAINER_EXITED` |
| No app, and the device's update information indicates failure | `failed` | `INSTALL_FAILED` |
| No app yet (the agent has not reported) | `installing` | |

The overall state of a deployment is aggregated from the component states using the same rules as standalone mode (`margo.AggregateState`). When it is failed, the first component's error becomes the overall error.

### adoptedManifestVersion

`adoptedManifestVersion` ([specification](https://docs.margo.org/specification/margo-management-interface/deployment-status/#adopted-manifest-version)) is the value that tells the management server which version of the State Manifest the device has accepted. The adapter sets it to the client's `manifestVersion` at the time that deployment's version was handed to flightctl.

Normally, it reports `SouthboundState.ManifestVersion`, which `SyncClient` records whenever the digest changes (it also records `SouthboundState.Digest`; see `store.go`).

Deletion is the one exception. Because deletion is communicated by "disappearing from the State Manifest", the current `manifestVersion` is reported.

### Configuring the flightctl agent as the device owner

Building the Profile requires the number of CPU cores and the amount of memory. But the flightctl agent's default `system-info` does not include them. So `deploy/50-edge-vms.sh` places three files as the device owner's configuration. The flightctl source is not changed.

- `/etc/flightctl/conf.d/50-margo-system-info.yaml` lists the `system-info` to collect (`cpuCores`, `cpuProcessors`, `cpuModel`, `memoryTotalKb`, `biosVendor`, `productSerial`, and so on).
- `/usr/lib/flightctl/custom-info.d/margoStorageAvailableGiB` is a script that returns the free space on `/var` in GiB.
- `/usr/lib/flightctl/custom-info.d/margoMemoryAvailableGiB` is a script that returns `MemAvailable` from `/proc/meminfo` in GiB.

These are applied both to newly created VMs and to VMs that are already registered. On registered VMs, the files are placed if missing and the agent is restarted. `deploy/uninstall.sh` removes them.

Meanwhile, the device spec handed to flightctl (`platformSpec` in `translate.go`) was reduced to the device owner's platform only. What is handed over is the OTEL collector compose app `margo-otel-collector` and its configuration, `/etc/margo/otel-collector.yaml` and `/etc/containers/containers.conf.d/50-margo-otel.conf`. Kubernetes devices also receive the Helm app `margo-otel-k8s`.

Conversely, the Margo client, `/etc/margo/client.yaml`, identity certificate, enrollment token, and trust bundle are not handed over. This reflects the policy of not putting Margo credentials on the device.

### Restrictions on the management API

Devices registered in flightctl mode (`ClientRecord.Adapted()`, that is, those with a non-empty `FlightctlDevice`) have no Margo client. So client-oriented operations are blocked.

When an enrollment request is approved (`ApproveEnrollment`), the role is always `device`, and no SPIFFE ID or enrollment token is assigned. When the flightctl device changes, the old target is deleted.

`rotate-svid`, `acquisition`, `reenroll`, and `sign-csr` in `POST /wfm/v1/clients/{id}/{action}` return 409. `PUT /wfm/v1/clients/{id}/settings` (polling, downtime, child devices) also returns 409.

These devices are not counted in the progress of a trust anchor rotation (`identity.go`). If they were counted, the rotation would wait forever for devices that never come to fetch the bundle. Also, retired devices are not synced to flightctl; their running workloads are left as they are.

If you switch to standalone mode and register the same device again (`standalone.go`), the targets created by the adapter are deleted. If the role changes, the settings are reset to their defaults as well.

## Implementation history

- 2026-12-11: Implemented the flightctl adapter. In flightctl mode, verified approval of three devices, Profile derivation, installing Hello World (Compose) and Line Monitor (Helm on MicroShift), upgrades, a failed forced placement, deletion (removed), conformance tests 43/43, and demo reset. Then re-verified standalone mode.

## Drawbacks

This approach has three drawbacks.

First, see-thru gateway children, the Extended downtime settings, and Margo client identity certificates are not available. These parts of the specification are shown in standalone mode.

Next, there is a delay in reflecting state. Because state is built from a fetch every 10 seconds, it takes time for something the agent reports to appear in the UI.

Finally, states become coarser. flightctl's kinds of state are coarser than Margo's, so the reasons for `installing` and `failed` are known only to the extent of the information flightctl provides.

## Alternatives

Two other options were considered, and neither was adopted.

One was to keep distributing the Margo client with flightctl (the previous setup). Its advantage is that the Margo client can report the Profile and status by itself. But it requires Margo software on the device, so it is not an example of "making existing software conform to Margo". The difference from standalone mode also becomes small.

The other was to modify the flightctl agent so it speaks Margo's API. This violates the premise of not changing the flightctl source.
