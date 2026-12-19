[日本語](managing-fleets.md) | **English**

# Managing fleets

As factories multiply and devices number in the hundreds, deploying to one device at a time can no longer keep up. You want to decide once that "every device in the Osaka factory gets Line Monitor 2.1.0", and from then on have new devices receive the same application automatically. That calls for management by fleet (a group of devices).

This document is for anyone who wants to handle many devices together. You will use the "Fleet" screen in the UI (`#/fleet`), device labels, fleet policies, and the device simulator. By the end, you will be able to group devices by label, distribute applications with policies, roll out new versions a little at a time, and see the state of each site in one place.

## Relation to the Margo specification

First, let's sort out where the fleet features sit relative to the Margo specification.

What the Margo Workload Management API defines is the per-device ApplicationDeployment (the deployment instruction for one app) and the list of them, the State Manifest ([Desired State](https://docs.margo.org/specification/margo-management-interface/desired-state/#endpoints-state-manifest)). How to manage "which devices get what" as a whole, on the other hand, is not defined by the specification. That is up to each management server (Workload Fleet Manager, the side that distributes applications) product.

For this reason, the fleet features of this demo are built as features of the management server (`src/internal/gateway/fleet.go`). The following diagram shows the boundary between the management server's features and the scope of the specification.

```mermaid
flowchart LR
  subgraph MGR["Management server (features of this demo)"]
    pol["Policy<br/>Line Monitor 2.1.0 on site=Osaka"]
    rec["Reconciliation<br/>(about every 8 seconds)"]
  end
  subgraph SPEC["Scope of the Margo specification"]
    ad1["ApplicationDeployment<br/>(for device A)"]
    ad2["ApplicationDeployment<br/>(for device B)"]
    sm["State Manifest"]
  end
  pol --> rec
  rec --> ad1
  rec --> ad2
  ad1 --> sm
  ad2 --> sm
  sm --> dA["Device A"]
  sm --> dB["Device B"]
```

A policy simply creates an ordinary deployment instruction for each device that matches its conditions. So what the device sees is always its usual State Manifest, and no special mechanism is needed on the device side. That is the beauty of this design.

Let's also place the other features. The update window per site puts the specification's [Extended Workload Fleet Manager Client Downtime](https://docs.margo.org/specification/margo-management-interface/api-requirements-and-security/#extended-wfm-client-downtime) settings (polling interval, time windows, downtime) onto all the devices of a site at once. The settings themselves follow the specification, and they are delivered to devices through the standalone-mode vendor extension `client-config`. Deployment patterns (`x-margo-demo-deployment-pattern`) and the device simulator are extensions specific to this demo.

## Grouping devices with labels

Both policies and site settings select their targets by device labels. The two most common are `site` (for example, `Osaka`), which stands for the site (factory), and `line` (for example, `test-line` or `line-2`), which stands for the production line.

There are three ways to set labels. Devices onboarded through zero-touch onboarding get the labels decided in the claim when they onboard for the first time; labels you change later do not go back to the claim's values when the device onboards again ([Adding devices with zero-touch onboarding](zero-touch-onboarding.en.md)). For registered devices, you can change `site` and `line` with "Edit" under "Labels" in the device details ([Managing devices](managing-devices.en.md#adding-labels)). With the API, `PUT /wfm/v1/clients/{id}/labels` lets you set labels with any key.

Labels starting with `margo.org/` (`margo.org/role`, `margo.org/onboarding`, `margo.org/simulated`, and so on) are managed by the management server. Users cannot change them.

## Reading the Fleet screen

The "Fleet" screen gives you the whole fleet at a glance. Here is the whole screen first; then we go through it from top to bottom.

![The Fleet screen, with New policy, the summary counts, the per-site health, the update window and the pattern import numbered](../../images/screens/en/fleet.png)

- ① "New policy" opens the form for a new policy ([Distributing with policies](#distributing-with-policies)).
- ② Summary counts for the whole fleet.
- ③ Health per site. For each site and line, it shows the devices online, the deployment states and the running versions.
- ④ Choose a site, enter the hours, and click "Apply window" ([Update window per site](#update-window-per-site)).
- ⑤ Paste a deployment pattern's JSON and click "Import" ([Exporting and importing deployment patterns](#exporting-and-importing-deployment-patterns)).

At the top, you see the counts of "devices online", "sites", "deployments installed", and "policies".

Below that, "Health per site (single pane of glass)" shows, for each site, its lines, the number of devices and how many are online, the number of deployments in each state, and the versions running. Sites are grouped by the value of the `site` label, and devices without `site` are gathered under "(未設定)" (not set). A device counts as online if its last contact was within the past 3 minutes.

Next, "Policies" lists each policy's targets, progress, and actions. Further down are the "Update window per site" and "Import a deployment pattern" sections, both explained in later sections.

Only real devices are counted. Virtual clients in the API playground and clients used by the conformance tests are excluded.

## Distributing with policies

A policy is a rule that says "run this application, with this version and these settings, on every device with this label". Here is how to create one.

1. On the "Fleet" screen, click "New policy".
2. Enter the following items.
   - Name: the name of the policy. It is also used for the name of each deployment, `<policy name>-<client ID>`.
   - Application / Version / Deployment profile: choose an application from the catalog, a version, and a deployment profile.
   - Site / Line: if you choose both, only devices matching both are targeted. With "all", every device is targeted.
   - Devices per wave (0 = all): the number of devices in one wave of a staged rollout (`batchSize`). With 0, all devices are updated at once.
   - Parameter values (JSON): the application's parameters (for example, `{"plantId": "OSK-01"}`).
3. Click "Save and roll out".

The screen below appears after you click "New policy".

![The policy form, with the application, the target site, the target line and Save and roll out numbered](../../images/screens/en/fleet-policy.png)

- ① Choose the application to distribute. The version and deployment profile choices follow the chosen application.
- ② Choose the target site (the `site` label).
- ③ Choose the target line (the `line` label).
- ④ "Save and roll out" saves the policy and starts rolling it out at once. To give up, click "Cancel" next to it.

When you save, the management server immediately compares the policy with the actual deployments. After that, it keeps reconciling about every 8 seconds.

For each policy, the UI shows the number of targeted devices, the numbers that are "installed (this version)", "in progress", and "failed", and the state "Per device".

### What reconciliation does

Reconciliation brings the actual deployments closer to the desired state described by the policy. The following diagram shows the decision the management server makes for each device.

```mermaid
flowchart TD
  start(["About every 8 seconds, and right after saving"]) --> each["Look at each device<br/>that could be a target"]
  each --> match{"Matches the<br/>policy conditions?"}
  match -- "No" --> hasdep1{"Has a deployment<br/>from the policy?"}
  hasdep1 -- "Yes" --> del["Remove the deployment"]
  hasdep1 -- "No" --> skip["Do nothing"]
  match -- "Yes" --> hasdep2{"Has a<br/>deployment?"}
  hasdep2 -- "No" --> can{"Placement constraints<br/>and ports OK?"}
  can -- "OK" --> create["Create an<br/>ApplicationDeployment"]
  can -- "Not OK" --> inel["Show the reason under<br/>&quot;device(s) skipped&quot;"]
  hasdep2 -- "Yes" --> same{"Version and settings<br/>same as the policy?"}
  same -- "Same" --> skip
  same -- "Different" --> upd["Update to match the policy<br/>(following the staged rollout)"]
```

Several handy behaviors follow from this decision. Devices newly added through zero-touch onboarding, or devices whose labels change, become targets automatically and get deployments. Conversely, deployments on devices that no longer match are removed.

If you change the settings of an individual deployment on the deployment screen, the next reconciliation puts it back to match the policy. To change a deployment that a policy manages, edit the policy instead.

Devices where a deployment could not be created are listed under "device(s) skipped" along with the reason. For example, Vision Inspector runs only on devices with a camera. It therefore cannot be placed on devices that report no camera, and those devices are listed there.

## Rolling out a new version in stages

If you update hundreds of devices at once and the new version has a problem, every device stops. Instead, use a staged rollout, which updates a set number of devices at a time and stops automatically if anything fails.

1. Click "Edit / upgrade" on the policy.
2. Change the version or settings and save. A new rollout begins.
3. Follow the progress in the policy's display.

The following diagram shows how a rollout proceeds.

```mermaid
flowchart TD
  s(["Change the version or settings and save"]) --> b{"Devices<br/>per wave?"}
  b -- "0" --> all["Update all devices at once"]
  b -- "1 or more" --> wave["Update the next wave (N devices)"]
  wave --> wait["Wait until every device in the wave<br/>reports installed"]
  wait --> f{"Did any device<br/>report failed?"}
  f -- "No" --> rest{"Devices not yet<br/>updated remain?"}
  rest -- "Yes" --> wave
  rest -- "No" --> done(["Done<br/>every device runs this version"])
  f -- "Yes" --> pause["Pause automatically"]
  pause --> fix["Fix the cause and &quot;Resume&quot;,<br/>or change the version or settings and save"]
  fix --> wave
```

The key point is that the rollout does not move on to the next wave until every device in the previous wave reports `installed`. Meanwhile, the policy shows "staged rollout: waiting for the current wave (N device(s)) to be installed".

If any device in a wave reports `failed` while devices remain to be updated, the rollout stops automatically. The display reads "rollout paused automatically: N device(s) failed". Fix the cause and click "Resume", or change the version or settings and save, and the rollout continues.

To stop it at your own discretion, click "Pause". In that case, and right after you import a deployment pattern, the policy shows "paused". When everything is finished, it shows "all matching devices run the policy's version".

Even while paused, deployments on devices that no longer match are still removed.

To try it, upgrading Line Monitor from 2.1.0 to 2.2.0 or Hello World from 1.0.0 to 1.1.0 is easy.

## Deleting a policy

Clicking "Delete" on a policy removes every deployment that policy created from the State Manifests. The devices see this and remove the application. "Reset demo" in the top right also deletes all policies.

## Update window per site

Some factories want to "receive updates only at night, when production stops". This feature decides "when updates are received" for each site. Devices at a configured site check their State Manifest only during the chosen time window.

1. Choose a site under "Update window per site".
2. Enter the "From" and "To" times and click "Apply window". This sets `pollingWindows` on every device at the site.
3. To clear the window, click "Remove window".

The time window is honored by the Margo management client on standalone-mode devices. Devices in flightctl mode are out of scope and are listed in `skipped` in the API response. Simulated devices from the device simulator do not read this setting either ([see the section below](#device-simulator)).

The API is `PUT /wfm/v1/fleet/settings`. You can also set the polling interval (`pollingIntervalSeconds`) and downtime (`downtime`) at the same time. To set them device by device, see [Managing devices](managing-devices.en.md#setting-the-polling-interval-and-downtime). Resetting the demo returns the settings to their defaults.

## Exporting and importing deployment patterns

System integrators want to reuse a layout they have refined at one factory in another. A deployment pattern lets you export a policy as a JSON template and import it on another management server.

1. Click "Export pattern" on a policy. The policy's contents (name, description, conditions, application, version, profile, settings, and devices per wave) are shown as JSON. With the API, use `GET /wfm/v1/fleet/policies/{id}/export`.
2. Paste it into "Import a deployment pattern" on another management server (or the same one) and click "Import".
3. The imported policy is created in a paused state. Review its contents, then click "Resume".

The policy is paused right after import so that a rollout does not suddenly start at another factory. The exported JSON looks like this, for example.

```json
{
  "kind": "x-margo-demo-deployment-pattern",
  "name": "Line Monitor Osaka",
  "selector": {"site": "Osaka"},
  "repository": "margo/apps/line-monitor",
  "version": "2.1.0",
  "profileId": "line-monitor-compose",
  "values": {"plantId": "OSK-01"},
  "batchSize": 4
}
```

The conditions (`selector`) can include labels other than `site` and `line`.

An import can also be refused. A document whose `kind` is not `x-margo-demo-deployment-pattern`, or one that refers to an application, version, or profile not in the destination's catalog, is refused with `422`. Register the same application in the destination's catalog first.

## Device simulator

A scale like "500 devices to factories around the world" is hard to try with real hardware. The device simulator provides simulated devices so you can experience that scale. It is available in standalone mode.

You operate it from "Lightweight simulator (scale)" on the "Zero-touch onboarding" screen of the UI.

1. Enter the "Count" (1 to 200), the "Site" (required), and the "Line" (optional), then click "Claim and power on".
2. The management server trusts the CA of the simulated manufacturer "Kestrel Edge Systems (simulated)", claims serial numbers such as `KE-<site>-0001`, and powers on the devices.
3. Each device starts a few seconds apart, onboards itself through zero-touch onboarding, and joins the fleet. If a policy matches, the application is installed automatically.

Simulated devices are named like `sim-<site>-0001` and carry the labels `site`, `line`, and `margo.org/simulated=true`. The device list shows them summarized on a single card, so check the state of each site on the "Fleet" screen. To clean up, click "Remove all" (`DELETE /wfm/v1/simulator/devices`). This stops the simulated devices and deletes all of their records, deployments, and claims.

### What simulated devices do and do not do

On the wire, a simulated device is a real Margo management client. It onboards through zero-touch onboarding with its own factory certificate and uses the Workload Management API over mutual TLS with its identity certificate.

The Profile it reports is Compose support, 4 cores, 6 GiB of memory, 48 GiB of storage, and Ethernet. It checks its State Manifest roughly every 10 seconds. When it does, it performs `If-None-Match`, matches the ETag against the digest of the body, and checks that `manifestVersion` increases, just like a real client, and it also verifies the digest of the deployment instruction YAML. For deployment status, it reports `installing` and then `installed` about 4 seconds later; for removal, `removing` and then `removed`.

It does not run containers, though. Installation is simulated. It does not support Helm (its Profile lists only Compose) and reports no peripherals such as cameras. From the vendor extension `client-config` it reads only the request to renew its certificate. Polling windows and downtime settings have no effect. It refreshes its Trust Bundle like a real client and follows renewal requests, so the simulated devices come along when you [rotate the root CA](managing-identity.en.md#rotating-the-root-ca).

The simulator runs as the container `margo-device-sim` and keeps its state in `.state/margo/sim` ([Components](../references/components.en.md#margo-device-sim)). If the screen shows "Simulator not reachable.", restart it with `deploy/30-margo.sh --only sim`.

## In flightctl mode

Flightctl mode is a setup that makes existing software (flightctl) conform to the Margo specification. The devices have no Margo management client.

Policies, labels, per-site health, and deployment patterns work in flightctl mode too, because what a policy creates is an ordinary deployment. Staged rollouts, pause and resume, and raising the version behave the same way.

Only devices registered in the running mode are policy targets. A device that was registered in standalone mode and is not enrolled with flightctl (such as edge-03, the zero-touch VM that is shut down by the switch) is not counted, even if its labels match. No deployment is left pending on it, and it does not occupy a slot of a staged rollout. The list shows it as "Not used in this mode (registered in standalone mode)". Its record and labels are kept, so it becomes a target again when you switch back to standalone mode.

The update window per site, on the other hand, is not available, because there is no Margo client on the devices to honor the window. The device simulator is not available either.

## Related documents

- [Experiencing the user stories](user-stories.en.md)
- [Adding devices with zero-touch onboarding](zero-touch-onboarding.en.md)
- [Gateway management API (fleet)](../references/north-api.en.md#fleet)
- [Design of zero-touch onboarding and fleet management](../../developer/architecture/zero-touch-and-fleet.en.md)
