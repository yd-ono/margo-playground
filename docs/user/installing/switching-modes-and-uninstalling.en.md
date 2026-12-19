[日本語](switching-modes-and-uninstalling.md) | **English**

# Switching modes and uninstalling

This chapter explains how to switch between standalone mode and flightctl mode, and how to remove the demo environment partially or completely.
Both tasks use the same script, `deploy/uninstall.sh`.

Switching and uninstalling each take only one or two commands.
What matters is knowing what gets removed and what stays. The more that stays, the faster the next build finishes; remove too much, and you will have to recreate things such as certificates.

After reading this chapter, you will be able to choose the right scope of removal for what you want to do.

## How modes change

First, look at how the modes change from one to another.
The following diagram shows the installation states and the commands that move between them.

```mermaid
stateDiagram-v2
  direction LR
  state "Not installed" as NotInstalled
  [*] --> NotInstalled
  NotInstalled --> standalone: deploy/up.sh
  NotInstalled --> flightctl: MARGO_MODE=flightctl deploy/up.sh
  standalone --> NotInstalled: deploy/uninstall.sh
  flightctl --> NotInstalled: deploy/uninstall.sh
  standalone --> standalone: deploy/up.sh (rerun)
  flightctl --> flightctl: deploy/up.sh (rerun)
```

As the diagram shows, there is no direct arrow between standalone and flightctl. You always go through "Not installed".

This is because the two modes install different software on the devices. If you built one on top of the other, two management programs would fight over each device.
So if you run `deploy/up.sh` in a different mode while a mode is recorded in `.state/mode`, the script stops.

On the other hand, you can rerun `deploy/up.sh` in the same mode.

## Checking the installed mode

Before you start, check which mode is currently installed.
The mode is recorded in `.state/mode`. If the Gateway is running, you can also check `"mode"` in the management API.

```bash
cat .state/mode                                  # standalone or flightctl
curl -s http://127.0.0.1:8480/wfm/v1/info        # If the Gateway is running, check "mode"
```

If `.state/mode` does not exist, neither mode is installed.

## Switching modes

To switch, you uninstall the current mode and then build again in the other mode. That is all.

```bash
# From standalone to flightctl
deploy/uninstall.sh                     # Remove the current mode (standalone)
MARGO_MODE=flightctl deploy/up.sh       # Build in flightctl mode

# From flightctl to standalone
deploy/uninstall.sh
deploy/up.sh                            # Omitting MARGO_MODE gives standalone
```

What you do after the build depends on the mode you switched to.
If you switched to flightctl mode, approve the enrollment requests on the "Devices" page of the UI.
If you switched to standalone mode, the devices are registered automatically, so there is nothing to do.
In either direction, the labels you gave a device (`site`, `line`, and so on) stay with the device when it is registered again under the same name. This also holds for zero-touch devices (such as edge-03). The labels of a claim are only the initial values for the first onboarding, so a label the operator changed later (for example `line=line-1`) does not go back to the claim's value when the device onboards again. Deployments, policies, and simulated devices are removed, so create them again if you need them.

The VMs, the certificate infrastructure (CAs and keys), the catalog and the registry contents stay. That is why the second and later switches finish quickly.

### Switching from the UI

You can run the same switch from the Margo Playground UI. Open "Deployment mode" in the menu and press "Switch to this mode" on the mode that is not in use. Press "Switch" in the confirmation dialog to start.

![The Deployment mode page, with Switch to this mode on the unused mode numbered](../../images/screens/en/mode.png)

- ① "Switch to this mode" on the mode that is not in use. The mode in use is marked "current".

"Last switch" at the bottom of the page shows the progress of each stage of the switch and its log.

