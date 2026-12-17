[日本語](managing-identity.md) | **English**

# Managing identity and trust

On a factory network, you must be able to answer two questions: "Is the other end of this connection really my device?" and "Did this instruction really come from my management server?" Margo solves this with mutual TLS, in which the device and the management server (Workload Fleet Manager, the side that distributes applications) each show the other a certificate.

This document is for the people who operate those certificates. Using the "Identity & trust" screen, it explains how to choose how devices acquire their identity certificate (SPIFFE Verifiable Identity Document), how to renew it, how to sign certificate signing requests manually, and how to rotate the root CA. By the end, you will understand how trust works in Margo and be able to replace certificates without interrupting communication.

## How trust works

Margo communication is protected by SPIFFE certificates that follow the [Margo identity and authorization framework](https://docs.margo.org/specification/identity/identity-framework/) (Margo Identity and Authorization Framework) and the [management server identity profile](https://docs.margo.org/specification/identity/wfm-identity-profile/). There are many elements involved, so let's go through them in the order they appear on the "Overview" tab of the "Identity & trust" screen.

![The Overview tab of Identity & trust, with the tabs, the management server identity and the accepted-client policy numbered](../../images/screens/en/identity.png)

- ① The tabs switch between "Overview", "Trust anchor rotation" and "Credential acquisition".
- ② The management server's own certificate: its SPIFFE ID, issuer, expiry, trust anchor (root CA) and more.
- ③ The accepted-client policy: the clients allowed to communicate, with their acquisition mode, certificate expiry and status.

First comes the trust domain. In this demo it is `margo.demo`, and every SPIFFE ID begins with this name ([Identity Model](https://docs.margo.org/specification/identity/identity-framework/#identity-model)). The management server also has its own certificate, whose ID is `spiffe://margo.demo/margo/wfm/flightctl-wfm`. This is the server certificate of the Workload Management API ([management server identity](https://docs.margo.org/specification/identity/wfm-identity-profile/#wfm-identity)).

Next is the issuing side. There is a root CA, which is the anchor of trust, and an issuing CA, which does the actual signing. The issuing CA is an intermediate CA and is delivered in a chain together with the certificate ([X.509 identity certificate profile](https://docs.margo.org/specification/identity/svids/#x509-svid-profile)).

The verifying side needs to know which root CAs to trust. The list of trusted CAs for that purpose is the SPIFFE bundle (trust bundle). It takes the form of a key set (JSON Web Key Set), carries `spiffe_sequence` and `spiffe_refresh_hint`, and is published at `/.well-known/spiffe/bundle.json` on the certificate issuing service ([Trust Bundle Retrieval Endpoint](https://docs.margo.org/specification/identity/trust-bundle-and-discovery/#trust-bundle-retrieval-endpoint)).

A valid certificate alone is not enough to be allowed to communicate. The management server keeps the SPIFFE IDs of clients that are allowed to communicate in the accepted-client policy ([Authorization](https://docs.margo.org/specification/identity/wfm-identity-profile/#authorization)). Finally, there are the initial trust anchors. These are the CAs a device uses to verify the certificate issuing service and the registry the very first time ([Initial-Trust Anchors and Pins](https://docs.margo.org/specification/identity/credential-provisioning/#initial-trust-anchors-and-pins)).

For details of the setup, see [Certificate architecture](../references/certificate-architecture.en.md).

## How devices acquire certificates

How a device obtains its own identity certificate (the device's proof of identity) is called the acquisition mode. The specification defines two modes ([Acquisition Modes](https://docs.margo.org/specification/identity/credential-provisioning/#acquisition-modes)).

The first is enrolled. The device creates its own key and sends a certificate signing request (Certificate Signing Request) to the certificate issuing service (Margo Identity Service) to have it signed. In this demo, the client creates an ECDSA P-256 key at `/var/lib/margo/identity/svid.key` (0600) and sends the request to `POST /enroll/v1/svid` on the certificate issuing service. Because the private key never leaves the device, this is the default and recommended mode.

The second is installed. The certificate issuing service creates the key and the certificate, and they are delivered to the device through the operator's channel. The devices in this demo cannot use installed ([see the section below](#about-installed-mode)).

### What happens in enrolled mode

The following diagram shows the flow in enrolled mode, from receiving the first certificate to renewing it later.

```mermaid
sequenceDiagram
  autonumber
  participant C as Management client (device)
  participant M as Certificate issuing service
  C->>C: Create a key (the key never leaves the device)
  C->>M: POST /enroll/v1/svid (certificate signing request and one-time enrollment token)
  M->>M: Decide the SPIFFE ID and sign the identity certificate
  M-->>C: Identity certificate chain
  C->>C: Delete the enrollment token
  Note over C,M: Once half the lifetime has passed
  C->>C: Create a new key
  C->>M: POST /enroll/v1/svid (new certificate signing request, TLS authentication with the current identity certificate)
  M-->>C: New identity certificate chain
  C->>C: Reconnect with the new certificate without restarting
```

Notice that the first request and the renewal request prove identity in different ways. The first request is authenticated with a one-time enrollment token (`/etc/margo/enrollment-token`). The token is delivered inside the bootstrap script and is deleted once used. A renewal request is verified with TLS client authentication using the current identity certificate.

Also, it is the issuing side, the certificate issuing service, that decides the SPIFFE ID. The SAN written in the certificate signing request is taken only as a hint ([issuance by certificate signing request](https://docs.margo.org/specification/identity/credential-provisioning/#issuance-by-csr)). This prevents a device from claiming a different name on its own.

### Settings

Set the acquisition mode and lifetime on the "Credential acquisition" tab and click "Save". The API is `PUT /wfm/v1/identity/settings`.

![The Credential acquisition tab, with the default mode, the request box and Sign numbered](../../images/screens/en/identity-enrollment.png)

- ① Choose the acquisition mode for newly registered clients.
- ② The box for pasting a certificate signing request ([Signing certificate signing requests manually](#signing-certificate-signing-requests-manually)).
- ③ "Sign" signs the chosen client's request.

"Default mode for new clients" is the mode for newly registered clients; the default is enrolled. "Certificate lifetime (hours)" is the lifetime of the identity certificate; the default is 24 hours. "Bundle spiffe_refresh_hint (seconds)" is the bundle's `spiffe_refresh_hint`. When you try a root CA rotation, setting it to 60 seconds shortens the wait.

The client renews automatically once half of its lifetime has passed. To make it renew right away, click "Request renewal" on the "Identity" tab of the device details. Renewal also replaces the key. For lifetime guidance, see [identity certificate lifetime guidance](https://docs.margo.org/specification/identity/identity-lifecycle/#svid-lifetime-guidance) in the specification.

### About installed mode

You cannot switch a device to installed mode in either mode.

In standalone mode, this is because there is no safe channel for delivering a key created by the management server to the device. Specifying installed with the `acquisition` action returns 409. In flightctl mode, the devices have no Margo certificate in the first place, so the `acquisition` action itself returns 409.

## Signing certificate signing requests manually

You can also try a procedure in which, instead of the automatic request, the operator signs the certificate signing request and delivers the certificate (standalone mode). This is a flow in which a signed chain is ingested afterwards, corresponding to [Chain Ingestion](https://docs.margo.org/specification/identity/credential-provisioning/#chain-ingestion) in the specification. The following diagram shows the flow.

```mermaid
flowchart LR
  a["Copy the device's<br/>svid.csr"] --> b["Paste it into &quot;Manual signing<br/>of certificate requests&quot;"]
  b --> c["Choose the client ID<br/>and click &quot;Sign&quot;"]
  c --> d["Delivered to the device in<br/>svidChain of client-config"]
  d --> e{"The client<br/>verifies the chain"}
  e -- "Valid" --> f(["Ingest it"])
  e -- "Invalid" --> g(["Log the reason"])
```

Here are the steps.

1. Copy the contents of `/var/lib/margo/identity/svid.csr` on the device. You can display it with `sudo cat` in the terminal.
2. Under "Manual signing of certificate requests" on the "Credential acquisition" tab, choose the client ID. Paste the request (② in the screen under [Settings](#settings)) and click "Sign" (③ in the same screen).
3. The signed chain is delivered to `/var/lib/margo/import/svid-chain.pem` on the device through `svidChain` in the vendor extension `client-config`.
4. The client ingests only a chain that certifies its own key.

Before ingesting, the client checks three things: that the certificate certifies its own key, that the SPIFFE ID has the form of a management client in its own trust domain, and that RFC 5280 path validation succeeds up to a root CA in the bundle. If any of these fails, it logs an error explaining why.

Signing for a device in flightctl mode returns 409.

## Rotating the root CA

The root CA (trust anchor) also has to be replaced eventually, either when it expires or when its key may have leaked. Replacing it all at once, however, would cut off communication with devices that do not know the new CA yet.

That is why the specification's [Trust Anchor Rotation Playbook](https://docs.margo.org/specification/identity/identity-lifecycle/#trust-anchor-rotation-playbook) defines a way to replace it gradually in four steps. In this demo, you operate it on the "Trust anchor rotation" tab, and applications and Workload Management API communication keep running throughout every step. The following diagram shows the states of the rotation.

```mermaid
stateDiagram-v2
  idle: Not started (one root CA)
  published: New CA published (old and new)
  published: ② Wait until it reaches every device
  switched: Issuance switched (issued by the new CA)
  [*] --> idle
  idle --> published: ① Start rotation
  published --> idle: Abort rotation
  published --> switched: ③ Switch issuance to the new CA
  switched --> idle: ④ Retire the old root CA
```

As the diagram shows, the heart of this method is a period in which both the old and new CAs are trusted at the same time. Here are the steps.

1. Click "Start rotation". This creates a new root CA and issuing CA and puts both the old and new ones in the bundle. At this point, `spiffe_sequence` goes up.
2. Wait. When "Bundle held" under "Client progress" shows "current" for every client, you can move on.
3. Click "Switch issuance". From then on, identity certificates chain to the new root CA. The management server's identity certificate is recreated, and clients are asked to renew. When "Certificate on new anchor" and "Management server certificate on issuing anchor" all show "yes", you can move on.
4. Click "Retire old anchor". This removes the old root CA from the bundle. Any remaining identity certificates that chain to the old root CA are rejected.

The screen below is the "Trust anchor rotation" tab before a rotation starts.

![The Trust anchor rotation tab, with the list of steps and Start rotation numbered](../../images/screens/en/identity-rotation.png)

- ① The four steps. The current step has a blue border, and only its button can be clicked.
- ② "Start rotation" begins step 1. As the steps advance, the next step's button appears.

"Client progress" at the bottom of the screen shows what steps 2 and 3 are waiting for.

You can follow the progress in step 2 because clients present their identity certificate when they fetch the bundle. This lets the certificate issuing service know which bundle version each client holds. Devices in flightctl mode have no Margo client, so they are not included in the progress.

During the rotation, the verifying side accepts certificates that chain to either of the root CAs in the bundle. The API is `GET /wfm/v1/identity/rotation` and `POST /wfm/v1/identity/rotation/{step}` (`step` is `publish`, `switch`, `retire`, or `abort`).

### When you cannot follow the steps in order

If you try to skip a step, it is rejected with 409. If you really need to move ahead, you can force it with "Force".

When you are in a hurry, for example in response to a compromise, use "Force (revoke remaining)". As the name says, the remaining certificates that chain to the old root CA become invalid.

To call off the rotation, click "Abort rotation". You can abort while the new CA is published, that is, before step 3.

## Checking by stopping communication

Clicking "Retire" in the device details lets you confirm that the Workload Management API returns 403 `not-authorized` even to a device with a valid certificate.

This relates to how Margo deals with certificate revocation. The specification has no mechanism for automatic revocation. Instead, it lists three measures: removal from the accepted-client policy, root CA rotation, and short lifetimes ([Operator Revocation Playbook](https://docs.margo.org/specification/identity/identity-lifecycle/#operator-revocation-playbook)). This demo also uses these three in place of revocation.

## In flightctl mode

Flightctl mode is a setup that makes existing software (flightctl) conform to the Margo specification. Because the devices have no Margo client, no Margo certificates (identity certificates) are issued for devices. The device identity and the communication between the Gateway and the devices are handled by flightctl's own mechanisms (the certificate flightctl issues at enrollment, and mutual TLS).

Even so, the management server's certificate, the trust bundle, and root CA rotation still matter. In flightctl mode, they serve the parties that use the Workload Management API (the API playground, the conformance tests, and external Margo clients). The device certificate procedures that make up most of this document, on the other hand, are not available. A note at the top of the screen explains this as well.

## Related documents

- [Certificate architecture](../references/certificate-architecture.en.md)
- [Managing devices](managing-devices.en.md#stopping-and-resuming-communication)
- [Design of identity and trust](../../developer/architecture/identity-and-trust.en.md)
