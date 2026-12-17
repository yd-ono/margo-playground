[日本語](deployment-modes.md) | **English**

# Deployment modes

This demo has two setups: standalone mode (the default) and flightctl mode. This document explains why there are two modes, how they differ, and where those differences are implemented in the gateway, the client, the deployment scripts and the UI. Read it first whenever you change code that has to do with the modes.

The history of the design is recorded in [design proposal 001](../enhancements/mep-001-standalone-mode.en.md) (make standalone mode the default) and [design proposal 002](../enhancements/mep-002-flightctl-adapter.en.md) (implement flightctl mode as an adapter).

## Why there are two modes

People who want to explore the Margo specification have two kinds of interest. One is "how does it behave when built exactly to the specification?" The other is "can the fleet management software I use today be made Margo-compatible?" This demo provides one setup for each.

Standalone mode is the reference setup that fully reproduces the Margo specification. Both the management server (Workload Fleet Manager) that delivers apps and the Margo management client on the device side are implemented by this demo according to the specification. The two talk over the Workload Management API, using mutual TLS and identity certificates (SPIFFE Verifiable Identity Document), and the client installs the workloads itself (`podman-compose`, `helm`). Because you can verify every behavior of the specification here, this is the default.

flightctl mode is a setup that makes existing software (flightctl) conform to the Margo specification. Margo Gateway sits on top, and below it the server and agent are flightctl's alone. The devices have no Margo management client. The client's role is taken by the "flightctl adapter" inside the gateway. The flightctl source is not touched at all.

In short, standalone shows "Margo itself", and flightctl shows "a bridge to Margo".

## How the setups differ

In both modes, Margo's north side (the UI, the admin API, the catalog and the meaning of deployment states) stays the same. The only difference is how things are carried between the management server and the devices. The diagram below shows two south sides branching off from the common north side.

```mermaid
flowchart TB
    subgraph north["Common north side"]
        ui["UI, admin API, catalog"]
        core["Core of the management server<br/>(deployments, State Manifest, status records)"]
        ui --> core
    end
    subgraph sa["standalone (SOUTHBOUND=none)"]
        wm["Workload Management API (mutual TLS)"]
        cl["Device: Margo management client"]
        wm <--> cl
    end
    subgraph fc["flightctl (SOUTHBOUND=flightctl)"]
        tr["translate.go<br/>(translate to device spec)"]
        ad["adapter.go<br/>(translate status to Margo)"]
        fs["flightctl server"]
        ag["Device: flightctl agent"]
        tr --> fs
        fs --> ad
        fs <--> ag
    end
    core --> wm
    core --> tr
    ad --> core
```

In standalone, the core of the management server connects straight to the Workload Management API, with the client beyond it. In flightctl, `translate.go` handles the way out and `adapter.go` the way back, with flightctl in between. Either way, the status returns to the same core. That is why, from the UI, both modes look like the same Margo management server.

## What looks different

Let's look at the differences between the two modes in order: on the device, for workloads, and in operations.

### On the device

A device in standalone mode runs the Margo management client and an OpenTelemetry collector. The client holds an identity certificate in enrolled mode and talks to the gateway through the Workload Management API. The enrollment token is delivered inside the bootstrap script.

A device in flightctl mode runs only the flightctl agent. The agent installs the collector and the workloads. The device holds no Margo credentials; its identity is flightctl's. flightctl's API and agent connect the management server and the device.

### Workloads and status

In standalone mode, the client installs the workloads. The client reports device capabilities (Profile) with `PUT /api/v1/profile` and deployment status (Deployment Status) with `POST .../status`.

In flightctl mode, the flightctl agent installs the workloads. The adapter builds the Profile from flightctl's device status (`status.systemInfo` and so on). The adapter also builds the deployment status from the state of flightctl's apps.

