**日本語** | [English](cli-commands.en.md)

# コマンドリファレンス

この文書は、デモを組み立て、動かし、片付けるためのコマンドのリファレンスです。構築の手順を読んでいて「このスクリプトは何をしているのか」「このオプションは何か」を確かめたいときに引いてください。

扱うコマンドは 2 種類あります。1 つは、ホストで実行する `deploy/*.sh` スクリプトです。もう 1 つは、コンテナやデバイスの中で動くバイナリです。Gateway の `margo-gateway`、デバイス側の `margo-wfm-client`、デバイスシミュレーター `margo-device-sim`、サンプルアプリ `margo-demo-app` がこれにあたります。最後に、補助ツール `tools/fctl-api.sh` も説明します。

スクリプトはすべて `deploy/env.sh` を読み込み、内部で `sudo` を使います。

## コマンドの一覧

次の表は、この文書で扱うコマンドの一覧です。コマンド名から各節に移れます。

| コマンド | 主なオプション | すること |
|---|---|---|
| [`deploy/up.sh`](#deployupsh) | `[VM名...]`、`MARGO_MODE=` | デモ全体を一度に構築する |
| [`deploy/down.sh`](#deploydownsh) | `--vms`、`--purge` | コンテナを止めて削除する（デバイス上のワークロードは残る） |
| [`deploy/uninstall.sh`](#deployuninstallsh) | `--mode`、`--all`、`--vms`、`--purge`、`-y` | インストール済みのモードを撤去する（デバイスも片付ける） |
| [`deploy/10-networks.sh`](#deploy10-networkssh) | なし | ネットワークとファイアウォールを用意する |
| [`deploy/20-flightctl.sh`](#deploy20-flightctlsh) | なし | flightctl のコントロールプレーンを作る（flightctl モード） |
| [`deploy/30-margo.sh`](#deploy30-margosh) | `--only gateway\|ui\|client\|charts\|sim` | Margo 層（証明書の基盤、レジストリ、Gateway、観測基盤、UI）を作る |
| [`deploy/40-publish-samples.sh`](#deploy40-publish-samplessh) | なし | サンプルのパッケージを公開してカタログに登録する |
| [`deploy/50-edge-vms.sh`](#deploy50-edge-vmssh) | `[VM名...]` | エッジ VM を作る |
| [`deploy/60-standalone-devices.sh`](#deploy60-standalone-devicessh) | `--update`、`[VM名...]` | VM に Margo 管理クライアントを入れる（standalone） |
| [`deploy/70-ztp-device.sh`](#deploy70-ztp-devicesh) | `--claim`、`--site`、`--line`、`--count`、`--vm [VM名]` | ゼロタッチ登録のデバイスを加える（既定はコンテナデバイス） |
| [`deploy/container-devices.sh`](#deploycontainer-devicessh) | `add`、`remove`、`list`、`restore`、`teardown`、`helper` | コンテナデバイス（bootc のコンテナ）を加える・外す |
| [`deploy/autostart.sh`](#deployautostartsh) | `enable`、`disable`、`status`、`--mode`、`--no-vms` | ホストの再起動後にデモを自動で起動する |
| [`deploy/mode-switch.sh`](#deploymode-switchsh) | `install`、`remove`、`status` | 画面からデプロイモードを切り替えられるようにする |
| [`margo-gateway`](#margo-gateway) | `serve`、`init-pki`、`publish`、`push-compose`、`factory` | Gateway 本体と、パッケージ公開・証明書の基盤・メーカー役の道具 |
| [`margo-wfm-client`](#margo-wfm-client) | `-config` | デバイス側の Margo 管理クライアント（standalone） |
| [`margo-device-sim`](#margo-device-sim) | なし（環境変数） | デバイスシミュレーター（standalone） |
| [`margo-demo-app`](#margo-demo-app) | なし（環境変数） | サンプルアプリのワークロード |
| [`tools/fctl-api.sh`](#toolsfctl-apish) | `<メソッド> <パス> [JSON]` | flightctl の REST API を直接呼ぶ（flightctl モード） |

番号の付いたスクリプトは、ふだんは `deploy/up.sh` がまとめて呼びます。次の図は、`up.sh` が実行する順番です。

```mermaid
flowchart LR
  n["10-networks.sh<br/>ネットワーク"] --> f{"flightctl モード"}
  f -->|"はい"| fc["20-flightctl.sh<br/>flightctl"]
  f -->|"いいえ"| m
  fc --> m["30-margo.sh<br/>Margo 層"]
  m --> p["40-publish-samples.sh<br/>（30-margo.sh から）"]
  p --> mode[".state/mode に記録"]
  mode --> v["50-edge-vms.sh<br/>エッジ VM"]
  v --> s{"standalone モード"}
  s -->|"はい"| sd["60-standalone-devices.sh<br/>管理クライアント"]
  s -->|"いいえ"| auto["autostart.sh<br/>自動起動の登録"]
  sd --> auto
  auto --> cd["container-devices.sh<br/>コンテナデバイスの復元"]
  cd --> done(["完成"])
```

モードによって、途中の 2 か所が分かれます。flightctl モードでは flightctl のコントロールプレーンを先に作り、standalone モードでは最後に各 VM へ管理クライアントを入れます。`70-ztp-device.sh` は `up.sh` に含まれないので、ゼロタッチ登録を試すときに別に実行します。すでにあるコンテナデバイスは、`up.sh` が最後にいまのモードで作り直します。

## 環境変数

スクリプトの動きは、いくつかの環境変数で変えられます。次の表は、その一覧です。

| 変数 | 既定値 | 使うスクリプト | 内容 |
|---|---|---|---|
| `MARGO_MODE` | `.state/mode` の値、なければ `standalone` | 全体 | デプロイモード。`standalone` か `flightctl` |
| `SKIP_BUILD` | `0` | `30-margo.sh` | `1` にすると、すでにあるイメージのビルドを省きます（`--only` 指定時は無視） |
| `FEDORA_MIRROR` | なし（Fedora の metalink で自動選択） | `50-edge-vms.sh`、イメージのビルド | Fedora のリポジトリを固定するミラー（例: `https://ftp.riken.jp/Linux/fedora`） |
| `CENTOS_MIRROR` | `https://mirror.stream.centos.org`（CentOS 公式の配信網） | `50-edge-vms.sh` | CentOS Stream VM のリポジトリのミラー |
| `EPEL_MIRROR` | なし（EPEL の metalink で自動選択） | `50-edge-vms.sh` | EPEL を固定するミラー |
| `MICROSHIFT_TAG` | `5.0.0_202610291612.p0_g0f0de241c_5.0.0_okd_scos.7` | `50-edge-vms.sh` | `edge-02` に入れる MicroShift のリリースタグ |

`deploy/env.sh` が定義する固定値（ポート、アドレス、VM の一覧など）は[設定リファレンス](configuration.md)にあります。

## deploy/up.sh

デモ全体を一度に構築します。番号付きのスクリプトを、モードに合わせて順に呼び出します。

```console
deploy/up.sh [VM名...]
MARGO_MODE=flightctl deploy/up.sh [VM名...]
```

[構築の流れ](#コマンドの一覧)の図の順に実行します。VM 名の引数は、`50-edge-vms.sh` と `60-standalone-devices.sh` にそのまま渡します。

止まるのは 2 つの場合です。`MARGO_MODE` が `standalone` / `flightctl` 以外なら、`MARGO_MODE must be standalone or flightctl` と表示して止まります。別のモードがインストール済みなら、先に `deploy/uninstall.sh` を実行するよう案内します。

最後に `deploy/autostart.sh enable` を呼び、ホストを再起動してもデモが立ち上がるようにします。続けて `deploy/mode-switch.sh install` を呼び、画面からモードを切り替えられるようにします。最後に `deploy/container-devices.sh helper install` と `restore` を呼び、画面からコンテナデバイスを加えられるようにして、すでにあるコンテナデバイスの電源を入れ直します。

## deploy/down.sh

デモのコンテナを止めて削除します。

```console
deploy/down.sh [--vms] [--purge]
```

オプションなしで実行すると、`margo-ui`、`margo-device-sim`、`margo-gateway`、`margo-prometheus`、`margo-otel-central`、`margo-registry`、`margo-flightctl-*` のコンテナを削除します。

コンテナデバイスはコンテナだけを削除し、工場のデータは残します。次の `deploy/up.sh` で作り直されます。

`--vms` を付けると、加えて `margo-` で始まる VM と、そのディスク・シードイメージ、コンテナデバイスも削除します。`--purge` は、`--vms` の内容に加えて次のものを削除します。flightctl の DB ボリューム、`.state` ディレクトリ全体、`margo-edge-direct` のネットワーク定義、podman ネットワーク `margo-net`、libvirt ネットワーク `margo-edge` です。

`down.sh` と `uninstall.sh` は似ていますが、目的が違います。`down.sh` は Gateway に撤去を頼まないので、デバイス上のワークロードと管理クライアントはそのまま残ります。Margo 層のコンテナは消しますが、データは `--purge` まで残ります。`.state/mode` も `--purge` まで残ります。つまり、一時的に止めるためのコマンドです。自動起動の登録は外します（`deploy/autostart.sh disable`）。

一方で `uninstall.sh` は、デバイス上のワークロードと管理クライアントも消します。`--vms` がなければ、SSH で入って片付けます。Margo 層（レジストリ、UI、証明書の基盤、カタログ）は既定で残し、`--all` を付けたときだけコンテナも消します。`.state/mode` は消します。モードを切り替えるときや、きれいに撤去したいときは、こちらを使います。

## deploy/uninstall.sh

インストール済みのモードを撤去します。Margo 層（レジストリ、UI、証明書の基盤、カタログ、デバイスの識別情報）は既定で残すので、続けてもう一方のモードを入れられます。

```console
deploy/uninstall.sh [--mode standalone|flightctl] [--all] [--vms] [--purge] [-y]
```

次の表は、オプションの一覧です。表にないオプションを渡すと、使い方を表示して終了します。

| オプション | 内容 |
|---|---|
| `--mode <モード>` | `.state/mode` の代わりに指定したモードを撤去。記録がなければ `margo-flightctl-api` の有無で判定 |
| `--all` | Margo 層のコンテナ（UI、Prometheus、中央コレクター、レジストリ）も削除 |
| `--vms` | エッジ VM とコンテナデバイスも削除 |
| `--purge` | `--all` と `--vms` に加えて、生成したファイル・ボリューム・ネットワークをすべて削除 |
| `-y` | 確認を省略 |

撤去は、デバイスの上を先に片付け、ホストのコンテナをあとで消す順に進みます。次の図は、その流れです。

```mermaid
flowchart TD
  a["1. 模擬デバイスを消す（standalone）<br/>デモのリセットでデプロイを外す<br/>最大約 2 分待つ"] --> b{"--vms あり"}
  b -->|"いいえ"| c["2. 動いている VM に SSH で入り<br/>Margo と flightctl の部品を削除"]
  b -->|"はい"| c2["VM ごと削除"]
  c --> d["3. margo-gateway などのコンテナを削除"]
  c2 --> d
  d --> e["4. .state/mode を削除"]
```

各段階の中身は次のとおりです。

1. Gateway が動いていれば、standalone モードでは `DELETE /wfm/v1/simulator/devices` で模擬デバイスを消します。続けて `POST /wfm/v1/demo/reset`（`{"catalog": false, "keepDevices": true}`）でフリートのポリシーとすべてのデプロイを外し、最大約 2 分（5 秒 × 24 回）待ちます。
2. `--vms` がなければ、`MARGO_VMS` と `MARGO_ZTP_VMS` の VM（edge-01、edge-02、gw-01、edge-03）のうち、動いているものに SSH で入って部品を削除します。対象は次のとおりです。
   - flightctl エージェントとその設定（デバイス所有者の設定 `/etc/flightctl/conf.d/50-margo-system-info.yaml` と `/usr/lib/flightctl/custom-info.d/margo*` を含む）
   - Margo 管理クライアントと OTEL コレクター（Quadlet の定義 `/etc/containers/systemd/margo-*.container` を含み、systemd の失敗状態も `reset-failed` で消します）
   - Margo のコンテナ、Compose のマニフェスト、`margo-` で始まる Kubernetes 名前空間
   - `/etc/margo`、`/var/lib/margo`、`/etc/containers/containers.conf.d/50-margo-otel.conf`
3. コンテナデバイスのコンテナを削除します（`deploy/container-devices.sh teardown`）。出荷時証明書と受け入れ予約は残るので、次のモードで同じ名前のまま登録し直します。`--vms` のときは、コンテナデバイスそのものを削除します。続けて `margo-gateway` を削除します（状態データは残ります）。standalone モードでは `margo-device-sim` と `.state/margo/sim` も削除します。flightctl モードでは flightctl のコンテナ、DB ボリューム、`.state/flightctl`、firewalld で開けた `7443` / `3443` も削除します。
4. `.state/mode` を削除し、自動起動の登録を外します（`deploy/autostart.sh disable`）。

最初にデモのリセットでデプロイを外すのは、デバイスが自分でワークロードを片付ける時間を取るためです。

## deploy/10-networks.sh

デモが使うネットワークを用意します。podman ネットワーク `margo-net` と libvirt ネットワーク `margo-edge` を作り、firewalld の `libvirt` ゾーンでデモ用のポートを開けます。オプションはありません。

## deploy/20-flightctl.sh

flightctl モード用に、flightctl のコントロールプレーンを upstream のイメージで構築します。オプションはありません。

証明書の基盤は flightctl 同梱の `generate-certificates.sh` で、暗号鍵は `generate-encryption-key.sh` で作ります。DB と KV のパスワードは `.state/flightctl/secrets.env` に生成します。

## deploy/30-margo.sh

Margo 層（証明書の基盤、レジストリ、Gateway、中央の観測基盤、サンプルパッケージ、UI）を構築します。ソースを直したあとに一部だけを作り直すときも、このスクリプトを `--only` 付きで使います。

```console
deploy/30-margo.sh [--only gateway|ui|client|charts|sim]
```

次の表は、オプションごとの動きです。

| オプション | 内容 |
|---|---|
| （なし） | 4 つのイメージをビルドし、証明書の基盤の初期化、レジストリ起動、イメージ・チャートの登録、中央コレクターと Prometheus の起動、Gateway、デバイスシミュレーター（standalone モードのみ）、UI の起動、`40-publish-samples.sh` の実行まで進めます |
| `--only gateway` | Gateway のイメージを作り直して再起動。デバイスシミュレーターも同じイメージで起動し直します |
| `--only sim` | デバイスシミュレーター `margo-device-sim` を起動し直します（ビルドはしません）。flightctl モードではコンテナを削除します |
| `--only ui` | UI のイメージを作り直して再起動 |
| `--only client` | 管理クライアントのイメージを作り直してレジストリに push するだけです。standalone モードでは、続けて `60-standalone-devices.sh --update` を実行してクライアントを再起動します。flightctl モードのデバイスには管理クライアントがないので、影響しません |
| `--only charts` | `platform/charts/margo-otel-k8s` をパッケージにしてレジストリに push |

standalone モードで設定の形式が変わるときは、Gateway より先にクライアントのイメージを配布してください。

## deploy/40-publish-samples.sh

アプリ開発者の立場で、`packages/` のサンプルをレジストリに公開し、管理サーバー（Workload Fleet Manager）のカタログに登録します。オプションはありません。

公開するのは、Compose コンポーネント 4 件と、Helm チャート `line-monitor` 2.1.0 です。アプリケーションパッケージは 5 件で、Hello World 1.0.0 と 1.1.0、Line Monitor 2.1.0 と 2.2.0、Vision Inspector 1.0.0 です。最後に、`POST /wfm/v1/catalog` で 3 つのリポジトリをカタログに登録します。

Hello World 1.1.0 と Line Monitor 2.2.0 は、元のパッケージのバージョンと一部の値を書き換えて作ります。アップグレードと、フリートの段階的な更新を試すためです。手順は [Application Package を作る](../building/building-application-packages.md#公開する) を参照してください。

## deploy/50-edge-vms.sh

デバイス役のエッジ VM を作ります。

```console
deploy/50-edge-vms.sh [edge-01] [edge-02] [gw-01] [edge-03]
```

VM 名を指定すると、その VM だけを対象にします。省くと、`MARGO_VMS` の 3 台（edge-01、edge-02、gw-01）が対象です。ゼロタッチ登録の VM（`MARGO_ZTP_VMS`、`edge-03`）は、名前を指定したときだけ作ります。

`.state/vms/<VM>-firstboot.sh` があれば、cloud-init で VM に置き、準備の最後に実行します。このファイルは `70-ztp-device.sh` が作ります。

すでにある VM の扱いは、モードで違います。standalone モードでは何もしません。flightctl モードでは、エージェントが動いていなければ入れて登録し直します。ただし、standalone のクライアントが動いていればエラーで止まります。

flightctl モードでは、エージェントが動いていても、デバイス所有者の設定がなければ追加し、エージェントを再起動します。デバイス所有者の設定とは、`/etc/flightctl/conf.d/50-margo-system-info.yaml` と `/usr/lib/flightctl/custom-info.d/` のスクリプトです。新しく作る VM には、準備のときにこの設定を置きます。

VM へのログインは `ssh margo@<IP> -i .state/vms/id_ed25519` です。

## deploy/60-standalone-devices.sh

standalone モードで、各 VM に Margo 管理クライアントを入れます。

```console
deploy/60-standalone-devices.sh [--update] [edge-01] [edge-02] [gw-01]
```

オプションなしでは、まず VM の準備完了（cloud-init の終了と podman の有無）を最大 1 時間待ちます。次に `POST /wfm/v1/clients` で登録し、`GET /wfm/v1/clients/{id}/bootstrap` のスクリプトを VM 上で `sudo bash` で実行します。その後、全デバイスがプロファイルを報告するまで最大 5 分待ちます。

`--update` を付けると、各 VM で `systemctl restart margo-wfm-client` を実行します。新しいクライアントイメージを取り込ませるときに使います。

`MARGO_MODE` が `standalone` でないとき、Gateway が動いていないとき、VM で flightctl エージェントが動いているときは、エラーで止まります。

## deploy/70-ztp-device.sh

ゼロタッチ登録のデバイスを加えます。既定ではコンテナデバイスを加え、その場合は `deploy/container-devices.sh add` と同じです（どちらのモードでも使えます）。`--vm` を付けると、ゼロタッチ登録の VM を作ります（standalone モードのみ）。ここからは `--vm` の動きを説明します。1 本のスクリプトで、メーカー、運用者、デバイスの 3 役を順に演じます。

```console
deploy/70-ztp-device.sh [--claim] [--site S] [--line L] [--count N]
deploy/70-ztp-device.sh --vm [--claim] [--site S] [--line L] [edge-03]
```

`--claim` を付けると、VM を起動する前にシリアル番号を受け入れ予約します。付けなければ、デバイスは UI の「受け入れ待ちのデバイス」に現れ、運用者が画面から受け入れる流れを試せます。

`--site`（既定 `Tokyo`）と `--line`（既定なし）は、予約に付けるラベル `site` と `line` です。どちらも `--claim` のときだけ使います。VM 名は `MARGO_ZTP_VMS` にある名前で、既定は `edge-03` です。

次の図は、3 役のやり取りを描いたものです。

```mermaid
sequenceDiagram
  autonumber
  participant F as メーカー役<br/>（margo-gateway factory）
  participant O as 運用者役<br/>（北向き REST）
  participant V as デバイス（VM）
  F->>F: メーカー CA と出荷時証明書を作る
  F->>O: POST /ztp/manufacturers（CA を信頼）
  opt --claim のとき
    O->>O: POST /ztp/claims（VM 名で予約）
  end
  O->>F: GET /ztp/image（共通スクリプト）
  F->>V: 初回起動スクリプトを入れて VM を作る<br/>（50-edge-vms.sh）
  V->>V: 起動後に自分でゼロタッチ登録
```

具体的には、次の順に処理します。

1. Gateway のイメージの `margo-gateway factory idevid` で出荷時証明書（Initial Device Identifier）を発行します。発行元は `.state/factory/northstar` のメーカー「Northstar Industrial Devices」の CA で、なければ作ります。シリアル番号は `NS-EC300-<6 桁の16進>`、型番は `NS-EC300 Edge Controller` で、`.state/factory/northstar/devices/<シリアル番号>/` に書き出します。
2. `POST /wfm/v1/ztp/manufacturers` でメーカーの CA を信頼します。`--claim` のときは、`POST /wfm/v1/ztp/claims` で、名前を VM 名にして予約します。
3. `GET /wfm/v1/ztp/image` の共通スクリプトと出荷時証明書から、初回起動スクリプト `.state/vms/<VM>-firstboot.sh`（`0600`）を作ります。
4. `50-edge-vms.sh <VM>` で VM を作ります。

`MARGO_MODE` が `standalone` でないとき、VM 名が `MARGO_ZTP_VMS` にないとき、`margo-<VM>` がすでにあるときは、エラーで止まります。

## deploy/container-devices.sh

コンテナデバイスを加えたり外したりします。コンテナデバイスは、bootc の OS イメージ（`images/device`）を podman のコンテナとして起動したデバイスで、どちらのモードでもゼロタッチ登録で加わります（[コンテナデバイスで試す](../using/zero-touch-onboarding.md#コンテナデバイスで試す)）。

```console
deploy/container-devices.sh add [--count N] [--claim] [--site S] [--line L]
deploy/container-devices.sh remove <名前>... | --all
deploy/container-devices.sh list
deploy/container-devices.sh restore | teardown | start-all | stop-all | build
deploy/container-devices.sh helper install|remove
```

次の表は、サブコマンドの一覧です。

| サブコマンド | 内容 |
|---|---|
| `add` | `N` 台（既定 1）を買って電源を入れる。`--claim` で名前を付けて受け入れ予約し、`--site` と `--line` は予約とデバイスのラベルになる |
| `remove` | 管理サーバーからデバイスの登録と受け入れ予約を消し、コンテナと工場のデータを削除する。`--all` ですべて |
| `list` | 名前、アドレス、シリアル番号、コンテナの状態、予約の有無、拠点とラインを表示する |
| `restore` | 工場のデータがあるのにコンテナがないデバイスを、いまのモードで作り直す。`deploy/up.sh` が呼ぶ |
| `teardown` | コンテナとストレージを削除し、工場のデータは残す。`deploy/uninstall.sh` と `deploy/down.sh` が呼ぶ |
| `start-all`、`stop-all` | すべてのコンテナデバイスを起動する、または止める |
| `build` | デバイスのイメージ `localhost/margo/device:1.0.0` を作る。`add` は、イメージがなければ自動で作る |
| `helper install`、`helper remove` | 画面から加える仕組みを入れる、または外す。`deploy/up.sh` が `install` を呼ぶ |

`add` は、メーカー、運用者、工場、デバイスの役を順に演じます。メーカー「Northstar Industrial Devices」の CA（`.state/factory/northstar`）で出荷時証明書を発行し、管理サーバーでその CA を信頼します。続けて、出荷時証明書、基盤の CA、保守用の SSH 鍵、そのモードの初回起動スクリプトを `.state/devices/<名前>/factory/` に作ります。最後に、このディレクトリをデバイスの `/usr/lib/margo-factory` に読み取り専用で渡して、コンテナを起動します。

初回起動スクリプトは、standalone モードでは共通の出荷イメージ（`GET /wfm/v1/ztp/image`）です。flightctl モードでは、`GET /wfm/v1/provisioning/agent-config` で受け取った flightctl エージェントの登録設定です。この設定には、シリアル番号がラベル `margo.org/serial` として入ります。

コンテナは `margo-<名前>`、ストレージのボリュームは `margo-<名前>-storage` で、ラベル `margo.device=container` が付きます。名前は `ztp-01`〜`ztp-10`、アドレスは `192.168.150.31`〜`40` です。

画面から加えるときは、Gateway が `.state/margo/data/container-devices/requests/` に依頼のファイルを置きます。systemd のパスユニット `margo-container-devices.path` がそれに気づき、`/usr/local/libexec/margo-container-devices/request.sh`（リポジトリの `deploy/margo-container-devices-request.sh` のコピー）がこのコマンドを実行します。結果は同じディレクトリの `inventory.json`、`status.json`、`log.txt` に書きます。

## deploy/autostart.sh

ホストの OS を再起動したあとも、デモが自動で立ち上がるようにします。`deploy/up.sh` が最後に呼ぶので、ふだんは自分で実行する必要はありません。

```console
deploy/autostart.sh [enable] [--mode standalone|flightctl] [--no-vms]
deploy/autostart.sh disable
deploy/autostart.sh status
```

`enable`（既定）は、systemd のサービス `margo-demo.service` を登録して有効にします。起動するモードは `.state/mode` に記録されたモードです。記録がなければ flightctl モードになり、`--mode` で明示することもできます。

podman の `--restart=always` だけでは、ホストの再起動後にコンテナは立ち上がりません。それを担う `podman-restart.service` はこのホストで無効で、有効にすると同居するほかのデモのコンテナまで起動してしまいます。そこで、`margo-` で始まるものだけを依存の順に起動する専用のサービスを用意しました。起動の順番は次のとおりです。

1. libvirt のネットワーク `margo-edge` を起動し、ブリッジ `virbr-margo` ができるのを待ちます。Gateway のネットワーク `margo-edge-direct` がこのブリッジの上にあるからです。
2. flightctl モードでは、DB と KV を起動し、PostgreSQL の応答を待ってから、API、worker、delta-worker、periodic を起動します。
3. Margo 層のレジストリ、中央コレクター、Prometheus、Gateway を起動します。standalone モードではデバイスシミュレーターも起動し、最後に UI を起動します。
4. Gateway の応答を待ってから、コンテナデバイス（ラベル `margo.device=container`）と、`margo-` で始まるエッジ VM を起動します。サーバーが先に立っているので、エージェントや管理クライアントはすぐにつながります。

VM は libvirt の自動起動ではなく、このサービスが起動します。そのため `enable` は、`margo-` で始まる VM の libvirt 自動起動を外します。`--no-vms` を付けると、コンテナだけを起動します。

flightctl モードでは、ゼロタッチ登録の VM（`MARGO_ZTP_VMS`）は起動しません。VM が出荷時証明書で登録するのは standalone モードだけだからです。コンテナデバイスは、どちらのモードでも起動します。

起動の本体は `/usr/local/libexec/margo-demo/start.sh`、設定は `/etc/margo-demo/autostart.env` に置きます。SELinux のもとで systemd がホームディレクトリのスクリプトを実行できないので、リポジトリの `deploy/margo-autostart.sh` をコピーしています。`systemctl stop margo-demo` を実行すると、コンテナを逆の順に止めます（VM は止めません）。

`disable` はサービスと関連ファイルを削除します。`deploy/uninstall.sh` と `deploy/down.sh` が呼ぶので、撤去したあとに起動を試みることはありません。`status` は、有効かどうか、設定、今回の起動のログを表示します。

## deploy/mode-switch.sh

Margo Playground の画面からデプロイモードを切り替えられるようにします。`deploy/up.sh` が最後に呼ぶので、ふだんは自分で実行する必要はありません。

```console
deploy/mode-switch.sh [install]
deploy/mode-switch.sh remove
deploy/mode-switch.sh status
```

`install`（既定）は、systemd のパスユニット `margo-mode-switch.path` とサービス `margo-mode-switch.service` を登録します。画面で切り替えを選ぶと、Gateway が `.state/margo/data/mode-switch/request.json` を置きます。パスユニットがそれに気づいてサービスを起動し、サービスが `/usr/local/libexec/margo-mode-switch/switch-mode.sh`（リポジトリの `deploy/margo-switch-mode.sh` のコピー）を実行します。

このスクリプトは、次の順に進めます。進み具合は同じディレクトリの `status.json` に、出力は `log.txt` に書きます。

1. `deploy/uninstall.sh --mode <いまのモード> -y` で、いまのモードを撤去します。
2. `MARGO_VMS` のエッジ VM を起動し、SSH で入れるまで待ちます。
3. `MARGO_MODE=<新しいモード> SKIP_BUILD=1 deploy/up.sh` で、新しいモードを構築します。
4. ゼロタッチ登録の VM（`MARGO_ZTP_VMS`）は、standalone モードなら工場出荷時のイメージ（`/usr/local/sbin/margo-firstboot.sh`）を実行し直し、flightctl モードなら停止します。コンテナデバイスは、手順 1 で削除され、手順 3 の `up.sh` が新しいモードで作り直します。

`remove` は、ユニットと関連ファイルを削除します。`deploy/uninstall.sh --purge` と `deploy/down.sh --purge` が呼びます。`status` は、パスユニットの状態、前回の切り替えの結果、ログの末尾を表示します。

## margo-gateway

Gateway のバイナリです。コンテナ `localhost/margo/gateway:1.0.0` の `ENTRYPOINT` で、既定の引数は `serve` です。Gateway 本体のほかに、証明書の基盤を作る、パッケージを公開する、メーカー役を演じる、といった道具もサブコマンドとして持っています。

```console
margo-gateway <サブコマンド> [フラグ]
```

### serve

Gateway を起動します。フラグはなく、設定は環境変数で与えます（[設定リファレンス](configuration.md)を参照）。

### init-pki

トラストドメインのルート CA・発行 CA と、インフラ用 TLS CA・サーバー証明書を作ります。すでにあるファイルは作り直しません。フラグは次の 3 つです。

- `-dir`（既定 `/data/pki`）: 証明書の基盤のディレクトリ
- `-td`（既定 `margo.demo`）: トラストドメイン
- `-hosts`（既定 `localhost,127.0.0.1`）: インフラ TLS 証明書の SAN。カンマ区切りで、IP アドレスは IP SAN に、それ以外は DNS SAN になります

`30-margo.sh` は `-hosts "192.168.150.1,margo-registry,margo-gateway,localhost,127.0.0.1,<ホスト名>"` を渡します。

### publish

アプリケーションパッケージ（`margo.yaml` とリソース）をレジストリに push します。フラグは次の 4 つです。

- `-registry`（既定 `margo-registry:5000`）: レジストリの `host:port`
- `-repo`（必須）: リポジトリ名
- `-dir`（必須）: パッケージのディレクトリ（`margo.yaml` と `resources/`）
- `-ca`（既定 `/data/pki/margo-infra-ca.crt`）: レジストリの CA

### push-compose

ディレクトリから Margo Compose Archive を作り、検証してから Compose コンポーネントとして push します。次の表は、フラグの一覧です。

| フラグ | 既定値 | 内容 |
|---|---|---|
| `-registry` | `margo-registry:5000` | レジストリの `host:port` |
| `-repo` | （必須） | リポジトリ名 |
| `-version` | （必須） | コンポーネントのバージョン（SemVer。OCI タグと同じ値） |
| `-dir` | （必須） | `compose.yaml` を含むディレクトリ |
| `-name` | `-dir` の末尾の名前 | コンポーネント名（アーカイブの最上位ディレクトリ名） |
| `-description` | 空 | 説明のアノテーション |
| `-ca` | `/data/pki/margo-infra-ca.crt` | レジストリの CA |

カタログへの登録は、`margo-gateway` のサブコマンドではできません。北向き API の `POST /wfm/v1/catalog` を使います。

### factory

デバイスメーカーの役として、ゼロタッチ登録のメーカー CA と出荷時証明書（工場で入れる証明書）を作ります。`init` はメーカー CA だけを、`idevid` はデバイス 1 台分の出荷時証明書を作ります。

```console
margo-gateway factory init   -dir D -name N
margo-gateway factory idevid -dir D -name N -serial S -model M -out O
```

次の表は、フラグの一覧です。

| フラグ | 既定値 | 内容 |
|---|---|---|
| `-dir` | `/factory` | メーカー CA のディレクトリ（`ca.crt`、`ca.key`）。なければ作ります（どちらのサブコマンドでも） |
| `-name` | `Northstar Industrial Devices` | メーカー名（CA を作るときの組織名。CN は `<名前> Device CA`） |
| `-serial` | （`idevid` では必須） | デバイスのシリアル番号。出荷時証明書のサブジェクトの `serialNumber` に入ります |
| `-model` | `Edge Controller` | 型番。出荷時証明書の CN は `<型番> <シリアル番号>` です |
| `-out` | （`idevid` では必須） | `device.crt` と `device.key`（`0600`）の書き出し先 |

メーカー CA は ECDSA P-256 で有効期間 25 年、出荷時証明書は有効期間 20 年で、拡張鍵用途は `clientAuth` です（`src/pkg/factory`）。

## margo-wfm-client

デバイス側の Margo 管理クライアントです。コンテナ `margo/platform/margo-wfm-client:1.0.0` の `ENTRYPOINT` で、standalone モードで使います。flightctl モードのデバイスでは動かしません。

```console
margo-wfm-client [-config /etc/margo/client.yaml]
```

フラグは `-config` だけで、クライアントの設定ファイルを指します。既定は `/etc/margo/client.yaml` です。

設定ファイルがまだなければ、5 秒ごとに待ちます。ファイルの更新時刻が変わると読み直すので、設定を書き換えてもクライアントを再起動する必要はありません。設定のキーは[設定リファレンス](configuration.md)にあります。

## margo-device-sim

デバイスシミュレーターです。実機の VM を何十台も用意しなくても、フリートやゼロタッチ登録を試せるように、多数の模擬デバイスを 1 つのコンテナで動かします。

バイナリは Gateway のイメージ `localhost/margo/gateway:1.0.0` の `/usr/local/bin/margo-device-sim` で、`30-margo.sh` が `--entrypoint` で起動します。フラグはなく、環境変数で設定します（[設定リファレンス](configuration.md#デバイスシミュレーターの環境変数)）。

シミュレーターは `:8099` で、Gateway 向けの制御用 API（平文 HTTP）を受け付けます。エンドポイントは 4 つです。

- `GET /ca`: 模擬メーカーの CA 証明書（PEM）を返します。
- `GET /devices`: 模擬デバイスと状態の一覧を `{"manufacturer", "devices": [...]}` で返します。
- `POST /devices`: `{"serials": [...], "model": "..."}` でデバイスを起動します。シリアル番号は 1〜1000 件で、範囲外は `422` です。`model` の既定は `KE-100 Edge Node` で、応答は `{"started": <起動した台数>}` です。
- `DELETE /devices`: 全デバイスを止めて、状態ディレクトリから消します（`204`）。

起動済みのデバイスは、コンテナを再起動しても状態ディレクトリから再開します。

## margo-demo-app

サンプルアプリのワークロードです（イメージ `margo/images/demo-app:1.0.0`）。Hello World などのサンプルパッケージは、このイメージを使っています。フラグはなく、環境変数で動きを変えます（`src/cmd/margo-demo-app/main.go`）。次の表は、その一覧です。

| 変数 | 既定値 | 内容 |
|---|---|---|
| `PORT` | `8080` | 待ち受けるポート |
| `APP_TITLE` / `APP_SUBTITLE` | `Margo demo workload` / 空 | ページの見出し |
| `APP_GREETING` / `APP_ADDRESSEE` | `Hello` / `World` | あいさつ文（`<APP_GREETING>, <APP_ADDRESSEE>!`） |
| `APP_COLOR` | `#ee0000` | 見出しの背景色 |
| `REDIS_ADDR` | なし | 指定すると Redis で訪問回数を数えます |
| `HTTP_OTEL_EXPORTER_OTLP_ENDPOINT` / `OTEL_EXPORTER_OTLP_ENDPOINT` | なし | OTLP の送信先（[メトリクス](metrics.md)を参照） |

ページには、名前が `APP_`、`MARGO_` で始まる変数、`OTEL_` を含む変数、`SITE_ID`、`POLL_FREQUENCY` を表で表示します。デプロイのときに渡したパラメーターが、実際にコンテナに届いたかを目で確かめられます。`/healthz` は `ok` を返します。

## tools/fctl-api.sh

flightctl モードで、flightctl の REST API を直接呼ぶ補助ツールです。Gateway が flightctl に何を書き込んだかを確かめたいときに使います。呼び出しには Gateway のサービス ID を使います。

```console
tools/fctl-api.sh <メソッド> <パス> [JSON ボディ]
tools/fctl-api.sh GET /api/v1/devices
```

中では、`.state/margo/data/pki/oidc-signing.key` で有効期限 10 分の JWT を作ります。JWT の `sub` と `preferred_username` は `margo-operator`、ロールは `flightctl-admin` です。それを付けて、`https://127.0.0.1:3443<パス>` に `curl -sk` で送ります。
