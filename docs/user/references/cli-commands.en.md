[日本語](cli-commands.md) | **English**

# Command reference

This document is the reference for the commands that build, run, and tear down the demo. Turn to it when you are following the setup steps and want to check "what does this script do?" or "what is this option?".

It covers two kinds of commands. The first is the `deploy/*.sh` scripts that you run on the host. The second is the binaries that run inside containers or on devices: the Gateway's `margo-gateway`, the device-side `margo-wfm-client`, the device simulator `margo-device-sim`, and the sample app `margo-demo-app`. Finally, it describes the helper tool `tools/fctl-api.sh`.

Every script sources `deploy/env.sh` and uses `sudo` internally.

## Command list

The table below lists the commands covered in this document. Click a command name to jump to its section.

| Command | Main options | What it does |
|---|---|---|
| [`deploy/up.sh`](#deployupsh) | `[VM name...]`, `MARGO_MODE=` | Builds the whole demo in one go |
| [`deploy/down.sh`](#deploydownsh) | `--vms`, `--purge` | Stops and removes the containers (workloads on devices remain) |
| [`deploy/uninstall.sh`](#deployuninstallsh) | `--mode`, `--all`, `--vms`, `--purge`, `-y` | Removes the installed mode (also cleans up devices) |
| [`deploy/10-networks.sh`](#deploy10-networkssh) | None | Sets up networks and the firewall |
| [`deploy/20-flightctl.sh`](#deploy20-flightctlsh) | None | Builds the flightctl control plane (flightctl mode) |
| [`deploy/30-margo.sh`](#deploy30-margosh) | `--only gateway\|ui\|client\|charts\|sim` | Builds the Margo layer (certificate infrastructure, registry, Gateway, observability stack, UI) |
| [`deploy/40-publish-samples.sh`](#deploy40-publish-samplessh) | None | Publishes the sample packages and registers them in the catalog |
| [`deploy/50-edge-vms.sh`](#deploy50-edge-vmssh) | `[VM name...]` | Creates the edge VMs |
| [`deploy/60-standalone-devices.sh`](#deploy60-standalone-devicessh) | `--update`, `[VM name...]` | Installs the Margo management client on the VMs (standalone) |
| [`deploy/70-ztp-device.sh`](#deploy70-ztp-devicesh) | `--claim`, `--site`, `--line`, `--count`, `--vm [VM name]` | Adds a zero-touch onboarding device (a container device by default) |
| [`deploy/container-devices.sh`](#deploycontainer-devicessh) | `add`, `remove`, `list`, `restore`, `teardown`, `helper` | Adds and removes container devices (bootc containers) |
| [`deploy/autostart.sh`](#deployautostartsh) | `enable`, `disable`, `status`, `--mode`, `--no-vms` | Starts the demo automatically after a host reboot |
| [`deploy/mode-switch.sh`](#deploymode-switchsh) | `install`, `remove`, `status` | Lets the UI switch the deployment mode |
| [`margo-gateway`](#margo-gateway) | `serve`, `init-pki`, `publish`, `push-compose`, `factory` | The Gateway itself, plus tools for package publishing, certificate infrastructure, and the manufacturer role |
| [`margo-wfm-client`](#margo-wfm-client) | `-config` | The device-side Margo management client (standalone) |
| [`margo-device-sim`](#margo-device-sim) | None (environment variables) | Device simulator (standalone) |
| [`margo-demo-app`](#margo-demo-app) | None (environment variables) | The sample app workload |
| [`tools/fctl-api.sh`](#toolsfctl-apish) | `<method> <path> [JSON]` | Calls the flightctl REST API directly (flightctl mode) |

Normally, `deploy/up.sh` calls the numbered scripts for you. The diagram below shows the order in which `up.sh` runs them.

```mermaid
flowchart LR
  n["10-networks.sh<br/>Networks"] --> f{"flightctl mode"}
  f -->|"Yes"| fc["20-flightctl.sh<br/>flightctl"]
  f -->|"No"| m
  fc --> m["30-margo.sh<br/>Margo layer"]
  m --> p["40-publish-samples.sh<br/>(from 30-margo.sh)"]
  p --> mode["Record in .state/mode"]
  mode --> v["50-edge-vms.sh<br/>Edge VMs"]
  v --> s{"standalone mode"}
  s -->|"Yes"| sd["60-standalone-devices.sh<br/>Management client"]
  s -->|"No"| auto["autostart.sh<br/>Register autostart"]
  sd --> auto
  auto --> cd["container-devices.sh<br/>Restore container devices"]
  cd --> done(["Done"])
```

The flow branches at two points depending on the mode. In flightctl mode, the flightctl control plane is built first; in standalone mode, the management client is installed on each VM at the end. `70-ztp-device.sh` is not part of `up.sh`, so run it separately when you want to try zero-touch onboarding. Existing container devices are recreated in the current mode at the end of `up.sh`.

## Environment variables

A few environment variables change how the scripts behave. The table below lists them.

| Variable | Default | Used by | Description |
|---|---|---|---|
| `MARGO_MODE` | The value in `.state/mode`, or `standalone` if absent | All | Deployment mode: `standalone` or `flightctl` |
| `SKIP_BUILD` | `0` | `30-margo.sh` | Set to `1` to skip building images that already exist (ignored with `--only`) |
| `FEDORA_MIRROR` | none (chosen automatically by the Fedora metalink) | `50-edge-vms.sh`, image builds | Mirror to pin the Fedora repositories to (e.g. `https://ftp.riken.jp/Linux/fedora`) |
| `CENTOS_MIRROR` | `https://mirror.stream.centos.org` (CentOS official CDN) | `50-edge-vms.sh` | Repository mirror for CentOS Stream VMs |
| `EPEL_MIRROR` | none (chosen automatically by the EPEL metalink) | `50-edge-vms.sh` | Mirror to pin EPEL to |
| `MICROSHIFT_TAG` | `5.0.0_202610291612.p0_g0f0de241c_5.0.0_okd_scos.7` | `50-edge-vms.sh` | MicroShift release tag installed on `edge-02` |

The fixed values that `deploy/env.sh` defines (ports, addresses, the VM list, and so on) are in the [configuration reference](configuration.en.md).

## deploy/up.sh

Builds the whole demo in one go. It calls the numbered scripts in order, according to the mode.

```console
deploy/up.sh [VM name...]
MARGO_MODE=flightctl deploy/up.sh [VM name...]
```

It runs in the order shown in the [build flow](#command-list) diagram. VM name arguments are passed as-is to `50-edge-vms.sh` and `60-standalone-devices.sh`.

It stops in two cases. If `MARGO_MODE` is anything other than `standalone` / `flightctl`, it prints `MARGO_MODE must be standalone or flightctl` and stops. If a different mode is already installed, it tells you to run `deploy/uninstall.sh` first.

At the end it calls `deploy/autostart.sh enable`, so the demo comes back up after a host reboot. It then calls `deploy/mode-switch.sh install`, so the mode can be switched from the UI. Finally it calls `deploy/container-devices.sh helper install` and `restore`, so container devices can be added from the UI and existing ones are powered on again.

## deploy/down.sh

Stops and removes the demo's containers.

```console
deploy/down.sh [--vms] [--purge]
```

Run without options, it removes the `margo-ui`, `margo-device-sim`, `margo-gateway`, `margo-prometheus`, `margo-otel-central`, `margo-registry`, and `margo-flightctl-*` containers.

For container devices it removes only the containers and keeps the factory data; the next `deploy/up.sh` recreates them.

With `--vms`, it also removes VMs whose names start with `margo-`, along with their disks and seed images, and the container devices. `--purge` removes everything `--vms` does, plus the following: the flightctl database volume, the entire `.state` directory, the `margo-edge-direct` network definition, the podman network `margo-net`, and the libvirt network `margo-edge`.

`down.sh` and `uninstall.sh` look similar but serve different purposes. `down.sh` does not ask the Gateway to remove anything, so workloads and the management client on the devices stay in place. It removes the Margo layer's containers, but the data remains until `--purge`, and so does `.state/mode`. In short, it is for stopping the demo temporarily. It removes the autostart registration (`deploy/autostart.sh disable`).

`uninstall.sh`, by contrast, also removes the workloads and the management client from the devices. Without `--vms`, it logs in over SSH to clean up. It keeps the Margo layer (registry, UI, certificate infrastructure, catalog) by default and removes those containers only with `--all`. It deletes `.state/mode`. Use it when you switch modes or want a clean removal.

## deploy/uninstall.sh

Removes the installed mode. By default it keeps the Margo layer (registry, UI, certificate infrastructure, catalog, device identities), so you can install the other mode right afterwards.

```console
deploy/uninstall.sh [--mode standalone|flightctl] [--all] [--vms] [--purge] [-y]
```

The table below lists the options. If you pass an option not in the table, the script prints its usage and exits.

| Option | Description |
|---|---|
| `--mode <mode>` | Removes the specified mode instead of the one in `.state/mode`. If there is no record, the mode is inferred from whether `margo-flightctl-api` exists |
| `--all` | Also removes the Margo layer's containers (UI, Prometheus, central collector, registry) |
| `--vms` | Also removes the edge VMs and the container devices |
| `--purge` | In addition to `--all` and `--vms`, removes all generated files, volumes, and networks |
| `-y` | Skips the confirmation |

Removal cleans up the devices first and removes the host containers afterwards. The diagram below shows the flow.

```mermaid
flowchart TD
  a["1. Delete simulated devices (standalone)<br/>remove deployments with a demo reset<br/>wait up to about 2 minutes"] --> b{"--vms given"}
  b -->|"No"| c["2. SSH into running VMs<br/>and remove Margo and flightctl components"]
  b -->|"Yes"| c2["Delete the VMs entirely"]
  c --> d["3. Remove margo-gateway and other containers"]
  c2 --> d
  d --> e["4. Delete .state/mode"]
```

Each stage does the following.

1. If the Gateway is running, in standalone mode it deletes the simulated devices with `DELETE /wfm/v1/simulator/devices`. It then removes the fleet policies and all deployments with `POST /wfm/v1/demo/reset` (`{"catalog": false, "keepDevices": true}`) and waits up to about 2 minutes (5 seconds × 24 times).
2. Without `--vms`, it logs in over SSH to whichever VMs in `MARGO_VMS` and `MARGO_ZTP_VMS` (edge-01, edge-02, gw-01, edge-03) are running, and removes these components:
   - The flightctl agent and its configuration (including the device owner settings `/etc/flightctl/conf.d/50-margo-system-info.yaml` and `/usr/lib/flightctl/custom-info.d/margo*`)
   - The Margo management client and the OTEL collector (including the Quadlet definitions `/etc/containers/systemd/margo-*.container`; it also clears systemd's failed state with `reset-failed`)
   - Margo containers, Compose manifests, and Kubernetes namespaces starting with `margo-`
   - `/etc/margo`, `/var/lib/margo`, and `/etc/containers/containers.conf.d/50-margo-otel.conf`
3. It removes the containers of the container devices (`deploy/container-devices.sh teardown`). Their factory certificates and claims are kept, so they onboard again under the same name in the next mode. With `--vms`, the container devices themselves are deleted. It then removes `margo-gateway` (its state data remains). In standalone mode, it also removes `margo-device-sim` and `.state/margo/sim`. In flightctl mode, it also removes the flightctl containers, the database volume, `.state/flightctl`, and the `7443` / `3443` ports opened in firewalld.
4. It deletes `.state/mode` and removes the autostart registration (`deploy/autostart.sh disable`).

The demo reset comes first so that the devices have time to clean up their workloads themselves.

## deploy/10-networks.sh

Sets up the networks the demo uses. It creates the podman network `margo-net` and the libvirt network `margo-edge`, and opens the demo's ports in firewalld's `libvirt` zone. It has no options.

## deploy/20-flightctl.sh

Builds the flightctl control plane for flightctl mode, using the upstream images. It has no options.

The certificate infrastructure is created with flightctl's bundled `generate-certificates.sh`, and the encryption key with `generate-encryption-key.sh`. The database and key-value store passwords are generated into `.state/flightctl/secrets.env`.

## deploy/30-margo.sh

Builds the Margo layer (certificate infrastructure, registry, Gateway, central observability stack, sample packages, UI). When you have changed the source and want to rebuild only part of it, use this script with `--only`.

```console
deploy/30-margo.sh [--only gateway|ui|client|charts|sim]
```

The table below shows what each option does.

| Option | Description |
|---|---|
| (none) | Builds the four images, then initializes the certificate infrastructure, starts the registry, registers images and charts, starts the central collector and Prometheus, starts the Gateway, the device simulator (standalone mode only), and the UI, and finally runs `40-publish-samples.sh` |
| `--only gateway` | Rebuilds the Gateway image and restarts it. Also restarts the device simulator from the same image |
| `--only sim` | Restarts the device simulator `margo-device-sim` (no build). In flightctl mode, it removes the container |
| `--only ui` | Rebuilds the UI image and restarts it |
| `--only client` | Only rebuilds the management client image and pushes it to the registry. In standalone mode, then run `60-standalone-devices.sh --update` to restart the clients. Devices in flightctl mode have no management client, so they are unaffected |
| `--only charts` | Packages `platform/charts/margo-otel-k8s` and pushes it to the registry |

In standalone mode, when the settings format changes, roll out the client image before the Gateway.

## deploy/40-publish-samples.sh

Acting as an app developer, publishes the samples in `packages/` to the registry and registers them in the management server's (Workload Fleet Manager) catalog. It has no options.

It publishes four Compose components and the Helm chart `line-monitor` 2.1.0. There are five application packages: Hello World 1.0.0 and 1.1.0, Line Monitor 2.1.0 and 2.2.0, and Vision Inspector 1.0.0. Finally, it registers the three repositories in the catalog with `POST /wfm/v1/catalog`.

Hello World 1.1.0 and Line Monitor 2.2.0 are made by rewriting the version and some values of the original packages. They exist so you can try upgrades and staged fleet updates. For the procedure, see [Building application packages](../building/building-application-packages.en.md#publishing).

## deploy/50-edge-vms.sh

Creates the edge VMs that act as devices.

```console
deploy/50-edge-vms.sh [edge-01] [edge-02] [gw-01] [edge-03]
```

If you specify VM names, only those VMs are targeted. If you omit them, the three VMs in `MARGO_VMS` (edge-01, edge-02, gw-01) are targeted. The zero-touch onboarding VM (`MARGO_ZTP_VMS`, `edge-03`) is created only when you name it.

If `.state/vms/<VM>-firstboot.sh` exists, it is placed on the VM through cloud-init and run at the end of provisioning. `70-ztp-device.sh` creates this file.

How existing VMs are handled depends on the mode. In standalone mode, nothing is done. In flightctl mode, if the agent is not running, the script installs it and enrolls it again. If the standalone client is running, however, the script stops with an error.

In flightctl mode, even if the agent is running, the script adds the device owner settings if they are missing and restarts the agent. The device owner settings are `/etc/flightctl/conf.d/50-margo-system-info.yaml` and the scripts in `/usr/lib/flightctl/custom-info.d/`. New VMs get these settings during provisioning.

To log in to a VM, use `ssh margo@<IP> -i .state/vms/id_ed25519`.

## deploy/60-standalone-devices.sh

Installs the Margo management client on each VM in standalone mode.

```console
deploy/60-standalone-devices.sh [--update] [edge-01] [edge-02] [gw-01]
```

Without options, it first waits up to 1 hour for each VM to be ready (cloud-init finished and podman present). It then registers the device with `POST /wfm/v1/clients` and runs the script from `GET /wfm/v1/clients/{id}/bootstrap` on the VM with `sudo bash`. After that, it waits up to 5 minutes for every device to report its profile.

With `--update`, it runs `systemctl restart margo-wfm-client` on each VM. Use this to make the devices pick up a new client image.

It stops with an error if `MARGO_MODE` is not `standalone`, if the Gateway is not running, or if the flightctl agent is running on a VM.

## deploy/70-ztp-device.sh

Adds a zero-touch onboarding device. By default it adds a container device, which is the same as `deploy/container-devices.sh add` (available in either mode). With `--vm`, it creates a zero-touch onboarding VM (standalone mode only); the rest of this section describes `--vm`. A single script plays three roles in turn: manufacturer, operator, and device.

```console
deploy/70-ztp-device.sh [--claim] [--site S] [--line L] [--count N]
deploy/70-ztp-device.sh --vm [--claim] [--site S] [--line L] [edge-03]
```

With `--claim`, it claims the serial number before starting the VM. Without it, the device appears under "Unclaimed devices" in the UI, so you can try the flow where the operator accepts it from the screen.

`--site` (default `Tokyo`) and `--line` (no default) are the `site` and `line` labels attached to the claim. Both are used only with `--claim`. The VM name must be one listed in `MARGO_ZTP_VMS`; the default is `edge-03`.

The diagram below shows how the three roles interact.

```mermaid
sequenceDiagram
  autonumber
  participant F as Manufacturer role<br/>(margo-gateway factory)
  participant O as Operator role<br/>(Northbound REST)
  participant V as Device (VM)
  F->>F: Create the manufacturer CA and factory certificate
  F->>O: POST /ztp/manufacturers (trust the CA)
  opt With --claim
    O->>O: POST /ztp/claims (claim under the VM name)
  end
  O->>F: GET /ztp/image (shared script)
  F->>V: Create the VM with the first-boot script<br/>(50-edge-vms.sh)
  V->>V: Onboards itself zero-touch after boot
```

Specifically, the script proceeds in this order.

1. It issues a factory certificate (Initial Device Identifier) with `margo-gateway factory idevid` from the Gateway image. The issuer is the CA of the manufacturer "Northstar Industrial Devices" in `.state/factory/northstar`, which is created if it does not exist. The serial number is `NS-EC300-<6 hex digits>` and the model is `NS-EC300 Edge Controller`; the output goes to `.state/factory/northstar/devices/<serial number>/`.
2. It trusts the manufacturer's CA with `POST /wfm/v1/ztp/manufacturers`. With `--claim`, it also claims the device with `POST /wfm/v1/ztp/claims`, using the VM name as the device name.
3. From the shared script of `GET /wfm/v1/ztp/image` and the factory certificate, it builds the first-boot script `.state/vms/<VM>-firstboot.sh` (`0600`).
4. It creates the VM with `50-edge-vms.sh <VM>`.

It stops with an error if `MARGO_MODE` is not `standalone`, if the VM name is not in `MARGO_ZTP_VMS`, or if `margo-<VM>` already exists.

## deploy/container-devices.sh

Adds and removes container devices. A container device is a bootc operating system image (`images/device`) started as a podman container; it joins through zero-touch onboarding in either mode ([Trying it with container devices](../using/zero-touch-onboarding.en.md#trying-it-with-container-devices)).

```console
deploy/container-devices.sh add [--count N] [--claim] [--site S] [--line L]
deploy/container-devices.sh remove <name>... | --all
deploy/container-devices.sh list
deploy/container-devices.sh restore | teardown | start-all | stop-all | build
deploy/container-devices.sh helper install|remove
```

The following table lists the subcommands.

| Subcommand | Description |
|---|---|
| `add` | Buys `N` devices (default 1) and powers them on. `--claim` claims them under their names; `--site` and `--line` become labels of the claim and the device |
| `remove` | Removes the device's registration and claim from the management server, then deletes the container and the factory data. `--all` for every device |
| `list` | Shows the name, address, serial number, container state, whether it is claimed, and the site and line |
| `restore` | Recreates, in the current mode, the devices that have factory data but no container. Called by `deploy/up.sh` |
| `teardown` | Deletes the containers and their storage and keeps the factory data. Called by `deploy/uninstall.sh` and `deploy/down.sh` |
| `start-all`, `stop-all` | Starts or stops every container device |
| `build` | Builds the device image `localhost/margo/device:1.0.0`. `add` builds it automatically when it is missing |
| `helper install`, `helper remove` | Installs or removes the mechanism for adding devices from the UI. `deploy/up.sh` calls `install` |

`add` plays the roles of manufacturer, operator, factory, and device in turn. It issues a factory certificate from the CA of the manufacturer "Northstar Industrial Devices" (`.state/factory/northstar`) and trusts that CA on the management server. It then creates the factory certificate, the infrastructure CA, the maintenance SSH key, and the first-boot script for the current mode in `.state/devices/<name>/factory/`. Finally, it starts the container with this directory passed read-only to `/usr/lib/margo-factory` on the device.

In standalone mode the first-boot script is the generic device image (`GET /wfm/v1/ztp/image`). In flightctl mode it is the flightctl agent's enrollment configuration from `GET /wfm/v1/provisioning/agent-config`, which carries the serial number as the label `margo.org/serial`.

Containers are named `margo-<name>`, their storage volumes `margo-<name>-storage`, and they carry the label `margo.device=container`. Names run from `ztp-01` to `ztp-10` and addresses from `192.168.150.31` to `40`.

When devices are added from the UI, the Gateway drops a request file into `.state/margo/data/container-devices/requests/`. The systemd path unit `margo-container-devices.path` notices it, and `/usr/local/libexec/margo-container-devices/request.sh` (a copy of the repository's `deploy/margo-container-devices-request.sh`) runs this command. The results go to `inventory.json`, `status.json`, and `log.txt` in the same directory.

## deploy/autostart.sh

Makes the demo come back up on its own after the host OS reboots. `deploy/up.sh` calls it at the end, so you normally do not need to run it yourself.

```console
deploy/autostart.sh [enable] [--mode standalone|flightctl] [--no-vms]
deploy/autostart.sh disable
deploy/autostart.sh status
```

`enable` (the default) registers and enables the systemd service `margo-demo.service`. It starts the mode recorded in `.state/mode`. With no record it uses flightctl mode, and you can also set the mode explicitly with `--mode`.

podman's `--restart=always` alone does not bring the containers back after a host reboot. The unit that does that, `podman-restart.service`, is disabled on this host, and enabling it would also start the containers of the other demos sharing the host. So a dedicated service starts only the objects whose names begin with `margo-`, in dependency order:

1. Start the libvirt network `margo-edge` and wait for the bridge `virbr-margo` to appear. The Gateway's network `margo-edge-direct` sits on this bridge.
2. In flightctl mode, start the database and the KV store, wait for PostgreSQL to answer, then start the API, worker, delta-worker, and periodic.
3. Start the Margo layer's registry, central collector, Prometheus, and Gateway. In standalone mode, also start the device simulator. Start the UI last.
4. Wait for the Gateway to answer, then start the container devices (label `margo.device=container`) and the edge VMs whose names begin with `margo-`. Because the servers are already up, the agents and management clients connect at once.

The VMs are started by this service, not by libvirt autostart. For that reason `enable` turns off libvirt autostart for VMs whose names begin with `margo-`. With `--no-vms`, only the containers are started.

In flightctl mode, the zero-touch VMs (`MARGO_ZTP_VMS`) are not started, because a VM onboards with its factory certificate only in standalone mode. Container devices are started in either mode.

The start script lives in `/usr/local/libexec/margo-demo/start.sh` and its settings in `/etc/margo-demo/autostart.env`. Under SELinux, systemd cannot run a script from a home directory, so the repository's `deploy/margo-autostart.sh` is copied there. `systemctl stop margo-demo` stops the containers in reverse order (it does not stop the VMs).

`disable` removes the service and its files. `deploy/uninstall.sh` and `deploy/down.sh` call it, so nothing tries to start after a removal. `status` shows whether the service is enabled, its settings, and the log of the current boot.

## deploy/mode-switch.sh

Lets you switch the deployment mode from the Margo Playground UI. `deploy/up.sh` calls it at the end, so you normally do not need to run it yourself.

```console
deploy/mode-switch.sh [install]
deploy/mode-switch.sh remove
deploy/mode-switch.sh status
```

`install` (the default) registers the systemd path unit `margo-mode-switch.path` and the service `margo-mode-switch.service`. When you choose a switch in the UI, the Gateway drops `.state/margo/data/mode-switch/request.json`. The path unit notices it and starts the service, which runs `/usr/local/libexec/margo-mode-switch/switch-mode.sh` (a copy of the repository's `deploy/margo-switch-mode.sh`).

The script proceeds in the following order. It writes its progress to `status.json` and its output to `log.txt` in the same directory.

1. Remove the current mode with `deploy/uninstall.sh --mode <current mode> -y`.
2. Start the edge VMs in `MARGO_VMS` and wait until SSH answers.
3. Build the new mode with `MARGO_MODE=<new mode> SKIP_BUILD=1 deploy/up.sh`.
4. For the zero-touch VMs (`MARGO_ZTP_VMS`), run the factory software image (`/usr/local/sbin/margo-firstboot.sh`) again in standalone mode, or shut them down in flightctl mode. Container devices are deleted in step 1 and recreated in the new mode by `up.sh` in step 3.

`remove` deletes the units and their files. `deploy/uninstall.sh --purge` and `deploy/down.sh --purge` call it. `status` shows the state of the path unit, the result of the last switch, and the end of the log.

## margo-gateway

The Gateway binary. It is the `ENTRYPOINT` of the container `localhost/margo/gateway:1.0.0`, and its default argument is `serve`. Besides the Gateway itself, it has subcommands for tools that create the certificate infrastructure, publish packages, and play the manufacturer role.

```console
margo-gateway <subcommand> [flags]
```

### serve

Starts the Gateway. It takes no flags; configuration comes from environment variables (see the [configuration reference](configuration.en.md)).

### init-pki

Creates the trust domain's root CA and issuing CA, plus the infrastructure TLS CA and server certificate. Existing files are not recreated. It takes three flags:

- `-dir` (default `/data/pki`): the certificate infrastructure directory
- `-td` (default `margo.demo`): the trust domain
- `-hosts` (default `localhost,127.0.0.1`): SANs for the infrastructure TLS certificate. Comma-separated; IP addresses become IP SANs and everything else becomes DNS SANs

`30-margo.sh` passes `-hosts "192.168.150.1,margo-registry,margo-gateway,localhost,127.0.0.1,<host name>"`.

### publish

Pushes an application package (`margo.yaml` and resources) to the registry. It takes four flags:

- `-registry` (default `margo-registry:5000`): the registry's `host:port`
- `-repo` (required): the repository name
- `-dir` (required): the package directory (`margo.yaml` and `resources/`)
- `-ca` (default `/data/pki/margo-infra-ca.crt`): the registry's CA

### push-compose

Creates a Margo Compose Archive from a directory, validates it, and pushes it as a Compose component. The table below lists the flags.

| Flag | Default | Description |
|---|---|---|
| `-registry` | `margo-registry:5000` | The registry's `host:port` |
| `-repo` | (required) | Repository name |
| `-version` | (required) | Component version (SemVer; the same value as the OCI tag) |
| `-dir` | (required) | Directory containing `compose.yaml` |
| `-name` | Last element of `-dir` | Component name (the top-level directory name in the archive) |
| `-description` | Empty | Description annotation |
| `-ca` | `/data/pki/margo-infra-ca.crt` | The registry's CA |

You cannot register in the catalog with a `margo-gateway` subcommand. Use the northbound API's `POST /wfm/v1/catalog` instead.

### factory

Plays the role of a device manufacturer and creates the manufacturer CA and factory certificates (certificates installed at the factory) for zero-touch onboarding. `init` creates only the manufacturer CA; `idevid` creates a factory certificate for one device.

```console
margo-gateway factory init   -dir D -name N
margo-gateway factory idevid -dir D -name N -serial S -model M -out O
```

The table below lists the flags.

| Flag | Default | Description |
|---|---|---|
| `-dir` | `/factory` | Manufacturer CA directory (`ca.crt`, `ca.key`). Created if missing (with either subcommand) |
| `-name` | `Northstar Industrial Devices` | Manufacturer name (the organization name when creating the CA; the CN is `<name> Device CA`) |
| `-serial` | (required for `idevid`) | The device's serial number, placed in `serialNumber` of the factory certificate's subject |
| `-model` | `Edge Controller` | Model name. The factory certificate's CN is `<model> <serial number>` |
| `-out` | (required for `idevid`) | Where to write `device.crt` and `device.key` (`0600`) |

The manufacturer CA uses ECDSA P-256 with a 25-year validity period; factory certificates are valid for 20 years and have the extended key usage `clientAuth` (`src/pkg/factory`).

## margo-wfm-client

The device-side Margo management client. It is the `ENTRYPOINT` of the container `margo/platform/margo-wfm-client:1.0.0` and is used in standalone mode. It does not run on devices in flightctl mode.

```console
margo-wfm-client [-config /etc/margo/client.yaml]
```

The only flag is `-config`, which points to the client's configuration file. The default is `/etc/margo/client.yaml`.

If the configuration file does not exist yet, the client waits, checking every 5 seconds. It reloads the file when its modification time changes, so you do not need to restart the client after editing the configuration. The configuration keys are in the [configuration reference](configuration.en.md).

## margo-device-sim

The device simulator. It runs many simulated devices in a single container, so you can try fleets and zero-touch onboarding without preparing dozens of real VMs.

The binary is `/usr/local/bin/margo-device-sim` in the Gateway image `localhost/margo/gateway:1.0.0`, and `30-margo.sh` starts it with `--entrypoint`. It takes no flags and is configured through environment variables (see the [configuration reference](configuration.en.md#device-simulator-environment-variables)).

The simulator accepts a control API for the Gateway on `:8099` (plain HTTP). It has four endpoints:

- `GET /ca`: returns the simulated manufacturer's CA certificate (PEM).
- `GET /devices`: returns the list of simulated devices and their state as `{"manufacturer", "devices": [...]}`.
- `POST /devices`: starts devices with `{"serials": [...], "model": "..."}`. It accepts 1–1000 serial numbers; out-of-range counts return `422`. The default `model` is `KE-100 Edge Node`, and the response is `{"started": <number of devices started>}`.
- `DELETE /devices`: stops every device and removes it from the state directory (`204`).

Devices that were started resume from the state directory even after the container restarts.

## margo-demo-app

The sample app workload (image `margo/images/demo-app:1.0.0`). Sample packages such as Hello World use this image. It takes no flags; environment variables change its behavior (`src/cmd/margo-demo-app/main.go`). The table below lists them.

| Variable | Default | Description |
|---|---|---|
| `PORT` | `8080` | Port to listen on |
| `APP_TITLE` / `APP_SUBTITLE` | `Margo demo workload` / empty | Page heading |
| `APP_GREETING` / `APP_ADDRESSEE` | `Hello` / `World` | Greeting (`<APP_GREETING>, <APP_ADDRESSEE>!`) |
| `APP_COLOR` | `#ee0000` | Background color of the heading |
| `REDIS_ADDR` | None | If set, counts visits in Redis |
| `HTTP_OTEL_EXPORTER_OTLP_ENDPOINT` / `OTEL_EXPORTER_OTLP_ENDPOINT` | None | OTLP destination (see [Metrics](metrics.en.md)) |

The page shows a table of variables whose names start with `APP_` or `MARGO_`, variables containing `OTEL_`, and `SITE_ID` and `POLL_FREQUENCY`. This lets you see at a glance whether the parameters you passed at deployment actually reached the container. `/healthz` returns `ok`.

## tools/fctl-api.sh

A helper tool that calls the flightctl REST API directly in flightctl mode. Use it when you want to check what the Gateway has written to flightctl. It makes calls with the Gateway's service identity.

```console
tools/fctl-api.sh <method> <path> [JSON body]
tools/fctl-api.sh GET /api/v1/devices
```

Internally, it creates a JWT valid for 10 minutes using `.state/margo/data/pki/oidc-signing.key`. The JWT's `sub` and `preferred_username` are `margo-operator`, and its role is `flightctl-admin`. It attaches the token and sends the request to `https://127.0.0.1:3443<path>` with `curl -sk`.
