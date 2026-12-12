[日本語](mep-001-standalone-mode.md) | **English**

# Design proposal 001: make standalone mode the default

<!-- Design proposal (Margo Playground Enhancement Proposal). The format follows the Enhancement Proposals in references/flightctl/docs/developer/enhancements/ -->

- Status: implemented
- Created: 2026-12-11
- Related documents: [deployment-modes.md](../architecture/deployment-modes.en.md), [architecture.md](../architecture/architecture.en.md), [design proposal 002](mep-002-flightctl-adapter.en.md)

> Note: When this design proposal was written, flightctl mode had flightctl distributing the Margo management client to devices. Later, [design proposal 002](mep-002-flightctl-adapter.en.md) removed the client from flightctl-mode devices and changed the setup so that the gateway's flightctl adapter takes over the client's role. The descriptions of flightctl mode in this document reflect the setup before that change.

## Summary

This design proposal (Margo Playground Enhancement Proposal) records the decision to make "standalone mode", which runs on Margo alone, the default setup. The setup that places flightctl underneath is kept as "flightctl mode".

The default setup is standalone mode (`SOUTHBOUND=none`), in which the Margo management client installs workloads (the apps that run on devices) by itself. flightctl mode can still be built with `MARGO_MODE=flightctl`. To let you move between the two modes, `deploy/uninstall.sh` is also provided to remove the installed mode.

## Motivation

In the first implementation, the gateway converted Margo's desired state (Desired State) into flightctl device specs and left installation to the flightctl agent. The diagram below puts that setup side by side with the setup this design proposal aims for.

```mermaid
flowchart LR
    subgraph before["Before (flightctl only)"]
        g1["Margo Gateway"] --> f1["flightctl server"] --> a1["flightctl agent"]
        a1 --> w1["Installs workloads"]
        a1 --> c1["Margo client<br/>(observes and reports only)"]
    end
    subgraph after["After (standalone by default)"]
        g2["Margo Gateway"] -- "Workload Management API (mutual TLS)" --> c2["Margo client"]
        c2 --> w2["Installs workloads itself"]
    end
```

In the "before" diagram, the Margo client plays a supporting role. The flightctl agent installed the workloads, and the Margo client only watched and reported.

This setup had three problems.

First, it could not show the specification's flow. The software actually installing workloads on devices was outside the Margo specification. As a result, the demo could not show the flow in which "the client applies the desired state" ([Deployment Workflow](https://docs.margo.org/specification/margo-management-interface/desired-state/#deployment-workflow)). For a demo meant to teach Margo, the most important part was invisible.

Second, it was heavy. It required flightctl's control plane (API, worker, periodic, delta-worker, PostgreSQL, Valkey) plus the agent, so setup took a long time. Isolating problems when something went wrong was also harder.

Third, it was not self-contained in Margo. Device settings (polling interval, downtime, child targets, and so on) and the distribution of enrollment tokens depended on flightctl.

On the other hand, a setup that combines existing fleet management software with Margo is also worth showing. So flightctl mode is kept. Its role was later clarified in [design proposal 002](mep-002-flightctl-adapter.en.md) as "a setup that makes existing software conform to the Margo specification".

### Goals

The goals of this design proposal are:

