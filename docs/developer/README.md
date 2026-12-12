**日本語** | [English](README.en.md)

# 開発者向けドキュメント

この文書は、Margo Playground（Margo 仕様のデモシステム）のソースを読み、手を入れたい人のための入口です。リポジトリの全体像をつかみ、ビルドとテストを回し、変更をデモ環境へ反映するところまでを順に案内します。

デモの構築手順や画面の使い方は、[利用者向けドキュメント](../user/README.md)にまとめています。Margo 仕様のどこまでを実装しているかは、[仕様との対応表](../user/references/spec-compliance.md)で確かめられます。この文書は、それらを一度読んだ人を想定しています。

## どこから読み始めるか

初めてこのコードベースに触れるなら、次の順で読むと全体がつながります。

1. [全体アーキテクチャ](architecture/architecture.md)で、構成要素とデータの流れを知ります。
2. [デプロイモード](architecture/deployment-modes.md)で、standalone と flightctl の 2 つの構成がどこで分かれるかを知ります。
3. [Margo Gateway](architecture/gateway.md)と [Margo 管理クライアント](architecture/wfm-client.md)で、管理サーバー（Workload Fleet Manager）とデバイス側の中身を読みます。

コードを読むときの起点は、ゲートウェイなら `src/internal/gateway/server.go` の `Run()`、クライアントなら `src/internal/client/client.go` の `Client.Run()` です。どちらもここからリスナーとループが始まるので、処理の流れを順に追えます。

## 前提条件

このデモは、1 台のホストの上でコンテナと仮想マシン（VM）を動かします。Go と Node.js のビルドはコンテナの中で行うので、ホストに Go を入れる必要はありません。

ホストに必要なのは、次のソフトウェアと `sudo` 権限です。

- `podman`（rootful で使います。スクリプトは `sudo podman` を呼びます）
- `libvirt` と `virsh`（エッジデバイスを KVM の VM として作ります）
- `helm`（Helm chart を OCI レジストリへ push します）
- `curl`、`python3`、`openssl`、`ssh`、`ssh-keygen`（スクリプトの補助に使います）
- `firewall-cmd`（flightctl モードでポートを開けます）

