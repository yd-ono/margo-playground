[日本語](security-guidelines.md) | **English**

# Security guidelines

This demo is meant for a local test environment; it does not aim for production-grade security. This chapter describes the security features that Margo's Workload Management API and the certificate issuing service (Margo Identity Service) implement, the places where the demo deliberately relaxes security, and what to change when moving closer to production.

It is for readers who want to know the risky spots before showing the demo to others, and for those who want to use this demo as a reference for a production design. By the end, you will be able to tell what is protected according to the specification and what has been left open on purpose.

## What is protected and what is relaxed

In a nutshell, communication between devices and the management server (Workload Fleet Manager) is protected as the Margo specification prescribes, while everything around it is left open to make testing easy. What is protected is the Workload Management API (TLS 1.3 and mutual TLS, authentication by SPIFFE ID, the admission policy) and the certificate issuing service (initial trust anchor, one-time enrollment tokens).

The northbound REST API and the UI, on the other hand, have no authentication. The registry, the central collector, and SSH to devices are relaxed too. Secrets are kept as plaintext files under `.state/` (see [Where secrets are stored](#where-secrets-are-stored)).

The diagram below distinguishes the protected connections from the relaxed ones.

```mermaid
flowchart LR
  user["Browser (anyone)"] -->|"no authentication :8800"| ui["UI"]
  ui -->|"no authentication"| north["Northbound REST"]
  subgraph gw["margo-gateway"]
    north
    wm["Workload Management API :443"]
    mis["Certificate issuing service :9443"]
  end
  dev["Device"] ==>|"mutual TLS (TLS 1.3)<br/>identity certificate and admission policy"| wm
  dev ==>|"HTTPS (initial trust anchor)<br/>enrollment token, identity certificate, factory certificate"| mis
  dev -->|"no authentication :5050"| reg["Registry"]
  dev -->|"plaintext HTTP :4318"| otel["Central collector"]
  gw -->|"SSH (host key not verified)"| dev
```

Thick arrows are connections protected by the Margo specification; thin arrows are connections relaxed for the demo. Notice that there are only two thick arrows. What the Margo specification defines is how to protect those two.

## Implemented security features

This section introduces the security features implemented within the scope of the Margo specification, in this order: protecting communication, identification and authorization, data integrity, and operations.

### Protecting communication

The Workload Management API accepts only TLS 1.3 and only HTTP/1.1, and requires a client certificate (an identity certificate, SPIFFE Verifiable Identity Document) (see [Transport](https://docs.margo.org/specification/margo-management-interface/api-requirements-and-security/#transport) and [Minimum TLS Baseline](https://docs.margo.org/specification/identity/tls-requirements/#minimum-tls-baseline)).

The certificate issuing service and the registry, which a device talks to first, are verified with the infrastructure CA. The demo does not unconditionally trust whoever answers the first connection (see [Initial Trust Bootstrap](https://docs.margo.org/specification/identity/tls-requirements/#initial-trust-bootstrap)).

The accepted keys are restricted as well: only ECDSA P-256 / P-384, Ed25519, and RSA of 3072 bits or more (public exponent at least 65537) (see [Cryptographic Requirements](https://docs.margo.org/specification/identity/svids/#cryptographic-requirements)).

### Identification and authorization

The caller is identified only by its verified SPIFFE ID. The caller is never taken from the request's contents (see [Identity and Authentication](https://docs.margo.org/specification/margo-management-interface/api-requirements-and-security/#identity-and-authentication)). The request body can say anything the sender likes, so it cannot be grounds for trust.

Authorization is decided by the admission policy. Only clients registered by SPIFFE ID are accepted, and once the relationship is retired (retire), requests get `403` even with a valid certificate (see [Authorization](https://docs.margo.org/specification/identity/wfm-identity-profile/#authorization)).

There is a check in the other direction too. The client verifies the management server by its SPIFFE ID, not by DNS name (see [recognition by the management client](https://docs.margo.org/specification/identity/wfm-identity-profile/#recognition-by-the-wfm-client)).

Certificates are obtained in enrolled mode by default. The private key never leaves the device. The enrollment token for the first time is single-use, and the Gateway compares only its hash (see [Acquisition Modes](https://docs.margo.org/specification/identity/credential-provisioning/#acquisition-modes) and [Key Handling](https://docs.margo.org/specification/identity/credential-provisioning/#key-handling)).

Zero-touch onboarding, a custom extension, is protected by the same principles (outside the specification; see [Identity Layers](https://docs.margo.org/specification/identity/credential-provisioning/#identity-layers-informative)). The factory certificate (Initial Device Identifier) is used only after validating its path up to a trusted manufacturer's CA and checking `clientAuth`. Only serial numbers the operator has reserved for admission (or manufacturers set to auto-claim) are accepted. The management server decides the name and SPIFFE ID, and attempts from devices without a reservation are recorded.

### Data integrity

The demo also checks that deployment instructions reaching the device have not been tampered with along the way. The client checks that the State Manifest's ETag matches the digest of the body and that `manifestVersion` has increased. It also checks the digests of the YAML and the bundle, and does not adopt them if they do not match (see [Client Validation Rules](https://docs.margo.org/specification/margo-management-interface/desired-state/#client-validation-rules)).

Compose Archives are validated too. There must be exactly one top-level directory, and absolute paths, `..`, and links pointing outside are rejected. Bits such as setuid are stripped, and the total size is limited to 64 MiB (see [Security Constraints](https://github.com/margo/deployment-specification-compose/blob/pre-draft/specification/applications/application-registry.md#security-constraints)).

### Protecting operations

Rate limiting is per client on the Workload Management API (`rateLimitPerMinute`), and 30 requests per minute per source IP on the enrollment endpoint (see [Retry Semantics](https://docs.margo.org/specification/margo-management-interface/api-requirements-and-security/#retry-semantics)).

The client records anomalies in logs marked `[SECURITY]` (see [Security Event Logging](https://docs.margo.org/specification/identity/identity-security-considerations/#security-event-logging)). These cover bundle rejection, sequence regression, and staleness; ETag mismatches; `manifestVersion` rollbacks; and digest verification failures.

Telemetry leaves the device only when the end user has allowed it (see [Exporting Observability Data](https://docs.margo.org/specification/observability/collecting-workload-observability-data/#exporting-observability-data)).

### How flightctl mode differs

The client-side items above are features of the Margo management client on devices in standalone mode. Specifically, these are server identification, certificate acquisition, integrity of the desired state, and security logging.

Devices in flightctl mode have no Margo management client. Communication between the device and the management server is protected by flightctl's own mechanism (the agent's mutual TLS certificate). Margo's Workload Management API and its authentication still run in flightctl mode, for the API playground, the conformance checks, and external clients.

## Where the demo relaxes security

From here on are the places that are deliberately relaxed. Each is the result of prioritizing ease of testing or convenience for the demo. If you put this environment where other people can touch it, check this section in particular.

### No authentication on the northbound API and the UI

The northbound REST API `/wfm/v1/*` has no authentication or authorization. The Gateway publishes it only on `127.0.0.1:8480`. However, the UI's nginx (`0.0.0.0:8800`) proxies all of `/wfm/` to the Gateway, so anyone who can reach the UI can perform every operation.

Every operation includes powerful ones: creating and deleting deployments, resetting the demo, rotating the trust anchor (including with `force`), and signing certificate signing requests (`sign-csr`). Anyone can also fetch bootstrap scripts (including new enrollment tokens) and open a terminal on a device.

In addition, the terminal's WebSocket does not check `Origin` (`CheckOrigin` always allows).

### SSH to devices

For the terminal feature in standalone mode, the Gateway connects to devices over SSH. It uses `ssh.InsecureIgnoreHostKey()` and does not verify the device's host key, because the VMs are recreated often. The deployment scripts' `vm_ssh` also connects with `StrictHostKeyChecking=no` and `UserKnownHostsFile=/dev/null`.

The SSH private key `.state/vms/id_ed25519` has no passphrase and is also mounted into the Gateway's container.

The VM user `margo` has a fixed, known password (the value is in `deploy/50-edge-vms.sh`). SSH password authentication is enabled, and `sudo` requires no password. In other words, the terminal gives you root access to the device.

### flightctl (flightctl mode)

The flightctl API configuration specifies `auth.insecureSkipTlsVerify: true`. The OIDC issuer is plaintext HTTP (`http://margo-gateway:8090/oidc`). Every user holding a token whose signature can be verified gets the `flightctl-admin` role. Rate limiting is also turned off with `rateLimit.enabled: false`. `tools/fctl-api.sh` makes its calls with `curl -k` (without verifying the server certificate).

One more thing to be aware of is where trust is placed. In flightctl mode, the Gateway's flightctl adapter takes flightctl's device status at face value and builds Margo's Profile and Deployment Status from it. These are not reports signed by the device itself.

### Zero-touch onboarding

A manufacturer with "auto-claim" (`autoClaim`) turned on has all of its devices accepted, as long as they hold that manufacturer's factory certificate, no matter who brings them in. Stolen devices, or devices shipped for another organization, cannot be told apart. It is off by default. In production, the practice should be to reserve only the serial numbers of the devices you bought.

Revocation of factory certificates (CRL, OCSP) is not checked. When you stop trusting a manufacturer (`DELETE /wfm/v1/ztp/manufacturers/{id}`), new enrollments from then on are refused. Devices that are already enrolled, however, renew with their identity certificates, so they are not affected when you stop trusting the manufacturer. To stop them, retire or decommission the devices.

The way keys are stored also differs from the real thing. The keys of the CA playing the manufacturer and of the factory certificates are kept in plaintext in `.state/` on the host (see [Where secrets are stored](#where-secrets-are-stored)). A real manufacturer would keep the CA key in something like an HSM, and the factory certificate's key in the device's TPM or secure element.

The first-boot script of `deploy/70-ztp-device.sh` contains the factory certificate's private key, which is also embedded in the cloud-init configuration (`.state/vms/<VM>-user-data`). The shared image's script (`GET /wfm/v1/ztp/image`), on the other hand, can be fetched without authentication, but it contains no secrets (enrollment tokens or keys).

The record of devices waiting for admission (`attempts`) keeps only attempts from devices with a valid factory certificate. The certificate issuing service's rate limit on enrollment (30 per minute per source IP) applies to zero-touch onboarding in the same way.

### Sending telemetry

Telemetry from a device's collector to the central collector is sent over plaintext HTTP (`tls.insecure: true`, `http://192.168.150.1:4318`). The central collector has no authentication. `kubeletstats` in the Kubernetes collector is also `insecure_skip_verify: true`.

### Registry

`margo-registry` (`0.0.0.0:5050`) has no authentication, and deletion is enabled (`REGISTRY_STORAGE_DELETE_ENABLED=true`). Signatures on packages and images are not verified; integrity relies on OCI digest matching.

### Privileges on devices

The management client (standalone) and the OTEL collector run `privileged`, with SELinux labeling disabled and the podman socket mounted. The collector mounts the host's `/` read-only and runs as root. Private keys are stored in software (file mode `0600`); no hardware such as a TPM is used.

### Where secrets are stored

Secrets are kept as plaintext files under `.state/`. The table below lists which file holds what. Use it to identify the files that need careful handling when you hand the environment over to someone or clean it up.

| File | Contents |
|---|---|
| `.state/flightctl/secrets.env` (`0600`) | Passwords for PostgreSQL (admin, app, migrator) and valkey |
| `.state/flightctl/pki/`, `.state/flightctl/encryption/key` | flightctl's CA key and encryption key |
| `.state/margo/data/pki/*.key` | Keys of the trust domain's root CA, issuing CA, infrastructure CA, and management server; client keys in installed mode; the OIDC signing key |
| `.state/margo/data/state.json` (`0600`) | Unused enrollment tokens (kept in plaintext until used) |
| `.state/vms/id_ed25519` | SSH private key for device maintenance |
| `.state/factory/<manufacturer>/ca.key`, `devices/*/device.key` | Private keys of the manufacturer CA and the factory certificates for `deploy/70-ztp-device.sh` |
| `.state/vms/<VM>-firstboot.sh` (`0600`) | First-boot script for zero-touch onboarding (includes the factory certificate's private key) |
| `.state/margo/sim/` | The simulator's simulated manufacturer CA key, and the keys of the simulated devices' factory certificates and identity certificates |
| `.state/vms/<VM>-user-data` | cloud-init configuration. In flightctl mode, it also contains the agent's enrollment configuration (including keys) |

One more caveat: `deploy/20-flightctl.sh` passes secrets to containers as environment variables, so they are visible with `podman inspect`.

### Published ports

Which ports are open to whom is basic information for thinking about protection. The table below lists the published ports and the authentication each requires. Ports whose "Bind" is `0.0.0.0` accept connections from anyone who can reach the host.

| Port | Bind | Purpose | Authentication |
|---|---|---|---|
| `8800` | `0.0.0.0` | UI (proxies the northbound API) | None |
| `9443` | `0.0.0.0` | Certificate issuing service | Enrollment only (enrollment token, identity certificate, or factory certificate for zero-touch onboarding) |
| `5050` | `0.0.0.0` | OCI registry | None |
| `4318` | `0.0.0.0` | Central OTLP/HTTP | None |
| `443` | `192.168.150.2` | Margo Workload Management API | Mutual TLS |
| `3443`, `7443` | `0.0.0.0` | flightctl API and agent endpoint (flightctl mode) | OIDC / mutual TLS |
| `8480` | `127.0.0.1` | Northbound REST | None |
| `9095` | `127.0.0.1` | Prometheus | None |

`deploy/10-networks.sh` opens `7443`, `3443`, `443`, `9443`, `5050`, and `4318` in firewalld's `libvirt` zone. It does not change the settings of other zones.

### Other

There are a few other minor relaxations:

- The certificate issuing service also accepts TLS 1.2.
- There are no certificate revocation lists (CRL) or OCSP. Revocation is substituted by the admission policy (retire, delete) and retiring the trust anchor.
- The build uses `curl | bash` (MicroShift's `quickrpm.sh`) and downloads `kubectl` and `helm` without verifying checksums.
- The event log keeps the request and response bodies of the Workload Management API and the certificate issuing service (including certificate signing requests and certificate chains), up to 4000 characters for the Workload Management API and 1500 characters for the certificate issuing service.
- Resetting the demo turns off rate limiting (`rateLimitPerMinute: 0`).

## What to change when moving toward production

Finally, here is the direction to take when bringing this demo closer to a production design. It amounts to tightening the relaxed spots from the previous section, in roughly the same order.

### Tighten the entry points

First, add user authentication (such as OIDC) and role-based authorization to the northbound API and the UI, and publish them over TLS. Check `Origin` on the terminal's WebSocket.

Publish only the ports you need, only on the networks that need them, and restrict them with the host firewall. Restrict the certificate issuing service to TLS 1.3 as well, unless you need otherwise.

### Tighten maintenance access to devices

For maintenance connections to devices, pin and verify host keys (`known_hosts`). Stop using password authentication and passwordless `sudo`, and protect keys with a passphrase or dedicated key management. Do not use default passwords in the VMs' initial setup either, and do not leave secrets in the cloud-init configuration.

### Protect secrets and keys

Stop using plaintext files in `.state/` and use a secrets management system (podman secret, Vault, and so on). Store CA keys, especially the root CA key, offline or in an HSM.

On devices, keep `privileged` to the bare minimum and enable SELinux. Protect private keys with a TPM or similar hardware.

### Tighten the surrounding services

For flightctl, stop using `insecureSkipTlsVerify` and use an HTTPS OIDC issuer. Assign roles per user and enable rate limiting.

For telemetry, put TLS and authentication on the central collector, and stop using `insecure` when sending from devices. For the registry, require authentication and TLS, restrict deletion, and verify signatures (cosign or similar).

Do not set `rateLimitPerMinute` to 0 for the Workload Management API's rate limiting.

### Harden identity operations

For zero-touch onboarding, do not use "auto-claim"; reserve only the serial numbers you purchased. Protect the factory certificates' keys with hardware, and check the manufacturer CA's revocation information. Once Margo settles on a standard method such as FDO or BRSKI, switch to it.

For revocation, keep identity certificate lifetimes short and add a revocation mechanism if needed.

### Verify the build procedure

In the build procedure, verify the checksums or signatures of the binaries and scripts you download.
