[日本語](user-stories.md) | **English**

# Experiencing the user stories

As a guidepost for building the specification, Margo sets out user stories for each of its characters.
This document shows which screens of this demo let you experience each scene of those stories.
It also indicates whether each experience is the Margo specification itself, a management server feature, or an extension unique to this demo.
By the end, you will see where the specification's scope ends and where each product is free to innovate.

## Source

The user stories are the "Edge interoperability user stories" on the margo.org About page ([margo.org/about](https://margo.org/about/#interoperability)).
For each character (persona), they describe the pain points at the edge and the situation they hope for.
The stories themselves are not in the Margo specification repository (`references/specification`); the specification's `system-design/index.md` links to that page.

You can also jump to the screen for each scene from the "Margo spec tour" (`#/tour`) in the UI.
Open the first two sections, "User story: the plant operator" and "User story: the other personas."

## How to read the categories

In this document, each experience is labeled with one of three categories.
The category tells you whether you can expect the same feature from other Margo-compliant products.

- Specification: Interfaces and documents defined by the Margo specification. This demo implements them exactly as specified. These are the parts that should behave the same way in every Margo-compliant product.
- Management server feature: Parts that the specification leaves to the management server. This demo's management server implements them on top of the specification's interfaces. Each product may build them differently.
- Demo extension: Parts the specification does not yet define, which this demo fills in on its own. They either carry `x-margo-demo` in their names or are kept separate as APIs outside the specification.

## Preparation

Set up the demo in standalone mode, the reference setup that fully reproduces the Margo specification ([Setting up standalone mode](../installing/installing-standalone.en.md)).
Scenes ③ and ⑤ are easier to appreciate if you add more devices with the device simulator.

## Mapping scenes to screens

The plant operator's story consists of six scenes.
It also lists the wish to "decide in fine detail, per site or per system, when apps and devices receive updates."
The following diagram connects each scene to the screens it mainly uses.

```mermaid
flowchart LR
  s1["① Find apps from two companies"] --> c["Application catalog"]
  s2["② Prove the benefit on a test line"] --> z["Zero-touch onboarding"]
  s2 --> f["Fleet"]
  s2 --> t["Terminal"]
  s3["③ Roll out to factories around the world"] --> z
  s3 --> f
  s4["④ Reduce the tools for distribution, updates, and maintenance"] --> f
  s4 --> d["Deployments"]
  s5["⑤ See the whole fleet in one place"] --> f
  s5 --> o["Observability"]
  s5 --> m["Interface monitor"]
  s6["⑥ Automate routine tasks"] --> f
  s6 --> z
  s7["Decide when updates are received"] --> f
  s7 --> dv["Devices"]
```

You can see that almost every scene leads to "Fleet."
Fleet features are management server features, but everything running underneath them is the ApplicationDeployments and status reports defined by the specification.

The following table lets you look up the screens and categories for each scene.

| Scene | Main screens | Main categories |
|---|---|---|
| ① Discover two apps from two vendors | Application catalog | Specification |
| ② Prove the benefit with a PoC (trial deployment) on a test line | Zero-touch onboarding, Fleet, Terminal | Management server feature, demo extension |
| ③ Roll out 500 instances to factories around the world | Zero-touch onboarding (simulator), Fleet | Demo extension, management server feature |
| ④ Limit the number of tools used to distribute, update, and maintain the fleet | Fleet, Deployments | Specification, management server feature |
| ⑤ See the health of the whole fleet in one place (single pane of glass) | Fleet, Observability, Interface monitor | Management server feature, specification |
| ⑥ Automate routine tasks for apps and devices | Fleet, Zero-touch onboarding | Management server feature, demo extension |
| Decide per site when updates are received | Fleet, Devices | Specification, management server feature, demo extension |

## The plant operator's six scenes

From here on, each scene is explained with its operations and categories.
Imagine you are the plant operator, and work through them from top to bottom.

### ① Discover two apps from two vendors

In the first scene, you compare two apps made by different companies.
In the "Application catalog," open Line Monitor and Vision Inspector and compare their descriptions, placement constraints, settings, and release notes.
These are displayed according to the Application Description and registry specifications (category: specification. [Application Description](https://docs.margo.org/specification/applications/application-description/), [Application Registry](https://docs.margo.org/specification/applications/application-registry/)).

Line Monitor is provided by Kaizen Analytics, and Vision Inspector by OptiSense Vision. Both companies are fictional.
The provider name is taken from `metadata.catalog.organization` in `margo.yaml` (category: specification. [Organization Attributes](https://docs.margo.org/specification/applications/application-description/#organization-attributes)).

The point of this scene is that apps from two companies sit side by side in the same registry in the same format (Application Package) and can be handled by the same management server (category: specification).
You do not need a separate management tool for each company.

For details, see [Managing the application catalog](managing-catalog.en.md).

### ② Prove the benefit on a test line

Next, before scaling out to production, you run a small trial on a test line.

First, prepare a device for the test line.
On real hardware, add `edge-03` zero-touch with `deploy/70-ztp-device.sh --claim --site Tokyo --line test-line`.
Alternatively, you can add the label `line=test-line` in the details of an existing device.
Zero-touch onboarding is a demo extension; labels are a management server feature.

Then, on the "Fleet" page, click "New policy," choose `test-line` for "Line," and distribute the app (category: management server feature).
The policy is a convenient entry point provided by the management server, but the ApplicationDeployments it creates are ordinary ApplicationDeployments.
The device receives them in its State Manifest and reports through Deployment Status (category: specification. [Deployment Workflow](https://docs.margo.org/specification/margo-management-interface/desired-state/#deployment-workflow)).

Finally, open the device in the "Terminal" and confirm that the app responds.
The Margo specification has no remote shell API, so this is a management server feature.

Vision Inspector runs only on devices with a camera (a placement constraint).
It cannot be placed on devices that do not report a camera, and the reason appears under the policy's skipped devices ("device(s) skipped").

### ③ Roll out to factories around the world

Once the test has proven the benefit, the next step is to scale out to factories around the world.
Preparing hundreds of real devices is hard, so this demo uses the device simulator.

In the device simulator on the "Zero-touch onboarding" page, click "Claim and power on" for devices at each site, and the devices register themselves (up to 200 at a time).
Zero-touch onboarding and the simulator are demo extensions.
However, issuing the identity certificates used for registration, and the Workload Management API traffic that follows, are exactly as specified (category: specification. [Issuance by certificate signing request](https://docs.margo.org/specification/identity/credential-provisioning/#issuance-by-csr), Workload Management API).

Next, on the "Fleet" page, create a policy that targets a site (for example, `site=Osaka`).
The app is then installed on every device at that site (category: management server feature).

Simulated devices do not run containers.
Even so, each one uses the certificate issuing service and the Workload Management API as a real management client ([Device simulator](managing-fleets.en.md#device-simulator)).

### ④ Reduce the tools for distribution, updates, and maintenance

This scene answers the problem described in the [Introduction](../introduction.en.md#the-problem-margo-sets-out-to-solve): "the management tools keep multiplying."

With one management server and one UI, you can distribute to Compose (podman) and Helm (MicroShift) devices with the same steps.
The difference in deployment technology is expressed in the Application Description, and the management server reads it accordingly (category: specification and management server feature. [DeploymentProfile Attributes](https://docs.margo.org/specification/applications/application-description/#deploymentprofile-attributes)).

Updates need no extra tools either.
When you raise the policy's version, devices are updated in turn, a set number at a time, and the rollout stops automatically on failure (for example, Line Monitor 2.1.0 → 2.2.0).
This staged rollout is a management server feature.

If you want to keep using your existing fleet management software, flightctl mode (a setup that makes existing software (flightctl) conform to the Margo specification) gives you the same UI and API (category: management server feature. [Setting up flightctl mode](../installing/installing-flightctl-mode.en.md)).

### ⑤ See the whole fleet in one place

Once a fleet has grown, you cannot run it unless you can survey it from one place.

"Health per site (single pane of glass)" on the "Fleet" page shows, for each site, the number of online devices, the deployment states, and the versions running (category: management server feature).
This view is built from the Deployment Status that each device reports (category: specification. [Deployment Status](https://docs.margo.org/specification/margo-management-interface/deployment-status/)).
Because the shape of the report is defined by the specification, devices from any company can be lined up on the same screen.

In addition, "Observability" shows device metrics, and the "Interface monitor" shows the traffic between the management server and the devices (category: specification and management server feature. [Observability](https://docs.margo.org/specification/observability/collecting-workload-observability-data/)).

### ⑥ Automate routine tasks

In the last scene, you confirm the mechanisms that keep things running without human intervention.

Policies are also applied automatically to newly added devices and to devices whose labels change (category: management server feature).
When you turn on "auto-claim" for a manufacturer, that manufacturer's devices are claimed without a reservation (category: demo extension).
If a failure occurs during a rollout, the rollout pauses automatically (category: management server feature).

### Decide per site when updates are received

Factories have time windows when a line must not stop.
That is why it matters to be able to decide when devices receive updates.

"Update window per site" on the "Fleet" page lets you set the time window in which the devices at a site may check their ApplicationDeployments.
To configure devices one by one, use "Polling & downtime" in the device details.
Both span all three categories.
The settings themselves come from the specification ([Extended Workload Fleet Manager Client Downtime](https://docs.margo.org/specification/margo-management-interface/api-requirements-and-security/#extended-wfm-client-downtime)).
Configuring them in bulk is a management server feature, and delivering them to the devices is a demo extension (`client-config`).

How updates progress is controlled with the policy's "Pause" and "Devices per wave" (category: management server feature).

## The other characters

Characters other than the plant operator have their own wishes for Margo, each from their own position.
This section shows how you can experience those wishes in this demo.

### App developer

The app developer's wish is "build once, run on any Margo-compliant device."
In this demo, you publish `margo.yaml` and its components to the registry as an Application Package.
To publish, use the publish feature of the "Application registry" page or `margo-gateway publish`.
The same Line Monitor package runs on both Compose and Helm devices ([Building Application Packages](../building/building-application-packages.en.md)).
The category is specification.

### Device manufacturer

The device manufacturer's wish is "build once, use with any fleet management software."
In this demo, a device that was given a factory certificate and a software image shared by every unit at the factory is registered just by being powered on (`deploy/70-ztp-device.sh`, `margo-gateway factory`).
The factory certificate does not depend on any management server. The management client inside the device uses only the specification's Workload Management API and the Margo identity and authorization framework.
The categories are: demo extension for the factory certificate and registration, and specification for the management client.

The shared-image script (`GET /wfm/v1/ztp/image`) contains the address of the management server to connect to and the initial trust anchor.
So when you use another management server, use that management server's shared image. The factory certificate can be used as-is.

### Fleet management software vendor

The fleet management software vendor's wish is "manage any app and any device."
flightctl mode shows a setup that makes existing software (flightctl) conform to the Margo specification.
You can also check 45 items with "Spec conformance."
The categories are: specification for the conformance tests, and management server feature for how flightctl mode is built.

### System integrator

The system integrator's wish is reusable deployment patterns.
In this demo, you can export a policy as a "deployment pattern" and import it into another management server. An imported policy is created in the paused state.
The category is demo extension (`x-margo-demo-deployment-pattern`).

### Machine builder

The machine builder's wish is to deliver apps together with the machine.
In this demo, you register the device built into the machine zero-touch, and install apps with a policy conditioned on that machine's label (for example, `machine=press-01`).
Labels other than `site` and `line` are set through the API (the `labels` of a claim reservation, `PUT /wfm/v1/clients/{id}/labels`).
The condition is specified with the `selector` of a deployment pattern or through the API.
The categories are demo extension and management server feature.

## The end-to-end scenario

The steps for showing everything in one go during an explanation or presentation are collected in [Demo scenarios](demo-scenarios.en.md#11-user-story-a-day-in-the-life-of-the-plant-operator).

## Related documents

- [Adding devices with zero-touch onboarding](zero-touch-onboarding.en.md)
- [Managing fleets](managing-fleets.en.md)
- [Margo specification requirements and implementation](../references/spec-compliance.en.md#mapping-to-user-stories)
