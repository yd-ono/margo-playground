[日本語](configuration.md) | **English**

# Configuration reference

This reference explains where the demo's settings live and how you change them. It covers the Gateway's environment variables, the fixed values used by the deployment scripts, the device-side configuration file `client.yaml`, and the settings the Gateway stores (`ClientSettings` and `GlobalSettings`). The second half lists the files and paths that the Gateway and the devices create.

Settings are placed according to how often they change. Settings fixed when the Gateway starts are supplied only through environment variables (set by `deploy/30-margo.sh`). Settings you change during operation are `GlobalSettings`, which apply to the whole management server (Workload Fleet Manager), and `ClientSettings`, which apply to each device. Both are stored in `state.json`, and you change them through the UI or the northbound REST API.

Device-side configuration depends on the mode. In standalone mode, the Gateway distributes `client.yaml` through the bootstrap script and delivers `ClientSettings` through a vendor extension. Devices in flightctl mode have no management client (Workload Fleet Manager Client), so they have neither `client.yaml` nor `ClientSettings`.

## How settings flow

The diagram below shows where each setting is decided and where it ends up.

```mermaid
flowchart LR
  env["deploy/env.sh<br/>(fixed values)"] --> sh["deploy/30-margo.sh"]
  sh -->|"environment variables"| gw["margo-gateway"]
  ui["UI / northbound REST"] -->|"PUT /wfm/v1/settings"| gs[("GlobalSettings<br/>state.json")]
  ui -->|"PUT /wfm/v1/clients/{id}/settings"| cs[("ClientSettings<br/>state.json")]
  gw --- gs
  gw --- cs
  gw -->|"bootstrap script<br/>(standalone)"| cy["device's<br/>/etc/margo/client.yaml"]
  cs -->|"client-config extension<br/>(standalone)"| cl["management client"]
  cy --> cl
```

