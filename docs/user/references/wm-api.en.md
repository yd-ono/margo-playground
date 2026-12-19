[日本語](wm-api.md) | **English**

# Workload Management API and certificate issuing service reference (implementation)

This document is the reference for the APIs exchanged between devices and the management server (Workload Fleet Manager, the management side that distributes apps). It covers the two APIs that this demo's Margo Gateway implements.

The first is Margo's Workload Management API. Devices use it to report their capabilities, receive the ApplicationDeployments addressed to them, and send back the results. The second is the certificate issuing service (Margo Identity Service), which handles discovery, the trust bundle, and enrollment for identity certificates (SPIFFE Verifiable Identity Document). A device establishes its identity with the certificate issuing service before it starts using the Workload Management API. At the end, this document also describes the shape of `x-margo-demo-extensions`, a vendor extension specific to this demo.

The implementation conforms to [Workload Management API 1.0.0-rc.4](https://docs.margo.org/specification/margo-management-interface/workload-management-api-1.0.0-rc.4/) and [Trust Bundle API 1.0.0-rc.4](https://docs.margo.org/specification/identity/trust-bundle-api-1.0.0-rc.4/).

In standalone mode, the callers of these APIs are the Margo management client on each device and the device simulator. In either mode, you can also call them from the API playground, the conformance checks, and external clients.

Devices in flightctl mode do not call these APIs. Flightctl mode is a setup that makes existing software (flightctl) conform to the Margo specification, and its devices have no Margo management client. Instead, the Gateway's flightctl adapter builds the Profile and Deployment Status from flightctl's state. It then records them through the same processing as `PUT /api/v1/profile` and `POST .../status` (see the [flightctl adapter design proposal](../../developer/enhancements/mep-002-flightctl-adapter.en.md)).

The implementation is in `src/internal/gateway/wfmapi.go` (Workload Management API) and `mis.go` (certificate issuing service). The vendor extension is in `standalone.go`, the enrollment processing in `identity.go`, and the problem details format in `src/pkg/margo/wire.go`.

## Overview

The diagram below shows how a device uses its three endpoints.

```mermaid
flowchart LR
  subgraph dev["Device"]
    cli["Margo management client"]
  end
  subgraph gw["margo-gateway"]
    mis["Certificate issuing service<br/>192.168.150.1:9443<br/>TLS 1.2 or later"]
    wm["Workload Management API<br/>192.168.150.2:443<br/>TLS 1.3 and mutual TLS"]
  end
  reg["Registry<br/>192.168.150.1:5050"]
  cli -->|"Discovery, trust bundle<br/>identity certificate enrollment and renewal"| mis
  cli -->|"Profile, State Manifest<br/>deployment status, extension settings"| wm
  cli -->|"Pull components"| reg
```

The roles are split: anything about identity goes to the certificate issuing service, and anything about workloads goes to the Workload Management API. The app contents themselves (container images and Helm charts) come straight from the registry, not from the Workload Management API.

## Call sequence

Let us walk through the APIs that a device's management client (Workload Fleet Manager Client) calls, from power-on to running an app. The overall flow in the specification is described in [Deployment Workflow in Desired State](https://docs.margo.org/specification/margo-management-interface/desired-state/#deployment-workflow).

```mermaid
sequenceDiagram
  autonumber
  participant C as Management client
  participant M as Certificate issuing service (:9443)
  participant W as Workload Management API (:443)
  C->>M: GET /.well-known/margo (verified with the initial trust anchor)
  M-->>C: trustDomain and trustBundleUri
  C->>M: GET /.well-known/spiffe/bundle.json
  M-->>C: Trust bundle (with spiffe_sequence)
  C->>M: POST /enroll/v1/svid (certificate signing request and one-time enrollment token)
  M-->>C: 201 identity certificate chain
  C->>W: GET /api/v1/x-margo-demo-extensions/client-config (mutual TLS)
  W-->>C: Device settings (polling interval, etc.)
  C->>W: PUT /api/v1/profile/{workloadTargetId}
  W-->>C: 201 Created (200 from the second time on)
  loop Polling (default 15 seconds)
    C->>W: GET /api/v1/deployments (with If-None-Match)
    alt No change
      W-->>C: 304 Not Modified
    else Changed
      W-->>C: 200 State Manifest (new ETag and manifestVersion)
      C->>W: GET /api/v1/bundles/{digest} or<br/>GET /api/v1/deployments/{id}/{digest}
      W-->>C: ApplicationDeployment YAML
      Note over C: Verify the digest before installing
      C->>W: POST /api/v1/deployments/{id}/status
      W-->>C: 201 Created (200 from the second time on)
    end
  end
```

This flow breaks down into four stages.

### Onboarding (registering with the management server)

The first problem is that the device has neither a reason to trust the management server nor an identity certificate of its own. So the device connects to the certificate issuing service relying only on the initial trust anchor (the infrastructure CA) installed at shipping time.

First, it reads the discovery document (`GET /.well-known/margo`) to learn the trust domain and where the trust bundle is. Next, it fetches the trust bundle (a set of trusted CA certificates) and uses it for all later verification. This part corresponds to [Trust Bundle and Discovery](https://docs.margo.org/specification/identity/trust-bundle-and-discovery/#discovery-document-endpoint) in the specification.

Finally, the device generates its own key and sends a certificate signing request to the certificate issuing service. It proves who it is with a one-time enrollment token. The certificate issuing service then issues an identity certificate. This is this demo's automation of [issuance by certificate signing request](https://docs.margo.org/specification/identity/credential-provisioning/#issuance-by-csr) in the specification.

### Reporting device capabilities

With its identity certificate in hand, the device can connect to the Workload Management API over mutual TLS. First, it receives settings such as the polling interval through this demo's own extension.

Next, it reports its device capabilities (Profile) with `PUT /api/v1/profile/{workloadTargetId}`. The Profile tells the management server about CPU, memory, peripherals, and so on, and the management server uses it to decide whether an app can be placed there. This corresponds to [Profiles](https://docs.margo.org/specification/margo-management-interface/profiles/#route-and-http-methods) in the specification.

### Polling the State Manifest (ETag)

From here on is the device's everyday routine. The device periodically checks its State Manifest ([State Manifest](https://docs.margo.org/specification/margo-management-interface/desired-state/#endpoints-state-manifest)) and moves toward the desired state (Desired State).

If thousands of devices downloaded the whole list every 15 seconds, though, traffic would grow for nothing. That is why the specification requires HTTP ETags ([Protocol: ETag and Caching](https://docs.margo.org/specification/margo-management-interface/desired-state/#protocol-etag-and-caching)). The device sends the previous ETag in `If-None-Match`, and when nothing has changed it receives only a `304` with no body.

For example, an exchange with no change looks like this.

```http
GET /api/v1/deployments HTTP/1.1
Host: 192.168.150.2
Accept: application/vnd.margo.manifest.v1+json
If-None-Match: "sha256:<SHA-256 of the previous body>"

HTTP/1.1 304 Not Modified
ETag: "sha256:<SHA-256 of the previous body>"
Cache-Control: private
```

When something has changed, you get `200` and the new list. The list does not contain the ApplicationDeployments themselves; it carries only each one's digest and the URL to fetch it from. The device fetches the bundle to get them all at once, or the individual YAML files one by one, and verifies the digest before installing.

### Reporting deployment status

Once installation starts, the device reports its deployment status ([Deployment Status](https://docs.margo.org/specification/margo-management-interface/deployment-status/#route-and-http-methods)) with `POST /api/v1/deployments/{id}/status`. These reports tell the management server how far each instruction has actually progressed. The states shown on the UI's deployment pages are based on them.

## Connections

The Workload Management API and the certificate issuing service listen on different addresses and have different TLS requirements. From a device, the Workload Management API is at `https://192.168.150.2:443` and the certificate issuing service is at `https://192.168.150.1:9443`. Inside the container, the Workload Management API listens on `:443` (external) and `:8443` (internal), and the certificate issuing service listens on `:9443`.

The Workload Management API accepts only TLS 1.3, and only HTTP/1.1. Its server certificate is the management server's identity certificate `spiffe://margo.demo/margo/wfm/flightctl-wfm`, and a client certificate (identity certificate) is required.

The certificate issuing service, on the other hand, accepts TLS 1.2 or later. Because devices that do not have an identity certificate yet also connect to it, its server certificate is `tls-server.crt`, issued by the infrastructure CA. A client certificate is optional; if one is presented, the service verifies and uses it.

The communication requirements are in [Transport](https://docs.margo.org/specification/margo-management-interface/api-requirements-and-security/#transport) and [Minimum TLS Baseline](https://docs.margo.org/specification/identity/tls-requirements/#minimum-tls-baseline) in the specification.

## Workload Management API authentication and authorization

Before processing a request, the Workload Management API checks who the caller is and what it is allowed to do. The diagram below shows the order of these checks. If a check stops the request, the response for that point is returned.

```mermaid
flowchart TD
  req(["Request"]) --> tls{"TLS verifies the client's identity certificate<br/>chains to an anchor and<br/>has this management server's client form"}
  tls -->|"No"| drop["Reject the connection"]
  tls -->|"Yes"| acc{"In the accepted-client policy<br/>status is active and<br/>SPIFFE ID matches the registration"}
  acc -->|"No"| e403["403 not-authorized"]
  acc -->|"Yes"| mnt{"maintenanceMode"}
  mnt -->|"On"| e503["503 (Retry-After: 30)"]
  mnt -->|"Off"| rl{"rateLimitPerMinute exceeded"}
  rl -->|"Yes"| e429["429 (with Retry-After)"]
  rl -->|"No"| ok["Endpoint processing"]
```

Each stage checks the following.

1. TLS: the client certificate is verified against the anchors in the current trust bundle. If the SPIFFE ID is not of the form `spiffe://<trust domain>/margo/wfm/<wfm-id>/client/<client-id>`, or belongs to another management server's namespace, the connection is rejected (see [recognition by the management server](https://docs.margo.org/specification/identity/wfm-identity-profile/#recognition-by-the-wfm) in the specification).
2. Identification: the caller is determined solely by the `client-id` taken from the verified SPIFFE ID, never from the request content ([Identity and Authentication](https://docs.margo.org/specification/margo-management-interface/api-requirements-and-security/#identity-and-authentication)).
3. Authorization: if the client is not in the accepted-client policy, its `status` is not `active`, or the SPIFFE ID differs from the registered one, the result is `403 not-authorized`. When the relationship is `retired`, the detail message differs ([Authorization](https://docs.margo.org/specification/identity/wfm-identity-profile/#authorization)).
4. Maintenance: if `maintenanceMode` in the global settings is on, the API returns `503` (`Retry-After: 30`) ([Retry Semantics](https://docs.margo.org/specification/margo-management-interface/api-requirements-and-security/#retry-semantics)).
5. Rate limiting: if `rateLimitPerMinute` is exceeded, the API returns `429` (with `Retry-After`). The limit is a fixed one-minute window per client; `0` means no limit ([Retry Semantics](https://docs.margo.org/specification/margo-management-interface/api-requirements-and-security/#retry-semantics)).

The second rule matters most. Even if a request body names another device's ID, the caller can only work with the identity its certificate proves.

## Workload Management API endpoints

The Workload Management API has four kinds of endpoints: Profile, ApplicationDeployment retrieval, deployment status, and the vendor extension. The table below lists them with the corresponding specification headings.

| Method | Path | Purpose | Main responses | Specification |
|---|---|---|---|---|
| `PUT` | `/api/v1/profile/{workloadTargetId}` | Creates or replaces the deployment target's profile | `201`, `200`, `400`, `404`, `422` | [Profiles](https://docs.margo.org/specification/margo-management-interface/profiles/#route-and-http-methods) |
| `DELETE` | `/api/v1/profile/{workloadTargetId}` | Deletes the deployment target (and its child devices) | `204`, `404` | [Profiles](https://docs.margo.org/specification/margo-management-interface/profiles/#response-codes) |
| `PUT` | `/api/v1/profile/mapping/{workloadTargetId}` | Creates or replaces the profile mapping (informational) | `201`, `200`, `400`, `422` | [Profile Mapping](https://docs.margo.org/specification/margo-management-interface/profile-mapping/#route-and-http-methods) |
| `DELETE` | `/api/v1/profile/mapping/{workloadTargetId}` | Deletes the profile mapping | `204`, `404` | Same as above |
| `GET` | `/api/v1/deployments` | Fetches the State Manifest | `200`, `304`, `406` | [State Manifest](https://docs.margo.org/specification/margo-management-interface/desired-state/#endpoints-state-manifest) |
| `GET` | `/api/v1/deployments/{deploymentId}/{digest}` | Fetches one ApplicationDeployment YAML (content-addressed and immutable) | `200`, `304`, `404` | [Individual Deployment YAML](https://docs.margo.org/specification/margo-management-interface/desired-state/#endpoints-individual-deployment-yaml) |
| `GET` | `/api/v1/bundles/{digest}` | Fetches the deployment bundle (gzip tar) | `200`, `304`, `404` | [Deployment Bundle](https://docs.margo.org/specification/margo-management-interface/desired-state/#endpoints-deployment-bundle) |
| `POST` | `/api/v1/deployments/{deploymentId}/status` | Reports deployment status | `201`, `200`, `400`, `422` | [Deployment Status](https://docs.margo.org/specification/margo-management-interface/deployment-status/#route-and-http-methods) |
| `GET` | `/api/v1/x-margo-demo-extensions/client-config` | Vendor extension: fetches device settings | `200`, `304`, `403` | [Specification Extensions](https://docs.margo.org/specification/extensibility/specification-extensions/) |

Paths not in the table return `404` (`about:blank`, "no such endpoint"), and disallowed methods return `405`.

`workloadTargetId` is the ID of a Workload Target, the place where an application runs. It is what this manual and the UI call a "device" or a "deployment target". The value is either the device's own ID (for example, `edge-01`) or a see-thru gateway's child device `<parent>/<child>` (for example, `gw-01/sensor-a`). A see-thru gateway is a device that reports the Profile on behalf of child devices that cannot talk to the management server themselves (see [See-thru gateways](https://docs.margo.org/specification/margo-management-interface/profiles/#see-thru-gateways) in the specification).

When a child device's ID goes into a URL, each `/` separator is percent-encoded as `%2F`. For example, the Profile of `gw-01/sensor-a` is reported with `PUT /api/v1/profile/gw-01%2Fsensor-a`. This way the whole ID forms a single path segment. The management server decodes the value and treats it as `gw-01/sensor-a` (see [Route Parameters](https://docs.margo.org/specification/margo-management-interface/profiles/#route-parameters) in the specification). The `metadata.workloadTargetId` of an ApplicationDeployment and the `workloadTargetId` of a status report carry the decoded value as it is.

A request that sends `/` without encoding it as `%2F` (`/api/v1/profile/gw-01/sensor-a`) matches no endpoint in this demo and returns `404` (`about:blank`). The specification only obliges the client to encode; it does not define the response to an unencoded request. This `404` is this demo's interpretation.

### PUT /api/v1/profile/{workloadTargetId}

Reports the device capabilities (Profile). Sending again with the same ID replaces the previous content entirely.

A new deployment target returns `201 Created`; replacing an existing profile returns `200 OK`. If the ID contains disallowed characters, the JSON is malformed, or `characteristics` is missing, you get `400 invalid-request`. Semantic errors such as duplicate characteristic keys return `422 semantic-error`, with details in `errors[]`. If the ID is a child device's but the parent is not registered, you get `404 gateway-not-found`.

The body requires `characteristics`, shaped as in [Characteristic Attributes](https://docs.margo.org/specification/margo-management-interface/profiles/#characteristic-attributes) in the specification. Which characteristics to report is defined not by the core specification but by each deployment technology specification ([Deployment Technology Specifications Registry](https://docs.margo.org/deployment-technology-specifications/registry)). The Compose and Helm specifications both require CPUs, memory, storage, peripherals, and interfaces. Specification extension keys (`x-<name>-extensions`) do not make ingestion fail even if their content is unknown; they are stored as-is. Their values must be objects, though. Any other unknown attribute is a validation error.

This demo's client puts its device's OS, kernel, host name, addresses, and so on in `x-margo-demo-extensions.host`. This is for display in the UI and is not used for placement decisions. The characteristics `x-margo-demo/nameplate` (vendor, model number, serial number) and `x-margo-demo/services` (whether an OpenTelemetry collector is present) are also defined by this demo. The `margo.org/nameplate` and `margo.org/services` characteristics of the earlier specification no longer exist in Preview Release 4, so they now carry this demo's own names.

### DELETE /api/v1/profile/{workloadTargetId}

Deletes a deployment target. For a see-thru gateway, its child devices are deleted too. On success you get `204`; if the target does not exist, you get `404 workload-target-not-found`.

### PUT / DELETE /api/v1/profile/mapping/{workloadTargetId}

A profile mapping is informational data attached to a Profile. In the specification this page only documents intent and is not an official part yet. A child device's ID is written with `/` as `%2F`, as for the Profile. The body is a JSON object of "name → `{"key": ..., "property": "$..."}`", and `property` must be a JSONPath starting with `$`.

Creating returns `201`, replacing returns `200`, and deleting returns `204`. Malformed JSON or an invalid ID returns `400 invalid-request`. A missing or invalid `key` or `property` returns `422 semantic-error`. If there is no profile, or no mapping to delete, you get `404 workload-target-not-found`.

### GET /api/v1/deployments (State Manifest)

Fetches the device's own State Manifest. This is the core endpoint for polling, and the ETag savings work as described in the [previous section](#polling-the-state-manifest-etag).

The request's `Accept` must be empty, `application/vnd.margo.manifest.v1+json`, `*/*`, or `application/*`. Anything else returns `406 server-cannot-generate-response`. If `If-None-Match` matches the current ETag (or is `*`), you get `304 Not Modified`.

The response has `Content-Type` `application/vnd.margo.manifest.v1+json` and `Cache-Control` `private`. The `ETag` is a strong ETag of the form `"sha256:<SHA-256 of the body>"`. The body is JSON canonicalized with RFC 8785 (JCS), so the same content always yields the same ETag.

```json
{
  "bundle": {"digest": "sha256:...", "mediaType": "application/vnd.margo.bundle.v1+tar+gzip", "sizeBytes": 1234, "url": "/api/v1/bundles/sha256:..."},
  "deployments": [
    {"deploymentId": "<UUID>", "digest": "sha256:...", "sizeBytes": 800, "url": "/api/v1/deployments/<UUID>/sha256:..."}
  ],
  "manifestVersion": 7
}
```

`manifestVersion` is a per-client number that starts at 1 and increases. It increases only when the set of deployments, or any of their digests, changes. When there are no deployments, `bundle` is `null` and `deployments` is an empty array.

There is no dedicated signal for deletion. Deletion is communicated only by leaving an entry out of the new list. The device cleans up the ApplicationDeployments that were in the previous list but are not in the new one. The client-side validation rules are in [Client Validation Rules](https://docs.margo.org/specification/margo-management-interface/desired-state/#client-validation-rules) in the specification.

### GET /api/v1/deployments/{deploymentId}/{digest}

Fetches one ApplicationDeployment YAML. Because the URL contains the digest, the content at a given URL never changes. That makes it safe to cache aggressively.

The response has `Content-Type: application/yaml`, `ETag: "<digest>"`, `Cache-Control: private, max-age=31536000, immutable`, and `Vary: Accept-Encoding`. If `Accept-Encoding` includes `gzip`, the response is compressed with `Content-Encoding: gzip`. If `If-None-Match` matches the ETag, you get `304`.

You get `404 deployment-not-found` in any of these cases: the digest is malformed, the deployment does not belong to that client, the digest is not that version's, or the content does not match the digest. Deployments outside the caller's scope get the same `404`, so the API does not leak whether other devices' deployments exist.

### GET /api/v1/bundles/{digest}

Fetches all the YAML files referenced by the State Manifest as a single gzip tar. Even a device with many deployments needs only one request.

The `Content-Type` is `application/vnd.margo.bundle.v1+tar+gzip`. The archive contains exactly the YAML files referenced by the State Manifest, named `<deploymentId>.yaml`. The cache headers are the same as for individual YAML, but the bundle is not compressed again.

Digests outside the 50 most recent bundles served to that client, or digests that do not exist, return `404 invalid-bundle`.

### POST /api/v1/deployments/{deploymentId}/status

Reports deployment status (Deployment Status). The device sends it whenever the state changes, during installation and after it finishes.

```json
{
  "deploymentId": "<UUID>",
  "workloadTargetId": "edge-01",
  "adoptedManifestVersion": 7,
  "status": {"state": "installed"},
  "components": [{"name": "hello-web", "state": "installed"}]
}
```

`workloadTargetId` is required and names the Workload Target the report is about (see [Request Body Attributes](https://docs.margo.org/specification/margo-management-interface/deployment-status/#request-body-attributes) in the specification). When a see-thru gateway reports for a child device, it writes the ID that joins parent and child with `/`, such as `gw-01/sensor-a`. For a deployment addressed to `gw-01/*`, it carries the ID of the child the gateway selected. If the gateway could not select any child, this demo puts the gateway's own ID there.

The first report for a deployment returns `201 Created`; later reports return `200 OK`. Malformed JSON returns `400 invalid-request`.

If the content is wrong, the API returns `422 semantic-error`. This covers an invalid state value, a missing or malformed `workloadTargetId`, a `deploymentId` that differs from the path, or a deployment that does not belong to this client. The same applies if `adoptedManifestVersion` is greater than the latest published value. If `components` has extra or missing entries (unknown names or omissions), you also get `422`.

For state values and error codes, see [Deployment statuses](deployment-statuses.en.md).

## Problem details (RFC 9457)

On error, the Workload Management API returns RFC 9457 problem details with `Content-Type` `application/problem+json` (see [Error Responses](https://docs.margo.org/specification/margo-management-interface/api-requirements-and-security/#error-responses) in the specification).

```json
{
  "type": "https://docs.margo.org/specification/problem-types#semantic-error",
  "title": "Semantic Error",
  "status": 422,
  "detail": "Request body includes a semantic error.",
  "instance": "/api/v1/deployments/<UUID>/status",
  "retryable": false,
  "backoffStrategy": "none",
  "errors": [{"field": "components", "message": "missing entry for component hello-web"}]
}
```

`type` has the form `https://docs.margo.org/specification/problem-types#<kind>`. Problems without a kind use `about:blank`.

`retryable` and `backoffStrategy` are determined by the status (see [Retry Semantics](https://docs.margo.org/specification/margo-management-interface/api-requirements-and-security/#retry-semantics) in the specification). `429`, `503`, and `500` get `retryable: true` and `backoffStrategy: exponential`, signaling that the request may succeed after a short wait. If `retryAfterSeconds` is set, a `Retry-After` header is added too. All other statuses get `retryable: false` and `backoffStrategy: none`.

The table below lists the problem types used by the Workload Management API (see [Problem Types](https://docs.margo.org/specification/problem-types/#registry) in the specification).

| `type` kind | Status | When |
|---|---|---|
| [`not-authorized`](https://docs.margo.org/specification/problem-types/#not-authorized) | 403 | Not in the accepted-client policy, or the relationship is inactive |
| [`invalid-request`](https://docs.margo.org/specification/problem-types/#invalid-request) | 400 | Invalid body or ID |
| [`semantic-error`](https://docs.margo.org/specification/problem-types/#semantic-error) | 422 | Semantic error |
| [`gateway-not-found`](https://docs.margo.org/specification/problem-types/#gateway-not-found) | 404 | The child device's parent is not registered |
| [`workload-target-not-found`](https://docs.margo.org/specification/problem-types/#workload-target-not-found) | 404 | No such deployment target or mapping |
| [`server-cannot-generate-response`](https://docs.margo.org/specification/problem-types/#server-cannot-generate-response) | 406 | Cannot satisfy `Accept` |
| [`deployment-not-found`](https://docs.margo.org/specification/problem-types/#deployment-not-found) | 404 | Individual YAML not found |
| [`invalid-bundle`](https://docs.margo.org/specification/problem-types/#invalid-bundle) | 404 | Bundle not found |
| [`about:blank`](https://docs.margo.org/specification/problem-types/#aboutblank-type-uri) | 404, 405, 429, 503 | Unknown path, method not allowed, rate limit, maintenance |

## Certificate issuing service endpoints

The certificate issuing service takes the device from trusting the management server to being trusted by it. It has three endpoints.

`GET /.well-known/margo` returns the discovery document (see [Discovery Document Endpoint](https://docs.margo.org/specification/identity/trust-bundle-and-discovery/#discovery-document-endpoint) in the specification). It responds with `200` or `304`.

`GET /.well-known/spiffe/bundle.json` returns the SPIFFE trust bundle (a key set in JSON Web Key Set format) ([Trust Bundle Retrieval Endpoint](https://docs.margo.org/specification/identity/trust-bundle-and-discovery/#trust-bundle-retrieval-endpoint)). It responds with `200`, `304`, or `404`.

`POST /enroll/v1/svid` accepts a certificate signing request in PKCS#10 format and returns an identity certificate. It is used in enrolled mode. It corresponds to [issuance by certificate signing request](https://docs.margo.org/specification/identity/credential-provisioning/#issuance-by-csr) in the specification, but the way the request is sent is specific to this demo. It responds with `201`, `400`, `401`, `403`, `409`, or `429`.

### GET /.well-known/margo

The discovery document is the first document a device reads. It contains the trust domain name and where to get the trust bundle.

```json
{"trustDomain": "margo.demo", "trustBundleUri": "https://192.168.150.1:9443/.well-known/spiffe/bundle.json"}
```

### GET /.well-known/spiffe/bundle.json

The trust bundle is the set of CA certificates a device uses to verify the management server's certificates.

```json
{
  "spiffe_sequence": 4,
  "spiffe_refresh_hint": 300,
  "keys": [{"kty": "EC", "crv": "P-256", "x": "...", "y": "...", "use": "x509-svid", "x5c": ["<Base64 of DER>"]}]
}
```

During a trust anchor rotation, the bundle contains two anchors, old and new, so that devices can verify certificates from either. If there is no anchor, you get `404 spiffe-bundle-not-found` (see [spiffe-bundle-not-found](https://docs.margo.org/specification/problem-types/#spiffe-bundle-not-found) in the specification).

When a device fetches the bundle while presenting its identity certificate, the Gateway records the bundle number that client has seen. During a rotation, this lets it confirm that the new bundle has reached every device.

The discovery document and the bundle share the same response headers: `Content-Type` is `application/json`, `ETag` is `"sha256:<SHA-256 of the body>"`, and `Cache-Control` is `no-cache`. If `If-None-Match` matches, the service returns `304`.

### POST /enroll/v1/svid

This is the endpoint where a device sends a certificate signing request and receives an identity certificate. The specification does not yet define a procedure for automating enrollment (see Future work in [Lifecycle Vocabulary](https://docs.margo.org/specification/identity/identity-lifecycle/#lifecycle-vocabulary)). So this demo provides its own endpoint to automate [issuance by certificate signing request](https://docs.margo.org/specification/identity/credential-provisioning/#issuance-by-csr) from the specification.

The request's `Content-Type` is `application/pkcs10`. The client sends this value, but the server does not check it.

There are three ways for a device to prove who it is, depending on the situation. The diagram below shows how the authentication method branches on the certificate presented over TLS.

```mermaid
flowchart LR
  q{"Certificate presented over TLS"} -->|"None"| tok["Authenticate with a Bearer token<br/>(first time)"]
  q -->|"This management server's identity certificate"| ren["Authenticate with the current identity certificate<br/>(renewal)"]
  q -->|"Factory certificate from a trusted manufacturer"| ztp["Check the claim<br/>(zero-touch onboarding)"]
  tok --> sign["Sign the certificate signing request<br/>201 and the chain"]
  ren --> sign
  ztp --> sign
```

The first time, the device adds `Authorization: Bearer <one-time enrollment token>`. For renewal, it omits `Authorization` and presents its current identity certificate over TLS. The first time with zero-touch onboarding, it also omits `Authorization` and presents the manufacturer's factory certificate (Initial Device Identifier, the certificate installed at the factory) over TLS. Zero-touch onboarding is a standalone mode extension specific to this demo.

On success, the service returns `201` and the certificate chain (leaf + issuing CA) with `Content-Type: application/pem-certificate-chain`. The issuer decides the SPIFFE ID and ignores any SAN written in the certificate signing request, so that a device cannot claim a different name on its own. For zero-touch onboarding, see [Adding devices with zero-touch onboarding](../using/zero-touch-onboarding.en.md).

The table below lists the statuses and problem types on failure.

| Status | `type` kind | Condition |
|---|---|---|
| `400` | `invalid-csr` | The certificate signing request cannot be read, its signature is invalid, or its key type or length is not allowed (only ECDSA P-256/P-384, Ed25519, and RSA 3072 bits or more are allowed; see [Cryptographic Requirements](https://docs.margo.org/specification/identity/svids/#cryptographic-requirements) in the specification) |
| `401` | `not-authenticated` | The presented identity certificate is invalid, the token is unknown or already used, or neither was provided |
| `401` | `not-authenticated` (zero-touch onboarding) | The presented certificate is neither an identity certificate nor a factory certificate from a trusted manufacturer |
| `403` | `not-authorized` | The identity certificate's client is not in the accepted-client policy, or the client is inactive |
| `403` | `device-not-claimed` | A valid factory certificate, but the operator has not claimed the device (zero-touch onboarding) |
| `405` | `method-not-allowed` | Anything other than `POST` (`Allow: POST`) |
| `409` | `acquisition-mode-mismatch` | The client is in `installed` mode |
| `409` | `client-id-conflict` / `not-supported` | In zero-touch onboarding, another device is using the claimed name / flightctl mode |
| `429` | `too-many-requests` | More than 30 requests per minute from one source IP |
| `500` | `internal-error` | Internal error |

## Vendor extension x-margo-demo-extensions

Some settings cannot be carried by Margo documents alone: polling, downtime, child devices, telemetry export, identity certificate renewal, and so on. This extension delivers them to authenticated clients. Following the specification's extension rules ([Specification Extensions](https://docs.margo.org/specification/extensibility/specification-extensions/)), it uses keys of the form `x-<name>-extensions`.

Standalone mode clients use it. Devices in flightctl mode have no Margo management client, so they do not.

### GET /api/v1/x-margo-demo-extensions/client-config

Fetches all per-device settings at once. Authentication is the same as for the Workload Management API: mutual TLS and the accepted-client policy. Unknown clients get `403 not-authorized`.

The response has `Content-Type: application/json`, `ETag: "sha256:<SHA-256 of the body>"`, and `Cache-Control: private, no-cache`. As with the State Manifest, a matching `If-None-Match` returns `304`. This lets the client check for settings changes cheaply.

Here is an example body (`ClientConfigExt`).

```json
{
  "settings": {
    "pollingIntervalSeconds": 15,
    "pollingWindows": [{"start": "08:00", "end": "18:00"}],
    "downtime": [{"start": "2026-12-11T01:00:00Z", "end": "2026-12-11T03:00:00Z", "reason": "maintenance"}],
    "declaredPeripherals": [],
    "declaredInterfaces": [],
    "children": [{"id": "sensor-a", "vendor": "Northstar Industrial Devices", "model": "NS-IO-200", "serial": "NSA-0001",
                  "cores": 2, "memoryGiB": 2, "storageGiB": 16, "reachable": true,
                  "peripherals": [{"type": "camera", "manufacturer": "Basler"}]}],
    "gatewayHostsWorkloads": false
  },
  "acquisitionMode": "enrolled",
  "renewAfter": "2026-12-11T09:00:00Z",
  "svidChain": "-----BEGIN CERTIFICATE-----...",
  "observability": {
    "export": false,
    "collectorConfig": "<device OTel collector config YAML>",
    "kubernetes": {
      "chart": "192.168.150.1:5050/margo/platform/charts/margo-otel-k8s:0.1.1",
      "namespace": "margo-observability",
      "values": {"image": "...", "config": "...", "revision": "<16 hex digits>", "deviceId": "edge-02"}
    }
  }
}
```

The values in the example only illustrate the shape. The table below explains each field.

| Field | Description |
|---|---|
| `settings` | `ClientSettings` (see the [configuration reference](configuration.en.md#clientsettings)) |
| `acquisitionMode` | `installed` or `enrolled` |
| `role` | The client's role (`device` / `gateway`). Zero-touch onboarded devices learn their role from this |
| `renewAfter` | Identity certificates issued before this time need renewal |
| `svidChain` | The most recently issued certificate chain (public information). Used to hand over a chain signed through a manual certificate signing request |
| `observability.export` | Whether export to the central collector is allowed |
| `observability.collectorConfig` | The device's OTEL collector configuration |
| `observability.kubernetes` | Only for devices labeled `margo.org/k8s=true`. The Helm chart and values for the in-cluster collector |
