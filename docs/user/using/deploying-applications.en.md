[日本語](deploying-applications.md) | **English**

# Deploying applications

When you need to put an application on factory devices, visiting the site and working on each device one by one is not realistic. In Margo, the management server (Workload Fleet Manager, the side that distributes applications) prepares instructions that say which devices get what, and the devices fetch those instructions and install the applications themselves.

This document is for anyone who wants to deploy an application from the catalog to devices. By the end, you will be able to deploy with the UI wizard or the API, check the status, and reconfigure, upgrade, and remove deployments. You will also see what happens behind the scenes, exactly as the Margo specification describes.

## How deployment works

First, get to know the three documents involved in a deployment. All of them are defined in the [Desired State](https://docs.margo.org/specification/margo-management-interface/desired-state/#endpoints-state-manifest) section of the Margo specification.

The first is the ApplicationDeployment (the deployment instruction for one app). It is a YAML document that says "which devices get one application, with which installation method and which settings". The management server creates one for every deployment and computes a sha256 digest from the YAML bytes ([Protocol: Digest](https://docs.margo.org/specification/margo-management-interface/desired-state/#protocol-digest)). The device compares digests to confirm that the deployment instruction it received has not been tampered with.

The second is the State Manifest (the list of a device's ApplicationDeployments). Each device has a list of the deployment instructions currently in effect, and `manifestVersion` goes up by one every time the list changes. Devices check this list regularly. Because they use an ETag, the management server returns only a 304 with no body when nothing has changed ([Protocol: ETag and Caching](https://docs.margo.org/specification/margo-management-interface/desired-state/#protocol-etag-and-caching)).

The third is the deployment status ([Deployment Status](https://docs.margo.org/specification/margo-management-interface/deployment-status/)). The device uses it to report installation progress and results to the management server.

The key point of this design is that the management server never commands a device to "install this". The management server only writes down the **desired state**, and the device brings itself in line with it. That is also why there is no dedicated command for removal. A deployment disappearing from the State Manifest is the only signal to remove it ([Deployment Workflow](https://docs.margo.org/specification/margo-management-interface/desired-state/#deployment-workflow)).

In the UI, you can see each of these in the following places. The State Manifest appears under "Desired state" in the deployment details and under "State Manifest" in the device details. The deployment instruction and its digest appear under "Configuration & YAML" in the deployment details, and the deployment status under "State" in the deployment details. The ETag and 304 exchanges show up on the `margo-wm` channel of the interface monitor.

## Deploying with the wizard

The UI wizard builds the deployment instruction for you as you choose the application version, installation method, target, and settings in turn. Follow these steps.

1. In "Application catalog", open an application, choose a version, and click "Deploy this version".
2. Choose a Compose or Helm deployment profile as the installation method, then click "Next".
3. Choose the target. The management server's assessment of each device is shown with its reasons; choose a device marked "eligible".
4. Fill in the settings form. The form is built from `configuration.sections` in the application description (`margo.yaml`), and the input rules are checked as you type.
5. Review "Resulting ApplicationDeployment" and "Digest (preview)" on the right, then click "Deploy".

The screen below is the wizard opened for Hello World 1.1.0 (step 2).

![The first screen of the deploy wizard, with the input mode, the progress, the deployment profile, Next and the resulting instruction numbered](../../images/screens/en/deploy-profile.png)

- ① The input mode. Switch between "Form" and "YAML" ([Entering YAML](#entering-yaml)).
- ② The wizard's progress. It goes through "Technology", "Target", "Configure" and "Review".
- ③ The candidate deployment profiles. Click one to choose it. The number of eligible devices is also shown.
- ④ "Next" moves to the next stage. "Back" returns to the previous one.
- ⑤ The resulting deployment instruction. Once you choose a target, it changes to what the management server would actually create.

### Assessing the target

In step 3, the management server checks the placement constraints in the application description ([PlacementConstraints Attributes](https://docs.margo.org/specification/applications/application-description/#placementconstraints-attributes)).

First, it checks whether the device supports the chosen method. For example, if you chose Helm, it checks that the device capabilities (Profile) contain the key `margo.org/deployment/helm` (Exists). Next, it evaluates the conditions the application requires. Rule sets are combined with OR, and the expressions within a rule set with AND. Every operator in the specification is supported, including `In`, `GtEq`, and `ContainsAny`.

A gateway-type device also appears as a candidate labeled "gateway · autonomous". If you choose it, the target becomes `gw-01/*`.

The screen below is choosing a target for Vision Inspector, which requires a camera.

![Choosing a target, with the application's conditions, an ineligible device and an unmet expression numbered](../../images/screens/en/deploy-target.png)

- ① The conditions the application requires. Every expression in a rule set must hold.
- ② A device that does not meet them is marked "not eligible" and cannot be chosen.
- ③ Unmet expressions get a ✗ and a reason. In this example, the device reports no camera.

At the bottom of the screen, "Allow ineligible targets" lets you choose such devices anyway. It is there to show how the device itself rejects the deployment.

### Input rules for settings

The form in step 4 checks values on the spot against the input rules written in the application description ([Schema Attributes](https://docs.margo.org/specification/applications/application-description/#schema-attributes)). It checks required fields, whether empty values are allowed, length, regular expressions, ranges, precision, choices, multiple selection, and on/off values.

The screen below is filling in Hello World's settings for edge-03.

![The Configure screen, with the deployment name, the application settings and the resulting instruction numbered](../../images/screens/en/deploy-settings.png)

- ① The deployment's name and namespace. If you leave them empty, the management server chooses a name.
- ② The application's settings. They are built from the configuration screens in `margo.yaml`, and each field shows its input rules.
- ③ The YAML and digest the management server would actually create for your input. If a value breaks an input rule, the reason appears here.

If the chosen device already uses the same host port, "Host port conflict" appears above the form. Click "Use free port …" to switch to a free number.

### Entering YAML

Instead of using the form, you can write the deployment instruction directly. Switch "Input mode" to "YAML".

![Entering YAML, with the input mode switch and the YAML editor numbered](../../images/screens/en/deploy-yaml.png)

- ① The input mode switched to "YAML".
- ② The editor for the instruction's YAML. It starts with a template for the application. "What each field means" on the right explains each field.

After editing the YAML, click "Validate & sync" to check it. If there are no problems, the form is updated to match the YAML. Click "Deploy this YAML" to deploy with the contents of the YAML.

Note, however, that the management server rebuilds `components` and `targets` from the application description. Changes you make to them in the YAML are not applied, because the component layout is decided by the application itself.

### Writing the target

The target is usually a device name (for example, `edge-01`). To deploy to a device behind a gateway, you can write it in two ways.

The first way names the child device yourself. Writing `gw-01/sensor-b` deploys to sensor-b behind gw-01 ([Example: Gateway Directed Deployment Specification](https://docs.margo.org/specification/margo-management-interface/desired-state/#example-gateway-directed-deployment-specification)).

The second way leaves the choice to the gateway. Writing `gw-01/*` lets the gateway pick a child device that meets the conditions. The `workloadTargetId` in the report tells you which device it picked ([Example: Gateway Autonomous Deployment Specification](https://docs.margo.org/specification/margo-management-interface/desired-state/#example-gateway-autonomous-deployment-specification)).

You can target child devices only in standalone mode, because flightctl mode has no see-thru gateway.

### Recommended combinations to try

If you want to try the sample applications, the following combinations are easy to follow. Replace the host port and NodePort with the settings you chose and the results you got.

- Deploy Hello World with Compose to edge-01 and open `http://192.168.150.11:<host port>`.
- Deploy Line Monitor with Compose to edge-01. It is an example with two components and an `env_file`; you check it the same way as Hello World.
- Deploy Line Monitor with Helm to edge-02 (MicroShift) and open `http://192.168.150.12:<NodePort>`.
- Deploy Vision Inspector with Compose to `gw-01/*` (standalone mode). You can confirm that the child with a camera (sensor-a) is chosen.

## Checking the status

After deploying, open the deployment on the "Deployments" screen.

![The Deployments list, with Deploy from catalog, Filter by state and a deployment card numbered](../../images/screens/en/deployments.png)

- ① "Deploy from catalog" opens the application catalog.
- ② "Filter by state" narrows the list down by state.
- ③ A deployment card. The state reported by the device is drawn as a line through "pending → installing → installed". Click the card to open the details.

The details look like this.

![The deployment details, with Check on the device, Reconfigure, Delete and the state progress numbered](../../images/screens/en/deployment-detail.png)

- ① "Check on the device" opens the terminal of the target device.
- ② "Reconfigure / upgrade" changes the settings or the version ([Reconfiguring and upgrading](#reconfiguring-and-upgrading)).
- ③ "Delete" removes the deployment from the state manifest ([Removing a deployment](#removing-a-deployment)).
- ④ The progress of the state reported by the device. The tabs below show more detail.

The "State" tab on the details screen shows the overall and per-component state reported by the device, the version of the list the device adopted (`adoptedManifestVersion`), the state history, and any errors. The "Configuration & YAML" tab shows the YAML of the deployment instruction; the sha256 of these bytes is the digest. The "Desired state" tab shows whether the deployment is in the list, the URL the device fetches it from, and the current digest.

Depending on the mode, one more tab appears. In standalone mode, "On the device" shows the installation on the device side. In flightctl mode, "South-bound (flightctl)" shows the generated flightctl applications, the agent's reports, and how flightctl states map to Margo states. Click "Check on the device" to open a terminal where you can run commands to check it ([Terminal](terminal.en.md)).

### State transitions

Deployment states are defined in [Status Attributes](https://docs.margo.org/specification/margo-management-interface/deployment-status/#status-attributes) in the specification. The following diagram shows the transitions from creating the deployment instruction to purging the record.

```mermaid
stateDiagram-v2
  direction LR
  [*] --> pending: Instruction created
  pending --> installing: Device receives it
  installing --> installed: Succeeded
  installing --> failed: Failed
  installed --> installing: Reconfigure or upgrade
  failed --> installing: Fix and reapply
  installed --> removing: Removed from the list
  failed --> removing: Removed from the list
  removing --> removed: Cleanup finished
  removed --> [*]: Record purged
```

Notice that a reconfiguration or upgrade takes the state from `installed` back to `installing`. A failed deployment also goes back to installation once you fix the settings and apply them again.

In Japanese mode, the UI shows states in Japanese; in English mode, it shows the state values as they are. The following table maps each state value to its Japanese UI label.

| State | UI label (Japanese mode) | Meaning |
|---|---|---|
| `pending` | 待機中 | The deployment instruction was just adopted; nothing has happened yet |
| `installing` | インストール中 | The device is installing |
| `installed` | 稼働中 | All components are running |
| `failed` | 失敗 | Installation failed. An error code is attached |
| `removing` | 削除中 | Removed from the State Manifest; the device is cleaning up |
| `removed` | 削除済み | Cleanup is finished |

For the meaning of error codes, see [Deployment statuses and error codes](../references/deployment-statuses.en.md).

## Reconfiguring and upgrading

To change the settings of a running application or upgrade it to a new version, update the same deployment.

1. In the deployment details, click "Reconfigure / upgrade".
2. Change the settings or "Application version" and click "Apply".
3. The management server creates a new deployment instruction (with a new digest) and increments `manifestVersion` in the State Manifest. The device notices at its next check and reinstalls.

Not everything can be changed freely. Items that cannot change after installation (`immutable`, such as the host port) are not editable on the screen. Trying to change them through the API returns 422.

When nothing has actually changed, the UI shows "No change (same digest)" and the list version does not go up. This saves the device from doing unnecessary work.

You cannot change the target device. To move a deployment to another device, deploy it again there and then remove the old one.

## Removing a deployment

As explained earlier, removal in Margo is communicated by taking the deployment off the list. Here are the steps.

1. In the deployment details, click "Delete". The management server removes the deployment from the State Manifest.
2. The device notices the change in the list and cleans up the application, reporting `removing` and then `removed`.
3. Once a record is `removed`, click "Purge record" to clear it from the list.

A device reports `removed` only for deployments it knows. For example, a deployment created and deleted while the management client was being reinstalled never reached the device. Left alone, it would stay in removing for ever.

So when the device keeps fetching the list without the deployment but reports nothing about it after the deletion, the management server treats it as removed. It waits 2 minutes or four times the polling interval, whichever is longer. The state history records "settled by the management server", and the interface monitor shows it on the `gateway` channel. If the device has reported `removing`, the management server keeps waiting for the device's report as before.

## What happens behind the scenes

This section follows the exchange from the moment you click "Deploy" until the application starts running. It is exactly the [Deployment Workflow](https://docs.margo.org/specification/margo-management-interface/desired-state/#deployment-workflow) from the specification. The following diagram shows the flow in standalone mode.

```mermaid
sequenceDiagram
  autonumber
  participant U as User (UI)
  participant W as Management server (Gateway)
  participant C as Management client (device)
  U->>W: Deploy (application, method, device, settings)
  W->>W: Assess placement, create deployment instruction (digest), manifestVersion +1
  loop Every polling interval
    C->>W: GET /api/v1/deployments (If-None-Match: previous ETag)
    alt No change
      W-->>C: 304 Not Modified
    else Changed
      W-->>C: 200 State Manifest (new manifestVersion)
    end
  end
  C->>W: GET deployment instruction YAML or bundle (verify digest)
  C->>C: Check placement constraints, install components in the listed order
  C->>W: POST /api/v1/deployments/{id}/status (installing → installed)
```

The point to take from the diagram is that the device always starts the communication. The management server never connects to the device. The device checks the list and fetches the deployment instruction only when something has changed. It verifies the instruction with the digest, checks the placement constraints itself as well, and then installs the components in the listed order.

The installation method depends on the deployment type. For Compose, the management client on the device runs `podman-compose up -d` itself; for Helm, it runs `helm upgrade --install`. When it finishes, it reports the state with `POST .../status`.

### The flow in flightctl mode

Standalone mode is the reference setup that fully reproduces the Margo specification. Flightctl mode, on the other hand, is a setup that makes existing software (flightctl) conform to the Margo specification. The devices run only the flightctl agent; there is no Margo management client.

So in flightctl mode, the Gateway's flightctl adapter takes on the role of receiving deployment instructions. The following diagram shows the flow.

```mermaid
sequenceDiagram
  autonumber
  participant W as Margo Gateway
  participant A as flightctl adapter
  participant F as flightctl server
  participant E as flightctl agent (device)
  W->>A: ApplicationDeployment
  A->>F: Write one flightctl app per component, m-deploymentID-componentName, into the device spec
  E->>F: Receive the device spec
  E->>E: Install the application
  E->>F: Report the application status
  loop Every 10 seconds
    A->>F: Read the application status
    A->>W: Record it as a Margo Deployment Status
  end
```

The adapter rewrites the deployment instruction into one flightctl application per component and leaves the installation to the flightctl agent. For status reporting, too, the adapter reads the flightctl application status every 10 seconds, converts it into a deployment status, and records it. The recording is handled the same way as `POST .../status`.

You can check the result of the translation on the "South-bound (flightctl)" tab of the deployment details. The following screen is an example with Hello World deployed to edge-01.

![The South-bound (flightctl) tab, with numbers on the status mapping, the result of the translation, the Margo deployment instruction, and the flightctl applications](../../images/screens/en/flightctl-representation.png)

- ① The table that maps flightctl application states to Margo states.
- ② The result of the translation: the `manifestVersion` reported as adopted, the flightctl device name, the names of the generated flightctl applications, and whether they have been handed to flightctl.
- ③ The Margo deployment instruction (ApplicationDeployment).
- ④ The same content rewritten as the flightctl device spec (`spec.applications`). Below it comes the application status reported by the flightctl agent.

From the user's point of view, the UI operations and visible states are the same in both modes. The mapping between flightctl states and Margo states is summarized in [Deployment statuses and error codes](../references/deployment-statuses.en.md#status-mapping-in-flightctl-mode).

## When the management server rejects a deployment up front

The management server sometimes refuses a deployment before it ever reaches the device. This section covers the three most common cases.

### Placement constraints are not met

When a device does not meet the application's placement constraints, the management server returns 422. If you still want to see the device reject it, use "Allow ineligible targets" (`force`) to send it anyway.

In that case, the device makes its own assessment and reports `PLACEMENT_CONSTRAINTS_NOT_SATISFIED`. In flightctl mode, the adapter holds the deployment back instead of passing it to flightctl and reports the same code.

### Host ports conflict

Trying to use the same host port twice on the same device returns 409. This is a check specific to this management server, not part of the specification. The screen shows "Host port conflict" and suggests a free port.

### Settings do not match the input rules

When settings do not match the input rules in the application description, the result is 422. The response contains an error for each field, so you can see which value to fix.

## Deploying with the API

You can do everything the UI does with `POST /wfm/v1/deployments`. The following example deploys Hello World to edge-01.

```bash
curl -s -X POST -H 'Content-Type: application/json' http://127.0.0.1:8480/wfm/v1/deployments -d '{
  "repository": "margo/apps/hello-world",
  "version": "1.0.0",
  "profileId": "hello-world-compose",
  "workloadTargetId": "edge-01",
  "values": {"addressee": "Margo", "hostPort": 8081}
}'
```

The main fields of the body are as follows.

- `profileId`: the id of the deployment profile, or an index such as `#0` (required)
- `workloadTargetId`: the target (see [Writing the target](#writing-the-target))
- `values`: parameter values
- `dryRun`: if `true`, returns only the deployment instruction without creating anything
- `force`: creates the deployment even if the placement constraints are not met

To create a deployment from YAML, use `POST /wfm/v1/deployments/yaml`. Set `mode` to one of `parse`, `preview`, or `create`. For the full API, see [Gateway management API](../references/north-api.en.md).
