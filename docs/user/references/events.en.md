[日本語](events.md) | **English**

# Events reference

The Gateway records the communication it receives and the operations it performs as events. These are the records that stream through the "Interface monitor" in the UI. This chapter explains the structure of events, their channels, and how to retrieve them.

It is for readers who want to check what happened between devices and the management server (Workload Fleet Manager), and for those who want to learn Margo's communication from real traffic. By the end, you will be able to interpret what each line in the Interface monitor means.

The implementation is in `src/internal/gateway/util.go` (`Event`, `EventLog`) and the `g.Events.Add(...)` calls in each handler.

## Overview of channels

Events are recorded in "channels" according to the party involved in the communication. There are five channels: `margo-wm`, `mis`, `registry`, `flightctl`, and `gateway`. The diagram below shows which communication goes into which channel and how it reaches the UI.

```mermaid
flowchart LR
  dev["Management clients on devices<br/>conformance checks, playground"] -->|"Workload Management API"| wm["margo-wm"]
  dev -->|"discovery, bundle, enrollment"| mis["mis"]
  gw["Gateway internal processing<br/>(enrollment, settings, deployments, fleet)"] --> gwc["gateway"]
  gw -->|"fetching packages"| regc["registry"]
  gw -->|"flightctl mode only"| fc["flightctl"]
  wm --> log[("Event log<br/>latest 3000 entries")]
  mis --> log
  gwc --> log
  regc --> log
  fc --> log
  log -->|"GET /wfm/v1/events"| ui["UI Interface monitor"]
```

The two on the left (`margo-wm` and `mis`) are communication arriving at the Gateway from outside. The remaining three are the Gateway's own operations or communication the Gateway sends out. Everything is collected in a single event log, which the UI reads.

## How events are stored

Events are kept in an in-memory ring buffer in the Gateway, up to the latest 3000 entries. They are not saved to disk, so they disappear when the Gateway restarts. Because these records are meant for observing the demo, lightness takes priority.

Each event gets a sequence number `seq` that increases from 1. `POST /wfm/v1/demo/reset` empties the buffer, but the sequence number keeps increasing. As a result, numbers never overlap before and after a reset.

## Event structure

An event is a JSON object with the following fields. Use the table to look up the meaning of fields you see in the Interface monitor or in API responses. Empty fields are omitted.

| Field | Contents |
|---|---|
| `seq` | Sequence number |
| `time` | Time recorded |
| `channel` | Channel (see below) |
| `client` | ID of the management client involved (if any) |
| `method` | HTTP method. Terminal sessions are `WS` (flightctl) or `SSH` (standalone). Profiles and statuses produced by the flightctl adapter are `ADAPT`. Completion of zero-touch onboarding is `ZTP` |
| `path` | Request path, or connection target |
| `status` | HTTP status |
| `summary` | Human-readable description |
| `request` | Request body (up to 4000 characters; 1500 characters for the certificate issuing service) |
| `response` | Response body (same limits; binary content such as gzip is shown as `<N bytes binary>`) |
| `headers` | Key headers (the response's `ETag`, `Cache-Control`, `Content-Type`, `Retry-After`, and `Content-Encoding`, and the request's `If-None-Match` and `Accept`. Request headers are prefixed with `> `) |

Let's look at a concrete example. The event below was recorded when `gw-01` came to fetch its State Manifest (the list of a device's ApplicationDeployments) and got `304` (not modified).

```json
{
  "seq": 1532,
  "time": "2026-12-11T09:25:02.402Z",
  "channel": "margo-wm",
  "client": "gw-01",
  "method": "GET",
  "path": "/api/v1/deployments",
  "status": 304,
  "headers": "ETag: \"sha256:...\"\nCache-Control: private\n> If-None-Match: \"sha256:...\"\n> Accept: application/vnd.margo.manifest.v1+json"
}
```

In `headers`, the request's `If-None-Match` (prefixed with `> `) and the response's `ETag` have the same value. You can read this as: the State Manifest the device holds is up to date, so the Gateway did not need to return a body.

## Retrieving events

You retrieve events with the northbound REST call `GET /wfm/v1/events?since=<seq>&channel=<name>&limit=<count>`. For example, to fetch up to 100 `margo-wm` and `mis` events newer than `seq` 1500:

```console
curl 'http://127.0.0.1:8480/wfm/v1/events?since=1500&channel=margo-wm,mis&limit=100'
```

There are three query parameters. `since` returns only events newer than this `seq`; the default is `0`. `channel` filters by channel; the default is empty (all). It returns events whose channel name is contained in the given string, so you can list several, as in `margo-wm,mis`. `limit` is the maximum number of events to return (counting from the newest); the default is `300`.

The response is an array of events in chronological order. Pass the last `seq` from the previous response as `since`, and you can follow new events as they arrive.

## Channels

This section explains, one by one, what each of the five channels records.

### margo-wm

`margo-wm` records every request to and response from Margo's Workload Management API. The method, path, status, bodies, and headers are kept. Connections rejected by mutual TLS are recorded too, in the form `mTLS rejected: ...`.

The main situations are profile reports, State Manifest fetches (`200` / `304`), fetches of YAML and bundles, status reports, and the extension endpoint. You can also see `403`, `429`, and `503` responses here.

### mis

`mis` records access to the certificate issuing service (Margo Identity Service) and the issuance of identity credentials. Fetches of the discovery document and the trust bundle are recorded here.

