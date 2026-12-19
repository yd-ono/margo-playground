[日本語](conformance-checks.md) | **English**

# Conformance checks reference

The Gateway has 45 built-in conformance checks. Over real mutual TLS connections, they call the Workload Management API and the certificate issuing service (Margo Identity Service) and confirm that they respond as the Margo specification prescribes. This chapter explains how to run the checks and what each one checks.

It is for readers who want to interpret the check results, or who want to know which parts of the specification their own client touches. The implementation is in `src/internal/gateway/conformance.go` (`RunConformance`).

The checks cover only the interfaces defined by the Margo specification. Custom extensions such as zero-touch onboarding and fleets, and features of the management server (Workload Fleet Manager), are out of scope. The same checks run in both modes, because in flightctl mode the Workload Management API and the certificate issuing service work just as they do in standalone mode.

The 45 checks fall into seven areas: 7 for identity and TLS, 10 for profiles, 12 for desired state, 7 for deployment status, 2 for retry semantics, 2 for the trust bundle and discovery, and 5 for credential acquisition.

## How to run the checks

You can run the checks from the UI's Spec conformance screen. You can also call the northbound API directly:

```console
curl -X POST http://127.0.0.1:8480/wfm/v1/conformance/run
```

The response contains the number passed, the total, the run time, and an array of results, one per check.

```json
{
  "passed": 45,
  "total": 45,
  "at": "2026-12-11T09:30:00Z",
  "results": [
    {"id": "tls-1", "area": "Identity & TLS", "title": "...", "spec": "...", "passed": true, "detail": "...", "exchange": ["..."]}
  ]
}
```

Each element of `results` has the following fields:

- `id` is the check ID, the same ID as in the lists in this chapter.
- `area` is the area, as an English category name.
- `title` describes what is checked (in English).
- `spec` is the part of the specification the check is based on.
- `passed` is whether the check passed.
- `detail` explains the result.
- `exchange` is the record of the requests and responses actually sent and received.

When a check fails, read `detail` first, then look at the actual exchange in `exchange` to track down the cause.

## What happens during a run

The checks must call the Workload Management API under the same conditions as a real client. So on each run they create temporary clients and clean them up afterwards. The diagram below shows the flow.

```mermaid
sequenceDiagram
  autonumber
  participant U as UI or curl
  participant G as Gateway (check runner)
  participant W as Workload Management API (127.0.0.1:8443)
  participant M as Certificate issuing service (127.0.0.1:9443)
  U->>G: POST /wfm/v1/conformance/run
  Note over G: Add temporary clients<br/>conformance-probe and conformance-enroll<br/>Turn off maintenance mode and rate limiting
  G->>W: Identity, profile, desired state, status report, and retry checks
  G->>M: Discovery, bundle, and credential acquisition checks
  Note over G: Delete the temporary clients and their deployment targets and deployments<br/>Restore global settings to their pre-run values
  G-->>U: Results (passed, total, results)
```

There are two temporary clients. `conformance-probe` is an installed-mode client holding an identity certificate (SPIFFE Verifiable Identity Document) with a 1-hour lifetime. `conformance-enroll` uses enrolled mode and holds a one-time token. Both are added to the admission policy. They connect to the Workload Management API at `https://127.0.0.1:8443` and to the certificate issuing service at `https://127.0.0.1:9443`.

At the start, the checks turn off maintenance mode and rate limiting. `retry-1` and `retry-2` each turn one of them on temporarily. At the end, the checks delete the clients they added along with those clients' deployment targets and deployments, and restore the global settings to their pre-run values.

Because global settings are changed temporarily during a run, real devices communicating at the same time may briefly receive `503` or `429`.

## List of checks

What follows is the list of checks by area. Every table has three columns, "ID", "Check", and "Specification"; "Specification" links to the heading of the Margo specification the check is based on. The `spec` field of each check result points to the same place, written in English.

### Identity and TLS (Identity & TLS)

