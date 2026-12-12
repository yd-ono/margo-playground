[日本語](zero-touch-onboarding.md) | **English**

# Adding devices with zero-touch onboarding

Suppose you are bringing 100 new devices into a factory. Logging in to each one and running a per-device bootstrap script is hard work, and there may be no one on site who can do it anyway. Zero-touch onboarding adds a device to the fleet just by powering it on. Nobody on site logs in to the device, and no per-device script is handed out.

This document is for operators who want to add many devices with little effort. By the end, you will understand how zero-touch onboarding works and where it meets the Margo specification, and you will be able to try it with the UI, a real machine (VM), the simulator, and the API. Note that zero-touch onboarding is available only in standalone mode and is an extension specific to this demo (a vendor extension).

## The idea

Zero-touch onboarding needs only two things on the device: the factory certificate (Initial Device Identifier) that the manufacturer installs at the factory, and a software image shared by all devices. The image contains no per-device name or token, so you can burn the same image onto every device.

How, then, does the management server (Workload Fleet Manager, the side that distributes applications) tell that "this is my device"? The key is the factory certificate. Three parties are involved.

- The device manufacturer installs a factory certificate in each device at the factory. The manufacturer's CA issues the factory certificate, and its subject contains the serial number.
- The operator (plant operator) trusts the manufacturer's CA on the management server and claims the serial numbers of the devices they bought. Each claim carries the device's name on the management server (client ID), its role, and labels (`site`, `line`, and so on).
- When powered on, the device presents its factory certificate as a TLS client certificate and sends a certificate signing request to `POST /enroll/v1/svid`. It sends no enrollment token.

In other words, the management server accepts only "devices that hold a certificate from a trusted manufacturer and identify themselves with a claimed serial number". It is like verifying a buyer by matching the product warranty issued by the manufacturer against the purchase record the buyer registered in advance.

## Relation to the Margo specification

