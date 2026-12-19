[日本語](README.md) | **English**

# Margo demo system (Margo Playground)

Factory app distribution without vendor walls. Margo Playground is a demo environment that lets you run Margo, the open specification for the edge, end to end on your own machine.

[![Margo Playground demo video (about 4 minutes)](https://img.youtube.com/vi/rEeo5Wy_cW4/maxresdefault.jpg)](https://youtu.be/rEeo5Wy_cW4)

This promotional video walks through the margo.org user story on real devices in standalone mode (about 4 minutes, narrated in Japanese).

## Requirements

The management-side containers and the VMs that play the edge devices run together on a single Linux host. It does not have to be RHEL. Nothing uses RHEL-specific features or images that need a subscription, so any Linux that meets the conditions below should work. It has been tested on RHEL 9.6.

| Item | Minimum | Recommended | Notes |
|---|---|---|---|
| OS | A Linux with systemd (x86_64) | RHEL 9 family, Fedora, CentOS Stream 9 or later, and so on | Tested on RHEL 9.6 (kernel 5.14). Needs podman 5.0 or later, libvirt / KVM, and firewalld |
| CPU | 8 threads (x86_64 with virtualization support) | 12 threads or more | The VMs total 8 vCPUs. `/dev/kvm` must be available. Tested with 16 threads |
| Memory | 24 GiB | 32 GiB or more | The VMs are allocated 14 GiB in total. edge-03 adds 2 GiB, and each container device up to 2 GiB |
| Disk (free) | 50 GiB | 100 GiB or more | Measured: about 15 GiB for the VMs and about 8 GiB for container images. Each VM disk can grow up to 30 GiB |

The software you need is `podman`, `libvirt` / KVM (`virsh`, `virt-install`, `qemu-img`), `firewalld`, `genisoimage`, `python3`, `curl`, and `ssh`. Flightctl mode also uses `helm`. Every container runs under root podman, so work as a user who can use `sudo`. You do not need Go or Node.js: builds run inside containers.

An internet connection is also required to download container images, VM cloud images, RPMs, and MicroShift. Disk space is used mainly under `/var/lib/libvirt/images` and `/var/lib/containers`.

## Try it first

Prepare a Linux host that meets the [requirements](#requirements).
For details, see [Preparing for installation](docs/user/installing/preparing-installation.en.md).

Once the host is ready, fetch the reference sources and then run the setup script.
The reference sources (flightctl, the Margo specification Preview Release 4, and the Compose and Helm deployment technology specifications) are fetched into `references/`, pinned to the commits that were current when the demo was built. None of them is included in this repository.

```bash
tools/fetch-references.sh            # Fetch flightctl and the Margo specifications (core and the two deployment technology specifications) into references/
deploy/up.sh                         # standalone mode: networks → Margo layer → create VMs → install Margo client (60-standalone-devices.sh)
MARGO_MODE=flightctl deploy/up.sh    # flightctl mode: networks → flightctl → Margo layer → create VMs / enroll agents
```

A single `deploy/up.sh` sets up everything: the networks, the control plane, and the edge VMs.
Pick one of the two modes and run it. The default is standalone mode.

When setup finishes, open http://localhost:8800 in your browser (from another machine, use `http://<host>:8800`).
In flightctl mode, first approve the enrollment requests on the "Devices" page of the UI.
To start the demo over from scratch, click "Reset demo" in the top-right corner of the UI.

## Overview

Margo Playground is a demo environment for managing applications and devices at the edge (in factories, for example) according to the Margo specification.
From the application catalog UI, you distribute apps using only the interfaces defined by the Margo specification.

You can walk through the whole cycle exactly as the specification describes it: publishing an app, registering it in the catalog, distributing it to devices, and checking its status.
Because you can compare the on-screen explanation of the specification with the real traffic flowing behind it, you get a hands-on feel for flows that are hard to grasp from reading the specification alone.

## Why Margo

A factory floor is filled with devices and apps from many different companies.
Yet each company manages them in its own way. Every new app brings another management tool, and once you pick a product, it becomes hard to move away from it.

[Margo](https://margo.org/) is an open specification, developed under the Linux Foundation, that sets out to solve this problem.
It standardizes how apps are packaged, how instructions are delivered to devices, how results are reported back, and how each side verifies the other.
With those in common, you can combine any company's apps, any company's devices, and any company's management software.

A specification, however, is hard to appreciate from text alone.
This demo was built to show how each rule in the specification looks on real screens and in real traffic.
The ideas behind Margo are explained in detail in the [Introduction](docs/user/introduction.en.md).

## Terms and abbreviations

The Margo specification and industry materials are full of English abbreviations.
The documents and UI in this repository mainly use plain, descriptive terms so that the meaning comes across.
Abbreviations still appear as-is in parts of the UI, in source code, in logs, and in the original specification. When you meet one, read it with the meaning given in the table below.

| Abbreviation | Official name | Term used in these docs | Role |
|---|---|---|---|
| WFM | Workload Fleet Manager | management server | The management side that distributes apps to many devices and collects their status. In this demo, Margo Gateway and the UI play this role. |
| WFM Client | Workload Fleet Manager Client | management client | Software inside the device that talks to the management server, installs and removes apps according to the deployment instructions, and reports the results. In standalone mode, the Margo management client plays this role; in flightctl mode, the Gateway's flightctl adapter does. |
| WM API | Workload Management API | Workload Management API | The Margo API through which the management server and devices exchange device capabilities (Profile), State Manifests, and deployment status. In this demo, it is served at `https://192.168.150.2:443`. |
| MIAF | Margo Identity and Authorization Framework | Margo identity and authorization framework | The complete set of Margo rules that lets the management server and devices verify each other's identity and authorize communication. It defines how certificates are obtained and how trusted CAs are distributed. |
| MIS | Margo Identity Service | certificate issuing service | The role that issues identity certificates and distributes the list of trusted CAs (the trust bundle). In this demo, the Gateway also fills this role on `:9443`. |
| SVID (X.509-SVID) | SPIFFE Verifiable Identity Document | identity certificate | An X.509 certificate carrying a name of the form `spiffe://...`. It is the ID card that the management server and devices show each other over mutual TLS, and it is renewed before it expires. |
| IDevID | Initial Device Identifier | factory certificate | The certificate that the manufacturer installs on a device at the factory. In this demo's zero-touch onboarding, a device presents it to receive its identity certificate. |
| ZTP | Zero Touch Provisioning | zero-touch onboarding | A mechanism that registers a device with the management server without any human action; you just power it on. This demo implements the parts the specification does not yet define as its own extension (standalone mode). |
| MEP | Margo Playground Enhancement Proposal | design proposal | A document that records a major design decision for this demo. Proposals live in `docs/developer/enhancements/`. |
| TOFU | Trust On First Use | trusting the first peer you connect to | An approach that trusts the trust information received on the first connection without verifying it. The Margo specification forbids this, and in this demo, too, devices verify the other side with an initial trust anchor they already hold. |
| CSR | Certificate Signing Request | certificate signing request | A request for a certificate for a key that the device generated itself. It lets the device obtain a certificate without the key ever leaving the device (the enrolled mode). |
| mTLS | mutual TLS | mutual TLS | TLS in which both sides show certificates and verify each other's identity. All communication between a Margo management server and its devices is protected this way. |
| JWK Set | JSON Web Key Set | key set | A format that lists public keys and CA certificates in JSON. It is used to distribute the trust bundle (`/.well-known/spiffe/bundle.json`). |
| PKI | Public Key Infrastructure | certificate infrastructure | The whole system for verifying identities with certificates, covering CAs, certificates, keys, and trust bundles. In this demo, it is generated under `.state/`. |
| SPIFFE | Secure Production Identity Framework For Everyone | SPIFFE | A standard that expresses a software identity as a name (SPIFFE ID) and a certificate. Margo identity certificates follow this format. |
| CA | Certificate Authority | certificate authority (CA) | The issuer that signs certificates and vouches for them. This demo has a root CA, an issuing CA, and a manufacturer CA. |
| OCI | Open Container Initiative | OCI | The standard for container images and registries. Application Packages are also stored in and distributed from an OCI registry. |

## Features

This demo follows Margo specification Preview Release 4 (2026-12-15; Workload Management API 1.0.0-rc.4). The rules specific to Compose and Helm follow the [deployment technology specifications](https://docs.margo.org/deployment-technology-specifications/registry) that were split out of the core.
The demo has two modes with different purposes.
The default, standalone mode, is the reference setup that fully reproduces the Margo specification. The management server (Workload Fleet Manager), which distributes apps, and the Margo management client on each device talk over [Margo's Workload Management API](https://docs.margo.org/specification/margo-management-interface/workload-management-api-1.0.0-rc.4). The traffic is protected by mutual TLS, in which both sides present identity certificates (SPIFFE Verifiable Identity Documents).
The other, flightctl mode, is a setup that makes existing software (flightctl) conform to the Margo specification. Margo Gateway sits on top, and below it the server and agents are flightctl only. There is no Margo management client on the devices; the Gateway's flightctl adapter takes over that role.
Both modes use the same UI and the same management API (the north API).

Next, you can experience the [margo.org user story](https://margo.org/about/#interoperability) from start to finish.
It is the story of a plant operator who tries apps from two companies on a test line, rolls them out to factories around the world, and runs everything from one place.
Three features make this possible.
The first is zero-touch onboarding (a demo extension, standalone). Using a factory certificate (Initial Device Identifier) installed by the manufacturer and an image shared by every unit, a device receives its identity certificate and its name just by being powered on. It fills the [bootstrap layer that the Margo identity and authorization framework does not yet define](https://docs.margo.org/specification/identity/credential-provisioning/#identity-layers-informative) (Margo Identity and Authorization Framework).
The second is fleets (a management server feature). A policy distributes an app to the devices selected by labels (`site`, `line`) and updates them in waves of a set size (stopping automatically on failure). There are also per-site health views and update windows (standalone only), and reusable deployment patterns.
The third is the device simulator (standalone). It adds hundreds of simulated devices, each of which onboards zero-touch as a real management client and speaks the Workload Management API.
For details, see [Experiencing the user stories](docs/user/using/user-stories.en.md).

There is also a full set of highlights for checking the specification end to end.
The catalog holds three Application Packages imported from the application registry: Hello World 1.0.0/1.1.0, Line Monitor 2.1.0/2.2.0 (from the fictional Kaizen Analytics), and Vision Inspector (from the fictional OptiSense Vision).
For deployment, the demo evaluates [placement constraints](https://docs.margo.org/specification/applications/application-description/#placementconstraints-attributes) and explains each result, and it can deploy with Compose (edge-01), Helm (edge-02, MicroShift), and through a [see-thru gateway](https://docs.margo.org/specification/margo-management-interface/profiles/#see-thru-gateways) (gw-01, standalone only).
You can also try updates and removal, [reserved error codes](https://docs.margo.org/specification/margo-management-interface/deployment-status/#error-attributes), [polling intervals and downtime](https://docs.margo.org/specification/margo-management-interface/api-requirements-and-security/#extended-wfm-client-downtime) (standalone only), and [retries](https://docs.margo.org/specification/margo-management-interface/api-requirements-and-security/#retry-semantics).
For certificates, the demo shows on-device key generation, issuing and renewing identity certificates through a certificate signing request ([enrolled mode](https://docs.margo.org/specification/identity/credential-provisioning/#acquisition-modes)), stopping communication (retire), and [rotating the root CA](https://docs.margo.org/specification/identity/identity-lifecycle/#trust-anchor-rotation-playbook) (four steps).
For [observability](https://docs.margo.org/specification/observability/collecting-workload-observability-data/#exporting-observability-data), you check the metrics of devices that are allowed to export data in a central Prometheus.

Finally, there are tools for seeing with your own eyes that things really work.
The API playground sends real requests over mutual TLS to the Workload Management API so you can see what the headers and problem details mean.
Specification conformance testing checks 45 items over real mutual TLS connections.
The terminal lets you log in to an edge device from your browser and inspect containers, Pods, logs, and HTTP responses.

The presentation steps are in [Demo scenarios](docs/user/using/demo-scenarios.en.md), and the mapping to specification requirements is in [Margo specification requirements and implementation](docs/user/references/spec-compliance.en.md).

## Architecture

This section shows the structure of the two modes in diagrams.

### Structure of standalone mode

The following diagram shows the components and traffic in standalone mode.

```mermaid
flowchart LR
  UI["Application catalog UI<br/>(RHDS, nginx, :8800)"] -->|"REST /wfm/v1"| GW["Margo Gateway (Go)"]
  GW -->|"Import (OCI pull)"| REG["Application Registry<br/>(registry:2, :5050)"]
  subgraph edge["Edge devices (libvirt VMs)"]
    direction TB
    CL["Margo management client<br/>(systemd Quadlet)"] --> WL["Apps<br/>(podman compose / helm)"]
    OC["OTEL collector"]
  end
  CL -->|"Workload Management API<br/>(mutual TLS with identity certificates)<br/>192.168.150.2:443"| GW
  CL -->|"Certificate issuing service<br/>(discovery, bundle, enroll)<br/>:9443"| GW
  CL -->|"Device configuration extension<br/>x-margo-demo-extensions/client-config"| GW
  WL -->|"Image pull"| REG
  OC -.->|"Only when export is allowed"| OBS["Central collector, Prometheus"]
```

The Margo management client inside each device talks to the Gateway through the Workload Management API and the certificate issuing service, and installs apps by itself (podman-compose for Compose, helm for Helm).
Settings that Margo documents cannot carry (such as the polling interval and child devices) are delivered through an endpoint that follows the [specification's extension mechanism](https://docs.margo.org/specification/extensibility/specification-extensions/) (`x-<name>-extensions`).

### Structure of flightctl mode

The following diagram shows flightctl mode, with flightctl running below the Gateway.

```mermaid
flowchart LR
  UI["Application catalog UI<br/>(:8800)"] -->|"REST /wfm/v1"| GW["Margo Gateway<br/>(flightctl adapter)"]
  GW -->|"Converts ApplicationDeployments into<br/>flightctl device configuration"| FS["flightctl server<br/>api, worker, periodic, delta-worker, db, kv"]
  FS -->|"Device and app status"| GW
  subgraph edge["Edge devices (libvirt VMs)"]
    AG["flightctl agent"] --> WL["Apps<br/>(Compose / Helm)"]
    AG --> OC["OTEL collector"]
  end
  AG <-->|":7443"| FS
  WL -->|"Image pull"| REG["Application Registry<br/>(:5050)"]
```

In flightctl mode, the Gateway's flightctl adapter converts Margo ApplicationDeployments into flightctl configuration, and builds the Profile and Deployment Status from flightctl's device status.
The meaning of Margo states, `adoptedManifestVersion`, and error codes is the same as in standalone mode.
The flightctl source code is not modified at all. All the demo supplies is configuration files, container startup parameters, and systemd drop-ins on the devices.

## Technology stack

The following table summarizes the technologies in this demo by category. For the detailed role of each, see [Components](docs/user/references/components.en.md).

| Category | Technology | Location and notes |
|---|---|---|
| UI | Lit 3, `@rhds/elements` 5.0 (Red Hat Design System) and RHDS tokens, Red Hat Display/Mono and Noto Sans JP, xterm.js, esbuild, nginx | `ui/`. The display adapts to the mode |
| Management server (Gateway) | Go 1.24 | `src/internal/gateway`. The Workload Management API, the certificate issuing service (discovery, SPIFFE bundle, signing of certificate signing requests), and import from the application registry. It starts with `SOUTHBOUND=none` (standalone) or `flightctl`; in flightctl mode, the flightctl adapter (`adapter.go`) takes over the management client role for each device |
| Management client | Go, systemd Quadlet, podman-compose, helm | `src/internal/client` (a container on the device, standalone mode only). Profile reporting, State Manifest polling (ETag/304, rollback protection, digest verification), Deployment Status reporting, see-thru gateway |
| Device configuration extension | `GET /api/v1/x-margo-demo-extensions/client-config` (same mutual TLS as the Workload Management API) | Polling interval, period, and downtime; child devices; permission to export data; certificate renewal instructions (standalone) |
| Identity and trust | SPIFFE (identity certificates), mutual TLS | `src/pkg/spiffe` (Margo identity and authorization framework), `src/pkg/factory` (manufacturer CA and factory certificates for zero-touch onboarding) |
| Registry | `registry:2` (TLS) | Application Packages, Compose Archives, Helm charts, container images |
| Existing fleet management (flightctl mode only) | flightctl upstream images `quay.io/flightctl/*-el9:1.5.0-main-120-g21e74d5bb` (= the `references/flightctl` commit). The agent is a COPR build of the same commit | Device enrollment, configuration delivery, and applying Compose/Helm apps. Through the device owner's configuration (`/etc/flightctl/conf.d/50-margo-system-info.yaml`, `/usr/lib/flightctl/custom-info.d/margo*`), the agent also reports the information the Profile needs |
| Observability | OpenTelemetry Collector (one per device plus a central one), Prometheus | Data is forwarded only when the user enables export |
| Edge devices | libvirt/KVM VMs (cloud-init), Fedora 44, CentOS Stream 9 + MicroShift | edge-01: Fedora 44 / edge-02: CentOS Stream 9 + MicroShift / gw-01: Fedora 44 (see-thru gateway) / edge-03: Fedora 44 (zero-touch onboarding; only when created with `70-ztp-device.sh`) |
| Device simulator | Go | `src/cmd/margo-device-sim` (same image as the Gateway, standalone only). Simulated devices that onboard zero-touch and speak the Workload Management API (installation is simulated) |

## Operations reference

This section is reference information to look up after setup.

### Common commands

The following table lists commands you will often use after setup.

| What you want to do | Command |
|---|---|
| Uninstall the installed mode (the Margo layer and VMs remain, so you can run `up.sh` for the other mode right away) | `deploy/uninstall.sh` |
| Also remove the Margo layer containers | `deploy/uninstall.sh --all` |
| Remove the VMs, all state (certificate infrastructure, DB, registry contents), and the networks | `deploy/uninstall.sh --purge` |
| Just stop the containers | `deploy/down.sh [--vms\|--purge]` |
| Rebuild and restart one component (`sim` is restart only) | `deploy/30-margo.sh --only gateway\|ui\|client\|sim` |
| standalone: restart with a new client image | `deploy/60-standalone-devices.sh --update` |
| Create only a specific VM | `deploy/50-edge-vms.sh edge-02` |
| standalone: create the zero-touch onboarding VM edge-03 | `deploy/70-ztp-device.sh [--claim --site Tokyo --line test-line]` |
| Call the flightctl API directly (flightctl mode, for debugging) | `tools/fctl-api.sh GET /api/v1/devices` |

To switch modes, first run `deploy/uninstall.sh`, then run `MARGO_MODE=flightctl deploy/up.sh`, and finally approve the enrollment requests on the "Devices" page of the UI.
The installed mode is recorded in `.state/mode`, and `up.sh` for the other mode is refused until you uninstall.
For details, see [Switching modes and uninstalling](docs/user/installing/switching-modes-and-uninstalling.en.md).

### URLs and endpoints

The following table lists the main URLs and endpoints that the demo exposes.

| URL / endpoint | Purpose |
|---|---|
| `http://<host>:8800` | Application catalog UI |
| `https://192.168.150.2:443` | Margo Workload Management API (mutual TLS required; an address dedicated to the management server) |
| `https://192.168.150.1:9443/.well-known/margo` | Discovery document of the certificate issuing service (also `/.well-known/spiffe/bundle.json`) |
| `https://192.168.150.1:5050` | Application Registry (OCI) |
| `https://192.168.150.1:3443` / `:7443` | flightctl API / agent endpoint (flightctl mode only) |
| `http://127.0.0.1:8480/wfm/v1` | The Gateway's north-bound REST API (used by the UI through nginx) |

You can log in to the VMs with `ssh -i .state/vms/id_ed25519 margo@192.168.150.{11,12,21}` (edge-03 is `.13`).

> **Note**: On this host, another demo's Kubernetes **DNATs 443/TCP on every host address**.
> Because Margo requires port 443 for the Workload Management API, the Gateway is given a dedicated address, `192.168.150.2`, on the edge bridge, so it does not need the host's port 443.

### Directories

The repository is organized as follows.

```text
deploy/        Startup scripts (10-networks, 20-flightctl, 30-margo, 40-publish-samples, 50-edge-vms,
               60-standalone-devices, 70-ztp-device, up/down/uninstall)
src/           Go. pkg/margo (spec data model, validation, placement evaluation), pkg/spiffe (identity and authorization framework), pkg/oci (registry),
               pkg/factory (manufacturer CA and factory certificates for zero-touch onboarding), internal/gateway, internal/client,
               cmd/* (margo-gateway, margo-wfm-client, margo-device-sim, margo-demo-app, margo-pkg)
ui/            Application catalog UI
platform/      Device owner platform components (Helm chart for the in-cluster OTEL collector on MicroShift)
images/        Containerfiles (gateway, client, ui, demo-app)
packages/      Sample Application Packages (margo.yaml + resources, Compose Archive, Helm chart)
tools/         Helper tools
references/    Margo specifications (core, plus the Compose and Helm deployment technology specifications) and flightctl sources (reference only; fetched with tools/fetch-references.sh, not tracked by git)
.state/        Generated files (certificate infrastructure, config, DB, registry, VM keys; not tracked by git)
```

## Documentation

All documents are in [docs/](docs/README.en.md). The structure follows the flightctl docs and is split into user and developer documentation.

If you are new, start with the [Introduction](docs/user/introduction.en.md) to learn the basics of Margo and get the big picture of this demo.
To run the demo, read [Installation](docs/user/README.en.md#installation); to operate it, read [Usage](docs/user/README.en.md#usage).
To build your own app, start with [Building Application Packages](docs/user/building/building-application-packages.en.md); to look up APIs, commands, settings, and error codes, start with [Reference](docs/user/README.en.md#reference).
Source layout, builds, and internal design are covered in the [developer documentation](docs/developer/README.en.md).
