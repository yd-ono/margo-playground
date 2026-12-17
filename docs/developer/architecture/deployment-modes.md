**日本語** | [English](deployment-modes.en.md)

# デプロイモード

このデモには、standalone モード（既定）と flightctl モードの 2 つの構成があります。この文書では、2 つのモードがなぜあり、どこが違い、その違いがゲートウェイ、クライアント、デプロイスクリプト、UI のどこで実装されているかを説明します。モードに関わるコードを変えるときは、まずここを読んでください。

設計の経緯は、[設計提案 001](../enhancements/mep-001-standalone-mode.md)（standalone モードを既定にする）と [設計提案 002](../enhancements/mep-002-flightctl-adapter.md)（flightctl モードをアダプター方式にする）に記録しています。

## 2 つのモードがある理由

Margo 仕様を確かめたい人には、2 種類の関心があります。1 つは「仕様どおりに作ると、どう動くのか」という関心です。もう 1 つは「いま使っているフリート管理ソフトウェアを、Margo に対応させられるのか」という関心です。このデモは、それぞれに 1 つずつ構成を用意しました。

standalone モードは、Margo 仕様を完全に再現するリファレンス構成です。アプリを配る管理サーバー（Workload Fleet Manager）も、デバイス側の Margo 管理クライアントも、このデモが仕様どおりに実装したものです。両者は相互 TLS と身元証明書（SPIFFE Verifiable Identity Document）を使うワークロード管理 API（Workload Management API）でやり取りし、クライアントがワークロードを自分で入れます（`podman-compose`、`helm`）。仕様のすべての振る舞いをここで確かめられるので、既定はこちらです。

flightctl モードは、既存のソフトウェア（flightctl）を Margo 仕様に準拠させる構成です。Margo Gateway が上位に立ち、その下のサーバーとエージェントは flightctl だけです。デバイスに Margo 管理クライアントはありません。クライアントの役割は、ゲートウェイの中の「flightctl アダプター」が受け持ちます。flightctl のソースには一切手を入れていません。

つまり、standalone は「Margo そのもの」を見せ、flightctl は「Margo への橋渡し」を見せる構成です。

## 構成の違い

2 つのモードで、Margo の北側（UI、管理 API、カタログ、デプロイの状態の意味）は変わりません。変わるのは、管理サーバーとデバイスのあいだの運び方だけです。下の図は、共通の北側から 2 つの南側が枝分かれする様子を描いたものです。

```mermaid
flowchart TB
    subgraph north["共通の北側"]
        ui["UI・管理 API・カタログ"]
        core["管理サーバーの中核<br/>（デプロイ、State Manifest、状態の記録）"]
        ui --> core
    end
    subgraph sa["standalone（SOUTHBOUND=none）"]
        wm["ワークロード管理 API（相互 TLS）"]
        cl["デバイス：Margo 管理クライアント"]
        wm <--> cl
    end
    subgraph fc["flightctl（SOUTHBOUND=flightctl）"]
        tr["translate.go<br/>（デバイス仕様に変換）"]
        ad["adapter.go<br/>（状態を Margo に変換）"]
        fs["flightctl サーバー"]
        ag["デバイス：flightctl エージェント"]
        tr --> fs
        fs --> ad
        fs <--> ag
    end
    core --> wm
    core --> tr
    ad --> core
```

standalone では、管理サーバーの中核とワークロード管理 API がまっすぐつながり、その先にクライアントがいます。flightctl では、行きを `translate.go` が、帰りを `adapter.go` が受け持ち、あいだに flightctl が挟まります。どちらの場合も、状態は同じ中核に戻ってきます。そのため UI からは、2 つのモードが同じ Margo の管理サーバーに見えます。

## 何が違って見えるか

2 つのモードの違いを、デバイス、ワークロード、運用の順に見ていきます。

### デバイスの上

standalone モードのデバイスでは、Margo 管理クライアントと OpenTelemetry collector が動きます。クライアントは enrolled モードの身元証明書を持ち、ワークロード管理 API でゲートウェイと話します。登録トークンは、ブートストラップスクリプトに含めて届けます。

flightctl モードのデバイスで動くのは、flightctl エージェントだけです。collector とワークロードは、エージェントが入れます。デバイスは Margo の資格情報を持たず、その身元は flightctl のものです。管理サーバーとデバイスのあいだは、flightctl の API とエージェントがつなぎます。

### ワークロードと状態

standalone モードでは、ワークロードをクライアントがインストールします。デバイスの特性（Profile）はクライアントが `PUT /api/v1/profile` で、デプロイ状況（Deployment Status）は `POST .../status` で報告します。

