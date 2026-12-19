[日本語](deployment-statuses.md) | **English**

# Deployment status reference

This chapter explains how the management server (Workload Fleet Manager) learns what is happening to the apps it has distributed to devices. It is for readers who want to understand the statuses shown in the UI, or who are investigating why a deployment failed.

By the end, you will know the meaning of the six deployment status (Deployment Status) values and how to read the error codes. You will also see how statuses are produced in flightctl mode, and the criteria the UI uses to decide whether a device is online.

## What deployment status is

The management server hands an ApplicationDeployment (the deployment instruction for one app) to a device. Handing it over alone, though, does not tell you whether the app actually started. So the specification defines a mechanism by which the management client (Workload Fleet Manager Client) on the device reports the result. This is the deployment status (see [Deployment Status](https://docs.margo.org/specification/margo-management-interface/deployment-status/#request-body-attributes) in the specification).

The management client sends the status with `POST /api/v1/deployments/{deploymentId}/status` (see the [Workload Management API](wm-api.en.md#post-apiv1deploymentsdeploymentidstatus)). The Gateway stores it in the deployment record (`DeploymentRecord.status` and `statusHistory`).

Devices in flightctl mode have no management client. Instead, the Gateway's flightctl adapter (`src/internal/gateway/adapter.go`) builds a status of the same shape from flightctl's app status and stores it through the same processing (see [Status mapping in flightctl mode](#status-mapping-in-flightctl-mode)).

The implementation is in `src/pkg/margo/types.go`, `src/internal/client/runtime.go`, `src/internal/client/standalone.go`, and `src/internal/client/client.go`.

## Status values

A deployment passes through several states from the time it is created until it disappears. There are six: `pending`, `installing`, `installed`, `failed`, `removing`, and `removed`. Component states and the overall state use the same six values (see [Status Attributes](https://docs.margo.org/specification/margo-management-interface/deployment-status/#status-attributes) in the specification).

The diagram below shows the life of a deployment with its typical transitions.

```mermaid
stateDiagram-v2
  [*] --> pending: Adopted from the State Manifest
  pending --> installing: Containers or Pods created
  installing --> installed: All running and ready
  pending --> failed: Placement constraints or installation failed
  installing --> failed: Exited, timed out, or unhealthy
  installed --> failed: Container exited abnormally
  installed --> removing: Removed from the State Manifest
  failed --> removing: Removed from the State Manifest
  removing --> removed: Removal finished
  removed --> [*]
```

The story begins when a device finds a new deployment instruction in its State Manifest (the list of a device's ApplicationDeployments) and adopts it. Right after adoption, the state is `pending`. Nothing is happening yet; in this demo, it means that less than 3 seconds have passed since adoption and there are no containers. It is also `pending` when the container status cannot be obtained.

Once containers or Pods appear, the state moves to `installing`. This is the in-progress state: containers exist but not all of them are running, or not all Pods are ready.

When all containers are running (not `starting`), or all Pods are `Running` or `Succeeded` and ready, the state is `installed`. This is the goal of a deployment.

If something goes wrong along the way, the state becomes `failed`. Examples are unsatisfied placement constraints, a failed installation, a timeout, or a container that exited abnormally. The cause is indicated by the error codes described later.

Finally, when the deployment instruction is removed from the State Manifest, the device starts removing the app. While containers or Pods remain, the state is `removing`; once removal finishes, it is `removed`.

The diagram shows only typical transitions. The client determines the state each time from what it currently observes, so other transitions are possible.

## How the overall state is determined

A single deployment can contain several components. That is why a rule is needed to settle on one overall state.

The rule is simple: the overall state is the most severe of the component states (`AggregateState`). From most to least severe, the order is `failed`, `removing`, `installing`, `pending`, `removed`, `installed`. For example, if two of three components are `installed` and one is `installing`, the overall state is `installing`. If there are no components at all, the overall state is `pending`.

The overall error (`status.error`) is built from the first component that has an error. `source` is the deployment's `metadata.name`, and `message` is `<component name>: <message>`. Errors from a see-thru gateway and errors from placement evaluation on the device, however, are used as the overall error as they are.

## Gateway-side deployment phases (phase)

The states so far are reported by the device. Separately, the Gateway gives each deployment a phase (`phase`) for its own purposes. This lets it track operations, such as deletion, that must wait for a report from the device.

The diagram below shows how phases change.

```mermaid
stateDiagram-v2
  [*] --> active: POST /wfm/v1/deployments
  active --> deleting: DELETE /wfm/v1/deployments/{id}<br/>Remove from the State Manifest
  deleting --> deleted: Device reports removed
  deleted --> [*]
```

When a deployment is created, it becomes `active` and appears in the State Manifest. When a deletion is accepted, the Gateway removes the deployment from the State Manifest, sets it to `deleting`, and waits for the device to report `removed`. Once the device reports `removed`, the phase is `deleted`.

There is one more phase, `preview`. It is a deployment that was only assembled with `dryRun` and is not stored.

Active deployments whose status has not yet been reported are counted as `pending-report` in `deploymentStates` of `GET /wfm/v1/overview`.

## Error codes

`failed` alone does not tell you why something failed. So reports include `error.code`, which corresponds to [Error Attributes](https://docs.margo.org/specification/margo-management-interface/deployment-status/#error-attributes) in the specification. Non-numeric codes are defined by this demo.

Use the table below to look up the meaning of codes you see in the UI or the API. "Location" shows whether the error is attached to the whole deployment or to a component, and "Applicable mode" shows which mode the code appears in.

| Code | Location | When it occurs | Applicable mode |
|---|---|---|---|
| `PLACEMENT_CONSTRAINTS_NOT_SATISFIED` | Overall | standalone: the device evaluated the placement constraints against its own capabilities at adoption and they were not satisfied. The device does not install it. flightctl: the adapter withheld a deployment that skipped the placement check with `force`, without passing it to flightctl | Both |
| `TIMEOUT` | Component | Containers were not created, did not start running, or Pods were not created before the component's timeout (`properties.timeout`, in `<minutes>m<seconds>s` format, default 10 minutes) | standalone |
| `CONTAINER_EXITED` | Component | standalone: a container exited with a non-zero exit code. flightctl: flightctl reported the app as `Error`, `Stopped`, or `Stopping` | Both |
| `UNHEALTHY` | Component | A container's health check is `unhealthy` | standalone |
| `CrashLoopBackOff`, `ImagePullBackOff`, `ErrImagePull` | Component | A Pod of a Helm deployment entered this waiting reason (the Kubernetes reason is used as the code as is) | standalone |
| `INSTALL_FAILED` | Component | standalone: installation by the client itself (fetching the component, `podman-compose up`, `helm upgrade --install`) failed. This includes specifying Helm for a device without Kubernetes, and unsupported deployment technologies. Subsequent components are not installed. flightctl: flightctl's device update failed (`updated.status` is `OutOfDate` and `info` describes the failure) | Both |
| `FLEET_MANAGER_REJECTED` | Component | The adapter could not pass the deployment to flightctl: flightctl rejected the device spec, the component could not be fetched or converted, the deployment was for a child device (`/` in `workloadTargetId`), and so on | flightctl |
| `NO_ELIGIBLE_CHILD` | Overall | With autonomous placement (`workloadTargetId` is `<gw>/*`), no reachable child device satisfies the placement constraints | standalone (see-thru gateway) |
| `UNSUPPORTED_TECHNOLOGY` | Overall | A deployment for a child device uses something other than Compose | standalone (see-thru gateway) |

The error's `source` depends on where it came from: the gateway's `workloadTargetId` for errors raised by a see-thru gateway, and the component name for component errors.

Every status report carries `workloadTargetId`, which names the Workload Target the report is about. For a child device it is the ID with its hierarchy, such as `gw-01/sensor-a`. When autonomous placement (`<gw>/*`) could not select a child, this demo puts the gateway's own ID there.

See-thru gateways are not available in flightctl mode. Therefore errors involving child devices (`NO_ELIGIBLE_CHILD`, `UNSUPPORTED_TECHNOLOGY`, `101`–`103`) do not occur there.

## Reserved error codes (101, 102, 103)

A see-thru gateway receives apps on behalf of its child devices. Sometimes, something prevents it from delivering to a child device. The Margo specification reserves three numeric codes for such gateway-generated errors (see [Reserved codes for gateway-generated errors](https://docs.margo.org/specification/margo-management-interface/deployment-status/#reserved-codes-for-gateway-generated-errors) in the specification; the implementation is `src/pkg/margo/types.go`).

`101` (constant `ErrCodeUnknownChild`) means the child device ID is unknown ("Unknown child Workload Target ID"). In this demo, it occurs when a client that is not acting as a gateway receives a deployment whose `workloadTargetId` contains `/`. The same applies when the parent is not the client itself, or when the specified child is not in `children`.

`102` (constant `ErrCodeChildUnreachable`) means the child device cannot be reached ("Child Workload Target unreachable"). It occurs when the specified child device has `reachable` set to `false`.

`103` (constant `ErrCodeAutonomousNotSupported`) means autonomous placement is not supported. This demo only defines the constant. The demo's gateway supports autonomous placement, so it never emits this code.

## How status is reported

If devices sent status too often, both the network and the Gateway would be worn down. So the management client reports only when something has changed.

On each loop, the client builds the status of every deployment. It sends a report only when the state, a component state, or the error code differs from the previous report. Nothing is sent during a downtime period (`downtime`).

What happens when a report is rejected is also defined. A report rejected with a non-retryable 4xx (other than `403` and `429`) is not resent. If a deployment being removed is rejected with `404` or `422`, its record is deleted. A deployment that has finished reporting `removed` is also removed from the client's state.

On the Gateway side, an entry is appended to `statusHistory` only when the state, the adopted `manifestVersion`, or a component state changes. The history keeps up to the 200 most recent entries.

For the meaning of `adoptedManifestVersion`, see [Adopted Manifest Version](https://docs.margo.org/specification/margo-management-interface/deployment-status/#adopted-manifest-version) in the specification.

## Status mapping in flightctl mode

Devices in flightctl mode run only the flightctl agent; there is no Margo management client. Even so, the UI and the API need deployment status in the same shape as in standalone mode. So the Gateway's flightctl adapter (`src/internal/gateway/adapter.go`) translates flightctl's vocabulary into Margo's. For the design, see the [flightctl adapter design proposal](../../developer/enhancements/mep-002-flightctl-adapter.en.md).

The translation works like this. The flightctl agent reports device status and app status to the flightctl API. The adapter reads them every 10 seconds and determines each component's state. The result is stored through the same processing as `POST /api/v1/deployments/{deploymentId}/status` (`applyStatusLocked`).

As a result, how the overall state is determined, the status history, and the transition from `deleting` to `deleted` are the same as in standalone mode.

### How component states are determined

The adapter checks the following conditions from the top and uses the first one that applies. The value in parentheses is the error code attached in that case.

1. If the deployment is being deleted (`deleting`) and the flightctl app still exists, or the device is updating (`Updating`), the state is `removing`.
2. If the deployment is being deleted and the flightctl app is gone, the state is `removed`.
3. If the placement check was skipped with `force` and the deployment was withheld from flightctl because it does not satisfy the placement constraints, the state is `failed` (`PLACEMENT_CONSTRAINTS_NOT_SATISFIED`).
4. If the deployment could not be passed to flightctl, the state is `failed` (`FLEET_MANAGER_REJECTED`). Examples: flightctl rejected the device spec with `400`, the component could not be fetched or converted, or the deployment was for a child device.
5. If it has not yet been reflected in the flightctl device spec, the state is `pending`.
6. If the flightctl app status is `Preparing`, `Starting`, `Unknown`, or empty, the state is `installing`.
7. If the flightctl app status is `Running` or `Completed`, the state is `installed`.
8. If the flightctl app status is `Error`, `Stopped`, or `Stopping`, the state is `failed` (`CONTAINER_EXITED`).
9. If there is no app yet, the device's update status is `OutOfDate`, and `info` describes a failure (fail), the state is `failed` (`INSTALL_FAILED`).
10. If none of the above apply, the state is `installing`. This is the case where the deployment has been passed to flightctl but the agent has not reported yet.

The flightctl app name is determined by `AppName(deploymentId, component name)`. The Helm namespace is `margo-<first 8 chars of deploymentId>`.

The error's `source` is the component name. When the overall state is `failed`, the first error becomes the overall error. The adapter stores the status only when it differs from the previously stored one, and leaves an `ADAPT` event on the `flightctl` channel (see the [events reference](events.en.md#differences-by-mode)).

### The adopted manifestVersion

How the adopted `manifestVersion` (`adoptedManifestVersion`) is determined depends on whether the deployment is active or being deleted.

For an active deployment, the adapter uses the `manifestVersion` of the device's State Manifest at the time that revision (digest) was passed to flightctl (`southbound.manifestVersion`). This way, the value does not change when only other deployments change.

For a deployment being deleted, the adapter uses the current `manifestVersion`, to indicate removal resulting from the deployment's removal from the State Manifest.

### Behavior when passing deployments to flightctl

The Gateway does not pass every deployment to flightctl as is.

A deployment that skipped the management server's placement check with `force` and does not satisfy the placement constraints is not put into the flightctl device spec. In that case, "withheld" is recorded in `southbound.error`. Deployments for child devices (`/` in `workloadTargetId`) are not put into flightctl either, and `southbound.error` records that "a see-thru gateway management client (standalone mode) is required".

When flightctl rejects the device spec with `400`, the Gateway removes only the rejected deployment, applies the rest, and records it in `southbound.error`. When a client is retired (`retired`), the device spec is not updated, and running workloads are left as they are.

When flightctl's update is not `UpToDate`, `GET /wfm/v1/deployments/{id}` returns `flightctlUpdate` and the status of the relevant apps, `flightctlApplications`.

## How the UI decides a device is online

Finally, here are the criteria the UI uses to show a device as online. The logic is in `isOnline` and `devStatus` in `ui/src/lib.js`, and the basis differs by mode.

In standalone mode, a device is online if its `lastSeen` is within the last 3 minutes. If `lastSeen` exists but is older than 3 minutes, the UI shows `Offline`; if the device has never communicated, it shows `Unknown`. The Gateway updates `lastSeen` each time it receives a request from that client to the Workload Management API (one successfully authenticated with mutual TLS).

In flightctl mode, a device is online if flightctl's device status `status.summary.status` is `Online`. Otherwise, the UI shows flightctl's status (`Offline`, `Degraded`, `Error`, `Unknown`, and so on) as is.
