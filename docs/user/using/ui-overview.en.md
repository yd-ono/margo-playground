[日本語](ui-overview.md) | **English**

# UI overview

This document is a guide for anyone opening the Margo Playground UI for the first time.
It introduces how the pages are arranged, following the flow of real work. It also explains the shared operations you can use from any page: switching languages, the specification tour, the manual, the interface monitor and resetting the demo.

When you finish reading, you will know which page to use for what you want to do, and you can start working without getting lost.
To open the UI, go to `http://<host address>:8800` in your browser.

## The first page you see

When you open the UI, "Home" is shown first.
If this is your first time, start with "Getting started — 4 steps" on this page. Following its four steps in order, "Pick an app", "Prepare devices", "Deploy" and "Watch the status", takes you through the basic Margo flow from start to finish.

Home also shows a summary of devices and deployments and a clickable "Architecture" diagram. Click a box in the diagram to go to the page that handles that component.

The screen below is Home as it first opens. The parts shared by every page are numbered.

![The Home page, with the menu, the four steps, and the buttons at the top right numbered](../../images/screens/en/home.png)

- ① The menu on the left takes you to each page. How it is grouped is explained in "Map of the pages".
- ② "Getting started — 4 steps". Finished steps get a check mark; click a step to open its page.
- ③ "Manual" shows the explanation of the current page on the right ([Showing the manual beside the page](#showing-the-manual-beside-the-page)).
- ④ "Reset demo" returns the demo to its starting point ([Resetting the demo](#resetting-the-demo)).
- ⑤ "日本語" and "EN" switch the display language.

If you want to learn the specification systematically, you can also start from the "Margo spec tour".
The tour lists 40 items in total: the user stories (11 items) and every area of the specification (29 items).
Click "Try" on an item to go to the relevant page; the manual that explains it opens on the right side of the same screen.
To read only the manual, click "Manual" on the item. Your progress is saved in the browser, so you can stop partway and pick up where you left off ([Experiencing the user stories](user-stories.en.md)).

The screen below is the top of the spec tour.

![The spec tour, with the progress, a check box, "Try" and "Manual" numbered](../../images/screens/en/tour.png)

- ① The number of items you have experienced. "Reset" clears every check mark.
- ② Tick an item when you have tried it.
- ③ "Try" opens the page where you try the item, with its manual on the right.
- ④ "Manual" opens only the manual, without leaving the tour.

On every page, the blue-bordered "Margo specification" box explains which part of the specification the page's operations correspond to.
If you are unsure what to do, read this box first.

## Map of the pages

The menu on the left is divided into four groups: "Start", "Applications", "Fleet" and "Margo platform".
URLs use a hash (`#/...`), so you can bookmark the pages you use often.

The following diagram shows every page in the menu and how the pages connect in the flow of work.

```mermaid
flowchart LR
  subgraph G1["Start"]
    home["Home<br/>#/"]
    tour["Margo spec tour<br/>#/tour"]
  end
  subgraph G2["Applications"]
    cat["Application catalog<br/>#/catalog"]
    dep["Deployments<br/>#/deployments"]
  end
  subgraph G3["Fleet"]
    fleet["Fleet<br/>#/fleet"]
    dev["Devices<br/>#/devices"]
    ztp["Zero-touch onboarding<br/>#/onboarding"]
    term["Terminal<br/>#/terminal"]
    obs["Observability<br/>#/observability"]
  end
  subgraph G4["Margo platform"]
    reg["Application registry<br/>#/registry"]
    idt["Identity & trust<br/>#/identity"]
    pg["API playground<br/>#/playground"]
    mon["Interface monitor<br/>#/monitor"]
    conf["Spec conformance<br/>#/conformance"]
    set["Management server settings<br/>#/settings"]
  end
  reg -- "Register with the management server" --> cat
  cat -- "Deploy" --> dep
  dep -- "Check it runs on the device" --> term
  ztp -- "Accept" --> dev
  fleet -- "Deliver by policy" --> dep
  dev -- "Open terminal" --> term
```

Follow the arrows and you can see the path an app takes from leaving the developer's hands to running on a device.
The sections below introduce the pages in order along this path.

### Preparing apps

An app's journey starts at "Application registry" (`#/registry`).
Here you can browse the contents of the OCI registry and publish packages as an app developer would. When you register a published repository with the management server, the app is added to the catalog.

Registered apps are listed in "Application catalog" (`#/catalog`).
In an app's details, you can check its contents, its settings and the conditions a device must meet to run it. From there you open the deployment wizard and decide which devices to install it on.
For details, see [Managing the application catalog](managing-catalog.en.md).

### Getting the devices ready

To deliver an app, the destination devices must be registered with the management server.

"Devices" (`#/devices`) lists the devices under management.
It handles device registration, label editing, checking Profiles, per-device settings, the equipment behind a gateway and certificate status ([Managing devices](managing-devices.en.md)).

To add a device just by powering it on, use "Zero-touch onboarding" (`#/onboarding`).
This is where you find the trusted manufacturer settings, devices waiting to be accepted, acceptance reservations and the device simulator available in standalone mode ([Adding devices with zero-touch onboarding](zero-touch-onboarding.en.md)).

The certificates that protect communication with the devices are managed in "Identity & trust" (`#/identity`).
You can check the trust domain, the CAs and the certificate acquisition mode, and this is also where you rotate the root CA ([Managing identity and trust](managing-identity.en.md)).

### Delivering apps and checking them

Deployed apps are listed in "Deployments" (`#/deployments`).
Open one from the list to see the status reported by the device. You also change settings, upgrade and delete deployments here ([Deploying applications](deploying-applications.en.md)).

To deliver to many devices at once, use "Fleet" (`#/fleet`).
It gives you an overview of the status at each site and lets you deliver in bulk by policy and update in stages. You also set per-site update windows and deployment patterns here ([Managing fleets](managing-fleets.en.md)).

To check that an app is really running, use "Terminal" (`#/terminal`).
You log in to the device from your browser and look at container status and logs ([Checking devices in the terminal](terminal.en.md)).

To watch apps as they keep running, use "Observability" (`#/observability`).
When you allow a device to export data, its metrics are shown as graphs ([Observability](observability.en.md)).

### Examining the specification in depth

The remaining pages are for observing and experimenting with Margo's communication itself.

In "API playground" (`#/playground`), you send real requests over mutual TLS to the Workload Management API and check the responses ([API playground](api-playground.en.md)).

"Interface monitor" (`#/monitor`) shows the traffic passing through the management server in real time, by channel ([section below](#interface-monitor)).

"Spec conformance" (`#/conformance`) checks whether the Gateway follows the specification with 45 automated checks ([Specification conformance testing](conformance-testing.en.md)).

"Management server settings" (`#/settings`) holds switches for experiencing behavior defined by the specification.
Maintenance mode, rate limiting, auto-approval of enrollment requests (flightctl mode) and demo reset are here ([API playground](api-playground.en.md#trying-retry-behavior)).

## Differences by mode

The same UI looks a little different depending on the mode you installed.
At start-up, the UI reads the mode with `GET /wfm/v1/info` and switches the descriptions, the architecture diagram and which tabs are shown.

Standalone mode is the reference setup that fully reproduces the Margo specification.
Flightctl mode is a setup that makes existing software (flightctl) conform to the Margo specification, and its devices have no Margo management client.
Almost all of the differences in what you see come from this one point: whether there is a Margo client on the device.

The most visible difference is how you add devices.
In standalone mode, you add a device with "Register device". In flightctl mode, you "Approve" the requests that arrive under "Pending enrollment requests". In that case, you cannot choose the role.

The tabs in the deployment details also differ.
In standalone mode, an "On the device" tab is shown. In flightctl mode, a "South-bound (flightctl)" tab is shown instead, where you can also see the mapping table from flightctl statuses to Margo statuses.

The "Identity", "Polling & downtime" and "Child devices" tabs in the device details are shown only in standalone mode.
In flightctl mode, they are not shown because the devices have no Margo client.

For the same reason, onboarding with the factory certificate and the lightweight simulator on the "Zero-touch onboarding" page cannot be used in flightctl mode. The page shows a note saying to use flightctl's enrollment requests and auto-approval.
Adding container devices and claiming serial numbers work in flightctl mode too. The enrollment request of a claimed device is approved automatically.
Per-site update windows in the fleet are also available only in standalone mode.

The descriptions and the architecture diagram on Home also change with the mode.
Standalone mode shows a setup that runs on Margo alone; flightctl mode shows the Margo Gateway on top with the flightctl server and agent underneath it.

## Language and wording

The display language is Japanese by default. You can switch to English with "日本語" / "EN" in the top right.

The page components use the Red Hat Design System (RHDS).
The fonts are Red Hat Display / Text / Mono, with Noto Sans JP for Japanese.
In Japanese, the UI also translates the placement decision reasons that the management server returns in English.

In the Japanese UI, specialized terms from the specification are rephrased in plain language wherever possible.
The following table maps specification terms to the wording of the Japanese UI. Use it when you compare the specification with the screens.

| Specification term | Wording in the Japanese UI | Where in the specification |
|---|---|---|
| desired state / ApplicationDeployment | 指示書 / デプロイ指示書 (instruction / deployment instruction) | [Desired State](https://docs.margo.org/specification/margo-management-interface/desired-state/#applicationdeployment-yaml-definition) |
| State Manifest | 指示書一覧（State Manifest） (list of instructions) | [Endpoints: State Manifest](https://docs.margo.org/specification/margo-management-interface/desired-state/#endpoints-state-manifest) |
| trust anchor | ルート CA (root CA) | [Trust Anchor Rotation Playbook](https://docs.margo.org/specification/identity/identity-lifecycle/#trust-anchor-rotation-playbook) |
| placement constraints | 動かせるデバイスの条件 (conditions for devices that can run the app) | [PlacementConstraints Attributes](https://docs.margo.org/specification/applications/application-description/#placementconstraints-attributes) |
| deployment profile | インストール方法 (installation method) | [DeploymentProfile Attributes](https://docs.margo.org/specification/applications/application-description/#deploymentprofile-attributes) |
| Extended Workload Fleet Manager Client Downtime | 確認の間隔と停止時間 (polling interval and downtime) | [Extended Workload Fleet Manager Client Downtime](https://docs.margo.org/specification/margo-management-interface/api-requirements-and-security/#extended-wfm-client-downtime) |

## Showing the manual beside the page

When you are unsure what to do, you can read the manual without leaving the page.
Click "Manual" at the top right to split the screen: the manual appears on the right. It opens at the explanation of the current page, so you can operate on the left while reading.

To change the widths, drag the handle on the boundary sideways. You can also select the handle and press the arrow keys; double-click it to restore the default width.
On a narrow window (about 1000 pixels or less), the manual covers the whole screen instead.

The screen below shows the manual opened on the Fleet page. The handle on the boundary and the buttons at the top of the manual are numbered.

![The manual open on the right of the Fleet page, with the handle and the buttons numbered](../../images/screens/en/manual-split.png)

- ① The handle on the boundary. Drag it sideways to change the widths.
- ② "Contents" lists every document for users and developers. The one you click opens in place.
- ③ "This screen" moves to the explanation of the page currently open on the left.
- ④ "✕" closes the manual. Clicking "Manual" at the top right again also closes it.

After you follow a link inside a document, "Back" appears at the top. Click it to return to the previous document.
Click a screenshot in the manual to open it at full size in a new tab.

The manual is shown in the same language as the UI and switches with it.
Whether it is open, which document is open, and its width are saved in the browser, so a reload reopens it as it was.
The content is the documents in this repository's `docs/` folder.

## Interface monitor

The most useful tool for deepening your understanding of Margo is the "Interface monitor".
It shows what the devices and the management server actually exchange behind your operations on the screen.

The interface monitor shows all traffic and events passing through the management server in chronological order. Click a row to see the request and response bodies and headers.
If things scroll by too fast, click "Pause" to freeze the display and "Resume" to continue.

The screen below shows the interface monitor with one row opened.

![The interface monitor, with the channel choice, the client choice, Pause and an opened row numbered](../../images/screens/en/monitor.png)

- ① The check boxes choose which channels are shown. The channels are explained later in this section.
- ② Choose a client to show only that device's traffic.
- ③ "Pause" freezes the display. While paused, it turns into "Resume".
- ④ Click a row to open it and see the headers and the request and response bodies.

Traffic is divided into five channels according to its source. The following diagram shows where each channel's traffic goes from and to.

```mermaid
flowchart LR
  dev["Device<br/>management client"] -- "margo-wm<br/>(Workload Management API, mutual TLS)" --> gw["Margo Gateway"]
  dev -- "mis<br/>(connection info, CA list, certificates)" --> gw
  gw -- "registry<br/>(OCI)" --> reg["Application registry"]
  gw -- "flightctl<br/>(flightctl mode only)" --> fc["flightctl server"]
  gw -. "gateway" .-> ev["Events inside the Gateway"]
```

`margo-wm` is the traffic between the devices' management clients and the management server (Workload Management API, mutual TLS).
In flightctl mode, however, there is no Workload Management API traffic from devices. Only traffic from the API playground, the conformance checks and external clients appears.

`mis` carries the connection information (discovery), the list of trusted CAs (bundle) and certificate issuance.
`registry` is the traffic with the OCI registry.

`flightctl` is a channel used only in flightctl mode. It carries instructions to flightctl and the flightctl adapter's derivation of Profiles and statuses (`ADAPT`).
`gateway` records events inside the gateway (terminal connections, demo resets and so on).

For the full list of events, see [Events (interface monitor)](../references/events.en.md).

## Resetting the demo

After trying various things, you may want to start over from the beginning. In that case, click "Reset demo" in the top right.
The same button is also on the "Management server settings" page. Click "Reset" on the confirmation screen to start the reset.

A reset removes the results of what you did during the demo:

- All deployments are deleted. The apps on the devices are deleted too.
- Fleet policies are deleted, along with the deployments they created.
- Devices added by zero-touch onboarding are removed. Simulated devices disappear immediately. For real devices (such as edge-03), the registration and acceptance reservation are removed after their apps have been deleted (up to 3 minutes).
- Per-device settings (polling interval, downtime, equipment behind a gateway, data export) are reset to their defaults.
- Devices whose communication was stopped are allowed to communicate again.
- Maintenance mode and rate limiting are turned off, and the interface monitor is cleared.
- The API playground's virtual device is deleted.

The confirmation screen offers two choices.

![The demo reset confirmation, with the two choices, "Reset" and "Cancel" numbered](../../images/screens/en/reset.png)

- ① "Clear the spec tour progress" is on by default and clears your progress in the tour.
- ② The catalog is emptied only if you select "Empty the catalog too (start from registering packages)". Use it when you want to start from registering apps from the registry.
- ③ "Reset" starts the reset. The progress for each device is shown in the same dialog.
- ④ "Cancel" closes the dialog without doing anything.

On the other hand, the registrations and labels of devices other than zero-touch onboarded ones stay. The certificates (root CA) and the trusted manufacturer settings also stay.
This lets you restart the demo right away, without registering devices again or redistributing certificates.

Real devices added by zero-touch onboarding return themselves to their factory state after being removed.
They then appear again under "Unclaimed devices" on the "Zero-touch onboarding" page ([Going back to the start with a demo reset](zero-touch-onboarding.en.md#starting-over-with-a-demo-reset)).

Through the API, use `POST /wfm/v1/demo/reset`. Add `{"catalog": true}` to the body to empty the catalog as well.

## Related documents

- [Demo scenarios](demo-scenarios.en.md)
- [Gateway management API (/wfm/v1)](../references/north-api.en.md)
- [UI design](../../developer/architecture/ui.en.md)