- The default `deploy/up.sh` runs the whole demo on Margo alone, without flightctl
- The behavior of the Workload Management API and the certificate issuing service (Margo Identity Service) is the same in both modes
- Device settings that Margo documents cannot carry are delivered over the same mutual TLS as the Workload Management API, following the specification's extension mechanism (`x-<name>-extensions`, [Specification Extensions](https://docs.margo.org/specification/extensibility/specification-extensions/))
- Identity certificates (SPIFFE Verifiable Identity Document) can be obtained in enrolled mode ([Acquisition Modes](https://docs.margo.org/specification/identity/credential-provisioning/#acquisition-modes)), where the device's key never leaves the device
- flightctl mode can also be built with `MARGO_MODE=flightctl deploy/up.sh`
- `deploy/uninstall.sh` removes a mode so you can switch to the other one while keeping the Margo layer (registry, UI, certificate infrastructure, catalog, device identities)
- The flightctl source (`references/flightctl`) is not modified

### Non-goals

To keep the scope from growing too large, some things are not covered.

Running both modes at the same time is out of scope for this demo. Running deployments are not carried over across modes either. When you switch, everything is removed first.

installed mode in standalone (distributing keys created by the management server) is also out of scope, because there is no distribution channel that can deliver keys securely. Production device provisioning mechanisms (such as FDO) are not covered either. The bootstrap script is a simple method meant for the demo.

## Proposal

Add `none` to the gateway's `SOUTHBOUND` environment variable and make it the default. With `none`, the gateway creates no flightctl client and performs no conversion.

On the device side, everything starts when the device owner runs the bootstrap script. The diagram below shows the flow from the device being registered with the management server (Workload Fleet Manager) to installing apps by itself.

```mermaid
sequenceDiagram
    autonumber
    participant OW as Device owner<br/>(60-standalone-devices.sh)
    participant GW as Management server
    participant DV as Device
    OW->>GW: POST /wfm/v1/clients (add to the accept list)
    OW->>GW: GET /wfm/v1/clients/{id}/bootstrap
    GW-->>OW: Script (with a fresh single-use enrollment token each time)
    OW->>DV: Run as root
    DV->>DV: Place client.yaml, initial trust anchor, trust bundle, and token<br/>start the management client and collector with Quadlet
    DV->>GW: POST /enroll/v1/svid (certificate signing request for a key created on the device)
    GW-->>DV: Identity certificate
    DV->>GW: GET /api/v1/x-margo-demo-extensions/client-config
    DV->>GW: Poll the State Manifest
    DV->>DV: Install by itself with podman-compose / helm
```

The second half of the diagram is the Margo specification's flow itself. The device receives its identity certificate, fetches its State Manifest (the list of the device's ApplicationDeployments), and installs by itself. flightctl appears nowhere.

The UI's terminal changes too. Instead of flightctl's remote console, the gateway relays SSH using the device owner's maintenance key.

### User stories

This proposal has two kinds of people in mind.

The first wants to learn the Margo specification. Without knowing flightctl, they want to run just `deploy/up.sh` and verify everything from publishing an app to installing it on a device, using only Margo's APIs.

The second wants to explain how to put Margo on top of existing fleet management software. They want to run `deploy/uninstall.sh`, then `MARGO_MODE=flightctl deploy/up.sh`, and show flightctl mode with the same catalog and the same devices.

### Notes and constraints

The Margo specification does not define how devices are provisioned, how device settings are distributed, or remote shells. So standalone mode's bootstrap script, the `client-config` extension, and the SSH terminal are all mechanisms specific to this demo. The `client-config` extension is named `x-margo-demo-extensions`, following the specification's rules for extension keys.

The bootstrap script contains a secret (the enrollment token). Treat it as a secret until it has been run.

### Risks and mitigations

Three risks were anticipated.

First, you might build with the modes mixed. To prevent this, the installed mode is recorded in `.state/mode`, and `up.sh` refuses to build a different mode. Also, if a flightctl agent is running on a VM, `60-standalone-devices.sh` tells you to run `uninstall.sh` first and exits.

Next, workloads might be left behind after a mode is removed. So `uninstall.sh` first removes all deployments through the management server. It then deletes Margo's Compose projects and Kubernetes namespaces on each VM.

Finally, client updates might not reach devices. In standalone mode, after `deploy/30-margo.sh --only client`, you run `deploy/60-standalone-devices.sh --update` to restart the clients so they pull the new image.

## Design details

The implementation of each component is described in [deployment-modes.md](../architecture/deployment-modes.en.md). This section records only the key points of where the modes diverge.

The gateway branches on `Gateway.Standalone()` (`g.Fctl == nil`). standalone-only logic lives in `standalone.go` (`apiRegisterClient`, `apiBootstrap`, `handleClientConfig`). flightctl-only APIs (enrollment requests, agent configuration) return 409 in standalone. `GET /wfm/v1/info` returns the mode (`mode`).

The client branches on the `flightctlManaged` setting (since design proposal 002, the `true` path is no longer used). standalone-only logic lives in `internal/client/standalone.go` (`syncExt`, `applyExt`, `applyPlatform`, `applyHost`, `removeHost`) and is called from `Runtime.Adopt` / `Remove`.

In the deploy scripts, `env.sh` determines `MARGO_MODE`. `up.sh` runs `20-flightctl.sh` or `60-standalone-devices.sh` depending on the mode, and `30-margo.sh` switches `SOUTHBOUND` and the SSH key mount.

The UI reads `mode` from `/info` at startup. It then uses `isFctl()` and `byMode()` to switch screens and descriptions.

### Switching modes

When you switch modes, you always pass through the "Margo layer only" state. The diagram below shows the transitions.

```mermaid
flowchart LR
    s["standalone<br/>installed"] -- "deploy/uninstall.sh" --> m["Margo layer only<br/>(no .state/mode)"]
    m -- "MARGO_MODE=flightctl deploy/up.sh" --> f["flightctl<br/>installed"]
    f -- "deploy/uninstall.sh" --> m
    m -- "deploy/up.sh" --> s
```

In the middle state, the registry, UI, certificate infrastructure, catalog, and device identities remain. So you do not have to rebuild everything each time you switch.

## Implementation history

- 2026-12-11: Implemented `SOUTHBOUND=none` and standalone mode and made it the default. Kept flightctl mode, buildable with `MARGO_MODE=flightctl`. Added `deploy/uninstall.sh`.
- 2026-12-11: [Design proposal 002](mep-002-flightctl-adapter.en.md) changed flightctl mode to the flightctl adapter approach.

## Drawbacks

This design has costs. Branches for the two modes run through the gateway, client, scripts, and UI. So every change has to be checked in both modes.

Also, in standalone mode, the device status that flightctl provided (such as OS update status) and the agent-driven console are not available. Instead, host information is reported through the profile's vendor extension, and the terminal is provided over SSH.

## Alternatives

Three other options were considered, and none was adopted.

Keeping only flightctl mode had the advantage of requiring no changes. But it could not show the Margo client applying workloads, and the demo would keep depending on flightctl.

Removing flightctl mode would simplify the setup. But it would lose the example of putting Margo on top of existing fleet management software. Because the integration works through configuration alone without changing flightctl's source, the cost of keeping it was judged to be small.

Distributing device settings only by rewriting `client.yaml` had the advantage of needing no new API. But standalone mode has no distribution channel like flightctl's, so you would have to log in to the device every time a setting changes. Distributing settings through a vendor extension over the same mutual TLS as the Workload Management API lets you reuse Margo's authentication and authorization as-is, so that option was adopted.