ホストはほかのデモと共用しています。そのため、コンテナ・ネットワーク・VM には `margo-` の接頭辞を付け、既存のポートとぶつからないようにしています。使っているポートは [architecture.md](architecture/architecture.md#ネットワークとポート) で確かめてください。

## リポジトリの構成

ソースは大きく 3 つに分かれます。Go のバックエンド、Lit で書いた Web UI、そしてデプロイ用のシェルスクリプトです。下の図は、それぞれがどうつながってデモ環境になるかを描いたものです。

```mermaid
flowchart LR
    subgraph go["Go（src/）"]
        cmd["cmd/<br/>実行ファイル"]
        internal["internal/<br/>gateway・client"]
        pkg["pkg/<br/>margo・spiffe・oci・factory"]
        cmd --> internal --> pkg
    end
    ui["ui/<br/>Web UI（Lit）"]
    images["images/*/Containerfile<br/>イメージ定義"]
    deploy["deploy/<br/>構築・削除スクリプト"]
    images -- "ビルド" --> go
    images -- "ビルド" --> ui
    deploy -- "build・起動" --> images
```

Go のコードは `cmd/` → `internal/` → `pkg/` の順に依存します。`pkg/` は Margo 仕様そのものに近い部品で、`internal/` には依存しません。デプロイスクリプトは、イメージをビルドしてコンテナと VM を起動するところまでを受け持ちます。

次の表は、ディレクトリごとの中身の一覧です。変更したい機能がどこにあるかを探すときに引いてください。

| パス | 内容 |
|---|---|
| `src/cmd/margo-gateway` | Margo Gateway のエントリポイント。サブコマンドは `serve`、`init-pki`、`publish`、`push-compose`、`factory`（ゼロタッチ登録のメーカー役） |
| `src/cmd/margo-device-sim` | デバイスシミュレーター。ゼロタッチ登録してワークロード管理 API（Workload Management API）を使う模擬デバイス（[zero-touch-and-fleet.md](architecture/zero-touch-and-fleet.md)） |
| `src/cmd/margo-wfm-client` | デバイス側の Margo 管理クライアント（standalone モード用）。`-config`（既定 `/etc/margo/client.yaml`）を読みます |
| `src/cmd/margo-demo-app` | サンプルアプリのワークロード。パラメーターを表示し、OTLP でメトリクスを送ります |
| `src/internal/gateway` | Margo Gateway の本体（[gateway.md](architecture/gateway.md)）。flightctl アダプターは `adapter.go`、ゼロタッチ登録は `ztp.go`、フリート管理は `fleet.go`、シミュレーター連携は `simulator.go` |
| `src/internal/client` | Margo 管理クライアントの本体（[wfm-client.md](architecture/wfm-client.md)） |
| `src/pkg/margo` | Margo 仕様のデータモデル、検証、配置評価、JCS、バンドル生成 |
| `src/pkg/spiffe` | Margo の認証・認可フレームワーク（Margo Identity and Authorization Framework）と SPIFFE の CA、身元証明書、証明書の発行申請、トラストバンドル |
| `src/pkg/oci` | OCI Distribution（レジストリ）クライアント |
| `src/pkg/factory` | ゼロタッチ登録のメーカー CA と出荷時証明書（Initial Device Identifier）の発行（デバイスメーカー役） |
| `ui/` | Web UI（Lit + `@rhds/elements`、[ui.md](architecture/ui.md)） |
| `images/*/Containerfile` | `gateway`、`client`、`ui`、`demo-app` のイメージ定義 |
| `deploy/` | 構築・削除スクリプト（`env.sh`、`10-`〜`70-`、`up.sh`、`down.sh`、`uninstall.sh`）。`70-ztp-device.sh` はゼロタッチ登録の VM `edge-03` を作ります |
| `platform/charts/margo-otel-k8s` | Kubernetes デバイス用のクラスタ内 OpenTelemetry collector の Helm chart |
| `packages/` | サンプルのアプリケーションパッケージ（`hello-world`、`line-monitor`、`vision-inspector`） |
| `tools/fctl-api.sh` | flightctl モードで flightctl の REST API を直接呼ぶ補助ツール |
| `references/` | Margo 仕様と flightctl のソース（参照のみ。変更しません） |
| `.state/` | 生成物（証明書の基盤、設定、DB、レジストリ、VM 鍵、`mode`）。git の管理対象外です |

`references/` は読むためだけのディレクトリです。flightctl のソースもここにありますが、このデモは flightctl を一切書き換えずに使う方針なので、変更しないでください。

## ビルド

Go のバイナリと UI は、`images/*/Containerfile` のマルチステージビルドで作ります。ふだんは `deploy/30-margo.sh` がビルドまで済ませるので、自分でビルドを実行する場面はあまりありません。

### Go バイナリとコンテナイメージ

各 Containerfile は、まず `docker.io/library/golang:1.24` のステージで `src/` をコピーします。そして `CGO_ENABLED=0 go build -trimpath -ldflags="-s -w"` で静的バイナリを作ります。ビルドコンテキストはリポジトリのルートです。

イメージは 4 つあります。`localhost/margo/gateway:1.0.0` には、`./cmd/margo-gateway` と `./cmd/margo-device-sim` の 2 つのバイナリが入ります。実行ステージは `ubi9/ubi-minimal` です。

デバイス側の `localhost/margo/margo-wfm-client:1.0.0` は、`./cmd/margo-wfm-client` に加えて `kubectl` v1.31.4 と `helm` v3.16.4 を含みます。実行ステージは `fedora-minimal:44` で、`podman-remote` と `podman-compose` も入っています。クライアントが自分でワークロードを入れるために、これらの道具が必要だからです。

残りの 2 つは小さなものです。`localhost/margo/demo-app:1.0.0` は `./cmd/margo-demo-app` を `ubi9/ubi-micro` に載せます。`localhost/margo/ui:1.0.0` は `node:22` のステージで `ui/` を `node build.mjs` し、`ubi9/nginx-124` に載せます。

手動でビルドするときは、`deploy/30-margo.sh` と同じコマンドを使います。

```bash
sudo podman build -f images/gateway/Containerfile -t localhost/margo/gateway:1.0.0 .
```

`deploy/30-margo.sh` は、クライアントとデモアプリのイメージをローカルレジストリ（`192.168.150.1:5050`）へ push します。デバイスはそこからイメージを取得します。

### UI

UI は esbuild で 1 つの ES モジュールにまとめます。`ui/build.mjs` が `src/app.js` をバンドルし、RHDS のアイコン、トークン CSS、フォントを `dist/` にコピーします。

```bash
cd ui
npm install
node build.mjs     # dist/ に出力します
```

イメージでは、`dist/` を nginx のドキュメントルートに置きます。`ui/nginx.conf` が `/wfm/` をゲートウェイへプロキシするので、UI と管理 API は同じオリジンで動きます。

## 起動と再デプロイ

環境全体は `deploy/up.sh` で作ります。ソースを変えたあとは、全体を作り直す必要はありません。`deploy/30-margo.sh --only` で、変えたコンポーネントだけを入れ替えられます。

### 全体を起動する

モードを指定しなければ standalone モードで構築します。flightctl モードにしたいときは、`MARGO_MODE` を付けます。

```bash
deploy/up.sh                       # standalone モード（既定）
MARGO_MODE=flightctl deploy/up.sh  # flightctl モード
```

`up.sh` が番号付きのスクリプトをどの順に呼ぶかを、下の図に描きました。

```mermaid
flowchart TD
    A["10-networks.sh<br/>podman・libvirt のネットワーク"] --> B{"モードは"}
    B -- "flightctl" --> C["20-flightctl.sh<br/>flightctl の制御プレーン"]
    B -- "standalone" --> D
    C --> D["30-margo.sh<br/>ビルド・証明書の基盤・レジストリ・ゲートウェイ・観測基盤・UI<br/>（40-publish-samples.sh でサンプル公開）"]
    D --> E[".state/mode にモードを記録"]
    E --> F["50-edge-vms.sh<br/>edge-01・edge-02・gw-01 を作成"]
    F --> G{"モードは"}
    G -- "standalone" --> H["60-standalone-devices.sh<br/>各 VM に管理クライアントを導入"]
    G -- "flightctl" --> I["完了"]
    H --> I
```

モードで分かれるのは 2 か所だけです。flightctl モードでは `20-flightctl.sh` が flightctl の制御プレーンを立ち上げます。standalone モードでは `60-standalone-devices.sh` が各 VM に管理クライアントを入れます。

ゼロタッチ登録の VM `edge-03` は、`up.sh` では作りません。必要なときに `deploy/70-ztp-device.sh` を実行してください。

止めるときは `deploy/down.sh` を使います。`--vms` を付けると VM も削除し、`--purge` を付けると生成物もすべて削除します。インストール済みのモードだけを消したいときは `deploy/uninstall.sh` です。

別のモードがインストール済みのとき、`up.sh` は実行を拒否します。モードを取り違えて環境を壊さないためです。切り替えの手順は [deployment-modes.md](architecture/deployment-modes.md#モードを切り替える手順) を参照してください。

### 1 つのコンポーネントだけ作り直す

ソースを変えたら、該当するコンポーネントだけを作り直せます。`--only` に渡せる名前は次の 5 つです。

- `deploy/30-margo.sh --only gateway` は、ゲートウェイを再ビルドして再起動します。デバイスシミュレーターも同じイメージで起動し直します。
- `deploy/30-margo.sh --only ui` は、UI を再ビルドして再起動します。
- `deploy/30-margo.sh --only client` は、クライアントイメージを再ビルドしてレジストリへ push します。
- `deploy/30-margo.sh --only charts` は、`platform/charts` をレジストリへ push します。
- `deploy/30-margo.sh --only sim` は、デバイスシミュレーターを起動し直します（ビルドはしません）。

`--only client` だけは、push のあとにもうひと手間かかります。standalone モードでは、`deploy/60-standalone-devices.sh --update` で各デバイスのクライアントを再起動します。Quadlet の `Pull=newer` により、再起動のときに新しいイメージを取得します。

一方、flightctl モードではこの手順は要りません。デバイスに Margo 管理クライアントがないからです。クライアントの役割はゲートウェイの flightctl アダプターが持つので、`--only gateway` で反映します。

### ビルドを省略する

`SKIP_BUILD=1` を付けると、`30-margo.sh` の `build()` は既存のイメージがあればビルドを省きます。この値は環境変数として引き継がれるので、`SKIP_BUILD=1 deploy/up.sh` の形で使えます。ただし `--only` を付けたときは、常にビルドします。

## テスト

テストは 2 種類あります。1 つは `pkg/margo` と `pkg/spiffe` の単体テストで、仕様のデータモデルと証明書の扱いを確かめます。もう 1 つは、稼働中のゲートウェイに対して Margo API の振る舞いを確かめる準拠テストです。

### 単体テスト

ホストには Go がないので、単体テストは `golang:1.24` コンテナで実行します。

```bash
podman run --rm --security-opt label=disable -v "$PWD":/w:ro -w /w/src \
  docker.io/library/golang:1.24 go test ./pkg/margo/ ./pkg/spiffe/
```

`pkg/margo` のテストは、`references/specification` にある仕様のサンプルを読みます。そのため、`src/` だけでなくリポジトリのルートを読み取り専用でマウントしています。SELinux のラベルを書き換えないように、`:Z` ではなく `--security-opt label=disable` を使っている点にも注意してください。

`pkg/margo` には 5 つのテストがあります。`TestSpecApplicationDescriptionExamples` は、仕様の valid / invalid のサンプルを正しく判定できるかを確かめます。`TestSpecDesiredStateExamplesRoundTrip` は、指示書一覧（State Manifest）などのサンプルを読み書きして元に戻るかを見ます。

残りの 3 つは個別の機能のテストです。`TestPlacement` は配置制約の評価、`TestCanonicalJSON` は RFC 8785（JCS）による正規化、`TestParameterValidation` はパラメーター値の検証を確かめます。`pkg/spiffe` の `TestCSRRoundTripAndRotation` は、証明書の発行申請（Certificate Signing Request）から身元証明書（SPIFFE Verifiable Identity Document）を発行する往復と、トラストアンカーの切り替えを確かめます。

仕様のソースの場所は、環境変数 `MARGO_SPEC` で変えられます。仕様が見つからないときは、仕様のサンプルを使うテストがスキップされます。

### 準拠テスト

ゲートウェイには、自分の Margo API に本物の相互 TLS の要求を送って判定する準拠テストが組み込まれています。UI の「仕様準拠テスト」画面から実行できるほか、管理 API を直接呼んでも動きます。

```bash
curl -s -X POST http://127.0.0.1:8480/wfm/v1/conformance/run | python3 -m json.tool
```

応答の `passed` と `total` が、合格数と全体数です。`results[]` には 1 件ずつの結果が並びます。各要素は、テスト ID（`id`。`tls-1`、`ds-3` など）、領域（`area`）、名前（`title`）、仕様の該当箇所（`spec`）、結果（`passed`）、詳細（`detail`）を持ちます。

テストは使い捨ての ID（`conformance-` で始まるクライアント）でワークロード管理 API（`127.0.0.1:8443`）と証明書発行サービス（Margo Identity Service、`127.0.0.1:9443`）を呼びます。そのため、本物のデバイスには影響しません。

## デバッグ

うまく動かないときは、まずログを見ます。ログはコンテナと systemd に出ます。さらに、Margo の通信はゲートウェイのイベントログにも残るので、デバイスとゲートウェイの間で何が起きたかを後から追えます。

### ゲートウェイ

ゲートウェイのログはコンテナのログです。ワークロード管理 API のやり取りは、イベントログのチャネル `margo-wm` で見られます。

```bash
sudo podman logs -f margo-gateway
curl -s 'http://127.0.0.1:8480/wfm/v1/events?channel=margo-wm&limit=50'
```

イベントログは、UI の「通信モニター」でも見られます。チャネルの一覧は [gateway.md](architecture/gateway.md#イベントログ) を参照してください。ゲートウェイの永続状態は `.state/margo/data/state.json`（コンテナ内では `/data/state.json`）にあります。

### デバイス上の管理クライアント

VM には保守用の SSH 鍵でログインできます。ユーザーは `margo` です。

```bash
ssh -i .state/vms/id_ed25519 margo@192.168.150.11   # edge-01（edge-02 は .12、gw-01 は .21）
```

standalone モードでは、クライアントは Quadlet の systemd サービスとして動きます。ログと永続状態は次のように確かめます。

```bash
sudo journalctl -u margo-wfm-client -f
sudo journalctl -u margo-otel-collector
sudo cat /var/lib/margo/client-state.json
```

クライアントのログには `[margo-wfm-client]` の接頭辞が付きます。セキュリティに関わるイベントには `[SECURITY]` が付くので、検証で弾かれた指示書を探すときはこの文字列で絞り込めます。

flightctl モードでは事情が違います。デバイスに Margo 管理クライアントはなく、ワークロードと collector は flightctl エージェント（`flightctl-agent`）が入れます。エージェントのログは `journalctl -u flightctl-agent` で、ワークロードは `sudo podman ps` で探して `podman logs` で見てください。デバイスの特性（Profile）とデプロイ状況（Deployment Status）はゲートウェイの flightctl アダプターが作るので、イベントログの `flightctl` チャネル（メソッド `ADAPT`）で確かめます。

### デバイスシミュレーター（standalone モードのみ）

デバイスシミュレーターは、ゼロタッチ登録をする模擬デバイスを動かします。模擬デバイスの登録とエラーはコンテナのログに、状態は管理 API に出ます。

```bash
sudo podman logs -f margo-device-sim                                   # 模擬デバイスの登録とエラー
curl -s http://127.0.0.1:8480/wfm/v1/simulator | python3 -m json.tool  # 模擬デバイスの状態（phase、manifestVersion など）
sudo ls .state/margo/sim/devices                                       # 模擬デバイスごとの出荷時証明書・身元証明書・状態
```

ゼロタッチ登録の状態は `GET /wfm/v1/ztp` で、フリートのポリシーの状態は `GET /wfm/v1/fleet` で確かめます。

### flightctl（flightctl モードのみ）

flightctl の中を直接見たいときは、`tools/fctl-api.sh` を使います。このツールは、ゲートウェイの OIDC 署名鍵でトークンを作り、flightctl の REST API（`https://127.0.0.1:3443`）を呼びます。

```bash
tools/fctl-api.sh GET /api/v1/devices
tools/fctl-api.sh GET /api/v1/enrollmentrequests
```

## 設計資料

内部の設計は `architecture/` の下にまとめています。全体像は[全体アーキテクチャ](architecture/architecture.md)で、構成要素、ネットワーク、2 つのモード、デプロイのデータの流れを説明します。2 つのモードがコードのどこで分かれるかは、[デプロイモード（standalone / flightctl）](architecture/deployment-modes.md)にあります。

管理側の中身は [Margo Gateway](architecture/gateway.md)、デバイス側は [Margo 管理クライアント](architecture/wfm-client.md)で読めます。ゲートウェイの資料は、ループ、指示書一覧の作り方、flightctl への変換とアダプターを扱います。クライアントの資料は、実行ループ、ポーリングと検証、調整（あるべき状態に近づける処理）、インストールを扱います。

機能ごとの資料もあります。証明書の基盤、SPIFFE ID、証明書発行サービス、登録、ローテーションは[アイデンティティと信頼](architecture/identity-and-trust.md)にあります。ゼロタッチ登録、フリートのポリシー、シミュレーターは[ゼロタッチ登録とフリート管理](architecture/zero-touch-and-fleet.md)です。UI のターミナルを支える WebSocket の中継は[リモートターミナル](architecture/remote-terminal.md)、画面構成とルーティングとビルドは [UI](architecture/ui.md) にあります。

### 設計提案

大きな方針変更は、設計提案（Margo Playground Enhancement Proposal）として記録しています。コードの「なぜこうなっているか」に迷ったら、ここを読んでください。

- [設計提案 001: standalone モードを既定にする](enhancements/mep-001-standalone-mode.md)は、flightctl なしで Margo だけで動く構成を既定にした経緯です。
- [設計提案 002: flightctl モードを flightctl アダプター方式にする](enhancements/mep-002-flightctl-adapter.md)は、flightctl モードのデバイスから Margo クライアントをなくした経緯です。
- [設計提案 003: ユーザーストーリーを体験できるようにする（ゼロタッチ登録とフリート管理）](enhancements/mep-003-user-stories-ztp-fleet.md)は、[margo.org のユーザーストーリー](https://margo.org/about/#interoperability)を体験できるようにした経緯です。
