[日本語](managing-devices.md) | **English**

# Managing devices

Before it can distribute applications, the management server (Workload Fleet Manager, the side that distributes applications) needs to know "which devices exist and what each of them can do". In Margo, each device reports its own capabilities to the management server, and the management server uses that information to decide whether an application can be placed there.

This document is for people who work with devices on the "Devices" screen. By the end, you will be able to add devices, check their state, set labels and polling intervals, and stop communication with or decommission a device.

## Devices and their capabilities (Profile)

A Margo device talks to the management server through a piece of software called the management client. The management client reports the CPU, memory, storage, network interfaces, supported deployment methods, and so on as the device capabilities ([Profile](https://docs.margo.org/specification/margo-management-interface/profiles/)).

The management server compares this Profile with the placement constraints in the application description (`margo.yaml`), such as "at least 0.5 GiB of free memory" or "has a camera". In other words, the Profile is the device introducing itself, and it is what decides where an application can go.

That said, not just anyone can talk to the management server. In standalone mode, the management server keeps a list of clients that are allowed to communicate (the accepted-client policy). The list holds SPIFFE IDs of the form `spiffe://margo.demo/margo/wfm/flightctl-wfm/client/<ID>`. A client that is not on the list is refused with 403, even if it holds a valid certificate. This corresponds to [authorization in the management server's identity profile](https://docs.margo.org/specification/identity/wfm-identity-profile/#authorization) in the specification.

## Adding devices

How you add a device depends on the mode and on whether the device has the manufacturer's certificate (a factory certificate). Use the following diagram to choose the method that fits.

```mermaid
flowchart TD
  start(["I want to add a device"]) --> mode{"Which mode?"}
  mode -- "standalone" --> how{"Does the device have<br/>a factory certificate?"}
  how -- "No" --> reg["&quot;Register a device&quot;<br/>→ run the bootstrap script"]
  how -- "Yes" --> ztp["Claim it in<br/>&quot;Zero-touch onboarding&quot;"]
  mode -- "flightctl" --> fc["&quot;Approve&quot; the<br/>enrollment request"]
  reg --> ok(["Shown as &quot;online&quot; in the list"])
  ztp --> ok
  fc --> ok
```

Whichever path you take, the device ends up shown as "online" in the device list. The following sections explain each method in turn.

### Registering in standalone mode

This is the basic method in standalone mode. In "Register a device", enter the client ID, role, and so on, then click "Register and issue the bootstrap". Run the issued script on the device as root.

At this point, the management server adds the client to the accepted-client policy and issues the device a Margo identity certificate (SPIFFE Verifiable Identity Document, the device's proof of identity). For details, see [Provisioning devices](../installing/provisioning-devices.en.md).

### Claiming with zero-touch onboarding

If the device has a factory certificate (Initial Device Identifier, a certificate the manufacturer installs at the factory), you can use zero-touch onboarding. You simply claim the powered-on device on the "Zero-touch onboarding" screen, with no work needed on site. This feature is available only in standalone mode. For details, see [Adding devices with zero-touch onboarding](zero-touch-onboarding.en.md).

### Approving in flightctl mode

Flightctl mode is a setup that makes existing software (flightctl) conform to the Margo specification. The devices run only the flightctl agent; there is no Margo management client.

So the way in for a device is also flightctl's enrollment request. Under "Pending enrollment requests", "Approve" the displayed request, specifying a client ID. The role is always device. If you want to skip the manual step, you can also enable auto-approval under "Enrollment" in "Management server settings".

When a request arrives, it is shown at the top of the "Devices" page like this.

![The list of pending enrollment requests, with numbers on a request, the client ID, Approve, and Reject](../../images/screens/en/flightctl-enrollment.png)

- ① An enrollment request that has arrived. It shows the flightctl device name, the time since it arrived, the labels on the request, and the OS and CPU.
- ② The client ID. It becomes the name of this device within Margo.
- ③ "Approve" adds the device to the managed devices, and after a short while its Profile is built. The `site` and `line` on the request become the initial labels of a device approved for the first time. A device approved again keeps the labels the operator gave it.
- ④ "Reject" turns the request down.

This mode does not use the accepted-client policy and does not issue Margo certificates. The device's identity is carried by the certificate that flightctl issues at enrollment. That is also why the ID shown in the device details is the flightctl device name rather than a SPIFFE ID. For the installation steps, see [Installing in flightctl mode](../installing/installing-flightctl-mode.en.md).

## The list and device states

The device list shows each device's state, role, number of deployments, and last contact.

![The device list, with Register device and a device card numbered](../../images/screens/en/devices.png)

- ① "Register device" adds a device to the accepted-client list and issues its bootstrap script (standalone mode).
- ② A device card. It shows whether the device is online, its OS, its deployment technologies, the number of deployments, the last contact and how it acquires certificates. Click it to open the details.

In standalone mode, a device whose last contact was within the past 3 minutes is shown as "online". In flightctl mode, the device state reported by flightctl is shown as well, and flightctl's `lastSeen` is used for the last contact.

After a mode switch, devices registered only in the previous mode stay in the list. In flightctl mode, these are devices not enrolled with flightctl (such as edge-03, the zero-touch VM that was shut down), shown as "Not used in this mode (registered in standalone mode)". Such a device is neither a policy target nor a deployment target. Its record and labels are kept, so it works as before when you switch back to the mode it was registered in. To use it in the running mode, register it again in this mode.

The details page of such a device does not show the buttons of operations the running mode cannot carry out: the terminal, retire and reinstate, certificate renewal, polling and downtime, and the child device settings. The switch for exporting observability data cannot be changed either. A note says these are available again in the mode the device was registered in. Editing labels and "Decommission" only change the management server's record, so they remain available. The same applies the other way round (a device registered only in flightctl mode, seen in standalone mode).

If a device has `site` or `line` labels, they are shown on its card. Devices added through zero-touch onboarding carry a "zero-touch" tag.

Simulated devices from the device simulator (label `margo.org/simulated=true`) are so numerous that they are not listed one by one. Instead, their count and the number online per site are summarized on a single card ([Device simulator](managing-fleets.en.md#device-simulator)).

## Adding labels

Labels are markers that divide devices by site or production line. Fleet policies select their targets by these labels, so simply labeling a device decides which applications it gets.

1. Open the device details. The device's labels are shown at the top.
2. Click "Edit", enter `site` (the site) and `line` (the production line), and save.
3. Any fleet policy whose conditions match is applied to this device automatically. Conversely, deployments from policies that no longer match are removed ([Managing fleets](managing-fleets.en.md)).

With the API, use `PUT /wfm/v1/clients/{id}/labels` and send a label object in the body (for example, `{"site": "Osaka", "line": "line-2"}`).

Note that the labels you send replace all of the user labels. Any key you do not send is deleted. Labels starting with `margo.org/`, however, are managed by the management server, so they are ignored if you send them and stay as they are. Also note that virtual clients in the API playground have no label editor.

In flightctl mode, the labels you change reach the labels of the flightctl device within about 10 seconds. The management server's records win: a label left only on the flightctl side is removed.

## Viewing device details

When you open a device, everything about it is shown across several tabs.

![The details of edge-01, with the four buttons at the top, the label editor and the tabs numbered](../../images/screens/en/device-detail.png)

- ① "Open terminal" logs in to this device ([Terminal](terminal.en.md)).
- ② "Retire" removes this device from the accepted-client list ([Stopping and resuming communication](#stopping-and-resuming-communication)).
- ③ "Renew certificate" asks the device to renew its identity certificate.
- ④ "Decommission" deletes the device's registration ([Decommissioning a device](#decommissioning-a-device)).
- ⑤ "Edit" changes the labels ([Adding labels](#adding-labels)).
- ⑥ The tabs switch what is shown.

This section explains the tabs, starting with the ones you will look at most.

The "Profiles" tab shows the Profile the device reported: the supported deployment methods (`margo.org/deployment/compose` and `helm`), CPU, memory, storage, peripherals, interfaces, and so on. These fields are defined not by the core specification but by each deployment technology specification ([Compose Profile Characteristics](https://github.com/margo/deployment-specification-compose/blob/pre-draft/specification/margo-management-interface/compose-profile-characteristics.md), [Helm Profile Characteristics](https://github.com/margo/deployment-specification-helm/blob/pre-draft/specification/margo-management-interface/helm-profile-characteristics.md)). The nameplate (`x-margo-demo/nameplate`) and services (`x-margo-demo/services`) are fields this Playground adds on its own. The specification calls the place where an application runs a Workload Target. Each "device" and each "child device" on this screen is one Workload Target. In flightctl mode, it shows the Profile built by the adapter ([see the section below](#profiles-in-flightctl-mode)).

The "Deployments" tab lists the deployments to this device. Opening one takes you to the deployment details.

The "State Manifest" tab shows the current State Manifest ([State Manifest](https://docs.margo.org/specification/margo-management-interface/desired-state/#endpoints-state-manifest)) and its "manifestVersion history". In standalone mode, it also shows "Last ETag served" and "Last fetched", which are handy for checking that the device is polling properly.

The "Observability" tab has the "Export observability data" switch ([Observability](observability.en.md); for the specification, see [Exporting Observability Data](https://docs.margo.org/specification/observability/collecting-workload-observability-data/#exporting-observability-data)).

Devices in standalone mode have these additional tabs.

- "Polling & downtime": explained in [the section below](#setting-the-polling-interval-and-downtime).
- "Child devices": only on gateway-type devices. Explained in [the section below](#child-devices-see-thru-gateway).
- "Identity": how the device acquires its certificate, the identity certificate's expiry, renewal requests, and the list of CAs it holds ([Managing identity and trust](managing-identity.en.md); for the specification, see [management client identity](https://docs.margo.org/specification/identity/wfm-identity-profile/#wfm-client-identity)).
- "Host": the OS, kernel, CPU count, and addresses. The client reports them in the Profile extension `x-margo-demo-extensions.host`. They are for display only and are not used for placement decisions.

Devices in flightctl mode have a "flightctl" tab instead. There you can check flightctl's system information, the applications reported by the agent, and the flightctl device information (spec and status).

Click "Open terminal" in the top right to log in to the device ([Terminal](terminal.en.md)).

## Setting the polling interval and downtime

Factory equipment has periods when it must not be disturbed during production, as well as planned shutdowns. [Extended Workload Fleet Manager Client Downtime](https://docs.margo.org/specification/margo-management-interface/api-requirements-and-security/#extended-wfm-client-downtime) in the specification lets you set how often and when a device contacts the management server to fit these circumstances.

You can set the following three things.

- Polling interval (seconds): how often the device checks its State Manifest (`pollingIntervalSeconds`).
- Polling period: the time windows in which checking is allowed, in the form `HH:MM` to `HH:MM`. Add more with "Add window". If none is specified, the device checks at any time.
- Known downtime: periods of known downtime. During them, the client does not communicate with the management server at all and ignores errors. There is none by default.

Here are the steps.

1. Open the "Polling & downtime" tab in the device details.
2. Change the values and click "Save".
3. At its next check, the client receives the settings through the vendor extension `client-config`. It uses ETag and 304, so no body is returned when nothing has changed.

![The Polling & downtime tab, with the polling interval, Add window and the downtime button numbered](../../images/screens/en/device-polling.png)

- ① Enter the polling interval (seconds).
- ② "Add window" adds a time window in which checks are allowed. The bar above shows the checking hours of the day in color.
- ③ "Add downtime (next 5 min)" adds a downtime you can try at once.

Changed values take effect only after you click "Save" at the bottom of the tab. "Discard" restores them.

To try it right away, click "Add downtime (next 5 min)". You can see in the "Interface monitor" that communication from that device stops. The API is `PUT /wfm/v1/clients/{id}/settings`.

These settings are available only in standalone mode. In flightctl mode, there is no such tab and the API returns 409, because the flightctl agent follows its own update policy.

## Child devices (see-thru gateway)

Factories also have sensors and cameras that cannot connect to the network on their own. Margo defines the see-thru gateway pattern, in which a gateway talks to the management server on behalf of such devices ([See-thru gateways](https://docs.margo.org/specification/margo-management-interface/profiles/#see-thru-gateways)).

In this demo, gw-01 is an example. gw-01 runs no applications itself; it distributes applications to its child devices (`gw-01/sensor-a` and `gw-01/sensor-b`). The child devices are simulated as containers on gw-01. The following diagram shows the setup.

```mermaid
flowchart LR
  wfm["Management server"] <-- "Workload Management API" --> gw["gw-01<br/>(gateway, empty capabilities)"]
  gw --> a["gw-01/sensor-a<br/>(has a camera)"]
  gw --> b["gw-01/sensor-b"]
```

The management server sees only gw-01, but each child device has its own Profile. The gateway reports its own Profile first and then the Profiles of its children. A child's ID joins parent and child with `/`, as in `gw-01/sensor-a`, and is sent in the URL with `/` replaced by `%2F` ([How a see-thru gateway reports profiles](https://docs.margo.org/specification/margo-management-interface/profiles/#how-a-see-thru-gateway-reports-profiles)).

Add children with "Add child device" on the "Child devices" tab. For each child, you can set the ID, manufacturer, model, serial number, "Peripherals (JSON array)", "Additional interfaces", and whether it is reachable.

![The Child devices tab of gw-01, with the child device cards numbered](../../images/screens/en/device-children.png)

- ① The child device cards. Each shows the child's capabilities and peripherals, with a "reachable" switch and "Remove". "Add child device" on the right adds a child.

If you turn "reachable" off, the child becomes "unreachable (102)". Deployments to that child fail with the reserved code 102 (cannot communicate with the child device). If you delete a child, the gateway deletes that child's Profile (`DELETE /api/v1/profile/gw-01%2F<child>`; in the URL, each `/` separator of the ID becomes `%2F`).

This feature is available only in standalone mode, because a see-thru gateway needs the Margo management client.

## Stopping and resuming communication

The buttons in the device details let you control the relationship between the management server and the client. The API is `POST /wfm/v1/clients/{id}/{action}`. The following table maps the UI buttons to the API `action`.

| UI button | action | Result |
|---|---|---|
| "Retire" | `retire` | Removes the client from the accepted-client policy. From then on, its requests get 403 `not-authorized`, even with a valid certificate. Running applications do not stop |
| "Reinstate" | `reinstate` | Puts the client back on the accepted-client policy |
| "Renew certificate" | `rotate-svid` | Asks the client to renew its identity certificate |
| "Switch to enrolled" | `acquisition` | Switches between enrolled and installed. In standalone mode, you cannot switch to installed (409) |
| "New enrollment authorization" | `reenroll` | Issues a new enrollment token and has the device obtain its certificate again (for example, after replacing the device). Fetch the bootstrap script again and run it |
| "Export observability data" | `observability` | Allows exporting, with the body `{"export": true}` |

Retiring is your first move when a device is stolen or behaves suspiciously. The specification has no mechanism for revoking certificates automatically, so you cut off communication by removing the device from the accepted-client policy. This approach corresponds to the [Operator Revocation Playbook](https://docs.margo.org/specification/identity/identity-lifecycle/#operator-revocation-playbook) in the specification.

In flightctl mode, once you stop communication, the Gateway stops updating that device's flightctl device spec. Running applications stay as they are. Also, because the device has no Margo certificate, `rotate-svid`, `acquisition`, `reenroll`, and `sign-csr` return 409.

## Decommissioning a device

When you no longer use a device, click "Decommission". The management server deletes the device from the accepted-client policy along with its deployment records (`DELETE /wfm/v1/clients/{id}`).

What happens to the software on the device depends on the mode. In standalone mode, the software stays on the device, so remove it with `deploy/uninstall.sh`. In flightctl mode, the device is also deleted from flightctl.

## What happens behind the scenes

Finally, let's look at what a standalone-mode device and the management server normally exchange. The following diagram shows the flow after startup.

```mermaid
sequenceDiagram
  autonumber
  participant C as Management client (device)
  participant W as Management server
  C->>W: PUT /api/v1/profile/{workloadTargetId} (report capabilities)
  W-->>C: 201 (first time) / 200 (replaced)
  loop Every polling interval (no communication at all during downtime)
    C->>W: GET /api/v1/x-margo-demo-extensions/client-config (ETag)
    W-->>C: 200 settings / 304 no change
    opt Only within the polling period
      C->>W: GET /api/v1/deployments (If-None-Match)
      W-->>C: 200 State Manifest / 304 no change
    end
    C->>W: POST /api/v1/deployments/{id}/status (if anything changed)
  end
```

The device first reports its Profile, then contacts the management server at every polling interval. It checks the State Manifest only within the configured time windows. During downtime, it does not communicate at all.

The `client-config` the device fetches along the way is a vendor extension of this demo. It delivers the polling interval, downtime, child devices, data export, and certificate renewal requests to the device. It also uses ETag, so only a 304 is returned when nothing has changed.

### Profiles in flightctl mode

Devices in flightctl mode have no management client, so there is no one to report the Profile. Instead, the Gateway's flightctl adapter reads flightctl's device information (`status.systemInfo`) every 10 seconds and builds the Profile. The format is the same as what is reported with `PUT /api/v1/profile/{workloadTargetId}`, and placement is decided from this content.

The following table shows which flightctl information each Profile field is built from. Refer to it when placement constraints do not match as expected.

| Profile field | Source flightctl information |
|---|---|
| Nameplate (`x-margo-demo/nameplate`, a field of this Playground) | `biosVendor`, `productName`, `productSerial` (or `productUuid` if absent) |
| CPU | `architecture`, the larger of `cpuCores` and `cpuProcessors` |
| Memory | Device owner's custom information `margoMemoryAvailableGiB` (or `memoryTotalKb` if absent) |
| Storage | Device owner's custom information `margoStorageAvailableGiB` |
| Interfaces | `netInterfaceDefault` |
| Services (`otelCollector` in `x-margo-demo/services`, a field of this Playground) | Whether the flightctl application `margo-otel-collector` is Running |
| Deployment methods | Compose is always supported. Devices labeled `margo.org/k8s=true` also support Helm |

The host name, kernel, OS, addresses, and agent version go into the Profile extension `x-margo-demo-extensions.host`. The agent name is `flightctl-agent (via Margo Gateway adapter)`. For the agent settings that make it report the custom information, see [Installing in flightctl mode](../installing/installing-flightctl-mode.en.md#flightctl-agent-configuration-device-owner).
