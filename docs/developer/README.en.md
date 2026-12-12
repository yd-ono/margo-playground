[日本語](README.md) | **English**

# Developer documentation

This is the starting point for anyone who wants to read and modify the source of Margo Playground, a demo system for the Margo specification. It walks you through the layout of the repository, how to build and test, and how to roll your changes out to the demo environment.

How to set up the demo and use its screens is covered in the [user documentation](../user/README.en.md). To see how much of the Margo specification is implemented, check the [specification compliance table](../user/references/spec-compliance.en.md). This document assumes you have read those once.

## Where to start reading

If this is your first time in the codebase, read in the following order and the pieces will fit together.

1. Read the [overall architecture](architecture/architecture.en.md) to learn the components and how data flows between them.
2. Read [deployment modes](architecture/deployment-modes.en.md) to learn where the two setups, standalone and flightctl, diverge.
3. Read [Margo Gateway](architecture/gateway.en.md) and the [Margo management client](architecture/wfm-client.en.md) to see the inside of the management server (Workload Fleet Manager) and the device side.

When you read the code, start from `Run()` in `src/internal/gateway/server.go` for the gateway and from `Client.Run()` in `src/internal/client/client.go` for the client. Both start their listeners and loops there, so you can follow the processing step by step.

## Prerequisites

The demo runs containers and virtual machines (VMs) on a single host. Go and Node.js builds happen inside containers, so you do not need Go installed on the host.

The host needs the following software and `sudo` privileges.

- `podman` (used rootful; the scripts call `sudo podman`)
- `libvirt` and `virsh` (edge devices are created as KVM VMs)
- `helm` (pushes Helm charts to the OCI registry)
- `curl`, `python3`, `openssl`, `ssh`, `ssh-keygen` (helpers for the scripts)
- `firewall-cmd` (opens ports in flightctl mode)

