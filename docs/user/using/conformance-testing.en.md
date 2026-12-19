[日本語](conformance-testing.md) | **English**

# Specification conformance testing

This document explains how to check, with 45 automated checks, whether the Gateway meets the requirements of the Margo specification.

In the API playground, you tried requests by hand, one at a time. Conformance testing does the same thing automatically, all at once.
On screen it takes a single click, and the results appear in about 10 seconds. Use it to check the environment right after the build, or after you change settings.

## Running the checks

To run the checks from the UI:

1. Open "Spec conformance" (`#/conformance`) in the UI.
2. Click "Run conformance checks". The results appear in about 10 seconds.
3. Open each item and look at the "Actual exchange".

The screen below shows the results after a run, with the first item opened.

![The conformance results, with Run conformance checks, the pass rate and an opened item numbered](../../images/screens/en/conformance.png)

- ① "Run conformance checks" runs every check.
- ② The number and share of checks passed.
- ③ An opened item: the result and its reason, the section of the specification, and the actual exchange.

If every item passes, the Gateway responds as the specification requires, within the scope of the checks.
If any item fails, see [When a check fails](#when-a-check-fails).

You can run the same checks through the API. The following example prints only the number of passed checks and the total.

```bash
curl -s -X POST http://127.0.0.1:8480/wfm/v1/conformance/run | python3 -c \
  'import json,sys; r=json.load(sys.stdin); print(r["passed"], "/", r["total"])'
```

In the response, `passed` is the number of passed checks and `total` is the number of checks.
`results` lists the result of each check, with `id`, `area`, `title`, `spec`, `passed`, `detail` and `exchange`.

## How it works

The checks are performed by a dedicated test client that acts as a real device.
The following diagram shows what happens between clicking "Run conformance checks" and seeing the results.

```mermaid
sequenceDiagram
  autonumber
  participant U as User
  participant G as Gateway
  participant P as Probe client
  participant W as "Workload Management API (192.168.150.2:443)"
  participant M as "Certificate issuing service (:9443)"
  U->>G: "Run conformance checks"
  G->>P: Create the probe client and its identity certificate
  P->>W: Real requests over mutual TLS (profiles, ApplicationDeployments, status and more)
  P->>M: Discovery, bundle, certificate issuance
  G->>G: Compare the responses with the specification's requirements
  G->>G: Clean up the test data
  G-->>U: Pass/fail per check, the specification section, requests and responses
```

As the diagram shows, the probe client sends requests over real mutual TLS to both the Workload Management API and the certificate issuing service.
The responses compared with the specification come through the actual front door, not from a mock, so you can trust the results.

The test data is cleaned up when the checks finish. Real devices and deployments are not affected.

## Areas checked

The 45 checks are divided into seven areas of the specification.
The following table lists the check IDs, the main things checked and the relevant parts of the specification for each area. Use it to look up what a failed check is testing from its ID.

| Area | Checks | Main contents | Specification |
|---|---|---|---|
| Identity and TLS | tls-1 to 5, authz-1 to 2 | TLS 1.3 only; rejection of no certificate, certificates outside the namespace and invalid chains; the management server's SPIFFE ID; 403 for clients outside the accepted-client list and for retired ones | [Minimum TLS Baseline](https://docs.margo.org/specification/identity/tls-requirements/#minimum-tls-baseline), [Authorization](https://docs.margo.org/specification/identity/wfm-identity-profile/#authorization) |
| Profiles | prof-1 to 9, map-1 | 201/200, 400, 422 (duplicate keys), ignoring extensions, parent-child ordering, `%2F` in child IDs and its decoding, characters in IDs, deletion, mapping | [Profiles](https://docs.margo.org/specification/margo-management-interface/profiles/), [Profile Mapping](https://docs.margo.org/specification/margo-management-interface/profile-mapping/) |
| ApplicationDeployments (desired state) | ds-1 to 12 | Initial version and null bundle, headers, JCS, 304, 406, version increments, YAML and bundle digests, `metadata.workloadTargetId`, 404, deletion signal | [Desired State](https://docs.margo.org/specification/margo-management-interface/desired-state/#endpoints-state-manifest) |
| Status reporting | st-1 to 7 | 201/200, coverage of components, state enumeration, 400, range of `adoptedManifestVersion`, the required `workloadTargetId`, overall state | [Deployment Status](https://docs.margo.org/specification/margo-management-interface/deployment-status/) |
| Retries | retry-1 to 2 | `Retry-After` and retry instructions for 503 and 429 | [Retry Semantics](https://docs.margo.org/specification/margo-management-interface/api-requirements-and-security/#retry-semantics) |
| Trust bundle and discovery | mis-1 to 2 | Discovery document, bundle contents and 304 | [Trust Bundle and Discovery](https://docs.margo.org/specification/identity/trust-bundle-and-discovery/) |
| Certificate acquisition | enr-1 to 5 | Issuance by certificate signing request, rejection of token reuse, rejection of invalid certificate signing requests, rejection without a token, renewal with an identity certificate | [Issuance by certificate signing request](https://docs.margo.org/specification/identity/credential-provisioning/#issuance-by-csr) |

For the full list of checks, see [Conformance checks](../references/conformance-checks.en.md).

## When a check fails

A failed check does not necessarily mean the Gateway is broken.
Switches that change behavior for the demo can break the assumptions of the checks. First, check these two things.

The first is whether maintenance mode or rate limiting in "Management server settings" has been left on.
If either is on, the management server returns 503 or 429, and some checks can fail. Turn them off and run the checks again.

The second is whether a root CA rotation is in progress.
During a rotation, the results of the TLS checks can change. Finish the rotation, then run the checks.

If neither applies and you cannot tell why, open the failed check and examine the request and response in "Actual exchange".
Comparing them with the relevant part of the specification shows you where they disagree.
