[日本語](README.md) | **English**

# Margo Playground documentation

Margo Playground is a demo environment for managing edge applications according to the Margo specification.
You learn how the specification flows by walking through everything from publishing an app to installing it on a device.

This document is the entry point to all the other documents.
Get a sense of how the two modes differ, then move on to the documents that match your goal.

## Where the two modes stand

The demo has two modes with different purposes.

standalone mode (the default) is the reference setup that fully reproduces the Margo specification.
The management server (Workload Fleet Manager) and the Margo management client on each device are connected only through Margo's Workload Management API, the certificate issuing service (Margo Identity Service), and the application registry. The client installs apps by itself.
This mode suits you when you want to learn or verify the specification itself.

flightctl mode is a setup that makes existing software (flightctl) conform to the Margo specification.
Margo Gateway sits on top, and below it run the flightctl server and the flightctl agents.
There is no Margo management client on the devices; the Gateway's flightctl adapter plays that role instead.
This mode suits you when you want to show how to put Margo on top of an existing management platform.

The following diagram shows how the two modes branch off below the same Gateway.

```mermaid
flowchart TB
  UI["Application catalog UI"] --> GW["Margo Gateway"]
  GW -->|"standalone<br/>Workload Management API (mutual TLS)"| CL["Margo management client<br/>on the device"]
  GW -->|"flightctl<br/>flightctl adapter"| FS["flightctl server"]
  FS --> AG["flightctl agent<br/>on the device"]
```

The UI and the Gateway are shared; only what lies beyond them changes.

For details, see the [Introduction](user/introduction.en.md#the-two-modes). For the background of the design, see [design proposal 001](developer/enhancements/mep-001-standalone-mode.en.md) and [design proposal 002](developer/enhancements/mep-002-flightctl-adapter.en.md).

## Reading by goal

Which document to read first depends on what you want to do.
The following diagram shows the entry point for each goal.

```mermaid
flowchart LR
  S(["Introduction<br/>Margo basics and the big picture"]) --> Q{"What do you want to do?"}
  Q -->|"Run it"| I["Installation<br/>Prepare → Set up → Devices"]
  Q -->|"Operate it"| U["Usage<br/>UI, deployment, fleets"]
  Q -->|"Build an app"| B["Building apps<br/>Application Package"]
  Q -->|"Look up values or APIs"| R["Reference"]
  Q -->|"Modify it"| D["For developers<br/>Architecture, design proposals"]
  I --> U
```

Whatever your goal, reading the "Introduction" first makes the terms in the other documents much easier to follow.

## For users (docs/user)

The user documents cover setting up and operating the demo, building apps, and reference material. The entry point is [user/README.en.md](user/README.en.md).

Start with the [Introduction](user/introduction.en.md). It explains the basic concepts of Margo and the big picture of this demo.
The steps for running the demo are collected under [Installation](user/README.en.md#installation): preparing the host, setting up each of the two modes (standalone / flightctl), and switching and removing them.

Day-to-day operations are under [Usage](user/README.en.md#usage).
They cover the UI, the catalog, devices, zero-touch onboarding, fleets, deployment, certificates, monitoring, and the terminal.
In particular, [Experiencing the user stories](user/using/user-stories.en.md) maps each scene of the [margo.org user story](https://margo.org/about/#interoperability) to operations in this demo.

When you build your own app, check [Building apps](user/building/building-application-packages.en.md) for how to create an Application Package, a Compose Archive, and a Helm chart.
APIs, commands, settings, states and error codes, and the mapping to the specification are in the [Reference](user/README.en.md#reference).

## For developers (docs/developer)

The developer documents cover the source layout, builds, tests, and internal design. The entry point is [developer/README.en.md](developer/README.en.md).

To understand the overall design, first read [Overall architecture](developer/architecture/architecture.en.md) and [Deployment modes](developer/architecture/deployment-modes.en.md).
The design of each component is described in [Gateway](developer/architecture/gateway.en.md), [Management client](developer/architecture/wfm-client.en.md), [Identity and trust](developer/architecture/identity-and-trust.en.md), [Remote terminal](developer/architecture/remote-terminal.en.md), [UI](developer/architecture/ui.en.md), and [Zero-touch onboarding and fleet management](developer/architecture/zero-touch-and-fleet.en.md).

Major design decisions are recorded as design proposals (Margo Playground Enhancement Proposals).

- [Design proposal 001: Make standalone mode the default](developer/enhancements/mep-001-standalone-mode.en.md)
- [Design proposal 002: Implement flightctl mode as a flightctl adapter](developer/enhancements/mep-002-flightctl-adapter.en.md)
- [Design proposal 003: Make the user stories experienceable (zero-touch onboarding and fleet management)](developer/enhancements/mep-003-user-stories-ztp-fleet.en.md)

