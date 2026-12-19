**日本語** | [English](observability.en.md)

# モニタリング

この文書では、デバイスのメトリクスを中央へ送る許可を出し、「モニタリング」画面でグラフを確かめる方法を説明します。

Margo 仕様では、デバイスのデータを外に出すかどうかは、利用者が決めます（[Exporting Observability Data](https://docs.margo.org/specification/observability/collecting-workload-observability-data/#exporting-observability-data)）。
工場のデバイスには、外に出したくない情報も含まれるからです。そのためこのデモでも、既定ではどこにも送りません。

読み終えると、デバイスごとに送信を許可し、CPU やメモリ、アプリのメトリクスを画面で確かめられるようになります。
基盤の構成と設定の場所は、[モニタリング基盤を設定する](../installing/configuring-observability.md) で説明しています。

## データの流れ

まず、メトリクスがどこで生まれ、どこへ流れるかを見ておきます。
次の図は、デバイスの中のコレクターから、画面のグラフまでの流れを描いたものです。

```mermaid
flowchart LR
  subgraph DEV["デバイス"]
    app["アプリ<br/>(OTLP で送る)"] --> col["OTEL コレクター"]
    host["ホスト・コンテナの計測<br/>(hostmetrics・podman_stats)"] --> col
  end
  col -- "既定: 送らない (nop)" --> x(["どこにも送らない"])
  col -- "「送信」をオン<br/>(otlphttp/wfm)" --> cc["中央コレクター"]
  cc --> prom[("Prometheus<br/>127.0.0.1:9095")]
  prom --> ui["「モニタリング」画面の<br/>グラフ"]
```

図のとおり、コレクターの出口は 2 つあります。既定では「どこにも送らない」側につながっていて、「送信」をオンにしたときだけ中央へ流れます。

アプリの側は、送り先を気にする必要がありません。
コレクターの送り先は、環境変数でアプリに自動的に渡されます。アプリはそこへ送るだけです（[Connecting to the OpenTelemetry Collector](https://docs.margo.org/specification/observability/collecting-workload-observability-data/#connecting-to-the-opentelemetry-collector)）。

## 送信を許可する

送信の許可は、デバイスごとに出します。次の手順で進めます。

1. 「モニタリング」画面の「中央への送信設定」で、デバイスごとの「送信」をオンにします。

   デバイスの詳細の「モニタリング」タブにある「モニタリングデータの送信」からも、同じように切り替えられます。

2. 管理サーバーが、そのデバイスのコレクター設定を書き換えて、デバイスに届けます。

   書き換えるのは送信先で、`nop` から中央コレクター（`otlphttp/wfm`）に変わります。
   届け方はモードによって違います。

   standalone モードでは、デバイスのクライアントが、ベンダー拡張 `client-config` で新しい設定を受け取ります。
   クライアントは設定ファイルを書き換え、コレクターを再起動します。Kubernetes のデバイスでは、クラスタ内コレクター（`margo-otel-k8s`）も `helm upgrade` で更新します。

   flightctl モードでは、Gateway がコレクターの設定ファイルを flightctl のデバイス設定に書き込みます。flightctl エージェントが、それをデバイスに置きます。

3. 1〜2 分待つと、グラフにデータが表示されます。

   しばらく待ってもデータが出ないときは、[トラブルシューティング](troubleshooting.md) のモニタリングの節を参照してください。

次の画面は、「モニタリング」画面の上の部分です。

![モニタリングの画面。中央への送信設定と、送信のスイッチに番号を付けている](../../images/screens/ja/observability.png)

- ① 「中央への送信設定」です。デバイスごとに、動いているコレクターと、デバイスが報告したコレクター情報が並びます。
- ② 「送信」のスイッチです。オンにしたデバイスのデータだけが中央に送られ、下のグラフに表示されます。

API で許可するときは、`POST /wfm/v1/clients/{id}/observability` に本文 `{"export": true}` を送ります。

## 確認できるデータ

送信を許可すると、ホスト、コンテナ、アプリなど、いくつかの種類のメトリクスが集まります。
次の表は、その種類と出どころの一覧です。Prometheus で検索するときの手がかりにしてください。

| 種類 | 主なメトリクス | 出どころ |
|---|---|---|
| ホスト | CPU 使用率、使用メモリ、負荷、ファイルシステム、ネットワーク | `hostmetrics` |
| コンテナ | コンテナごとの CPU・メモリ | `podman_stats` |
| アプリ | `demo_app_http_requests`、`demo_app_uptime_seconds`（サンプルアプリが OTLP で送ります） | アプリ自身 |
| Margo クライアント（standalone） | 証明書の残り時間、bundle の古さ（`trust_bundle_stale`）など | 管理クライアント |
| Kubernetes（edge-02） | `k8s_*`（クラスタ、Pod、Deployment）、`container_*`、クラスタイベント | `k8s_cluster`、`k8s_events`、`kubeletstats` |

仕様が決めている既定の計測項目は、[Workload Observability Default Telemetry](https://docs.margo.org/specification/observability/collecting-workload-observability-data/#workload-observability-default-telemetry) にあります。

Kubernetes のデバイスでは、アプリのメトリクスにラベルが自動で付きます。
`k8sattributes` によって、`k8s_namespace_name`、`k8s_pod_name`、`k8s_deployment_name` などが加わります（[Kubernetes Attributes Processor](https://github.com/margo/deployment-specification-helm/blob/pre-draft/specification/observability/collecting-workload-observability-data.md#kubernetes-attributes-processor)）。
これで、どの Pod のメトリクスかを見分けられます。

## 報告されたコレクター情報

画面の「報告されたコレクター情報」には、各デバイスにコレクターがあるかどうかが表示されます。
これは、デバイスが Profile の特性 `x-margo-demo/services` の `otelCollector` で報告した値です。
この特性は、この Playground が独自に決めたものです。仕様は、アプリを動かす配置先に OpenTelemetry コレクターがあることを求めていますが、それを Profile で報告する項目は決めていません（[Workload Target Requirements](https://docs.margo.org/specification/workload-targets/workload-target-requirements/)）。

値の決め方は、モードによって違います。
standalone モードでは、デバイスのクライアントが、コレクターに届くかどうかを確かめて決めます。
flightctl モードでは、flightctl アダプターが、flightctl アプリ `margo-otel-collector` が Running かどうかで決めます。

## Prometheus を直接使う

画面のグラフにないメトリクスを見たいときは、Prometheus に直接問い合わせます。
Prometheus はホストの `127.0.0.1:9095` で待ち受けています。次の例では、サンプルアプリのメトリクスを検索します。

```bash
curl -sG http://127.0.0.1:9095/api/v1/query --data-urlencode 'query={__name__=~"demo_app.*"}' | python3 -m json.tool
```

メトリクスの全体は [メトリクス](../references/metrics.md) にまとめてあります。
