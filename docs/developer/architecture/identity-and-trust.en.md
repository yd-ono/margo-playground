[日本語](identity-and-trust.md) | **English**

# Identity and trust

This document is for developers who read or modify the gateway's certificate handling. By the end, you will know which certificate is created where, how a device obtains its identity certificate, and how the root CA is replaced without downtime.

In Margo, the management server that distributes apps (Workload Fleet Manager) and the management client running on each device (Workload Fleet Manager Client) show each other their identity certificates before they talk. The rules for this are the Margo identity and authorization framework (Margo Identity and Authorization Framework, [specification](https://docs.margo.org/specification/identity/identity-framework/#framework-overview)). This demo follows it and communicates over mutual TLS using identity certificates (SPIFFE Verifiable Identity Document).

The implementation lives in `src/internal/gateway/identity.go`, `mis.go`, `src/internal/client/identity.go`, and `src/pkg/spiffe`.

## Role in the two modes

First, get clear on what runs in which mode. Only the management client in standalone mode holds a client identity certificate.

Devices in flightctl mode have no Margo management client and hold no Margo credentials. Their identity is therefore verified by flightctl's own mechanisms (agent enrollment and management certificates).

On the other hand, the management server's identity certificate, the trust bundle (the set of CA certificates to trust), the certificate issuing service (Margo Identity Service), and rotation all run in both modes. They are needed whenever the API playground, the conformance tests, or external clients use the Workload Management API.

## Layout of the certificate infrastructure

The gateway's certificate infrastructure is split into two chains with different purposes. One is the trust domain's CA hierarchy, which issues identity certificates. The other is the infrastructure TLS CA, which clients use to verify the certificate issuing service and the registry the first time they connect.

Both are created once, up front, by `margo-gateway init-pki`, and stored in the gateway's `/data/pki` (`.state/margo/data/pki` on the host). The diagram below shows three CA chains and the certificates each one issues.

```mermaid
flowchart TD
    subgraph td["Trust domain margo.demo (for identity certificates)"]
        root["Root CA (trust anchor)<br/>root.crt / root.key<br/>Margo Trust Domain Root CA (10 years)"]
        iss["Issuing intermediate CA (certificate issuing service)<br/>issuing.crt / issuing.key<br/>(3 years)"]
        wfm["Management server identity certificate<br/>wfm-svid.crt / .key (30 days)"]
        cli["Client identity certificate<br/>(24 hours by default)"]
        root --> iss --> wfm
        iss --> cli
    end
    subgraph infra["Infrastructure TLS (initial trust anchor)"]
        ica["Infrastructure CA<br/>infra-ca.crt / infra-ca.key<br/>Margo Demo Infrastructure TLS CA (10 years)"]
        tls["Server certificate<br/>tls-server.crt / .key<br/>certificate issuing service and registry"]
        ica --> tls
    end
    subgraph mfr["Manufacturer (zero-touch onboarding)"]
        mca["Manufacturer CA (25 years)"]
        idev["Factory certificate (20 years)"]
        mca --> idev
    end
```

Identity certificates are short-lived, while the root CA and intermediate CA are long-lived. In other words, only the leaf certificates change day to day, and replacing a CA is a rare, major operation. Rotation, described later, is the procedure that carries out that operation safely.

Although the diagram omits it, the issuing intermediate CA's certificate name is `Margo MIS Issuing CA` (successors created by rotation carry a generation number).

The manufacturer CA and factory certificate (Initial Device Identifier, the certificate a manufacturer installs at the factory) in the diagram's "Manufacturer" group are not part of the gateway's certificate infrastructure. They are created by the manufacturer role (`src/pkg/factory`) ([zero-touch-and-fleet.md](zero-touch-and-fleet.en.md#the-manufacturer-role-srcpkgfactory)).

### Initial trust anchor

The infrastructure CA is the "initial trust anchor" (Initial-Trust Anchor) that clients use the first time they connect to the certificate issuing service and the registry. On devices, it is placed at `/etc/margo/initial-trust.pem`.

How you trust a party you are meeting for the first time is the weakest point of any identity scheme. This demo does not trust whoever answers the first connection (Trust On First Use) ([Initial Trust Bootstrap](https://docs.margo.org/specification/identity/tls-requirements/#initial-trust-bootstrap), [Initial-Trust Anchors and Pins](https://docs.margo.org/specification/identity/credential-provisioning/#initial-trust-anchors-and-pins)).

### File list

The table below lists the files stored in `/data/pki`. It was derived from the code (`InitPKI`, `loadPKI`, `ensureWFMSVID`, `clientSVID`, `rotPublish`, `rotRetire`, `newOIDCIssuer`); use it as a lookup when investigating.

| File | Contents |
|---|---|
| `root.crt`, `root.key` | Current trust anchor |
| `issuing.crt`, `issuing.key` | Current issuing intermediate CA (certificate issuing service) |
| `root-next.*`, `issuing-next.*` | Successor CAs during rotation (exist only between `published` and `switched`) |
| `retired/<timestamp>/` | Old CAs retired by rotation |
| `wfm-svid.crt`, `wfm-svid.key` | The management server's own identity certificate. Reissued when fewer than 15 days remain or when the issuing CA changes |
| `clients/<client-id>.crt`, `.key` | Key and identity certificate the management server created for an installed-mode client (`clientSVID`; currently has no callers and is not used on devices) |
| `infra-ca.crt`, `infra-ca.key` | Infrastructure TLS CA |
| `tls-server.crt`, `tls-server.key` | Server certificate for the certificate issuing service (`:9443`) and the registry. The SAN is set with `init-pki -hosts` |
| `margo-infra-ca.crt` | Infrastructure CA certificate (public copy). `30-margo.sh` distributes it as the trust anchor for the host and devices |
| `oidc-signing.key` | Signing key for OIDC tokens issued to flightctl |

## SPIFFE ID

An identity certificate carries a SPIFFE ID, as a URI, that says who its holder is. Its format is defined in `pkg/spiffe` ([Identity representation (management server identity profile)](https://docs.margo.org/specification/identity/wfm-identity-profile/#identity-representation)).

In this demo, the trust domain is `margo.demo` and the `wfm-id` is `flightctl-wfm` (`MARGO_TRUST_DOMAIN` and `MARGO_WFM_ID` in `deploy/env.sh`). The management server's ID is therefore `spiffe://margo.demo/margo/wfm/flightctl-wfm`. A management client appends its own ID beneath it: `spiffe://margo.demo/margo/wfm/flightctl-wfm/client/<client-id>`.

During the TLS handshake, the gateway checks that the SPIFFE ID in the client certificate falls under its own trust domain and `wfm-id`. It then authorizes the client by matching it against the list of accepted clients (`clients` in `state.json`) ([gateway.md](gateway.en.md#authentication-and-authorization)).

The SPIFFE ID in an identity certificate is decided by the issuer, not the requester. If the SAN of a certificate signing request (Certificate Signing Request) contains a different ID, the gateway ignores it and only records an event. Put simply, the gateway never trusts an ID a device claims for itself.

## Certificate issuing service endpoints

The certificate issuing service ([its role in the specification](https://docs.margo.org/specification/identity/identity-framework/#the-mis-role)) is the endpoint responsible for issuing identity certificates and distributing the trust bundle. It runs over HTTPS on the gateway's `:9443` (`192.168.150.1:9443` on the host), using the infrastructure CA's server certificate.

Because devices that do not yet have an identity certificate also come here, a client certificate is optional (`RequestClientCert`). There are three endpoints:

- `GET /.well-known/margo` is the discovery document. It returns `trustDomain` and `trustBundleUri` ([Discovery Document Endpoint](https://docs.margo.org/specification/identity/trust-bundle-and-discovery/#discovery-document-endpoint)).
- `GET /.well-known/spiffe/bundle.json` is the SPIFFE trust bundle (in key-set format, JSON Web Key Set). It includes `spiffe_sequence` and `spiffe_refresh_hint` (300 seconds by default) and supports ETag and 304 ([Trust Bundle Retrieval Endpoint](https://docs.margo.org/specification/identity/trust-bundle-and-discovery/#trust-bundle-retrieval-endpoint)).
- `POST /enroll/v1/svid` signs certificate signing requests in enrolled mode. The request uses `Content-Type: application/pkcs10`, and the response is a 201 with `application/pem-certificate-chain` ([Issuance by certificate signing request](https://docs.margo.org/specification/identity/credential-provisioning/#issuance-by-csr)).

When a client presents its identity certificate while fetching the bundle, the gateway records which `spiffe_sequence` that client received (`noteBundleFetch`). This record is used to confirm that a rotation has propagated.

## How identity certificates are acquired

There are two ways for a device to obtain an identity certificate ([Acquisition Modes](https://docs.margo.org/specification/identity/credential-provisioning/#acquisition-modes)): `enrolled` and `installed`. The difference is where the private key is generated. The default is `enrolled` (`GlobalSettings.DefaultAcquisition`).

With `enrolled`, the device generates its own key (ECDSA P-256) and stores it in `/var/lib/margo/identity` with mode 0600. It then sends a certificate signing request to `/enroll/v1/svid` and receives a certificate chain. To renew, it sends a certificate signing request authenticated with its current identity certificate, and rotates the key as well. Because the private key never leaves the device, standalone devices use this mode.

With `installed`, the management server generates the key (`clients/<id>.*`), and the operator's distribution channel is expected to place it at `/etc/margo/svid.crt` and `svid.key`. For renewal, the management server regenerates and redistributes them.

However, devices in this demo cannot use `installed`. The reason differs by mode. In standalone mode, there is no distribution channel that can deliver keys securely, so choosing `installed` via `POST /wfm/v1/clients/{id}/acquisition` returns 409. In flightctl mode, devices have no Margo credentials at all, so `acquisition`, `rotate-svid`, `reenroll`, and `sign-csr` all return 409.

### The enrollment flow (enrolled)

This section follows a standalone device up to the point where it receives its first identity certificate. The key ingredient is a single-use enrollment token. The diagram below shows the exchange from the moment an operator registers a client until the device connects to the Workload Management API over mutual TLS.

```mermaid
sequenceDiagram
    autonumber
    participant OP as Operator / deploy script
    participant GW as Margo Gateway
    participant CL as Management client

    OP->>GW: POST /wfm/v1/clients (standalone)
    GW->>GW: Add to the accept list and create a single-use enrollment token<br/>(token and hash saved in state.json, deleted once consumed)
    GW-->>CL: Deliver the enrollment token (bootstrap script)
    CL->>CL: Generate an ECDSA P-256 key and create a certificate signing request
    CL->>GW: POST :9443/enroll/v1/svid<br/>Authorization: Bearer (enrollment token)
    GW->>GW: Identify the client by token hash, check its state and acquisition mode
    GW->>GW: Issue an identity certificate with the issuing CA and consume the token
    GW-->>CL: 201 certificate chain (PEM)
    CL->>CL: Check the key match, SPIFFE ID, and validation up to the bundle, then save
    CL->>GW: Connect to the Workload Management API over mutual TLS
```

The key points are that the token disappears after one use, and that the client verifies the chain it receives on its own. Not only the gateway but also the device treats the other side with suspicion.

### Telling requests apart

`POST /enroll/v1/svid` receives three kinds of requests: first-time enrollment, identity certificate renewal, and zero-touch onboarding. `EnrollCSR` tells them apart by looking at how the request authenticated. The diagram below shows the order of those decisions and the status code returned on each failure.

```mermaid
flowchart TD
    A["POST /enroll/v1/svid"] --> B{"Client certificate present<br/>with no URI SAN and no token?"}
    B -- "Yes" --> Z["Zero-touch onboarding<br/>verify the factory certificate (ztpOnboardLocked)"]
    B -- "No" --> C{"Client certificate<br/>with a URI SAN?"}
    C -- "Yes" --> R0{"Valid as an identity certificate?"}
    R0 -- "No" --> X2["401"]
    R0 -- "Yes" --> R{"On the accept list?"}
    R -- "Yes" --> RN["Renewal"]
    R -- "No" --> X3["403"]
    C -- "No" --> D{"Does the Bearer token's sha256<br/>match EnrollTokenHash?"}
    D -- "Yes" --> FI["First-time enrollment"]
    D -- "No / none" --> X1["401"]
    RN & FI --> E{"active?"}
    E -- "No" --> X4["403"]
    E -- "Yes" --> F{"Acquisition mode is enrolled?"}
    F -- "No" --> X5["409"]
    F -- "Yes" --> OK["Issue identity certificate (201)"]
```

A certificate without a URI SAN is not an identity certificate; the gateway treats it as a manufacturer's factory certificate. This is the entry point to zero-touch onboarding. Zero-touch onboarding is a standalone-only extension: the gateway verifies the certificate as a factory certificate from a trusted manufacturer and creates the client from a claim (an operator-registered reservation) ([zero-touch-and-fleet.md](zero-touch-and-fleet.en.md#zero-touch-onboarding)).

To prevent brute-force attempts, enrollment at the certificate issuing service is limited to 30 requests per minute per address. Note that when an enrollment request is approved in flightctl mode, no enrollment token is created and the SPIFFE ID is left empty.

### Manual round trip

Sometimes a device cannot reach the certificate issuing service over the network. For that case, there is also a round trip in which a person carries the certificate signing request and the chain by hand ([Chain Ingestion](https://docs.margo.org/specification/identity/credential-provisioning/#chain-ingestion)).

1. The device writes its certificate signing request to `/var/lib/margo/identity/svid.csr`.
2. The operator pastes it into the UI, which signs it via `POST /wfm/v1/clients/{id}/sign-csr`.
3. The chain is delivered to the device through the distribution channel (`importChain`). The client only imports a chain that proves its own key.

### What triggers renewal

Identity certificates last only 24 hours by default, so the client renews early on its own. The client's `ensureIdentity` re-enrolls when any of the following is true ([Identity certificate lifetime guidance](https://docs.margo.org/specification/identity/identity-lifecycle/#svid-lifetime-guidance)):

- There is no identity certificate matching the key
- The identity certificate has expired
- More than half of the validity period has passed
- The operator requested renewal (`renewAfter`, set by `rotate-svid` in the UI or by the switch step of a rotation)

Renewing at the halfway point leaves room to retry before expiry, even if the gateway is temporarily down.

## Trust anchor rotation

Replacing the root CA is like changing a tire on a moving car. If you switch to a new CA all at once, clients that still hold only the old bundle cannot trust the new certificates, and communication breaks.

So the gateway implements a procedure that temporarily trusts the old and new CAs side by side and switches only after the new one has reached everyone ([Trust Anchor Rotation Playbook](https://docs.margo.org/specification/identity/identity-lifecycle/#trust-anchor-rotation-playbook)). The state is stored in `settings.rotation.phase` and moves among three values: `idle`, `published`, and `switched`. The diagram below shows the state transitions.

```mermaid
stateDiagram-v2
    [*] --> idle
    idle --> published: publish
    published: published
    published: wait for propagation (each client fetches the new bundle)
    published --> idle: abort
    published --> switched: switch
    switched --> idle: retire
```

What each operation does:

- publish: creates the successor CAs and puts both old and new in the bundle.
- abort: withdraws the successor CAs.
- switch: moves issuance to the successor CA and asks all clients to renew.
- retire: retires the old CAs and makes the successors current.

You can turn back only while in `published`; once you move to `switched`, the only way is forward. The steps are triggered with `POST /wfm/v1/identity/rotation/{step}` (`step` is `publish`, `switch`, `retire`, or `abort`), and the current status is available from `GET /wfm/v1/identity/rotation`.

### What each step does

Here is what the gateway does at each stage:

1. publish (`rotPublish`, only from `idle`) creates `root-next` and `issuing-next`. It puts both the old and new anchors in the bundle and increments `spiffe_sequence` by 1.
2. Next, it waits for every client to fetch the new bundle. Whether propagation is complete is checked with `Propagated` in `RotationState`. Retired clients, conformance-test and virtual clients, and clients handled by the flightctl adapter (`Adapted()`) are not counted.
3. switch (`rotSwitch`) moves issuance of new identity certificates to the successor CA. It sets `RenewAfter` for every client and also reissues the management server's identity certificate. It requires `published` with propagation complete.
4. retire (`rotRetire`) moves the old CAs to `retired/<timestamp>/` and makes the successors the new `root` / `issuing`. It removes the old anchor from the bundle and increments `spiffe_sequence` by 1. It requires `switched`, with every identity certificate issued by the new CA.

If you want to stop partway, abort (`rotAbort`) deletes the successor CAs and restores the bundle. It is available only in `published`.

The preconditions for switch and retire can be skipped with `force=true`. This is meant for situations such as a leaked key, where you cannot afford to wait for propagation or renewal. The trade-off is that identity certificates issued by the old CA become unusable immediately.

### Common pitfalls

Resetting the demo (`POST /wfm/v1/demo/reset`) tries to `abort` if the rotation is not `idle`. However, `abort` succeeds only in `published`. As a result, a rotation that has already reached `switched` is not undone by a reset.
