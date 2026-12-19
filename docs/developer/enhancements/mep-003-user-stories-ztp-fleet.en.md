[日本語](mep-003-user-stories-ztp-fleet.md) | **English**

# Design proposal 003: make the user stories experienceable (zero-touch onboarding and fleet management)

<!-- Design proposal (Margo Playground Enhancement Proposal). The format follows the Enhancement Proposals in references/flightctl/docs/developer/enhancements/ -->

- Status: implemented (2026-12-11)
- Created: 2026-12-11
- Related documents: [zero-touch-and-fleet.md](../architecture/zero-touch-and-fleet.en.md), [Experiencing the user stories](../../user/using/user-stories.en.md), [Adding devices with zero-touch onboarding](../../user/using/zero-touch-onboarding.en.md), [Managing fleets](../../user/using/managing-fleets.en.md)

## Summary

This design proposal (Margo Playground Enhancement Proposal) records the decision to make every scene in the [margo.org user stories](https://margo.org/about/#interoperability) experienceable in this demo. To do that, it adds three mechanisms.

The first is zero-touch onboarding. With nothing but the factory certificate (Initial Device Identifier) the manufacturer installed at the factory and an image shared by every unit, a device registers itself as soon as it is powered on. This is a standalone-mode-specific extension.

The second is fleet management. Policies distribute apps to devices selected by label, update them in stages, and let you view state per site and set update windows. Policies can also be exported and imported as deployment patterns. This is built as a feature of the management server (Workload Fleet Manager).

The third is the device simulator. It adds hundreds of simulated devices that use the real certificate issuing service (Margo Identity Service) and Workload Management API. It is a demo tool used in standalone mode.

Along with these, the sample apps are now presented as products of two fictional vendors: Line Monitor from Kaizen Analytics and Vision Inspector from OptiSense Vision. Line Monitor 2.2.0 is published as the subject for staged updates.

## Motivation

The user asked: "Support zero-touch provisioning for devices, reread the Margo specification, and make every user story experienceable."

### What was investigated

First, we looked for where the user stories are written. The specification repository (`references/specification`) contains no user stories. The [margo.org About page](https://margo.org/about/#interoperability), linked from `system-design/index.md`, has "edge interoperability user stories" for each persona.

The table below summarizes them. The numbers ① to ⑥ used in the following sections refer to the plant operator's scenes.

| Persona | Gist of the user story |
|---|---|
| Plant operator | ① Find two apps from two companies, ② verify them in a proof of concept on a test line, ③ roll out 500 instances to plants around the world, ④ keep the tools for distribution, updates, and maintenance in check, ⑤ see fleet health in a single pane, ⑥ automate work on apps and devices. In addition, be able to decide when updates are received, per site or per system |
| App developer | Build, describe, and package an app once, and deliver it to many plants regardless of fleet management software or device |
| Device manufacturer | Build a device once and run a variety of apps on it with any fleet management software |
| Fleet management software vendor | Manage fleets of apps and devices at scale, regardless of app developer or device manufacturer |
| System integrator | Deliver integration services with reusable deployment patterns and leave operations to the customer's fleet management software |
| Machine builder | Add value to machines by combining apps and devices, and deliver to many plants with a single effort |

For zero-touch, we also checked the specification's position. The [Identity Layers](https://docs.margo.org/specification/identity/credential-provisioning/#identity-layers-informative) section of the Margo identity and authorization framework (Margo Identity and Authorization Framework) sets the baseline for the bootstrap layer as "delivered by the operator through a distribution channel, or built in when the device or image is made". Methods that onboard from a manufacturer-installed certificate (FDO, BRSKI, and so on) are described as "not yet specified". In other words, any zero-touch onboarding we build has to be a custom extension.

### What was missing

What the demo could not yet offer was ③ rollout to hundreds of devices, ⑤ a per-site overview, ⑥ automation, and per-site update timing. In terms of personas, there were also no scenes for the system integrator and the machine builder.

Adding devices was also tedious, because every device needed its own script and enrollment token.

### Goals

The goals of this design proposal are:

- Every scene in the user stories has a screen or procedure you can experience, reachable from the specification tour in the UI
- Parts the specification does not define are kept separate as custom extensions or management server features, so users can tell them apart
- The Margo interfaces as seen from the device (management client) — identity certificates, the Workload Management API, and the State Manifest — are not changed
- Large device counts can be tried without adding VMs, using real certificate issuing service and Workload Management API traffic

### Non-goals

The following are not covered:

- Implementing standard methods such as FDO or BRSKI
- Hardware protection of factory certificate keys, and revocation checks
- Zero-touch onboarding in flightctl mode (flightctl mode uses flightctl's enrollment requests and auto-approval)
- Running containers on simulated devices

## Proposal

### Zero-touch onboarding

The certificate signing request (Certificate Signing Request) round trip of the specification's enrolled method (`POST /enroll/v1/svid`, [Issuance by certificate signing request](https://docs.margo.org/specification/identity/credential-provisioning/#issuance-by-csr)) is used as-is. Only the first authentication is replaced. The diagram below puts the existing enrolled method and zero-touch onboarding side by side.

```mermaid
flowchart LR
    subgraph before["Until now (enrolled)"]
        b1["Per-device script<br/>+ single-use enrollment token"] --> b2["POST /enroll/v1/svid<br/>Bearer token"] --> b3["Identity certificate"]
    end
    subgraph after["Zero-touch onboarding"]
        a1["Image shared by every unit<br/>+ manufacturer's factory certificate"] --> a2["POST /enroll/v1/svid<br/>factory certificate presented over TLS"] --> a3["Identity certificate<br/>(name learned from the SPIFFE ID)"]
    end
```

In both flows, the middle box is the same endpoint. The only differences are what the device holds in the left box and what it presents in the middle.

The operator registers "trusted manufacturers" and "claims (serial number, name, role, labels)". A device without a claim is rejected with `403` and shown in the UI as unclaimed. Automatic acceptance per manufacturer is also available.

The device image is shared by every unit (`GET /wfm/v1/ztp/image`). The image's `clientId` is empty. The device learns its own name from the SPIFFE ID in its identity certificate (SPIFFE Verifiable Identity Document) and its role from the `client-config` extension.

The manufacturer role is played by `margo-gateway factory init` / `idevid` (`src/pkg/factory`) and `deploy/70-ztp-device.sh` (VM `edge-03`).

### Fleet management

A `FleetPolicy` is a declaration: "on every device matching the selector, run this app at this version with these values". The reconciliation loop creates, updates, and deletes ordinary ApplicationDeployments (the deployment instruction for one app) for each device. The diagram below shows one policy being expanded into ApplicationDeployments.

```mermaid
flowchart LR
    pol["FleetPolicy<br/>selector, app, version, values, batchSize"] --> loop["Reconciliation loop (fleetLoop)"]
    loop --> d1["ApplicationDeployment<br/>(device-a, with PolicyID)"]
    loop --> d2["ApplicationDeployment<br/>(device-b, with PolicyID)"]
    loop --> d3["…"]
    d1 & d2 & d3 --> sm["Each device's State Manifest<br/>(per the specification)"]
```

The State Manifest at the right end (the list of a device's ApplicationDeployments) has exactly the form the specification defines. The idea of a policy exists only inside the management server and never reaches devices.

Several features are built on top of these policies.

For staged rollout, `batchSize` splits devices into groups. The next group starts only after the previous one reaches `installed`, and the rollout pauses automatically on failure.

State per site is available from `GET /wfm/v1/fleet`. Per-site update windows are set with `PUT /wfm/v1/fleet/settings`, which applies the Extended Workload Fleet Manager Client Downtime settings ([specification](https://docs.margo.org/specification/margo-management-interface/api-requirements-and-security/#extended-wfm-client-downtime)) in bulk. Labels are edited with `PUT /wfm/v1/clients/{id}/labels`.

For system integrators, deployment patterns are provided. A policy can be exported as `x-margo-demo-deployment-pattern` and imported in another environment. Imported policies are created in the paused state.

### Device simulator

`cmd/margo-device-sim` is included in the same image as the Gateway and runs as the `margo-device-sim` container in standalone mode.

Each simulated device onboards with zero-touch onboarding using its own factory certificate. It then uses mutual TLS with its identity certificate to really exchange device capabilities (Profile), State Manifests, and deployment status (Deployment Status). Only installation is simulated.

To add simulated devices, call the Gateway's `POST /wfm/v1/simulator/devices`. That single call trusts the simulated manufacturer, creates claims for the serial numbers (with labels), and powers the devices on.

### UI

Two new screens are added to the UI: "Fleet" (`#/fleet`) and "Zero-touch onboarding" (`#/onboarding`), both in `ui/src/pages/fleet.js`.

The device screens gain label editing, a "zero-touch" tag, and a summary of simulated devices. At the start of the specification tour, "User story: the plant operator" (6 items) and "User story: the other personas" (5 items) are added, bringing the total to 40 items.

## Design details

For details, see [zero-touch-and-fleet.md](../architecture/zero-touch-and-fleet.en.md). This section records only the key points.

`EnrollCSR` treats a request as zero-touch onboarding only when a certificate without a URI SAN is presented without a token. The decisions for renewal with an identity certificate and first-time enrollment with an enrollment token are unchanged. Verifying the factory certificate checks the path to a trusted manufacturer's CA, `clientAuth`, and `serialNumber` in the subject. The manufacturer ID is the fingerprint of the CA certificate.

Policies are expanded through the same `CreateDeployment`, `UpdateDeployment`, and `DeleteDeployment` as manual deployments. So rebuilding the State Manifest and syncing in flightctl mode are unchanged.

When resetting the demo, policies are deleted before deployments.

## Implementation history

Implemented on 2026-12-11, with the following verified:

- In zero-touch onboarding of simulated devices, 10 devices (Osaka) and 6 devices (Nagoya) onboarded.
- In policy-driven rollout, a policy for `site=Osaka` installed Line Monitor on 10 devices in groups of 4.
- In a staged update, Hello World went from 1.0.0 → 1.1.0 on 6 devices in groups of 2.
- In zero-touch onboarding of a physical device, VM `edge-03` booted with the shared image and appeared as unclaimed. When it was accepted on the management server (`site=Tokyo`, `line=test-line`), it onboarded itself (`clientId` in `client.yaml` was empty). An app then installed by a policy for `line=test-line` responded over HTTP.
- All 43 specification conformance tests passed.

## Drawbacks

This design has four drawbacks.

First, zero-touch onboarding is a custom extension. It has no interoperability with other management servers or devices. Once Margo decides on a method, it will need to be replaced.

Next, automatic acceptance carries risk. It accepts any device that holds the manufacturer's factory certificate, no matter who owns it.

In addition, simulated devices read only the request to renew their certificate from the `client-config` extension. So the effect of per-site update windows can only be verified on physical devices.

Finally, flightctl mode has not been verified. Fleet policies are built to work in flightctl mode too, but only standalone mode was verified.

## Alternatives

Three other options were considered.

The first was to implement FDO or BRSKI. A standard method is preferable for interoperability. But Margo has not yet decided which method to adopt, and the implementation would be large relative to the scale of the demo. So this option was set aside. The current implementation replaces only the first authentication while leaving the enrolled method's certificate signing request round trip unchanged. That makes it easy to replace with a future method.

The second was to distribute policies to devices and let each device decide for itself. This would require a new mechanism outside Margo's State Manifest. Expanding policies into deployments inside the management server leaves the specification unchanged from the device's point of view. So this option was not adopted.

The third was to build the simulator with VMs. But the host does not have enough resources to run hundreds of VMs. So we built lightweight simulated devices that carry out real Workload Management API and certificate issuing service traffic. This gives you the experience of scale while keeping the communication true to the specification.
