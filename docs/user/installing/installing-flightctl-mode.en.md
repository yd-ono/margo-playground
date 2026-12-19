[日本語](installing-flightctl-mode.md) | **English**

# Installing in flightctl mode

In this chapter, you build the demo environment in flightctl mode.
Flightctl mode is a setup that makes existing software (flightctl) conform to the Margo specification.
The Margo Gateway sits on top, and the only server and device agent running underneath it are flightctl's. No Margo management client is installed on the devices.

What this mode sets out to show is that you can put a Margo front door on fleet management software that is already in use, without rewriting it.
That is why the flightctl source code is not modified at all. The upstream images are simply given configuration and container start-up parameters.

To build it, you run the script once with the mode specified, and then approve the devices' enrollment requests in the UI.
The first run takes a while because it creates the VMs and installs MicroShift.
If you want to see the reference setup that fully reproduces the Margo specification, choose the default [standalone mode](installing-standalone.en.md) instead.

## How flightctl mode works

Before going through the steps, take a look at the setup you are about to build.
The following diagram shows how instructions and reports flow between the UI and the flightctl agent.

```mermaid
flowchart LR
  UI["App catalog UI"] --> GW
  subgraph GW["Margo Gateway (SOUTHBOUND=flightctl)"]
    AD["flightctl adapter"]
  end
  AD -->|"ApplicationDeployment → device configuration<br/>one m-ID-component app per component"| FS["flightctl server"]
  FS -->|"status.systemInfo → Profile<br/>app status → Deployment Status"| AD
  FS <--> AG["flightctl agent<br/>(device)"]
  AG --> WL["Apps (Compose / Helm)"]
  AG --> OC["OTEL collector<br/>margo-otel-collector"]
```

The key piece is the flightctl adapter inside the Gateway.
The Gateway starts with the environment variable `SOUTHBOUND=flightctl`, and this adapter stands in for the management client (Workload Fleet Manager Client) of each device.
The only thing running on the device side is the flightctl agent (a COPR build from the same commit as `references/flightctl`).

The adapter's job is translation, back and forth between Margo's vocabulary and flightctl's.

