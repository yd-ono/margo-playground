**日本語** | [English](metrics.en.md)

# メトリクスリファレンス

この章では、デバイスのメトリクスがどこで生まれ、どこを通って UI のダッシュボードに届くかを説明します。ダッシュボードの数字の出どころを知りたい人や、Prometheus に自分で問い合わせたい人に向けた章です。

読み終えると、管理クライアント（Workload Fleet Manager Client）とサンプルアプリが出すメトリクスの名前と意味がわかります。デバイス上の OpenTelemetry（OTEL）コレクターから、中央の OTLP コレクター（`:4318`）、Prometheus（`:9095`）までの経路も追えるようになります。

## 前提となる考え方

Margo の可観測性には、大事な前提が 1 つあります。デバイスのデータを外に送るかどうかは、エンドユーザーが決める、ということです（仕様の [Exporting Observability Data](https://docs.margo.org/specification/observability/collecting-workload-observability-data/#exporting-observability-data)）。工場のデータを勝手に持ち出さないための決まりです。

そのためこのデモでも、既定ではデータを中央に送りません。エンドユーザーがそのデバイスの送信を許可したとき（`POST /wfm/v1/clients/{id}/observability` で `{"export": true}`）だけ、データが中央に届きます。

デバイスのコレクターは、デバイス所有者のプラットフォーム部品という位置付けです。Gateway が設定を作って配ります。Gateway 自身はメトリクスを出さず、Prometheus への問い合わせを中継するだけです。収集の要件は、仕様の [Collecting Workload Observability Data](https://docs.margo.org/specification/observability/collecting-workload-observability-data/#container-platform-observability-requirements) にあります。

## 全体の流れ

次の図は、メトリクスがデバイスで生まれてから UI に表示されるまでの経路です。

```mermaid
flowchart LR
  subgraph dev["デバイス"]
    cli["管理クライアント<br/>（standalone）"]
    app["ワークロード"]
    hm["hostmetrics<br/>podman_stats"]
    col["デバイスの OTEL コレクター<br/>:4317 / :4318"]
    cli -->|"OTLP/HTTP（JSON）<br/>127.0.0.1:4318"| col
    app -->|"OTLP<br/>host.containers.internal:4318"| col
    hm --> col
  end
  subgraph host["ホスト"]
    central["margo-otel-central<br/>:4318 で受信"]
    exp["Prometheus エクスポーター<br/>:8889"]
    prom["margo-prometheus<br/>127.0.0.1:9095"]
    gw["margo-gateway<br/>GET /wfm/v1/metrics"]
    ui["UI のダッシュボード"]
  end
  col -->|"送信を許可したときだけ<br/>http://192.168.150.1:4318"| central
  central --> exp
  prom -->|"15 秒ごとに取得<br/>（job: margo-edge）"| exp
  ui --> gw
  gw -->|"PromQL を中継"| prom
```

経路は 4 つの段階に分けて考えるとわかりやすくなります。まず、管理クライアントとサンプルアプリがメトリクスを出します。次に、デバイスの OTEL コレクター（Kubernetes では Kubernetes 用コレクター）がそれを集めます。送信が許可されていれば、中央コレクターがそれを受け取ります。最後に、Prometheus が保存し、Gateway が問い合わせを中継します。

この章の節も、ほぼこの順に並んでいます。

## 管理クライアントのメトリクス

管理クライアントは、自分自身の様子もメトリクスとして出します。これは仕様の [管理クライアントの可観測性の要件](https://docs.margo.org/specification/observability/collecting-workload-observability-data/#workload-fleet-management-client-observability-requirements) にあたります。

standalone モードでは、管理クライアントは 30 秒ごとに自分のメトリクスを送ります。送り先は `client.yaml` の `otlpEndpoint`（`http://127.0.0.1:4318`）の `/v1/metrics` で、形式は OTLP/HTTP（JSON）です（`src/internal/client/metrics.go`）。flightctl モードのデバイスには管理クライアントがないので、このメトリクスはありません。

リソース属性は 2 つです。`service.name` は `margo-wfm-client`、`margo.client.id` はクライアント ID です。

メトリクス名は `margo.wfm_client.<キー>` です。次の表は、キーごとの意味を引くための一覧です。キーが `_total` で終わるものは単調増加の累積和（sum）、それ以外はゲージです。

| キー | 種類 | 内容 |
|---|---|---|
| `polls_total` | 累積和 | State Manifest の取得回数 |
| `errors_total` | 累積和 | 管理サーバーとの通信エラーと、拒否された状態報告の数 |
| `manifest_version` | ゲージ | 採用した `manifestVersion` |
| `deployments_pending`、`deployments_installing`、`deployments_installed`、`deployments_failed`、`deployments_removing`、`deployments_removed` | ゲージ | 状態ごとのデプロイ数 |
| `downtime` | ゲージ | 停止期間中なら 1 |
| `svid_enrolled` | ゲージ | enrolled モードなら 1、installed モードなら 0 |
| `svid_expiry_seconds` | ゲージ | 身元証明書の期限までの秒数（enrolled モード） |
| `enrollments_total` | 累積和 | 身元証明書の取得・更新に成功した回数 |
| `enrollment_failures_total` | 累積和 | 登録エンドポイントに拒否された回数 |
| `trust_bundle_sequence` | ゲージ | 受け入れたトラストバンドルの `spiffe_sequence` |
| `trust_bundle_anchors` | ゲージ | トラストバンドルのアンカー数 |
| `trust_bundle_age_seconds` | ゲージ | トラストバンドルを最後に受け入れてからの秒数 |
| `trust_bundle_stale` | ゲージ | `bundleStaleThresholdSeconds` を超えて更新できていなければ 1 |

値は、最初に設定されたときから送られます。たとえば installed モードでは、`svid_expiry_seconds` は送られません。

デバイスシミュレーター（`margo-device-sim`）の模擬デバイスは、メトリクスを送りません。

## サンプルアプリ（margo-demo-app）のメトリクス

サンプルアプリは、ワークロードがメトリクスを出す例です。接続先を自分では決めず、環境変数で受け取ります。

`HTTP_OTEL_EXPORTER_OTLP_ENDPOINT`（なければ `OTEL_EXPORTER_OTLP_ENDPOINT`）が渡されていれば、15 秒ごとに `/v1/metrics` へ OTLP/HTTP（JSON）で送ります。どちらもなければ送りません（`src/cmd/margo-demo-app/main.go`）。

リソース属性は 3 つです。`service.name` は `OTEL_SERVICE_NAME` の値で、なければ `MARGO_APPLICATION_ID`、それもなければ `margo-demo-app` です。`margo.deployment.id` は `MARGO_DEPLOYMENT_ID`、`margo.component` は `MARGO_COMPONENT` の値です。

メトリクスは 2 つです。`demo_app_http_requests` は受けた HTTP 要求の数で、単調増加の累積和です。`demo_app_uptime_seconds` は起動からの秒数で、ゲージです。

## Gateway

Gateway は、自分のメトリクスを出しません。`GET /wfm/v1/metrics` は、Prometheus への問い合わせを中継するだけです。UI が Prometheus に直接つながなくて済むようにするための窓口です。

`query=<PromQL>` を付けると、`<PROMETHEUS_URL>/api/v1/query?<クエリをそのまま>` に中継します。さらに `range=1` を付けると、`<PROMETHEUS_URL>/api/v1/query_range` に中継し、直近 30 分を `step=30` で返します。Prometheus に届かないときは `502` を返します。

## デバイスの OTEL コレクター

デバイスの OTEL コレクターは、デバイスの中のメトリクス、ログ、トレースを 1 か所に集める窓口です。設定は Gateway が作ります（`src/internal/gateway/translate.go` の `otelConfig`）。

設定ファイルの場所は、standalone では `/var/lib/margo/otel/otel-collector.yaml`、flightctl では `/etc/margo/otel-collector.yaml` です。イメージは `otel/opentelemetry-collector-contrib:0.115.1` の複製です。

設定の中身は、OTEL コレクターの 4 つの部品で説明できます。

- receivers（受け取る部品）は 3 つです。`otlp`（gRPC `0.0.0.0:4317`、HTTP `0.0.0.0:4318`）、`hostmetrics`（30 秒ごと、`root_path: /hostfs`、`cpu`、`memory`、`load`、`filesystem`、`network`）、`podman_stats`（`unix:///run/podman/podman.sock`、30 秒ごと）です。
- processors（加工する部品）は、`resource`（`margo.device.id` を付与）と `batch` です。
- exporters（送り出す部品）は、送信不許可なら `nop` です。送信許可なら `otlphttp/wfm`（`endpoint: <CENTRAL_OTLP>`、`tls.insecure: true`）です。
- pipelines（つなぎ方）は、`metrics` が otlp + hostmetrics + podman_stats、`logs` と `traces` が otlp です。

送信を許可しないときに exporter を `nop` にしているのが、前に述べた前提の実装です。データは集めても、どこにも送りません。

### 送信の許可を切り替えたとき

送信の許可を切り替えたときの動きは、モードによって違います。

standalone モードでは、クライアントが設定ファイルを書き換え、コレクターを再起動します。コレクター自体はブートストラップスクリプトの Quadlet で入り、設定は client-config 拡張で届きます。

flightctl モードでは、Gateway が設定と `MARGO_CONFIG_REVISION` を変え、flightctl が配り直します。このとき配るのは、デバイス所有者のプラットフォーム部品だけです。具体的には、コレクター（compose アプリ `margo-otel-collector`）、その設定ファイル、`50-margo-otel.conf`、Kubernetes デバイスの `margo-otel-k8s` です。

### ワークロードへの接続先の注入

ワークロードが接続先を知らなくてもメトリクスを送れるよう、環境変数を注入します（仕様の [Connecting to the OpenTelemetry Collector](https://docs.margo.org/specification/observability/collecting-workload-observability-data/#connecting-to-the-opentelemetry-collector)）。注入には `/etc/containers/containers.conf.d/50-margo-otel.conf` を使い、次の 3 つの変数を入れます。

- `HTTP_OTEL_EXPORTER_OTLP_ENDPOINT` は `http://host.containers.internal:4318` です。
- `GRPC_OTEL_EXPORTER_OTLP_ENDPOINT` は `http://host.containers.internal:4317` です。
- `OTEL_EXPORTER_OTLP_PROTOCOL` は `http/protobuf` です。

## Kubernetes デバイスのコレクター（edge-02）

Kubernetes のデバイスでは、クラスターの中にコレクターを置きます。Helm チャート `margo-otel-k8s` が、名前空間 `margo-observability` に入れます（`otelK8sConfig`）。収集する項目は、仕様の [Kubernetes Platform Observability Requirements](https://github.com/margo/deployment-specification-helm/blob/pre-draft/specification/observability/collecting-workload-observability-data.md#kubernetes-platform-observability-requirements) と [Kubernetes Attributes Processor](https://github.com/margo/deployment-specification-helm/blob/pre-draft/specification/observability/collecting-workload-observability-data.md#kubernetes-attributes-processor) にあたります。

設定の組み立ては、デバイスの OTEL コレクターとほぼ同じで、受け取る部品が Kubernetes 向けに変わります。

- receivers は、`otlp`（4317 / 4318）、`k8s_cluster`、`k8s_events`、`kubeletstats`（サービスアカウント認証、`https://${K8S_NODE_IP}:10250`）です。
- processors は、`k8sattributes`、`resource`（`margo.device.id`）、`batch` です。
- exporters は、デバイスのコレクターと同じ（`nop` または `otlphttp/wfm`）です。
- pipelines は、`metrics` が otlp + k8s_cluster + kubeletstats、`logs` が otlp + k8s_events、`traces` が otlp です。

接続先の注入には、`MutatingAdmissionPolicy` を使います。`margo-` で始まる名前空間の Pod に、同じ 3 つの環境変数を注入します。値は `http://otlp.margo-observability.svc:4318`（gRPC は `:4317`）を指します。

## 中央コレクター（margo-otel-central）

中央コレクターは、送信を許可されたデバイスからデータを受け取る、ホスト側の窓口です。受け取ったメトリクスを、Prometheus が読める形に変えて差し出します。

- receivers は `otlp`（HTTP `0.0.0.0:4318`、gRPC `0.0.0.0:4317`）です。ホストに公開しているのは `4318` だけです。
- processors は `batch` です。
- exporters は、`prometheus`（`0.0.0.0:8889`、`resource_to_telemetry_conversion: enabled`）と `debug`（`verbosity: basic`）です。
- pipelines は、`metrics` が prometheus へ、`logs` と `traces` が debug へ流れます。debug はコンテナのログに出るだけで、保存はしません。

`resource_to_telemetry_conversion` により、リソース属性は Prometheus のラベルになります。たとえば `margo.device.id` は `margo_device_id` に、`service.name` は `service_name` になります。このラベルで、デバイスごとやアプリごとに絞り込めます。

## Prometheus（margo-prometheus）

Prometheus は、中央コレクターのメトリクスを時系列として保存します。接続先は `http://127.0.0.1:9095` で、ホストのループバックだけで待ち受けます。`job_name: margo-edge` として `margo-otel-central:8889` を 15 秒ごとにスクレイプします。バージョンは `prom/prometheus:v2.55.1` です。

UI のダッシュボードは、次のような問い合わせを使います（`ui/src/pages/` より）。Prometheus 上のメトリクス名とラベルの使い方の例として、自分で問い合わせるときの出発点にしてください。

| 用途 | PromQL |
|---|---|
| CPU 使用率 | `100 * (1 - sum by (margo_device_id) (rate(system_cpu_time_seconds_total{state="idle"}[2m])) / sum by (margo_device_id) (rate(system_cpu_time_seconds_total[2m])))` |
| メモリ使用量（MiB） | `sum by (margo_device_id) (system_memory_usage_bytes{state="used"}) / 1024 / 1024` |
| サンプルアプリの要求レート | `sum by (margo_device_id, service_name) (rate(demo_app_http_requests_total[2m]))` |
| 身元証明書の残り時間（時間） | `max by (margo_device_id) (margo_wfm_client_svid_expiry_seconds) / 3600` |
| コンテナ数 | `count by (margo_device_id) (container_cpu_usage_total or container_memory_usage_total_bytes)` |
| 実行中の Pod 数 | `count by (margo_device_id) (k8s_pod_phase == 2)` |
