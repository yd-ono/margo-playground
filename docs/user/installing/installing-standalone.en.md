[日本語](installing-standalone.md) | **English**

# Installing in standalone mode (default)

In this chapter, you build the demo environment in the default standalone mode.
Standalone mode is the reference setup that fully reproduces the Margo specification: the management side and the devices are connected by the Margo specification alone.

The procedure itself is a single run of the build script.
The first run, however, takes a while because it creates the VMs and installs MicroShift. Be patient.

Before you start, check the host requirements in [Preparing the installation](preparing-installation.en.md).
When the build finishes, three edge VMs (edge-01, edge-02 and gw-01) are registered as devices with the management server (Workload Fleet Manager), and you can operate them from the UI in your browser.

## How standalone mode works

Before going through the steps, take a look at the setup you are about to build.
The following diagram shows how the management components on the host relate to what runs inside the devices.

```mermaid
flowchart LR
  subgraph host["Host"]
    GW["Margo Gateway<br/>SOUTHBOUND=none"]
    REG["Application Registry"]
  end
  subgraph dev["Device (systemd Quadlet)"]
    CL["margo-wfm-client.container"]
    OC["margo-otel-collector.container"]
    WL["Apps<br/>podman-compose / helm"]
  end
  CL -->|"Workload Management API (mutual TLS)"| GW
  CL -->|"Certificate issuing service (discovery, bundle, enroll)"| GW
  CL -->|"Vendor extension client-config"| GW
  CL -->|"Installs components in declared order"| WL
  WL -->|"pull"| REG
```

Notice that every arrow starts on the device side. The management client on the device contacts the management side on its own initiative and installs the apps itself.

On the management side, the Gateway starts with the environment variable `SOUTHBOUND=none`.
This means it has no fleet management software underneath it. It provides only the Margo Workload Management API, the certificate issuing service (Margo Identity Service) and imports from the registry (plus a management API for the UI).

On each device, an install script issued by the management server installs the Margo management client and an OpenTelemetry collector.
Both run as systemd Quadlet units (`margo-wfm-client.container` and `margo-otel-collector.container`).

