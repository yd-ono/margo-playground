[日本語](README.md) | **English**

# User documentation

This document is a signpost for people who run and use Margo Playground.
It introduces, by goal, which document covers what: from setup and UI operation to building apps and reference material.

If you are new, read the [Introduction](introduction.en.md) first.
It explains why Margo came about, which roles and flows deliver apps to devices, and what you can do with this demo.

## Reading order

The following diagram shows the reading order we recommend for newcomers.

```mermaid
flowchart LR
  A["Introduction"] --> B["Preparing for installation"]
  B --> C{"Mode"}
  C -->|"Default"| D["Set up in standalone mode"]
  C -->|"flightctl"| E["Set up in flightctl mode"]
  D --> F["UI overview"]
  E --> F
  F --> G["Deployment, fleets,<br/>user stories"]
```

Once setup is done, get familiar with the screens through the UI overview, and then feel free to read about whichever features interest you.

## Installation

The documents in this section explain how to set up the demo environment and how to clean it up.

First, use [Preparing for installation](installing/preparing-installation.en.md) to check the host requirements, networks, ports, and the caveats for a shared host.
Then choose a mode and set it up.

The default is [Setting up standalone mode](installing/installing-standalone.en.md). It builds the reference setup that fully reproduces the Margo specification.
The other, [Setting up flightctl mode](installing/installing-flightctl-mode.en.md), builds a setup that makes existing software (flightctl) conform to the Margo specification.
In that mode, Margo Gateway is the upper layer, and only the flightctl agent runs on the devices.

In standalone mode, [Preparing devices](installing/provisioning-devices.en.md) explains how to install the Margo client on devices with the install script.
There are four ways to do it:
[Register from the UI](installing/provisioning-devices.en.md#registering-from-the-ui), [Install on all demo VMs at once](installing/provisioning-devices.en.md#installing-on-all-demo-vms-at-once), [Install on your own machine](installing/provisioning-devices.en.md#installing-on-your-own-machine), and [Add with zero-touch onboarding](installing/provisioning-devices.en.md#adding-with-zero-touch-onboarding).

To switch modes, remove the demo partially or completely, or pause it, see [Switching modes and uninstalling](installing/switching-modes-and-uninstalling.en.md).
The settings for the central collector and Prometheus, and for the collectors on the devices, are in [Configuring the monitoring stack](installing/configuring-observability.en.md).
Both of these apply to either mode.

## Usage

The documents in this section explain day-to-day operations with the UI and the APIs.

Start with the [UI overview](using/ui-overview.en.md) to learn the screen layout, languages, the tour, and how to reset the demo.

The basic operations on apps and devices are covered in the following three documents.
[Managing the application catalog](using/managing-catalog.en.md) explains registering from the registry, publishing, and reviewing the catalog.
[Managing devices](using/managing-devices.en.md) explains registration, labels, Profiles, polling intervals and downtime, child devices, and stopping and resuming the relationship.
[Deploying applications](using/deploying-applications.en.md) explains placement evaluation, parameters, updates, upgrades, and removal.

When you handle many devices, two documents help.
[Adding devices with zero-touch onboarding](using/zero-touch-onboarding.en.md) registers devices just by powering them on, using the factory certificate the manufacturer installed at the factory (standalone mode).
[Managing fleets](using/managing-fleets.en.md) covers labels, bulk distribution with policies, staged updates, per-site update windows, deployment patterns, and the device simulator.

Other documents show certificates and operations at work.
[Managing identity and trust](using/managing-identity.en.md) explains how certificates are obtained, identity certificate renewal, manually signing certificate signing requests, and rotating the root CA.
[Monitoring](using/observability.en.md) explains permitting data export and checking metrics.

There are three tools for seeing with your own eyes that the demo behaves as the specification says.
[Inspecting devices with the terminal](using/terminal.en.md) lets you log in to a device from your browser and watch the apps at work.
The [API playground](using/api-playground.en.md) sends real requests over mutual TLS to the Workload Management API.
[Specification conformance testing](using/conformance-testing.en.md) checks 45 items automatically.

Some documents are for showing the demo to others or experiencing it end to end.
[Experiencing the user stories](using/user-stories.en.md) maps each scene of the [margo.org user story](https://margo.org/about/#interoperability) to operations in this demo.
[Demo scenarios](using/demo-scenarios.en.md) gives detailed steps for explanations and presentations.

If something does not work, check common problems and fixes in [Troubleshooting](using/troubleshooting.en.md).

## Building apps

To package your own app in the Margo format, read [Building Application Packages](building/building-application-packages.en.md).
It explains how to write `margo.yaml`, Compose Archives, and Helm charts, and the steps for publishing and registering them.

## Reference

The documents in this section are reference material to consult when you look up values or APIs.

The APIs are split in two.
The north API used by the UI is in [The Gateway management API (/wfm/v1)](references/north-api.en.md), and the API between devices and the management server is in [The Workload Management API and the certificate issuing service](references/wm-api.en.md).

For setup and configuration, [Components](references/components.en.md) lists the components and their roles, [Commands](references/cli-commands.en.md) covers the setup scripts and helper tools, and [Configuration](references/configuration.en.md) summarizes environment variables and configuration files.

Other material helps you interpret what you see while the demo runs.
[Deployment states and error codes](references/deployment-statuses.en.md) explains Deployment Status states and errors, [Events (interface monitor)](references/events.en.md) explains the events shown in the interface monitor, and [Metrics](references/metrics.en.md) explains the metrics that are collected.
[Conformance check items](references/conformance-checks.en.md) describes what each of the 45 items checks.

On certificates and security, [Certificate architecture](references/certificate-architecture.en.md) explains how the CAs and certificates relate, and [Security notes](references/security-guidelines.en.md) explains what to watch out for in the demo environment.
Finally, [Margo specification requirements and implementation](references/spec-compliance.en.md) lets you check the implementation status of each requirement in the specification.
