[日本語](architecture.md) | **English**

# Architecture

This design document describes the overall structure of Margo Playground. Read it before you touch the source, and you will see which part runs where and what it talks to. It covers the components, networks and ports, the two deployment modes, and the data flow until an app reaches a device.

## The problem we are solving

Margo is a common specification for delivering apps to industrial edge devices. The specification calls the side that delivers apps the management server (Workload Fleet Manager), and the side inside the device that receives instructions the management client (Workload Fleet Manager Client). The exchange between the two is defined as the Workload Management API ([specification](https://docs.margo.org/specification/margo-management-interface/api-requirements-and-security/#general-requirements)).

The purpose of this demo is to let you run that specification locally and see it work. To that end, the design has three goals.

- Reproduce the behavior written in the specification, without shortcuts.
- Also show how to make existing fleet management software (flightctl) conform to Margo.
- Run on a single shared host without colliding with other demos.

The first two goals became the two deployment modes. Standalone mode is the reference setup that fully reproduces the Margo specification. flightctl mode is a setup that makes existing software (flightctl) conform to the Margo specification. The default is standalone. The third goal shows up in the `margo-` name prefix and in the dedicated network design.

## System overview

Users operate the management server through the UI in their browser. The management server tells devices their desired state (Desired State) through the Workload Management API. The diagram below shows the relationship between the containers on the host and the edge VMs. The Workload Management API arrows are those of standalone mode.

```mermaid
flowchart LR
    user["User (browser)"]
    dev["App developer<br/>(deploy/40-publish-samples.sh)"]

    subgraph host["Host (podman / margo-net 10.89.150.0/24)"]
        ui["margo-ui<br/>nginx :8800"]
        gw["margo-gateway<br/>Margo Gateway (management server)"]
        reg["margo-registry<br/>OCI registry :5050"]
        otel["margo-otel-central<br/>OTLP :4318"]
        prom["margo-prometheus<br/>:9095"]
        fctl["flightctl control plane<br/>(flightctl mode only)"]
    end

    subgraph edge["Edge VMs (virbr-margo 192.168.150.0/24)"]
        e1["edge-01<br/>Compose"]
        e2["edge-02<br/>Compose + Helm (MicroShift)"]
        g1["gw-01<br/>see-thru gateway"]
    end

    user --> ui --> gw
    dev --> reg
    gw --> reg
    gw -.-> fctl
    e1 & e2 & g1 -- "Workload Management API (mutual TLS, 192.168.150.2:443)<br/>standalone mode" --> gw
    e1 & e2 & g1 -- "Certificate issuing service :9443" --> gw
    e1 & e2 & g1 -- "Images / charts" --> reg
    e1 & e2 & g1 -. "Only when opted in" .-> otel
    otel --> prom
    gw --> prom
```

At the center of the diagram is `margo-gateway`. Both the UI and the devices talk to the gateway first. The app artifacts live in the OCI registry, and devices pull them from there directly. Devices send metrics only when they opt in.

## Components

The control plane runs as rootful podman containers on the host, and the devices run as libvirt VMs.

At the center is Margo Gateway, `margo-gateway` (`src/internal/gateway`). It serves the Workload Management API and the certificate issuing service (Margo Identity Service: discovery, trust bundles, certificate issuance, zero-touch onboarding), and it also handles the admin API for the UI. Reconciliation of fleet policies (the process of converging on the desired state) runs here too. In flightctl mode it additionally contains the translation to flightctl and the flightctl adapter. The adapter is the part that plays the role of the management client on behalf of each device.

The UI, `margo-ui` (`ui/`), provides screens such as the app catalog, deployments, devices, certificates and the interface monitor. It proxies requests to `/wfm/` to the gateway.

The registry, `margo-registry` (`registry:2`), is an OCI registry that serves as both the application registry (Application Registry) and the component registry (Component Registry) ([specification](https://docs.margo.org/specification/applications/application-registry/#overview-of-api-endpoints)). The central observability stack, `margo-otel-central` and `margo-prometheus`, receives and stores the metrics that devices opt in to send. All the parts so far run in both modes.

What changes with the mode is the device side. In standalone mode, each device runs the Margo management client, `margo-wfm-client` (`src/internal/client`). The client polls the Workload Management API, installs workloads and reports their status.

In flightctl mode, the flightctl agent `flightctl-agent` (an RPM from COPR) installs the workloads and the collector instead. Following the device owner's configuration, the agent also reports the hardware information that device capabilities (Profile) are built from. On the host, the flightctl control plane `margo-flightctl-*` (API, worker, periodic, delta-worker, DB, KV) runs. It uses the upstream images unchanged.

The collector on a device is an OpenTelemetry collector provided by the device owner. Compose devices use `margo-otel-collector`, and Kubernetes devices use the `margo-otel-k8s` chart.

There are three edge VMs: `margo-edge-01` (Fedora 44), `margo-edge-02` (CentOS Stream 9 + MicroShift) and `margo-gw-01` (see-thru gateway). When needed, you can add `margo-edge-03` (Fedora 44, `70-ztp-device.sh`), which joins through zero-touch onboarding. `edge-03` and the device simulator `margo-device-sim` (`src/cmd/margo-device-sim`) are used only in standalone mode. The simulator provides simulated devices that go through zero-touch onboarding and use the Workload Management API. Their installs are simulated.

## Networks and ports

All networks and ports are defined in `deploy/env.sh`. The part of the design that took the most care is how port 443 of the Workload Management API is handled.

The host runs another piece of software that DNATs port 443 on every address. The Margo specification, on the other hand, requires port 443 for the Workload Management API ([Transport](https://docs.margo.org/specification/margo-management-interface/api-requirements-and-security/#transport)). So the Workload Management API is exposed not on a host address but on an address dedicated to the gateway.

### Networks

There are three networks. `margo-net` (podman bridge, `10.89.150.0/24`) is for the control plane containers to talk to each other.

`margo-edge` (libvirt NAT, bridge name `virbr-margo`) is the `192.168.150.0/24` network that the edge VMs connect to. The host is `192.168.150.1`, `edge-01` is `.11`, `edge-02` is `.12`, `gw-01` is `.21` and `edge-03` is `.13`.

The third, `margo-edge-direct`, is a podman unmanaged bridge that shares `virbr-margo`. Its only address is `192.168.150.2`, dedicated to the Workload Management API. The diagram below shows these three networks and how the gateway connects to them.

```mermaid
flowchart LR
    subgraph hostnet["Host"]
        subgraph mnet["margo-net 10.89.150.0/24"]
            gw["margo-gateway"]
            others["UI, registry, observability"]
        end
    end
    subgraph vbr["virbr-margo 192.168.150.0/24"]
        direct["192.168.150.2<br/>(margo-edge-direct)"]
        hip["192.168.150.1<br/>(host)"]
        vms["edge-01 .11 / edge-02 .12<br/>gw-01 .21 / edge-03 .13"]
    end
    gw --- direct
    gw --- others
    vms -- "Workload Management API :443" --> direct
    vms -- "Certificate issuing service :9443, registry :5050" --> hip
```

As the diagram shows, devices send only Workload Management API traffic to `192.168.150.2`, and reach the certificate issuing service and the registry at the host address. `30-margo.sh` creates `/etc/containers/networks/margo-edge-direct.json` and assigns `192.168.150.2` directly to the gateway container. The gateway is attached to both `margo-net` and `margo-edge-direct`, so the host's DNAT does not affect it.

### Ports

The following table lists the ports defined by `deploy/env.sh`. Use it to check which ports are free when you add or change one.

| Variable | Port | Exposed on | Contents |
|---|---|---|---|
| `PORT_MARGO_WFM` | 443 | `192.168.150.2` (attached directly to the container) | Margo's Workload Management API (mutual TLS). The specification requires 443 ([Transport](https://docs.margo.org/specification/margo-management-interface/api-requirements-and-security/#transport)) |
| `PORT_MARGO_MIS` | 9443 | Host | Certificate issuing service. Discovery document, SPIFFE trust bundle, `/enroll/v1/svid` |
| `PORT_GW_ADMIN` | 8480 | `127.0.0.1` only | The gateway's admin API (8080 inside the container). The UI proxies to it |
| `PORT_UI` | 8800 | Host | UI |
| `PORT_REGISTRY` | 5050 | Host | OCI registry (HTTPS, certificate from the infrastructure CA) |
| `PORT_OTEL` | 4318 | Host | Central OTLP/HTTP collector |
| `PORT_PROM` | 9095 | `127.0.0.1` only | Prometheus |
| `PORT_FCTL_API` | 3443 | Host | flightctl's user API (flightctl mode) |
| `PORT_FCTL_AGENT` | 7443 | Host | Endpoint for flightctl agents (flightctl mode) |

Inside the gateway container, two more ports are open. `:8443` is a second listener for the Workload Management API, used by the conformance tests and the API playground. `:8090` is the OIDC issuer for flightctl.

## The two deployment modes

Who installs the workloads is decided by the gateway's environment variable `SOUTHBOUND`. The default `none` means standalone mode, and `flightctl` means flightctl mode. In both modes, the UI, the admin API, the catalog and the deployment records stay the same. The only difference is how things are carried between the management server and the devices. [deployment-modes.en.md](deployment-modes.en.md) explains in detail where the implementation branches.

### Standalone mode (`SOUTHBOUND=none`)

Standalone mode is the reference setup that fully reproduces the Margo specification. The devices run the Margo management client, which talks to the management server over the mutual TLS Workload Management API and installs workloads itself. The arrows in the overview diagram are those of this mode.

The device configuration managed by the management server (such as the polling interval) is delivered through the `client-config` endpoint of a vendor extension ([Specification Extensions](https://docs.margo.org/specification/extensibility/specification-extensions/)). Certificates are issued through `/enroll/v1/svid` of the certificate issuing service. The UI's terminal is relayed over SSH from the gateway to the device.

`deploy/60-standalone-devices.sh` prepares the devices.

1. It registers the device with `POST /wfm/v1/clients`.
2. It fetches the bootstrap script with `GET /wfm/v1/clients/{id}/bootstrap`.
3. It runs the script on the VM and starts the client.

### flightctl mode (`SOUTHBOUND=flightctl`)

flightctl mode is a setup that makes existing software (flightctl) conform to the Margo specification. Margo Gateway sits on top, and below it the server and agent are flightctl's alone. The devices have no Margo management client. The diagram below shows how two parts inside the gateway connect to flightctl.

```mermaid
flowchart LR
    subgraph host["Host"]
        ui["margo-ui"]
        subgraph gwbox["margo-gateway (SOUTHBOUND=flightctl)"]
            tr["Translation (translate.go)<br/>deployment instructions → device spec"]
            ad["flightctl adapter (adapter.go)<br/>device status → Profile, Deployment Status"]
        end
        fapi["margo-flightctl-api<br/>plus worker, DB"]
        reg["margo-registry"]
    end
    subgraph dev["Edge VM"]
        agent["flightctl-agent"]
        wl["Workloads"]
        col["margo-otel-collector<br/>(flightctl compose app)"]
    end
    ui --> gwbox
    tr -- "Device spec (PUT), approval, console" --> fapi
    fapi -- "Device status (fetched every 10 seconds)" --> ad
    agent -- "Fetch desired state, report status" --> fapi
    agent --> wl
    agent --> col
    agent -- "Images / charts" --> reg
```

Notice that different parts do the work on the way out and on the way back. On the way out is the translation (`translate.go`). It converts the State Manifest (the list of a device's ApplicationDeployments) into a flightctl device spec and leaves the installation of workloads to the flightctl agent.

On the way back is the flightctl adapter (`adapter.go`). The adapter plays the role of the management client for each device. It builds the Profile and the deployment status (Deployment Status) from flightctl's device status and records them with the same processing as when they arrive through the Workload Management API.

What flightctl delivers to the devices is only the workloads and the device owner's platform component (the OpenTelemetry collector). The flightctl source is unchanged. For details, see [gateway.en.md](gateway.en.md#flightctl-adapter) and [design proposal 002](../enhancements/mep-002-flightctl-adapter.en.md).

## Zero-touch onboarding and fleet management

Margo publishes user stories from the viewpoint of roles such as factory operators ([user stories on margo.org](https://margo.org/about/#interoperability)). This demo adds three mechanisms so that you can experience them. None of them changes the Margo interfaces as a device sees them (identity certificate, Workload Management API, State Manifest).

The first is zero-touch onboarding, a custom extension available only in standalone mode. The device presents the manufacturer's factory certificate (Initial Device Identifier: a certificate the manufacturer installs at the factory) and receives an identity certificate (SPIFFE Verifiable Identity Document) through `POST /enroll/v1/svid`. The operator trusts the manufacturer on the management server and reserves the serial numbers to accept in advance.

The second is fleet management, a feature of the management server. A policy creates an ordinary ApplicationDeployment for each device that matches its label conditions. It handles staged rollouts, per-site state and update windows, and deployment patterns.

The third is the device simulator (standalone mode), a tool for the demo. The simulated devices of `margo-device-sim` actually perform zero-touch onboarding and Workload Management API communication.

For details, see [zero-touch-and-fleet.en.md](zero-touch-and-fleet.en.md) and [design proposal 003](../enhancements/mep-003-user-stories-ztp-fleet.en.md).

## Data flow of a deployment

This section follows an app from the moment you deploy it in the UI, through running on a device, until its status comes back to the UI. The flow in the specification is in [Deployment Workflow](https://docs.margo.org/specification/margo-management-interface/desired-state/#deployment-workflow). The diagram below shows the flow in standalone mode.

```mermaid
sequenceDiagram
    autonumber
    participant UI as UI
    participant GW as Margo Gateway
    participant REG as Registry
    participant CL as Management client
    participant RT as podman-compose / helm

    UI->>GW: POST /wfm/v1/deployments (package, version, profile, device, values)
    GW->>GW: Validate placement constraints and parameters, generate ApplicationDeployment
    GW->>GW: Compute the YAML's sha256, rebuild the State Manifest (manifestVersion+1, JCS, ETag, bundle)
    loop Every polling interval
        CL->>GW: GET /api/v1/deployments (If-None-Match: ETag)
        GW-->>CL: 200 State Manifest (304 if unchanged)
    end
    CL->>GW: GET /api/v1/bundles/{digest} or /api/v1/deployments/{id}/{digest}
    CL->>CL: Verify digests, evaluate placement constraints on the device
    CL->>REG: Fetch Compose archive or Helm chart
    CL->>RT: up -d / helm upgrade --install
    CL->>GW: POST /api/v1/deployments/{id}/status (pending → installing → installed)
    UI->>GW: GET /wfm/v1/deployments/{id}
    GW-->>UI: Status and history
```

The key point of the diagram is that the gateway never pushes anything to a device. The gateway only updates the State Manifest and waits; it is the client that comes to fetch it. Broken into steps, the flow looks like this.

1. Create the deployment. When the UI sends a `DeploymentRequest`, the gateway takes the components, parameters and placement constraints from the application description (Application Description) in the catalog. It then creates the deployment instruction ([ApplicationDeployment](https://docs.margo.org/specification/margo-management-interface/desired-state/#applicationdeployment-yaml-definition)) (`deployments.go`).
2. Update the State Manifest. The gateway stores the YAML as a content-addressed blob and rebuilds the [State Manifest](https://docs.margo.org/specification/margo-management-interface/desired-state/#endpoints-state-manifest) for each client. `manifestVersion` increases monotonically per client.
3. The client polls. It asks with `If-None-Match`. It refuses the response if the ETag differs from the digest of the body, or if `manifestVersion` is less than or equal to the stored value ([Client Validation Rules](https://docs.margo.org/specification/margo-management-interface/desired-state/#client-validation-rules)).
4. Fetch the YAML. On the first fetch or when there are many changes, the client fetches the [bundle](https://docs.margo.org/specification/margo-management-interface/desired-state/#endpoints-deployment-bundle) (tar.gz); when there are few, it fetches the individual YAML files. It verifies the digests.
5. Install. The client evaluates the placement constraints on the device and then installs the workload.
6. Report status. The client observes the state of containers and Pods and sends the [deployment status](https://docs.margo.org/specification/margo-management-interface/deployment-status/#request-body-attributes) whenever it changes.
7. Deletion is communicated only by disappearing from the State Manifest. When the client uninstalls and reports `removed`, the record becomes `deleted`.

In flightctl mode, steps 1 and 2 are the same. Steps 3 to 7 differ: the gateway does the work instead of a client on the device.

First, after step 2, `syncLoop` runs `SyncClient` and replaces the device spec with `PUT` ([gateway.en.md](gateway.en.md#translation-to-flightctl)). A deployment that was forced even though its placement constraints are not met is held back and not passed to flightctl. Steps 3 to 5 become the flightctl agent installing the workload and reporting the app's status to flightctl.

Steps 6 and 7 are the job of the flightctl adapter. Every 10 seconds the adapter reads the device status, turns it into deployment status and records it ([gateway.en.md](gateway.en.md#flightctl-adapter)). When the app disappears from the device, it becomes `removed`, and the record becomes `deleted`.

## Related documents

The gateway's internals are in [gateway.en.md](gateway.en.md), and the client's internals are in [wfm-client.en.md](wfm-client.en.md). The certificate infrastructure and SPIFFE IDs are explained in [identity-and-trust.en.md](identity-and-trust.en.md), and zero-touch onboarding, fleet management and the device simulator in [zero-touch-and-fleet.en.md](zero-touch-and-fleet.en.md). For the UI's terminal see [remote-terminal.en.md](remote-terminal.en.md), and for the UI's structure see [ui.en.md](ui.en.md).
