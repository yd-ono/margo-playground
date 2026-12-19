[日本語](configuring-observability.md) | **English**

# Configuring the observability stack

This chapter explains how the system that collects device metrics is put together, and where to make changes to its configuration.
It covers three parts: the device collectors, the central collector and Prometheus. It is for readers who want to know how things are assembled behind the scenes, not how to use the screens.

The first thing to understand is that device data leaves the device only when the user allows it to be exported.
This is a rule of the Margo specification ([Exporting Observability Data](https://docs.margo.org/specification/observability/collecting-workload-observability-data/#exporting-observability-data)).
To make sure no data flows out without the device owner knowing, nothing is sent by default.

## Architecture

The observability components are split between the devices and the host.
The following diagram shows where metrics are produced and the path they take to reach the graphs in the UI.

```mermaid
flowchart LR
  subgraph dev["Device"]
    APP["App container / Pod"] -->|"OTLP"| COL["OTEL collector<br/>margo-otel-collector"]
    HOST["hostmetrics / podman_stats"] --> COL
    K8S["In-cluster collector<br/>margo-otel-k8s (Kubernetes only)"]
  end
  COL -.->|"Only when export is allowed<br/>OTLP/HTTP"| CEN["Central collector<br/>margo-otel-central :4318"]
  K8S -.-> CEN
  CEN -->|":8889"| PROM["Prometheus<br/>margo-prometheus 127.0.0.1:9095"]
  PROM --> UI["UI observability page"]
```

The dotted arrows are the parts that flow only when export is allowed.
Data is always being collected inside the device, but only the data from devices you have allowed reaches the host.

The following table lists the components in the diagram. Use it to check image versions.

| Component | Location | Image | Role |
|---|---|---|---|
| Device OTEL collector | Each device (Quadlet `margo-otel-collector`) | `192.168.150.1:5050/margo/platform/otel-collector:0.115.1` | Receives OTLP (4317/4318), host metrics, container statistics |
| In-cluster collector | Kubernetes devices (namespace `margo-observability`) | Same as above (Helm chart `margo-otel-k8s`) | Cluster, cluster events, kubelet statistics, Pod metadata |
| Central collector | Host (`margo-otel-central`) | `docker.io/otel/opentelemetry-collector-contrib:0.115.1` | Receives the data sent to it and exposes it in Prometheus format |
| Prometheus | Host (`margo-prometheus`) | `docker.io/prom/prometheus:v2.55.1` | Stores and queries metrics. Used by the graphs in the UI |

The central collector and Prometheus on the host are started by `deploy/30-margo.sh`.
Their configuration files are created at `.state/margo/otel/config.yaml` and `.state/margo/prometheus/prometheus.yml`.

## Device collector configuration

The device collector's configuration (`/var/lib/margo/otel/otel-collector.yaml`) is generated per device by the management server (Workload Fleet Manager).
The management server generates it so that export permission can be switched on and off for each device.

The configuration has three stages: receivers, processors and the exporter.

The receivers accept `otlp` from apps (gRPC 4317, HTTP 4318).
In addition, `hostmetrics` collects CPU, memory, load, file system and network metrics every 30 seconds, and `podman_stats` collects container statistics.
Host metrics are something the core specification requires of every Workload Target ([General](https://docs.margo.org/specification/observability/collecting-workload-observability-data/#general)).
Container statistics are something the Compose deployment technology specification requires ([Compose Platform Observability Requirements](https://github.com/margo/deployment-specification-compose/blob/pre-draft/specification/observability/collecting-workload-observability-data.md#compose-platform-observability-requirements)).

The processors add the `margo.device.id` attribute with `resource` and group data with `batch`.
Thanks to this attribute, you can still tell which device the data came from after it has been gathered centrally.

The exporter is `nop` by default. In other words, data is sent nowhere.
When you allow export, the exporter changes to `otlphttp/wfm` (the central collector, `http://192.168.150.1:4318`).

### How the configuration is delivered

How the generated configuration reaches the device depends on the mode.

In standalone mode, the device's management client receives `observability.collectorConfig` through the vendor extension `client-config`.
The client rewrites the file and restarts the collector.

In flightctl mode, there is no Margo client on the device.
Instead, the Gateway delivers the collector's compose app `margo-otel-collector`, `/etc/margo/otel-collector.yaml` and `50-margo-otel.conf` as flightctl device configuration.
Only these device-owner components are delivered through flightctl; the Margo client is not.

## Injecting the endpoint into apps

For an app to send metrics, it needs to know where the collector is.
But app developers do not know in advance which device their app will run on.

So the specification requires the device owner to pass the OTLP endpoint to every container as environment variables ([Connecting to the OpenTelemetry Collector](https://docs.margo.org/specification/observability/collecting-workload-observability-data/#connecting-to-the-opentelemetry-collector)).
All an app has to do is send to the address in those variables.

On podman (Compose) devices, `/etc/containers/containers.conf.d/50-margo-otel.conf` puts the following variables into every container.

```text
HTTP_OTEL_EXPORTER_OTLP_ENDPOINT=http://host.containers.internal:4318
GRPC_OTEL_EXPORTER_OTLP_ENDPOINT=http://host.containers.internal:4317
OTEL_EXPORTER_OTLP_PROTOCOL=http/protobuf
```

On Kubernetes devices, a MutatingAdmissionPolicy (`otlp-env-injection.yaml` in the chart) is used.
It injects the in-cluster collector `http://otlp.margo-observability.svc:4318` into every container of every Pod in namespaces whose names start with `margo-`.

> On Kubernetes, the injection happens when a Pod is created. Pods that were already running before the collector was installed do not get the variables until they are recreated.

## Kubernetes devices

On Kubernetes devices, you will want to collect not just host statistics but also the state of the cluster and its Pods.
That is what the Helm chart `platform/charts/margo-otel-k8s` is for. It is installed on Kubernetes devices as one of the device owner's platform components (for the specification's requirements, see [Kubernetes Platform Observability Requirements](https://github.com/margo/deployment-specification-helm/blob/pre-draft/specification/observability/collecting-workload-observability-data.md#kubernetes-platform-observability-requirements)).

The chart is published to the registry as `oci://192.168.150.1:5050/margo/platform/charts/margo-otel-k8s:0.1.1`.
The following table lists the values the chart accepts.

| Value | Meaning |
|---|---|
| `image` | The collector image |
| `config` | The collector configuration generated by the management server (including the exporter) |
| `revision` | The configuration version. When it changes, the Deployment is updated |
| `deviceId` | The device ID |
| `workloadNamespacePrefix` | The prefix of namespaces that get the OTLP variables injected (default `margo-`) |

How the chart is installed also depends on the mode.
In standalone mode, the device's client runs `helm upgrade --install margo-otel-k8s`.
In flightctl mode, the Gateway delivers it as the flightctl Helm app `margo-otel-k8s`.

## Allowing export

You switch export permission per device on the "Observability" page of the UI. Through the API, use `POST /wfm/v1/clients/{id}/observability`.
The following diagram shows what happens between turning on the switch and metrics arriving at the central collector.

```mermaid
sequenceDiagram
  participant U as "User (UI)"
  participant GW as Gateway
  participant D as Device
  participant C as Central collector
  U->>GW: Allow export (POST /wfm/v1/clients/{id}/observability)
  GW->>GW: Generate a configuration with the exporter changed from nop to otlphttp/wfm
  GW-->>D: New collector configuration<br/>(standalone: client-config, flightctl: device configuration)
  D->>D: Restart the collector
  D->>C: Send metrics (OTLP/HTTP)
```

The Gateway does not push the configuration directly onto the device. It prepares the new configuration, and the device picks it up and restarts its collector.

For the on-screen operations and how to read the graphs, see [Observability](../using/observability.en.md).