The host is shared with other demos. For that reason, containers, networks and VMs carry the `margo-` prefix and avoid ports that are already in use. You can check the ports in use in [architecture.en.md](architecture/architecture.en.md#networks-and-ports).

## Repository layout

The source falls into three parts: the Go backend, the web UI written in Lit, and the shell scripts for deployment. The diagram below shows how they come together to form the demo environment.

```mermaid
flowchart LR
    subgraph go["Go (src/)"]
        cmd["cmd/<br/>executables"]
        internal["internal/<br/>gateway, client"]
        pkg["pkg/<br/>margo, spiffe, oci, factory"]
        cmd --> internal --> pkg
    end
    ui["ui/<br/>Web UI (Lit)"]
    images["images/*/Containerfile<br/>image definitions"]
    deploy["deploy/<br/>setup and teardown scripts"]
    images -- "build" --> go
    images -- "build" --> ui
    deploy -- "build, start" --> images
```

The Go code depends in the direction `cmd/` → `internal/` → `pkg/`. `pkg/` holds parts that stay close to the Margo specification itself, and it does not depend on `internal/`. The deployment scripts take care of building the images and starting the containers and VMs.

The following table lists what each directory contains. Use it to find where the feature you want to change lives.

| Path | Contents |
|---|---|
| `src/cmd/margo-gateway` | Entry point of Margo Gateway. Subcommands: `serve`, `init-pki`, `publish`, `push-compose`, `factory` (plays the manufacturer for zero-touch onboarding) |
| `src/cmd/margo-device-sim` | Device simulator. Simulated devices that go through zero-touch onboarding and use the Workload Management API ([zero-touch-and-fleet.en.md](architecture/zero-touch-and-fleet.en.md)) |
| `src/cmd/margo-wfm-client` | The Margo management client on the device (for standalone mode). Reads `-config` (default `/etc/margo/client.yaml`) |
| `src/cmd/margo-demo-app` | Workload of the sample app. Shows its parameters and sends metrics over OTLP |
| `src/internal/gateway` | The core of Margo Gateway ([gateway.en.md](architecture/gateway.en.md)). The flightctl adapter is in `adapter.go`, zero-touch onboarding in `ztp.go`, fleet management in `fleet.go`, and the simulator integration in `simulator.go` |
| `src/internal/client` | The core of the Margo management client ([wfm-client.en.md](architecture/wfm-client.en.md)) |
| `src/pkg/margo` | Data model of the Margo specification, validation, placement evaluation, JCS, bundle generation |
| `src/pkg/spiffe` | The Margo identity and authorization framework (Margo Identity and Authorization Framework) and the SPIFFE CA, identity certificates, certificate signing requests, trust bundles |
| `src/pkg/oci` | OCI Distribution (registry) client |
| `src/pkg/factory` | The manufacturer CA for zero-touch onboarding and issuing of factory certificates (Initial Device Identifier) (plays the device manufacturer) |
| `ui/` | Web UI (Lit + `@rhds/elements`, [ui.en.md](architecture/ui.en.md)) |
| `images/*/Containerfile` | Image definitions for `gateway`, `client`, `ui` and `demo-app` |
| `deploy/` | Setup and teardown scripts (`env.sh`, `10-` to `70-`, `up.sh`, `down.sh`, `uninstall.sh`). `70-ztp-device.sh` creates the zero-touch onboarding VM `edge-03` |
| `platform/charts/margo-otel-k8s` | Helm chart for the in-cluster OpenTelemetry collector on Kubernetes devices |
| `packages/` | Sample application packages (`hello-world`, `line-monitor`, `vision-inspector`) |
| `tools/fctl-api.sh` | Helper that calls flightctl's REST API directly in flightctl mode |
| `references/` | Sources of the Margo specification and flightctl (reference only; do not modify) |
| `.state/` | Generated files (certificate infrastructure, configuration, DB, registry, VM keys, `mode`). Not tracked by git |

`references/` is for reading only. The flightctl source lives there too, but this demo uses flightctl without changing a single line, so do not modify it.

## Building

The Go binaries and the UI are built by the multi-stage builds in `images/*/Containerfile`. Normally `deploy/30-margo.sh` runs the build for you, so you will rarely need to build by hand.

### Go binaries and container images

Each Containerfile first copies `src/` into a `docker.io/library/golang:1.24` stage. It then produces static binaries with `CGO_ENABLED=0 go build -trimpath -ldflags="-s -w"`. The build context is the repository root.

There are four images. `localhost/margo/gateway:1.0.0` contains two binaries, `./cmd/margo-gateway` and `./cmd/margo-device-sim`. Its runtime stage is `ubi9/ubi-minimal`.

The device-side `localhost/margo/margo-wfm-client:1.0.0` contains `./cmd/margo-wfm-client` plus `kubectl` v1.31.4 and `helm` v3.16.4. Its runtime stage is `fedora-minimal:44`, which also includes `podman-remote` and `podman-compose`. The client needs these tools because it installs workloads itself.

The remaining two are small. `localhost/margo/demo-app:1.0.0` puts `./cmd/margo-demo-app` on `ubi9/ubi-micro`. `localhost/margo/ui:1.0.0` runs `node build.mjs` on `ui/` in a `node:22` stage and puts the result on `ubi9/nginx-124`.

To build by hand, use the same command as `deploy/30-margo.sh`.

```bash
sudo podman build -f images/gateway/Containerfile -t localhost/margo/gateway:1.0.0 .
```

`deploy/30-margo.sh` pushes the client and demo app images to the local registry (`192.168.150.1:5050`). The devices pull the images from there.

### UI

The UI is bundled into a single ES module with esbuild. `ui/build.mjs` bundles `src/app.js` and copies the RHDS icons, token CSS and fonts into `dist/`.

```bash
cd ui
npm install
node build.mjs     # writes to dist/
```

In the image, `dist/` becomes the nginx document root. `ui/nginx.conf` proxies `/wfm/` to the gateway, so the UI and the admin API are served from the same origin.

## Starting and redeploying

`deploy/up.sh` builds the whole environment. After you change the source, you do not have to rebuild everything. `deploy/30-margo.sh --only` replaces just the component you changed.

### Starting everything

If you do not specify a mode, the environment is built in standalone mode. To get flightctl mode, set `MARGO_MODE`.

```bash
deploy/up.sh                       # standalone mode (default)
MARGO_MODE=flightctl deploy/up.sh  # flightctl mode
```

The diagram below shows the order in which `up.sh` calls the numbered scripts.

```mermaid
flowchart TD
    A["10-networks.sh<br/>podman and libvirt networks"] --> B{"Which mode?"}
    B -- "flightctl" --> C["20-flightctl.sh<br/>flightctl control plane"]
    B -- "standalone" --> D
    C --> D["30-margo.sh<br/>build, certificate infrastructure, registry, gateway, observability, UI<br/>(40-publish-samples.sh publishes the samples)"]
    D --> E["Record the mode in .state/mode"]
    E --> F["50-edge-vms.sh<br/>create edge-01, edge-02, gw-01"]
    F --> G{"Which mode?"}
    G -- "standalone" --> H["60-standalone-devices.sh<br/>install the management client on each VM"]
    G -- "flightctl" --> I["Done"]
    H --> I
```

The modes differ in only two places. In flightctl mode, `20-flightctl.sh` brings up the flightctl control plane. In standalone mode, `60-standalone-devices.sh` installs the management client on each VM.

`up.sh` does not create the zero-touch onboarding VM `edge-03`. Run `deploy/70-ztp-device.sh` when you need it.

To stop the environment, use `deploy/down.sh`. Add `--vms` to delete the VMs as well, and `--purge` to delete all generated files too. To remove only the installed mode, use `deploy/uninstall.sh`.

If a different mode is already installed, `up.sh` refuses to run. This keeps you from breaking the environment by mixing up modes. For the switching procedure, see [deployment-modes.en.md](architecture/deployment-modes.en.md#switching-modes).

### Rebuilding a single component

After you change the source, you can rebuild just the affected component. `--only` accepts the following five names.

- `deploy/30-margo.sh --only gateway` rebuilds and restarts the gateway. It also restarts the device simulator, which runs from the same image.
- `deploy/30-margo.sh --only ui` rebuilds and restarts the UI.
- `deploy/30-margo.sh --only client` rebuilds the client image and pushes it to the registry.
- `deploy/30-margo.sh --only charts` pushes `platform/charts` to the registry.
- `deploy/30-margo.sh --only sim` restarts the device simulator (without building).

Only `--only client` needs one more step after the push. In standalone mode, run `deploy/60-standalone-devices.sh --update` to restart the client on each device. Thanks to Quadlet's `Pull=newer`, the new image is pulled on restart.

In flightctl mode, you do not need this step, because the devices have no Margo management client. The gateway's flightctl adapter plays the client's role, so you roll changes out with `--only gateway`.

### Skipping the build

With `SKIP_BUILD=1`, `build()` in `30-margo.sh` skips the build when the image already exists. The value is passed on as an environment variable, so you can use it as `SKIP_BUILD=1 deploy/up.sh`. When you pass `--only`, however, it always builds.

## Testing

There are two kinds of tests. The first is the unit tests in `pkg/margo` and `pkg/spiffe`, which check the specification's data model and the handling of certificates. The second is the conformance tests, which check how the Margo API behaves against a running gateway.

### Unit tests

The host has no Go, so you run the unit tests in a `golang:1.24` container.

```bash
podman run --rm --security-opt label=disable -v "$PWD":/w:ro -w /w/src \
  docker.io/library/golang:1.24 go test ./pkg/margo/ ./pkg/spiffe/
```

The `pkg/margo` tests read the specification's examples under `references/specification`. That is why the command mounts the whole repository root read-only, not just `src/`. Note also that it uses `--security-opt label=disable` instead of `:Z`, so that SELinux labels are not rewritten.

`pkg/margo` has five tests. `TestSpecApplicationDescriptionExamples` checks that the specification's valid and invalid examples are judged correctly. `TestSpecDesiredStateExamplesRoundTrip` reads and writes examples such as the State Manifest (the list of a device's ApplicationDeployments) and checks that they round-trip.

The other three test individual features. `TestPlacement` covers evaluation of placement constraints, `TestCanonicalJSON` covers canonicalization with RFC 8785 (JCS), and `TestParameterValidation` covers validation of parameter values. In `pkg/spiffe`, `TestCSRRoundTripAndRotation` checks the round trip from a certificate signing request (Certificate Signing Request) to an issued identity certificate (SPIFFE Verifiable Identity Document), as well as switching trust anchors.

You can change the location of the specification source with the `MARGO_SPEC` environment variable. If the specification cannot be found, the tests that use its examples are skipped.

### Conformance tests

The gateway has built-in conformance tests that send real mutual TLS requests to its own Margo API and judge the results. You can run them from the "Specification conformance" screen in the UI, or by calling the admin API directly.

```bash
curl -s -X POST http://127.0.0.1:8480/wfm/v1/conformance/run | python3 -m json.tool
```

The `passed` and `total` fields of the response are the number of passed tests and the total. `results[]` lists the result of each test. Each element has a test ID (`id`, such as `tls-1` or `ds-3`), an area (`area`), a name (`title`), the relevant part of the specification (`spec`), the result (`passed`) and details (`detail`).

The tests call the Workload Management API (`127.0.0.1:8443`) and the certificate issuing service (Margo Identity Service, `127.0.0.1:9443`) with throwaway IDs (clients whose names start with `conformance-`). Because of that, they do not affect real devices.

## Debugging

When something does not work, start with the logs. Logs go to the containers and to systemd. In addition, Margo traffic is recorded in the gateway's event log, so you can trace afterwards what happened between a device and the gateway.

### Gateway

The gateway's logs are the container logs. You can see the Workload Management API exchanges in the event log channel `margo-wm`.

```bash
sudo podman logs -f margo-gateway
curl -s 'http://127.0.0.1:8480/wfm/v1/events?channel=margo-wm&limit=50'
```

You can also view the event log in the UI's "Interface monitor". For the list of channels, see [gateway.en.md](architecture/gateway.en.md#event-log). The gateway's persistent state lives in `.state/margo/data/state.json` (`/data/state.json` inside the container).

### Management client on a device

You can log in to the VMs with the maintenance SSH key. The user is `margo`.

```bash
ssh -i .state/vms/id_ed25519 margo@192.168.150.11   # edge-01 (edge-02 is .12, gw-01 is .21)
```

In standalone mode, the client runs as a Quadlet systemd service. Check its logs and persistent state like this.

```bash
sudo journalctl -u margo-wfm-client -f
sudo journalctl -u margo-otel-collector
sudo cat /var/lib/margo/client-state.json
```

Client log lines carry the `[margo-wfm-client]` prefix. Security-related events carry `[SECURITY]`, so filter on that string when you are looking for a deployment instruction that was rejected by validation.

flightctl mode is different. The devices have no Margo management client; the flightctl agent (`flightctl-agent`) installs the workloads and the collector. View the agent's logs with `journalctl -u flightctl-agent`, find the workloads with `sudo podman ps`, and view them with `podman logs`. Device capabilities (Profile) and deployment status (Deployment Status) are produced by the gateway's flightctl adapter, so check them in the event log's `flightctl` channel (method `ADAPT`).

### Device simulator (standalone mode only)

The device simulator runs simulated devices that go through zero-touch onboarding. Their onboarding and errors appear in the container logs, and their state appears in the admin API.

```bash
sudo podman logs -f margo-device-sim                                   # onboarding and errors of simulated devices
curl -s http://127.0.0.1:8480/wfm/v1/simulator | python3 -m json.tool  # state of simulated devices (phase, manifestVersion, etc.)
sudo ls .state/margo/sim/devices                                       # factory certificate, identity certificate and state per simulated device
```

Check the state of zero-touch onboarding with `GET /wfm/v1/ztp`, and the state of fleet policies with `GET /wfm/v1/fleet`.

### flightctl (flightctl mode only)

To look inside flightctl directly, use `tools/fctl-api.sh`. It creates a token with the gateway's OIDC signing key and calls flightctl's REST API (`https://127.0.0.1:3443`).

```bash
tools/fctl-api.sh GET /api/v1/devices
tools/fctl-api.sh GET /api/v1/enrollmentrequests
```

## Design documents

The internal design is documented under `architecture/`. For the big picture, read the [overall architecture](architecture/architecture.en.md), which explains the components, the networks, the two modes and the data flow of a deployment. Where the two modes diverge in the code is covered in [deployment modes (standalone / flightctl)](architecture/deployment-modes.en.md).

You can read about the management side in [Margo Gateway](architecture/gateway.en.md) and the device side in the [Margo management client](architecture/wfm-client.en.md). The gateway document covers its loops, how the State Manifest is built, and the translation to flightctl and the adapter. The client document covers the run loop, polling and validation, reconciliation (the process of converging on the desired state) and installation.

There are also documents per feature. The certificate infrastructure, SPIFFE IDs, the certificate issuing service, enrollment and rotation are in [identity and trust](architecture/identity-and-trust.en.md). Zero-touch onboarding, fleet policies and the simulator are in [zero-touch onboarding and fleet management](architecture/zero-touch-and-fleet.en.md). The WebSocket relay behind the UI's terminal is in [remote terminal](architecture/remote-terminal.en.md), and the screen layout, routing and build in [UI](architecture/ui.en.md).

### Design proposals

Major changes of direction are recorded as design proposals (Margo Playground Enhancement Proposal). If you wonder "why is the code like this?", read them.

- [Design proposal 001: make standalone mode the default](enhancements/mep-001-standalone-mode.en.md) explains why a setup that runs on Margo alone, without flightctl, became the default.
- [Design proposal 002: implement flightctl mode as a flightctl adapter](enhancements/mep-002-flightctl-adapter.en.md) explains why the Margo client was removed from devices in flightctl mode.
- [Design proposal 003: let users experience the user stories (zero-touch onboarding and fleet management)](enhancements/mep-003-user-stories-ztp-fleet.en.md) explains how the demo came to let you experience the [user stories on margo.org](https://margo.org/about/#interoperability).