This area checks that the Workload Management API talks only to the right parties. It checks that requests without a certificate, old TLS versions, identity certificates from another namespace, and certificates from an untrusted CA are each rejected.

| ID | Check | Specification |
|---|---|---|
| `tls-1` | A request that does not present a client identity certificate is rejected | [Identity and Authentication](https://docs.margo.org/specification/margo-management-interface/api-requirements-and-security/#identity-and-authentication), [Certificate Validation](https://docs.margo.org/specification/identity/tls-requirements/#certificate-validation) |
| `tls-2` | TLS 1.2 cannot connect (TLS 1.3 is the default, and downgrade is disabled) | [Minimum TLS Baseline](https://docs.margo.org/specification/identity/tls-requirements/#minimum-tls-baseline) |
| `tls-3` | An identity certificate outside this management server's namespace is rejected (recognition by the management server) | [recognition by the management server](https://docs.margo.org/specification/identity/wfm-identity-profile/#recognition-by-the-wfm) |
| `tls-4` | A certificate that does not chain to the trust bundle is rejected | [identity certificate validation](https://docs.margo.org/specification/identity/svids/#x509-svid-validation) |
| `tls-5` | The client authenticates the management server by the SPIFFE ID `spiffe://<td>/margo/wfm/<wfm-id>` | [recognition by the management client](https://docs.margo.org/specification/identity/wfm-identity-profile/#recognition-by-the-wfm-client) |
| `authz-1` | Even with a valid identity certificate, a client not in the admission policy gets `403 not-authorized` | [Authorization](https://docs.margo.org/specification/identity/wfm-identity-profile/#authorization), [not-authorized](https://docs.margo.org/specification/problem-types/#not-authorized) |
| `authz-2` | Once the client relationship is retired (retire), even a still-valid certificate is rejected (`403`) | [Lifecycle](https://docs.margo.org/specification/identity/wfm-identity-profile/#lifecycle) |

### Profiles (Profile)

This area checks the API through which a device reports its device capabilities (Profile). Besides accepting and replacing valid reports, it checks how broken reports and duplicate keys are answered, and how see-thru gateway parents and children are handled.

| ID | Check | Specification |
|---|---|---|
| `prof-1` | A profile `PUT` creates a deployment target (`201 Created`) | [Response Codes of Profiles](https://docs.margo.org/specification/margo-management-interface/profiles/#response-codes) |
| `prof-2` | Another `PUT` replaces the profile entirely (`200 OK`) | [Route and HTTP Methods of Profiles](https://docs.margo.org/specification/margo-management-interface/profiles/#route-and-http-methods) |
| `prof-3` | A broken body is answered with `400 invalid-request` (RFC 9457) | [invalid-request](https://docs.margo.org/specification/problem-types/#invalid-request) |
| `prof-4` | Duplicate characteristic keys are a semantic error (`422`, with `errors[]`) | [Characteristic Attributes](https://docs.margo.org/specification/margo-management-interface/profiles/#characteristic-attributes), [semantic-error](https://docs.margo.org/specification/problem-types/#semantic-error) |
| `prof-5` | Unknown specification extensions are ignored and do not cause ingestion to fail | [Specification Extensions](https://docs.margo.org/specification/extensibility/specification-extensions/), [Specification Extensions of Profiles](https://docs.margo.org/specification/margo-management-interface/profiles/#specification-extensions) |
| `prof-6` | A child profile whose parent is not registered gets `404 gateway-not-found` | [See-thru gateways](https://docs.margo.org/specification/margo-management-interface/profiles/#see-thru-gateways) |
| `prof-7` | see-thru gateway: the parent can be registered first, followed by the child sent as `gw%2Fchild` (`201`), which is recorded decoded as `gw/child` | [Route Parameters of Profiles](https://docs.margo.org/specification/margo-management-interface/profiles/#route-parameters), [How a see-thru gateway reports profiles](https://docs.margo.org/specification/margo-management-interface/profiles/#how-a-see-thru-gateway-reports-profiles) |
| `prof-8` | A workloadTargetId with disallowed characters is rejected | [Route Parameters of Profiles](https://docs.margo.org/specification/margo-management-interface/profiles/#route-parameters) |
| `prof-9` | `DELETE` of a child profile (`gw%2Fchild`) returns `204`; a nonexistent deployment target returns `404 workload-target-not-found` | [Response Codes of Profiles](https://docs.margo.org/specification/margo-management-interface/profiles/#response-codes), [workload-target-not-found](https://docs.margo.org/specification/problem-types/#workload-target-not-found) |
| `map-1` | `PUT` / `DELETE` of a profile mapping (informative) | [Profile Mapping](https://docs.margo.org/specification/margo-management-interface/profile-mapping/#route-and-http-methods) |

### Desired state

This area checks the API through which a device receives its desired state (Desired State). It covers the headers and caching of the State Manifest (the list of a device's ApplicationDeployments), the digests of individual YAML and bundles, and how deletion is conveyed.

| ID | Check | Specification |
|---|---|---|
| `ds-1` | The first State Manifest has `manifestVersion` 1, `bundle` set to `null`, and no deployments | [Response Body Attributes](https://docs.margo.org/specification/margo-management-interface/desired-state/#response-body-attributes) |
| `ds-2` | State Manifest headers: `Content-Type`, a strong `ETag` matching the body's digest, and `Cache-Control: private` | [Protocol: ETag and Caching](https://docs.margo.org/specification/margo-management-interface/desired-state/#protocol-etag-and-caching) |
| `ds-3` | The State Manifest is serialized deterministically (RFC 8785 JCS) | [State Manifest Endpoint](https://docs.margo.org/specification/margo-management-interface/desired-state/#state-manifest-endpoint) |
| `ds-4` | Sending the current ETag in `If-None-Match` returns `304 Not Modified` | [Response Codes](https://docs.margo.org/specification/margo-management-interface/desired-state/#response-codes) |
| `ds-5` | An unsupported `Accept` gets `406 server-cannot-generate-response` | [Request Headers](https://docs.margo.org/specification/margo-management-interface/desired-state/#request-headers) |
| `ds-6` | Adding a deployment publishes a higher `manifestVersion` and references to the bundle and deployments | [Response Body Attributes](https://docs.margo.org/specification/margo-management-interface/desired-state/#response-body-attributes) |
| `ds-7` | Individual YAML: the body's digest matches the digest in the URL, with an `ETag` and immutable caching directives | [Individual Deployment YAML](https://docs.margo.org/specification/margo-management-interface/desired-state/#endpoints-individual-deployment-yaml) |
| `ds-12` | An ApplicationDeployment names its Workload Target in `metadata.workloadTargetId`; the value equals the (decoded) route used to report the Profile | [Metadata Attributes](https://docs.margo.org/specification/margo-management-interface/desired-state/#metadata-attributes), [Route Parameters of Profiles](https://docs.margo.org/specification/margo-management-interface/profiles/#route-parameters) |
| `ds-8` | An unknown digest gets `404 deployment-not-found` | [deployment-not-found](https://docs.margo.org/specification/problem-types/#deployment-not-found) |
| `ds-9` | Bundle: a gzip tar containing exactly the referenced YAML, with a matching digest | [Deployment Bundle](https://docs.margo.org/specification/margo-management-interface/desired-state/#endpoints-deployment-bundle) |
| `ds-10` | An unknown bundle digest gets `404 invalid-bundle` | [invalid-bundle](https://docs.margo.org/specification/problem-types/#invalid-bundle) |
| `ds-11` | Deletion is conveyed solely by the deployment's absence from the new State Manifest | [Response Codes of Individual Deployment YAML](https://docs.margo.org/specification/margo-management-interface/desired-state/#response-codes-1) |

### Deployment status

This area checks the API through which a device reports deployment status (Deployment Status). It checks response codes, validation of the report's shape, and aggregation of the overall state.

| ID | Check | Specification |
|---|---|---|
| `st-1` | The first status report returns `201 Created`, and later ones `200 OK` | [Response Codes](https://docs.margo.org/specification/margo-management-interface/deployment-status/#response-codes) |
| `st-2` | `components` needs one entry per component (`422` if any are missing) | [Component Attributes](https://docs.margo.org/specification/margo-management-interface/deployment-status/#component-attributes) |
| `st-3` | An invalid state value is a semantic error (`422`) | [Status Attributes](https://docs.margo.org/specification/margo-management-interface/deployment-status/#status-attributes) |
| `st-4` | A broken body gets `400 invalid-request` | [Response Codes](https://docs.margo.org/specification/margo-management-interface/deployment-status/#response-codes) |
| `st-5` | An `adoptedManifestVersion` beyond the published number is rejected (`422`) | [Adopted Manifest Version](https://docs.margo.org/specification/margo-management-interface/deployment-status/#adopted-manifest-version) |
| `st-7` | `workloadTargetId` is required in a status report (`422` when missing) | [Request Body Attributes](https://docs.margo.org/specification/margo-management-interface/deployment-status/#request-body-attributes) |
| `st-6` | The overall state reflects the most severe component state | [Status Attributes](https://docs.margo.org/specification/margo-management-interface/deployment-status/#status-attributes) |

### Retry semantics

This area checks that when the Gateway is busy or unavailable, it correctly tells devices "wait, then retry". Both checks are based on [Retry Semantics](https://docs.margo.org/specification/margo-management-interface/api-requirements-and-security/#retry-semantics).

`retry-1` checks that a `503` carries `Retry-After`, `retryable=true`, and `backoffStrategy=exponential`. `retry-2` checks that a `429` carries the same three.

### Trust bundle and discovery (Trust bundle & discovery)

This area checks the entry points of the certificate issuing service, where a device first obtains its trust information.

`mis-1` checks that the discovery document can be fetched over HTTPS (verified with the initial trust anchor) and contains `trustDomain` and an https `trustBundleUri` (see [Discovery Document Endpoint](https://docs.margo.org/specification/identity/trust-bundle-and-discovery/#discovery-document-endpoint)).

`mis-2` checks that the SPIFFE bundle contains x509-svid CA anchors, `spiffe_sequence`, and a refresh hint, and returns `304` for `If-None-Match` (see [Bundle Contents and Distribution](https://docs.margo.org/specification/identity/trust-bundle-and-discovery/#bundle-contents-and-distribution)).

### Credential acquisition

This area checks how a device obtains and renews its identity certificate. It covers five situations: a valid enrollment, token reuse, an invalid certificate signing request (Certificate Signing Request), a request without authorization, and renewal.

| ID | Check | Specification |
|---|---|---|
| `enr-1` | enrolled mode: a certificate signing request and a one-time enrollment token yield a chain certifying the device key. The issuer, not the signing request, decides the SPIFFE ID | [issuance by certificate signing request](https://docs.margo.org/specification/identity/credential-provisioning/#issuance-by-csr), [Chain Ingestion](https://docs.margo.org/specification/identity/credential-provisioning/#chain-ingestion) |
| `enr-2` | The enrollment token is single-use, and reuse is rejected | [Initial-Trust Anchors and Pins](https://docs.margo.org/specification/identity/credential-provisioning/#initial-trust-anchors-and-pins) |
| `enr-3` | A signing request with an invalid proof of possession (signature), or one that does not meet the key requirements of the Margo identity and authorization framework (Margo Identity and Authorization Framework), is rejected | [Cryptographic Requirements](https://docs.margo.org/specification/identity/svids/#cryptographic-requirements) |
| `enr-4` | A request with no authorization at all is rejected | [Precondition](https://docs.margo.org/specification/identity/credential-provisioning/#precondition) |
| `enr-5` | Renewal: a new signing request authenticated with the current identity certificate is signed, and the renewed identity certificate is accepted by the Workload Management API | [Operator Provisioning Playbook](https://docs.margo.org/specification/identity/identity-lifecycle/#operator-provisioning-playbook) |
