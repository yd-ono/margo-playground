[日本語](demo-scenarios.md) | **English**

# Demo scenarios

This document is a script for people who show the demo in explanations and presentations.
It has one chapter per area of the Margo specification, and each chapter gives the "steps" followed by the "highlights" to point out.
If you follow the script, you can convey the flow of Margo to your audience and show which part of the specification you are checking.
For detailed explanations of the operations, see the documents linked from each chapter.

The chapters start with publishing an app, then move on to registering devices, deploying, and updating.
After that, they cover errors, downtime, certificates, retries, observability, and specification conformance testing, and finally walk through the user story end to end.
The following diagram shows the flow of the chapters.

```mermaid
flowchart LR
  c1["1. Packages"] --> c2["2. Device registration"] --> c3["3. Deployment"] --> c4["4. Update and removal"]
  c4 --> c5["5. Errors"]
  c4 --> c6["6. Downtime"]
  c4 --> c7["7. Certificates"]
  c7 --> c8["8. Retries"] --> c9["9. Observability"] --> c10["10. Conformance testing"]
  c10 --> c11["11. User story<br/>(end-to-end scenario)"]
```

Chapters 1 to 4 are the basic flow; they alone are enough to convey the backbone of Margo.
When time is short, choose chapters 1 to 4 and chapter 11.

## Prerequisites

This section summarizes what to keep in mind before you start the demo.

Open the UI at `http://<host>:8800`.
The default standalone mode is the reference setup that fully reproduces the Margo specification. You add devices with "Register device" and the install script ([Preparing devices](../installing/provisioning-devices.en.md)).
flightctl mode is a setup that makes existing software (flightctl) conform to the Margo specification. There is no Margo client on the devices; the Gateway's flightctl adapter plays that role.

Some content can be shown only in standalone mode:
the child devices in chapter 5, chapter 6, the device certificates in chapter 7, and chapter 11 (zero-touch onboarding, per-site update windows, and the device simulator).
To switch modes, run `deploy/uninstall.sh` and then `MARGO_MODE=<mode> deploy/up.sh`.

You can show the traffic behind each step in real time in the "Interface monitor."
The traffic is displayed split into the following channels:

- `margo-wm`: the device's management client ↔ the management server
- `mis`: discovery, bundle, and certificate issuance
- `registry`: the OCI registry
- `flightctl`: instructions to flightctl, and what the flightctl adapter derives (`ADAPT`)
- `gateway`: internal events

For detailed explanations of each operation, see "Usage" in the [user documentation](../README.en.md).

## 0. Using the UI

Start by showing how to find your way around the UI, so your audience does not get lost. For details, see the [UI overview](ui-overview.en.md).

The UI's default language is Japanese. You can switch to English with the "日本語" / "EN" toggle in the top-right corner. The font is Red Hat Display (Noto Sans JP for Japanese).
The home page shows "Getting started — 4 steps," a summary of the device list and deployment states, and a clickable architecture diagram.

The "Margo spec tour" (`#/tour`) is the entry point that guides you through everything.
It has 40 items in total: the margo.org user stories (11 items) and every area of the specification (29 items).
"Try" takes you to the relevant screen, and your progress is saved in the browser.

The blue "Margo specification" box on each screen shows which part of the specification that screen corresponds to.
The Japanese screens use plain wording. For example, desired state is shown as 「指示書」 (instructions), a trust anchor as 「ルート CA」 (root CA), and placement constraints as 「動かせるデバイスの条件」 (conditions for devices that can run the app).
The placement evaluation reasons that the management server returns in English are also shown translated into Japanese.

