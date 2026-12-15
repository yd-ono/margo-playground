[日本語](provisioning-devices.md) | **English**

# Provisioning devices

This chapter explains how to install the Margo management client on a device in standalone mode.
It is for you if you want to add machines other than the demo VMs, or if you want to know what `deploy/up.sh` does behind the scenes.

First, a premise: preparing a device is outside the scope of the Margo specification. Installing software on it is the device owner's job.
To save the owner some work, this demo's management server (Workload Fleet Manager) issues an "install script". Run it on a device, and the client is installed and starts running.

When you finish reading, you will understand how the four ways of adding a device differ, and you will be able to add devices using the one that fits your situation.

> **Flightctl mode does not use this procedure.** No Margo management client is installed on the devices; only the flightctl agent runs there.
> You add a device by approving the flightctl agent's enrollment request, and the Gateway's flightctl adapter plays the role of the management client (Workload Fleet Manager Client) ([Installing in flightctl mode](installing-flightctl-mode.en.md)).
> In any mode other than standalone, the registration and script APIs return 409.

## Choosing a method

There are four ways to add a device. Which one you pick depends on the kind of device you want to add.
The following diagram shows how to choose.

```mermaid
flowchart TB
  Q{"Which device are you adding?"}
  Q -->|"Demo VMs (edge-01, edge-02, gw-01)"| A["Install on all demo VMs at once<br/>deploy/60-standalone-devices.sh"]
  Q -->|"One at a time, by yourself"| B["Register from the UI<br/>issue the script and run it"]
  Q -->|"Another machine on the same network"| C["Install on your own machine<br/>meet the conditions, then follow B"]
  Q -->|"Just by powering it on"| D["Add with zero-touch onboarding<br/>deploy/70-ztp-device.sh"]
```

The first three all use the same install script. The only difference is who runs it, and where.
The script contains an enrollment token that can be used only once.

