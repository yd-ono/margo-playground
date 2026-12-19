**日本語** | [English](README.en.md)

# Margo デモシステム（Margo Playground）

工場のアプリ配布を、ベンダーの壁なしで。エッジの公開仕様 Margo を、手元で丸ごと動かして確かめられるデモ環境です。

[![Margo Playground デモ動画（約 4 分）](https://img.youtube.com/vi/rEeo5Wy_cW4/maxresdefault.jpg)](https://youtu.be/rEeo5Wy_cW4)

standalone モードで margo.org のユーザーストーリーを実機で体験する PR 動画です（約 4 分）。

## 動作環境

1 台の Linux ホストに、管理側のコンテナと、エッジデバイス役の VM をまとめて載せます。RHEL である必要はありません。RHEL 固有の機能やサブスクリプションが必要なイメージは使っていないので、次の条件を満たす Linux なら動く見込みです。動作を確かめているのは RHEL 9.6 です。

| 項目 | 最小 | 推奨 | 補足 |
|---|---|---|---|
| OS | systemd を使う Linux（x86_64） | RHEL 9 系、Fedora、CentOS Stream 9 以降など | 動作確認は RHEL 9.6（カーネル 5.14）。podman 5.0 以降、libvirt / KVM、firewalld が必要 |
| CPU | 8 スレッド（x86_64、仮想化支援） | 12 スレッド以上 | VM の合計は 8 vCPU。`/dev/kvm` が使えること。動作確認は 16 スレッド |
| メモリ | 24 GiB | 32 GiB 以上 | VM の割り当ての合計は 14 GiB。edge-03 で 2 GiB、コンテナデバイス 1 台で最大 2 GiB 増える |
| ディスク（空き） | 50 GiB | 100 GiB 以上 | 実測で VM が約 15 GiB、コンテナイメージが約 8 GiB。VM のディスクは 1 台あたり最大 30 GiB まで増える |

必要なソフトウェアは `podman`、`libvirt` / KVM（`virsh`、`virt-install`、`qemu-img`）、`firewalld`、`genisoimage`、`python3`、`curl`、`ssh` です。flightctl モードでは `helm` も使います。コンテナはすべて root の podman で動くので、`sudo` を使えるユーザーで作業します。Go や Node.js は要りません。ビルドはコンテナの中で行います。

コンテナイメージ、VM のクラウドイメージ、RPM、MicroShift をダウンロードするため、インターネット接続も必要です。ディスクは主に `/var/lib/libvirt/images` と `/var/lib/containers` を使います。

## まず試す

[動作環境](#動作環境) を満たす Linux ホストを用意します。
詳しくは [インストールの準備](docs/user/installing/preparing-installation.md) を参照してください。

準備ができたら、参照ソースを取得してから構築スクリプトを実行します。
`references/` には、参照するソース（flightctl、Margo 仕様の Preview Release 4、Compose と Helm のデプロイ技術の仕様）を、デモを作ったときのコミットに固定して取得します。どれもこのリポジトリには含めません。

```bash
tools/fetch-references.sh            # references/ に flightctl と Margo 仕様（本体とデプロイ技術の仕様 2 つ）を取得
deploy/up.sh                         # standalone モード: ネットワーク → Margo 層 → VM 作成 → Margo クライアント導入（60-standalone-devices.sh）
MARGO_MODE=flightctl deploy/up.sh    # flightctl モード: ネットワーク → flightctl → Margo 層 → VM 作成/エージェント登録
```

`deploy/up.sh` 1 本で、ネットワーク、コントロールプレーン、エッジ VM までがそろいます。
2 つのモードのどちらか一方を選んで実行してください。既定は standalone モードです。

構築が終わったら、ブラウザで http://localhost:8800 を開きます（別のマシンからは `http://<host>:8800`）。
flightctl モードでは、最初に UI の「デバイス」で登録申請を承認してください。
デモを最初からやり直すときは、UI 右上の「デモをリセット」を押します。

## 概要

Margo Playground は、Margo 仕様に沿って、エッジ（工場など）のアプリケーションとデバイスを管理するデモ環境です。
アプリカタログ UI から、Margo 仕様のインタフェースだけを使ってアプリを配ります。

アプリの公開、カタログへの登録、デバイスへの配布、状態の確認までを、Margo 仕様どおりに一通り試せます。
仕様の画面上の説明と、裏で流れる本物の通信を見比べながら進められるので、仕様書を読むだけではつかみにくい流れが体でわかります。

## なぜ Margo か

工場の現場には、さまざまな会社のデバイスとアプリが入ります。
ところが、その管理の方法は会社ごとにばらばらです。アプリを増やすたびに管理ツールが増え、一度選んだ製品から離れにくくなります。

[Margo](https://margo.org/) は、この問題を解くために Linux Foundation のもとで作られている公開仕様です。
アプリの包み方、デバイスへの指示の伝え方、結果の返し方、相手の確かめ方を共通にします。
そうすれば、どの会社のアプリでも、どの会社のデバイスでも、どの会社の管理ソフトでも組み合わせられます。

ただ、仕様は文章だけでは実感しにくいものです。
このデモは、仕様の一つひとつの決まりごとが、実際の画面と通信でどう見えるかを示すために作りました。
Margo の考え方は [はじめに](docs/user/introduction.md) で詳しく説明しています。

## 用語と略語

Margo の仕様や業界の資料には、英語の略語がたくさん出てきます。
このリポジトリの文書と UI では、意味が伝わるように主に日本語の呼び方を使います。
一方で、UI の一部、ソースコード、ログ、仕様の原文には略語がそのまま出てきます。そのときは、次の表の意味だと読み替えてください。

| 略語 | 正式名称 | 日本語での呼び方 | 役割 |
|---|---|---|---|
| WFM | Workload Fleet Manager | 管理サーバー | たくさんのデバイスにアプリを配り、その状態を集める管理側です。このデモでは Margo Gateway と UI がこの役を務めます。 |
| WFM Client | Workload Fleet Manager Client | 管理クライアント | デバイスの中で管理サーバーと話し、指示書に従ってアプリを入れたり消したりして結果を報告するソフトです。standalone モードでは Margo 管理クライアントが、flightctl モードでは Gateway の flightctl アダプターがこの役を担います。 |
| WM API | Workload Management API | ワークロード管理 API | 管理サーバーとデバイスの間で、特性（Profile）、指示書一覧、デプロイ状況をやり取りする Margo の API です。このデモでは `https://192.168.150.2:443` で公開しています。 |
| MIAF | Margo Identity and Authorization Framework | Margo の認証・認可フレームワーク | 管理サーバーとデバイスが互いの身元を確かめ、通信を許可するための Margo の決まりの全体です。証明書の受け取り方や信頼する CA の配り方を定めています。 |
| MIS | Margo Identity Service | 証明書発行サービス | 身元証明書を発行し、信頼する CA の一覧（トラストバンドル）を配る役です。このデモでは Gateway が `:9443` で兼ねています。 |
| SVID（X.509-SVID） | SPIFFE Verifiable Identity Document | 身元証明書 | `spiffe://...` 形式の名前を持つ X.509 証明書で、管理サーバーとデバイスが相互 TLS で見せ合う身分証です。期限の前に更新します。 |
| IDevID | Initial Device Identifier | 出荷時証明書 | メーカーが工場でデバイスに入れる証明書です。このデモのゼロタッチ登録では、これを見せることで身元証明書を受け取ります。 |
| ZTP | Zero Touch Provisioning | ゼロタッチ登録 | 電源を入れるだけで、デバイスが人の操作なしに管理サーバーへ登録される仕組みです。このデモでは仕様がまだ決めていない部分を独自拡張として実装しています（standalone モード）。 |
| MEP | Margo Playground Enhancement Proposal | 設計提案 | このデモの大きな設計判断を残す文書です。`docs/developer/enhancements/` にあります。 |
| TOFU | Trust On First Use | 初めて接続した相手をそのまま信じる方式 | 最初の接続で受け取った信頼の情報を、確かめずに信じる方式です。Margo の仕様はこれを禁じており、このデモでもデバイスはあらかじめ持つ初期信頼アンカーで相手を確かめます。 |
| CSR | Certificate Signing Request | 証明書の発行申請 | デバイスが自分で作った鍵に対して、証明書の発行を求める申請です。鍵をデバイスの外に出さずに証明書を受け取れます（enrolled 方式）。 |
| mTLS | mutual TLS | 相互 TLS | 通信する双方が証明書を見せ合い、互いの身元を確かめる TLS です。Margo の管理サーバーとデバイスの通信はすべてこれで守ります。 |
| JWK Set | JSON Web Key Set | 鍵セット | 公開鍵や CA 証明書を JSON で並べた形式です。トラストバンドル（`/.well-known/spiffe/bundle.json`）の配布に使います。 |
| PKI | Public Key Infrastructure | 証明書の基盤 | CA、証明書、鍵、トラストバンドルをまとめた、証明書で身元を確かめる仕組みの全体です。このデモでは `.state/` 以下に生成します。 |
| SPIFFE | Secure Production Identity Framework For Everyone | SPIFFE | ソフトウェアの身元を名前（SPIFFE ID）と証明書で表す標準です。Margo の身元証明書はこの形式に従います。 |
| CA | Certificate Authority | 認証局（CA） | 証明書に署名し、その正しさを保証する発行元です。このデモには、ルート CA、発行 CA、メーカーの CA があります。 |
| OCI | Open Container Initiative | OCI | コンテナイメージとレジストリの標準です。Application Package も OCI レジストリに置いて配ります。 |

## 特徴

このデモは、Margo 仕様の Preview Release 4（2026-12-15。ワークロード管理 API 1.0.0-rc.4）に沿っています。Compose と Helm に固有の決まりは、本体から切り出された[デプロイ技術の仕様](https://docs.margo.org/deployment-technology-specifications/registry)に従います。
このデモには、目的の違う 2 つのモードがあります。
既定の standalone モードは、Margo 仕様を完全に再現するリファレンス構成です。アプリを配る管理サーバー（Workload Fleet Manager）とデバイス上の Margo 管理クライアントが、[Margo のワークロード管理 API](https://docs.margo.org/specification/margo-management-interface/workload-management-api-1.0.0-rc.4)（Workload Management API）でやり取りします。通信は、身元証明書（SPIFFE Verifiable Identity Document）を見せ合う相互 TLS で守ります。
もう 1 つの flightctl モードは、既存のソフトウェア（flightctl）を Margo 仕様に準拠させる構成です。Margo Gateway が上に立ち、その下のサーバーとエージェントは flightctl だけです。デバイスに Margo 管理クライアントはなく、Gateway の flightctl アダプターがその役割を受け持ちます。
どちらのモードでも、同じ UI と同じ管理 API（north API）を使えます。

次に、[margo.org のユーザーストーリー](https://margo.org/about/#interoperability)を一通り体験できます。
プラントオペレーターが 2 社のアプリをテストラインで試し、世界中の工場へ展開して、一か所から運用する話です。
これを支えるのが、3 つの機能です。
1 つ目はゼロタッチ登録（独自拡張、standalone）です。メーカーが工場で入れた出荷時証明書（Initial Device Identifier）と全台共通のイメージで、デバイスは電源を入れるだけで身元証明書と名前を受け取ります。Margo の認証・認可フレームワーク（Margo Identity and Authorization Framework）が[まだ規定していないブートストラップ層](https://docs.margo.org/specification/identity/credential-provisioning/#identity-layers-informative)を埋めるものです。
2 つ目はフリート（管理サーバーの機能）です。ラベル（`site`・`line`）で選んだデバイスにポリシーでアプリを配り、決めた台数ずつ段階的に更新します（失敗で自動停止）。拠点ごとの状態と更新時間帯（standalone のみ）、再利用できるデプロイパターンもあります。
3 つ目はデバイスシミュレーター（standalone）です。1 台ずつが本物の管理クライアントとしてゼロタッチ登録し、ワークロード管理 API を話す模擬デバイスを数百台単位で加えます。
詳しくは [ユーザーストーリーを体験する](docs/user/using/user-stories.md) を参照してください。

さらに、仕様をひととおり確かめるための見せ場がそろっています。
カタログでは、Application Registry から取り込んだ 3 つの Application Package を扱います。Hello World 1.0.0/1.1.0、Line Monitor 2.1.0/2.2.0（架空の Kaizen Analytics）、Vision Inspector（架空の OptiSense Vision）です。
デプロイでは、[配置の条件](https://docs.margo.org/specification/applications/application-description/#placementconstraints-attributes)を理由付きで判定し、Compose（edge-01）、Helm（edge-02、MicroShift）、[see-thru gateway](https://docs.margo.org/specification/margo-management-interface/profiles/#see-thru-gateways)（gw-01、standalone のみ）に配れます。
更新・削除、[予約されたエラーコード](https://docs.margo.org/specification/margo-management-interface/deployment-status/#error-attributes)、[確認の間隔と停止時間](https://docs.margo.org/specification/margo-management-interface/api-requirements-and-security/#extended-wfm-client-downtime)（standalone のみ）、[再試行](https://docs.margo.org/specification/margo-management-interface/api-requirements-and-security/#retry-semantics)も試せます。
証明書では、デバイス内の鍵生成と、証明書の発行申請（Certificate Signing Request、[enrolled 方式](https://docs.margo.org/specification/identity/credential-provisioning/#acquisition-modes)）による身元証明書の発行・更新、通信の停止（retire）、[ルート CA の入れ替え](https://docs.margo.org/specification/identity/identity-lifecycle/#trust-anchor-rotation-playbook)（4 手順）を見せられます。
[可観測性](https://docs.margo.org/specification/observability/collecting-workload-observability-data/#exporting-observability-data)では、データ送信を許可したデバイスのメトリクスを中央の Prometheus で確かめます。

最後に、動いていることを自分の目で確かめる道具があります。
API プレイグラウンドは、ワークロード管理 API に相互 TLS の本物の要求を送り、ヘッダーや problem details の意味を確かめる画面です。
仕様準拠テストは、45 項目を実際の相互 TLS 通信で検査します。
ターミナルでは、エッジデバイスにブラウザからログインし、コンテナや Pod、ログ、HTTP 応答を確認できます。

見せる手順は [デモシナリオ](docs/user/using/demo-scenarios.md) に、仕様要件との対応表は [Margo 仕様要件と実装の対応](docs/user/references/spec-compliance.md) にあります。

## アーキテクチャ

この節では、2 つのモードの構成を図で示します。

### standalone モードの構成

次の図は、standalone モードの部品と通信です。

```mermaid
flowchart LR
  UI["アプリカタログ UI<br/>（RHDS, nginx, :8800）"] -->|"REST /wfm/v1"| GW["Margo Gateway（Go）"]
  GW -->|"取り込み（OCI pull）"| REG["Application Registry<br/>（registry:2, :5050）"]
  subgraph edge["エッジデバイス（libvirt VM）"]
    direction TB
    CL["Margo 管理クライアント<br/>（systemd Quadlet）"] --> WL["アプリ<br/>（podman compose / helm）"]
    OC["OTEL コレクター"]
  end
  CL -->|"ワークロード管理 API<br/>（身元証明書による相互 TLS）<br/>192.168.150.2:443"| GW
  CL -->|"証明書発行サービス<br/>（discovery・bundle・enroll）<br/>:9443"| GW
  CL -->|"デバイス設定の拡張<br/>x-margo-demo-extensions/client-config"| GW
  WL -->|"イメージ取得（pull）"| REG
  OC -.->|"送信を許可したときだけ"| OBS["中央コレクター・Prometheus"]
```

デバイスの中の Margo 管理クライアントが、ワークロード管理 API と証明書発行サービスを通して Gateway とやり取りし、アプリを自分で入れます（Compose は podman-compose、Helm は helm）。
Margo の文書では運べない設定（確認の間隔、配下の機器など）は、[仕様の拡張の仕組み](https://docs.margo.org/specification/extensibility/specification-extensions/)（`x-<name>-extensions`）に沿ったエンドポイントで届けます。

### flightctl モードの構成

次の図は、Gateway の下に flightctl が入った flightctl モードの構成です。

```mermaid
flowchart LR
  UI["アプリカタログ UI<br/>（:8800）"] -->|"REST /wfm/v1"| GW["Margo Gateway<br/>（flightctl アダプター）"]
  GW -->|"指示書を flightctl の<br/>デバイス設定に変換"| FS["flightctl サーバー<br/>api・worker・periodic・delta-worker・db・kv"]
  FS -->|"デバイスとアプリの状態"| GW
  subgraph edge["エッジデバイス（libvirt VM）"]
    AG["flightctl エージェント"] --> WL["アプリ<br/>（Compose / Helm）"]
    AG --> OC["OTEL コレクター"]
  end
  AG <-->|":7443"| FS
  WL -->|"イメージ取得（pull）"| REG["Application Registry<br/>（:5050）"]
```

flightctl モードでは、Gateway の flightctl アダプターが Margo の指示書を flightctl の設定に変換し、flightctl のデバイス状態から Profile と Deployment Status を作ります。
Margo の状態・`adoptedManifestVersion`・エラーコードの意味は standalone モードと同じです。
flightctl のソースは一切変更していません。与えるのは設定ファイル、コンテナの起動パラメータ、デバイス側の systemd drop-in だけです。

## 技術スタック

次の表は、このデモを構成する技術を分類ごとにまとめたものです。詳しい役割は [構成要素](docs/user/references/components.md) を参照してください。

| 分類 | 技術 | 場所・補足 |
|---|---|---|
| UI | Lit 3、`@rhds/elements` 5.0（Red Hat Design System）と RHDS tokens、Red Hat Display/Mono・Noto Sans JP、xterm.js、esbuild、nginx | `ui/`。モードに応じて表示を切り替えます |
| 管理サーバー（Gateway） | Go 1.24 | `src/internal/gateway`。ワークロード管理 API、証明書発行サービス（discovery・SPIFFE bundle・発行申請への署名）、Application Registry からの取り込み。`SOUTHBOUND=none`（standalone）または `flightctl` で起動し、flightctl モードでは flightctl アダプター（`adapter.go`）が各デバイスの管理クライアントの役割を受け持ちます |
| 管理クライアント | Go、systemd Quadlet、podman-compose、helm | `src/internal/client`（デバイス上のコンテナ、standalone モードのみ）。Profile 報告、State Manifest のポーリング（ETag/304、ロールバック防止、ダイジェスト検証）、Deployment Status 報告、see-thru gateway |
| デバイス設定の拡張 | `GET /api/v1/x-margo-demo-extensions/client-config`（ワークロード管理 API と同じ相互 TLS） | 確認の間隔・時間帯・停止時間、配下の機器、データ送信の許可、証明書更新の指示（standalone） |
| 識別と信頼 | SPIFFE（身元証明書）、相互 TLS | `src/pkg/spiffe`（Margo の認証・認可フレームワーク）、`src/pkg/factory`（ゼロタッチ登録のメーカー CA と出荷時証明書） |
| レジストリ | `registry:2`（TLS） | Application Package、Compose Archive、Helm chart、コンテナイメージ |
| 既存のフリート管理（flightctl モードのみ） | flightctl の upstream イメージ `quay.io/flightctl/*-el9:1.5.0-main-120-g21e74d5bb`（= `references/flightctl` のコミット）。エージェントは COPR の同じコミットのビルド | デバイス登録・設定配信・Compose/Helm アプリの適用。エージェントはデバイス所有者の設定（`/etc/flightctl/conf.d/50-margo-system-info.yaml`、`/usr/lib/flightctl/custom-info.d/margo*`）で、Profile に必要な情報も報告します |
| 可観測性 | OpenTelemetry Collector（デバイスごと＋中央）、Prometheus | 利用者がエクスポートを有効にしたときだけ転送します |
| エッジデバイス | libvirt/KVM VM（cloud-init）、Fedora 44、CentOS Stream 9 + MicroShift | edge-01: Fedora 44 / edge-02: CentOS Stream 9 + MicroShift / gw-01: Fedora 44（see-thru gateway）/ edge-03: Fedora 44（ゼロタッチ登録。`70-ztp-device.sh` で作ったときだけ） |
| デバイスシミュレーター | Go | `src/cmd/margo-device-sim`（Gateway と同じイメージ、standalone のみ）。ゼロタッチ登録してワークロード管理 API を話す模擬デバイス（インストールは模擬） |

## 運用で使うもの

この節は、構築したあとに引くための参照情報です。

### よく使うコマンド

次の表は、構築後によく使うコマンドの一覧です。

| したいこと | コマンド |
|---|---|
| 入っているモードをアンインストールする（Margo 層と VM は残るので、続けて別のモードで `up.sh` できます） | `deploy/uninstall.sh` |
| Margo 層のコンテナも消す | `deploy/uninstall.sh --all` |
| VM・全状態（証明書の基盤、DB、レジストリの中身）・ネットワークまで消す | `deploy/uninstall.sh --purge` |
| コンテナを止めるだけ | `deploy/down.sh [--vms\|--purge]` |
| 1 つのコンポーネントを作り直して再起動する（`sim` は再起動のみ） | `deploy/30-margo.sh --only gateway\|ui\|client\|sim` |
| standalone: 新しいクライアントイメージで再起動する | `deploy/60-standalone-devices.sh --update` |
| 特定の VM だけを作る | `deploy/50-edge-vms.sh edge-02` |
| standalone: ゼロタッチ登録の VM edge-03 を作る | `deploy/70-ztp-device.sh [--claim --site Tokyo --line test-line]` |
| flightctl API を直接呼ぶ（flightctl モード、デバッグ用） | `tools/fctl-api.sh GET /api/v1/devices` |

モードを切り替えるときは、まず `deploy/uninstall.sh` を実行し、次に `MARGO_MODE=flightctl deploy/up.sh` を実行して、最後に UI の「デバイス」で登録申請を承認します。
インストール中のモードは `.state/mode` に記録され、別のモードの `up.sh` はアンインストールするまで拒否されます。
詳しくは [モードの切り替えとアンインストール](docs/user/installing/switching-modes-and-uninstalling.md) を参照してください。

### URL とエンドポイント

次の表は、デモが公開している主な URL とエンドポイントです。

| URL / エンドポイント | 用途 |
|---|---|
| `http://<host>:8800` | アプリケーションカタログ UI |
| `https://192.168.150.2:443` | Margo のワークロード管理 API（相互 TLS 必須、管理サーバー専用のアドレス） |
| `https://192.168.150.1:9443/.well-known/margo` | 証明書発行サービスの discovery document（`/.well-known/spiffe/bundle.json` も） |
| `https://192.168.150.1:5050` | Application Registry（OCI） |
| `https://192.168.150.1:3443` / `:7443` | flightctl API / エージェント用エンドポイント（flightctl モードのみ） |
| `http://127.0.0.1:8480/wfm/v1` | Gateway の north-bound REST（UI が nginx 経由で使用） |

VM には `ssh -i .state/vms/id_ed25519 margo@192.168.150.{11,12,21}` でログインできます（edge-03 は `.13`）。

> **注**: このホストでは、別デモの Kubernetes が **全ホストアドレスの 443/TCP を DNAT** しています。
> Margo はワークロード管理 API に 443 番ポートを求めるため、Gateway にエッジブリッジ上の専用アドレス `192.168.150.2` を割り当て、ホストの 443 を使わずに済ませています。

### ディレクトリ

リポジトリの中身は次のとおりです。

```text
deploy/        起動スクリプト（10-networks、20-flightctl、30-margo、40-publish-samples、50-edge-vms、
               60-standalone-devices、70-ztp-device、up/down/uninstall）
src/           Go。pkg/margo（仕様データモデル・検証・配置評価）、pkg/spiffe（認証・認可フレームワーク）、pkg/oci（レジストリ）、
               pkg/factory（ゼロタッチ登録のメーカー CA と出荷時証明書）、internal/gateway、internal/client、
               cmd/*（margo-gateway、margo-wfm-client、margo-device-sim、margo-demo-app、margo-pkg）
ui/            アプリケーションカタログ UI
platform/      デバイス所有者のプラットフォーム部品（MicroShift 用のクラスタ内 OTEL collector の Helm chart）
images/        Containerfile（gateway、client、ui、demo-app）
packages/      サンプル Application Package（margo.yaml + resources、Compose Archive、Helm chart）
tools/         補助ツール
references/    Margo 仕様（本体、Compose と Helm のデプロイ技術の仕様）と flightctl のソース（参照のみ。tools/fetch-references.sh で取得、git 管理対象外）
.state/        生成物（証明書の基盤・設定・DB・レジストリ・VM 鍵、git 管理対象外）
```

## ドキュメント

すべての文書は [docs/](docs/README.md) にあります。構成は flightctl の docs に合わせ、利用者向けと開発者向けに分けています。

はじめての人は、[はじめに](docs/user/introduction.md) で Margo の基本とこのデモの全体像をつかんでください。
動かすときは [インストール](docs/user/README.md#インストール) を、操作するときは [使い方](docs/user/README.md#使い方) を読みます。
自分のアプリを作るなら [Application Package を作る](docs/user/building/building-application-packages.md) が、API・コマンド・設定・エラーコードを調べるなら [リファレンス](docs/user/README.md#リファレンス) が入口です。
ソースの構成・ビルド・内部設計は [開発者向けドキュメント](docs/developer/README.md) にあります。
