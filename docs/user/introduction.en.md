[日本語](introduction.md) | **English**

# Introduction

This chapter is the starting point for anyone meeting Margo for the first time.
It explains, step by step, why Margo came about, who is responsible for what, and how an app travels to a device.
By the end, you will understand the terms used in the other documents and know what to look for in this demo (Margo Playground).

## The problem Margo sets out to solve

Every year, more and more computers find their way onto the factory floor.
Think of sensor aggregators watching a production line, small servers attached to inspection cameras, and industrial PCs placed next to the equipment.
The applications that run on them come from many different companies, too.

The trouble is that each company manages them in its own way.
One company's analytics app can only be distributed with that company's management tool, and another company's inspection app needs yet another tool.
Devices, too, can often talk only to the management software their manufacturer chose.
As a result, every new app or device brings another management tool to the factory, and the effort and cost of operations keep growing.

This situation also creates "vendor lock-in": once you choose a product, it is hard to move away from it.
Even when a new company offers a promising app, the plant hesitates to try it if that means replacing the entire management system.
The Margo specification takes this very problem as its starting point.

> Factories receive large numbers of computing devices and apps from many suppliers, and managing their lifecycle is becoming a challenge. Margo aims to reduce the complexity of maintaining and operating such infrastructure at scale in environments where multiple vendors coexist.
>
> — [What is Margo?](https://docs.margo.org/) (summarized from Addressing Industrial Edge Pain Points)

## What Margo is

Margo is an open specification for managing applications that run in edge environments such as factories in one common way, regardless of manufacturer or tool.
It is developed under the Linux Foundation by companies and individuals involved in industrial automation.
Its goal is "edge interoperability": a state in which you can combine any company's apps, any company's devices, and any company's management software.

To get there, Margo defines the shape of the exchanges between management software and devices.
These are agreements such as how to package and deliver an app, how to tell a device what you want it to do, how the device reports its results, and how each side checks that the other is genuine.
When these agreements are shared, each company can refine its own products and still connect with other companies' products.
It is the same idea as a standard power outlet: because the plug shape is fixed, any manufacturer's appliance fits the wall socket in any home.

The original specification is fetched into `references/specification`. You can read the official documentation at [docs.margo.org](https://docs.margo.org/).
This demo follows Preview Release 4 (2026-12-15, commit `21f6129`).
In Preview Release 4 the rules specific to Compose and Helm were split out of the core into deployment technology specifications.
They are listed in the [Deployment Technology Specifications Registry](https://docs.margo.org/deployment-technology-specifications/registry), and their sources are fetched into `references/deployment-specification-compose` and `references/deployment-specification-helm`.
This demo follows these specifications:

- [Workload Management API](https://docs.margo.org/specification/margo-management-interface/workload-management-api-1.0.0-rc.4) 1.0.0-rc.4
- [Trust Bundle API](https://docs.margo.org/specification/identity/trust-bundle-api-1.0.0-rc.4) 1.0.0-rc.4
- [Margo identity and authorization framework (Margo Identity and Authorization Framework)](https://docs.margo.org/specification/identity/identity-framework/)
- [Management server identity profile](https://docs.margo.org/specification/identity/wfm-identity-profile/)
- [Application Description](https://docs.margo.org/specification/applications/application-description/) (`margo.yaml`)
- The Application Package of the [Application Registry](https://docs.margo.org/specification/applications/application-registry/#application-package-manifest)
- [Workload Target Requirements](https://docs.margo.org/specification/workload-targets/workload-target-requirements/) (what is required of the place where an app runs)
- [Compose deployment technology specification](https://github.com/margo/deployment-specification-compose/blob/pre-draft/README.md) 1.0.0-rc.4 (`margo.org/deployment/compose`: Profile characteristics, the [Compose Archive structure](https://github.com/margo/deployment-specification-compose/blob/pre-draft/specification/applications/application-registry.md#compose-archive-structure), collecting observability data)
- [Helm deployment technology specification](https://github.com/margo/deployment-specification-helm/blob/pre-draft/README.md) 1.0.0-rc.4 (`margo.org/deployment/helm`: Profile characteristics, Helm functions that cannot be used, collecting observability data)

### The roles involved

The shortest path to understanding Margo is to learn who is responsible for what.
Here are the roles that appear in the specification, together with what plays each role in this demo.

The first character is the app developer (App Developer), who builds and publishes apps.
The app developer creates an application package (Application Package) that bundles the app's description with its components.
In this demo, `deploy/40-publish-samples.sh` publishes the samples in `packages/`.

Published packages are placed in an application registry ([Application Registry](https://docs.margo.org/specification/applications/application-registry/)).
The registry works the same way as the OCI registries you already know from storing container images.
In this demo, `registry:2` runs at `192.168.150.1:5050`.

The management side that distributes apps to devices is the management server (Workload Fleet Manager).
The management server reads packages from the registry and, following the user's instructions, decides "which apps go on which devices."
In this demo, Margo Gateway (`src/internal/gateway`) and the UI play this role.

The software inside a device that talks to the management server is the management client (Workload Fleet Manager Client).
The management client receives instructions from the management server, installs and removes apps, and reports the results.
In standalone mode, the Margo management client (`src/internal/client`) runs on the device.
In flightctl mode, the Gateway's flightctl adapter plays this role instead, using information from the flightctl agent.

The place where an app actually runs is the workload target (Workload target), in other words, the device.
In this demo, that means edge-01, edge-02, gw-01, and the child devices behind it.
If you need them, you can also use edge-03, added with zero-touch onboarding, and the simulated devices of the device simulator.

The person who prepares and manages devices is the device owner (Device owner). In this demo, the setup scripts and install scripts fill this role.
The one who builds devices is the device manufacturer (Device manufacturer). This role appears in the [margo.org user story](https://margo.org/about/#interoperability).
In this demo, it appears as the party that issues the factory certificates (Initial Device Identifier) used for zero-touch onboarding (`margo-gateway factory`, `deploy/70-ztp-device.sh`, and the device simulator).

Drawn as a diagram, the relationships between the roles look like this.

```mermaid
flowchart LR
  Dev["App developer<br/>(App Developer)"] -->|"Publish package"| Reg["Application registry<br/>(Application Registry)"]
  Reg -->|"Read package"| MGR["Management server<br/>(the side that distributes apps)"]
  MGR <-->|"Deployment instructions and status reports"| Cl["Management client<br/>(inside the device)"]
  Cl -->|"Fetch components"| Reg
  Owner["Device owner<br/>(Device owner)"] -.->|"Prepare the device"| Cl
```

Notice that the app developer and the management server never talk to each other directly.
They are connected only through the registry, and the management server and the device are connected only through a defined API.
Because shared agreements sit in between, each part can be built by a different company.

### The basic flow

Now let's follow the flow from the moment an app is published until it runs on a device and its status is reported.
The following diagram lays out the exchanges in standalone mode in time order.

```mermaid
sequenceDiagram
  autonumber
  participant Dev as App developer<br/>(App Developer)
  participant Reg as Application Registry
  participant MGR as Management server<br/>(Margo Gateway)
  participant Cl as Management client<br/>(device)
  Dev->>Reg: Publish the Application Package
  MGR->>Reg: Read the package and add it to the catalog
  Cl->>MGR: Report its capabilities as a Profile
  Note over MGR: When the user picks an app, devices, and parameters,<br/>create an ApplicationDeployment
  Cl->>MGR: Periodically check the State Manifest (list of ApplicationDeployments)
  MGR-->>Cl: If anything changed, the new list and ApplicationDeployments
  Cl->>Reg: Fetch components (Compose Archive, Helm chart, images)
  Note over Cl: Install or remove apps
  Cl->>MGR: Report the result as a Deployment Status
```

Here is what happens at each numbered step in the diagram.

1. The app developer publishes the application package to the registry. At the heart of the package is a description document called the Application Description (`margo.yaml`) ([Uploading an Application Package](https://docs.margo.org/specification/applications/application-registry/#uploading-an-application-package)).
2. The management server reads the package from the registry and adds it to the catalog ([Retrieving an Application Package](https://docs.margo.org/specification/applications/application-registry/#retrieving-an-application-package)).
3. The management client reports the device's capabilities (Profile) to the management server: its CPU, memory, supported technologies, and so on ([Profiles](https://docs.margo.org/specification/margo-management-interface/profiles/)). The specification calls the place where an app runs a Workload Target. This manual and the UI call it a "device" for plainness.
4. When the user picks an app from the catalog and decides on the devices and parameters, the management server creates an [ApplicationDeployment](https://docs.margo.org/specification/margo-management-interface/desired-state/#applicationdeployment-yaml-definition), the deployment instruction for one app. It is a document that describes "how to install one app on which device."
5. For each management client, the management server prepares the list of ApplicationDeployments that should be on that device and on any child devices behind it (the [State Manifest](https://docs.margo.org/specification/margo-management-interface/desired-state/#endpoints-state-manifest)). The management client checks this list periodically.
6. When the list has changed, the management client receives the new ApplicationDeployments ([Deployment Workflow](https://docs.margo.org/specification/margo-management-interface/desired-state/#deployment-workflow)).
7. The management client fetches the components from the registry.
8. Using the fetched components, it installs or removes apps ([Workload Target Requirements](https://docs.margo.org/specification/workload-targets/workload-target-requirements/)).
9. Finally, it reports the result to the management server as a deployment status ([Deployment Status](https://docs.margo.org/specification/margo-management-interface/deployment-status/)).

Two ideas that are characteristic of Margo show up in this flow.

First, the management server does not send the device a command saying "do this." Instead, it leaves a desired state (Desired State) that says "this is how things should be."
The device fetches the list on its own and brings its current state closer to the desired state. This process is called reconciliation (reconcile).
Factory devices may have unstable networks, or may be allowed to communicate only at certain times.
Even so, whenever a device connects and looks at the list, it always knows what it should do.

Second, removal is also expressed by "taking it off the list."
There is no special delete command; an ApplicationDeployment disappearing from the list is the signal to remove that app.
As long as the device looks only at the desired state, it never has to guess.

In flightctl mode, the Gateway's flightctl adapter takes over the management client's role in steps 3 and 5 to 9.
The flightctl agent installs and removes the apps ([The two modes](#the-two-modes)).

### How each side verifies the other

A system for distributing apps needs one more essential piece: a way to check that the other side of a connection is genuine.
You do not want a fake management server installing malicious apps on your devices, or a fake device stealing information from your management server.
Margo defines this part as the [Margo identity and authorization framework](https://docs.margo.org/specification/identity/identity-framework/).

The idea resembles employee ID badges and a reception desk.
The management server and the management client each hold an identity certificate (SPIFFE Verifiable Identity Document). An identity certificate is an X.509 certificate that carries a name of the form `spiffe://...` (a SPIFFE ID) ([identity certificate specification](https://docs.margo.org/specification/identity/svids/)).
On every connection, both sides show their certificates and check that the other's certificate comes from a trusted issuer. This is mutual TLS ([Identity and Authentication](https://docs.margo.org/specification/margo-management-interface/api-requirements-and-security/#identity-and-authentication)).

The list of trusted issuers is the trust bundle (a bundle of trusted CA certificates) ([Trust Bundle and Discovery](https://docs.margo.org/specification/identity/trust-bundle-and-discovery/)).
The role that issues certificates and distributes the trust bundle is the certificate issuing service (Margo Identity Service). In this demo, the Gateway doubles as the certificate issuing service.

The procedure by which a device first receives its certificate is onboarding (registering with the management server).
In this demo's standalone mode, the device generates a key internally, sends a certificate signing request (Certificate Signing Request) to the certificate issuing service, and receives its identity certificate.
The key never leaves the device.

This demo also offers "zero-touch onboarding" (Zero Touch Provisioning), its own way of filling in parts the specification has not yet defined.
Using a factory certificate installed by the manufacturer, a device is registered just by being powered on.

The strength of this approach is that every company's products verify each other by the same rules.
The specification is designed so that even moving a management client to another product's management server needs no vendor-specific procedure ([management server identity profile](https://docs.margo.org/specification/identity/wfm-identity-profile/)).
Not being tied to a particular vendor's certificate system is another important commitment against lock-in.

## What you can do with this demo

In Margo Playground, you can actually run the flow described so far and see it for yourself.
Here is what you can try, in the order you would work through it. Unless noted otherwise, you can try everything in either mode.

You start with the catalog.
You can import apps from the application registry and inspect their contents in the catalog.

Next come devices. In standalone mode, you can register a device and have it obtain an identity certificate with a key generated on the device.
Zero-touch onboarding (a demo extension), which registers a device just by powering it on using the factory certificate installed at the factory, is also available in standalone mode.
Also in standalone mode, the device simulator adds hundreds of simulated devices so you can try a large fleet.

For deployment, you can check placement constraints (which devices can run the app), with reasons, before you deploy.
You can run apps with both Compose (podman) and Helm (MicroShift), and you can also try reconfiguration, version upgrades, removal, and errors.
In standalone mode, you can also check distribution through a gateway with child devices (a see-thru gateway), as well as polling periods and downtime (Extended downtime).

You can manage fleets (groups of devices), too.
A policy distributes an app in one go to many devices selected by labels (site `site`, line `line`). New versions can be rolled out a set number of devices at a time.
In standalone mode, you can also view the health of every site in one place and set, per site, the time window in which devices accept updates.

For certificates, you can try certificate renewal and rotating the root CA (four stages).
For monitoring, you can view the metrics of devices that are allowed to export data in a central Prometheus.

Finally, there is a set of verification tools.
The API playground sends real requests over mutual TLS to the Workload Management API so you can see what the responses mean.
Specification conformance testing automatically checks 45 requirements of the specification.
The terminal lets you log in to a device from your browser and see whether the app is really running.

And in standalone mode, you can experience each scene of the margo.org user story in order ([Experiencing the user stories](using/user-stories.en.md)).

### The characters in the user stories

To keep the specification on course, Margo sets out user stories for each character (persona).
The stories are on the [margo.org About page](https://margo.org/about/#interoperability), not in the specification repository.

At the center is the story of a plant operator who runs a factory.
That story consists of the following six scenes.

```mermaid
flowchart LR
  S1["① Find apps<br/>from two companies"] --> S2["② Prove the benefit<br/>on a test line"]
  S2 --> S3["③ Roll out to factories<br/>around the world"]
  S3 --> S4["④ Reduce the tools for<br/>distribution, updates, and maintenance"]
  S4 --> S5["⑤ See the whole fleet<br/>in one place"]
  S5 --> S6["⑥ Automate<br/>routine tasks"]
```

The flow is: try small, confirm the benefit, then scale out, and keep things running with little effort after scaling.
It is a storyline that answers head-on the problem described at the start, "the tools keep multiplying."

In this demo, you experience each scene as follows.
In ①, you compare Line Monitor (Kaizen Analytics) and Vision Inspector (OptiSense Vision) in the "Application catalog."
In ②, you prepare a device with `line=test-line` and distribute an app with a policy on the "Fleet" page.
In ③, you add devices per site with the device simulator and distribute with a policy that targets a site (`site`).
In ④, you distribute to Compose and Helm from a single management server and update in stages.
In ⑤, you use "Health per site" on the "Fleet" page, monitoring, and the interface monitor.
In ⑥, you check automatic application of policies to new devices, automatic claiming per manufacturer, and automatic pausing on failure.
The detailed mapping for each scene is in [Experiencing the user stories](using/user-stories.en.md#the-plant-operators-six-scenes).

The other characters have their own wishes, too.
The app developer wants "build once, run on any Margo-compliant device." In this demo, you experience this by publishing the Line Monitor Application Package, which supports both Compose and Helm.
The device manufacturer wants "build once, use with any fleet management software." You experience this through zero-touch onboarding with factory certificates and a shared image.
The fleet management software vendor wants "manage any app and any device." flightctl mode and specification conformance testing are the answer.
The system integrator wants reusable deployment patterns, and the machine builder wants to deliver apps together with the machine.
You experience the former by exporting and importing deployment patterns, and the latter through zero-touch onboarding and policies conditioned on labels.

Whether each experience is the specification itself, a management server feature, or a demo extension is summarized in [Experiencing the user stories](using/user-stories.en.md).

## The two modes

The demo has two setups with different purposes.
In both modes, the UI is the same, and the meaning of ApplicationDeployments and status reports does not change. What differs is what runs below the management server.

standalone mode (the default) is the reference setup that fully reproduces the Margo specification.
The management server and the Margo management client on each device talk directly over the Workload Management API. The traffic is protected by mutual TLS.
Use this mode when you want to see every part of the specification for yourself.

flightctl mode is a setup that makes existing software (flightctl) conform to the Margo specification.
Margo Gateway sits on top, and below it the server and agents are flightctl only. There is no Margo management client on the devices.
The Gateway's flightctl adapter converts Margo ApplicationDeployments into flightctl configuration, and builds the Profile and status reports from flightctl's device status.
This mode is one example of how a company that already has fleet management software can support Margo.
It shows that you can conform to the specification by putting a Margo front end on top, without rebuilding your management software.

The differences between the two modes extend to the details. The following table lets you look them up item by item.

| | standalone mode (default) | flightctl mode |
|---|---|---|
| Positioning | A complete reproduction of the Margo specification | Makes existing software conform to the Margo specification |
| Below the management server | Nothing (Margo only) | flightctl (source unmodified) |
| Software on the device | Margo management client and OTEL collector | flightctl agent only (the agent installs the collector and the apps) |
| Between management server and device | Workload Management API (mutual TLS, using identity certificates) | flightctl API and agent |
| What installs apps on the device | The Margo management client itself (`podman-compose` for Compose, `helm` for Helm) | flightctl agent (the Gateway converts ApplicationDeployments into flightctl configuration) |
| Profile and status reports | The client reports them over the Workload Management API | The Gateway's flightctl adapter builds them from flightctl's device status |
| Preparing devices | Install script (starts as a systemd service via Quadlet) | Approve the flightctl agent's enrollment request |
| Delivering settings that Margo documents cannot carry | Vendor extension `/api/v1/x-margo-demo-extensions/client-config` ([Specification Extensions](https://docs.margo.org/specification/extensibility/specification-extensions/)) | None (polling intervals and downtime cannot be set) |
| Child devices behind a see-thru gateway | Available | Not available |
| Terminal | The Gateway relays the device owner's SSH | Relays flightctl's remote console |
| Zero-touch onboarding, device simulator | Available | Not available (flightctl's enrollment requests and auto-approval are used instead) |
| Fleet policies | Available | Designed to work (per-site update windows are not available) |
| Best suited for | Checking every part of the Margo specification | Seeing how to align existing fleet management software with Margo |

For setup steps, see [Setting up standalone mode](installing/installing-standalone.en.md) and [Setting up flightctl mode](installing/installing-flightctl-mode.en.md).

## Overall structure

Finally, the following diagrams show which components run where in each mode.

### standalone mode

The following diagram shows the components in standalone mode and the direction of their traffic.

```mermaid
flowchart LR
  UI["Application catalog UI<br/>:8800"] -->|"REST /wfm/v1"| GW["Margo Gateway"]
  GW -->|"OCI pull"| REG["Application Registry<br/>:5050"]
  subgraph edge["Edge devices (libvirt VMs)"]
    E1["edge-01<br/>Fedora 44 / Compose"]
    E2["edge-02<br/>CentOS Stream 9 + MicroShift<br/>Compose / Helm"]
    G1["gw-01<br/>see-thru gateway<br/>sensor-a / sensor-b"]
  end
  edge -->|"Workload Management API<br/>(mutual TLS)<br/>192.168.150.2:443"| GW
  edge -->|"Certificate issuing service<br/>(discovery, bundle, enroll)<br/>:9443"| GW
  edge -->|"pull"| REG
  edge -.->|"OTLP (only when allowed)"| OBS["Central collector :4318<br/>Prometheus :9095"]
```

Look at the arrows leaving the edge devices.
For the Workload Management API, the certificate issuing service, and the registry alike, the device always starts the connection. The management server simply prepares the desired state and waits; devices come to fetch it whenever it suits them.

### flightctl mode

In flightctl mode, the devices do not use the Workload Management API or the certificate issuing service (the API playground and specification conformance testing still use them).
The following diagram shows the setup with flightctl below the Gateway.

```mermaid
flowchart LR
  UI["Application catalog UI<br/>:8800"] -->|"REST /wfm/v1"| GW["Margo Gateway<br/>(flightctl adapter)"]
  GW -->|"Device configuration<br/>API :3443"| FS["flightctl server"]
  FS -->|"Device and app status"| GW
  subgraph edge["Edge devices (libvirt VMs)"]
    AG["flightctl agent"] --> WL["Apps (Compose / Helm)"]
    AG --> OC["OTEL collector"]
  end
  AG <-->|":7443"| FS
  WL -->|"pull"| REG["Application Registry<br/>:5050"]
```

From the UI's point of view, the entry point is the same Gateway as in standalone mode.
Behind it, Margo ApplicationDeployments are translated into flightctl's language and delivered to the devices.

## Glossary

This section is a list to consult when a term puzzles you while reading the other documents.
Each term is given in plain English, with the specification's official English name in parentheses. The UI uses plain wording, so the table also shows how each term appears in the UI.
The meanings of abbreviations that appear in the specification and the code are collected in ["Terms and abbreviations" in the README](../../README.en.md#terms-and-abbreviations).

| Term | In the UI | Meaning | Specification |
|---|---|---|---|
| Application Description (`margo.yaml`) | Application Description | A document that describes the app's name, components, placement constraints, and parameters | [Application Description](https://docs.margo.org/specification/applications/application-description/) |
| Deployment profile (Deployment Profile) | Deployment profile | The deployment technology key (Compose or Helm), plus the list of components | [DeploymentProfile attributes](https://docs.margo.org/specification/applications/application-description/#deploymentprofile-attributes) |
| Placement constraints (Placement Constraints) | Placement constraints | Conditions on the values in the Profile | [PlacementConstraints attributes](https://docs.margo.org/specification/applications/application-description/#placementconstraints-attributes) |
| ApplicationDeployment (deployment instruction) | ApplicationDeployment | The desired state of one deployment | [ApplicationDeployment YAML definition](https://docs.margo.org/specification/margo-management-interface/desired-state/#applicationdeployment-yaml-definition) |
| State Manifest (the list of a management client's ApplicationDeployments) | State Manifest | The per-client list of ApplicationDeployments and its version number (`manifestVersion`) | [State Manifest endpoints](https://docs.margo.org/specification/margo-management-interface/desired-state/#endpoints-state-manifest) |
| Deployment status (Deployment Status) | Status report | The state of each ApplicationDeployment as reported by the device | [Deployment Status](https://docs.margo.org/specification/margo-management-interface/deployment-status/) |
| Workload Target | Device, child device, target | The place where an app runs. Its ID is the `workloadTargetId`; child devices are written like `gw-01/sensor-a` | [Workload Target Requirements](https://docs.margo.org/specification/workload-targets/workload-target-requirements/), [see-thru gateway](https://docs.margo.org/specification/margo-management-interface/profiles/#see-thru-gateways) |
| Deployment technology specification | — | A specification separate from the core that holds the rules of one way to install apps, such as Compose or Helm | [Deployment Technology Specifications Registry](https://docs.margo.org/deployment-technology-specifications/registry) |
| Management server (Workload Fleet Manager) | Management server | The management side that distributes apps to devices and collects their status. In this demo, Margo Gateway | [Margo identity and authorization framework](https://docs.margo.org/specification/identity/identity-framework/) |
| Management client (Workload Fleet Manager Client) | Margo management client | Software inside the device that talks to the management server, installs apps, and reports the results | [Workload Target Requirements](https://docs.margo.org/specification/workload-targets/workload-target-requirements/) |
| Workload Management API | — | The API through which the management server and devices exchange ApplicationDeployments and status reports | [Workload Management API](https://docs.margo.org/specification/margo-management-interface/workload-management-api-1.0.0-rc.4) |
| Certificate issuing service (Margo Identity Service) | — | The role that issues certificates and distributes the trust bundle | [Trust bundle and discovery](https://docs.margo.org/specification/identity/trust-bundle-and-discovery/) |
| Identity certificate (SPIFFE Verifiable Identity Document) | Identity certificate | An X.509 certificate that carries a SPIFFE ID | [Identity certificate specification](https://docs.margo.org/specification/identity/svids/) |
| Certificate signing request (Certificate Signing Request) | Certificate signing request | A request asking for a certificate for a key the device generated itself | [Credential acquisition](https://docs.margo.org/specification/identity/credential-provisioning/#acquisition-modes) |
| Mutual TLS (mutual TLS) | mutual TLS | TLS communication in which both sides show certificates and verify each other | [Identity and authentication](https://docs.margo.org/specification/margo-management-interface/api-requirements-and-security/#identity-and-authentication) |
| Trust bundle / trust anchor (Trust Bundle / Trust Anchor) | Trusted root CAs / Anchor | The CAs used to verify certificates | [Trust bundle and discovery](https://docs.margo.org/specification/identity/trust-bundle-and-discovery/) |
| Factory certificate (Initial Device Identifier) | Factory certificate | The certificate the manufacturer installs on a device at the factory. Used by this demo's zero-touch onboarding (a demo extension) | [Identity layers](https://docs.margo.org/specification/identity/credential-provisioning/#identity-layers-informative) |

## What to read next

If you want to run the demo, start with [Preparing for installation](installing/preparing-installation.en.md).
If you already have an environment, the [UI overview](using/ui-overview.en.md) shows you how to find your way around the screens.
If you want to check the implementation against each requirement of the specification, [Margo specification requirements and implementation](references/spec-compliance.en.md) will help.