flightctl モードでは、ワークロードを flightctl エージェントがインストールします。Profile は、アダプターが flightctl のデバイス状態（`status.systemInfo` など）から作ります。デプロイ状況も、アダプターが flightctl のアプリの状態から作ります。

see-thru ゲートウェイの子は、standalone モードでしか使えません。子へのデプロイは、ゲートウェイ役のクライアントが自分で適用するものだからです。flightctl モードで子のターゲットへデプロイすると、`SyncClient` が「standalone モードの see-thru ゲートウェイの管理クライアントが必要」というエラーにします。状態は `FLEET_MANAGER_REJECTED` の failed になります。

### 準備と運用

デバイスの準備の仕方も違います。standalone モードでは、`POST /wfm/v1/clients` で登録し、`GET /wfm/v1/clients/{id}/bootstrap` で得たスクリプトを VM で実行します（`60-standalone-devices.sh`）。flightctl モードでは、flightctl エージェントの登録申請を承認します。自動承認もでき、役割は常に `device` です。

デバイスの設定（ポーリング、停止期間、配下の機器）は、standalone モードではベンダー拡張 `GET /api/v1/x-margo-demo-extensions/client-config`（相互 TLS）で配ります。flightctl モードにはこの仕組みがなく、設定の変更は 409 になります。エージェントは flightctl の更新方針に従います。

観測基盤の設定は、standalone モードではクライアントが collector の設定と chart を更新します。flightctl モードでは、flightctl がデバイス所有者のプラットフォーム（collector のアプリと設定ファイル）として配ります。

UI のターミナルは、standalone モードではデバイス所有者の保守鍵を使った SSH の中継です。flightctl モードでは、flightctl リモートコンソールの中継です。デバイスを廃止するときは、standalone モードでは受け入れリストから削除し、以後は 403 になります。flightctl モードでは、それに加えて flightctl でもデバイスを decommission します。

### ユーザーストーリーの機能

ゼロタッチ登録（`ztp.go`）は standalone モードの機能です。flightctl モードでは、出荷時証明書（Initial Device Identifier）での登録も `GET /ztp/image` も 409 を返します。代わりに、flightctl の登録申請と自動承認を使います。

デバイスシミュレーターも standalone モードだけです。flightctl モードでは `margo-device-sim` を起動せず、`POST /simulator/devices` は 409 です。

フリートのポリシー（`fleet.go`）は、どちらのモードでも使える作りです。ただし flightctl モードでは、拠点の設定 `PUT /fleet/settings` が flightctl のデバイスを `skipped` にします。

## ゲートウェイ

ゲートウェイは、`SOUTHBOUND` が `flightctl` のときだけ flightctl のクライアント（`g.Fctl`）を作ります。そして `Gateway.Standalone()` は、`g.Fctl == nil` を返すだけの関数です。コードの各所は、この 1 つの関数で分岐します。

```go
// Standalone reports whether the WFM runs without a fleet manager underneath.
func (g *Gateway) Standalone() bool { return g.Fctl == nil }
```

モードの判定を 1 か所に集めておくと、新しい分岐を足すときに迷いません。次の表は、いまモードで振る舞いが変わる場所の一覧です。モードに関わる変更をするときに、影響する場所を探すために引いてください。

| 場所 | standalone のとき | flightctl のとき |
|---|---|---|
| `Run()` | `enrollmentLoop` と `adapterLoop` を起動しません | 登録申請の自動承認ループ（`enrollmentLoop`）と flightctl アダプター（`adapterLoop`）を起動します |
| `apiInfo` | `mode: "standalone"`、`southbound: ""` | `mode: "flightctl"`、flightctl API の URL |
| `apiRegisterClient`（`POST /clients`） | デバイスを登録し、`enrolled` にします | 409 |
| `apiBootstrap`（`GET /clients/{id}/bootstrap`） | ブートストラップスクリプトを返します（毎回新しい登録トークン） | 409 |
| `apiEnrollments` | 空の配列を返します | flightctl の登録申請を返します |
| `ApproveEnrollment`、`apiReject` | 409 | flightctl で承認または拒否します。承認時は役割を `device` にし、SPIFFE ID と登録トークンを持たせません |
| `apiAgentConfig` | 409（ブートストラップを使うよう案内） | flightctl エージェントの設定を返します |
| `apiClientAction` の `acquisition: installed` | 409（鍵を届ける経路がないため） | 409（`rotate-svid`、`acquisition`、`reenroll`、`sign-csr` はすべて 409） |
| `apiClientSettings`（`PUT /clients/{id}/settings`） | 設定を保存し、client-config 拡張で配ります | 409 |
| `SyncClient` | すぐに戻ります | デバイス仕様を置き換えます（プラットフォームとワークロードだけ） |
| `apiConsole` | `consoleSSH` で SSH 中継 | flightctl コンソールの中継 |
| `apiDevices`、`apiClient` | flightctl の情報を付けません | flightctl のデバイス状態を付けます |
| `apiDecommission` | 記録だけ削除します | flightctl でも decommission します |
| `deliveryChannel()` | イベント文に「client-config 拡張」と書きます | 「flightctl」と書きます |

