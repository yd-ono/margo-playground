[日本語](zero-touch-and-fleet.md) | **English**

# Zero-touch onboarding and fleet management

This document explains the internal design of three mechanisms added so you can experience the [margo.org user stories](https://margo.org/about/#interoperability): zero-touch onboarding (`ztp.go`), fleet management (`fleet.go`), and the device simulator (`simulator.go`, `cmd/margo-device-sim`). It is written for developers who read or modify this code.

For how to use them, see [Adding devices with zero-touch onboarding](../../user/using/zero-touch-onboarding.en.md) and [Managing fleets](../../user/using/managing-fleets.en.md). For the design history, see [design proposal 003](../enhancements/mep-003-user-stories-ztp-fleet.en.md).

## Where they fit

All three mechanisms share one promise: none of them changes the behavior of Margo's Workload Management API or the certificate issuing service (Margo Identity Service). All a device ever sees are the same identity certificate (SPIFFE Verifiable Identity Document, the device's credential), State Manifest (the list of a device's ApplicationDeployments), and ApplicationDeployment (the deployment instruction for one app) as before.

Each one stands in a slightly different place. Zero-touch onboarding is a custom extension added to the bootstrap layer ([Identity Layers](https://docs.margo.org/specification/identity/credential-provisioning/#identity-layers-informative)) of the Margo identity and authorization framework (Margo Identity and Authorization Framework), and it runs only in standalone mode. Its implementation is spread across `src/internal/gateway/ztp.go`, `EnrollCSR` in `identity.go`, `src/pkg/factory`, and `src/internal/client`.

Fleet management (`src/internal/gateway/fleet.go`) is a feature of the management server (Workload Fleet Manager) built on top of the specification's interfaces. Policies work in both modes, while site settings are available only in standalone mode. The device simulator (`src/cmd/margo-device-sim`, `src/internal/gateway/simulator.go`) provides simulated devices that use the real certificate issuing service and Workload Management API; it is positioned as a demo tool. It, too, runs only in standalone mode.

The diagram below shows where each of the three mechanisms connects to the specification's interfaces.

```mermaid
flowchart LR
    subgraph ext["Outside the specification (added by this demo)"]
        ztp["Zero-touch onboarding<br/>first authentication with a factory certificate"]
        fleet["Fleet management<br/>policy → deployment"]
        sim["Device simulator"]
    end
    subgraph spec["Margo specification interfaces (unchanged)"]
        enroll["Certificate issuing service<br/>/enroll/v1/svid"]
        dep["ApplicationDeployment<br/>State Manifest"]
        wm["Workload Management API"]
    end
    ztp --> enroll
    fleet --> dep
    sim --> enroll
    sim --> wm
    dep --> wm
```

Every arrow points into the specification's interfaces on the right. The added mechanisms only use the existing entry points from outside the specification; the entry points themselves are untouched.

## Zero-touch onboarding

Configuring devices from the factory one by one stops being practical as the count grows. Zero-touch onboarding removes that effort.

All a device has is the factory certificate (Initial Device Identifier, a device-specific certificate the manufacturer installs at the factory) and an image shared by every unit. Even so, when it powers on, it registers itself with the management server. The certificate signing request (Certificate Signing Request) round trip of the specification's enrolled method ([Issuance by certificate signing request](https://docs.margo.org/specification/identity/credential-provisioning/#issuance-by-csr)) is unchanged. Only the first authentication is different: instead of an enrollment token, the device presents its factory certificate.

### Onboarding flow

The diagram below shows the flow from the moment the manufacturer writes the factory certificate until the device connects to the Workload Management API.

```mermaid
sequenceDiagram
    autonumber
    participant MF as Manufacturer (70-ztp-device.sh / factory)
    participant OP as Operator (UI)
    participant GW as Management server (certificate issuing service, ztp.go)
    participant DV as Device management client

    MF->>DV: Write the factory certificate (with serial number) and the shared image
    OP->>GW: POST /wfm/v1/ztp/manufacturers (trust the manufacturer CA)
    DV->>GW: POST /enroll/v1/svid (present factory certificate, no token)
    GW-->>DV: 403 device-not-claimed (no claim)
    GW->>GW: Record as unclaimed (attempt)
    Note over DV: Retries every 10 seconds while clientId is empty
    OP->>GW: POST /wfm/v1/ztp/claims (serial number, name, role, labels)
    DV->>GW: POST /enroll/v1/svid (present factory certificate)
    GW->>GW: Create the ClientRecord and rebuild the State Manifest
    GW-->>DV: 201 identity certificate (how=zero-touch)
    DV->>DV: Derive clientId and workloadTargetId from the SPIFFE ID (adoptIdentity)
    DV->>GW: Workload Management API (mutual TLS with identity certificate), learns its role from client-config
```

The important point in the diagram is that the device starts onboarding without knowing its own name or role. It learns its name later from the SPIFFE ID in its identity certificate, and its role from the management server's `client-config`. That is why the same image can be written to every unit.

It is also fine for a device to arrive before the operator has created a claim. The first attempt is rejected with 403, but it is recorded as "unclaimed". Once the operator creates a claim, the device's next retry succeeds.

### State

To support this flow, three tables are added to `State` (`store.go`). All of them are saved in `state.json`. The table below gives each one's key and contents.

| Field | Type | Key | Contents |
|---|---|---|---|
| `manufacturers` | `Manufacturer` | First 16 hex digits of the CA certificate's SHA-256 fingerprint (`fingerprint16`) | Trusted manufacturer CA (PEM), `autoClaim`, `clientPrefix`, `defaultLabels` |
| `claims` | `DeviceClaim` | `<manufacturer ID>\|<serial number>` (`claimKey`) | Claims. Name, role, labels, `source` (`operator` / `auto`), `status` (`claimed` / `onboarded`) |
| `attempts` | `OnboardAttempt` | Same as above | Attempts by devices without a claim (first and last time, count, source address) |

For an onboarded client, `ClientRecord.ZTP` (`ZTPIdentity`) keeps the manufacturer, serial number, and onboarding time.

The record for one device (a manufacturer ID and serial number pair) moves through states like this:

```mermaid
stateDiagram-v2
    state "Unclaimed" as unclaimed
    state "Claimed" as claimed
    state "Onboarded" as onboarded
    [*] --> unclaimed: Request without a claim (403)
    [*] --> claimed: Operator creates a claim
    unclaimed --> claimed: Accepted
    claimed --> onboarded: Onboards with factory certificate
    onboarded --> onboarded: Onboards again
    claimed --> [*]: Claim deleted
    unclaimed --> [*]: Claim deleted
    onboarded --> [*]: Demo reset
```

The arrows in detail:

- Request without a claim: a request with a factory certificate but no claim gets 403 and is recorded as an attempt.
- Operator creates a claim: the claim is `claimed`, with `source` set to `operator`.
- Accepted: the operator accepts it, or it is accepted automatically for an `autoClaim` manufacturer (`source=auto`).
- Onboards with factory certificate: the claim becomes `onboarded` and the attempt is deleted.
- Onboards again: a device that lost its identity certificate gets one reissued to the same client.
- Claim deleted: for an unclaimed device, the attempt is deleted too.
- Demo reset: deletes the client, the claim, and the attempts.

There are two entry points: the operator creates a claim first, or the device arrives first and becomes unclaimed. For an autoClaim manufacturer, a claim is created on the spot at the first attempt even without one beforehand. So the device goes straight to onboarding without passing through the unclaimed state.

### Decisions in the certificate issuing service

Zero-touch onboarding requests arrive at the same `POST /enroll/v1/svid` as first-time enrollment and identity certificate renewal. `EnrollCSR` (`identity.go`) tells them apart by how the request authenticated (for the full decision diagram, see [identity-and-trust.md](identity-and-trust.en.md#the-enrollment-flow-enrolled)).

The decisions are made in this order:

1. If there is a TLS client certificate with no URI SAN and no enrollment token, it is zero-touch onboarding (`ztpOnboardLocked`).
2. If the certificate has a URI SAN, it is a renewal with an identity certificate (`renewal`).
3. If there is an enrollment token, it is a normal first-time enrolled request.
4. If none of these apply, it returns `401`.

The certificate issuing service's TLS is configured to accept a client certificate optionally (`RequestClientCert`). In other words, certificates are not verified at the TLS stage. That is why the factory certificate is verified not by TLS but by `verifyIDevIDLocked`.

Once the request is identified as zero-touch onboarding, the flow looks like this:

```mermaid
flowchart TD
    A["POST /enroll/v1/svid<br/>factory certificate + certificate signing request, no token"] --> B{"Chains to a trusted<br/>manufacturer CA with clientAuth?"}
    B -- "No" --> X1["401 not-authenticated"]
    B -- "Yes" --> C{"Has serialNumber?"}
    C -- "No" --> X1
    C -- "Yes" --> D{"standalone?"}
    D -- "No" --> X2["409 not-supported"]
    D -- "Yes" --> E{"Is there a claim?"}
    E -- "No" --> F{"autoClaim?"}
    F -- "Yes" --> G["Create a claim<br/>source=auto"]
    F -- "No" --> X3["Record the attempt and return<br/>403 device-not-claimed"]
    E -- "Yes" --> H
    G --> H{"Is the name already<br/>used by another device?"}
    H -- "In use" --> X4["409 client-id-conflict"]
    H -- "Free" --> I["Create or update ClientRecord<br/>SPIFFE ID, enrolled, labels, zero-touch onboarding record"]
    I --> J["Rebuild the State Manifest<br/>issue identity certificate (how=zero-touch)"]
```

When a claim is found, `ztpOnboardLocked` creates the client. Its SPIFFE ID is `spiffe://<TD>/margo/wfm/<WFM_ID>/client/<name>`. The status is set to `status=active`, the role to the claim's role, and the acquisition mode to `enrolled`.

For labels, `margo.org/client-id`, `margo.org/role`, and `margo.org/onboarding=zero-touch` are added to the claim's labels. The claim's labels are treated as initial values (`registrationLabels`): when the record already has user labels (for example after the device registers again following a mode switch), those are kept and the claim's labels are not used. Auto-approval in flightctl mode works the same way. When the client is newly created, its settings get the role's defaults (`defaultSettings`).

When the same device comes back with its factory certificate (for example, after losing its identity certificate), the identity certificate is reissued to the same client. A name conflict is reported only when the existing client has a SPIFFE ID and its `ZTP` manufacturer and serial number differ.

### Client side

The device's management client (`src/internal/client`) has also been changed. It needs to support a flow in which it starts without a name and learns its name only after onboarding.

First, the configuration. `Config.IDevIDCert` / `IDevIDKey` correspond to `idevidCert` and `idevidKey` in `client.yaml`.

When connecting to the certificate issuing service (`initialTrustClient`), the client presents its factory certificate as the client certificate if it has no valid identity certificate. On the first run, if there is no enrollment token but there is a factory certificate, `enroll` (`identity.go`) sends the certificate signing request without a token.

Once onboarding succeeds, `adoptIdentity` decides the name. If `clientId` is empty, it derives `clientId` and `workloadTargetId` from the SPIFFE ID in the identity certificate. This runs when the configuration is loaded and right after enrollment. Meanwhile, `Run` retries enrollment every 10 seconds while `clientId` is empty (that is, before onboarding) and does not move on to the Workload Management API.

The role is learned in `applyExt`. Because the `role` in the `client-config` extension overrides the role, a zero-touch onboarded device learns its role from the management server.

Finally, when the client is removed from the management server (403 `not in the accepted-client policy`), `decommission` returns it to its pre-onboarding state ([wfm-client.md](wfm-client.en.md#handling-failures)).

### Shared image

To write the same image to every unit, anything that differs per device has to be kept out of the image. `GET /wfm/v1/ztp/image` (`apiZTPImage`) calls `bootstrapScript` (`standalone.go`) without an enrollment token and returns a script shared by every unit.

In this script, `clientId` in `ClientFileConfig` is empty, and `idevidCert` and `idevidKey` point to `/etc/margo/idevid/`. The factory certificate itself is not included in the script. Putting it in place is the manufacturer's job (the first-boot script in `deploy/70-ztp-device.sh`).

### The manufacturer role (src/pkg/factory)

The demo has no real manufacturer, so `src/pkg/factory` plays that role. `factory.Init` loads the manufacturer CA (ECDSA P-256, 25 years, `MaxPathLen 0`), or creates it if it does not exist. `CA.IDevID` uses that CA to issue a factory certificate (20 years, `clientAuth`, `serialNumber` in the subject).

It is used by `margo-gateway factory init|idevid` and by the device simulator.

## Fleet management

Once you have hundreds of devices, creating deployments one at a time becomes tedious. Fleet management is a management server feature that uses policies to distribute apps to devices selected by label.

A policy is expanded inside the management server into ordinary ApplicationDeployments. So nothing about the specification changes from the device's point of view. To a device, it is indistinguishable from someone creating the deployment by hand.

### State and types

Policies are stored in `State.Policies` (`FleetPolicy`). Deployments created by a policy carry `DeploymentRecord.PolicyID`, so you can tell which policy they came from. The main types and fields are as follows.

| Type | Main fields |
|---|---|
| `FleetPolicy` | `id`, `name`, `description`, `selector`, `repository`, `version`, `profileId`, `values`, `batchSize`, `paused`, `status` |
| `PolicyStatus` | `matched`, `deployed`, `upToDate`, `installed`, `failed`, `inProgress`, `ineligible[]`, `message`, `devices[]` |
| `DeploymentPattern` | `kind: x-margo-demo-deployment-pattern` plus the policy without its ID, status, and pause flag |

### Reconciliation loop

A policy is a declaration of how things should be, so something has to keep moving reality toward it. That job belongs to the reconciliation loop (the process that moves things toward the desired state).

`Run()` starts `fleetLoop`, which runs `reconcilePolicies` every 8 seconds. When a policy is created, changed, or resumed, `reconcilePolicy` is also called immediately without waiting. The diagram below shows how, for one policy, the loop decides what to do for each device.

```mermaid
flowchart TD
    A["Target devices<br/>fleetDevicesLocked"] --> B{"Matches the selector?"}
    B -- "Matches" --> C{"Has a deployment from the policy?"}
    C -- "No" --> D["create"]
    C -- "Yes" --> E{"Same version and values?"}
    E -- "Different" --> F["update"]
    E -- "Same" --> G["Count states<br/>installed / failed / inProgress"]
    B -- "Does not match" --> H{"Has a deployment from the policy?"}
    H -- "Yes" --> I["delete (even while paused)"]
    D & F --> J{"Not paused and<br/>budget remaining?"}
    J -- "Run" --> K["CreateDeployment / UpdateDeployment"]
    J -- "Wait" --> L["message: waiting for the current wave"]
    K -- "Fails (placement, ports)" --> M["Record the reason in ineligible<br/>budget not consumed"]
```

create and update are bound by the budget and the pause flag, but delete is not. When a label is removed from a device, the app is removed right away, even while the policy is paused.

The decisions in the diagram follow a few detailed rules. Target devices (`fleetDevicesLocked`) are clients with `status=active` whose role is not `virtual` and whose ID does not start with `conformance-` or `ui-`, and that are registered in the running mode. In flightctl mode only clients with a flightctl device (`Adapted()`) count; in standalone mode only the others. A device registered only in the previous mode (`registeredInOtherMode`) keeps its record but is left out, and creating a deployment for it (`CreateDeployment`) is refused with `409`.

The "same" check (`valuesSubset`) verifies that every key in the policy's `values` matches the deployment's value. Values that exist only on the deployment side are ignored. Also, a deployment counts as `installed` only when the status report for its current version (`statusIsCurrent`, `adoptedManifestVersion > 0`) is `installed`. This prevents a report about an old version from being mistaken for completion.

Deployments left over after a policy is deleted are removed by `removeOrphans`.

### Staged rollout

If you push a new version to every unit at once and it has a bug, every unit goes down together. So when you set `batchSize`, the rollout proceeds in groups (waves), moving to the next group only after the previous one reaches `installed`.

The budget for how many units can be changed at once is `batchSize - inProgress`. If `batchSize` is 0, there is no limit. The diagram below shows the rollout advancing group by group while watching the budget.

```mermaid
flowchart TD
    S(["Policy created or version changed"]) --> A["Budget = batchSize − inProgress"]
    A --> B{"Budget > 0?"}
    B -- "No" --> W["Wait for the current wave to finish<br/>(re-evaluated every 8 seconds)"] --> A
    B -- "Yes" --> C["create / update as many units as the budget allows"]
    C --> D{"Any failed?"}
    D -- "Yes" --> P["Set the policy to paused<br/>(stops until the operator resumes it)"]
    D -- "No" --> E{"Devices not yet rolled out?"}
    E -- "Yes" --> W
    E -- "No" --> Z(["All units upToDate"])
```

The key to this mechanism is that it stops automatically on failure. If `batchSize > 0`, there is a `failed`, and creates or updates still remain, the policy is set to `paused` and an event is recorded. The damage stays limited to the first group, and the operator decides whether to continue.

Creating, updating, and deleting deployments go through the same `CreateDeployment`, `UpdateDeployment`, and `DeleteDeployment` (`deployments.go`) as manual deployments from the UI. So rebuilding the State Manifest and `SyncClient` in flightctl mode work as usual.

### Site status and settings

The fleet screen lets you view devices per site (the `site` label) and configure them together. Three APIs support this.

`GET /wfm/v1/fleet` (`apiFleet`) returns aggregates per `site` label: the number of devices, the number online (communicated within the last 3 minutes), lines, deployment counts by state, counts per `<app ID>@<version>`, and the number of simulated devices.

`PUT /wfm/v1/fleet/settings` (`apiFleetSettings`) rewrites `pollingIntervalSeconds`, `pollingWindows`, and `downtime` in the `ClientSettings` of devices matching the selector, then calls `kick`. `Adapted()` clients are marked `skipped`. The settings reach devices through the existing `client-config` extension ([Extended Workload Fleet Manager Client Downtime](https://docs.margo.org/specification/margo-management-interface/api-requirements-and-security/#extended-wfm-client-downtime)).

`PUT /wfm/v1/clients/{id}/labels` (`apiClientLabels`) replaces labels other than `margo.org/` ones. Labels starting with `margo.org/` are set by the management server, so this API does not change them.

### Demo reset

When resetting the demo, the order of deletion matters. `ResetDemo` (`demo.go`) deletes all policies before deleting deployments. If the policies remained, the reconciliation loop would recreate the deployments you just deleted.

Zero-touch onboarded devices (clients with `ClientRecord.ZTP`) are also deleted by the reset. The diagram below shows the flow from the reset until a physical device returns to the unclaimed state.

```mermaid
sequenceDiagram
    autonumber
    participant UI as UI / script
    participant GW as Management server (demo.go)
    participant SIM as margo-device-sim
    participant DV as Physical device (zero-touch onboarded)
    UI->>GW: POST /wfm/v1/demo/reset
    GW->>GW: Try abort if a rotation is in progress
    GW->>SIM: DELETE /devices (resetSimulator)
    GW->>GW: Delete simulated devices' clients, deployments, claims, and attempts
    GW->>GW: Delete all policies
    GW->>GW: Set all deployments to deleting (AutoPurge)
    DV->>GW: Fetch the State Manifest (deployments are gone)
    DV->>DV: Uninstall apps
    DV->>GW: Report removed → record deleted
    GW->>GW: removeZeroTouchDevices: wait up to 3 minutes for records to disappear<br/>then delete clients, deployment targets, claims, and attempts
    DV->>GW: Next communication
    GW-->>DV: 403 not in the accepted-client policy
    DV->>DV: decommission(): delete apps, identity certificate, client-config,<br/>and the State Manifest version
    DV->>GW: POST /enroll/v1/svid with factory certificate
    GW-->>DV: 403 device-not-claimed (appears as unclaimed)
```

For zero-touch onboarded devices, the gateway waits up to 3 minutes before deleting the client. If the client were deleted first, the device would never receive the instruction to remove its apps, and they would be left behind.

After the reset, the physical device returns to its pre-onboarding state and shows up as unclaimed. If you accept it again, onboarding completes through the same steps.

## Container devices

Container devices are devices you add through zero-touch onboarding and can log in to. Whereas the lightweight simulator only simulates the protocol, they run a whole operating system: a bootc operating system image (`images/device`) is started as a podman container, with systemd, SSH, and podman inside.

The implementation has three parts. On the host, `deploy/container-devices.sh` plays the manufacturer, factory, and power-on roles; in the Gateway, `containerdevices.go` accepts requests from the UI; in the image, `margo-factory.service` applies the first-boot settings.

### Requests from the UI

The Gateway runs in a container and cannot drive the host's podman. So, as with the mode switch, it asks the host through request files.

1. On `POST /wfm/v1/container-devices`, the Gateway puts `<data>/container-devices/requests/<time>.json` in place by renaming a temporary file.
2. The host's path unit `margo-container-devices.path` (`DirectoryNotEmpty=`) starts the service.
3. The service's `request.sh` takes the requests oldest first, deletes them, and runs `container-devices.sh add` or `remove`.
4. `container-devices.sh` writes the device list to `inventory.json`. The Gateway reads it and decides `phase` by matching it against the claims, the onboarding attempts, and the client records.

`inventory.json` is written with `tee` and `mv`. With `install`, the file would get the home directory's SELinux label and the Gateway container could not read it.

### First boot per mode

The device image is the same in both modes. Only the first-boot script the factory's role puts in place (`/usr/lib/margo-factory/firstboot.sh`) differs.

In standalone mode it places the factory certificate in `/etc/margo/idevid` and runs the generic device image (`GET /wfm/v1/ztp/image`). From there it follows the same flow as zero-touch onboarding of a virtual machine.

In flightctl mode it places the enrollment configuration from `GET /wfm/v1/provisioning/agent-config` at `/etc/flightctl/config.yaml` and starts the flightctl agent. The configuration carries the serial number as the default label `margo.org/serial`, so the enrollment request carries it too. The Gateway's `enrollmentLoop` checks unapproved requests every 10 seconds and, when this label matches the serial number of a claim, approves the request with the claim's name and labels. The claim's state (`claimed` or `onboarded`) does not matter, so that a device is approved again under the same name after a mode switch.

Inside the container, the flightctl agent finds `bootc` and runs in the mode that manages the OS as an image. `bootc status` reports no booted image (`booted: null`), and the agent keeps working. OS image updates cannot be applied, as there is no boot disk.

### Mode switches

`deploy/uninstall.sh` calls the demo reset with `keepDevices: true`, which keeps the zero-touch onboarded devices and their claims. It then removes the containers with `container-devices.sh teardown` and keeps the factory data (`.state/devices/<name>/`). `container-devices.sh restore` at the end of `deploy/up.sh` recreates the containers with the first-boot script of the new mode.

## Device simulator

To try fleet management, you need lots of devices. But running hundreds of VMs is not realistic. The device simulator is a tool that adds hundreds of simulated devices, using the real certificate issuing service and Workload Management API, without adding VMs.

Onboarding and communication are real; only installation is simulated.

### Layout

The diagram below shows the interactions among the UI, the gateway, and the simulator.

```mermaid
flowchart LR
    UI["UI (Zero-touch onboarding screen)"] -->|"POST /wfm/v1/simulator/devices"| GW["margo-gateway<br/>simulator.go"]
    GW -->|"GET /ca, POST /devices, DELETE /devices<br/>(http://margo-device-sim:8099)"| SIM["margo-device-sim"]
    SIM -->|"POST /enroll/v1/svid (factory certificate)<br/>bundle (:9443)"| GW
    SIM -->|"Workload Management API (mutual TLS with identity certificate, :8443)"| GW
```

The arrow from the gateway to the simulator is the "buy it and power it on" operation. The arrows from the simulator to the gateway are the same certificate issuing service and Workload Management API traffic a real device produces.

When the operator adds simulated devices in the UI, `apiSimulatorAdd` reproduces the "purchase" in this order:

1. It fetches the simulated manufacturer's CA from the simulator's `GET /ca` and adds it to the trusted manufacturers if it is not already there.
2. It creates a claim for serial number `KE-<site>-<4 digits>` (a number that does not collide with existing claims). The name is `sim-<site>-<4 digits>`, and the labels are `site`, `line`, and `margo.org/simulated=true`.
3. It powers on the device with that serial number through the simulator's `POST /devices`.

### How a simulated device behaves (cmd/margo-device-sim)

Each simulated device runs in its own goroutine and keeps its state in `STATE_DIR/devices/<serial number>/`. So it resumes where it left off even after the container restarts. The life of one device goes like this:

1. It starts after a random delay of 0 to 8 seconds, so that all units do not rush the certificate issuing service at the same moment.
2. On first run, it issues a factory certificate with the manufacturer CA and saves it. It presents that certificate to `POST /enroll/v1/svid` and receives an identity certificate. While this fails, for example because there is no claim, it stays in `waiting-for-claim` and retries every 15 seconds.
3. It fetches the trust bundle from the certificate issuing service and builds a mutual TLS client that verifies the management server's identity certificate.
4. It reports its device capabilities (Profile) with `PUT /api/v1/profile/<name>`. `x-margo-demo-extensions.host.agent` is `margo-device-sim`. The report is repeated every 10 minutes.
5. Every `POLL_SECONDS` (+0 to 4 seconds), it fetches the State Manifest. It checks the ETag and the body digest, that `manifestVersion` increases, and the YAML digest.
6. For a new ApplicationDeployment, it reports `installing`, then `installed` about 4 seconds later. For a removed ApplicationDeployment, it reports `removing` and then `removed`.

Once more than half of the identity certificate's validity period has passed, it renews by presenting its identity certificate.

Unlike the real client, it does not read the `client-config` extension and does not run containers.

## Related documents

To dig further into the internals, see the following:

- [Identity and trust](identity-and-trust.en.md) (certificate issuing service and identity certificates)
- [Margo Gateway](gateway.en.md) (gateway internals)
- [Margo management client](wfm-client.en.md) (client internals)
- [Design proposal 003: user stories, zero-touch onboarding, and fleet management](../enhancements/mep-003-user-stories-ztp-fleet.en.md) (design history)