- [Registering from the UI](#registering-from-the-ui): you register devices yourself, one at a time.
- [Installing on all demo VMs at once](#installing-on-all-demo-vms-at-once): installs on the VMs created by `deploy/up.sh`. This runs automatically during the build.
- [Installing on your own machine](#installing-on-your-own-machine): installs on a machine other than the demo VMs.

Only the fourth, [Adding with zero-touch onboarding](#adding-with-zero-touch-onboarding), works differently.
It is an extension specific to this demo that registers the device automatically with its factory certificate (Initial Device Identifier, a certificate the manufacturer installs at the factory), and it does not use an enrollment token.

## What the install script contains

Before you run the script, it is reassuring to know what it will put on the device.
You can fetch the script with `GET /wfm/v1/clients/{id}/bootstrap`; it is a bash script. When run as root, it places the following.

This table lists the files placed on the device. Use it as a guide when you inspect a device.

| What | Path | Contents |
|---|---|---|
| Client configuration | `/etc/margo/client.yaml` | URLs of the Workload Management API and the certificate issuing service (Margo Identity Service), the trust domain, where certificates are stored, and the acquisition mode `enrolled` |
| Initial trust anchor | `/etc/margo/initial-trust.pem` | The CA used to verify the TLS of the certificate issuing service and the registry ([Initial-Trust Anchors and Pins](https://docs.margo.org/specification/identity/credential-provisioning/#initial-trust-anchors-and-pins)) |
| Static trust bundle | `/etc/margo/trust-bundle.json` | The SPIFFE bundle used for the first connection ([Trust Material](https://docs.margo.org/specification/identity/credential-provisioning/#trust-material)) |
| Enrollment token | `/etc/margo/enrollment-token` (0600) | A one-time permission to enroll. Deleted after use |
| Collector configuration | `/var/lib/margo/otel/otel-collector.yaml` | Not overwritten if it already exists |
| OTLP endpoint | `/etc/containers/containers.conf.d/50-margo-otel.conf` | Puts the OTLP environment variables into every container on the device |
| Quadlet unit | `/etc/containers/systemd/margo-wfm-client.container` | The Margo management client (`Pull=newer`, with the auto-update label) |
| Quadlet unit | `/etc/containers/systemd/margo-otel-collector.container` | The OpenTelemetry collector |

Once the files are in place, the script enables `podman.socket` and `podman-restart.service` and starts the two services.
On Kubernetes (MicroShift) devices, it also hands the client a kubeconfig (`/var/lib/microshift/resources/kubeadmin/kubeconfig`).

> **Caution**: The script contains an enrollment token that can be used only once. Discard the script after running it.
> Each time you fetch the script, a new token is issued and the old one stops working.

### What the client does once it starts

Starting with no certificate at all, the client works its way on its own to the point where it can talk to the management server over mutual TLS.
The following diagram shows the sequence.

```mermaid
sequenceDiagram
  participant CL as "Management client (device)"
  participant IS as "Certificate issuing service (:9443)"
  participant WM as "Workload Management API (192.168.150.2:443)"
  CL->>IS: Fetch discovery (/.well-known/margo)
  CL->>IS: Fetch the SPIFFE bundle
  Note over CL: Generate an ECDSA P-256 key on the device<br/>(the key never leaves it)
  CL->>IS: Certificate signing request and enrollment token (POST /enroll/v1/svid)
  IS-->>CL: Identity certificate (X.509)
  CL->>WM: Report the Profile (mutual TLS)
  loop Periodically
    CL->>WM: Check the State Manifest
  end
```

The flow has three main stages.

1. Using the initial trust anchor, the client fetches the connection information (discovery, `/.well-known/margo`) and the SPIFFE bundle from the certificate issuing service ([Discovery Document Endpoint](https://docs.margo.org/specification/identity/trust-bundle-and-discovery/#discovery-document-endpoint), [Trust Bundle Retrieval Endpoint](https://docs.margo.org/specification/identity/trust-bundle-and-discovery/#trust-bundle-retrieval-endpoint)).
2. It generates an ECDSA P-256 key on the device, sends a certificate signing request together with the enrollment token to `POST /enroll/v1/svid`, and receives an identity certificate (SPIFFE Verifiable Identity Document). This is the enrolled mode defined by the Margo identity and authorization framework (Margo Identity and Authorization Framework) ([Acquisition Modes](https://docs.margo.org/specification/identity/credential-provisioning/#acquisition-modes), [Issuance by certificate signing request](https://docs.margo.org/specification/identity/credential-provisioning/#issuance-by-csr)).
3. It reports the device capabilities ([Profile](https://docs.margo.org/specification/margo-management-interface/profiles/)) and starts checking the State Manifest ([State Manifest](https://docs.margo.org/specification/margo-management-interface/desired-state/#endpoints-state-manifest), the list of the device's ApplicationDeployments) periodically.

What matters in the second stage is that the private key never leaves the device. The management server receives only the signing request, so there is no risk of the key leaking along the way.

## Registering from the UI

The most basic method is to register one device in the UI and run the issued script yourself.
Follow these steps.

1. On the "Devices" page, open "Register device".

2. Fill in the following fields in the form and click "Register and issue the bootstrap".

   - "Client ID": the device's name within the management server. It becomes the last part of the SPIFFE ID `spiffe://margo.demo/margo/wfm/flightctl-wfm/client/<ID>` ([Workload Fleet Manager Client identity](https://docs.margo.org/specification/identity/wfm-identity-profile/#wfm-client-identity)).
   - "Role": choose `device` if the device runs apps. Choose `gateway` for a [see-thru gateway](https://docs.margo.org/specification/margo-management-interface/profiles/#see-thru-gateways) that delivers apps to the equipment behind it.
   - "has Kubernetes (MicroShift)": check this if the device has Kubernetes, such as MicroShift.
   - "Maintenance address (optional)": the address used for SSH connections from the terminal. If you leave it empty, the address the client reports is used.

   At this point, the device is added to the accepted-client list. Nothing has been installed on the device yet.

3. Download the script from the link shown, and run it on the device as root.

   ```bash
   curl -fsS http://<host>:8800/wfm/v1/clients/<ID>/bootstrap | ssh root@<device> bash
   ```

   If all goes well, the client receives its certificate, and the device's Profile appears on the "Devices" page.
   If it does not appear, check `systemctl status margo-wfm-client` on the device.
   If the enrollment token has already been used, fetch the script again and rerun it.

You can do the same thing through the API.
The first command registers the device, and the second saves the script to a file.

```bash
curl -s -X POST -H 'Content-Type: application/json' \
  -d '{"clientId":"edge-03","role":"device","k8s":false,"address":"192.168.150.13"}' \
  http://127.0.0.1:8480/wfm/v1/clients
curl -s http://127.0.0.1:8480/wfm/v1/clients/edge-03/bootstrap -o margo-bootstrap-edge-03.sh
```

## Installing on all demo VMs at once

For the demo VMs (edge-01, edge-02 and gw-01), you do not have to go through the steps above one device at a time.
`deploy/60-standalone-devices.sh` does the same thing automatically over SSH. It also runs automatically at the end of `deploy/up.sh`.

You can change the target with arguments.

```bash
deploy/60-standalone-devices.sh            # All three VMs
deploy/60-standalone-devices.sh edge-02    # Only the specified VM
deploy/60-standalone-devices.sh --update   # Restart the client to pick up a new image
```

Inside the script, each VM is processed in this order:

1. Wait until podman and `podman.socket` are usable on the VM and cloud-init has finished.
2. Check that no flightctl agent is running on the VM. If one is, abort. In that case, run `deploy/uninstall.sh --mode flightctl` first.
3. Register the device and run the install script over SSH.
4. Wait until each device's Profile and host information arrive.

The check in step 2 exists because installing the Margo client while leftovers of flightctl mode remain would leave two management programs fighting over one device.

## Installing on your own machine

You can add machines other than the demo VMs as devices too.
There are, however, conditions for the client to run and to reach the management server. Meet the following conditions, then follow the steps in [Registering from the UI](#registering-from-the-ui).

The first is the runtime environment. You must be able to run as root, and `podman` and systemd (podman 4.4 or later, with Quadlet support) must be installed.

The second is the network. The machine must be able to reach the Workload Management API (`192.168.150.2:443`), the certificate issuing service (`192.168.150.1:9443`) and the registry (`192.168.150.1:5050`).
By default, all of these are addresses on the edge bridge `virbr-margo`. In practice, then, what you can add are VMs connected to the same libvirt network.

The third is that the machine trusts the registry's CA. Without that, it cannot pull container images.
This CA is the same as `/etc/margo/initial-trust.pem`, which the script places.

The fourth is the runtime for the apps. Compose apps need `podman-compose`, and Helm apps need Kubernetes.

Set up the third condition as follows, after running the script.
Place the CA in the container certificate directory and restart the services.

```bash
mkdir -p /etc/containers/certs.d/192.168.150.1:5050
cp /etc/margo/initial-trust.pem /etc/containers/certs.d/192.168.150.1:5050/ca.crt
systemctl restart margo-wfm-client margo-otel-collector
```

## Adding with zero-touch onboarding

With the methods so far, you had to hand out a script to each device. As the number of devices grows, that becomes a lot of work.
Zero-touch onboarding adds a device just by powering it on. It is an extension specific to this demo.

It uses the factory certificate that the device manufacturer installed at the factory, together with a software image shared by all devices.
All the operator has to do is trust the manufacturer on the management server and accept the serial numbers.

In fact, the Margo identity and authorization framework does not yet define how to derive what is needed for enrollment from a certificate installed by the manufacturer (FDO, BRSKI and so on) ([Identity Layers](https://docs.margo.org/specification/identity/credential-provisioning/#identity-layers-informative)).
This demo fills that gap in its own way.

The following diagram shows what the manufacturer, the operator and the device each do, and in what order.

```mermaid
sequenceDiagram
  participant Mfr as Device manufacturer
  participant Op as "Plant operator (management server)"
  participant Dev as "Device (ztp-01)"
  Mfr->>Dev: Install the factory certificate and the shared image at the factory
  Op->>Op: Trust the manufacturer's CA
  opt With --claim
    Op->>Op: Reserve acceptance of the serial number (name, labels)
  end
  Dev->>Op: Power on and present the factory certificate to the certificate issuing service
  Note over Op: Without a reservation it shows up as not yet accepted, so accept it in the UI
  Op-->>Dev: Identity certificate and name
  Dev->>Op: Report the Profile and start running
```

The thing to take away from the diagram is that the acceptance reservation can come either before or after.
Without a reservation, the device appears as waiting to be accepted, and the operator accepts it in the UI.

In this demo, you can try this flow with container devices. A container device is a bootc operating system image started as a podman container, and it works in either mode.
Add one with "Add container devices" under "Zero-touch onboarding" in the UI, or run the following commands. Creating it without a reservation lets you show the operator accepting it in the UI.

```bash
deploy/70-ztp-device.sh                                  # create without a reservation
deploy/70-ztp-device.sh --claim --site Tokyo --line test-line   # reserve first, then create
```

To try the flow with a virtual machine, add `--vm`. It creates a VM called edge-03 (standalone mode only).

You fetch the shared image's script with `GET /wfm/v1/ztp/image`.
Its contents are almost the same as in [What the install script contains](#what-the-install-script-contains) above, but three things differ so that every device can use the same image.

First, it contains no enrollment token.
Second, `clientId` in `client.yaml` is empty. The device receives its name from the management server when it enrolls.
Third, the factory certificate is placed at `/etc/margo/idevid/device.crt` and `device.key`.

For details of how it works and the procedure, see [Adding devices with zero-touch onboarding](../using/zero-touch-onboarding.en.md).

## Removing a device

To remove a device you no longer use, click "Decommission" in the device details in the UI. Through the API, call `DELETE /wfm/v1/clients/{id}`.

Decommissioning removes the device from the accepted-client list and deletes its deployment records. From then on, requests from that device get 403.
The client and apps on the device remain, however. To remove those as well, use the procedure in [Switching modes and uninstalling](switching-modes-and-uninstalling.en.md).
