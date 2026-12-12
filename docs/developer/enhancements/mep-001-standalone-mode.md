**日本語** | [English](mep-001-standalone-mode.en.md)

# 設計提案 001: standalone モードを既定にする

<!-- 設計提案（Margo Playground Enhancement Proposal）。形式は references/flightctl/docs/developer/enhancements/ の Enhancement Proposal に合わせています -->

- 状態: 実装済み（implemented）
- 作成日: 2026-12-11
- 関係する資料: [deployment-modes.md](../architecture/deployment-modes.md)、[architecture.md](../architecture/architecture.md)、[設計提案 002](mep-002-flightctl-adapter.md)

> 注: この設計提案を書いた時点の flightctl モードでは、flightctl が Margo 管理クライアントをデバイスに配っていました。その後[設計提案 002](mep-002-flightctl-adapter.md)で、flightctl モードのデバイスからクライアントをなくし、ゲートウェイの flightctl アダプターがクライアントの役割を受け持つ構成に変えました。この文書の flightctl モードの説明は、変更前の構成です。

## 概要

この設計提案（Margo Playground Enhancement Proposal）は、Margo だけで動く「standalone モード」を既定の構成にすると決めた記録です。flightctl を下位に置く構成は「flightctl モード」として残します。

既定の構成は standalone モード（`SOUTHBOUND=none`）で、Margo 管理クライアントが自分でワークロード（デバイスで動くアプリ）を入れます。flightctl モードは、`MARGO_MODE=flightctl` で引き続き構築できます。2 つのモードを行き来できるように、インストール済みのモードを削除する `deploy/uninstall.sh` も用意します。

## 動機

最初の実装では、ゲートウェイが Margo のあるべき状態（Desired State）を flightctl のデバイス仕様に変換し、インストールは flightctl エージェントに任せていました。次の図は、その構成と、この設計提案で目指す構成を並べたものです。

```mermaid
flowchart LR
    subgraph before["変更前（flightctl だけ）"]
        g1["Margo ゲートウェイ"] --> f1["flightctl サーバー"] --> a1["flightctl エージェント"]
        a1 --> w1["ワークロードを入れる"]
        a1 --> c1["Margo クライアント<br/>（観測と報告だけ）"]
    end
    subgraph after["変更後（standalone が既定）"]
        g2["Margo ゲートウェイ"] -- "ワークロード管理 API（相互 TLS）" --> c2["Margo クライアント"]
        c2 --> w2["ワークロードを自分で入れる"]
    end
```

変更前の図では、Margo クライアントが脇役に回っています。ワークロードを入れるのは flightctl エージェントで、Margo クライアントは様子を見て報告するだけでした。

この構成には 3 つの問題がありました。