The management client itself installs the apps.
It installs the components of each ApplicationDeployment (the deployment instruction for one app) in their declared order, using `podman-compose` for Compose Archives and `helm upgrade --install` for Helm charts, and it honors `wait` and `timeout` ([Application Description Property Handling (Compose)](https://github.com/margo/deployment-specification-compose/blob/pre-draft/specification/applications/application-description.md#application-description-property-handling), [Workload Target Requirements](https://docs.margo.org/specification/workload-targets/workload-target-requirements/)).

Some settings, such as the polling interval and downtime, cannot be carried by the documents the specification defines.
These are delivered through the vendor extension `GET /api/v1/x-margo-demo-extensions/client-config`, over the same mutual TLS as the Workload Management API.
The name has the form `x-<name>-extensions` to follow the specification's extension rules ([Specification Extensions](https://docs.margo.org/specification/extensibility/specification-extensions/)).

## Prerequisites

Before you start the build, check these two points:

- Your host meets the requirements in [Preparing the installation](preparing-installation.en.md).
- The other mode (flightctl) is not installed. You are fine if `.state/mode` does not exist or contains `standalone`.

The second condition prevents the two modes from being mixed. If flightctl mode is installed, the build script stops partway through.

## Steps

Now for the real thing. Three steps take you from the build to a working check.

1. In the repository directory, run the build script.

   ```bash
   cd margo-playground   # the directory where you cloned the repository
   deploy/up.sh
   ```

   If you do not set `MARGO_MODE`, you get standalone mode.
   Internally, the script calls smaller scripts in the following order.

   ```mermaid
   flowchart TB
     S1["1. 10-networks.sh<br/>podman and libvirt networks, firewall"] --> S2["2. 30-margo.sh<br/>certificate infrastructure, registry, central collector, Prometheus,<br/>Gateway, device simulator, UI,<br/>sample publishing (40-publish-samples.sh)"]
     S2 --> S3["3. Record standalone in .state/mode"]
     S3 --> S4["4. 50-edge-vms.sh<br/>create edge-01, edge-02, gw-01"]
     S4 --> S5["5. 60-standalone-devices.sh<br/>register each VM and run the install script"]
     S5 --> S6(["Show the UI URL"])
   ```

   It first sets up the networks and the firewall, then brings up the management-side components.
   `30-margo.sh` starts the certificate infrastructure (CAs and keys), the registry, the central collector, Prometheus, the Gateway, the device simulator (`margo-device-sim`) and the UI. It also publishes the sample apps (`40-publish-samples.sh`).

   Next, it records `standalone` in `.state/mode`, and `50-edge-vms.sh` creates edge-01, edge-02 and gw-01.
   Each VM is prepared with cloud-init and gets podman, podman-compose and MicroShift.
   Finally, `60-standalone-devices.sh` registers each VM as a device and runs the install script on it.

   On success, the last line printed is `Demo ready (standalone mode). Open http://...`.
   If the script stops with "The ... mode is installed. Run deploy/uninstall.sh first", the other mode is installed.
   Clean it up by following [Switching modes and uninstalling](switching-modes-and-uninstalling.en.md), then run the script again.

2. Open the URL printed at the end (`http://<host address>:8800`) in your browser.

   If the UI home page appears, the management side is running.
   If "Margo Gateway unreachable" appears in the top right, the Gateway is not running. Start investigating from the first-checks section of [Troubleshooting](../using/troubleshooting.en.md).

3. On the "Devices" page, check that edge-01, edge-02 and gw-01 are reporting.

   Under gw-01, you also see `gw-01/sensor-a` and `gw-01/sensor-b`.
   This tells you that the clients on the devices have received their certificates and can talk to the management server.
   If a device does not appear or does not come online, see the device section of [Troubleshooting](../using/troubleshooting.en.md).

### What happens on the devices at the end of step 1

In the final stage of the build, `60-standalone-devices.sh` goes through a series of exchanges for each VM.
The following diagram shows that flow in order. For details, see [Provisioning devices](provisioning-devices.en.md).

```mermaid
sequenceDiagram
  participant S as 60-standalone-devices.sh
  participant GW as "Gateway (management API)"
  participant VM as "VM (root)"
  participant CL as Management client
  S->>VM: Wait for cloud-init and podman.socket
  S->>GW: Register the device (POST /wfm/v1/clients)
  S->>GW: Fetch the install script (GET .../bootstrap)
  S->>VM: Run the script over SSH
  VM->>CL: Place the Quadlet units and start them
  CL->>GW: Fetch discovery and the SPIFFE bundle from the certificate issuing service
  CL->>GW: Get an identity certificate with a certificate signing request and the enrollment token (POST /enroll/v1/svid)
  CL->>GW: Report the Profile and start checking the State Manifest
  S->>GW: Wait until every device's Profile and host information arrive
```

The script only helps with registration and running the install script.
From there on, the client on the device obtains its certificate and reports its Profile on its own.

## Verification

You can check the build result from the command line as well as from the UI.
Check that the Gateway's mode is `standalone` and that the clients are running on the devices.

```bash
# Gateway mode (should be "mode": "standalone")
curl -s http://127.0.0.1:8480/wfm/v1/info

# The clients on the device are running
ssh -i .state/vms/id_ed25519 margo@192.168.150.11 systemctl is-active margo-wfm-client margo-otel-collector
```

If the second command prints `active` on two lines, everything is working.

To check further, click "Run conformance checks" on the "Specification conformance" page of the UI. If all 45 checks pass, the Gateway responds as the specification requires.

## Rebuilding only part of the environment

If you only want to fix the Gateway or the UI after the build, you do not need to rebuild everything.
The following table lists how to rebuild each component. Find the row you need.

| What you want to do | Command |
|---|---|
| Rebuild and restart only the Gateway | `deploy/30-margo.sh --only gateway` (the device simulator, which uses the same image, is restarted too) |
| Restart only the device simulator | `deploy/30-margo.sh --only sim` |
| Rebuild and restart only the UI | `deploy/30-margo.sh --only ui` |
| Republish the device owner's Helm chart (`margo-otel-k8s`) to the registry | `deploy/30-margo.sh --only charts` |
| Rebuild the client image and roll it out | `deploy/30-margo.sh --only client`, then `deploy/60-standalone-devices.sh --update` |
| Create only a specific VM | `deploy/50-edge-vms.sh edge-02`, then `deploy/60-standalone-devices.sh edge-02` |
| Rebuild quickly using already-built images | `SKIP_BUILD=1 deploy/up.sh` |

## Adding a zero-touch onboarding device

`deploy/up.sh` creates only three devices: edge-01, edge-02 and gw-01.
A fourth VM, `edge-03` (Fedora 44, `192.168.150.13`), which registers itself as soon as it is powered on, is created when you want to try it.

There are two ways to create it.
To start it without a reservation and accept it later under "Zero-touch onboarding" in the UI, run this command:

```bash
deploy/70-ztp-device.sh
```

To reserve its acceptance first and then start it, pass a site and a line:

```bash
deploy/70-ztp-device.sh --claim --site Tokyo --line test-line
```

If you want to try it with many devices, use the device simulator under "Zero-touch onboarding" in the UI instead of creating VMs.
For details, see [Adding devices with zero-touch onboarding](../using/zero-touch-onboarding.en.md) and [Managing fleets](../using/managing-fleets.en.md).

## Next steps

Your Margo demo environment is now ready.

If you want to get familiar with the screens first, start with [UI overview](../using/ui-overview.en.md).
To follow the margo.org user stories, go to [Experiencing the user stories](../using/user-stories.en.md).
To add another machine of your own as a device, see [Provisioning devices](provisioning-devices.en.md).