Click "Reset demo" in the top-right corner to start over from the beginning ([Resetting the demo](ui-overview.en.md#resetting-the-demo)).
There are also two screens for verification.
In the "API playground" (`#/playground`), you can call the Workload Management API over real mutual TLS as the virtual client `ui-playground` ([API playground](api-playground.en.md)).
In the "Terminal" (`#/terminal`), you can log in to an edge device from your browser and check whether the apps are running ([Terminal](terminal.en.md)).

Also tell your audience up front that what runs on the devices depends on the mode.
On standalone-mode devices, the Margo management client and the OTEL collector run as systemd Quadlets.
The client installs the apps itself (podman-compose for Compose, helm for Helm). It honors component order, `wait`, and `timeout`, and a failure does not affect other apps.
The client also reports the Profile and the status.
Device settings (polling interval, downtime, child devices, data export, and certificate renewal instructions) arrive through the vendor extension `GET /api/v1/x-margo-demo-extensions/client-config` (ETag/304), over the same mutual TLS as the Workload Management API.

On flightctl-mode devices, by contrast, only the flightctl agent runs, and the agent also installs the apps.
The adapter builds the Profile from flightctl's device information and converts flightctl's app status into the status reports.
`client-config` is not used.

In both modes, host information (OS, kernel, and addresses) goes into the Profile extension `x-margo-demo-extensions.host`.
In standalone mode the client reports it; in flightctl mode the adapter fills it in. It is used for display only.

### Why port conflicts are refused up front

When a deployment would use a host port that is already in use on the same device, the management server detects this before deploying, refuses it (409), and suggests a free port.
This is a check specific to this management server, outside the Margo specification.

The reason for refusing up front lies in how flightctl mode works.
flightctl applies a device's configuration as a whole. So if one app cannot start, every subsequent change to that device is rolled back as well.
The screen for a failed deployment shows the port conflict and (in flightctl mode) the details of flightctl's rollback.

## 1. Application packages (Application Registry → catalog)

This chapter shows the form in which an app reaches the management server ([Application Registry](https://docs.margo.org/specification/applications/application-registry/)). It is the same in both modes.

1. Open the "Application registry." The repositories in the OCI registry are listed with their types (Margo application package / Compose Archive component / Helm chart / container image).
2. Click "Register" for an Application Package that is not yet registered.
3. In "Publish an Application Package," upload `margo.yaml` and its accompanying files, and click "Push to registry."
4. Open the app in the "Application catalog" and show each tab.

The first highlight is that the management server reads the package in the order the specification defines.
The management server requests `GET /v2/{name}/tags/list` (paged with `n`/`last`), `GET /v2/{name}/manifests/{tag}`, and `GET /v2/{name}/blobs/{digest}`, in that order ([Retrieving an Application Package](https://docs.margo.org/specification/applications/application-registry/#retrieving-an-application-package)).

While reading the package, it also validates the contents.
It checks `artifactType = application/vnd.margo.app.v1+json`, the empty config, the `application/vnd.margo.app.description.v1+yaml` layer, and the media types of icon, descriptionFile, licenseFile, and releaseNotes.
Most importantly, it checks that the tag matches metadata.version.

Publishing in step 3 runs the app developer's push procedure (push the blobs → push the manifest) ([Uploading an Application Package](https://docs.margo.org/specification/applications/application-registry/#uploading-an-application-package)).
In the app details, you can show the description (Markdown), the deployment profiles, placement constraints, parameters and schema, release notes, license, the Application Description YAML, and the OCI manifest.

How demo extensions are handled is another highlight.
Line Monitor's `x-margo-demo-wfm-extensions` (for the management server) is not used and is not passed to devices.
`x-margo-demo-device-extensions` (for devices) is included in the ApplicationDeployment ([Specification extensions](https://docs.margo.org/specification/applications/application-description/#specification-extensions)).

For details, see [Managing the application catalog](managing-catalog.en.md).

## 2. Device registration

This chapter shows how a device joins the management server and communicates its capabilities ([Profile](https://docs.margo.org/specification/margo-management-interface/profiles/)).
You can try it in either mode, but it looks different in each.

### standalone mode (relationship with the Margo management client)

In standalone mode, the Margo client inside the device obtains its own certificate and introduces itself to the management server.

1. Register the device with "Devices" → "Register device" (on the demo VMs, `deploy/60-standalone-devices.sh` does the same thing over SSH).
2. Run the issued install script on the device.
3. Show "Profiles" in the device details.

The following diagram shows the exchanges behind these steps.

```mermaid
sequenceDiagram
  autonumber
  participant O as Operator (UI)
  participant W as Management server / certificate issuing service
  participant C as Margo client (device)
  O->>W: "Register device" (add to the allow list)
  W-->>O: Install script (with a one-time enrollment token)
  O->>C: Run the script as root
  C->>W: GET /.well-known/margo and SPIFFE bundle (verified with the initial trust anchor)
  C->>W: POST /enroll/v1/svid (certificate signing request for a key generated on the device)
  W-->>C: Identity certificate
  C->>W: PUT /api/v1/profile/{id} over mutual TLS with the identity certificate
```

Point out that the client reports its Profile only after it has received its identity certificate (SPIFFE Verifiable Identity Document).

Step 1 adds `spiffe://margo.demo/margo/wfm/flightctl-wfm/client/<id>` to the allow list.
The install script is served by `GET /wfm/v1/clients/{id}/bootstrap` and starts the Margo client and the OTEL collector with systemd (Quadlet).

With its identity certificate, the client opens a mutual TLS connection to the management server (`spiffe://margo.demo/margo/wfm/flightctl-wfm`) and verifies that it is the genuine management server ([Recognition by the management client](https://docs.margo.org/specification/identity/wfm-identity-profile/#recognition-by-the-wfm-client)).
The reported Profile includes deployment/compose and helm, cpu, memory, storage, peripherals, interfaces, and more. What to report is defined by each deployment technology specification ([Deployment Technology Specifications Registry](https://docs.margo.org/deployment-technology-specifications/registry)).

gw-01 is a see-thru gateway, so its report is a little different.
It does not run apps itself, so it reports empty capabilities, and along with them it reports its children `gw-01/sensor-a` and `gw-01/sensor-b` ([See-thru gateways](https://docs.margo.org/specification/margo-management-interface/profiles/#see-thru-gateways)).

As a way that needs no per-device script, you can also introduce zero-touch onboarding (a demo extension).
With the factory certificate installed at the factory, the device receives its identity certificate from `POST /enroll/v1/svid`, and the management server decides its name ([Adding devices with zero-touch onboarding](zero-touch-onboarding.en.md), chapter 11).

### flightctl mode (flightctl enrollment → flightctl adapter)

In flightctl mode, devices are enrolled through flightctl's own mechanism, and the adapter builds the Margo Profile.

1. Through cloud-init, the VM installs the flightctl agent and submits an enrollment request to flightctl using the enrollment configuration issued by the Gateway.
2. Under "Pending enrollment requests" on the "Devices" page, specify the management server's client ID and click "Approve." The role is always device. You can also use the "Enrollment" auto-approval setting in "Management server settings."
3. "Profiles" in the device details shows the capabilities that the adapter derived.

The information behind the Profile is collected through the device owner's configuration.
`/etc/flightctl/conf.d/50-margo-system-info.yaml` and the `custom-info.d` scripts make the agent also report the number of CPU cores, memory, free space, and so on.

In this mode, no Margo client, identity certificate, or enrollment token is distributed to the devices.
The only things in flightctl's device configuration are the OTEL collector and its settings.

Every 10 seconds, the adapter reads flightctl's device information (`status.systemInfo`) and stores it in the same form as `PUT /api/v1/profile/<id>`.
This derivation is recorded as `ADAPT` in the `flightctl` channel of the interface monitor.
Note that flightctl mode has no see-thru gateway.

For details, see [Managing devices](managing-devices.en.md).

## 3. Deployment

This chapter shows the flow from evaluating placement constraints to the ApplicationDeployment and then the State Manifest ([Desired State](https://docs.margo.org/specification/margo-management-interface/desired-state/#deployment-workflow)).
In flightctl mode, you can show it all the way through to handing off to flightctl.

1. Open the app in the "Application catalog" and click "Deploy this version."
2. In "Technology," choose Compose or Helm.
3. In "Target," show the management server's evaluation results and reasons.
4. In "Configure," fill in the form generated from `configuration.sections`.
5. In "Review," click "Deploy."
6. Show the tabs of the deployment details in order.

The evaluation in step 3 checks key existence (Exists) and evaluates placementConstraints.
Rule sets are combined with OR and expressions with AND, and every operator is supported. The result and reason for each expression are displayed ([PlacementConstraints Attributes](https://docs.margo.org/specification/applications/application-description/#placementconstraints-attributes)).
In standalone mode, the see-thru gateway also appears as "gateway · autonomous."

The input checks in step 4 validate values against the `schema`.
They cover required / allowEmpty, length, regular expressions, ranges, precision, choices, multiple selection, and boolean.

In step 6, first show the ApplicationDeployment YAML in the "Configuration & YAML" tab.
The sha256 of these bytes is the digest ([Protocol: Digest](https://docs.margo.org/specification/margo-management-interface/desired-state/#protocol-digest)).
The "Status" tab shows `pending → installing → installed` as reported by the client (the adapter in flightctl mode), the component states, `adoptedManifestVersion`, and the history.

The remaining tabs differ by mode.
In standalone mode, "On the device" shows how the client installs each component.
In flightctl mode, "South-bound (flightctl)" shows the generated flightctl apps (`m-<id>-<component>`), the agent's status, and the mapping table from flightctl states to Margo states ([Deployment states and error codes](../references/deployment-statuses.en.md#status-mapping-in-flightctl-mode)).

We recommend the following combinations of apps and targets to show:

- Install Hello World with Compose on edge-01 and show the response at `http://192.168.150.11:<hostPort>`.
- Install Line Monitor with Compose (two components, a Compose Archive with `env_file`) on edge-01 and show the component installation order.
- Install Line Monitor with Helm on edge-02 (MicroShift) and open `http://192.168.150.12:<nodePort>`. This shows the same package running with a different technology.
- Install Vision Inspector with Compose on gw-01/\* (standalone). The gateway picks the child that has a camera, and the reported `workloadTargetId` becomes `gw-01/sensor-a` ([Example: Gateway Autonomous Deployment Specification](https://docs.margo.org/specification/margo-management-interface/desired-state/#example-gateway-autonomous-deployment-specification)).

Installing Line Monitor with Helm on edge-02, in particular, is the scene where you can show "build once, run on any device" with your own eyes.

For details, see [Deploying applications](deploying-applications.en.md).

## 4. Update, upgrade, and removal

This chapter shows operations that change an app after it has been installed ([Deployment Workflow](https://docs.margo.org/specification/margo-management-interface/desired-state/#deployment-workflow)). You can try them in either mode.

When you change settings or the version (Hello World 1.0.0 → 1.1.0) with "Reconfigure / upgrade," a new digest and a new `manifestVersion` appear.
When an ApplicationDeployment changes, the list's version goes up too, and the device notices the change by looking at it.

Immutable settings such as ports cannot be changed. The UI locks them, and the management server also rejects such changes with 422.

With "Delete," being removed from the State Manifest is the only signal to remove the app.
The client reports `removing → removed`.
In flightctl mode, the adapter records `removing` while the flightctl app remains and `removed` once it is gone.

## 5. Errors and reserved codes

This chapter shows what a device reports when something fails ([Error Attributes](https://docs.margo.org/specification/margo-management-interface/deployment-status/#error-attributes)).
Only the example that uses child devices is specific to standalone mode.

In standalone mode, you can show the gateway's reserved codes.
In "Child devices" in the device details, set `sensor-b` to "unreachable (102)," then deploy to `gw-01/sensor-b`.
Code 102 (cannot communicate with the child device, source = gw-01) is then reported.

You can also show a failure caused by the device-side placement evaluation.
In the wizard, turn on "Allow ineligible targets (demonstrates device-side evaluation and failure reporting)" and deploy to a device that does not meet the constraints; the result is `PLACEMENT_CONSTRAINTS_NOT_SATISFIED`.
In flightctl mode, the adapter (in its role as the device's management client) evaluates this. It holds the deployment back without passing it to flightctl and records the same code.

In addition, in flightctl mode, when flightctl does not accept the device configuration, the result is `FLEET_MANAGER_REJECTED`.
When a Helm component exceeds its `timeout`, the result is `TIMEOUT`; when a container exits abnormally, it is `CONTAINER_EXITED`.

For the list of codes, see [Deployment states and error codes](../references/deployment-statuses.en.md).

## 6. Extended management client downtime

Factory devices have time windows when they should not communicate.
This chapter shows the mechanism that decides the interval and time window in which a device communicates with the management server, as well as its downtime.

This feature is available only in standalone mode. Devices in flightctl mode have no management client, and the settings API returns 409.

1. Open "Polling & downtime" in the device details.
2. Set "Polling interval (seconds)" (rate), "Polling period" (period), and "Known downtime," and save.
3. In the "Interface monitor," show that the device's traffic stops during the downtime.

The settings reach the client through the vendor extension `client-config`.
During downtime, the client does not communicate with the management server at all ([Extended Workload Fleet Manager Client Downtime](https://docs.margo.org/specification/margo-management-interface/api-requirements-and-security/#extended-wfm-client-downtime)).
If you want to try it right away, click "Add downtime (next 5 min)."

## 7. Identity and trust

This chapter shows the mechanism for verifying the other side of a connection ([Identity Lifecycle](https://docs.margo.org/specification/identity/identity-lifecycle/)).
Operations involving device certificates are available only in standalone mode.

First, open "Overview" in "Identity & trust."
Show the trust domain, the management server's identity certificate, the issuing CA (the intermediate CA bundled into the identity certificate chain), the SPIFFE bundle (key set, `spiffe_sequence`, `spiffe_refresh_hint`), the allow list, and the initial trust anchor.

Next, click "Retire" in the device details.
The client's requests are then rejected with 403 `not-authorized`. The key point is that they are rejected even though the certificate is still valid.
Even so, the apps keep running. "Reinstate" restores communication.

With "Renew certificate," an enrolled client creates a certificate signing request with a new key, authenticates with its current identity certificate, sends the request to the certificate issuing service, and renews its certificate.
The client reconnects without restarting.

In flightctl mode, there is no Margo client on the devices, so no device identity certificates are issued (the device identity is flightctl's certificate).
The management server's identity certificate, the bundle, and rotation are used for the API playground, specification conformance testing, and the Workload Management API for external Margo clients.

### 7.1 How certificates are obtained (Identity & trust › Credential acquisition / device details › Identity)

This section digs into how a device gets its certificate.

The default mode is enrolled.
The client generates an ECDSA P-256 key (`/var/lib/margo/identity/svid.key`) and sends a PKCS#10 certificate signing request (`svid.csr`) to the certificate issuing service's `POST /enroll/v1/svid` ([Issuance by certificate signing request](https://docs.margo.org/specification/identity/credential-provisioning/#issuance-by-csr)).
The key never leaves the device.

On the first request, the device proves its identity with a one-time enrollment token. The install script places the token in `/etc/margo/enrollment-token` and deletes it after use.
On renewal, TLS client authentication with the current identity certificate is used.
The SAN in the certificate signing request is ignored, and the issuer decides the SPIFFE ID.

By default, an identity certificate lives for 24 hours. It is renewed automatically at half its lifetime, and each issuance is recorded in "Issuance history."

You can also exchange certificate signing requests manually.
Paste the device's `/var/lib/margo/identity/svid.csr` into "Manual signing of certificate requests" to sign it.
The chain is delivered to `/var/lib/margo/import/svid-chain.pem` through `client-config`, and the client imports only a chain that certifies its own key ([Chain Ingestion](https://docs.margo.org/specification/identity/credential-provisioning/#chain-ingestion)).

You cannot switch to the installed mode, in which the certificate issuing service generates the key.
In standalone mode there is no path for delivering the key, so the result is 409; in flightctl mode, the operation itself returns 409.

In specification conformance testing, enr-1 to enr-5 check this area:
rejecting reuse of an enrollment token, rejecting invalid proof of possession (PoP) and weak keys (P-224), and renewal with an identity certificate.

### 7.2 Trust anchor rotation (Identity & trust › Trust anchor rotation)

Sooner or later, the root CA has to be replaced, whether because it is about to expire or in case it is ever compromised.
This section shows the four-stage procedure for replacing the root CA without interrupting communication ([Trust Anchor Rotation Playbook](https://docs.margo.org/specification/identity/identity-lifecycle/#trust-anchor-rotation-playbook)).
If you first set `spiffe_refresh_hint` to 60 seconds in "Credential acquisition," the waiting time becomes shorter.

```mermaid
flowchart LR
  s1["① Start rotation<br/>Publish old and new root CAs"] --> s2["② Wait until it reaches<br/>every device"]
  s2 --> s3["③ Start issuing<br/>with the new CA"]
  s3 --> s4["④ Remove the old root CA"]
  s2 -. "Abort rotation" .-> s0(["Original state"])
```

As the diagram shows, the key is to insert a period in which the old and new CAs are trusted at the same time. Here is what happens at each stage.

1. When you start the rotation, a successor root CA and issuing CA are created, and the bundle carries both the old and new ones (`spiffe_sequence` increases).
2. Wait until it reaches every device. Wait until "Bundle held" in "Client progress" is up to date for every client. Clients optionally present their identity certificate when fetching the bundle, so the certificate issuing service knows each client's sequence.
3. Start issuing with the new CA. From then on, identity certificates chain to the new anchor. The management server's identity certificate is re-created, and clients are asked to renew. "Certificate on new anchor" and "Management server certificate on issuing anchor" all turn to "yes."
4. Remove the old root CA. Any identity certificate still chaining to the old anchor is rejected. As a response to a compromise, you can also choose "Force (revoke remaining)."

Attempts to skip a stage are rejected with 409. Before ③, you can cancel with "Abort rotation."

Throughout the procedure, the apps and the Workload Management API traffic keep running. For details, see [Managing identity and trust](managing-identity.en.md).

## 8. Retries

When the management server is busy or under maintenance, devices blindly repeating their requests only make things worse for it.
This chapter shows the mechanism by which the management server tells devices "when they may retry" ([Retry Semantics](https://docs.margo.org/specification/margo-management-interface/api-requirements-and-security/#retry-semantics)).

Turn on a switch in "Management server settings," and show the responses to requests from devices or the API playground.

When you turn on "Maintenance mode — 503," the management server returns 503 + `Retry-After` + `retryable: true` + `backoffStrategy: exponential`.
The client does not retry until `Retry-After` has passed.
When you turn on "Rate limiting — 429" (for example, 2 requests per minute), the management server returns 429 + `Retry-After`.

## 9. Observability

This chapter shows the mechanism for viewing devices and apps centrally ([Collecting Workload Observability Data](https://docs.margo.org/specification/observability/collecting-workload-observability-data/)).

By default, no data is sent out.
When you turn on "Export" for a device in "Observability," its data reaches the central collector → Prometheus and appears in the graphs.
The highlight is that the user decides, device by device, whether data leaves the device.

On each device, an OTEL collector runs and collects OTLP input, hostmetrics, and podman stats.
The destination is configured automatically for the app containers.
As the device owner, the device injects `HTTP_OTEL_EXPORTER_OTLP_ENDPOINT` / `GRPC_OTEL_EXPORTER_OTLP_ENDPOINT` / `OTEL_EXPORTER_OTLP_PROTOCOL` (containers.conf.d) ([Connecting to the OpenTelemetry Collector](https://docs.margo.org/specification/observability/collecting-workload-observability-data/#connecting-to-the-opentelemetry-collector)).
The graphs show host CPU and memory, container statistics, the app's own OTLP metrics (`demo_app_*`), and the Margo client's metrics.

On edge-02 (MicroShift), you can also show Kubernetes-specific measurements.
edge-02 has an in-cluster collector (`margo-otel-k8s`, namespace `margo-observability`). In standalone mode the client installs it with `helm`; in flightctl mode it is installed as a flightctl Helm app.
This collector uses `k8s_cluster` (cluster), `k8s_events` (events), `kubeletstats` (nodes, Pods, containers), and `k8sattributes` (metadata) with the default settings ([Kubernetes Platform Observability Requirements](https://github.com/margo/deployment-specification-helm/blob/pre-draft/specification/observability/collecting-workload-observability-data.md#kubernetes-platform-observability-requirements)).
A MutatingAdmissionPolicy injects the OTLP variables into Pods, so their destination is the in-cluster collector (`http://otlp.margo-observability.svc:4318`).

When you turn on export for edge-02, `k8s_*` and `container_*` metrics reach Prometheus.
The `demo_app_*` metrics of Line Monitor's Helm Pods also arrive, labeled with `k8s_namespace_name`, `k8s_pod_name`, `k8s_deployment_name`, and so on.

For details, see [Monitoring](observability.en.md).

## 10. Specification conformance testing

This chapter shows how to check automatically that the management server follows the specification.

Click "Spec conformance" → "Run conformance checks."
The Gateway uses a dedicated test client (with its own identity certificate) to send requests over real mutual TLS to its own Workload Management API and certificate issuing service.
The checks span areas such as the following:

- TLS and authorization: TLS 1.3 only, rejection of identity certificates outside the namespace and of invalid chains, 403, retire
- Profile: 201/200/400/422/404, ignoring extensions
- State Manifest: version, bundle null, JCS, ETag, 304, 406, digests and caching headers for YAML and bundles, the 404 problem type, the removal signal
- Status: 201/200/422/400
- Retries: 503/429
- Certificate issuing service: discovery, bundle, issuance and renewal through certificate signing requests, rejection of invalid certificate signing requests

The screen shows the results of the 45 items along with the requests and responses. For details, see [Specification conformance testing](conformance-testing.en.md).

## 11. User story (a day in the life of the plant operator)

This chapter is a script for walking through the margo.org user story ([margo.org/about](https://margo.org/about/#interoperability)) end to end from the plant operator's point of view (standalone mode).
It takes about 10 minutes, not counting VM startup.
For how each scene relates to the specification, see [Experiencing the user stories](user-stories.en.md).

The following diagram shows the flow of the end-to-end scenario.

```mermaid
flowchart TD
  a["① Apps from two companies<br/>Application catalog"] --> b["② PoC on a test line<br/>Claim edge-03 zero-touch"]
  b --> c["Distribute to test-line with a policy<br/>Check in the terminal"]
  c --> d["③ Roll out to all factories<br/>Simulator: 10 in Osaka, 6 in Nagoya"]
  d --> e["Policy for site=Osaka<br/>(waves of 4)"]
  e --> f["④ Staged update<br/>2.1.0 → 2.2.0"]
  f --> g["⑤ Single pane of glass<br/>Health per site"]
  g --> h["Per-site update timing<br/>Update window per site"]
  h --> i["Reusable patterns<br/>Export and import"]
  i --> j["Clean up<br/>Reset demo"]
  j -. "Once more" .-> a
```

Keep the arc of the story in mind as you go: try small, scale out, and operate everything together. The operations and highlights for each step are as follows.

1. Apps from two companies: In the "Application catalog," open Line Monitor (Kaizen Analytics) and Vision Inspector (OptiSense Vision) (both are fictional companies). Explain that the vendor name is displayed from `metadata.catalog.organization` in the Application Description.
2. PoC on a test line: Start edge-03 with `deploy/70-ztp-device.sh` (no reservation). When `NS-EC300-...` appears in "Unclaimed devices," click "Claim" with the name `edge-03`, `site=Tokyo`, and `line=test-line`. Within a few tens of seconds, edge-03 appears in the device list with the "zero-touch" tag. In the `mis` channel of the interface monitor, the `403` (`device-not-claimed`) before the claim and the `ZTP` event after it appear side by side.
3. Next, on the "Fleet" page, click "New policy," choose the line `test-line`, the app Hello World 1.1.0 (or Line Monitor), and 1 device per wave, and click "Save and roll out." A deployment is created on edge-03, and running `curl` in the "Terminal" shows the app responding.
4. Roll out to all factories: In "Lightweight simulator (scale)," click "Claim and power on" for 10 devices with `site=Osaka` and `line=line-2`, and 6 devices with `site=Nagoya` and `line=line-1`. The simulated devices register themselves, and "Health per site" shows 10 devices in Osaka and 6 in Nagoya.
5. Then, on the "Fleet" page, create a policy for Line Monitor 2.1.0 (Compose, 4 devices per wave) that targets `site=Osaka`. Show, through the policy's progress and "Per device," how the devices start running four at a time.
6. Staged update: Raise the policy to 2.2.0 with "Edit / upgrade." The devices are replaced four at a time. Explain that the rollout pauses automatically on failure, and that you can stop it by hand with "Pause" and "Resume."
7. Single pane of glass: Show "Health per site (single pane of glass)." The number of online devices, the number of deployments per state, and the running versions are gathered in one place.
8. Per-site update timing: In "Update window per site," select the Tokyo site and set a time window. The real device (edge-03) stops fetching its State Manifest outside that window (check it in the interface monitor). Simulated devices do not read this setting.
9. Reusable patterns: Click the policy's "Export pattern," paste the exported content into "Import a deployment pattern," and click "Import." Show that the policy is created in the paused state.
10. Clean up: Click "Reset demo" in the top-right corner. This deletes the policies and deployments, removes the simulated devices, and returns edge-03 to "waiting" (unclaimed). You can start again from step 1.
