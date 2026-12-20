[日本語](north-api.md) | **English**

# Northbound REST API reference (/wfm/v1)

This document is the reference for `/wfm/v1/*`, the REST API that the Margo Gateway exposes for the management console. It is written for readers who want to know what happens behind the UI, and for those who want to drive the demo from `curl` or scripts.

The management server (Workload Fleet Manager) is the management side that distributes apps. This API is how operators control that management server. It is not an API defined by the Margo specification; it is a management API specific to this demo. Even so, most of the documents it exchanges are Margo documents themselves, such as the application description (`margo.yaml`) and the ApplicationDeployment (the deployment instruction for one app).

Its callers are the UI (in the browser), the deploy scripts, and operators using `curl`. Devices use different APIs: Margo's Workload Management API and the certificate issuing service (Margo Identity Service) (see [Workload Management API and certificate issuing service](wm-api.en.md)). The implementation is in `src/internal/gateway/north.go`, where `northHandler` collects the routes. The handlers themselves live in `standalone.go`, `deployments.go`, `playground.go`, `demo.go`, `console.go`, `conformance.go`, `ztp.go`, `fleet.go`, and `simulator.go`.

## Overview

The diagram below shows who calls the northbound REST API and what it connects to.

```mermaid
flowchart LR
  user["Operator's browser"] -->|"http :8800"| ui["UI (nginx)<br/>margo-ui"]
  script["deploy/*.sh or curl"] -->|"http 127.0.0.1:8480"| north
  ui -->|"proxies /wfm/"| north["Northbound REST<br/>/wfm/v1 (:8080)"]
  subgraph gw["margo-gateway"]
    north --> store[("state.json<br/>catalog, devices, deployments")]
    north --> wm["Workload Management API and certificate issuing service<br/>(for devices)"]
  end
  north -->|"pull and publish"| reg["Registry<br/>margo-registry"]
  north -->|"proxies PromQL"| prom["Prometheus"]
  north -->|"flightctl mode only"| fctl["flightctl API"]
  north -->|"standalone mode only"| sim["Device simulator"]
```

Whether a request comes from the browser or a script, it ends up at the same `/wfm/v1`. The northbound REST API saves state in `state.json` and delivers the results to devices through the Workload Management API. Depending on the mode, the service it calls behind the scenes is either the flightctl API or the device simulator.

This document groups the API along the order of your work. It starts with management server information and settings, then covers the registry and catalog, which bring apps into the catalog. Next come devices and clients, zero-touch onboarding, and fleets, which add devices. After that come deployments, the API playground, identity, and monitoring and operations. Paths in the tables omit the leading `/wfm/v1`.

## Endpoint and common conventions

The northbound REST API listens on `:8080` of the `margo-gateway` container over plain HTTP. From the host, call it at `http://127.0.0.1:8480/wfm/v1/...`. Through the UI, use `http://<host>:8800/wfm/v1/...`; nginx proxies the request to `margo-gateway:8080`.

There is no authentication (the [security guidelines](security-guidelines.en.md) explain why and what to watch out for). Requests and responses are JSON. Exceptions are noted in each endpoint's description.

On error, you get JSON in the following form.

```json
{"error": "message", "errors": [{"field": "...", "message": "..."}]}
```

Status codes mean the same thing on every endpoint.

- `400`: the JSON is malformed, or a required field is missing
- `404`: the target does not exist
- `409`: the state conflicts. You also get this when you call a flightctl-only operation in standalone mode
- `422`: a semantic error (validation error, placement constraints not met, and so on)
- `500`: internal error
- `502`: a call to flightctl failed (`"error": "flightctl: ..."`), or the metrics backend is unreachable

## Management server information and settings

These APIs let you check the management server itself. Use them to confirm connectivity or to find out which mode is currently running.

`GET /wfm/v1/info` returns basic information about the management server. `GET /wfm/v1/overview` returns aggregate counts: the number of apps, active clients, deployment targets, deployments and their counts by state, plus the settings. Read the global settings (`GlobalSettings`) with `GET /wfm/v1/settings` and update them with `PUT /wfm/v1/settings`. `PUT` overwrites only the fields you send. All of these return `200` on success.

For example, fetching the basic information from the host looks like this (standalone mode).

```console
curl -s http://127.0.0.1:8480/wfm/v1/info
```

```json
{
  "specification": "Margo pre-draft (Preview Release 4: Workload Management API 1.0.0-rc.4, Trust Bundle API 1.0.0-rc.4)",
  "trustDomain": "margo.demo",
  "wfmId": "flightctl-wfm",
  "wfmSpiffeId": "spiffe://margo.demo/margo/wfm/flightctl-wfm",
  "wfmEndpoint": "https://192.168.150.2:443",
  "discoveryUrl": "https://192.168.150.1:9443/.well-known/margo",
  "registry": "192.168.150.1:5050",
  "mode": "standalone",
  "southbound": "",
  "flightctlAgent": "https://192.168.150.1:7443",
  "centralOtlp": "http://192.168.150.1:4318"
}
```

