[日本語](components.md) | **English**

# Components reference

This chapter introduces, one by one, the containers, services, and virtual machines that make up Margo Playground. It is written for readers who want to know what is inside an installed environment, or who are tracking down the cause of a problem.

By the end, you will know why each part exists and how the parts connect. You can also look up image names and port numbers here.

At the center is the Margo Gateway (`margo-gateway`). It is Margo's management server (Workload Fleet Manager): the management-side core that distributes apps. Every other part either supports the Gateway or takes instructions from it.

The information here comes from `deploy/env.sh`, `deploy/10-networks.sh`, `deploy/20-flightctl.sh`, `deploy/30-margo.sh`, `deploy/50-edge-vms.sh`, `deploy/70-ztp-device.sh`, and the bootstrap script the Gateway distributes (`src/internal/gateway/standalone.go`).

## Overall architecture

Let's start with the whole picture in a single diagram. Containers run on the host, and the edge VMs sit next to them on a virtual network.

```mermaid
flowchart LR
  subgraph host["Host (rootful podman, margo-net 10.89.150.0/24)"]
    ui["margo-ui<br/>:8800"]
    gw["margo-gateway<br/>northbound REST 127.0.0.1:8480<br/>certificate issuing service :9443"]
    reg["margo-registry<br/>:5050"]
    otel["margo-otel-central<br/>:4318"]
    prom["margo-prometheus<br/>127.0.0.1:9095"]
    sim["margo-device-sim<br/>(standalone only)"]
    fctl["margo-flightctl-*<br/>:3443 / :7443<br/>(flightctl only)"]
  end
  wmip["Dedicated Workload Management API address<br/>192.168.150.2:443"]
  subgraph edge["margo-edge 192.168.150.0/24 (libvirt)"]
    e1["edge-01 .11"]
    e2["edge-02 .12<br/>MicroShift"]
    g1["gw-01 .21<br/>see-thru gateway"]
    e3["edge-03 .13<br/>zero-touch onboarding"]
  end
  ui -->|"/wfm/"| gw
  gw --- wmip
  gw --> reg
  gw --> prom
  prom -->|"scrapes :8889"| otel
  gw --> sim
  gw -->|"flightctl mode"| fctl
  edge -->|"mutual TLS"| wmip
  edge -->|"enrollment, bundle"| gw
  edge -->|"fetch components"| reg
  edge -->|"telemetry (when allowed)"| otel
  edge -.->|"agent (flightctl mode)"| fctl
```

The key takeaway from the diagram is that devices talk to three main parties. The first is the Gateway (for enrollment and receiving deployment instructions), the second is the registry (for fetching app components), and the third is the central collector (for sending telemetry). In flightctl mode, an endpoint for the flightctl agent is added to these.

## What changes between the two modes

This demo has two modes. The default, standalone, is the reference setup that fully reproduces the Margo specification. The other, flightctl, is a setup that makes existing software (flightctl) conform to the Margo specification.

In both modes, the Gateway, the UI (`margo-ui`), the registry (`margo-registry`), the central OTLP collector (`margo-otel-central`), and Prometheus (`margo-prometheus`) work the same way. What differs is what sits south of the Gateway. The Gateway switches between the two through an environment variable: it starts with `SOUTHBOUND=none` in standalone mode and `SOUTHBOUND=flightctl` in flightctl mode.

In standalone mode, the Margo management client runs on each device as a Quadlet (systemd). The OTEL collector on the device is a Quadlet as well. The device simulator (`margo-device-sim`) runs on the host and lets you add simulated devices. There is no flightctl control plane or agent.

In flightctl mode, by contrast, the flightctl control plane (`margo-flightctl-*`) runs on the host, and each device gets the flightctl agent. Devices have no Margo management client. Instead, the Gateway's flightctl adapter builds the device capabilities (Profile) and the deployment status (Deployment Status) from flightctl's state. The OTEL collector on the device starts as a flightctl compose app, and the device owner's settings are added to the agent. The device simulator does not run.

