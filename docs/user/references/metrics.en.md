[日本語](metrics.md) | **English**

# Metrics reference

This chapter explains where device metrics originate and the path they take to the UI's dashboards. It is for readers who want to know where the numbers on the dashboards come from, or who want to query Prometheus themselves.

By the end, you will know the names and meanings of the metrics emitted by the management client (Workload Fleet Manager Client) and the sample app. You will also be able to trace the path from the OpenTelemetry (OTEL) collector on the device, through the central OTLP collector (`:4318`), to Prometheus (`:9095`).

## The underlying principle

Margo's observability rests on one important principle: the end user decides whether a device's data is sent outside (see [Exporting Observability Data](https://docs.margo.org/specification/observability/collecting-workload-observability-data/#exporting-observability-data) in the specification). This rule exists so that factory data is never taken out without permission.

So in this demo too, data is not sent to the center by default. Data reaches the center only when the end user has allowed sending for that device (`{"export": true}` with `POST /wfm/v1/clients/{id}/observability`).

The device's collector is positioned as a platform component of the device owner. The Gateway creates and distributes its configuration. The Gateway itself emits no metrics; it only proxies queries to Prometheus. The collection requirements are described in [Collecting Workload Observability Data](https://docs.margo.org/specification/observability/collecting-workload-observability-data/#container-platform-observability-requirements) in the specification.

## The overall flow

The diagram below shows the path metrics take from the moment they are produced on a device until they are displayed in the UI.

```mermaid
flowchart LR
  subgraph dev["Device"]
    cli["Management client<br/>(standalone)"]
    app["Workloads"]
    hm["hostmetrics<br/>podman_stats"]
    col["Device OTEL collector<br/>:4317 / :4318"]
    cli -->|"OTLP/HTTP (JSON)<br/>127.0.0.1:4318"| col
    app -->|"OTLP<br/>host.containers.internal:4318"| col
    hm --> col
  end
  subgraph host["Host"]
    central["margo-otel-central<br/>receives on :4318"]
    exp["Prometheus exporter<br/>:8889"]
    prom["margo-prometheus<br/>127.0.0.1:9095"]
    gw["margo-gateway<br/>GET /wfm/v1/metrics"]
    ui["UI dashboards"]
  end
  col -->|"only when sending is allowed<br/>http://192.168.150.1:4318"| central
  central --> exp
  prom -->|"scrapes every 15 seconds<br/>(job: margo-edge)"| exp
  ui --> gw
  gw -->|"proxies PromQL"| prom
```

The path is easiest to understand in four stages. First, the management client and the sample app emit metrics. Next, the device's OTEL collector (on Kubernetes, the Kubernetes collector) gathers them. If sending is allowed, the central collector receives them. Finally, Prometheus stores them, and the Gateway proxies queries.

The sections of this chapter follow roughly the same order.

## Management client metrics

The management client also reports on itself as metrics. This corresponds to the [management client observability requirements](https://docs.margo.org/specification/observability/collecting-workload-observability-data/#workload-fleet-management-client-observability-requirements) in the specification.

In standalone mode, the management client sends its own metrics every 30 seconds. They go to `/v1/metrics` on `otlpEndpoint` in `client.yaml` (`http://127.0.0.1:4318`), in OTLP/HTTP (JSON) format (`src/internal/client/metrics.go`). Devices in flightctl mode have no management client, so these metrics do not exist there.

There are two resource attributes: `service.name` is `margo-wfm-client`, and `margo.client.id` is the client ID.

Metric names take the form `margo.wfm_client.<key>`. The table below lists the meaning of each key. Keys ending in `_total` are monotonically increasing cumulative sums (sum); the others are gauges.

| Key | Type | Contents |
|---|---|---|
| `polls_total` | Cumulative sum | Number of State Manifest fetches |
| `errors_total` | Cumulative sum | Number of communication errors with the management server and rejected status reports |
| `manifest_version` | Gauge | The adopted `manifestVersion` |
| `deployments_pending`, `deployments_installing`, `deployments_installed`, `deployments_failed`, `deployments_removing`, `deployments_removed` | Gauge | Number of deployments in each state |
| `downtime` | Gauge | 1 during a downtime period |
| `svid_enrolled` | Gauge | 1 in enrolled mode, 0 in installed mode |
| `svid_expiry_seconds` | Gauge | Seconds until the identity certificate expires (enrolled mode) |
| `enrollments_total` | Cumulative sum | Number of successful identity certificate acquisitions and renewals |
| `enrollment_failures_total` | Cumulative sum | Number of times the enrollment endpoint rejected a request |
| `trust_bundle_sequence` | Gauge | `spiffe_sequence` of the accepted trust bundle |
| `trust_bundle_anchors` | Gauge | Number of anchors in the trust bundle |
| `trust_bundle_age_seconds` | Gauge | Seconds since the trust bundle was last accepted |
| `trust_bundle_stale` | Gauge | 1 if the bundle has not been refreshed for longer than `bundleStaleThresholdSeconds` |

Each value is sent only from the time it is first set. For example, in installed mode, `svid_expiry_seconds` is not sent.

Simulated devices of the device simulator (`margo-device-sim`) do not send metrics.

## Sample app (margo-demo-app) metrics

The sample app is an example of a workload emitting metrics. It does not decide its destination itself; it receives it through environment variables.

If `HTTP_OTEL_EXPORTER_OTLP_ENDPOINT` (or, failing that, `OTEL_EXPORTER_OTLP_ENDPOINT`) is passed, the app sends to `/v1/metrics` every 15 seconds over OTLP/HTTP (JSON). If neither is set, it sends nothing (`src/cmd/margo-demo-app/main.go`).

There are three resource attributes. `service.name` is the value of `OTEL_SERVICE_NAME`, falling back to `MARGO_APPLICATION_ID`, and then to `margo-demo-app`. `margo.deployment.id` is the value of `MARGO_DEPLOYMENT_ID`, and `margo.component` is the value of `MARGO_COMPONENT`.

There are two metrics. `demo_app_http_requests` is the number of HTTP requests received, a monotonically increasing cumulative sum. `demo_app_uptime_seconds` is the number of seconds since startup, a gauge.

## Gateway

The Gateway emits no metrics of its own. `GET /wfm/v1/metrics` only proxies queries to Prometheus. It is an entry point that spares the UI from connecting to Prometheus directly.

With `query=<PromQL>`, it proxies to `<PROMETHEUS_URL>/api/v1/query?<query as is>`. Adding `range=1` proxies to `<PROMETHEUS_URL>/api/v1/query_range` and returns the last 30 minutes with `step=30`. If Prometheus cannot be reached, it returns `502`.

## Device OTEL collector

The device's OTEL collector is the single point that gathers the metrics, logs, and traces inside the device. The Gateway creates its configuration (`otelConfig` in `src/internal/gateway/translate.go`).

The configuration file is at `/var/lib/margo/otel/otel-collector.yaml` in standalone mode and `/etc/margo/otel-collector.yaml` in flightctl mode. The image is a copy of `otel/opentelemetry-collector-contrib:0.115.1`.

The configuration can be explained in terms of the OTEL collector's four building blocks:

- There are three receivers (the parts that receive data): `otlp` (gRPC `0.0.0.0:4317`, HTTP `0.0.0.0:4318`), `hostmetrics` (every 30 seconds, `root_path: /hostfs`, `cpu`, `memory`, `load`, `filesystem`, `network`), and `podman_stats` (`unix:///run/podman/podman.sock`, every 30 seconds).
- The processors (the parts that transform data) are `resource` (adds `margo.device.id`) and `batch`.
- The exporter (the part that sends data out) is `nop` when sending is not allowed. When it is allowed, it is `otlphttp/wfm` (`endpoint: <CENTRAL_OTLP>`, `tls.insecure: true`).
- The pipelines (how the parts are connected) are: `metrics` is otlp + hostmetrics + podman_stats, and `logs` and `traces` are otlp.

Setting the exporter to `nop` when sending is not allowed is how the principle described earlier is implemented. The data is collected, but sent nowhere.

### When you toggle permission to send

What happens when you toggle permission to send depends on the mode.

In standalone mode, the client rewrites the configuration file and restarts the collector. The collector itself is installed as a Quadlet by the bootstrap script, and its configuration arrives through the client-config extension.

In flightctl mode, the Gateway changes the configuration and `MARGO_CONFIG_REVISION`, and flightctl redistributes them. What is distributed here is only the device owner's platform components: the collector (the compose app `margo-otel-collector`), its configuration file, `50-margo-otel.conf`, and `margo-otel-k8s` on Kubernetes devices.

### Injecting the endpoint into workloads

Environment variables are injected so that workloads can send metrics without knowing the destination (see [Connecting to the OpenTelemetry Collector](https://docs.margo.org/specification/observability/collecting-workload-observability-data/#connecting-to-the-opentelemetry-collector) in the specification). The injection uses `/etc/containers/containers.conf.d/50-margo-otel.conf` and sets these three variables:

- `HTTP_OTEL_EXPORTER_OTLP_ENDPOINT` is `http://host.containers.internal:4318`.
- `GRPC_OTEL_EXPORTER_OTLP_ENDPOINT` is `http://host.containers.internal:4317`.
- `OTEL_EXPORTER_OTLP_PROTOCOL` is `http/protobuf`.

## Kubernetes device collector (edge-02)

On Kubernetes devices, the collector is placed inside the cluster. The Helm chart `margo-otel-k8s` installs it into the namespace `margo-observability` (`otelK8sConfig`). What it collects corresponds to [Kubernetes Platform Observability Requirements](https://github.com/margo/deployment-specification-helm/blob/pre-draft/specification/observability/collecting-workload-observability-data.md#kubernetes-platform-observability-requirements) and [Kubernetes Attributes Processor](https://github.com/margo/deployment-specification-helm/blob/pre-draft/specification/observability/collecting-workload-observability-data.md#kubernetes-attributes-processor) in the specification.

The configuration is built almost the same way as for the device OTEL collector, with the receivers changed for Kubernetes:

- The receivers are `otlp` (4317 / 4318), `k8s_cluster`, `k8s_events`, and `kubeletstats` (service account authentication, `https://${K8S_NODE_IP}:10250`).
- The processors are `k8sattributes`, `resource` (`margo.device.id`), and `batch`.
- The exporters are the same as for the device collector (`nop` or `otlphttp/wfm`).
- The pipelines are: `metrics` is otlp + k8s_cluster + kubeletstats, `logs` is otlp + k8s_events, and `traces` is otlp.

Endpoint injection uses a `MutatingAdmissionPolicy`. It injects the same three environment variables into Pods in namespaces whose names start with `margo-`. The values point to `http://otlp.margo-observability.svc:4318` (`:4317` for gRPC).

## Central collector (margo-otel-central)

The central collector is the host-side entry point that receives data from devices allowed to send. It converts the metrics it receives into a form Prometheus can read and exposes them.

- The receiver is `otlp` (HTTP `0.0.0.0:4318`, gRPC `0.0.0.0:4317`). Only `4318` is published on the host.
- The processor is `batch`.
- The exporters are `prometheus` (`0.0.0.0:8889`, `resource_to_telemetry_conversion: enabled`) and `debug` (`verbosity: basic`).
- In the pipelines, `metrics` flows to prometheus, and `logs` and `traces` flow to debug. debug only writes to the container's log; nothing is stored.

`resource_to_telemetry_conversion` turns resource attributes into Prometheus labels. For example, `margo.device.id` becomes `margo_device_id`, and `service.name` becomes `service_name`. You can use these labels to filter by device or by app.

## Prometheus (margo-prometheus)

Prometheus stores the central collector's metrics as time series. It is reached at `http://127.0.0.1:9095` and listens only on the host's loopback. It scrapes `margo-otel-central:8889` every 15 seconds as `job_name: margo-edge`. The version is `prom/prometheus:v2.55.1`.

The UI's dashboards use queries like the following (from `ui/src/pages/`). Use them as examples of metric names and label usage in Prometheus, and as a starting point for your own queries.

| Purpose | PromQL |
|---|---|
| CPU usage | `100 * (1 - sum by (margo_device_id) (rate(system_cpu_time_seconds_total{state="idle"}[2m])) / sum by (margo_device_id) (rate(system_cpu_time_seconds_total[2m])))` |
| Memory usage (MiB) | `sum by (margo_device_id) (system_memory_usage_bytes{state="used"}) / 1024 / 1024` |
| Sample app request rate | `sum by (margo_device_id, service_name) (rate(demo_app_http_requests_total[2m]))` |
| Identity certificate time remaining (hours) | `max by (margo_device_id) (margo_wfm_client_svid_expiry_seconds) / 3600` |
| Number of containers | `count by (margo_device_id) (container_cpu_usage_total or container_memory_usage_total_bytes)` |
| Number of running Pods | `count by (margo_device_id) (k8s_pod_phase == 2)` |