表のほかに、気をつけたい点が 3 つあります。まず、あるクライアントが flightctl モードで登録したデバイスかどうかは、`ClientRecord.Adapted()`（`FlightctlDevice` が空でない）で判断します。モード全体の判定（`Standalone()`）と、個々のクライアントの判定（`Adapted()`）は別物です。

次に、`handleClientConfig`（ベンダー拡張）は、モードに関係なくワークロード管理 API に登録されています。ただし、これを取得するのは standalone モードのクライアントだけです。

最後に、ワークロード管理 API そのものは両方のモードで動きます。flightctl モードでも、API プレイグラウンド、準拠テスト、外部のクライアントがこの API を使います。

## flightctl アダプター

flightctl モードでは、ゲートウェイの `adapterLoop`（`adapter.go`）が 10 秒ごとに各 flightctl デバイスの状態を取得します。そして、管理クライアントの役割を代わりに果たします。アダプターが作るものは 3 つです。

1 つ目は Profile です。元にするのは、flightctl エージェントが集めた `status.systemInfo` です。アーキテクチャ、CPU コア数、メモリー量、BIOS ベンダー、製品名、シリアル番号、既定のネットワーク、ホスト名、カーネル、OS、エージェントのバージョンが入っています。これに、デバイス所有者のカスタム情報（`margoStorageAvailableGiB`、`margoMemoryAvailableGiB`）を合わせます。保存は `PUT /api/v1/profile` と同じ形です。ホストの情報は拡張 `x-margo-demo-extensions.host` に入れ、`agent` を `flightctl-agent (via Margo Gateway adapter)` にします。

2 つ目はデプロイ状況です。flightctl のアプリの状態から作り、`POST .../status` と同じ処理（`applyStatusLocked`）で記録します。3 つ目はイベントで、上の 2 つを `flightctl` チャネルに `ADAPT` として記録します。

逆向き、つまりあるべき状態の受け渡しは、`translate.go` の `SyncClient` が行います。flightctl に渡すのは、各デプロイのワークロードと、collector の compose アプリ `margo-otel-collector` です。設定ファイル `/etc/margo/otel-collector.yaml` と `/etc/containers/containers.conf.d/50-margo-otel.conf` も渡します。Kubernetes のデバイスには、Helm アプリ `margo-otel-k8s` も渡します。

一方、渡さないものもはっきり決めています。Margo クライアント、`/etc/margo/client.yaml`、身元証明書、登録トークン、トラストバンドルです。これが「デバイスに Margo 管理クライアントはない」ということの実体です。