1 つ目は、仕様の流れを見せられないことです。デバイスで実際にワークロードを入れていたのは、Margo 仕様の外のソフトウェアでした。そのため「クライアントがあるべき状態を適用する」流れ（[Deployment Workflow](https://docs.margo.org/specification/margo-management-interface/desired-state/#deployment-workflow)）を見せられませんでした。Margo を学ぶためのデモとしては、いちばん大事なところが見えない状態です。

2 つ目は、重いことです。flightctl の制御プレーン（API、worker、periodic、delta-worker、PostgreSQL、Valkey）とエージェントが必要で、構築に時間がかかりました。問題が起きたときの切り分けも難しくなっていました。

3 つ目は、Margo だけで完結しないことです。デバイス設定（ポーリング間隔、停止期間、子ターゲットなど）や登録トークンの配布が flightctl に頼っていました。

一方で、既存のフリート管理ソフトと Margo を組み合わせる構成にも、見せる価値があります。そこで flightctl モードは残します。その後の位置付けは、[設計提案 002](mep-002-flightctl-adapter.md)で「既存のソフトウェアを Margo 仕様に準拠させる構成」に整理しました。

### 目標

この設計提案の目標は次のとおりです。

- 既定の `deploy/up.sh` で、flightctl なしに Margo だけで一通りのデモが動くこと
- ワークロード管理 API（Workload Management API）と証明書発行サービス（Margo Identity Service）の振る舞いが、2 つのモードで変わらないこと
- Margo 文書で運べないデバイス設定を、仕様の拡張の仕組み（`x-<name>-extensions`、[Specification Extensions](https://docs.margo.org/specification/extensibility/specification-extensions/)）に沿って、ワークロード管理 API と同じ相互 TLS で配ること
- デバイスの鍵がデバイスの外に出ない enrolled モード（[Acquisition Modes](https://docs.margo.org/specification/identity/credential-provisioning/#acquisition-modes)）で身元証明書（SPIFFE Verifiable Identity Document）を取得できること
- flightctl モードも `MARGO_MODE=flightctl deploy/up.sh` で構築できること
- `deploy/uninstall.sh` でモードを削除し、Margo の層（レジストリ、UI、証明書の基盤、カタログ、デバイスのアイデンティティ）を残したまま別のモードに切り替えられること
- flightctl のソース（`references/flightctl`）を変更しないこと

### 目標としないこと

範囲を広げすぎないために、いくつかのことは扱いません。

2 つのモードを同時に動かすことは、このデモでは扱いません。稼働中のデプロイをモードをまたいで引き継ぐこともしません。切り替えのときは、いったんすべて削除します。

standalone モードでの installed モード（管理サーバーが作った鍵の配布）も対象外です。鍵を安全に届ける配布経路がないためです。また、本番向けのデバイス準備の仕組み（FDO など）も扱いません。ブートストラップスクリプトは、デモ用の簡易な方法です。

## 提案

ゲートウェイの環境変数 `SOUTHBOUND` に `none` を加え、これを既定にします。`none` のとき、ゲートウェイは flightctl クライアントを作らず、変換処理もしません。

デバイスの側では、デバイス所有者がブートストラップスクリプトを実行するところから始まります。次の図は、デバイスが管理サーバー（Workload Fleet Manager）に登録されてから、自分でアプリをインストールするまでの流れです。

```mermaid
sequenceDiagram
    autonumber
    participant OW as デバイス所有者<br/>（60-standalone-devices.sh）
    participant GW as 管理サーバー
    participant DV as デバイス
    OW->>GW: POST /wfm/v1/clients（受け入れリストに追加）
    OW->>GW: GET /wfm/v1/clients/{id}/bootstrap
    GW-->>OW: スクリプト（毎回新しい使い捨ての登録トークン入り）
    OW->>DV: root で実行
    DV->>DV: client.yaml・初期信頼アンカー・トラストバンドル・トークンを置き<br/>管理クライアントと collector を Quadlet で起動
    DV->>GW: POST /enroll/v1/svid（デバイスで作った鍵の発行申請）
    GW-->>DV: 身元証明書
    DV->>GW: GET /api/v1/x-margo-demo-extensions/client-config
    DV->>GW: State Manifest をポーリング
    DV->>DV: podman-compose / helm で自分でインストール
```

図の後半は、Margo 仕様の流れそのものです。デバイスは身元証明書を受け取り、指示書一覧（State Manifest）を取りに行き、自分でインストールします。flightctl はどこにも出てきません。

UI のターミナルも変わります。flightctl のリモートコンソールの代わりに、デバイス所有者の保守鍵による SSH をゲートウェイが中継します。

### ユーザーストーリー

この提案は、2 種類の人を想定しています。

1 人目は、Margo 仕様を学びたい人です。flightctl を知らなくても、`deploy/up.sh` だけで、アプリの公開からデバイスへのインストールまでを Margo の API だけで確かめたいと考えています。

2 人目は、既存のフリート管理ソフトに Margo を載せる方法を説明したい人です。`deploy/uninstall.sh` のあとに `MARGO_MODE=flightctl deploy/up.sh` を実行し、同じカタログと同じデバイスで flightctl モードを見せたいと考えています。

### 注意点と制約

Margo 仕様は、デバイスの準備方法、デバイス設定の配布、遠隔シェルを定めていません。そのため、standalone モードのブートストラップスクリプト、`client-config` 拡張、SSH ターミナルは、どれもこのデモ独自の仕組みです。`client-config` 拡張は、仕様の拡張キーの規則に沿って `x-margo-demo-extensions` という名前にしています。

ブートストラップスクリプトには秘密情報（登録トークン）が入っています。実行するまでは秘密として扱ってください。

### リスクと対策

想定したリスクは 3 つです。

まず、モードが混ざった状態で構築してしまうおそれがあります。これを防ぐため、`.state/mode` にインストール済みのモードを記録し、`up.sh` は違うモードの構築を拒否します。また `60-standalone-devices.sh` は、VM で flightctl エージェントが動いていれば、`uninstall.sh` を先に実行するよう案内して終了します。

次に、モードを削除してもワークロードが残るおそれがあります。そこで `uninstall.sh` は、まず管理サーバー経由で全デプロイを外します。そのあと各 VM で、Margo の Compose プロジェクトと Kubernetes 名前空間を削除します。

最後に、クライアントの更新がデバイスに届かないおそれがあります。standalone モードでは、`deploy/30-margo.sh --only client` のあとに `deploy/60-standalone-devices.sh --update` でクライアントを再起動し、新しいイメージを取得させます。

## 設計の詳細

各コンポーネントの実装は [deployment-modes.md](../architecture/deployment-modes.md) にまとめています。ここでは、どこでモードを分けているかを要点だけ記録します。

ゲートウェイは `Gateway.Standalone()`（`g.Fctl == nil`）で分岐します。standalone 専用の処理は `standalone.go`（`apiRegisterClient`、`apiBootstrap`、`handleClientConfig`）にあります。flightctl 専用の API（登録申請、エージェント設定）は、standalone では 409 を返します。`GET /wfm/v1/info` はモード（`mode`）を返します。

クライアントは、設定の `flightctlManaged` で分岐します（設計提案 002 以降、`true` の経路は使われません）。standalone 専用の処理は `internal/client/standalone.go`（`syncExt`、`applyExt`、`applyPlatform`、`applyHost`、`removeHost`）にあり、`Runtime.Adopt` / `Remove` から呼びます。

デプロイスクリプトでは、`env.sh` が `MARGO_MODE` を決めます。`up.sh` はモードに応じて `20-flightctl.sh` か `60-standalone-devices.sh` を実行し、`30-margo.sh` は `SOUTHBOUND` と SSH 鍵のマウントを切り替えます。

UI は、起動時に `/info` の `mode` を読みます。そのうえで、`isFctl()` と `byMode()` で画面と説明文を出し分けます。

### モードの切り替え

モードを切り替えるときは、必ず「Margo の層だけ」の状態を経由します。次の図は、その行き来を描いたものです。

```mermaid
flowchart LR
    s["standalone<br/>インストール済み"] -- "deploy/uninstall.sh" --> m["Margo の層だけ<br/>（.state/mode なし）"]
    m -- "MARGO_MODE=flightctl deploy/up.sh" --> f["flightctl<br/>インストール済み"]
    f -- "deploy/uninstall.sh" --> m
    m -- "deploy/up.sh" --> s
```

真ん中の状態では、レジストリ、UI、証明書の基盤、カタログ、デバイスのアイデンティティが残っています。そのため、切り替えのたびにすべてを作り直す必要はありません。

## 実装の履歴

- 2026-12-11: `SOUTHBOUND=none` と standalone モードを実装し、既定にしました。flightctl モードは `MARGO_MODE=flightctl` で構築できる形で残しました。`deploy/uninstall.sh` を追加しました。
- 2026-12-11: [設計提案 002](mep-002-flightctl-adapter.md)で、flightctl モードを flightctl アダプター方式に変えました。

## 欠点

この設計には代償もあります。2 つのモードの分岐が、ゲートウェイ、クライアント、スクリプト、UI のすべてに入ります。そのため、何かを変えるたびに両方のモードを確かめる必要があります。

また standalone モードでは、flightctl が提供していたデバイスの状態（OS の更新状況など）や、エージェント主導のコンソールが使えません。代わりに、プロファイルのベンダー拡張でホストの情報を報告し、SSH でターミナルを提供しています。

## 代替案

ほかに 3 つの案を検討し、どれも採用しませんでした。

flightctl モードだけを残す案は、変更が要らないのが利点です。しかし、Margo クライアントがワークロードを適用する流れを見せられず、デモが flightctl に頼り続けます。

flightctl モードを削除する案は、構成が単純になります。しかし、既存のフリート管理ソフトに Margo を載せる例を失います。flightctl のソースは変えず、設定だけで連携しているので、残す費用は小さいと判断しました。

デバイス設定を `client.yaml` の書き換えだけで配る案は、新しい API が要らないのが利点です。しかし standalone モードには、flightctl のような配布経路がありません。設定を変えるたびにデバイスへログインすることになります。ワークロード管理 API と同じ相互 TLS のベンダー拡張で配れば、Margo の認証と認可をそのまま使えるので、こちらを採用しました。