The Margo identity and authorization framework (Margo Identity and Authorization Framework) defines two ways to acquire a certificate: installed and enrolled ([Acquisition Modes](https://docs.margo.org/specification/identity/credential-provisioning/#acquisition-modes)). However, how the very first input reaches the device before that (the bootstrap layer) is assumed to come from the operator's distribution channel or to be built into the image ([Identity Layers (informative)](https://docs.margo.org/specification/identity/credential-provisioning/#identity-layers-informative)). Automatic onboarding with a certificate the manufacturer installs at the factory (FDO, BRSKI, and so on) is explicitly marked as "not yet specified".

This demo fills that gap in its own way. It builds on the specification's enrolled mode (sending a certificate signing request to `POST /enroll/v1/svid`). Issuing the identity certificate (SPIFFE Verifiable Identity Document, the device's proof of identity), the accepted-client policy, and the use of the Workload Management API are the same as in normal registration.

The following table shows where each stage of zero-touch onboarding sits in the specification.

| Stage | Implementation in this demo | Position in the specification |
|---|---|---|
| The certificate the manufacturer installs at the factory (factory certificate) | `margo-gateway factory`, `deploy/70-ztp-device.sh`, the simulator | Outside the specification (bootstrap layer, not specified) |
| Acceptance by the operator (trusting the manufacturer and claiming devices) | `/wfm/v1/ztp/*`, "Zero-touch onboarding" in the UI | Outside the specification (a management server feature) |
| Obtaining the identity certificate | `POST /enroll/v1/svid` (presenting the factory certificate as the TLS client certificate) | The certificate signing request exchange in enrolled mode ([issuance by certificate signing request](https://docs.margo.org/specification/identity/credential-provisioning/#issuance-by-csr)). The authentication method (factory certificate) is a vendor extension |
| Subsequent communication and identity certificate renewal | Workload Management API (mutual TLS), renewal with the identity certificate | As specified |

The only custom part is authenticating the very first request with the factory certificate. Once the device has its identity certificate, it is no different from any other Margo device.

## The "Zero-touch onboarding" screen in the UI

You work from "Zero-touch onboarding" in the menu (`#/onboarding`). This section explains the screen from top to bottom.

"Unclaimed devices" lists requests from devices that have no claim. It shows the serial number, the manufacturer, and the last attempt. To accept a device, enter the "Client id", `site`, and `line`, then click "Claim". If you leave the name empty, it becomes `dev-<serial number>`.

"Trusted manufacturers" lists the CAs of trusted manufacturers and has an "auto-claim" switch. To add a new manufacturer, paste its PEM under "Add a manufacturer CA" and click "Trust".

"Generic device image script" lets you download the script from `GET /wfm/v1/ztp/image`. It is the same for every device and contains no token or name.

"Device simulator (scale)" lets you add simulated devices and "Remove all" of them, and shows the count in each state (onboarded, waiting, booting, error).

"Claims" is the list of claims. It shows the serial number, name, labels, state (`claimed` / `onboarded`), and who made the claim (`operator` / `auto`). Click "Remove" to delete a claim. Removing a claim leaves the record and identity certificate of an already onboarded device untouched. To take that device out, "Decommission" it on the "Devices" screen.

## Trying it with a real machine (VM)

`deploy/70-ztp-device.sh` plays the three roles of manufacturer, operator, and device in turn, and adds the VM `edge-03` (Fedora 44, `192.168.150.13`) through zero-touch onboarding. Depending on whether you claim the device first, you can show it in two ways.

```bash
deploy/70-ztp-device.sh                                  # Boot without a claim and accept it in the UI
deploy/70-ztp-device.sh --claim --site Tokyo --line test-line   # Claim first, then boot
```

The script proceeds in the following order.

1. In the manufacturer's role, it creates the CA of the manufacturer "Northstar Industrial Devices" in `.state/factory/northstar` (reusing it from the second run on). It then issues a factory certificate with the serial number `NS-EC300-<6 hex digits>`.
2. In the operator's role, it trusts the manufacturer's CA on the management server. With `--claim`, it claims that serial number with the name `edge-03` and the labels `site` (default `Tokyo`) and `line`.
3. For the shared image, it combines the shared script from `GET /wfm/v1/ztp/image` with the factory certificate to create the first-boot script `.state/vms/edge-03-firstboot.sh`.
4. In the role of powering on, it creates the VM with `deploy/50-edge-vms.sh edge-03`. The first-boot script runs at the end of cloud-init, and the Margo management client onboards itself.

With `--claim`, onboarding finishes automatically. Without it, `NS-EC300-...` appears under "Unclaimed devices". Enter a name (for example, `edge-03`), `site`, and `line`, then click "Claim"; onboarding finishes within tens of seconds and the device appears in the device list.

There are a few things to keep in mind. This script works only in standalone mode. It also runs only when `margo-edge-03` does not exist yet. To recreate it, delete the VM first (`deploy/uninstall.sh --vms`, or `sudo virsh destroy margo-edge-03` followed by `sudo virsh undefine margo-edge-03 --remove-all-storage`).

Every run issues a new serial number. The `clientId` in the device's `/etc/margo/client.yaml` stays empty, and the management server decides the name.

## Trying it at scale with the simulator

To experience a scale of hundreds of devices, use the device simulator.

1. Under "Device simulator (scale)" on "Zero-touch onboarding", enter the count, site (`site`), and line (`line`).
2. Click "Claim and power on". The simulated devices onboard through zero-touch onboarding.

Each simulated device uses the certificate issuing service and the Workload Management API as a real Margo management client. For details, see [Managing fleets](managing-fleets.en.md#device-simulator).

## Working with the API

You can do everything the UI does through the API. The following example trusts a manufacturer, claims serial numbers, and checks the state.

```bash
# 1. Trust the manufacturer's CA (the "id" in the response is the manufacturer ID)
python3 -c 'import json,sys; print(json.dumps({"certPem": open(sys.argv[1]).read()}))' ca.crt \
  | curl -s -X POST -H 'Content-Type: application/json' -d @- http://127.0.0.1:8480/wfm/v1/ztp/manufacturers

# 2. Claim serial numbers (for multiple devices, clientPrefix gives names of the form <prefix><serial number>)
curl -s -X POST -H 'Content-Type: application/json' \
  -d '{"manufacturer":"<manufacturer ID>","serials":["SN-0001","SN-0002"],"clientPrefix":"press-","labels":{"site":"Osaka","line":"line-2"}}' \
  http://127.0.0.1:8480/wfm/v1/ztp/claims

# 3. Check the state (manufacturers, claims, unclaimed devices)
curl -s http://127.0.0.1:8480/wfm/v1/ztp
```

For API details, see [Gateway management API](../references/north-api.en.md#zero-touch-onboarding).

## Trying it on your own machine

Machines other than the demo VMs can also onboard through zero-touch onboarding with a factory certificate and the shared image. The machine requirements are the same as in [Provisioning devices](../installing/provisioning-devices.en.md#installing-on-your-own-machine).

1. In the manufacturer's role, create a factory certificate. Use `margo-gateway factory`, which is included in the Gateway image.

   ```bash
   mkdir -p ~/factory
   sudo podman run --rm -v ~/factory:/factory:Z localhost/margo/gateway:1.0.0 \
     factory idevid -dir /factory -name "My Devices" -serial MY-0001 -model "Test Box" -out /factory/devices/MY-0001
   ```

   If `-dir` has no manufacturer CA (`ca.crt`, `ca.key`), one is created. The factory certificate is written to `device.crt` and `device.key` in `-out`.

2. In the operator's role, trust `~/factory/ca.crt` and claim `MY-0001`. Use the API example above or the UI.
3. On the device, place the factory certificate, then run the shared image script as root.

   ```bash
   mkdir -p /etc/margo/idevid && chmod 700 /etc/margo/idevid
   cp device.crt device.key /etc/margo/idevid/ && chmod 600 /etc/margo/idevid/device.key
   curl -fsS http://<host>:8800/wfm/v1/ztp/image | bash
   ```

   For Kubernetes (MicroShift) devices, use `.../ztp/image?k8s=true`.

## What happens behind the scenes

This section follows a device from power-on until it starts using the Workload Management API. The following diagram shows the flow when the device is powered on before it is claimed.

```mermaid
sequenceDiagram
  autonumber
  participant MF as Device manufacturer
  participant OP as Operator (UI / API)
  participant GW as Management server (certificate issuing service)
  participant DV as Device
  MF->>DV: Install the factory certificate and shared image at the factory
  OP->>GW: Trust the manufacturer's CA (POST /wfm/v1/ztp/manufacturers)
  DV->>GW: POST /enroll/v1/svid (factory certificate, certificate signing request, no token)
  GW-->>DV: 403 device-not-claimed
  GW->>GW: Record it under "Unclaimed devices"
  Note over DV: Wait a little and retry the request
  OP->>GW: "Claim" (POST /wfm/v1/ztp/claims)
  DV->>GW: POST /enroll/v1/svid (again)
  GW->>GW: Verify the factory certificate and create the client from the claim
  GW-->>DV: 201 identity certificate chain
  DV->>GW: Report the Profile and check the State Manifest over the Workload Management API (mutual TLS with the identity certificate)
```

Until there is a claim, the device is refused with 403, but it does not give up and keeps retrying. So onboarding finishes with the first request after the operator accepts it. If the claim already exists, steps 4 to 7 do not happen and onboarding finishes with the first request.

Once onboarded, the device learns its own name (client ID) from the SPIFFE ID in its identity certificate. It receives its role from the vendor extension `client-config`. If a fleet policy matches, applications are installed automatically as well ([Managing fleets](managing-fleets.en.md)).

### Certificates accepted as factory certificates

The management server treats a certificate as a factory certificate only if it meets all of the following conditions (`src/internal/gateway/ztp.go`, `identity.go`).

- It is an X.509 certificate without a URI SAN (SPIFFE ID), presented without an enrollment token
- It chains to a trusted manufacturer's CA
- Its extended key usage includes `clientAuth`
- The subject's `serialNumber` contains the serial number

### What an onboarded device gets

The SPIFFE ID of an onboarded device is `spiffe://margo.demo/margo/wfm/flightctl-wfm/client/<client ID>`, the same as with normal registration. The acquisition mode is `enrolled`.

In addition to the labels from the claim, the device gets `margo.org/client-id`, `margo.org/role`, and `margo.org/onboarding=zero-touch`. The manufacturer, serial number, and onboarding time are also kept in `ztp` in the device's record.

### Device state transitions

From the device's point of view, zero-touch onboarding goes through the following states.

```mermaid
stateDiagram-v2
  [*] --> Shipped: Factory certificate installed at the factory
  Shipped --> Unclaimed: Powered on (no claim)
  Shipped --> Onboarded: Powered on (claimed)
  Unclaimed --> Onboarded: Operator clicks "Claim"
  Onboarded --> Unclaimed: Demo reset (discard the identity certificate and request again)
  Onboarded --> Decommissioned: "Decommission" on the "Devices" screen
  Decommissioned --> [*]
```

Unclaimed devices are shown under "Unclaimed devices" on "Zero-touch onboarding", together with the serial number, manufacturer, and last attempt. Onboarded devices are shown on the "Devices" screen with a "zero-touch" tag, and the state of their claim becomes `onboarded`.

## Devices without a claim

Even with a valid factory certificate, a device without a claim is refused with `403` (problem type `device-not-claimed`). Accepting devices on the manufacturer's certificate alone would let in any product from the same manufacturer, no matter who owns it.

The management server records such a request as an unclaimed device. It records the serial number, the manufacturer, the time and number of the last attempts, and the source address. Because the device keeps retrying, once the operator accepts it in the UI, onboarding finishes with the next request.

## Claiming automatically

When there are many devices and even claiming them one by one is a chore, you can turn on "auto-claim" (`autoClaim`) per manufacturer. Devices with a factory certificate from that manufacturer are then accepted without a claim.

The name of an automatically claimed device is `<clientPrefix><serial number>`, lowercased, with every character other than letters, digits, `.`, `-`, and `_` replaced by `-`. Its labels are the manufacturer's `defaultLabels`, and its role is `device`.

Convenient as it is, this removes the protection described in the previous section. Keep in mind that any device from that manufacturer will be accepted, no matter who owns it ([Security considerations](../references/security-guidelines.en.md)).

## Starting over with a demo reset

Clicking "Reset demo" in the top right returns zero-touch onboarded devices to their state before onboarding. Use it when you want to show the claiming step again in a demo. The following diagram shows what the real edge-03 goes through after a reset.

```mermaid
sequenceDiagram
  autonumber
  participant OP as Operator
  participant GW as Management server
  participant DV as Real device (edge-03)
  OP->>GW: "Reset demo"
  GW->>GW: Remove the deployments from the State Manifest
  DV->>GW: Check the State Manifest, remove the applications
  DV->>GW: Report removed
  GW->>GW: Delete the registration and claim (up to 3 minutes)
  DV->>GW: Workload Management API request
  GW-->>DV: Refused because it is not on the accepted-client policy
  DV->>DV: Discard the identity certificate
  DV->>GW: POST /enroll/v1/svid with the factory certificate
  GW-->>DV: 403 device-not-claimed
  Note over GW: Appears under "Unclaimed devices" within tens of seconds
```

For a real device, the management server waits until the applications have been removed before deleting the registration and the claim (up to 3 minutes). The removed device discards its identity certificate on its own and requests onboarding again with its factory certificate. That is why it reappears under "Unclaimed devices" within tens of seconds. There is no need to recreate the VM.

Simulated devices are all deleted immediately by the reset.

## In flightctl mode

Flightctl mode is a setup that makes existing software (flightctl) conform to the Margo specification. The devices have no Margo management client, so zero-touch onboarding is not available. The API responds as follows.

- `GET /wfm/v1/ztp` returns `"available": false`.
- `GET /wfm/v1/ztp/image` and adding devices to the simulator return `409`.
- Onboarding with a factory certificate returns `409` (`not-supported`).

To add devices without manual steps in flightctl mode, use auto-approval under "Enrollment" in "Management server settings". Enrollment requests from the flightctl agent are then accepted automatically.

## Related documents

- [Managing fleets](managing-fleets.en.md)
- [Experiencing the user stories](user-stories.en.md)
- [Certificate architecture](../references/certificate-architecture.en.md#manufacturer-ca-and-factory-certificates-zero-touch-onboarding)
- [Design of zero-touch onboarding and fleet management](../../developer/architecture/zero-touch-and-fleet.en.md)
