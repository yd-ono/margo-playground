[日本語](api-playground.md) | **English**

# API playground

This document explains how to send real requests over mutual TLS to the Margo Workload Management API from the "API playground" page, and how to understand the responses.

Behind the scenes, a device's management client has many exchanges with the management server. The playground lets you try these normally invisible exchanges by hand, one at a time.
When you read the specification and wonder "does it really respond like this?", you can check on the spot.

## How it works

Playground requests are not sent directly from the browser to the Workload Management API.
The browser has no certificate, so the Gateway sends them on its behalf, acting as a device. The following diagram shows the flow.

```mermaid
sequenceDiagram
  autonumber
  participant U as "User (browser)"
  participant G as "Gateway (POST /wfm/v1/playground)"
  participant W as "Workload Management API (192.168.150.2:443)"
  U->>G: Choose a request and click "Send"
  G->>W: Connect over mutual TLS with the identity certificate of the virtual device ui-playground and send the request
  W-->>G: Response (status, headers, body)
  G-->>U: Show what was sent and what came back
```

The sender is the virtual device `ui-playground`.
The Gateway holds an identity certificate for this virtual device and connects over mutual TLS to the real Workload Management API (`https://192.168.150.2:443`).
In other words, the requests go through the same front door, under the same rules, as a real device. The API this page uses is `POST /wfm/v1/playground`.

The virtual device is created the first time you send a request, and removed when you click "Reset".

You can change the certificate used for sending.
Besides the "valid ui-playground certificate", you can choose options such as "no certificate" or "certificate from an untrusted CA" to see how the management server rejects an illegitimate peer.

To try requests related to ApplicationDeployments, you first need to deploy something to the virtual device.
Deploy with "→ Deploy to ui-playground from the catalog" on the page, and you can then try fetching the State Manifest and the bundle.

## Requests you can try

The requests are divided into four groups that follow a device's life.
A device reports its capabilities (1), receives instructions (2) and reports the results (3). Underlying all of these is identity verification (4).

The screen below has "Get the State Manifest" from group 2 selected.

![The API playground, with the request list, the send line, the certificate choice and Add header numbered](../../images/screens/en/playground.png)

- ① The requests you can try. Click one to load it on the right.
- ② The method and path. You can edit them before clicking "Send".
- ③ Choose the certificate to send with. Besides the valid one, you can choose certificates that will be rejected.
- ④ "Add header" adds a header to send.

The following table lists the requests you can try and what each one lets you check. Links to the relevant parts of the specification are included.