状態の対応表と設計の詳細は、[gateway.md](gateway.md#flightctl-アダプター)、[設計提案 002](../enhancements/mep-002-flightctl-adapter.md)、[デプロイの状態](../../user/references/deployment-statuses.md#flightctl-モードでの状態の対応)を参照してください。

## 管理クライアント

Margo 管理クライアントを使うのは standalone モードだけです。flightctl モードのデバイスには、クライアントを入れません。

ただし、クライアントのコードには、以前の flightctl モード向けの分岐が残っています。以前は flightctl がクライアントを配っていたからです。クライアントは設定の `flightctlManaged` でモードを判断し、`standalone()` は `!c.cfg.FlightctlManaged` を返します。今のゲートウェイは常に `flightctlManaged: false` を書くので、古い経路は使われません。

参考までに、古い経路（`flightctlManaged: true`）では次のように振る舞います。`Run()` の起動時に受け入れ済みのデプロイを適用し直さず、ループの中でも `syncExt` と `applyPlatform` を実行しません。`applyExt` は何もせず、設定は `client.yaml` で届く前提です。

`Runtime.Adopt` と `Runtime.Remove` も何もせず、適用と削除はエージェントに任せます。`hostProject` は `AppName()` をそのまま使わず、flightctl エージェントと同じ命名（`flightctlProject`）で観測します。`hostExtension` は `mode: "flightctl"` を報告します。standalone の経路では、これらがすべて逆になります。

## デプロイスクリプト

モードは環境変数 `MARGO_MODE` で指定し、インストールしたモードを `.state/mode` に記録します。モードで振る舞いが変わるスクリプトは次のとおりです。

- `up.sh` は、standalone なら `60-standalone-devices.sh` を、flightctl なら `20-flightctl.sh` を実行します。
- `20-flightctl.sh` は flightctl モードだけで実行し、flightctl の制御プレーンを起動します。
- `30-margo.sh` は、ゲートウェイに渡す `SOUTHBOUND` と、マウントするもの（SSH 鍵か flightctl の CA か）を変えます。
- `50-edge-vms.sh` は、standalone なら VM を作るだけです。flightctl なら、flightctl エージェントとデバイス所有者の設定も入れます。
- `60-standalone-devices.sh` は、standalone モードで管理クライアントを入れます。flightctl モードでは何もせずに終わります。
- `uninstall.sh` は、クライアントとワークロードを削除します。flightctl モードでは、加えて flightctl のコンテナと DB も削除します。

### env.sh

モードの決め方は、`env.sh` の 2 行に集約されています。

```bash
INSTALLED_MODE="$(cat "${STATE_DIR}/mode" 2>/dev/null || true)"
export MARGO_MODE="${MARGO_MODE:-${INSTALLED_MODE:-standalone}}"
```

`MARGO_MODE` を指定しなければ、インストール済みのモードを使います。それもなければ `standalone` です。この順序のおかげで、インストールしたあとに個別のスクリプト（`30-margo.sh --only gateway` など）を実行しても、同じモードで動きます。

### up.sh

`up.sh` は、構築を始める前にモードを 2 回確かめます。下の図は、その判断と、その後に呼ぶスクリプトの順序です。

```mermaid
flowchart TD
    A["up.sh"] --> B{"MARGO_MODE は<br/>standalone か flightctl か"}
    B -- "どちらでもない" --> X1["終了"]
    B -- "どちらか" --> C{"INSTALLED_MODE があり<br/>MARGO_MODE と違うか"}
    C -- "違う" --> X2["uninstall.sh を先に実行するよう案内して終了"]
    C -- "同じ・なし" --> D["10 → 20（flightctl のみ）→ 30"]
    D --> E[".state/mode に書く"]
    E --> F["50 → 60（standalone のみ）"]
```

2 つ目の確認があるので、別のモードが入っている環境に上書きで構築してしまうことはありません。モードを変えたいときは、必ず `uninstall.sh` を先に実行します。

### 30-margo.sh

`30-margo.sh` の中では、`start_gateway` がモードに応じてゲートウェイの環境変数を変えます。

flightctl モードでは、`SOUTHBOUND=flightctl`、`FLIGHTCTL_API`、`FLIGHTCTL_CA`、`FLIGHTCTL_AGENT` を渡し、flightctl の CA をマウントします。さらに、レジストリの CA を flightctl の信頼ストアに加えます。flightctl の worker が、レジストリの chart を描画できるようにするためです。

standalone モードでは、`SOUTHBOUND=none` を渡します。そして、保守用の SSH 鍵 `.state/vms/id_ed25519` を `/ssh/id_ed25519` にマウントします。鍵がなければ作ります。

### 50-edge-vms.sh と 60-standalone-devices.sh

`50-edge-vms.sh` は、flightctl モードのときだけ VM に flightctl エージェントを入れます。登録の設定は、ゲートウェイの `GET /wfm/v1/provisioning/agent-config` から作ります。

あわせて、デバイス所有者の設定として 2 種類のファイルを置きます。1 つは、エージェントが集める `system-info` の一覧（`cpuCores`、`cpuProcessors`、`cpuModel`、`memoryTotalKb`、`biosVendor` など）を書いた `/etc/flightctl/conf.d/50-margo-system-info.yaml` です。もう 1 つは、空きストレージと使えるメモリーを GiB で返すスクリプト `/usr/lib/flightctl/custom-info.d/margoStorageAvailableGiB` と `margoMemoryAvailableGiB` です。

どちらも設定ファイルなので、flightctl のソースは変更しません。新しく作る VM にも、登録済みの VM にも適用します。

`60-standalone-devices.sh` は、`MARGO_MODE` が `standalone` でなければ終了します。また、VM で `flightctl-agent` が動いていれば、`uninstall.sh` を先に実行するよう案内して終了します。

### uninstall.sh

`uninstall.sh` は、インストール済みのモードだけを削除します。Margo の層（レジストリ、UI、証明書の基盤、カタログ、デバイスのアイデンティティ）は残すので、続けて別のモードを `up.sh` で入れられます。下の図は、削除の順序です。

```mermaid
sequenceDiagram
    autonumber
    participant U as uninstall.sh
    participant GW as margo-gateway
    participant VM as 各 VM
    participant H as ホスト
    U->>GW: POST /wfm/v1/demo/reset（カタログは残す）
    U->>U: デバイスのアンインストールを最大 2 分待つ
    U->>VM: flightctl エージェント・管理クライアント・collector・<br/>m- / child- の Compose・margo- 名前空間・/etc/margo・/var/lib/margo を削除
    U->>VM: systemctl reset-failed
    U->>H: margo-gateway コンテナを削除（状態は残す）
    opt flightctl モード
        U->>H: flightctl のコンテナ・DB ボリューム・.state/flightctl・ファイアウォールの穴を削除
    end
    U->>H: .state/mode を削除
```

最初にデモのリセットを呼ぶのがポイントです。まずデバイス自身にアプリを片付けさせ、それでも残ったものを VM の上で直接消します。

`uninstall.sh` には次のオプションがあります。

- `--mode`: 記録と違うモードを指定します。
- `--all`: Margo 層のコンテナも削除します。
- `--vms`: VM も削除します。
- `--purge`: すべての生成物も削除します。
- `-y`: 確認しません。

`.state/mode` がないときは、`margo-flightctl-api` コンテナがあるかどうかでモードを推定します。

### モードを切り替える手順

モードの切り替えは、削除してから構築し直す 2 段階です。

```bash
deploy/uninstall.sh                    # インストール済みのモードを削除
MARGO_MODE=flightctl deploy/up.sh      # 別のモードで構築
```

下の図は、環境がとりうる状態と、それを移すコマンドを描いたものです。

```mermaid
stateDiagram-v2
    direction LR
    [*] --> standalone: deploy/up.sh
    standalone --> Margo層だけ: uninstall.sh
    Margo層だけ --> standalone: up.sh
    Margo層だけ --> flightctl: MARGO_MODE=flightctl up.sh
    flightctl --> Margo層だけ: uninstall.sh
```

図の `up.sh` と `uninstall.sh` は、どちらも `deploy/` にあるスクリプトです。

standalone と flightctl のあいだを直接行き来する矢印はありません。必ず「Margo 層だけ」の状態を通ります。

## UI

UI も、同じ画面のままモードに合わせて振る舞いを変えます。起動時に `GET /wfm/v1/info` を呼び、`mode` を `env.mode` に入れてからルーティングを始めます（`app.js`）。判定用のヘルパーは `lib.js` にあります。

```js
export const env = { mode: 'standalone' };
export const isFctl = () => env.mode === 'flightctl';
export const byMode = (fctl, standalone) => (isFctl() ? fctl : standalone);
```

`env.mode` の値は、`/info` の結果で決まります。取得に失敗したときは、初期値の `standalone` のままです。応答に `mode` がないときは `flightctl` として扱い、`mode` があればその値を使います。

`isFctl()` は、画面の部品を出すかどうかを決めるのに使います。たとえば、デバイス一覧の「デバイスを登録」ボタンは standalone だけに出し、「管理サーバーの設定」画面の「登録申請の自動承認」は flightctl だけに出します。flightctl モードのデバイスでは、SPIFFE ID の代わりに flightctl のデバイス名を出します。アイデンティティ、ポーリングと停止期間、配下の機器のタブは出しません。

`byMode(flightctl向け, standalone向け)` は、説明文や通知文を出し分けるのに使います。設定を保存したあとの通知や、ターミナルに接続したときのメッセージがその例です。

## 改修するときの勘所

モードに関わる変更で迷ったら、次の点を思い出してください。

新しい分岐は `Standalone()` か `Adapted()` で書きます。`SOUTHBOUND` の文字列を直接比べる分岐を増やすと、判定がばらばらになります。

デバイスとの新しいやり取りを足すときは、両方のモードで誰がそれを担うかを決めてください。standalone ではクライアントが、flightctl ではアダプターか `SyncClient` が担います。片方にしかない機能なら、もう片方のモードでは 409 を返すのがこのコードの決まりです。

flightctl モードの機能を足すときも、flightctl のソースは変えません。足りない情報は、`50-edge-vms.sh` が置くエージェントの設定とカスタム情報で補います。

UI に部品を足すときは、`isFctl()` で出し分ける必要があるかを確かめてください。flightctl モードで 409 になる操作のボタンを出すと、利用者を戸惑わせます。