Successes (`PKCS#10 CSR signed for ...`) and rejections ("enrollment rejected: ...") of `/enroll/v1/svid` are also on this channel. Other entries include zero-touch onboarding (described later), issuance of identity certificates (SPIFFE Verifiable Identity Document) for the management server and clients, manual signing by the operator, ignoring a SAN contained in a certificate signing request (Certificate Signing Request), and each step of a trust anchor rotation.

### registry

`registry` records requests from the Gateway to the OCI registry: fetching manifests and blobs of packages and components.

### flightctl

`flightctl` records requests from the Gateway to the flightctl API. Examples are updating device specs and fetching enrollment requests. Terminal sessions through flightctl (start and end of `/ws/v1/devices/{name}/console`) and the flightctl adapter's `ADAPT` events (described later) are also recorded here. It is used only in flightctl mode.

### gateway

`gateway` records operations inside the Gateway. These are not communication with outside parties, but records of operator actions and the Gateway's own processing.

Examples include device registration, issuing bootstrap scripts, approving enrollment requests, and changing client settings. Actions on clients (such as `client action: retire`) and publishing State Manifests ("state manifest vN published") are here as well. So is settling a deployment that left the list without a report from the device ("no report from the client … treated as removed").

Also recorded are updates to flightctl device specs, southbound sync failures, changes to identity settings, and adding the API playground's virtual client. SSH terminal sessions (standalone), demo resets, zero-touch onboarding settings, fleet policies and site settings, and the device simulator (described later) are on this channel too.

### The reserved name north

There is also the name `north`, but it is merely reserved. It appears only in a comment in the `Event` definition, and no code records events on this channel.

## Zero-touch onboarding events

Zero-touch onboarding (standalone mode, `src/internal/gateway/ztp.go`) leaves its own events on the `mis` channel. When enrollment does not go well, looking here first will usually reveal the cause.

When a device without a reservation tries to enroll with its factory certificate (Initial Device Identifier), a `POST` / `403` is recorded. The `summary` reads like this:

`enrollment rejected: device Northstar Industrial Devices (serial NS-EC300-6257BB) is not claimed by the operator of this WFM`

When the presented certificate is neither an identity certificate nor a factory certificate from a trusted manufacturer, the result is `POST` / `401`:

`enrollment rejected: the certificate is neither an SVID of this trust domain nor a device certificate of a trusted manufacturer`

When a reservation is found and a client is created, an event with `method` `ZTP` (`path` is `/enroll/v1/svid`) is recorded:

`zero-touch onboarding: Northstar Industrial Devices serial NS-EC300-6257BB → WFM client edge-03 (claim by operator)`

When enrollment succeeds, the same entries as an ordinary enrollment follow: `X.509-SVID issued (zero-touch) for ...` and `PKCS#10 CSR signed for ...` (`201`).

## Fleet and simulator events

Fleet management and device simulator operations are recorded on the `gateway` channel (`ztp.go`, `fleet.go`, `simulator.go`). The table below gives example `summary` texts for each situation. Use it to find which operation produced a line you saw in the Interface monitor.

| Situation | Example `summary` |
|---|---|
| A manufacturer was trusted | "trusted device manufacturer added for zero-touch onboarding: Northstar Industrial Devices" |
| Devices were reserved for admission | "1 device(s) claimed for zero-touch onboarding" |
| A policy was created or changed | "fleet policy Line Monitor Osaka: margo/apps/line-monitor 2.1.0 on devices matching map[site:Osaka] (batch 4)" |
| A rollout was paused automatically due to failures | "fleet policy Line Monitor Osaka: rollout paused automatically: 1 device(s) failed" |
| A policy was deleted | "fleet policy Line Monitor Osaka deleted: its deployments are removed" |
| Site settings were changed in bulk | "fleet settings for {"site":"Tokyo"} applied to 1 device(s)" |
| Simulated devices were added | "10 simulated devices claimed for site Osaka and powered on (zero-touch onboarding)" |
| Simulated devices were removed | "device simulator reset: 16 simulated devices removed" |

Deployments created by policies, and communication between simulated devices and the Workload Management API, get no special treatment. They are recorded on the `gateway`, `margo-wm`, and `mis` channels just like ordinary deployments and devices.

## Differences by mode

Which channels are recorded depends on the mode. In standalone mode there are four: `margo-wm`, `mis`, `registry`, and `gateway`. In flightctl mode, `flightctl` is added.

In standalone mode, device settings are distributed through the extension endpoint. So events for settings changes say "delivered to the device through the client-config extension endpoint". For devices in flightctl mode, changing client settings and manually signing certificate signing requests are not possible (`409`), so these events do not appear.

Devices in flightctl mode have no Margo management client. Therefore, no requests from devices are recorded on the `margo-wm` channel. Requests from the API playground, the conformance checks, and external clients are recorded. No issuance of device identity certificates is recorded on the `mis` channel either.

Instead, the Gateway's flightctl adapter leaves `ADAPT` events on the `flightctl` channel (`src/internal/gateway/adapter.go`). There are two kinds.

The first is an event when the Profile derived from flightctl's device status changes. The `path` is `profile/<client ID>`, and the `summary` reads like "profile derived from flightctl device edge-01 status (revision 3)".

The second is an event when the Deployment Status derived from flightctl's app status changes. The `path` is `deployments/<deploymentId>/status`, and the `summary` reads like "deployment 1a2b3c4d: installed (derived from flightctl application status)".

For how statuses are mapped, see the [deployment status reference](deployment-statuses.en.md#status-mapping-in-flightctl-mode).