Children of a see-thru gateway are available only in standalone mode, because deployments to children are applied by the client acting as the gateway. If you deploy to a child target in flightctl mode, `SyncClient` produces an error saying that a see-thru gateway management client in standalone mode is required. The status becomes failed with `FLEET_MANAGER_REJECTED`.

### Preparation and operations

Devices are prepared differently too. In standalone mode, you register the device with `POST /wfm/v1/clients` and run the script obtained from `GET /wfm/v1/clients/{id}/bootstrap` on the VM (`60-standalone-devices.sh`). In flightctl mode, you approve the flightctl agent's enrollment request. Approval can be automatic, and the role is always `device`.

Device settings (polling, downtime, child devices) are delivered in standalone mode through the vendor extension `GET /api/v1/x-margo-demo-extensions/client-config` (mutual TLS). flightctl mode has no such mechanism, and changing the settings returns 409. The agent follows flightctl's update policy.

For observability configuration, in standalone mode the client updates the collector configuration and chart. In flightctl mode, flightctl delivers them as the device owner's platform (the collector app and configuration files).

The UI's terminal is, in standalone mode, an SSH relay using the device owner's maintenance key. In flightctl mode, it is a relay of the flightctl remote console. When you decommission a device in standalone mode, it is removed from the accepted list and gets 403 from then on. In flightctl mode, the device is additionally decommissioned in flightctl.

### User story features

Zero-touch onboarding (`ztp.go`) is a standalone mode feature. In flightctl mode, both onboarding with a factory certificate (Initial Device Identifier) and `GET /ztp/image` return 409. flightctl's enrollment requests and automatic approval are used instead.

The device simulator is also standalone mode only. In flightctl mode, `margo-device-sim` is not started, and `POST /simulator/devices` returns 409.

Fleet policies (`fleet.go`) are built to work in both modes. In flightctl mode, however, the site settings `PUT /fleet/settings` mark flightctl devices as `skipped`.

## Gateway

The gateway creates a flightctl client (`g.Fctl`) only when `SOUTHBOUND` is `flightctl`. `Gateway.Standalone()` is a function that simply returns `g.Fctl == nil`. Code throughout the gateway branches on this one function.

```go
// Standalone reports whether the WFM runs without a fleet manager underneath.
func (g *Gateway) Standalone() bool { return g.Fctl == nil }
```

Keeping the mode check in one place means you never have to wonder how to add a new branch. The following table lists the places where behavior currently changes with the mode. Use it to find the affected places when you make a mode-related change.

| Place | In standalone | In flightctl |
|---|---|---|
| `Run()` | Does not start `enrollmentLoop` or `adapterLoop` | Starts the automatic enrollment approval loop (`enrollmentLoop`) and the flightctl adapter (`adapterLoop`) |
| `apiInfo` | `mode: "standalone"`, `southbound: ""` | `mode: "flightctl"`, URL of the flightctl API |
| `apiRegisterClient` (`POST /clients`) | Registers the device and sets it to `enrolled` | 409 |
| `apiBootstrap` (`GET /clients/{id}/bootstrap`) | Returns the bootstrap script (with a new enrollment token every time) | 409 |
| `apiEnrollments` | Returns an empty array | Returns flightctl's enrollment requests |
| `ApproveEnrollment`, `apiReject` | 409 | Approves or rejects in flightctl. On approval, sets the role to `device` and gives it no SPIFFE ID or enrollment token |
| `apiAgentConfig` | 409 (advises using the bootstrap) | Returns the flightctl agent configuration |
| `acquisition: installed` of `apiClientAction` | 409 (no channel for delivering keys) | 409 (`rotate-svid`, `acquisition`, `reenroll` and `sign-csr` all return 409) |
| `apiClientSettings` (`PUT /clients/{id}/settings`) | Saves the settings and delivers them through the client-config extension | 409 |
| `SyncClient` | Returns immediately | Replaces the device spec (platform and workloads only) |
| `apiConsole` | SSH relay with `consoleSSH` | Relay of the flightctl console |
| `apiDevices`, `apiClient` | Adds no flightctl information | Adds flightctl's device status |
| `apiDecommission` | Deletes only the record | Also decommissions in flightctl |
| `deliveryChannel()` | Writes "client-config extension" in event messages | Writes "flightctl" |

