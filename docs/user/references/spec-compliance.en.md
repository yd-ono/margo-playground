[日本語](spec-compliance.md) | **English**

# Mapping Margo specification requirements to the implementation

This chapter is a mapping table that shows, for each requirement of the Margo specification, where this demo implements it and how it was verified. It is for readers who want to confirm "does this demo really follow the specification?", and for those looking for where in the code a given passage of the specification lives.

The target specification is Preview Release 4: the set of documents in `references/specification` (commit `21f6129`, 2026-12-15). It includes Workload Management API 1.0.0-rc.4, Trust Bundle API 1.0.0-rc.4, and the pre-draft documents. In Preview Release 4 the requirements specific to Compose and Helm were split out of the core into deployment technology specifications ([Deployment Technology Specifications Registry](https://docs.margo.org/deployment-technology-specifications/registry)). Those two are also in scope and are fetched into `references/deployment-specification-compose` (commit `86b0f84`) and `references/deployment-specification-helm` (commit `37de1f2`). Both carry specification version 1.0.0-rc.4. Rows whose "Specification" column points to github.com are requirements of those two specifications. Verification is done either by automated checks (`go test` and the UI's conformance checks) or by confirming behavior on this demo's real machines. IDs such as `tls-1` that appear in the tables are IDs of the 45 conformance checks; you can look up their meaning in the [conformance checks reference](conformance-checks.en.md).

This demo has two modes. standalone is the reference setup that fully reproduces the Margo specification, and flightctl is a setup that makes existing software (flightctl) conform to the Margo specification. How the two differ in their relationship to the specification is explained in the last section, [Deployment modes and the specification](#deployment-modes-and-the-specification).

## Overview

Before getting into the tables, let's see in one diagram where each area of the specification shows up in the demo. It shows the path a package created by an app developer takes through the registry and the management server (Workload Fleet Manager) to reach a device.

```mermaid
flowchart LR
  subgraph dev["App developer"]
    pkg["Application Package<br/>(margo.yaml and components)"]
  end
  reg["Application Registry<br/>(OCI registry)"]
  subgraph wfm["Management server (margo-gateway)"]
    cat["Catalog and placement decisions"]
    wm["Workload Management API"]
    mis["Certificate issuing service (identity)"]
  end
  subgraph device["Device"]
    cli["Management client"]
    otel["OTEL collector"]
  end
  pkg -->|"push"| reg
  reg -->|"fetch and verify"| cat
  cat --> wm
  cli <-->|"Profile, State Manifest, status"| wm
  cli <-->|"trust bundle, identity certificate"| mis
  cli -->|"fetch components"| reg
  otel -->|"only when allowed"| central["Central collector"]
```

From left to right, the areas of the specification in the diagram correspond to the sections of this chapter:

- App descriptions and packages are handled by `src/pkg/margo/validate.go`, `src/pkg/oci`, and the catalog (see [Application Description, Package, and Registry](#application-description--application-package--registry)).
- Placement decisions are `src/pkg/margo/match.go` and `EvaluatePlacement` (see [Placement](#placement)).
- The management-server side of the Workload Management API is `src/internal/gateway/wfmapi.go` (see [Workload Management API](#workload-management-api-management-server-side--gateway)).
- The device-side management client (Workload Fleet Manager Client) is `src/internal/client` (see [Management client](#management-client-device-side)).
- Identity is `src/pkg/spiffe`, `identity.go`, and `mis.go` (see [Identity](#identity-margo-identity-and-authorization-framework)).
- Observability is the OTEL collector on the device and `margo-otel-k8s` (see [Observability](#observability)).

All the tables that follow are read the same way. "Requirement" summarizes what the specification asks for, and "Specification" links to the relevant heading in the official documentation ([docs.margo.org](https://docs.margo.org/)). "Implementation" gives function or file names, and "Verification" describes how it was confirmed.

## Application Description / Application Package / Registry

To distribute an app, you first have to describe it correctly, package it in the prescribed form, and place it in a registry. The requirements in this section cover validating the application description (`margo.yaml`) and handling the application package (Application Package) and the registry.

Most of the verification is done with `go test`, using the valid and invalid examples from the specification.

| Requirement | Specification | Implementation | Verification |
|---|---|---|---|
| Structure and required attributes of the Application Description; formats of id, revision, timeout, and email; `apiVersion` v1 | [Top-level Attributes](https://docs.margo.org/specification/applications/application-description/#top-level-attributes) | `pkg/margo/validate.go` `ParseApplicationDescription` | Accepts the 2 valid examples from the specification and rejects the invalid ones (`go test`) |
| Per-operator rules for match expressions (whether values, property, and itemSelector are required; type agreement; a single number) | [Match expression rules](https://docs.margo.org/specification/applications/application-description/#match-expression-rules) | `validateMatchExpression` | Same as above |
| Parameter targets must point to existing components; references to parameters and schemas in configuration | [Parameter Attributes](https://docs.margo.org/specification/applications/application-description/#parameter-attributes), [Configuration Attributes](https://docs.margo.org/specification/applications/application-description/#configuration-attributes) | Same as above | Same as above |
| Value validation (Text, Boolean, Integer, Double, Select, allowEmpty, min/max, precision, regex, multiselect). Values that are absent are omitted from the deployment specification | [Schema Attributes](https://docs.margo.org/specification/applications/application-description/#schema-attributes) | `CoerceAndValidate`, `buildParameters` | `422` with per-field errors in the wizard and the API |
| Immutable settings cannot be changed after installation | [Setting Attributes](https://docs.margo.org/specification/applications/application-description/#setting-attributes) | `buildParameters(prev)` and locking in the UI | Confirmed `422` on real machines |
| Extensions for the management server are ignored and not passed on. Extensions for devices (deploymentProfile, component) are passed on | [Specification extensions](https://docs.margo.org/specification/applications/application-description/#specification-extensions) | `WFMExtensions` / `Extensions` inline | Line Monitor sample |
| Registry: tag list (n/last), manifests, blobs, digest verification | [List Margo Application Package Versions](https://docs.margo.org/specification/applications/application-registry/#list-margo-application-package-versions) | `pkg/oci`, `RegisterPackage` | registry channel of the Interface monitor |
| Manifest artifactType, empty config, Margo media types, tag = `metadata.version` | [Application Package Manifest](https://docs.margo.org/specification/applications/application-registry/#application-package-manifest), [Margo-Specific Media Types](https://docs.margo.org/specification/applications/application-registry/#margo-specific-media-types) | `fetchVersion` | Registration is rejected if they do not match |
| App developer's push procedure | [Uploading an Application Package](https://docs.margo.org/specification/applications/application-registry/#uploading-an-application-package) | `PublishPackage` (UI / `margo-gateway publish`) | Publishing the samples |
| Compose Archive: artifactType, single layer, annotations, exactly one top-level directory, `compose.yaml`, safety of paths and links, stripping setuid, digest verification before extraction | [Compose Archive Structure](https://github.com/margo/deployment-specification-compose/blob/pre-draft/specification/applications/application-registry.md#compose-archive-structure), [Security Constraints](https://github.com/margo/deployment-specification-compose/blob/pre-draft/specification/applications/application-registry.md#security-constraints), [Integrity Verification](https://github.com/margo/deployment-specification-compose/blob/pre-draft/specification/applications/application-registry.md#integrity-verification) | `FetchComposeComponent`, `ValidateComposeArchive` (on both the management server and the device) | Created and verified with `push-compose` |
| Helm (Chart API v2; no hooks, lookup, or CRDs) | [Special Constraints (Helm)](https://github.com/margo/deployment-specification-helm/blob/pre-draft/README.md#special-constraints), [Workload Target Requirements Supplemental Material (Helm)](https://github.com/margo/deployment-specification-helm/blob/pre-draft/specification/margo-workload-targets/workload-target-requirements.md) | The sample chart. standalone uses the client's `helm upgrade --install`; flightctl uses a flightctl Helm app (both on MicroShift) | `installed` on edge-02 (both modes) |

## The UI experience

The specification defines APIs, so it says nothing about screens. Even so, this demo lets you experience the ideas of the specification through its screens.

You can create an ApplicationDeployment (the deployment instruction for one app) on the deploy screen by switching between a form and YAML (see [ApplicationDeployment YAML Definition](https://docs.margo.org/specification/margo-management-interface/desired-state/#applicationdeployment-yaml-definition) in the specification). Previews use `POST /wfm/v1/deployments` (`dryRun`), and YAML is interpreted by `POST /wfm/v1/deployments/yaml` (parse / preview / create).

You can try out the [Workload Management API](https://docs.margo.org/specification/margo-management-interface/workload-management-api-1.0.0-rc.4/) as a whole in the API playground (`POST /wfm/v1/playground`). It sends real mutual TLS requests in four ways: with the identity certificate (SPIFFE Verifiable Identity Document) of the virtual client `ui-playground`, with no certificate, with another management server's identity certificate, and with an identity certificate from an invalid CA.

Your guides across all areas are the Margo spec tour and the "Margo specification" notes on each screen. The tour has 40 items in total: 11 [user stories from margo.org](https://margo.org/about/#interoperability) and 29 items covering every area of the specification.

## Placement

Placement is the decision about which devices an app may be installed on. An application description can state the device conditions the app needs (placement constraints). The specification defines how these conditions are evaluated and where.

First, `deploymentProfile.key` is evaluated with Exists. In other words, the deployment technology is determined only by whether the key is present (see [DeploymentProfile Attributes](https://docs.margo.org/specification/applications/application-description/#deploymentprofile-attributes)). The implementation is `EvaluatePlacement`, verified by the wizard and the API returning `422`.

Next is how match expressions combine. Rule sets are joined with OR, and expressions within them with AND. All operators are supported, as are itemSelector for ContainsAll and ContainsAny, and JSON Pointer. In against an array of objects is false, and matching is case-sensitive (see [PlacementConstraints Attributes](https://docs.margo.org/specification/applications/application-description/#placementconstraints-attributes) and [Object Array Item Matching](https://docs.margo.org/specification/applications/application-description/#object-array-item-matching)). The implementation is `pkg/margo/match.go`, verified by 12 `go test` cases.

Finally, the device also evaluates the placement constraints before deploying (see [PlacementConstraints Attributes of ApplicationDeployment](https://docs.margo.org/specification/margo-management-interface/desired-state/#placementconstraints-attributes)). This lets a device refuse on its own a deployment instruction that slipped past the management server's check.

In standalone mode, the client's `Runtime.Adopt` reports `PLACEMENT_CONSTRAINTS_NOT_SATISFIED`. In flightctl mode, the flightctl adapter, acting as the management client, holds back applying it to flightctl and reports the same code (`SyncClient`, `adaptDevice`). Both were verified with a forced deployment (both modes).

## Workload Management API (management server side = Gateway)

The Workload Management API is the one and only channel through which the management server and devices talk. The requirements in this section are what the Gateway must honor as the server. They include the transport, how the other party is verified, each endpoint's responses, and the shape of errors.

The last column gives the IDs of the conformance checks that verify each requirement. When you run the conformance checks in the UI, the results are shown under the same IDs.

| Requirement | Specification | Implementation | Verification (conformance check IDs) |
|---|---|---|---|
| HTTP/1.1, port 443, mutual TLS (TLS 1.3 by default; fallback to 1.2 disabled) | [Transport](https://docs.margo.org/specification/margo-management-interface/api-requirements-and-security/#transport), [Minimum TLS Baseline](https://docs.margo.org/specification/identity/tls-requirements/#minimum-tls-baseline) | `serveWFM` (`:443`, dedicated address 192.168.150.2) | `tls-1`, `tls-2` |
| Identity certificate validation (one URI SAN, cA=false, no keyCertSign, chain of up to 6 certificates and 64 KiB, chains to the bundle). Only the client form within the management server's namespace is accepted | [identity certificate validation](https://docs.margo.org/specification/identity/svids/#x509-svid-validation), [recognition by the management server](https://docs.margo.org/specification/identity/wfm-identity-profile/#recognition-by-the-wfm) | `spiffe.VerifySVID`, `wfmTLSConfig` | `tls-3`, `tls-4` |
| The caller is determined from the SPIFFE ID alone and limited to that client's scope | [Identity and Authentication](https://docs.margo.org/specification/margo-management-interface/api-requirements-and-security/#identity-and-authentication) | `wfmHandler` | `ds-8`, `ds-10` (out of scope gives the same `404`) |
| Admission policy; `403 not-authorized` when retired | [Authorization](https://docs.margo.org/specification/identity/wfm-identity-profile/#authorization) | `ClientRecord.Status` | `authz-1`, `authz-2` |
| Profile `PUT` returns 201/200 (full replacement), `DELETE` returns 204/404 (`workload-target-not-found`), 400/422, duplicate keys, parent before child (`404 gateway-not-found`), extensions ignored. A child ID arrives as one path segment with `/` as `%2F` and is decoded before it is registered | [Profiles](https://docs.margo.org/specification/margo-management-interface/profiles/#response-codes), [Route Parameters](https://docs.margo.org/specification/margo-management-interface/profiles/#route-parameters), [See-thru gateways](https://docs.margo.org/specification/margo-management-interface/profiles/#see-thru-gateways) | `handleProfile`, `margo.ParseProfile` | `prof-1`–`prof-9` |
| Profile mapping (a page that states intent only) | [Profile Mapping](https://docs.margo.org/specification/margo-management-interface/profile-mapping/#route-and-http-methods) | `handleMapping` | `map-1` |
| State Manifest: per-client `manifestVersion` increasing from 1, `bundle=null` when there are no deployments, JCS, strong ETag, `Cache-Control: private`, `304`, `406` | [State Manifest](https://docs.margo.org/specification/margo-management-interface/desired-state/#endpoints-state-manifest), [Protocol: ETag and Caching](https://docs.margo.org/specification/margo-management-interface/desired-state/#protocol-etag-and-caching) | `recomputeManifestLocked`, `handleManifest` | `ds-1`–`ds-6` |
| Individual YAML / bundle: content addressing, ETag = digest, immutable caching, Vary, gzip, problem types for 404 | [Individual Deployment YAML](https://docs.margo.org/specification/margo-management-interface/desired-state/#endpoints-individual-deployment-yaml), [Deployment Bundle](https://docs.margo.org/specification/margo-management-interface/desired-state/#endpoints-deployment-bundle), [Protocol: Digest](https://docs.margo.org/specification/margo-management-interface/desired-state/#protocol-digest) | `handleDeploymentYAML`, `handleBundle`, `BuildBundle` (deterministic tar.gz) | `ds-7`–`ds-10` |
| The `metadata.workloadTargetId` of an ApplicationDeployment equals the value of the route used to report the Profile (decoded, with its full hierarchy) | [Route Parameters](https://docs.margo.org/specification/margo-management-interface/profiles/#route-parameters), [Metadata Attributes](https://docs.margo.org/specification/margo-management-interface/desired-state/#metadata-attributes) | `CreateDeployment`, `resolveTarget` | `ds-12` |
| Deletion is conveyed solely by removing the deployment from the State Manifest | [Response Codes of Individual Deployment YAML](https://docs.margo.org/specification/margo-management-interface/desired-state/#response-codes-1) | `DeleteDeployment` | `ds-11`; removing→removed on real machines |
| Deployment Status: 201/200, 400/422, the required `workloadTargetId`, coverage of components, enumeration of states, `adoptedManifestVersion` | [Deployment Status](https://docs.margo.org/specification/margo-management-interface/deployment-status/#request-body-attributes) | `handleStatus`, `ValidateStatus` | `st-1`–`st-5`, `st-7` |
| State aggregation (failed > removing > installing > pending > removed > installed) | [Status Attributes](https://docs.margo.org/specification/margo-management-interface/deployment-status/#status-attributes) | `AggregateState` | `st-6` |
| RFC 9457 problem details and Margo problem type URIs | [Error Responses](https://docs.margo.org/specification/margo-management-interface/api-requirements-and-security/#error-responses), [Problem Types](https://docs.margo.org/specification/problem-types/#registry) | `margo.NewProblem` | Each check |
| Retry: Retry-After, retryable, and exponential for 429/503; none otherwise | [Retry Semantics](https://docs.margo.org/specification/margo-management-interface/api-requirements-and-security/#retry-semantics) | `NewProblem`, rate limiting, maintenance | `retry-1`, `retry-2` |

## Management client (device side)

This section covers the requirements the management client must honor on the device side. It covers the implementation of the Margo management client (`src/internal/client`) on devices in standalone mode.

In flightctl mode, no management client is placed on devices. The Gateway's flightctl adapter takes on the client's role (Profile and Deployment Status) (see [Deployment modes and the specification](#deployment-modes-and-the-specification)).

The client's requirements center on how it maintains the grounds for trusting the other party, and how it safely receives the State Manifest (the list of a device's ApplicationDeployments). The table is arranged roughly in that order.

| Requirement | Specification | Implementation |
|---|---|---|
| Fetch the discovery document and the bundle over HTTPS using the initial trust anchor (never trusting whoever answers the first connection; https only, same origin, trustDomain check) | [Initial Trust Bootstrap](https://docs.margo.org/specification/identity/tls-requirements/#initial-trust-bootstrap), [Discovery Document Endpoint](https://docs.margo.org/specification/identity/trust-bundle-and-discovery/#discovery-document-endpoint) | `fetchBundle` |
| Accept a static trust bundle (`/etc/margo/trust-bundle.json`), and keep the fetched bundle locally (for offline verification) | [Bundle Contents and Distribution](https://docs.margo.org/specification/identity/trust-bundle-and-discovery/#bundle-contents-and-distribution) | `loadStaticBundle`, `acceptBundle` |
| Replace the bundle (never merge it), reject it if it has no anchors, record regressions or absence of the sequence | [Selecting and Refreshing the Bundle](https://docs.margo.org/specification/identity/trust-bundle-and-discovery/#selecting-and-refreshing-the-bundle) | `acceptBundle` |
| Refresh interval = min(`spiffe_refresh_hint`, operational upper limit), randomized to 90–100%, randomized exponential backoff on failure (upper limit = refresh interval), HTTP caching never delays a refresh, refresh immediately on returning from offline | [Selecting and Refreshing the Bundle](https://docs.margo.org/specification/identity/trust-bundle-and-discovery/#selecting-and-refreshing-the-bundle) | `refreshBundle`, `refreshInterval`, `Run` |
| Record when the bundle was last accepted, and alert the operator when a threshold is exceeded (security log and the `trust_bundle_stale` metric). Keep verifying with the local bundle | [Selecting and Refreshing the Bundle](https://docs.margo.org/specification/identity/trust-bundle-and-discovery/#selecting-and-refreshing-the-bundle) | `checkBundleAge` |
| Derive the management server's SPIFFE ID from the client's own identity certificate and verify against it (not against DNS names) | [recognition by the management client](https://docs.margo.org/specification/identity/wfm-identity-profile/#recognition-by-the-wfm-client) | `wfmClient` |
| If-None-Match, strictly increasing `manifestVersion` (a regression is a security event), ETag = digest of the body, verify all digests, keep the previous state on failure, store the version and ETag | [Client Validation Rules](https://docs.margo.org/specification/margo-management-interface/desired-state/#client-validation-rules) | `poll`, `fetchDeployments` |
| Fetch the bundle the first time and for large updates; fetch differences individually | [Deployment Workflow](https://docs.margo.org/specification/margo-management-interface/desired-state/#deployment-workflow) | `fetchDeployments` |
| Report status on every change, and the meaning of `adoptedManifestVersion` | [Adopted Manifest Version](https://docs.margo.org/specification/margo-management-interface/deployment-status/#adopted-manifest-version) | `reconcile`, `reportStatuses` |
| The error `source` (component name, `metadata.name`, gateway ID) | [Error Attributes](https://docs.margo.org/specification/margo-management-interface/deployment-status/#error-attributes) | `Runtime.Observe` |
| Characteristics reported in the Profile: the key of each supported deployment technology, plus the CPUs, memory, storage, peripherals, and interfaces the Compose and Helm specifications require | [Compose Profile Characteristics](https://github.com/margo/deployment-specification-compose/blob/pre-draft/specification/margo-management-interface/compose-profile-characteristics.md), [Helm Profile Characteristics](https://github.com/margo/deployment-specification-helm/blob/pre-draft/specification/margo-management-interface/helm-profile-characteristics.md) | `hostCharacteristics`, `childCharacteristics` (`adapterProfile` in flightctl mode) |
| see-thru gateway: Profiles in the order self then children, child IDs with `/` percent-encoded as `%2F` in the route, deleting children, directed and autonomous placement, the child's full ID in the `workloadTargetId` of status reports, reserved codes 101 (unknown child) and 102 (unreachable). Since autonomous placement is supported, 103 never occurs | [How a see-thru gateway reports profiles](https://docs.margo.org/specification/margo-management-interface/profiles/#how-a-see-thru-gateway-reports-profiles), [Reserved codes](https://docs.margo.org/specification/margo-management-interface/deployment-status/#reserved-codes-for-gateway-generated-errors) | `profiles`, `reportProfiles` (`margo.TargetRouteParam`), `Runtime.Adopt`, `Runtime.Observe` |
| wait and timeout (wait in order on child devices too; failed on timeout) | [Application Description Property Handling (Compose)](https://github.com/margo/deployment-specification-compose/blob/pre-draft/specification/applications/application-description.md#application-description-property-handling) | `applyChild`, `componentState` |
| Handling long downtime (polling interval, time windows, downtime periods; ignore errors during downtime) | [Extended Workload Fleet Manager Client Downtime](https://docs.margo.org/specification/margo-management-interface/api-requirements-and-security/#extended-wfm-client-downtime) | `Run`, `inDowntime`, `inPollingWindow` |
| Do not stop workloads even when identity fails | [Identity Failure and Deployed Workloads](https://docs.margo.org/specification/identity/wfm-identity-profile/#identity-failure-and-deployed-workloads) | Communication errors are only logged |
| Send the management client's own observability data over OTLP | [management client observability requirements](https://docs.margo.org/specification/observability/collecting-workload-observability-data/#workload-fleet-management-client-observability-requirements) | `metricsLoop` |

## Identity (Margo identity and authorization framework)

This section corresponds to the specification's Margo identity and authorization framework (Margo Identity and Authorization Framework) and the management server identity profile. The identity requirements are the mechanisms that use certificates to guarantee who is who. They include the form of SPIFFE IDs, how keys and certificates are created, how identity certificates are handed over, and trust anchor rotation.

The background is explained in [Certificate architecture](certificate-architecture.en.md). This table is for looking up which requirement of the specification each part of that explanation corresponds to.

| Requirement | Specification | Implementation |
|---|---|---|
| SPIFFE ID forms `.../margo/wfm/<wfm-id>` and `.../client/<client-id>`, segment rules | [Identity Representation](https://docs.margo.org/specification/identity/wfm-identity-profile/#identity-representation) | `pkg/spiffe` |
| ECDSA P-256 / SHA-256; intermediate CA presented in the chain | [Cryptographic Requirements](https://docs.margo.org/specification/identity/svids/#cryptographic-requirements) | `NewRootCA`, `NewIntermediate`, `IssueSVID` |
| Discovery document (trustDomain, trustBundleUri) and SPIFFE bundle (key set in JSON Web Key Set format, x509-svid, x5c) | [Discovery Document Endpoint](https://docs.margo.org/specification/identity/trust-bundle-and-discovery/#discovery-document-endpoint), [Trust Bundle Retrieval Endpoint](https://docs.margo.org/specification/identity/trust-bundle-and-discovery/#trust-bundle-retrieval-endpoint) | `serveMIS`, `NewBundle` |
| Explicit list for the admission policy, retire, reissuing identity certificates | [Authorization](https://docs.margo.org/specification/identity/wfm-identity-profile/#authorization), [Operator Revocation Playbook](https://docs.margo.org/specification/identity/identity-lifecycle/#operator-revocation-playbook) | `ClientRecord`, UI |
| Acquisition modes: the client **implements both installed and enrolled, and recommends enrolled**. The demo's devices use only enrolled (switching to installed in standalone mode returns `409`; devices in flightctl mode hold no Margo credentials) | [Declaring Acquisition Modes](https://docs.margo.org/specification/identity/credential-provisioning/#declaring-acquisition-modes) | `internal/client/identity.go` (the comment at the top serves as the declaration equivalent to product documentation), UI "Identity › Credential acquisition" |
| enrolled: generate an ECDSA P-256 key on the device (crypto/rand, PKCS#8 PEM, `/var/lib/margo/identity/svid.key` 0600, directory 0700). The key never leaves the device | [Key Handling](https://docs.margo.org/specification/identity/credential-provisioning/#key-handling) | `deviceKey` |
| Output a PKCS#10 certificate signing request (Certificate Signing Request) (`/var/lib/margo/identity/svid.csr`). The SAN in the request is advisory; the issuer decides the SPIFFE ID | [Interchange Formats](https://docs.margo.org/specification/identity/credential-provisioning/#interchange-formats), [issuance by certificate signing request](https://docs.margo.org/specification/identity/credential-provisioning/#issuance-by-csr) | `NewCSR`, `EnrollCSR` (ignores the request's SAN and records it as an event) |
| Automated round trip of the signing request: `POST /enroll/v1/svid` on the certificate issuing service (Margo Identity Service) (HTTPS, authenticated with the initial trust anchor). The first time, a one-time enrollment token delivered by the bootstrap script (provisioning channel); for renewal, TLS client authentication with the current identity certificate. Proof of possession, key parameters (P-256/P-384/Ed25519/RSA≥3072), rate limiting, RFC 9457 errors | [issuance by certificate signing request](https://docs.margo.org/specification/identity/credential-provisioning/#issuance-by-csr), [Precondition](https://docs.margo.org/specification/identity/credential-provisioning/#precondition) | `handleEnroll`, `ParseCSR`, `CheckKey` |
| Manual round trip of the signing request: the operator signs the request in the UI → the chain is delivered to the device through the client-config extension and placed at `importChain` (`/var/lib/margo/import/svid-chain.pem`) → the client imports only a chain that certifies its own key | [Chain Ingestion](https://docs.margo.org/specification/identity/credential-provisioning/#chain-ingestion) | `SignManualCSR`, `ensureIdentity` |
| Verification when importing a chain: the leaf certifies the client's own key, a SPIFFE ID of the management client form, the client's own trust domain, RFC 5280 path validation to the bundle. Failures are recorded with distinguishable errors | [Chain Ingestion](https://docs.margo.org/specification/identity/credential-provisioning/#chain-ingestion) | `verifyChain` |
| Swap the identity certificate without restarting (detect file updates and rebuild the mutual TLS client). Renewal also replaces the key | [Chain Ingestion](https://docs.margo.org/specification/identity/credential-provisioning/#chain-ingestion), [Session Lifetime and Re-validation](https://docs.margo.org/specification/identity/tls-requirements/#session-lifetime-and-re-validation) | `installChain`, `wfmClient`, `enroll` |
| Short-lived identity certificates (24 hours by default, changeable in the UI), automatic renewal at half the lifetime, operator-requested renewal (`renewAfter`) | [identity certificate lifetime guidance](https://docs.margo.org/specification/identity/identity-lifecycle/#svid-lifetime-guidance) | `svidLifetime`, `ensureIdentity` |
| Trust anchor rotation (4 steps): ① publish the old and new anchors in the bundle ② wait for propagation (confirm each client's sequence from the identity certificate the client optionally presents when fetching the bundle) ③ switch the issuer (reissue the management server's identity certificate and ask clients to renew) ④ remove the old anchor (refused if identity certificates chaining to the old anchor remain; can be forced as a response to compromise). Actions that skip an unfinished step return `409`; abort is possible before ② | [Trust Anchor Rotation Playbook](https://docs.margo.org/specification/identity/identity-lifecycle/#trust-anchor-rotation-playbook) | `identity.go` `RotationStep`, UI "Identity › Trust anchor rotation" |
| The verifying side accepts a chain to any anchor in the bundle (the overlap period during rotation) | [identity certificate validation](https://docs.margo.org/specification/identity/svids/#x509-svid-validation) | `VerifySVID` (`go test` `TestCSRRoundTripAndRotation`) |

## Observability

The observability requirements concern how to collect information about apps running on devices. The specification calls for a division of roles: the device owner provides the OTEL collector, and the user decides where the data goes.

| Requirement | Specification | Implementation |
|---|---|---|
| An OTEL collector on the host that runs workloads (OTLP reception and host metrics come from the core specification, container statistics from the Compose specification) | [General](https://docs.margo.org/specification/observability/collecting-workload-observability-data/#general), [Compose Platform Observability Requirements](https://github.com/margo/deployment-specification-compose/blob/pre-draft/specification/observability/collecting-workload-observability-data.md#compose-platform-observability-requirements) | A collector as the device owner's platform (hostmetrics + podman_stats + otlp). standalone uses a Quadlet from the bootstrap script; flightctl uses the flightctl compose app `margo-otel-collector` |
| Kubernetes devices: collect the cluster (k8s_cluster), cluster events (k8s_events), nodes, Pods, and containers (kubeletstats), and add metadata (k8sattributes), all with the default configuration | [Kubernetes Platform Observability Requirements](https://github.com/margo/deployment-specification-helm/blob/pre-draft/specification/observability/collecting-workload-observability-data.md#kubernetes-platform-observability-requirements), [Kubernetes Attributes Processor](https://github.com/margo/deployment-specification-helm/blob/pre-draft/specification/observability/collecting-workload-observability-data.md#kubernetes-attributes-processor) | A collector inside the cluster, distributed as the device owner's platform (standalone uses the client's helm; flightctl uses the flightctl Helm app `margo-otel-k8s`. `platform/charts/margo-otel-k8s`, namespace `margo-observability`, Deployment form, least-privilege ClusterRole) |
| Inject the OTLP endpoint environment variables into every container | [Connecting to the OpenTelemetry Collector](https://docs.margo.org/specification/observability/collecting-workload-observability-data/#connecting-to-the-opentelemetry-collector) | Compose: `/etc/containers/containers.conf.d/50-margo-otel.conf`. Kubernetes: a MutatingAdmissionPolicy (CEL, which needs no webhook server) injects them into every container of every Pod in `margo-*` namespaces. No sidecars or auto-instrumentation |
| Do not configure exporters from the start. The user decides whether to send data | [Exporting Observability Data](https://docs.margo.org/specification/observability/collecting-workload-observability-data/#exporting-observability-data) | `nop` by default; allowed in the UI |
| Reporting in the profile whether a collector is present (`otelCollector` of this demo's own characteristic `x-margo-demo/services`; the specification defines no field for it) | [Workload Target Requirements](https://docs.margo.org/specification/workload-targets/workload-target-requirements/) | standalone: the client determines it by whether the collector is reachable. flightctl: the adapter determines it by whether the flightctl app `margo-otel-collector` is `Running` |

## Mapping to user stories

The specification repository contains no user stories. The [margo.org About page](https://margo.org/about/#interoperability), linked from the specification's `system-design/index.md`, has user stories for each persona.

This demo adds features outside the specification so that you can experience each of those scenes. For the mapping scene by scene, see [Experiencing the user stories](../using/user-stories.en.md). Here, we explain how the added features relate to the specification.

### Zero-touch onboarding

Zero-touch onboarding (enrollment with a factory certificate, admission reservations, the shared image) is a custom extension in standalone mode (`ztp.go`). It fills in the bootstrap layer that the specification says it has "not yet defined". The bootstrap layer means automatic enrollment starting from a certificate the manufacturer installed, using methods such as FDO or BRSKI (see [Identity Layers](https://docs.margo.org/specification/identity/credential-provisioning/#identity-layers-informative)).

To stay within the specification nonetheless, obtaining the identity certificate remains the specification's enrolled-mode round trip of the certificate signing request (`POST /enroll/v1/svid`). The only change is that the first authentication uses the factory certificate (Initial Device Identifier) instead of an enrollment token. The form of identity certificates, the admission list, and the way the Workload Management API is used are unchanged.

### Fleet policies and staged rollouts

Fleet policies, staged rollouts, per-site status, and deployment patterns are features of the management server (`fleet.go`). The specification defines the interface between the management server and devices, and leaves to the management server how it decides "which devices get what".

A policy simply creates ordinary ApplicationDeployments. As a result, devices see nothing but the State Manifest. The shape of deployment patterns (`x-margo-demo-deployment-pattern`), however, is specific to this demo.

### Per-site update windows

Per-site update windows are also a feature of the management server. The settings themselves are those of [Extended Workload Fleet Manager Client Downtime](https://docs.margo.org/specification/margo-management-interface/api-requirements-and-security/#extended-wfm-client-downtime) in the specification (check interval, time windows, downtime). Applying them to many devices at once is the management server's feature, and they reach the devices through the existing vendor extension `client-config`.

### Device simulator

The device simulator (`margo-device-sim`) is a tool for the demo. The simulated devices use zero-touch onboarding, mutual TLS with identity certificates, Profile, and Deployment Status over real communication. The State Manifest is real too, down to ETag, `manifestVersion`, and digest verification. They also refresh the Trust Bundle and renew their certificates when the root CA is rotated. Only installation is simulated, and from the `client-config` extension they read only the request to renew the certificate.

### Providers of the sample apps

The sample apps are given fictional providers: Line Monitor is from Kaizen Analytics, and Vision Inspector is from OptiSense Vision. This is written in the Application Description's `metadata.catalog.organization` ([Organization Attributes](https://docs.margo.org/specification/applications/application-description/#organization-attributes)).

## Known limitations (trade-offs as a demo environment)

This demo prioritizes letting you experience the whole of the specification. As a result, some parts cover areas the specification has not yet defined, and some are adapted to the constraints of existing software. This section states those trade-offs candidly.

### Identity

The enrollment protocol is not yet defined in the specification (future work; see [Lifecycle Vocabulary](https://docs.margo.org/specification/identity/identity-lifecycle/#lifecycle-vocabulary)). `/enroll/v1/svid` is this demo's own automation, a thin layer that merely carries PKCS#10. The one-time enrollment token is delivered by the device owner's bootstrap script (provisioning channel) (standalone).

Zero-touch onboarding is a custom extension outside the specification (see [Mapping to user stories](#mapping-to-user-stories) and [Identity Layers](https://docs.margo.org/specification/identity/credential-provisioning/#identity-layers-informative)). Standard methods such as FDO and BRSKI are not implemented. The factory certificate uses a software key, and its revocation is not checked. It is available only in standalone mode; flightctl mode uses flightctl's enrollment requests and automatic approval.

The specification has no protocol for revoking identity certificates (see [Operator Revocation Playbook](https://docs.margo.org/specification/identity/identity-lifecycle/#operator-revocation-playbook)). Instead, the demo relies on removal from the admission policy (retire), rotation (forced retire), and short lifetimes.

### Fleet policies

Fleet policies are a management server feature, and their behavior was verified in standalone mode. Per-site update windows cannot be used for devices in flightctl mode, for the same reason that client settings cannot be used there.

### Kubernetes devices

MicroShift's kindnet has one mismatch. microshift-io's `microshift-kindnet` assumes kind's Pod subnet 10.244.0.0/16 for its masquerade exclusion. This conflicts with MicroShift's 10.42.0.0/16, so Pod-to-Pod traffic gets source NAT applied. As a result, k8sattributes cannot identify the Pods.

To fix this, a kustomize overlay in `/etc/microshift/manifests.d/010-margo-kindnet-pod-subnet` corrects `POD_SUBNET` as part of the device owner's OS configuration. MicroShift itself is not modified.

Also, the OTLP variables are injected at admission time. They therefore do not reach Pods that were already running before the collector was installed. Recreating the Pod applies them (see [Connecting to the OpenTelemetry Collector](https://docs.margo.org/specification/observability/collecting-workload-observability-data/#connecting-to-the-opentelemetry-collector)).

### Limitations of flightctl mode

The trade-offs in flightctl mode all result from following flightctl's way of doing things.

Compose `wait: false`: in flightctl mode, components are applied as independent flightctl apps, and ordering depends on flightctl. In standalone mode, the client waits in order as the specification prescribes (see [Application Description Property Handling (Compose)](https://github.com/margo/deployment-specification-compose/blob/pre-draft/specification/applications/application-description.md#application-description-property-handling)).

Auxiliary files in a Compose Archive: flightctl only allows Compose files in an inline Compose app. So the files are placed under `/var/lib/margo/components/<app>/…` through the device's configuration delivery, and references in `compose.yaml` are rewritten to absolute paths (see [Compose Archive Structure](https://github.com/margo/deployment-specification-compose/blob/pre-draft/specification/applications/application-registry.md#compose-archive-structure)).

Profile and Deployment Status: in flightctl mode, they are not reported by a management client on the device; instead, the Gateway's flightctl adapter builds them from flightctl's state. Profile values come from the agent's system information and the device owner's custom information (`margoStorageAvailableGiB`, `margoMemoryAvailableGiB`).

The granularity of status follows flightctl's app status. `TIMEOUT`, `UNHEALTHY`, and Pod waiting reasons do not appear. Instead, they map to `CONTAINER_EXITED`, `INSTALL_FAILED`, and `FLEET_MANAGER_REJECTED` (see [Profiles](https://docs.margo.org/specification/margo-management-interface/profiles/#request-body-attributes) and [Deployment Status](https://docs.margo.org/specification/margo-management-interface/deployment-status/#status-attributes)).

See-thru gateways and extended downtime are not used in flightctl mode. Child devices and the polling and downtime settings are features of the management client, and the flightctl agent follows its own update policy. Changing client settings returns `409`. No Margo client identity certificate is issued to the devices either (see [See-thru gateways](https://docs.margo.org/specification/margo-management-interface/profiles/#see-thru-gateways) and [Extended Workload Fleet Manager Client Downtime](https://docs.margo.org/specification/margo-management-interface/api-requirements-and-security/#extended-wfm-client-downtime)).

### Other

Profile mapping is an "intent only" page in the specification. The demo therefore only accepts, stores, and displays it (see [Profile Mapping](https://docs.margo.org/specification/margo-management-interface/profile-mapping/#route-and-http-methods)).

The child devices sensor-a and sensor-b are simulated as containers on gw-01 (standalone mode; see [See-thru gateways](https://docs.margo.org/specification/margo-management-interface/profiles/#see-thru-gateways)).

## Deployment modes and the specification

Both modes place the same Margo Gateway on top, but differ in how they carry things to the devices. The diagram below shows, for each mode, what passes between the Gateway and the workloads.

```mermaid
flowchart TB
  subgraph sa["standalone mode (reference setup that fully reproduces the specification)"]
    g1["Margo Gateway (management server)"] <-->|"Workload Management API, certificate issuing service"| c1["Margo management client<br/>on the device"]
    c1 -->|"podman-compose / helm"| w1["Workloads"]
  end
  subgraph fc["flightctl mode (setup that makes existing software conform to the specification)"]
    g2["Margo Gateway (management server)<br/>flightctl adapter"] -->|"convert to device spec"| f2["flightctl server"]
    f2 <--> a2["flightctl agent<br/>on the device"]
    a2 --> w2["Workloads"]
  end
```

standalone mode is the reference setup that fully reproduces the Margo specification. The Margo management client runs on the device, and the management server and device talk only through Margo's Workload Management API, the certificate issuing service, and the Application Registry.

The client reports its Profile with `PUT /api/v1/profile` and fetches the State Manifest itself. It installs components in the declared order: Compose Archives with podman-compose and Helm charts with `helm upgrade --install`, honoring `wait` and `timeout`. It reports results with `POST .../status`.

Device settings use the vendor extension `/api/v1/x-margo-demo-extensions/client-config`, which follows the specification's extension rule `x-<name>-extensions`. Identity certificates are obtained only in enrolled mode, and the enrollment token for the first time is delivered by the bootstrap script.

flightctl mode is a setup that makes existing software (flightctl) conform to the Margo specification. Only the flightctl agent runs on the device; there is no Margo management client. The management server and device communicate through flightctl.

Instead, the Gateway's flightctl adapter takes on the client's role. It builds the Profile from flightctl's device state (`status.systemInfo`, the device owner's custom information, and installed apps) and stores it in the same form. For the desired state, it converts the ApplicationDeployments in the State Manifest into flightctl device specs and passes them on (`translate.go`). Workloads are installed as flightctl apps.

The adapter also builds the Deployment Status from flightctl's app status and stores it through the same processing (see [Status mapping](deployment-statuses.en.md#status-mapping-in-flightctl-mode)). Device settings (client-config) are not available and return `409`, and no identity certificate is issued to the devices.

Even so, flightctl mode preserves Margo's semantics. Status values, aggregation, `adoptedManifestVersion`, error codes, and deletion by removal from the State Manifest are the same as in standalone mode. Only the transport between the management server and devices belongs to flightctl.

The Workload Management API and the certificate issuing service work the same way in flightctl mode too, for the API playground, the conformance checks, and external clients. For the design, see the [flightctl adapter design proposal](../../developer/enhancements/mep-002-flightctl-adapter.en.md).