First, it builds a Margo [Profile](https://docs.margo.org/specification/margo-management-interface/profiles/) from the device information that the flightctl agent reports (`status.systemInfo`).

Next, it converts each Margo [ApplicationDeployment](https://docs.margo.org/specification/margo-management-interface/desired-state/#applicationdeployment-yaml-definition) into flightctl device configuration.
Each component becomes a flightctl app named `m-<first 8 characters of the deployment ID>-<component name>`.

Finally, it converts the status of the flightctl apps into Margo [Deployment Status](https://docs.margo.org/specification/margo-management-interface/deployment-status/) and records it.
The mapping between statuses is summarized in [Deployment statuses](../references/deployment-statuses.en.md#status-mapping-in-flightctl-mode).

Apart from the apps, the only things delivered through flightctl are the device owner's components.
Specifically, these are the OTEL collector (the compose app `margo-otel-collector`) and its configuration.
Kubernetes (MicroShift) devices additionally get an in-cluster collector (the Helm app `margo-otel-k8s`).

Device identity and the protection of communication are also left to flightctl.
Devices are not given a Margo identity certificate (SPIFFE Verifiable Identity Document) or an enrollment token. Flightctl's own mechanism, enrollment certificates and mutual TLS, takes on that role.

Flightctl itself uses the upstream images `quay.io/flightctl/*-el9:1.5.0-main-120-g21e74d5bb`.
For design details, see the [flightctl adapter design proposal](../../developer/enhancements/mep-002-flightctl-adapter.en.md).

## Prerequisites

Before you start the build, check these two points:

- Your host meets the requirements in [Preparing the installation](preparing-installation.en.md). In flightctl mode, `helm` is also required.
- Standalone mode is not installed. If it is, run `deploy/uninstall.sh` first.

The two modes cannot be installed at the same time. If they were mixed, the devices would end up with two kinds of management software.

## Steps

Now for the real thing. You go through three steps: build, approve and verify.

1. Run the build script with the mode specified.

   ```bash
   cd margo-playground   # the directory where you cloned the repository
   MARGO_MODE=flightctl deploy/up.sh
   ```

   The following diagram shows the stages the script runs, in order. Stages that differ from standalone mode are marked with ★.

   ```mermaid
   flowchart TB
     S1["1. 10-networks.sh<br/>networks, firewall"] --> S2["★ 2. 20-flightctl.sh<br/>flightctl control plane"]
     S2 --> S3["3. 30-margo.sh<br/>Margo layer (Gateway with the flightctl adapter)"]
     S3 --> S4["4. Record flightctl in .state/mode"]
     S4 --> S5["★ 5. 50-edge-vms.sh<br/>create VMs, flightctl agent and enrollment configuration"]
     S5 --> S6(["Approve the enrollment requests in the UI"])
   ```

   There are three differences.
   First, `20-flightctl.sh` starts the flightctl control plane (api, worker, delta-worker, periodic, the database and the KV store).
   Second, `50-edge-vms.sh` installs the flightctl agent and its enrollment configuration on each VM, and re-enrolls VMs that already exist. At this point it also adds, as device-owner configuration, what the agent reports ([next section](#flightctl-agent-configuration-device-owner)).
   Third, `60-standalone-devices.sh`, which standalone mode uses, is not run.

   If the script stops with "The ... mode is installed. Run deploy/uninstall.sh first", standalone mode is installed.
   Clean it up by following [Switching modes and uninstalling](switching-modes-and-uninstalling.en.md), then run the script again.

2. Open the UI (`http://<host address>:8800`), and on the "Devices" page, click "Approve" for each device under "Pending enrollment requests".

   When the flightctl agent starts, it sends an enrollment request to the flightctl server. In this step, a person approves it.
   When you approve, you specify the management client ID (the device's name within Margo).
   The role is always device, because see-thru gateways are available only in standalone mode.

   The following screen is the "Devices" page with enrollment requests from the three VMs.

   ![The list of pending enrollment requests, with numbers on a request, the client ID, Approve, and Reject](../../images/screens/en/flightctl-enrollment.png)

   - ① An enrollment request that has arrived. It shows the flightctl device name, the time since it arrived, the labels on the request, and the OS and CPU.
   - ② The client ID. It is filled in with the name the build script gave the device (the label `margo.org/provisioned-name`). You can change it.
   - ③ "Approve" adds the device to the managed devices.
   - ④ "Reject" turns the request down.

   If you would rather not approve each request by hand, turn on auto-approval in the "Enrollment" panel of "Management server settings".

3. After approving, wait until the device's Profile appears.

   The flightctl adapter reads flightctl's device information every 10 seconds and builds the Profile.
   Once the Profile appears, the device is ready.
   If no Profile appears after a while, see the device section of [Troubleshooting](../using/troubleshooting.en.md).

The following diagram shows the exchanges that happen behind steps 2 and 3.

```mermaid
sequenceDiagram
  participant AG as flightctl agent
  participant FS as flightctl server
  participant AD as "flightctl adapter (Gateway)"
  participant Op as "Operator (UI)"
  AG->>FS: Enrollment request (EnrollmentRequest)
  Op->>AD: Approve the request and specify the management client ID
  AD->>FS: Approve
  loop Every 10 seconds
    AD->>FS: Read device information (status.systemInfo)
    AD->>AD: Build the Margo Profile
  end
```

The operator sends the approval to the adapter, not to the flightctl server. The adapter relays the approval to flightctl and from then on reads the information periodically.

## flightctl agent configuration (device owner)

To build a Margo Profile, you need information such as the number of CPU cores, memory and free disk space.
Out of the box, however, the flightctl agent does not report all of it.

So `50-edge-vms.sh` places the following three files for the agent on each VM.
The flightctl source is left untouched; only the agent's own configuration mechanism is used.

- `/etc/flightctl/conf.d/50-margo-system-info.yaml`: the list of system information to report, such as `cpuCores`, `cpuProcessors`, `cpuModel`, `memoryTotalKb`, `biosVendor`, `productName` and `netIpDefault`.
- `/usr/lib/flightctl/custom-info.d/margoStorageAvailableGiB`: a script that returns the free space on `/var` (GiB).
- `/usr/lib/flightctl/custom-info.d/margoMemoryAvailableGiB`: a script that returns the available memory (GiB).

New VMs get these files when they are created. VMs that are already enrolled get them when you run `50-edge-vms.sh`.
Running `deploy/uninstall.sh` removes these files.

## Verification

You can also check the build result from the command line.
The first line checks the Gateway's mode, and the second checks the devices enrolled in flightctl.

```bash
curl -s http://127.0.0.1:8480/wfm/v1/info          # "mode": "flightctl"
tools/fctl-api.sh GET /api/v1/devices              # Devices enrolled in flightctl
```

If the first result contains `"mode": "flightctl"` and the second lists as many devices as there are VMs, everything is working.

## Features available only in flightctl mode

Because this mode borrows flightctl's mechanisms, three features are available only here.

The first is approving and rejecting enrollment requests, along with auto-approval.

The second is the terminal. It uses flightctl's remote console, so it can reach devices behind NAT.

The third is the "South-bound (flightctl)" tab in the deployment details.
There you can see the generated flightctl apps, the agent's status and the mapping table from flightctl statuses to Margo statuses. It lets you check directly how a Margo ApplicationDeployment is represented inside flightctl.

## Limitations of flightctl mode

Since Margo is layered on top of existing software, there are also limitations that come from the nature of flightctl.

The one with the biggest impact is that a device's configuration is applied as a whole.
If one app fails to start, later changes to that device are rolled back as well.
To avoid this collateral damage, the Gateway rejects in advance any deployment that uses the same host port on the same device (409).

Waiting for Compose components in order (`wait`) depends on how flightctl behaves.
Auxiliary files of a Compose Archive are placed in `/var/lib/margo/components/<app>/` through device configuration delivery.

If you force a deployment onto a device that does not satisfy the placement constraints, the adapter holds the instruction back instead of passing it to flightctl.
It then reports the deployment as failed with `PLACEMENT_CONSTRAINTS_NOT_SATISFIED`.

### Features available only in standalone mode

The following features assume that a Margo management client is present on the device, so they are not available in flightctl mode.

- [see-thru gateways](https://docs.margo.org/specification/margo-management-interface/profiles/#see-thru-gateways) and the equipment behind them (child workload targets). No child targets are created, so a new deployment that names a child target is refused with 404. Existing deployments to child targets are not passed to flightctl; they are reported as failed.
- Settings for the polling interval, time windows and downtime ([Extended Workload Fleet Manager Client Downtime](https://docs.margo.org/specification/margo-management-interface/api-requirements-and-security/#extended-wfm-client-downtime)). The flightctl agent follows its own update policy.
- Issuing, renewing and switching the acquisition mode of Margo identity certificates for devices, and re-enrollment. These operations return 409.

For details, see [Margo specification requirements and their implementation](../references/spec-compliance.en.md#known-limitations-trade-offs-as-a-demo-environment).