Beyond the table, there are three points to watch. First, whether a client is a device registered in flightctl mode is decided by `ClientRecord.Adapted()` (`FlightctlDevice` is not empty). The check for the mode as a whole (`Standalone()`) and the check for an individual client (`Adapted()`) are different things.

Second, `handleClientConfig` (the vendor extension) is registered in the Workload Management API regardless of the mode. Only standalone mode clients fetch it, however.

Last, the Workload Management API itself runs in both modes. Even in flightctl mode, the API playground, the conformance tests and external clients use it.

## flightctl adapter

In flightctl mode, the gateway's `adapterLoop` (`adapter.go`) fetches the status of each flightctl device every 10 seconds and plays the role of the management client on its behalf. The adapter produces three things.

The first is the Profile. It is based on `status.systemInfo`, collected by the flightctl agent. This contains the architecture, number of CPU cores, amount of memory, BIOS vendor, product name, serial number, default network, host name, kernel, OS and agent version. The adapter combines it with the device owner's custom information (`margoStorageAvailableGiB`, `margoMemoryAvailableGiB`). It is saved in the same form as `PUT /api/v1/profile`. Host information goes into the extension `x-margo-demo-extensions.host`, with `agent` set to `flightctl-agent (via Margo Gateway adapter)`.

The second is the deployment status. It is built from the state of flightctl's apps and recorded with the same processing as `POST .../status` (`applyStatusLocked`). The third is events: the two above are recorded in the `flightctl` channel as `ADAPT`.

The opposite direction, handing over the desired state, is done by `SyncClient` in `translate.go`. What it passes to flightctl is each deployment's workloads and the collector compose app `margo-otel-collector`. It also passes the configuration files `/etc/margo/otel-collector.yaml` and `/etc/containers/containers.conf.d/50-margo-otel.conf`. Kubernetes devices also get the Helm app `margo-otel-k8s`.

What it does *not* pass is clearly defined too: the Margo client, `/etc/margo/client.yaml`, identity certificates, enrollment tokens and trust bundles. This is what "the devices have no Margo management client" means in practice.