The left side of the diagram shows settings decided at build time. You change the [fixed values of the deployment scripts](#fixed-values-of-the-deployment-scripts-deployenvsh) by editing `deploy/env.sh`. [The Gateway's environment variables](#gateway-environment-variables) take effect when you restart the Gateway with `deploy/30-margo.sh`. [The device simulator's environment variables](#device-simulator-environment-variables) take effect with `deploy/30-margo.sh --only sim`.

The right side shows settings you change during operation. You change [GlobalSettings](#globalsettings) through the UI or `PUT /wfm/v1/settings`, and [ClientSettings](#clientsettings) through the UI or `PUT /wfm/v1/clients/{id}/settings`. You never write [client.yaml](#clientyaml-device-side), which sits in `/etc/margo/` on the device, yourself: the Gateway generates and distributes it.

## Gateway environment variables

`margo-gateway serve` is configured entirely through environment variables (`ConfigFromEnv` in `src/internal/gateway/server.go`). An empty value counts as unset, and the default is used instead. The table below lists the environment variables the Gateway reads.

| Variable | Default | Meaning |
|---|---|---|
| `DATA_DIR` | `/data` | Location of the state file, the certificate infrastructure's files, and blobs |
| `TRUST_DOMAIN` | `margo.demo` | SPIFFE trust domain |
| `WFM_ID` | `flightctl-wfm` | ID of the management server (part of the SPIFFE ID `spiffe://<TD>/margo/wfm/<WFM_ID>`) |
| `EXTERNAL_HOST` | `192.168.150.1` | Host address as seen from the devices |
| `WFM_HOST` | Value of `EXTERNAL_HOST` | Address of the Workload Management API as seen from the devices |
| `WFM_PORT` | `443` | Published port of the Workload Management API |
| `MIS_PORT` | `9443` | Published port of the certificate issuing service (Margo Identity Service) |
| `REGISTRY_HOST` | `<EXTERNAL_HOST>:5050` | Registry as seen from the devices |
| `REGISTRY_API` | `margo-registry:5000` | Registry endpoint the Gateway itself uses |
| `SOUTHBOUND` | `none` | `none` (standalone) or `flightctl` |
| `SSH_KEY` | `/ssh/id_ed25519` | SSH private key used by the terminal feature in standalone mode |
| `SSH_USER` | `margo` | SSH user for the same feature |
| `FLIGHTCTL_API` | `https://margo-flightctl-api:3443` | flightctl API (flightctl mode) |
| `FLIGHTCTL_CA` | `/flightctl/ca.crt` | CA of the flightctl API (flightctl mode) |
| `FLIGHTCTL_AGENT` | `https://<EXTERNAL_HOST>:7443` | flightctl agent endpoint as seen from the devices |
| `OIDC_ISSUER` | `http://margo-gateway:8090/oidc` | OIDC issuer the Gateway identifies itself as |
| `CLIENT_IMAGE` | `<REGISTRY_HOST>/margo/platform/margo-wfm-client:1.0.0` | Image of the management client that runs on devices |
| `OTEL_IMAGE` | `<REGISTRY_HOST>/margo/platform/otel-collector:0.115.1` | Image of the OTEL collector that runs on devices |
| `OTEL_K8S_CHART` | `<REGISTRY_HOST>/margo/platform/charts/margo-otel-k8s:0.1.1` | Collector chart for Kubernetes devices |
| `CENTRAL_OTLP` | `http://<EXTERNAL_HOST>:4318` | Destination for devices that are allowed to send telemetry |
| `PROMETHEUS_URL` | `http://margo-prometheus:9090` | Upstream that `GET /wfm/v1/metrics` proxies to |
| `UI_URL` | `http://<EXTERNAL_HOST>:8800` | URL of the UI |
| `SIMULATOR_URL` | `http://margo-device-sim:8099` | Control API of the device simulator (read directly by `simulator.go`) |

`deploy/30-margo.sh` starts the Gateway with explicit values such as `EXTERNAL_HOST=192.168.150.1`, `WFM_HOST=192.168.150.2`, and `REGISTRY_HOST=192.168.150.1:5050`.

## Device simulator environment variables

`margo-device-sim` (`src/cmd/margo-device-sim/main.go`) is also configured through environment variables. In standalone mode, `deploy/30-margo.sh` starts it. The table below lists its variables.

| Variable | Default | Meaning |
|---|---|---|
| `POLL_SECONDS` | `20` (`30-margo.sh` passes `10`) | How often (in seconds) a simulated device checks its State Manifest. A random jitter of 0–4 seconds is added each time |
| `MIS_URL` | `https://margo-gateway:9443` | Where zero-touch onboarding and the trust bundle are fetched from |
| `WFM_URL` | `https://margo-gateway:8443` | Workload Management API (the listener inside the container network) |
| `INITIAL_TRUST` | `/pki/margo-infra-ca.crt` | Initial trust anchor used to verify the certificate issuing service (`30-margo.sh` mounts the infrastructure CA) |
| `STATE_DIR` | `/state` | The simulated manufacturer's CA (`manufacturer/`) and, for each simulated device, its factory certificate (Initial Device Identifier), identity certificate (SPIFFE Verifiable Identity Document), and state (`devices/<serial number>/`). On the host this is `.state/margo/sim` |
| `MANUFACTURER` | `Kestrel Edge Systems (simulated)` | Name of the simulated manufacturer |

The control API listens on the container's `:8099` and is reachable only from inside `margo-net`. It provides `GET /ca`, `GET /devices`, `POST /devices`, and `DELETE /devices`, and the Gateway's `/wfm/v1/simulator` uses it.

## Fixed values of the deployment scripts (deploy/env.sh)

These are the fixed values that every `deploy/*.sh` script loads. Edit this file when you want to change networks or ports. The table below lists them.

| Variable | Value | Meaning |
|---|---|---|
| `STATE_DIR` | `<repository>/.state` | Generated certificates, configuration, and secrets |
| `MARGO_TRUST_DOMAIN` | `margo.demo` | Trust domain |
| `MARGO_WFM_ID` | `flightctl-wfm` | ID of the management server |
| `PODMAN_NET` / `PODMAN_SUBNET` | `margo-net` / `10.89.150.0/24` | Container network |
| `EDGE_NET` / `EDGE_BRIDGE` | `margo-edge` / `virbr-margo` | VM network |
| `EDGE_HOST_IP` | `192.168.150.1` | Host as seen from the VMs |
| `WFM_IP` | `192.168.150.2` | Dedicated address for the Workload Management API |
| `PORT_FCTL_API` | `3443` | flightctl user API |
| `PORT_FCTL_AGENT` | `7443` | For the flightctl agent (mutual TLS) |
| `PORT_MARGO_WFM` | `443` | Margo Workload Management API |
| `PORT_MARGO_MIS` | `9443` | Certificate issuing service |
| `PORT_REGISTRY` | `5050` | OCI registry |
| `PORT_UI` | `8800` | UI |
| `PORT_GW_ADMIN` | `8480` | Northbound REST (`127.0.0.1` only) |
| `PORT_OTEL` | `4318` | Central OTLP/HTTP |
| `PORT_PROM` | `9095` | Prometheus (`127.0.0.1` only) |
| `FCTL_TAG` / `FCTL_REG` | `1.5.0-main-120-g21e74d5bb` / `quay.io/flightctl` | flightctl images |
| `MARGO_VMS` | Definitions of 3 VMs | Each VM's name, OS, memory, vCPUs, MAC, role, whether it runs Kubernetes, and the last octet of its IP |
| `MARGO_ZTP_VMS` | `edge-03 fedora-44 2048 2 52:54:00:15:00:13 device false 13` | VM for zero-touch onboarding (same format as `MARGO_VMS`). It is created only when you name it in `deploy/70-ztp-device.sh`. `10-networks.sh` pins its IP (`.13`) through DHCP |

## client.yaml (device side)

This is the first configuration file the management client reads on a device. Its default path is `/etc/margo/client.yaml`, and its shape is defined by `Config` in `src/internal/client/client.go`.

In standalone mode, the Gateway generates this file and distributes it through the bootstrap script, so you never need to write it by hand. Devices in flightctl mode have no management client, so they have no such file.

The table below lists the keys and the values the Gateway generates.

| Key | Generated value | Meaning |
|---|---|---|
| `clientId` | `edge-01`, etc. (empty in the shared zero-touch onboarding image) | ID of the management client. If empty, it is derived from the SPIFFE ID of the identity certificate the client receives |
| `workloadTargetId` | Same as `clientId` | The device's own workloadTargetId. If empty, it is set to `clientId` |
| `role` | `device` / `gateway` | With `gateway`, the device acts as a see-thru gateway and handles child devices. The `role` from the extension endpoint overrides it |
| `wfmUrl` | `https://192.168.150.2:443` | Workload Management API |
| `discoveryUrl` | `https://192.168.150.1:9443/.well-known/margo` | Discovery document |
| `trustDomain` | `margo.demo` | Rejected if it does not match `trustDomain` in the discovery document |
| `svidCert` / `svidKey` | See "Files and paths" below | The device's own identity certificate and private key |
| `initialTrust` | `/etc/margo/initial-trust.pem` | Initial trust anchor (the infrastructure CA) used to verify the certificate issuing service and the registry |
| `stateDir` | `/var/lib/margo` | The client's state directory |
| `registryHost` | `192.168.150.1:5050` | Registry |
| `settings` | `ClientSettings` | Polling and other settings (see below). In standalone mode, the values from the extension endpoint override them |
| `flightctlManaged` | `false` | With `false`, the client installs workloads itself. `true` is a leftover from the earlier flightctl mode, in which flightctl distributed the client |
| `otlpEndpoint` | `http://127.0.0.1:4318` | Destination for the client's own metrics |
| `acquisitionMode` | `enrolled` | How the identity certificate is obtained |
| `enrollmentUrl` | `https://192.168.150.1:9443/enroll/v1/svid` | Where the certificate signing request is sent in enrolled mode |
| `enrollmentToken` | `/etc/margo/enrollment-token` | File holding the one-time enrollment token (empty in the shared zero-touch onboarding image) |
| `idevidCert` / `idevidKey` | `/etc/margo/idevid/device.crt` / `device.key` (shared zero-touch onboarding image only) | Factory certificate installed by the manufacturer at the factory. When there is no enrollment token, the client presents it as its TLS client certificate during the first enrollment. It is also used to connect to the certificate issuing service until the device has an identity certificate |
| `csrPath` | `/var/lib/margo/identity/svid.csr` | Where the certificate signing request is written (for manual hand-off) |
| `importChain` | `/var/lib/margo/import/svid-chain.pem` | Where a chain signed by the operator is imported from |
| `trustBundle` | `/etc/margo/trust-bundle.json` | Statically supplied trust bundle (the initial value until one can be fetched) |
| `trustBundleUri` | (not generated) | URL for fetching the bundle without using discovery |
| `renewAfter` | Time at which the operator requested renewal | Identity certificates issued before this time are renewed |
| `bundleMaxRefreshSeconds` | `3600` | Upper limit on the bundle refresh interval (1 hour if 0 or less) |
| `bundleStaleThresholdSeconds` | 3 times the refresh hint (default 900) | If the bundle cannot be refreshed for longer than this, the client reports it in the security log and the `trust_bundle_stale` metric |

If `settings.pollingIntervalSeconds` is 0 or less, 15 seconds is used.

## ClientSettings

These are per-device settings that the end user decides (`src/internal/gateway/store.go`). They describe the device's circumstances: when it contacts the management server, when it is down, and which child devices it has.

You change them with `PUT /wfm/v1/clients/{id}/settings`. In standalone mode they reach the device through a vendor extension ([client-config](wm-api.en.md#get-apiv1x-margo-demo-extensionsclient-config)). They cannot be changed for devices in flightctl mode (`409`), because the flightctl agent follows its own update policy and see-thru gateway child devices are not available there either.

The table below lists the fields.

| Field | Type | Default | Meaning |
|---|---|---|---|
| `pollingIntervalSeconds` | Integer | `15` | Polling interval in seconds. Minimum 5 |
| `pollingWindows` | `[{start, end}]` | Empty (any time) | Time windows during which the State Manifest is fetched (`HH:MM`; windows may cross midnight) |
| `downtime` | `[{start, end, reason}]` | Empty | Planned downtime periods (RFC 3339). During these periods the client does not talk to the management server and ignores communication errors |
| `declaredPeripherals` | Array of objects | Empty | Peripherals declared in the profile |
| `declaredInterfaces` | Array of strings | Empty | Interfaces declared in the profile |
| `children` | Array of `ChildTarget` | `sensor-a` and `sensor-b` if the role is `gateway` | Child devices of the see-thru gateway |
| `gatewayHostsWorkloads` | Boolean | `false` | Whether the see-thru gateway itself also accepts workloads |

`pollingIntervalSeconds`, `pollingWindows`, and `downtime` correspond to [Extended Workload Fleet Manager Client Downtime](https://docs.margo.org/specification/margo-management-interface/api-requirements-and-security/#extended-wfm-client-downtime) in the specification. They let a device announce in advance that it will be unable to talk to the management server for a while, such as during a factory's overnight shutdown. For the idea behind child devices, see [See-thru gateways](https://docs.margo.org/specification/margo-management-interface/profiles/#see-thru-gateways) in the specification.

`ChildTarget` has the fields `id`, `vendor`, `model`, `serial`, `cores`, `memoryGiB`, `storageGiB`, `peripherals`, and `reachable`. There are two default child devices. `sensor-a` is model NS-IO-200 with 2 cores, 2 GiB of memory, 16 GiB of storage, and a camera as a peripheral. `sensor-b` is model NS-IO-100 with 1 core, 1 GiB of memory, 8 GiB of storage, and no peripherals.

A deployment to a child device with `reachable: false` fails with error code `102` (see [Deployment statuses](deployment-statuses.en.md#reserved-error-codes-101-102-103)).

## GlobalSettings

These settings apply to the whole management server. You work with them through `GET` / `PUT /wfm/v1/settings`. Some fields also change through `PUT /wfm/v1/identity/settings` and the rotation operations. The table below lists the fields.

| Field | Default | Meaning |
|---|---|---|
| `autoApproveEnrollment` | `false` | In flightctl mode, automatically approves, every 10 seconds, enrollment requests that carry the label `margo.org/provisioned-name` |
| `maintenanceMode` | `false` | When enabled, the Workload Management API returns `503` (`Retry-After: 30`) |
| `rateLimitPerMinute` | `120` when newly created | Per-client limit per minute. `0` means unlimited. Resetting the demo sets it to `0` |
| `misSequence` | `1` | `spiffe_sequence` of the trust bundle |
| `bundleRefreshHint` | `300` | `spiffe_refresh_hint` of the trust bundle (seconds) |
| `defaultAcquisition` | `enrolled` | Default acquisition mode for clients |
| `svidLifetimeHours` | `24` | Lifetime of a client's identity certificate (hours) |
| `rotation` | `phase: idle` | State of the trust anchor rotation (phase, start and switch-over times, history) |

## Gateway data (/data)

The Gateway stores all of its state in the container's `/data`, which corresponds to `.state/margo/data` on the host.

The core of it is `state.json` (mode `0600`). It holds packages, clients, deployment targets, deployments, global settings, and fleet policies. Zero-touch onboarding data (trusted manufacturers, admission reservations, and devices waiting for admission) is stored here as well.

Besides that, there is `blobs/`, which holds content-addressed blobs (deployment bundles, package resources, and so on), and `pki/`, which holds the CAs and certificates. For the contents of `pki/`, see [Certificate architecture](certificate-architecture.en.md).

## Files and paths on devices

The files placed on a device differ greatly by mode. In standalone mode, the device gets a full set of files for the Margo management client. In flightctl mode, it gets only the configuration for the flightctl agent.

### standalone mode (created by the bootstrap script)

The bootstrap script places the files needed to run the management client and the OTEL collector. The table below lists them.

| Path | Mode | Contents |
|---|---|---|
| `/etc/margo/client.yaml` | `0644` | Client configuration |
| `/etc/margo/initial-trust.pem` | `0644` | Infrastructure CA |
| `/etc/margo/trust-bundle.json` | `0644` | Trust bundle as of issuance |
| `/etc/margo/enrollment-token` | `0600` | One-time enrollment token (not placed in the shared zero-touch onboarding image) |
| `/etc/margo/idevid/device.crt`, `device.key` | `0644` / `0600` (directory `0700`) | Factory certificate for zero-touch onboarding. It is placed by the manufacturer (the first-boot script of `deploy/70-ztp-device.sh`), not by the shared image's script |
| `/var/lib/margo/otel/otel-collector.yaml` | | OTEL collector configuration (created if missing; afterwards the client updates it with values from the extension endpoint) |
| `/etc/containers/containers.conf.d/50-margo-otel.conf` | `0644` | Injects the OTLP endpoint into every container |
| `/etc/containers/systemd/margo-wfm-client.container` | `0644` | Quadlet for the client |
| `/etc/containers/systemd/margo-otel-collector.container` | `0644` | Quadlet for the collector |

`50-margo-otel.conf` injects the following environment variables into every container on the device. This way, telemetry reaches the device's collector without each app having to configure a destination.

```toml
[containers]
env = [
  "HTTP_OTEL_EXPORTER_OTLP_ENDPOINT=http://host.containers.internal:4318",
  "GRPC_OTEL_EXPORTER_OTLP_ENDPOINT=http://host.containers.internal:4317",
  "OTEL_EXPORTER_OTLP_PROTOCOL=http/protobuf",
]
```

The key points of `margo-wfm-client.container` are:

- `Image=<CLIENT_IMAGE>`, `Pull=newer`, `Network=host`, `SecurityLabelDisable=true`, `PodmanArgs=--privileged`
- Mounts: `/etc/margo` (read-only), `/var/lib/margo`, `/run/podman/podman.sock`, `/etc/os-release` → `/run/host/os-release`
- On Kubernetes devices, it mounts `/var/lib/microshift/resources/kubeadmin` and sets `KUBECONFIG=/var/lib/microshift/resources/kubeadmin/kubeconfig`
- `Label=io.containers.autoupdate=registry`, `Restart=always`, `RestartSec=5`

The key points of `margo-otel-collector.container` are:

- `Image=<OTEL_IMAGE>`, `Network=host`, `User=0`, `PodmanArgs=--privileged`
- `Exec=--config=/var/lib/margo/otel/otel-collector.yaml`
- Mounts: `/var/lib/margo/otel` (read-only), `/run/podman/podman.sock`, `/` → `/hostfs` (read-only)

Finally, the script enables `podman.socket` and `podman-restart.service` and restarts the two services.

### flightctl mode

Devices in flightctl mode have no Margo management client. Therefore `client.yaml`, the identity certificate, the enrollment token, and the trust bundle are not placed. flightctl distributes only the device owner's platform components (the OTEL collector) and the workloads.

`deploy/50-edge-vms.sh` places four files. The first is the flightctl agent's enrollment configuration, `/etc/flightctl/config.yaml` (`0600`). The other three are the device owner's settings:

- `/etc/flightctl/conf.d/50-margo-system-info.yaml`: the list of system information the agent reports. It includes `hostname`, `kernel`, `distroName`, `productName`, `productSerial`, `biosVendor`, `netIpDefault`, `cpuCores`, `cpuProcessors`, `cpuModel`, `memoryTotalKb`, and more.
- `/usr/lib/flightctl/custom-info.d/margoStorageAvailableGiB`: a script that outputs the free space of `/var` (GiB). It becomes `margo.org/resource/storage` in the Profile.
- `/usr/lib/flightctl/custom-info.d/margoMemoryAvailableGiB`: a script that outputs the available memory (GiB). It becomes `margo.org/resource/memory` in the Profile.

Thanks to these settings, the Gateway can build the device capabilities (Profile) from flightctl's information alone.

flightctl itself places three things: the OTEL collector configuration `/etc/margo/otel-collector.yaml`, the same `/etc/containers/containers.conf.d/50-margo-otel.conf` as in standalone mode, and `/var/lib/margo/components/<app name>/`. That last directory holds the files from the Compose archive other than `compose.yaml`.

As flightctl applications, the Gateway also distributes the OTEL collector's compose app `margo-otel-collector`, and on Kubernetes devices the Helm app `margo-otel-k8s` as well. `deploy/uninstall.sh` also removes the `/etc/flightctl/conf.d/50-margo-system-info.yaml` and `custom-info.d/margo*` files mentioned above.

### Client state directory (/var/lib/margo, standalone mode)

The management client in standalone mode saves what it learns while running in `/var/lib/margo`, so that after a restart it can pick up where it left off. The table below shows its contents.

| Path | Contents |
|---|---|
| `client-state.json` | The adopted `manifestVersion`, the ETag, deployment records, the latest extension values, and so on (`0600`) |
| `trust-bundle.json` | The last trust bundle fetched |
| `identity/svid.key` | Private key generated on the device (ECDSA P-256, `0600`, directory `0700`). Enrolled mode |
| `identity/svid.crt` | Chain of the identity certificate obtained |
| `identity/svid.csr` | The most recently created certificate signing request |
| `identity/svid.key.next` | New key during renewal (replaces `svid.key` once the chain is received) |
| `workloads/<deploymentId>/<component>/` | Compose files and `.env` installed in standalone mode, and Helm's `values.json` |
| `children/<child>/<deploymentId>/<component>/` | Compose files the see-thru gateway installed for its child devices |
| `otel/k8s-values.json` | Values for the Kubernetes collector chart (standalone) |

### Workload naming

Names follow fixed rules so that, when you look at `podman ps` or `kubectl get ns` on a device, you can tell which deployment each container belongs to. Most names include the first 8 characters of the `deploymentId`.

- Compose project (standalone): `m-<first 8 chars of deploymentId>-<component>`, normalized
- Compose project (flightctl): the same app name normalized according to the flightctl agent's rules, with a 6-digit CRC32 appended
- Helm release: `m-<first 8 chars of deploymentId>-<component>`
- Helm namespace: `margo-<first 8 chars of deploymentId>`
- Child device Compose project: `child-<child>-<first 8 chars of deploymentId>-<component>`

Compose containers receive the environment variables `MARGO_DEPLOYMENT_ID`, `MARGO_COMPONENT`, and `MARGO_APPLICATION_ID`, plus the parameter values (pointer name = value). For child devices, `MARGO_DEPLOYMENT_ID` and `MARGO_CHILD_DEVICE` are passed.