| Group | Request | What it checks | Specification |
|---|---|---|---|
| 1. Profiles | Report a profile | 201 the first time, 200 the second time (replacement) | [Profiles](https://docs.margo.org/specification/margo-management-interface/profiles/#response-codes) |
| | Duplicate keys (422) | Semantic errors return 422 with `errors[]` | [semantic-error](https://docs.margo.org/specification/problem-types/#semantic-error) |
| | Child before parent (404) | The parent comes first. 404 `gateway-not-found`. A child ID is sent with `/` as `%2F` in the URL | [Route Parameters](https://docs.margo.org/specification/margo-management-interface/profiles/#route-parameters), [See-thru gateways](https://docs.margo.org/specification/margo-management-interface/profiles/#see-thru-gateways) |
| | Put a profile mapping | Profile mapping (the specification states only the intent) | [Profile Mapping](https://docs.margo.org/specification/margo-management-interface/profile-mapping/) |
| | Delete the profile | 204; sending it again returns 404 `workload-target-not-found` | [workload-target-not-found](https://docs.margo.org/specification/problem-types/#workload-target-not-found) |
| 2. Desired state | Get the State Manifest | `manifestVersion`, ETag, `Cache-Control: private` | [Endpoints: State Manifest](https://docs.margo.org/specification/margo-management-interface/desired-state/#endpoints-state-manifest) |
| | Conditional GET (304) | Sending the ETag in `If-None-Match` returns 304 | [State Manifest Endpoint](https://docs.margo.org/specification/margo-management-interface/desired-state/#state-manifest-endpoint) |
| | Unsupported Accept (406) | An unsupported `Accept` returns 406 | [Request Headers](https://docs.margo.org/specification/margo-management-interface/desired-state/#request-headers) |
| | Get an ApplicationDeployment YAML | The body's sha256 matches the digest in the URL; `immutable` caching | [Endpoints: Individual Deployment YAML](https://docs.margo.org/specification/margo-management-interface/desired-state/#endpoints-individual-deployment-yaml) |
| | Get with gzip | `Content-Encoding: gzip`, `Vary` | [Content-Addressable Endpoints](https://docs.margo.org/specification/margo-management-interface/desired-state/#content-addressable-endpoints) |
| | Get the bundle (tar.gz) | Contains exactly the referenced YAML files | [Endpoints: Deployment Bundle](https://docs.margo.org/specification/margo-management-interface/desired-state/#endpoints-deployment-bundle) |
| | Unknown digest (404) | 404 `deployment-not-found` / `invalid-bundle` | [deployment-not-found](https://docs.margo.org/specification/problem-types/#deployment-not-found) |
| 3. Status | Report deployment status | 201 the first time, 200 after that. The body always carries `workloadTargetId` (which Workload Target the report is about) | [Deployment Status](https://docs.margo.org/specification/margo-management-interface/deployment-status/#response-codes) |
| | Invalid state (422) | A state not in the enumeration returns 422 | [Status Attributes](https://docs.margo.org/specification/margo-management-interface/deployment-status/#status-attributes) |
| 4. Authentication | No client certificate | Rejected in the TLS handshake | [Identity and Authentication](https://docs.margo.org/specification/margo-management-interface/api-requirements-and-security/#identity-and-authentication) |
| | Certificate for another management server | An identity certificate outside this management server's namespace is rejected | [Recognition by the Workload Fleet Manager](https://docs.margo.org/specification/identity/wfm-identity-profile/#recognition-by-the-wfm) |
| | Certificate from an untrusted CA | Rejected if it does not chain to the bundle, even when the ID is correct | [Certificate Validation](https://docs.margo.org/specification/identity/tls-requirements/#certificate-validation) |

If this is your first time, try the first two requests in group 2 one after the other.
Send the second request with the ETag returned by the first, and you get 304. This lets you experience the mechanism that saves a device from downloading unnecessary data when nothing has changed.

## Reading the responses

The result area shows what was actually sent and what came back (status, headers and body).
Margo responses carry a lot of meaning in their headers, so the main headers come with explanations on screen.

The screen below is the result of fetching the State Manifest.

![The result of a request, with the status, the response headers and the response body numbered](../../images/screens/en/playground-response.png)

- ① The status. It also shows the certificate you sent and the ID in the management server's certificate.
- ② The response headers. The main ones have their meaning on the right.
- ③ The response body.

The following table lists the most important headers and what they mean.

| Header | Meaning |
|---|---|
| `ETag` | The sha256 of the body (a strong ETag). Send it in `If-None-Match` next time to find out whether anything has changed |
| `Cache-Control` | The list must be revalidated every time (`private`, `no-cache`); ApplicationDeployments and bundles never change (`immutable`) |
| `Content-Type` | The data format defined by Margo |
| `Retry-After` | Do not retry until this many seconds have passed (429 / 503) |
| `Vary` | The content returned depends on `Accept` / `Accept-Encoding` |
| `Location` | The URL of the created data |

On errors, the body contains RFC 9457 problem details (`type`, `title`, `status`, `detail`) ([Error Responses](https://docs.margo.org/specification/margo-management-interface/api-requirements-and-security/#error-responses)).
Because errors come back in a fixed shape, a device can determine what happened mechanically, just by looking at `type`.
The list of `type` values is in [Workload Management API and certificate issuing service](../references/wm-api.en.md) and in the specification's [Problem Types](https://docs.margo.org/specification/problem-types/).

## Trying retry behavior

When the management server is busy or under maintenance, many devices retrying at once would make things even harder for it.
So the specification defines rules for the management server to tell devices when they may retry ([Retry Semantics](https://docs.margo.org/specification/margo-management-interface/api-requirements-and-security/#retry-semantics)).

You can try these rules with the switches in "Management server settings".
When a switch is on, retry instructions are returned both for requests from the playground and for requests from devices.

![The Management server settings, with maintenance mode and rate limiting numbered](../../images/screens/en/settings.png)

- ① Turn on the "Maintenance mode" switch and the management server returns 503.
- ② Enter a number of requests per minute under "Rate limiting" and requests beyond it get 429. 0 means no limit.

Turn on "Maintenance mode — 503", and the management server returns 503.
The response includes `Retry-After`, `retryable: true` and `backoffStrategy: exponential`.
While maintenance mode is on, "Maintenance (503)" is shown at the top of the screen.

Set a limit (for example, 2 requests per minute) in "Rate limiting — 429", and requests beyond it get 429 with `Retry-After`.

The following diagram shows how a client should behave when it receives a retry instruction.

```mermaid
sequenceDiagram
  participant C as Client
  participant W as Workload Management API
  C->>W: Request
  W-->>C: "503 or 429 (Retry-After: N seconds)"
  Note over C: Do not retry until N seconds have passed
  C->>W: Retry
  W-->>C: 200
```

What matters is that the client properly waits the number of seconds in `Retry-After`. If clients follow this, the management server can recover from congestion.
