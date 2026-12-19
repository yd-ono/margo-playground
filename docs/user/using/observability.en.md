[日本語](observability.md) | **English**

# Observability

This document explains how to allow a device to export its metrics to the central collector and how to check the graphs on the "Observability" page.

In the Margo specification, the user decides whether a device's data may leave the device ([Exporting Observability Data](https://docs.margo.org/specification/observability/collecting-workload-observability-data/#exporting-observability-data)).
Factory devices hold information that their owners may not want to share. That is why this demo, too, sends nothing anywhere by default.

When you finish reading, you will be able to allow export per device and check CPU, memory and app metrics on screen.
How the stack is put together and where its configuration lives are explained in [Configuring the observability stack](../installing/configuring-observability.en.md).

## How the data flows

First, look at where metrics are produced and where they go.
The following diagram shows the flow from the collector inside the device to the graphs on the screen.

```mermaid
flowchart LR
  subgraph DEV["Device"]
    app["App<br/>(sends via OTLP)"] --> col["OTEL collector"]
    host["Host and container measurements<br/>(hostmetrics, podman_stats)"] --> col
  end
  col -- "Default: not sent (nop)" --> x(["Sent nowhere"])
  col -- "Export turned on<br/>(otlphttp/wfm)" --> cc["Central collector"]
  cc --> prom[("Prometheus<br/>127.0.0.1:9095")]
  prom --> ui["Graphs on the<br/>Observability page"]
```

As the diagram shows, the collector has two exits. By default it is connected to the "sent nowhere" side, and data flows to the central collector only when you turn on "Export".

Apps do not need to care where they send data.
The collector's address is passed to apps automatically through environment variables, and apps simply send to it ([Connecting to the OpenTelemetry Collector](https://docs.margo.org/specification/observability/collecting-workload-observability-data/#connecting-to-the-opentelemetry-collector)).

## Allowing export

You allow export per device. Follow these steps.

1. On the "Observability" page, under "Export settings", turn on "Export" for each device.

   You can also switch it in the same way from "Export observability data" on the "Observability" tab of the device details.

2. The management server rewrites that device's collector configuration and delivers it to the device.

   What it rewrites is the exporter, which changes from `nop` to the central collector (`otlphttp/wfm`).
   How the configuration is delivered depends on the mode.

   In standalone mode, the device's client receives the new configuration through the vendor extension `client-config`.
   The client rewrites the configuration file and restarts the collector. On Kubernetes devices, it also updates the in-cluster collector (`margo-otel-k8s`) with `helm upgrade`.

   In flightctl mode, the Gateway writes the collector's configuration file into the flightctl device configuration, and the flightctl agent places it on the device.

3. After 1 to 2 minutes, data appears in the graphs.

   If no data appears after a while, see the observability section of [Troubleshooting](troubleshooting.en.md).

The screen below is the top of the "Observability" page.

![The Observability page, with the export settings and an Export switch numbered](../../images/screens/en/observability.png)

- ① "Export settings". For each device, it shows the running collectors and the collector information the device reported.
- ② The "Export" switch. Only the data of devices with the switch on is sent to the center and shown in the graphs below.

To allow export through the API, send the body `{"export": true}` to `POST /wfm/v1/clients/{id}/observability`.

## Data you can see

Once export is allowed, several kinds of metrics are collected, covering the host, containers, apps and more.
The following table lists the kinds and where they come from. Use it as a guide when you search in Prometheus.

| Kind | Main metrics | Source |
|---|---|---|
| Host | CPU utilization, memory used, load, file systems, network | `hostmetrics` |
| Containers | CPU and memory per container | `podman_stats` |
| Apps | `demo_app_http_requests`, `demo_app_uptime_seconds` (sent over OTLP by the sample apps) | The app itself |
| Margo client (standalone) | Remaining certificate lifetime, bundle staleness (`trust_bundle_stale`) and more | Management client |
| Kubernetes (edge-02) | `k8s_*` (cluster, Pods, Deployments), `container_*`, cluster events | `k8s_cluster`, `k8s_events`, `kubeletstats` |

The default telemetry defined by the specification is listed in [Workload Observability Default Telemetry](https://docs.margo.org/specification/observability/collecting-workload-observability-data/#workload-observability-default-telemetry).

On Kubernetes devices, app metrics get labels automatically.
`k8sattributes` adds `k8s_namespace_name`, `k8s_pod_name`, `k8s_deployment_name` and others ([Kubernetes Attributes Processor](https://github.com/margo/deployment-specification-helm/blob/pre-draft/specification/observability/collecting-workload-observability-data.md#kubernetes-attributes-processor)).
This lets you tell which Pod a metric came from.

## Reported collector information

The "Profile otelCollector" section of the page shows whether each device has a collector.
This is the value the device reported in `otelCollector` of the characteristic `x-margo-demo/services` in its Profile.
This characteristic is defined by this Playground. The specification requires an OpenTelemetry collector on every Workload Target that hosts workloads, but it defines no Profile field for reporting it ([Workload Target Requirements](https://docs.margo.org/specification/workload-targets/workload-target-requirements/)).

How the value is determined depends on the mode.
In standalone mode, the device's client decides it by checking whether it can reach the collector.
In flightctl mode, the flightctl adapter decides it based on whether the flightctl app `margo-otel-collector` is Running.

## Using Prometheus directly

To see metrics that are not in the page's graphs, query Prometheus directly.
Prometheus listens on `127.0.0.1:9095` on the host. The following example searches for the sample apps' metrics.

```bash
curl -sG http://127.0.0.1:9095/api/v1/query --data-urlencode 'query={__name__=~"demo_app.*"}' | python3 -m json.tool
```

All metrics are summarized in [Metrics](../references/metrics.en.md).