Behind the page, the same commands as above run. The Gateway lives in a container and cannot operate the host's podman or VMs. So the Gateway only drops a switch request file into its data directory (`.state/margo/data/mode-switch/request.json`). When systemd on the host (`margo-mode-switch.path`) notices the file, it runs `deploy/uninstall.sh --mode <current mode> -y`, starts the VMs, and then runs `MARGO_MODE=<new mode> deploy/up.sh`.

The Gateway itself is rebuilt during the switch, so the page loses the management server for a while. Progress and the log are written next to the request file, so the page picks up where it left off once the Gateway is back. When the switch finishes, the page reloads and everything, including the architecture diagram, shows the new mode.

Switching from the UI differs from the commands in four ways.

- Images are not rebuilt (`SKIP_BUILD=1`). If you changed the source, build first, for example with `deploy/30-margo.sh --only gateway`.
- When switching to standalone mode, the zero-touch VM (edge-03) runs its factory software image again. If it was already claimed, it onboards right away.
- When switching to flightctl mode, the zero-touch VM is shut down, because a VM onboards with its factory certificate only in standalone mode. The device list then shows it as "Not used in this mode (registered in standalone mode)", and it is neither a policy target nor a deployment target. Its record and labels are kept, so it works as before when you switch back to standalone mode.
- Container devices are recreated and onboard again under the same name in the new mode. Their claims are kept, so they come back without an operator: with the factory certificate in standalone mode, and by automatic approval of the enrollment request in flightctl mode ([Trying it with container devices](../using/zero-touch-onboarding.en.md#trying-it-with-container-devices)).

`deploy/up.sh` installs this mechanism (`deploy/mode-switch.sh install`). If it is missing, the page tells you so.

## What uninstall.sh does

Run without options, it removes only the parts belonging to the mode recorded in `.state/mode`.
The following diagram shows its stages and how the options widen the scope of removal.

```mermaid
flowchart TB
  S1["1. Remove deployments<br/>(if the Gateway is running)"] --> S2["2. Clean up the devices<br/>(running VMs only, over SSH)"]
  S2 --> S3["3. Control plane<br/>margo-gateway and mode-specific parts"]
  S3 --> S4["4. Delete .state/mode"]
  S4 -.->|"--all"| A["Also remove the Margo layer containers"]
  S4 -.->|"--vms"| V["Also remove the edge VMs and their disks"]
  S4 -.->|"--purge"| P["--all + --vms +<br/>all of .state/ and the networks"]
```

The four stages with solid lines are the default behavior, and the dotted lines are the extra removals the options add. Let's go through them in order.

### 1. Removing deployments

First, the apps on the devices are cleaned up from the management server (Workload Fleet Manager) side. This stage runs only when the Gateway is running.

In standalone mode, the simulated devices of the device simulator are removed first (`DELETE /wfm/v1/simulator/devices`).
Next, a demo reset (`POST /wfm/v1/demo/reset`) removes the fleet policies and all deployments.
The script then waits up to 2 minutes for the devices to clean up their apps.

The instructions are withdrawn on the management server first because that is the proper way to clean up. Once the instructions are gone, the device side (the client in standalone mode, the agent in flightctl mode) removes the apps.

### 2. Cleaning up the devices

Next, the script logs in to each running VM over SSH and directly removes whatever is left. The zero-touch onboarding device edge-03 is included.
It removes the following:

- flightctl agent: stopped and disabled if enabled. Its enrollment data (`/var/lib/flightctl`, `/etc/flightctl/config.yaml`) and the device-owner configuration (`/etc/flightctl/conf.d/50-margo-system-info.yaml`, `/usr/lib/flightctl/custom-info.d/margo*`) are removed too.
- Margo client and collector: their services, Quadlet units and containers are removed, and their failed-state records are cleared (`systemctl reset-failed`).
- Compose apps: the Compose projects created by Margo (`m-*`, `child-*`, `margo-*`) are removed.
- Kubernetes apps: the Helm releases in MicroShift's `margo-*` namespaces are removed, along with those namespaces.
- Configuration files: `/etc/margo` (except the factory-installed device certificate in `/etc/margo/idevid`), `/var/lib/margo` and `/etc/containers/containers.conf.d/50-margo-otel.conf` are removed.

### 3. Cleaning up the control plane

Next, the containers on the host are removed.
In both modes, the `margo-gateway` container is removed. The Gateway's state, however, is kept.

Each mode also has its own additional removals.
In standalone mode, the device simulator container `margo-device-sim` and the state of the simulated devices (`.state/margo/sim`) are removed.
In flightctl mode, the flightctl containers, the database volume, `.state/flightctl` and the firewall ports (3443, 7443) are removed.

### 4. Removing the record

Finally, `.state/mode` is deleted. The environment is now "Not installed", and you can build in either mode.

### What stays

A default uninstall keeps everything that does not depend on the mode, so that the next build does not have to recreate it.

First of all, the Margo layer stays: the registry, the UI, the certificate infrastructure, the catalog and the device identities (the accepted-client list).
The zero-touch onboarding settings (trusted manufacturers and acceptance reservations for real devices) and the CA that plays the manufacturer (`.state/factory`) also stay.
The VMs (edge-01, edge-02, gw-01 and, if you created it, edge-03) stay too. For container devices only the containers are removed; their factory data, such as the factory certificate, is kept, so the next `deploy/up.sh` recreates them. To remove the VMs and container devices as well, add `--vms`.

## Options

You can widen the scope of removal with options. The following table lists the available options.

| Option | Description |
|---|---|
| `--mode standalone\|flightctl` | Removes a mode other than the recorded one (if there is no record, the mode is determined by whether flightctl containers exist) |
| `--all` | Also removes the Margo layer containers (`margo-ui`, `margo-registry`, `margo-prometheus`, `margo-otel-central`) |
| `--vms` | Also removes the edge VMs (`margo-*`) and their disks |
| `--purge` | In addition to `--all` and `--vms`, removes all of `.state/`, the podman network `margo-net` and the libvirt network `margo-edge` |
| `-y` | Does not ask for confirmation |

When you combine options, you will want to know exactly what gets removed.
The following table summarizes what each option removes (○ = removed, — = kept).

| Target | None | `--all` | `--vms` | `--purge` |
|---|---|---|---|---|
| Margo software and apps on the devices | ○ | ○ | ○ (with the VM) | ○ (with the VM) |
| `margo-gateway` and mode-specific containers | ○ | ○ | ○ | ○ |
| UI, registry, Prometheus, central collector | — | ○ | — | ○ |
| Edge VMs | — | — | ○ | ○ |
| `.state/` (certificate infrastructure, databases, registry contents) | — | — | — | ○ |
| Networks (`margo-net`, `margo-edge`) | — | — | — | ○ |

These two combinations are the most common:

```bash
deploy/uninstall.sh --all -y        # Remove all containers, but keep the VMs and the state
deploy/uninstall.sh --purge -y      # Remove everything (to rebuild from scratch)
```

> `--purge` also removes the certificate infrastructure. The next build creates a new root CA, so certificates and install scripts issued before can no longer be used.

## Stopping temporarily

If you only want to free up host resources for a while, you do not need to uninstall. Stop the containers with `deploy/down.sh`.

```bash
deploy/down.sh            # Stop and remove the Margo and flightctl containers
deploy/down.sh --vms      # Also remove the VMs
deploy/down.sh --purge    # Besides the VMs, also remove the generated state (all of .state/: certificate infrastructure, databases, registry contents) and the networks
```

`deploy/down.sh` leaves `.state/mode` in place. So when you run `deploy/up.sh` again, it resumes in the same mode.
With `--purge`, however, the record is removed too.

## About the flightctl agent package

When you switch from flightctl mode to standalone, the flightctl agent package on each VM is not removed. It is left in place, disabled.
This is so that when you switch back to flightctl mode, you do not have to download the package again.