For the status mapping table and design details, see [gateway.en.md](gateway.en.md#flightctl-adapter), [design proposal 002](../enhancements/mep-002-flightctl-adapter.en.md) and [deployment states](../../user/references/deployment-statuses.en.md#status-mapping-in-flightctl-mode).

## Management client

The Margo management client is used only in standalone mode. Devices in flightctl mode do not get the client.

The client code does, however, still contain branches for the earlier flightctl mode, because flightctl used to deliver the client. The client decides the mode from `flightctlManaged` in its configuration, and `standalone()` returns `!c.cfg.FlightctlManaged`. The current gateway always writes `flightctlManaged: false`, so the old path is not used.

For reference, the old path (`flightctlManaged: true`) behaves as follows. At startup, `Run()` does not reapply accepted deployments, and inside the loop it does not run `syncExt` or `applyPlatform`. `applyExt` does nothing, on the assumption that settings arrive in `client.yaml`.

`Runtime.Adopt` and `Runtime.Remove` also do nothing, leaving applying and removing to the agent. `hostProject` does not use `AppName()` as is, and observes using the same naming as the flightctl agent (`flightctlProject`). `hostExtension` reports `mode: "flightctl"`. On the standalone path, all of these are the other way around.

## Deployment scripts

The mode is specified with the `MARGO_MODE` environment variable, and the installed mode is recorded in `.state/mode`. The scripts whose behavior changes with the mode are as follows.

- `up.sh` runs `60-standalone-devices.sh` for standalone, and `20-flightctl.sh` for flightctl.
- `20-flightctl.sh` runs only in flightctl mode and starts the flightctl control plane.
- `30-margo.sh` changes the `SOUTHBOUND` passed to the gateway and what it mounts (the SSH key or flightctl's CA).
- `50-edge-vms.sh` only creates the VMs for standalone. For flightctl, it also installs the flightctl agent and the device owner's configuration.
- `60-standalone-devices.sh` installs the management client in standalone mode. In flightctl mode it exits without doing anything.
- `uninstall.sh` removes the client and the workloads. In flightctl mode, it also removes flightctl's containers and DB.

### env.sh

How the mode is decided comes down to two lines in `env.sh`.

```bash
INSTALLED_MODE="$(cat "${STATE_DIR}/mode" 2>/dev/null || true)"
export MARGO_MODE="${MARGO_MODE:-${INSTALLED_MODE:-standalone}}"
```

If you do not specify `MARGO_MODE`, the installed mode is used. If there is none, it is `standalone`. Thanks to this order, running an individual script after installation (such as `30-margo.sh --only gateway`) keeps the same mode.

### up.sh

`up.sh` checks the mode twice before it starts building. The diagram below shows those decisions and the order of the scripts it calls afterwards.

```mermaid
flowchart TD
    A["up.sh"] --> B{"Is MARGO_MODE<br/>standalone or flightctl?"}
    B -- "Neither" --> X1["Exit"]
    B -- "One of them" --> C{"Is there an INSTALLED_MODE<br/>that differs from MARGO_MODE?"}
    C -- "Differs" --> X2["Advise running uninstall.sh first, then exit"]
    C -- "Same or none" --> D["10 → 20 (flightctl only) → 30"]
    D --> E["Write .state/mode"]
    E --> F["50 → 60 (standalone only)"]
```

Thanks to the second check, you can never build over an environment that has a different mode installed. When you want to change the mode, always run `uninstall.sh` first.

### 30-margo.sh

Inside `30-margo.sh`, `start_gateway` changes the gateway's environment variables according to the mode.

In flightctl mode, it passes `SOUTHBOUND=flightctl`, `FLIGHTCTL_API`, `FLIGHTCTL_CA` and `FLIGHTCTL_AGENT`, and mounts flightctl's CA. It also adds the registry's CA to flightctl's trust store, so that flightctl's worker can render charts from the registry.

In standalone mode, it passes `SOUTHBOUND=none`. It also mounts the maintenance SSH key `.state/vms/id_ed25519` at `/ssh/id_ed25519`, creating the key if it does not exist.

### 50-edge-vms.sh and 60-standalone-devices.sh

`50-edge-vms.sh` installs the flightctl agent on the VMs only in flightctl mode. The enrollment configuration is built from the gateway's `GET /wfm/v1/provisioning/agent-config`.

Along with that, it places two kinds of files as the device owner's configuration. One is `/etc/flightctl/conf.d/50-margo-system-info.yaml`, which lists the `system-info` items the agent collects (`cpuCores`, `cpuProcessors`, `cpuModel`, `memoryTotalKb`, `biosVendor` and so on). The other is the scripts `/usr/lib/flightctl/custom-info.d/margoStorageAvailableGiB` and `margoMemoryAvailableGiB`, which return free storage and usable memory in GiB.

Both are configuration files, so the flightctl source is not modified. They are applied both to newly created VMs and to VMs that are already enrolled.

`60-standalone-devices.sh` exits if `MARGO_MODE` is not `standalone`. It also exits, advising you to run `uninstall.sh` first, if `flightctl-agent` is running on a VM.

### uninstall.sh

`uninstall.sh` removes only the installed mode. It keeps the Margo layer (registry, UI, certificate infrastructure, catalog, device identities), so you can install the other mode right afterwards with `up.sh`. The diagram below shows the order of removal.

```mermaid
sequenceDiagram
    autonumber
    participant U as uninstall.sh
    participant GW as margo-gateway
    participant VM as Each VM
    participant H as Host
    U->>GW: POST /wfm/v1/demo/reset (keeps the catalog)
    U->>U: Wait up to 2 minutes for devices to uninstall
    U->>VM: Remove flightctl agent, management client, collector,<br/>m- / child- Compose projects, margo- namespaces, /etc/margo, /var/lib/margo
    U->>VM: systemctl reset-failed
    U->>H: Remove the margo-gateway container (keeps the state)
    opt flightctl mode
        U->>H: Remove flightctl containers, DB volume, .state/flightctl, firewall openings
    end
    U->>H: Remove .state/mode
```

The key is calling the demo reset first. The devices clean up their own apps first, and whatever is left is then removed directly on the VMs.

`uninstall.sh` has the following options.

- `--mode`: specify a mode different from the recorded one.
- `--all`: also remove the containers of the Margo layer.
- `--vms`: also remove the VMs.
- `--purge`: also remove all generated files.
- `-y`: do not ask for confirmation.

When there is no `.state/mode`, the mode is guessed from whether the `margo-flightctl-api` container exists.

### Switching modes

Switching modes takes two steps: remove, then build again.

```bash
deploy/uninstall.sh                    # remove the installed mode
MARGO_MODE=flightctl deploy/up.sh      # build with the other mode
```

The diagram below shows the states the environment can be in and the commands that move it between them.

```mermaid
stateDiagram-v2
    direction LR
    state "Margo layer only" as MargoLayerOnly
    [*] --> standalone: deploy/up.sh
    standalone --> MargoLayerOnly: uninstall.sh
    MargoLayerOnly --> standalone: up.sh
    MargoLayerOnly --> flightctl: MARGO_MODE=flightctl up.sh
    flightctl --> MargoLayerOnly: uninstall.sh
```

`up.sh` and `uninstall.sh` in the diagram are both scripts in `deploy/`.

There is no arrow going directly between standalone and flightctl. The environment always passes through the "Margo layer only" state.

## UI

The UI also keeps the same screens while adapting its behavior to the mode. At startup it calls `GET /wfm/v1/info`, puts `mode` into `env.mode` and then starts routing (`app.js`). The helpers for the check are in `lib.js`.

```js
export const env = { mode: 'standalone' };
export const isFctl = () => env.mode === 'flightctl';
export const byMode = (fctl, standalone) => (isFctl() ? fctl : standalone);
```

The value of `env.mode` is decided by the result of `/info`. If the request fails, it stays at the initial value `standalone`. If the response has no `mode`, it is treated as `flightctl`; if it has one, that value is used.

`isFctl()` is used to decide whether to show parts of a screen. For example, the "Register device" button in the device list appears only in standalone, and the "Enrollment" panel (automatic approval of enrollment requests) on the "Management server settings" screen appears only in flightctl. For devices in flightctl mode, the flightctl device name is shown instead of the SPIFFE ID. The tabs for identity, polling and downtime, and child devices are not shown.

`byMode(forFlightctl, forStandalone)` is used to switch descriptions and notification text. Examples are the notification after saving settings and the message shown when you connect to the terminal.

## Tips for modifying the code

When you are unsure about a mode-related change, remember the following points.

Write new branches with `Standalone()` or `Adapted()`. Adding branches that compare the `SOUTHBOUND` string directly scatters the check.

When you add a new exchange with the device, decide who handles it in each mode. In standalone it is the client; in flightctl it is the adapter or `SyncClient`. If a feature exists in only one mode, the convention in this code is to return 409 in the other.

Even when you add a flightctl mode feature, do not change the flightctl source. Fill in missing information with the agent configuration and custom information that `50-edge-vms.sh` places.

When you add a part to the UI, check whether it needs to be shown or hidden with `isFctl()`. Showing a button for an operation that returns 409 in flightctl mode confuses users.