The installed mode is recorded in `.state/mode`. To switch modes, run `deploy/uninstall.sh` first (see the [command reference](cli-commands.en.md#deployuninstallsh)).

## Networks and ports

The parts are connected through three networks. They are separated so that internal traffic between containers is kept apart from traffic coming in from the edge VMs.

- `margo-net` is a podman network (`10.89.150.0/24`). The control plane containers talk to each other here.
- `margo-edge` is a libvirt NAT network (bridge `virbr-margo`). The host side has the address `192.168.150.1/24`, the DHCP range is `.100`–`.199`, and the domain is `edge.margo.demo`. The edge VMs connect here.
- `margo-edge-direct` is a podman unmanaged bridge (`/etc/containers/networks/margo-edge-direct.json`). It holds the fixed address `192.168.150.2`, dedicated to Margo's Workload Management API, and connects directly to the bridge `virbr-margo`.

The Workload Management API gets its own address so that traffic from devices to `:443` can be delivered without relying on the host's own port `443`. On a shared host, other software may already be using port `443`. `deploy/10-networks.sh` opens `7443`, `3443`, `443`, `9443`, `5050`, and `4318` in firewalld's `libvirt` zone.

The table below summarizes the ports published on the host. "Bind" is the address the port listens on, and the value in parentheses is the port inside the container. The last column shows which mode uses the port.

| Port | Bind | Container | Purpose | Mode |
|---|---|---|---|---|
| `443` | `192.168.150.2` | `margo-gateway` | Margo Workload Management API (mutual TLS, TLS 1.3) | Both |
| `9443` | `0.0.0.0` | `margo-gateway` | Certificate issuing service (Margo Identity Service): discovery, trust bundle, enrollment for identity certificates (SPIFFE Verifiable Identity Document) | Both |
| `8480` | `127.0.0.1` | `margo-gateway` (`:8080`) | Northbound REST `/wfm/v1/*` | Both |
| `8800` | `0.0.0.0` | `margo-ui` (`:8080`) | UI | Both |
| `5050` | `0.0.0.0` | `margo-registry` (`:5000`) | OCI registry (HTTPS) | Both |
| `4318` | `0.0.0.0` | `margo-otel-central` | Central OTLP/HTTP | Both |
| `9095` | `127.0.0.1` | `margo-prometheus` (`:9090`) | Prometheus | Both |
| `3443` | `0.0.0.0` | `margo-flightctl-api` | flightctl user API | flightctl |
| `7443` | `0.0.0.0` | `margo-flightctl-api` | For the flightctl agent (mutual TLS) | flightctl |

Ports that are not published (such as `8443` and `8090` on `margo-gateway`, and `8099` on `margo-device-sim`) are described in the next section along with their containers.

## Control plane containers

Every container on the host is started with rootful podman and `--restart=always`, and is connected to `margo-net`. This section walks through what each container is for, starting with the Gateway.

### margo-gateway

The Gateway is the core of Margo's management server. On its north side, it provides the Workload Management API for devices and the certificate issuing service, which is the entry point for enrollment. In flightctl mode, it drives flightctl on its south side, and the flightctl adapter (`src/internal/gateway/adapter.go`) plays the role of each device's management client (Workload Fleet Manager Client).

The image is `localhost/margo/gateway:1.0.0`, built from UBI 9 minimal by `images/gateway/Containerfile`. It connects to two networks: `margo-net` and `margo-edge-direct` (`ip=192.168.150.2`). It runs in both modes.

The Gateway's memory lives in `.state/margo/data` on the host. This is mounted at `/data` in the container and holds `state.json`, `pki/`, and `blobs/`. As a result, enrolled devices and certificates survive when you recreate the container.

Inside the container, the Gateway opens five endpoints (`Run` in `src/internal/gateway/server.go`):

- `443` is Margo's Workload Management API (mutual TLS, TLS 1.3). It is published as `192.168.150.2:443` on `margo-edge-direct`.
- `8443` is also Margo's Workload Management API, with the same handlers as `443`. It is not published; the conformance checks, the API playground, and the device simulator use it.
- `9443` is the certificate issuing service (discovery document, SPIFFE trust bundle, enrollment for identity certificates). It is published on the host as `0.0.0.0:9443`.
- `8080` is the northbound REST API `/wfm/v1/*` for the UI. It is published on the host as `127.0.0.1:8480`.
- `8090` is the OIDC issuer `http://margo-gateway:8090/oidc`. It is used for flightctl authentication, only inside `margo-net`.

Some mounts depend on the mode. In standalone mode, the host's `.state/vms/id_ed25519` is mounted read-only at `/ssh/id_ed25519` for the UI's terminal feature. In flightctl mode, flightctl's CA (`.state/flightctl/pki/ca.crt`) is mounted at `/flightctl/ca.crt`.

### margo-ui

The UI provides the application catalog screens. It is built with the Red Hat Design System and served by nginx. The image is `localhost/margo/ui:1.0.0` (`images/ui/Containerfile`, `ubi9/nginx-124`). It maps the host's `8800` to the container's `8080` and connects to `margo-net`. It runs in both modes.

The UI holds no data of its own. nginx proxies `/wfm/` to `http://margo-gateway:8080` and proxies `/wfm/v1/clients/{id}/console` as a WebSocket (`ui/nginx.conf`). The screens read `mode` from `GET /wfm/v1/info` and adapt their display to the mode.

### margo-registry

The registry is an OCI registry that serves as both the Application Registry and the Component Registry (see [Application Registry](https://docs.margo.org/specification/applications/application-registry/#overview-of-api-endpoints) in the specification). Devices fetch components from here when installing apps.

The image is `docker.io/library/registry:2`. It maps the host's `5050` to the container's `5000` and serves over HTTPS. For TLS it uses `tls-server.crt` and `tls-server.key`, issued by the infrastructure CA, and it stores data in `.state/margo/registry`. It starts with `REGISTRY_STORAGE_DELETE_ENABLED=true`, so images can also be deleted. It runs in both modes.

Its contents fall into three broad groups. The first is platform components: the management client image `margo/platform/margo-wfm-client:1.0.0` (used in standalone mode), the OTEL collector `margo/platform/otel-collector:0.115.1` (a copy of `otel/opentelemetry-collector-contrib:0.115.1`), and the Helm chart for the Kubernetes device collector `margo/platform/charts/margo-otel-k8s` (`0.1.1`).

The second is app components: the sample workload images `margo/images/demo-app:1.0.0` and `margo/images/redis:7`, the Margo Compose Archive components `margo/components/*`, and the Helm chart `margo/charts/line-monitor`. The third is the application packages `margo/apps/*`, of which there are three: `hello-world`, `line-monitor`, and `vision-inspector`.

### margo-otel-central

The central collector receives OTLP from devices whose end user has allowed sending telemetry. Telemetry from devices without that permission never reaches it.

The image is `docker.io/otel/opentelemetry-collector-contrib:0.115.1`. Only the host's `4318` (OTLP/HTTP) is published; `4317` (gRPC) and `8889` (Prometheus exporter) are not. Its configuration is `.state/margo/otel/config.yaml`. It runs in both modes.

### margo-prometheus

Prometheus collects and stores the metrics the central collector receives. It scrapes `margo-otel-central:8889` every 15 seconds, configured in `.state/margo/prometheus/prometheus.yml`.

The image is `docker.io/prom/prometheus:v2.55.1`. It maps the host's `127.0.0.1:9095` to the container's `9090`. It runs in both modes.

### margo-device-sim

The device simulator runs simulated devices. It lets you try out a fleet (a collection of devices) with many devices without adding VMs. It runs only in standalone mode; in flightctl mode, `30-margo.sh` removes the container.

Each simulated device performs zero-touch onboarding with its own factory certificate (Initial Device Identifier, the certificate the manufacturer installs at the factory). After that, it uses the certificate issuing service and the Workload Management API (mutual TLS) just like a real Margo management client. It does not run containers or apps, however; it only simulates installation (see [Managing fleets](../using/managing-fleets.en.md#device-simulator)).

The image is the same as the Gateway's, `localhost/margo/gateway:1.0.0`, started with `--entrypoint /usr/local/bin/margo-device-sim`. It connects to the certificate issuing service at `https://margo-gateway:9443` and to the Workload Management API at `https://margo-gateway:8443`. No ports are published. The control API is at the container's `:8099`, and the Gateway uses it from inside `margo-net` as `http://margo-device-sim:8099`.

The simulated devices' memory is kept by mounting the host's `.state/margo/sim` at `/state`. It holds the simulated manufacturer's CA and, for each simulated device, its factory certificate, identity certificate, and state. When the container restarts, it starts again the simulated devices that remain there. The environment variable is `POLL_SECONDS=10` (see the [configuration reference](configuration.en.md#device-simulator-environment-variables)).

The simulated manufacturer is named "Kestrel Edge Systems (simulated)", and the simulated devices' model is `KE-100 Edge Node`.

## flightctl control plane (flightctl mode only)

In flightctl mode, the flightctl control plane is added south of the Gateway. `deploy/20-flightctl.sh` starts the upstream images without modifying them. The tag is `FCTL_TAG=1.5.0-main-120-g21e74d5bb`, and the registry is `quay.io/flightctl`. Configuration and secrets are kept in `.state/flightctl/`.

At the center is `margo-flightctl-api` (`quay.io/flightctl/flightctl-api-el9:<FCTL_TAG>`). It provides the user API on the host's `3443` and mutual TLS for agents on `7443`. The Gateway calls the REST API on `3443` with a JWT, and the flightctl agents on the devices connect to `7443` over mutual TLS.

Behind the API, three background processes run:

- `margo-flightctl-worker` (`quay.io/flightctl/flightctl-worker-el9:<FCTL_TAG>`). Its CA bundle is replaced so that it trusts the Margo registry's CA.
- `margo-flightctl-delta-worker` (`quay.io/flightctl/flightctl-delta-worker-el9:<FCTL_TAG>`). In flightctl 1.5, it is required for rendering standalone devices.
- `margo-flightctl-periodic` (`quay.io/flightctl/flightctl-periodic-el9:<FCTL_TAG>`).

The API and these processes share two data stores: PostgreSQL `margo-flightctl-db` (`quay.io/sclorg/postgresql-16-c9s:20250214`, volume `margo-flightctl-db`) and a password-protected valkey `margo-flightctl-kv` (`quay.io/sclorg/valkey-8-c10s:20260121`). In addition, db-setup (`quay.io/flightctl/flightctl-db-setup-el9:<FCTL_TAG>`) runs once at startup, creates the DB user, runs the migrations, and exits.

Authentication is simple. The flightctl API trusts the Gateway's OIDC issuer (`http://margo-gateway:8090/oidc`) and grants the `flightctl-admin` role to every user who holds a token.

## Edge VMs

The edge VMs stand in for edge devices placed in factories and on site. `deploy/50-edge-vms.sh` creates them with libvirt (KVM). VM names are prefixed with `margo-`, and the SSH user is `margo`.

The table below lists the specifications of the four VMs. `deploy/10-networks.sh` assigns IP addresses through fixed DHCP reservations, so each MAC and IP pair is always the same.

| VM | OS | Memory / vCPU | MAC | IP | Role | Kubernetes |
|---|---|---|---|---|---|---|
| `margo-edge-01` | Fedora 44 Cloud | 3072 MB / 2 | `52:54:00:15:00:11` | `192.168.150.11` | device | None |
| `margo-edge-02` | CentOS Stream 9 | 8192 MB / 4 | `52:54:00:15:00:12` | `192.168.150.12` | device | MicroShift |
| `margo-gw-01` | Fedora 44 Cloud | 3072 MB / 2 | `52:54:00:15:00:21` | `192.168.150.21` | gateway (see-thru) | None |
| `margo-edge-03` | Fedora 44 Cloud | 2048 MB / 2 | `52:54:00:15:00:13` | `192.168.150.13` | device (zero-touch onboarding) | None |

`edge-03` is handled differently from the others. `deploy/up.sh` does not create it; it is created only when you run `deploy/70-ztp-device.sh` (`MARGO_ZTP_VMS`).

### Preparation common to all VMs

Every VM gets a 30 GB qcow2 disk in `/var/lib/libvirt/images/margo/`. The packages `podman`, `podman-compose`, and `jq` are installed, and `podman.socket` is enabled.

The infrastructure CA is also placed in `/etc/pki/ca-trust/source/anchors/margo-infra-ca.crt` so that the system trusts it. This lets the device correctly verify the TLS server certificates of the registry and the Gateway.

### Per-VM preparation

`edge-02` is the VM that reproduces a Kubernetes device. It gets MicroShift (the upstream RPM from `microshift-io`, pinned by `MICROSHIFT_TAG`), `lvm2`, `cri-tools`, `kubectl` v1.33.4, and `helm` v3.16.4. `30000-32767/tcp` and `8000-9999/tcp` are opened in firewalld's `public` zone. An overlay that changes kindnet's Pod subnet to `10.42.0.0/16` is also placed in `/etc/microshift/manifests.d/010-margo-kindnet-pod-subnet/`.

`edge-03` reproduces a device fresh from the factory. cloud-init places a first-boot script (`/usr/local/sbin/margo-firstboot.sh`, whose contents are `.state/vms/edge-03-firstboot.sh`), which runs at the end of preparation. The script installs the manufacturer's factory certificate (`/etc/margo/idevid/`) and the software image shared by all devices (the Margo management client and the OTEL collector). From there, the client performs zero-touch onboarding on its own (see [Adding a device with zero-touch onboarding](../using/zero-touch-onboarding.en.md)).

In standalone mode, `gw-01` works as a Margo see-thru gateway and has virtual child devices (by default `sensor-a` and `sensor-b`). Workloads for child devices run as containers on `gw-01`. In flightctl mode, the see-thru gateway is not available, and `gw-01` is treated as a single device with the role `device`, because child devices require the Margo management client. For the idea behind see-thru gateways, see [See-thru gateways](https://docs.margo.org/specification/margo-management-interface/profiles/#see-thru-gateways) in the specification.

## Container devices

Container devices are devices added through zero-touch onboarding. Whereas the default devices are virtual machines, these start a bootc operating system image as a podman container. `deploy/up.sh` does not create them; they exist only when added from the UI or with `deploy/container-devices.sh add` ([Trying it with container devices](../using/zero-touch-onboarding.en.md#trying-it-with-container-devices)).

The image `localhost/margo/device:1.0.0` is built from `images/device/Containerfile`. It is based on `quay.io/fedora/fedora-bootc:44` and adds podman-compose and the flightctl agent. Inside the container, services that assume a boot disk, such as network management (NetworkManager) and automatic OS updates, are disabled. The image holds nothing device-specific: the first-boot service `margo-factory.service` applies what the factory's role put at `/usr/lib/margo-factory`.

The containers are named `margo-ztp-NN` and run in privileged mode with `--systemd=always`. They are on the network `margo-edge-direct` with addresses `192.168.150.31` to `40`. The storage of the podman inside the device lives in the volume `margo-ztp-NN-storage`. Memory is limited to 2 GB per device.

What runs inside the device is the same as on the VM devices: the Margo management client and the OTEL collector in standalone mode, and the flightctl agent in flightctl mode. There is no Kubernetes, so Compose is the only deployment method.

## Services on devices

What runs inside a device differs greatly by mode. The diagram below shows, side by side, who installs workloads and how telemetry flows in each mode.

```mermaid
flowchart TB
  subgraph sa["Device in standalone mode"]
    q1["margo-wfm-client<br/>(Quadlet)"] -->|"podman-compose / helm"| wl1["Workloads"]
    q2["margo-otel-collector<br/>(Quadlet)"]
    wl1 -->|"OTLP"| q2
  end
  subgraph fc["Device in flightctl mode"]
    ag["flightctl-agent"] -->|"compose / Helm apps"| wl2["Workloads"]
    ag --> oc2["margo-otel-collector<br/>(compose app)"]
    wl2 -->|"OTLP"| oc2
  end
```

In standalone mode, the Margo management client installs workloads; in flightctl mode, the agent takes on that role. In both, workloads send telemetry over OTLP to the OTEL collector on the device.

### Margo management client (standalone mode only)

The management client is the device-side worker that receives deployment instructions from the Gateway and installs workloads. It starts as the Quadlet `/etc/containers/systemd/margo-wfm-client.container`, and its service name is `margo-wfm-client.service`.

The image is `192.168.150.1:5050/margo/platform/margo-wfm-client:1.0.0`, with `Pull=newer`. It uses the host network and runs privileged. The client installs workloads itself: Compose with `podman-compose`, and Helm with `helm`. The device requirements are described in [Workload Target Requirements](https://github.com/margo/deployment-specification-compose/blob/pre-draft/specification/margo-workload-targets/workload-target-requirements.md) in the specification.

The client image (`images/client/Containerfile`) is based on Fedora minimal 44. It includes `podman-remote`, `podman-compose`, `kubectl` v1.31.4, and `helm` v3.16.4.

In flightctl mode, the Margo management client is not installed on devices. The Gateway's flightctl adapter builds the Profile and the Deployment Status from flightctl's state (see the [flightctl adapter design proposal](../../developer/enhancements/mep-002-flightctl-adapter.en.md)).

### OTEL collector

The OTEL collector on the device is the entry point that receives workload telemetry. In both modes, the image is `192.168.150.1:5050/margo/platform/otel-collector:0.115.1`. It accepts `4317` (gRPC) and `4318` (HTTP) on the host network.

What differs is how it starts and where its configuration file lives. In standalone mode, it starts as the Quadlet `/etc/containers/systemd/margo-otel-collector.container`, and its configuration is `/var/lib/margo/otel/otel-collector.yaml`. In flightctl mode, it starts as the compose app `margo-otel-collector`, with the same image pinned by digest, and its configuration is `/etc/margo/otel-collector.yaml`.

### Kubernetes collector (edge-02 only)

On Kubernetes devices, the collector also runs the Kubernetes way. The Helm chart `margo-otel-k8s` (`platform/charts/margo-otel-k8s`, version `0.1.1`) is installed into the namespace `margo-observability`. In standalone mode, the client runs `helm upgrade --install`; in flightctl mode, it is installed as a flightctl Helm app.

There is also a mechanism that spares workloads from configuring the destination. A `MutatingAdmissionPolicy` injects the OTLP endpoint into Pods in namespaces whose names start with `margo-`.

### flightctl agent (flightctl mode only)

In flightctl mode, this agent is the only thing that installs Margo workloads on the device. `flightctl-agent-1.5.0~main~120~g21e74d5bb` is installed from the COPR `@redhat-et/flightctl-dev`. The enrollment configuration `/etc/flightctl/config.yaml` is fetched from the Gateway's `GET /wfm/v1/provisioning/agent-config`.

The Gateway builds the Margo Profile from the values the agent reports. As is, though, those values are not enough for the Profile. So `deploy/50-edge-vms.sh` places the following three files as the device owner's settings (without changing flightctl's source):

- `/etc/flightctl/conf.d/50-margo-system-info.yaml` is the list of system information the agent reports (`cpuCores`, `cpuProcessors`, `cpuModel`, `memoryTotalKb`, `biosVendor`, `productName`, `productSerial`, `netIpDefault`, and so on).
- `/usr/lib/flightctl/custom-info.d/margoStorageAvailableGiB` is a script that reports the free space of `/var` (GiB).
- `/usr/lib/flightctl/custom-info.d/margoMemoryAvailableGiB` is a script that reports the available memory (GiB, `MemAvailable` from `/proc/meminfo`).

These files are placed when the device is prepared, and are added later to VMs that are already enrolled. `deploy/uninstall.sh` removes them.

## Sample workloads

Finally, here is what is inside the apps the demo distributes.

`margo-demo-app` is a web app that displays the Margo parameters it receives. The image is `localhost/margo/demo-app:1.0.0`, based on UBI 9 micro, and it runs on port `8080` as UID 1001. It has `/healthz` and sends metrics over OTLP.

Redis is Line Monitor's cache. The image is `docker.io/library/redis:7-alpine`, and it is stored in and distributed from the registry as `margo/images/redis:7`.