`mode` is `standalone` or `flightctl`. In flightctl mode, `southbound` holds the URL of the flightctl API. The `GlobalSettings` fields are listed in the [configuration reference](configuration.en.md#globalsettings).

## Registry and catalog

These APIs bring application packages that app developers have published into the management server's catalog. In Margo, packages live in an application registry ([Application Registry](https://docs.margo.org/specification/applications/application-registry/#overview-of-api-endpoints)). The management server pulls them from there and adds them to the list of deployable apps.

The flow is "publish → register in the catalog → evaluate whether it fits the devices". The table below lists the APIs used in this flow.

| Method | Path | Purpose | Main responses |
|---|---|---|---|
| `GET` | `/registry/repositories` | Lists repositories in the registry, with their kind (`application`, `compose-component`, `helm-chart`, `container-image`, `unknown`), tags, and whether they are registered | `200` |
| `POST` | `/registry/publish` | Publishes an application package to the registry (multipart) | `201`, `400`, `422` |
| `GET` | `/catalog` | Lists packages registered in the catalog | `200` |
| `POST` | `/catalog` | Registers a repository in the catalog | `201`, `422` |
| `GET` | `/catalog/{repo...}` | Details of a registered package (all versions, application description, resources) | `200`, `404` |
| `DELETE` | `/catalog/{repo...}` | Removes a registration from the catalog | `204`, `409` (active deployments exist) |
| `GET` | `/resources/{digest}` | A package resource (icon, description, license, release notes). `?type=<media type>` sets the `Content-Type` | `200`, `404` |
| `POST` | `/evaluate` | Evaluates every deployment profile of an app version against every deployment target that has reported | `200` |

Send `POST /registry/publish` as a multipart form. `repository` is required, and the file field `description` carries `margo.yaml` (also required). Any other files are treated as resources. On success you get `201` and `{"repository","tag","manifestDigest"}`; if validation fails, you get `422`.

To register in the catalog, you send just one repository name. The Gateway pulls the package from the registry, validates it, and returns `201` on success. If pulling or validation fails, it returns `422`. For the sample Hello World, you can register it like this.

```console
curl -s -X POST http://127.0.0.1:8480/wfm/v1/catalog \
  -H 'Content-Type: application/json' \
  -d '{"repository": "margo/apps/hello-world"}'
```

Send `{"repository": "...", "version": "..."}` to `POST /evaluate`. The response is an array of `{clientId, workloadTargetId, parent, isGateway, results}`, one per deployment target. `results` holds the placement evaluation for each profile ID. Profiles without an ID are shown by number, such as `#0`.

To learn how to build packages, see [Building application packages](../building/building-application-packages.en.md).

## Devices and clients

These APIs add devices to the management server and look after them afterwards. The component on a device that talks to the management server is called the management client (Workload Fleet Manager Client), and the northbound REST API treats each device as a "client".

Which APIs you can use depends clearly on the mode. Standalone mode is the reference setup that fully reproduces the Margo specification, and devices run the Margo management client. Flightctl mode is a setup that makes existing software (flightctl) conform to the Margo specification, and devices run only the flightctl agent. That is why the table below has a "Mode" column showing where each API is available.

| Method | Path | Purpose | Main responses | Mode |
|---|---|---|---|---|
| `GET` | `/devices` | Lists management clients (deployment targets, settings, identity certificate expiry, host information, flightctl status, `registeredInOtherMode`, and so on) | `200` | Both |
| `GET` | `/enrollments` | Lists flightctl EnrollmentRequests | `200` (always an empty array in standalone) | flightctl |
| `POST` | `/enrollments/{name}/approve` | Approves an enrollment request and adds it to the accepted-client policy | `200`, `422`, `409` (standalone) | flightctl |
| `POST` | `/enrollments/{name}/reject` | Rejects an enrollment request | `204`, `409` (standalone) | flightctl |
| `POST` | `/clients` | Registers a device (adds it to the accepted-client policy) | `200`, `422`, `409` (flightctl) | standalone |
| `GET` | `/clients/{id}/bootstrap` | Bootstrap script for the device | `200`, `404`, `409` (flightctl) | standalone |
| `GET` | `/clients/{id}` | Client details, the current State Manifest, and the flightctl device | `200`, `404` | Both |
| `PUT` | `/clients/{id}/settings` | Updates client settings (polling, downtime, child devices, and so on) | `200`, `422`, `409` (flightctl devices) | standalone |
| `POST` | `/clients/{id}/{action}` | Operations on a client ([table below](#post-wfmv1clientsidaction)) | `200`, `201`, `404`, `409`, `422` | Both (some restrictions) |
| `DELETE` | `/clients/{id}` | Deletes the client relationship and the records of its deployment targets and deployments. In flightctl mode, also decommissions the flightctl device | `204`, `404` | Both |
| `GET` | `/clients/{id}/console` | The device's terminal (WebSocket) | `101`, `404`, `409` | Both (different mechanisms) |
| `PUT` | `/clients/{id}/labels` | Replaces user labels (`site`, `line`, and so on) | `200`, `404` | Both |
| `GET` | `/provisioning/agent-config` | Enrollment configuration for the flightctl agent (YAML) | `200`, `400`, `409` (standalone) | flightctl |

`registeredInOtherMode` in `GET /devices` is set only on a device that is not registered in the running mode, and names the mode it was registered in (`standalone` or `flightctl`). In flightctl mode these are devices without a flightctl device; in standalone mode, devices that only have a flightctl device. Such a device is not a policy target and does not appear in the results of `POST /evaluate`. Creating a deployment for it returns `409`.

How you add a device also differs by mode. The diagram below shows the order of API calls in each mode.

```mermaid
flowchart TB
  subgraph sa["standalone mode"]
    a1["POST /clients<br/>(add to accepted-client policy)"] --> a2["GET /clients/{id}/bootstrap<br/>(contains a one-time enrollment token)"]
    a2 --> a3["Run the script on the device"]
    a3 --> a4["The management client gets an identity certificate from the certificate issuing service<br/>and reports its Profile through the Workload Management API"]
  end
  subgraph fc["flightctl mode"]
    b1["GET /provisioning/agent-config"] --> b2["The flightctl agent requests enrollment"]
    b2 --> b3["POST /enrollments/{name}/approve"]
    b3 --> b4["The Gateway's flightctl adapter<br/>builds the Profile from flightctl's state"]
  end
```

In standalone mode, the operator registers the device first, and the device then fetches its own identity certificate (SPIFFE Verifiable Identity Document). In flightctl mode, by contrast, the operator approves the device's request. The Gateway builds the device capabilities (Profile) on the device's behalf from flightctl's information.

### POST /wfm/v1/enrollments/{name}/approve (flightctl)

Approves an enrollment request from a flightctl agent and adds the device to the management server's accepted-client policy. Here is an example request.

```json
{"clientId": "edge-01", "labels": {"margo.org/k8s": "true"}}
```

`clientId` is required and may contain only letters, digits, `.`, `-`, and `_`. An invalid name returns `422`. `labels` are labels to put on the flightctl device. A device labeled `margo.org/k8s: "true"` appears in the Profile as able to use Helm.

The labels on the request itself are used as in automatic approval. `margo.org/k8s` and `margo.org/serial` are set again as labels that describe this enrollment. `site` and `line` are initial values: a device approved for the first time gets them as they are, and a device that already has labels of the operator (one approved again after a mode switch, for example) keeps the operator's labels.

Even if you specify `role`, it is always `device` in flightctl mode, because acting as a see-thru gateway requires the Margo management client. For the same reason, approval does not create Margo credentials (SPIFFE ID, identity certificate, enrollment token). The flightctl device identity is used instead.

If the approved flightctl device differs from the previous one, the old deployment target (Profile) is deleted and recreated. The response is `200` with the client record.

### POST /wfm/v1/clients (standalone)

Registers a device with the management server in standalone mode. Registration alone tells the device nothing yet, so you then fetch the bootstrap script and run it on the device.

```console
curl -s -X POST http://127.0.0.1:8480/wfm/v1/clients \
  -H 'Content-Type: application/json' \
  -d '{"clientId": "edge-01", "role": "device", "k8s": false, "address": "192.168.150.11"}'
```

`clientId` is required and follows the same rules as for approval. Any `role` other than `gateway` is treated as `device`. `k8s` says whether the device has Kubernetes (MicroShift) and becomes the label `margo.org/k8s`. `address` is the maintenance address used by the terminal feature and is optional.

The client is registered with the acquisition mode `enrolled`. The labels `margo.org/client-id`, `margo.org/role`, and `margo.org/k8s` are set again. A device registered again under the same name keeps its earlier user labels (`site`, `line`, and so on). The response is `200` with the client record.

### GET /wfm/v1/clients/{id}/bootstrap (standalone)

Returns the shell script to run on a registered device. The response has `Content-Type: text/x-shellscript` and `Cache-Control: no-store`.

Each call issues a new one-time enrollment token and embeds it in the script. The files the script writes on the device are listed in the [configuration reference](configuration.en.md#standalone-mode-created-by-the-bootstrap-script). An unregistered client returns `404`.

In flightctl mode the management server checks the labels of the flightctl devices every 10 seconds and, where they differ from its records, replaces them with the recorded ones (`PATCH /api/v1/devices/{name}`). flightctl gives an approved device the labels of its enrollment request as they are, so a label removed in the management server could otherwise stay on the flightctl side.

### PUT /wfm/v1/clients/{id}/settings

Overwrites the fields you send in the per-device settings `ClientSettings` (see the [configuration reference](configuration.en.md#clientsettings)).

A `pollingIntervalSeconds` below 5 is raised to 5. If `pollingWindows[].start` or `end` is not in `HH:MM` form, you get `422`.

Devices in flightctl mode return `409`. Polling, downtime, and child devices are management client settings, and the flightctl agent follows its own update policy.

### POST /wfm/v1/clients/{id}/{action}

You choose the operation on a client with the last path segment, `action`. Operations you often use while running the demo, such as renewing certificates or retiring a relationship, are collected here. The table below lists the available `action` values.

| `action` | Request body | What it does | Success | flightctl devices |
|---|---|---|---|---|
| `retire` | None | Deactivates the relationship (`status=retired`). The Workload Management API then returns `403` | `200` | Available |
| `reinstate` | None | Reactivates the relationship (`status=active`) | `200` | Available |
| `rotate-svid` | None | Requests renewal of the identity certificate (sets `renewAfter` to the current time) | `200` | `409` |
| `acquisition` | `{"mode": "installed" \| "enrolled"}` | Changes the acquisition mode. Invalid values return `422`. `installed` in standalone returns `409` (there is no delivery channel for the key) | `200` | `409` |
| `reenroll` | None | Issues a new one-time enrollment token and clears the stored certificate chain | `200` | `409` |
| `sign-csr` | `{"csr": "<PEM>"}` | The operator manually signs a certificate signing request. Failures return `422` | `201` with `{chain, serial, spiffeId, notAfter}` | `409` |
| `observability` | `{"export": true \| false}` | Allows or stops telemetry export from the device to the central collector | `200` | Available |

An `action` not in the table returns `404`. Everything except `sign-csr` returns the updated client record.

The operations that return `409` for flightctl-mode devices all involve Margo credentials. Those devices run only the flightctl agent and hold no Margo client credentials. For example, to make edge-01 renew its identity certificate right away, call:

```console
curl -s -X POST http://127.0.0.1:8480/wfm/v1/clients/edge-01/rotate-svid
```

### GET /wfm/v1/clients/{id}/console

The WebSocket between the browser and the UI's terminal screen. The query parameters `cols` (default 120, max 500) and `rows` (default 32, max 200) set the terminal size.

Frames use the `v5.channel.k8s.io` format, where the first byte is the channel number. Connection status is reported in a text frame as JSON: `{"status": "connecting" | "connected" | "error", "message": ...}`.

How the connection is made depends on the mode. In standalone mode, the Gateway connects to the device's `:22` over SSH (user `margo`, key `/ssh/id_ed25519`). Devices whose maintenance address is unknown (such as child devices of a see-thru gateway) return `409`. In flightctl mode, the Gateway proxies flightctl's `/ws/v1/devices/{name}/console`. If there is no flightctl device, you get `409`.

### PUT /wfm/v1/clients/{id}/labels

Puts labels such as `site` and `line` on a device. Labels are used to select targets in fleet policies and per-site settings.

```json
{"site": "Osaka", "line": "line-2"}
```

The labels you send replace all user labels; keys you do not send are removed. Keys starting with `margo.org/` and empty keys are ignored, and existing `margo.org/*` labels are kept. The response is `200` with the full set of labels after replacement. An unregistered client returns `404`.

### GET /wfm/v1/provisioning/agent-config (flightctl)

Generates the enrollment configuration to hand to the flightctl agent. It accepts the query parameters `name` (required), `role`, and `k8s=true`, and returns the configuration with `Content-Type: application/yaml`. `deploy/50-edge-vms.sh`, which creates the edge VMs, uses it. `deploy/container-devices.sh`, which creates container devices, also passes `serial`, `site`, and `line`; they become the enrollment request labels `margo.org/serial`, `site`, and `line`.

## Zero-touch onboarding

Zero-touch onboarding adds a device that received its certificate at the factory to the management server just by powering it on. It is an extension specific to this demo (`ztp.go`). Onboarding with the factory certificate is a standalone mode feature, but claims and container devices also work in flightctl mode. For how to use it, see [Adding devices with zero-touch onboarding](../using/zero-touch-onboarding.en.md).

The operator first trusts the manufacturer's CA, then claims the serial numbers of the devices to accept. The table below lists the APIs for this.

| Method | Path | Purpose | Main responses |
|---|---|---|---|
| `GET` | `/ztp` | Trusted manufacturers, claims, unclaimed devices, and the enrollment URL | `200` |
| `GET` | `/ztp/image` | Script for the software image shared by all devices | `200`, `409` (flightctl) |
| `POST` | `/ztp/manufacturers` | Trusts a manufacturer's CA | `200`, `422` |
| `PUT` | `/ztp/manufacturers/{id}` | Changes a manufacturer's settings (auto-claim, name prefix, default labels) | `200`, `404` |
| `DELETE` | `/ztp/manufacturers/{id}` | Stops trusting a manufacturer | `204` |
| `POST` | `/ztp/claims` | Claims serial numbers | `200`, `422` |
| `DELETE` | `/ztp/claims/{key}` | Deletes a claim and that device's unclaimed-attempt records | `204` |

The `{key}` in `DELETE /ztp/claims/{key}` is `<manufacturer ID>|<serial number>`, URL-encoded (`|` becomes `%7C`). This operation does not delete the records or identity certificate of an already onboarded device.

The diagram below shows the exchange from the operator's preparation to the device receiving its identity certificate.

```mermaid
sequenceDiagram
  autonumber
  participant Op as Operator (UI)
  participant N as Northbound REST
  participant Iss as Certificate issuing service (:9443)
  participant Dev as Device<br/>(with factory certificate)
  Op->>N: POST /ztp/manufacturers (manufacturer CA)
  Op->>N: POST /ztp/claims (serial number and name)
  Dev->>Iss: POST /enroll/v1/svid<br/>presents the factory certificate over TLS and sends a certificate signing request
  alt Claimed (or auto-claim)
    Iss-->>Dev: 201 and the identity certificate chain
    Note over Dev: From now on, uses the Workload Management API with the identity certificate
  else Not claimed
    Iss-->>Dev: 403 device-not-claimed
    Note over N: Recorded as unclaimed (attempts)
  end
```

What the device presents is its factory certificate (Initial Device Identifier, the certificate the manufacturer installs at the factory). The management server checks that its issuer is a trusted manufacturer and that the serial number is claimed. Without a claim, it refuses, but it records the attempt so that the operator can accept the device later in the UI.

### GET /wfm/v1/ztp

Returns the zero-touch onboarding state in one response. You get the trusted manufacturers, the claims, and the unclaimed devices at once.

```json
{"available": true, "manufacturers": [...], "claims": [...], "attempts": [...],
 "enrollmentUrl": "https://192.168.150.1:9443/enroll/v1/svid"}
```

`available` is `true` in standalone mode.

`manufacturers[]` lists the trusted manufacturers. Each entry has `id`, `name`, `certPem`, `autoClaim`, `clientPrefix`, `defaultLabels`, and `addedAt`. `id` is the first 16 hex digits of the CA certificate's SHA-256 fingerprint.

`claims[]` lists the claims. Each entry has `key` (`<manufacturer ID>|<serial number>`), `manufacturer`, `serial`, `clientId`, `role`, `labels`, `source`, `status`, `claimedAt`, and `onboardedAt`. `source` is `operator` or `auto`; `status` is `claimed` or `onboarded`.

`attempts[]` lists attempts from unclaimed devices, newest first. Each entry has `key`, `manufacturer`, `serial`, `subject`, `from` (source address), `first`, `last`, and `count`.

### POST /wfm/v1/ztp/manufacturers

Send a manufacturer's CA certificate to trust the factory certificates that manufacturer issues.

```json
{"certPem": "-----BEGIN CERTIFICATE-----\n...", "name": "Northstar Industrial Devices", "autoClaim": false}
```

If `certPem` is not a CA certificate, you get `422`. If you omit `name`, the certificate's CN is used.

Sending the same CA again overwrites the entry. The time it was added keeps its previous value, and `autoClaim`, `clientPrefix`, and `defaultLabels` keep their previous values if you do not send them. The response is `200` with the manufacturer record.

### PUT /wfm/v1/ztp/manufacturers/{id}

Changes how devices from a manufacturer are accepted. Only the fields you send change; an unknown ID returns `404`.

```json
{"autoClaim": true, "clientPrefix": "ns-", "defaultLabels": {"site": "Tokyo"}}
```

With `autoClaim` set to `true`, devices holding that manufacturer's factory certificate are accepted without a claim. Their name is `<clientPrefix><serial number>`, lowercased, with disallowed characters replaced by `-`. They get `defaultLabels` as labels.

### POST /wfm/v1/ztp/claims

Claims the serial numbers of devices to accept. Once claimed, a device can receive its identity certificate on its first connection.

```json
{"manufacturer": "e7a9ea8226f29bda", "serials": ["NS-EC300-6257BB"], "clientId": "edge-03",
 "role": "device", "labels": {"site": "Tokyo", "line": "test-line"}}
```

`manufacturer` and `serials` are required. `manufacturer` must be the ID of a trusted manufacturer; otherwise you get `422`. `serials` holds one or more serial numbers.

There are two ways to decide the name. For a single device, set the name directly with `clientId`. You cannot combine it with multiple serial numbers, though (`422`). Without `clientId`, `clientPrefix` is used and the name becomes `<clientPrefix><serial number>`.

`role` is `device` (the default) or `gateway`; any other value returns `422`. `labels` are the labels to put on the device.

If a name does not fit the rules for SPIFFE ID segments and device IDs, you also get `422`. Claiming an already onboarded device again under the same name adds the labels you send to that device. The response is `200` with an array of claims.

### GET /wfm/v1/ztp/image

Returns the shell script for a software image that is burned identically onto every device. The response has `Content-Type: text/x-shellscript` and `Cache-Control: no-store`.

Its content has the same shape as `GET /wfm/v1/clients/{id}/bootstrap`. The difference is that it contains no per-device information: there is no enrollment token, and `clientId` in `client.yaml` is empty. Instead, it specifies `idevidCert: /etc/margo/idevid/device.crt` and `idevidKey: /etc/margo/idevid/device.key`. Whether to target Kubernetes is decided by the query parameter `k8s=true`, not by `k8s` at registration.

The factory certificate itself is not in the script, because the manufacturer places it on each device individually.

### Container devices

APIs for buying container devices (devices that run a bootc operating system image as a podman container) and powering them on from the UI (`containerdevices.go`). They work in either mode. Creating a container is the host's job, so the Gateway only drops a request file into `<data>/container-devices/requests/`. The host's `deploy/container-devices.sh` handles the request and writes the result to `inventory.json` ([deploy/container-devices.sh](cli-commands.en.md#deploycontainer-devicessh)).

| Method | Path | Purpose | Main responses |
|---|---|---|---|
| `GET` | `/container-devices` | The container devices, the request state, and the host log | `200` |
| `POST` | `/container-devices` | Buys `{"count", "site", "line", "claim"}` devices and powers them on | `202`, `422`, `503` |
| `DELETE` | `/container-devices/{name}` | Removes one device (`all` for every one) | `202`, `404`, `503` |

The `GET` response is `{"mode", "available", "devices", "max", "status", "pending", "log"}`. `available` is `true` when the host-side helper (`margo-container-devices.path`) is installed. Each element of `devices[]` has `name`, `address`, `serial`, `site`, `line`, `claimed`, `mode`, and `state` (the container state), plus `clientId` and `phase` looked up by the Gateway. `phase` is one of `booting`, `waiting-for-claim`, `waiting-for-approval` (flightctl mode), `onboarded`, and `stopped`.

For `POST`, `count` must be at least 1, and `422` is returned when the total would exceed `max` (10 devices). `site` and `line` accept only characters usable in label values (letters, digits, `.`, `-`, `_`). With `claim: true`, the serial numbers are claimed under the devices' names. Without the host-side helper, `POST` and `DELETE` return `503`.

In flightctl mode, the management server checks flightctl's enrollment requests every 10 seconds. When the label `margo.org/serial` of a request matches the serial number of a claim, it approves the request automatically with the claim's name and labels. The claim's labels and the request labels `site` and `line` are initial values: a device that already has user labels (for example one registered again after a mode switch) keeps them. The same applies to zero-touch onboarding in standalone mode.

### Enrollment at the certificate issuing service (for reference)

For completeness, here are the enrollment responses as seen from the device. The device presents its factory certificate as its TLS client certificate and sends a certificate signing request to the certificate issuing service's `POST /enroll/v1/svid` without an enrollment token (for details, see [Workload Management API and certificate issuing service](wm-api.en.md#post-enrollv1svid)).

When a claim exists (or auto-claim applies), the service adds the client to the accepted-client policy, issues an identity certificate, and returns `201` with the certificate chain. A valid factory certificate without a claim gets `403` `device-not-claimed` and is recorded as unclaimed.

Other failures are as follows. If the certificate does not chain to a trusted manufacturer's CA, lacks `clientAuth`, or has no serial number, you get `401` `not-authenticated`. If another device is already using the claimed name, you get `409` `client-id-conflict`; in flightctl mode, you get `409` `not-supported`.

## Fleet

These APIs handle a fleet (a group of devices) as a whole. Instead of creating deployments one device at a time, you write a policy such as "this app for devices with this label", and the management server creates deployments on every matching device. Fleet management is a management server feature (`fleet.go`); this section also covers the device simulator (`simulator.go`) API. For how to use it, see [Managing fleets](../using/managing-fleets.en.md).

The table below lists the fleet and simulator APIs.

| Method | Path | Purpose | Main responses | Mode |
|---|---|---|---|---|
| `GET` | `/fleet` | Policies, per-site status, and label values in use | `200` | Both |
| `POST` | `/fleet/policies` | Creates a policy | `200`, `404`, `422` | Both |
| `PUT` | `/fleet/policies/{id}` | Replaces a policy. When the version or values change, it unpauses and starts a new rollout | `200`, `404`, `422` | Both |
| `DELETE` | `/fleet/policies/{id}` | Deletes a policy and its deployments | `204` | Both |
| `POST` | `/fleet/policies/{id}/{action}` | `pause` or `resume` | `200`, `404` | Both |
| `GET` | `/fleet/policies/{id}/export` | Exports as a deployment pattern (`Content-Disposition: attachment`) | `200`, `404` | Both |
| `POST` | `/fleet/import` | Imports a deployment pattern (created paused) | `200`, `422` | Both |
| `PUT` | `/fleet/settings` | Sets polling interval, polling windows, and downtime on all matching devices at once | `200` | standalone (flightctl devices go to `skipped`) |
| `GET` | `/simulator` | Lists simulated devices and their state | `200` | standalone (`available`) |
| `POST` | `/simulator/devices` | Claims simulated devices and powers them on | `200`, `422`, `503`, `409` (flightctl) | standalone |
| `DELETE` | `/simulator/devices` | Deletes all simulated devices | `204` | standalone |

### POST /wfm/v1/fleet/policies

Creates a policy. The example below is a policy that installs Line Monitor 2.1.0 on every device in Osaka, four devices at a time.

```json
{"name": "Line Monitor Osaka", "selector": {"site": "Osaka"},
 "repository": "margo/apps/line-monitor", "version": "2.1.0", "profileId": "line-monitor-compose",
 "values": {"plantId": "OSK-01"}, "batchSize": 4}
```

`name` is required; if empty, you get `422`. You can add a description in `description` (optional).

`selector` is the label condition that selects targets. Devices whose labels match every key and value are targeted; an empty selector targets every device. `repository`, `version`, and `profileId` point to the catalog app, version, and deployment profile. If they are not found, you get `404` or `422`. `values` holds the parameter values.

`batchSize` is the number of devices updated per batch. `0` updates every device at once; a negative value returns `422`. `paused` indicates the paused state.

The response is `200` with the policy. The management server adds `id` (8 characters), `createdAt`, `updatedAt`, and `status` to the policy.

`status` shows the rollout progress. `matched` is the number of matching devices, and `deployed`, `upToDate`, `installed`, `failed`, and `inProgress` are counts by state. Devices that could not be deployed to are listed in `ineligible[]` with `clientId` and `reason`. `message` describes the rollout situation (waiting, the reason for an automatic pause, and so on). `devices[]` holds per-device `clientId`, `deploymentId`, `version`, `state`, and `upToDate`, and `at` is when the evaluation ran.

The management server evaluates policies about every 8 seconds. For each matching device it creates an ApplicationDeployment and aligns its version and values. It deletes the deployments of devices that no longer match.

Deployments are named `<policy name>-<client ID>`. The policy name is lowercased, with disallowed characters replaced by `-`, and cut to 40 characters.

Only active devices are targeted. Virtual clients and clients whose names start with `conformance-` or `ui-` are excluded. Note that policies exist only inside the management server. All a device sees is an ordinary State Manifest.

When `batchSize` is 1 or more, the rollout is staged. The diagram below shows the decision the management server makes at each evaluation.

```mermaid
flowchart TD
  start(["Evaluate (about every 8 seconds)"]) --> failed{"A device failed<br/>and updates remain"}
  failed -->|"Yes"| pause["Pause automatically<br/>(reason in message)"]
  failed -->|"No"| paused{"Paused"}
  paused -->|"Yes"| wait0["No creates or updates<br/>(deletes only)"]
  paused -->|"No"| budget{"Devices being installed<br/>fewer than batchSize"}
  budget -->|"Yes"| next["Create or update the deployment<br/>for the next device"]
  budget -->|"No"| wait["Wait until the previous batch is installed"]
```

The key point is that the rollout stops automatically as soon as a failure appears. That gives the operator a chance to notice and act before a faulty version spreads to every device.

### GET /wfm/v1/fleet

Returns the policies and per-site status in one response. The UI's Fleet page uses it.

```json
{"policies": [...],
 "sites": [{"site": "Osaka", "lines": ["line-2"], "devices": 10, "online": 10,
            "deployments": {"installed": 10}, "versions": {"com-margo-demo-line-monitor@2.1.0": 10}, "simulated": 10}],
 "labels": {"line": ["line-1", "line-2", "test-line"], "site": ["Nagoya", "Osaka", "Tokyo"]}}
```

`sites[].site` is the value of the `site` label. Devices without the label are grouped under `"(未設定)"` ("not set"). `sites[].online` is the number of devices that communicated within the last 3 minutes. `labels` lists the keys and values of labels other than `margo.org/`.

### Deployment patterns

You can export a policy to a file and bring it into another environment. This portable form is called a deployment pattern.

`GET /wfm/v1/fleet/policies/{id}/export` returns the document below: the policy without its ID and status. Sending the same document to `POST /wfm/v1/fleet/import` creates it as a paused policy. Because the rollout does not start right after import, you can review the content before resuming. A different `kind` returns `422`.

```json
{"kind": "x-margo-demo-deployment-pattern", "name": "...", "description": "...", "selector": {...},
 "repository": "...", "version": "...", "profileId": "...", "values": {...}, "batchSize": 4}
```

### PUT /wfm/v1/fleet/settings

Delivers polling settings to all matching devices at once. For example, to limit polling to between 2:00 and 4:00 at night for the Tokyo site only, send:

```json
{"selector": {"site": "Tokyo"}, "pollingWindows": [{"start": "02:00", "end": "04:00"}]}
```

`selector` is the label condition for targets; empty means every device. `pollingIntervalSeconds` changes the polling interval only when it is 1 or more. Sending `pollingWindows` replaces the windows in which polling is allowed (an empty array means no restriction). Sending `downtime` replaces the downtime.

The response is `{"changed": [...], "skipped": [...]}`. Devices in flightctl mode are left unchanged and listed in `skipped`. Changed devices receive the settings right away.

These settings correspond to [Extended Workload Fleet Manager Client Downtime](https://docs.margo.org/specification/margo-management-interface/api-requirements-and-security/#extended-wfm-client-downtime) in the specification.

### POST /wfm/v1/simulator/devices

Creates simulated devices in bulk so that you can try fleets without real hardware. The example below adds 10 devices to line-2 in Osaka.

```json
{"count": 10, "site": "Osaka", "line": "line-2"}
```

`count` is 1–200; out-of-range values return `422`. `site` is required and `line` is optional. `model` is the model name; if omitted, the simulator's default `KE-100 Edge Node` is used.

The Gateway processes the request in the following order and returns `{"serials": [...]}`. If it cannot reach the simulator (`SIMULATOR_URL`, default `http://margo-device-sim:8099`), it returns `503`.

1. It gets the simulated manufacturer's CA from the simulator and adds it to the trusted manufacturers.
2. It claims the serial numbers `KE-<site (uppercase)>-<4 digits>` with the names `sim-<site (lowercase)>-<4 digits>` and the labels `site`, `line`, and `margo.org/simulated=true`.
3. It asks the simulator to start the devices.

In other words, simulated devices join the management server through the same zero-touch onboarding path as real hardware.

Here are the other two simulator APIs. `DELETE /wfm/v1/simulator/devices` stops every device in the simulator. It then deletes the clients labeled `margo.org/simulated=true` with their deployment targets and deployments, along with the simulated devices' claims and attempt records.

`GET /wfm/v1/simulator` returns the simulator's `{"manufacturer", "devices": [{serial, model, clientId, phase, error, manifestVersion, deployments, lastPoll}]}` with `available` added. If the simulator is unreachable, it returns `{"available": false, "error": ..., "devices": []}`.

## Deployments

These APIs create the ApplicationDeployment that installs an app on a device. An ApplicationDeployment is a document describing "how to install one app on which device", and its shape is defined by [ApplicationDeployment YAML Definition](https://docs.margo.org/specification/margo-management-interface/desired-state/#applicationdeployment-yaml-definition) in the specification. A new ApplicationDeployment is listed in the target device's State Manifest, and the device receives it on its next poll.

The table below lists the APIs that create, change, and delete deployments.

| Method | Path | Purpose | Main responses |
|---|---|---|---|
| `GET` | `/deployments` | Lists deployments (`DeploymentRecord`), newest first | `200` |
| `POST` | `/deployments` | Creates a deployment | `201`, `404`, `409`, `422` |
| `POST` | `/deployments/yaml` | Parses, previews, or creates from user-written ApplicationDeployment YAML | `200`, `201`, `400`, `422` |
| `GET` | `/deployments/{id}` | Deployment details. May include port conflicts and flightctl update and application status | `200`, `404` |
| `PUT` | `/deployments/{id}` | Changes the version or parameters (`?dryRun=true` to preview) | `200`, `404`, `422` |
| `DELETE` | `/deployments/{id}` | Deletes a deployment | `204` |

### POST /wfm/v1/deployments

Deploys a catalog app to the specified device. Deploying from the UI's catalog page also calls this API. The table below lists the request fields.

| Field | Description |
|---|---|
| `repository` | Repository of the application package (for example, `margo/apps/hello-world`) |
| `version` | Version |
| `profileId` | Deployment profile ID (a number such as `#0` if there is no ID) |
| `workloadTargetId` | Deployment target: `edge-01`, a child device `gw-01/sensor-a`, or autonomous placement `gw-01/*` |
| `clientId` | Disambiguates when the same `workloadTargetId` exists on several clients (optional) |
| `name` / `namespace` | `metadata.name` / `metadata.namespace` (defaults: `<app ID>-<first 8 characters of the ID>` and `margo`) |
| `values` | Parameter values |
| `force` | Creates the deployment even if placement constraints are not met or ports conflict |
| `dryRun` | Builds and returns the ApplicationDeployment without creating it (`phase` is `preview`) |

For example, to install Hello World 1.0.0 on edge-01, send the following. On success you get `201` and the record of the new deployment (`DeploymentRecord`).

```console
curl -s -X POST http://127.0.0.1:8480/wfm/v1/deployments \
  -H 'Content-Type: application/json' \
  -d '{"repository": "margo/apps/hello-world", "version": "1.0.0",
       "profileId": "hello-world-compose", "workloadTargetId": "edge-01",
       "values": {"greeting": "Hello", "addressee": "Osaka"}}'
```

The status code tells you why a request failed. `404` means the package or version does not exist, or the deployment target has not reported a profile.

`409` means the target client is not active, or `workloadTargetId` spans several clients. A host port already in use also returns `409`, which `force` can override.

`422` means the profile does not exist, `workloadTargetId` is invalid, or parameter validation failed. This includes the case where the autonomous placement target is not a see-thru gateway. Unmet placement constraints also return `422`, which `force` can also override.

### POST /wfm/v1/deployments/yaml

This API lets you deploy by writing the ApplicationDeployment YAML directly instead of using the form.

```json
{"yaml": "<ApplicationDeployment YAML>", "mode": "parse" | "preview" | "create", "force": false, "clientId": ""}
```

`mode` selects how far to go. `parse` converts the YAML into a form request and returns `200` with `{request, warnings}`. `preview` builds the canonical document that the management server would publish and returns `200` with `{deployment, request, warnings}`. Anything else (such as `create`) creates the deployment and returns `201` with `{deployment, request, warnings}`.

If the YAML cannot be read, you get `400`. If content is missing, or no matching package or profile exists, you get `422`.

### PUT /wfm/v1/deployments/{id}

Changes the version or parameters of an existing deployment. Upgrades go through this API, and adding `?dryRun=true` previews the result.

```json
{"version": "1.1.0", "values": {"...": "..."}}
```

### DELETE /wfm/v1/deployments/{id}

Deletes a deployment. In Margo, deletion is communicated by "no longer listing it in the State Manifest". So for an active deployment, the Gateway sets `phase` to `deleting` and removes it from the State Manifest. When the device reports `removed`, it becomes `deleted`. Records that are already inactive are deleted on the spot.

For how the phases change, see the [deployment status reference](deployment-statuses.en.md#gateway-side-deployment-phases-phase).

## API playground

The API playground lets you try the Workload Management API from the UI while posing as a device. When you call `POST /wfm/v1/playground`, the Gateway acts as the virtual client `ui-playground` and sends a real mutual TLS request to the Workload Management API. It returns `200` on success and `400` for an invalid request.

```json
{"identity": "client", "method": "GET", "path": "/api/v1/deployments", "headers": {"Accept": "application/vnd.margo.manifest.v1+json"}, "body": ""}
```

`identity` selects which certificate to present. The default `client` is a valid identity certificate. `none` means no certificate, `foreign` is an identity certificate from another management server's namespace, and `rogue` is an identity certificate issued by an untrusted CA. By deliberately presenting an invalid certificate, you can confirm that the Workload Management API properly refuses it.

`method` must be one of `GET`, `POST`, `PUT`, `DELETE`, or `HEAD`; anything else returns `400`. `path` must start with `/api/v1/`; otherwise you get `400`.

## Identity

These APIs handle the management server's certificates and trust anchor rotation. Use them to change the lifetime of identity certificates or to replace the root CA safely.

`GET /wfm/v1/identity` returns the trust domain, the management server's identity certificate, the trust anchors, the issuing CA, the rotation stage, the bundle, the enrollment URL, and more.

`PUT /wfm/v1/identity/settings` lets you change the following three settings. Out-of-range values return `422`; malformed JSON returns `400`.

- `refreshHint`: the trust bundle refresh hint (30–86400 seconds)
- `defaultAcquisition`: the default acquisition mode (`installed` / `enrolled`)
- `svidLifetimeHours`: the validity period of identity certificates (1–2160 hours)

Check the rotation state with `GET /wfm/v1/identity/rotation`. To advance it, call `POST /wfm/v1/identity/rotation/{step}`, where `step` is one of `publish`, `switch`, `retire`, or `abort`. If the preconditions are not met, you get `409`; adding `?force=true` ignores them.

For the rotation procedure, see [Certificate architecture](certificate-architecture.en.md#trust-anchor-rotation).

## Monitoring and operations

These APIs let you watch the demo and return it to its initial state.

`GET /wfm/v1/events` returns interface monitor events (see [Events](events.en.md)). `GET /wfm/v1/metrics` proxies queries to Prometheus (see [Metrics](metrics.en.md)); if Prometheus is unreachable, it returns `502`. `POST /wfm/v1/conformance/run` runs the conformance checks (see [Conformance checks](conformance-checks.en.md)).

### POST /wfm/v1/demo/reset

Returns the demo to its initial state. Use it when you show the demo repeatedly, or before switching modes.

```json
{"catalog": false, "keepDevices": false}
```

The Gateway processes the reset in the following order and returns `{deploymentsRemoved, packagesRemoved, clientsReset, simulatedRemoved, zeroTouchRemoved, steps}`.

1. It aborts any trust anchor rotation in progress, and deletes every simulated device in the simulator (the same processing as `DELETE /wfm/v1/simulator/devices`).
2. It deletes every fleet policy (if they remained, the policies would recreate the deployments).
3. It sets every deployment to `deleting`. A record is deleted when the device reports `removed`; records still present after 3 minutes are also deleted.
4. It deletes the virtual client (for the API playground) and its deployment targets.
5. It resets each client's settings and export permission to the defaults, and reactivates retired clients.
6. For real devices onboarded through zero-touch onboarding (`zeroTouchRemoved`), once their deployment records are gone (up to 3 minutes), it deletes the client, deployment targets, claim, and enrollment attempts. The device then enrolls again with its factory certificate and becomes unclaimed. With `keepDevices: true` they are kept. `deploy/uninstall.sh` resets with this option, so zero-touch onboarded devices onboard again under the same name after a mode switch.
7. It turns off maintenance mode and rate limiting, and sets the bundle refresh hint to 300 seconds.
8. With `catalog: true`, it also removes every catalog registration.
9. It clears the event log.

After a reset, device registrations (except real devices onboarded through zero-touch onboarding), labels, the certificate infrastructure, and the zero-touch onboarding settings (trusted manufacturers) remain. What disappears are deployments, fleet policies, simulated devices, the virtual client, real zero-touch onboarded devices, and the event log. In other words, you can start over with no apps installed, without the trouble of registering devices again.
