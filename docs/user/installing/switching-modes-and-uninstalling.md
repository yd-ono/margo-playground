**日本語** | [English](switching-modes-and-uninstalling.en.md)

# モードの切り替えとアンインストール

この章では、standalone と flightctl のモードを切り替える方法と、デモ環境を部分的に、または完全に削除する方法を説明します。
どちらの作業にも、同じ `deploy/uninstall.sh` を使います。

切り替えもアンインストールも、手順は 1〜2 行のコマンドで終わります。
大事なのは、何が消えて何が残るかを知っておくことです。残るものが多いほど、次の構築は速く終わります。消しすぎると、証明書などを作り直すことになります。

この章を読むと、目的に合った削除の範囲を選べるようになります。

## モードの移り変わり

まず、モードがどう移り変わるかを見ておきます。
次の図は、インストールの状態と、その間を移るコマンドを描いたものです。

```mermaid
stateDiagram-v2
  direction LR
  [*] --> 未インストール
  未インストール --> standalone: deploy/up.sh
  未インストール --> flightctl: MARGO_MODE=flightctl deploy/up.sh
  standalone --> 未インストール: deploy/uninstall.sh
  flightctl --> 未インストール: deploy/uninstall.sh
  standalone --> standalone: deploy/up.sh（再実行）
  flightctl --> flightctl: deploy/up.sh（再実行）
```

図からわかるとおり、standalone と flightctl の間に直接の矢印はありません。必ず「未インストール」を経由します。

これは、2 つのモードでデバイスに入るソフトが違うためです。混ざったまま構築すると、1 台のデバイスを 2 つの管理ソフトが奪い合います。
そこで、`.state/mode` にモードが記録されている間に別のモードで `deploy/up.sh` を実行すると、スクリプトは止まるようになっています。

一方で、同じモードのまま `deploy/up.sh` を再実行することはできます。

## インストール中のモードを確かめる

作業を始める前に、いまどちらのモードが入っているかを確かめます。
モードは `.state/mode` に記録されています。Gateway が動いていれば、管理 API の `"mode"` でも確かめられます。

```bash
cat .state/mode                                  # standalone または flightctl
curl -s http://127.0.0.1:8480/wfm/v1/info        # Gateway が動いていれば "mode" で確認できます
```

`.state/mode` がなければ、どちらのモードも入っていません。

## モードを切り替える

切り替えの手順は、いまのモードをアンインストールしてから、別のモードで構築し直すだけです。

```bash
# standalone から flightctl へ
deploy/uninstall.sh                     # いまのモード（standalone）を削除
MARGO_MODE=flightctl deploy/up.sh       # flightctl モードで構築

# flightctl から standalone へ
deploy/uninstall.sh
deploy/up.sh                            # MARGO_MODE を省略すると standalone
```

構築後にすることは、行き先のモードで違います。
flightctl モードへ切り替えたときは、UI の「デバイス」画面で登録申請を承認します。
standalone モードへ切り替えたときは、デバイスが自動で登録されるので、何もする必要はありません。
どちらの向きでも、デバイスに付けたラベル（`site`、`line` など）は、同じ名前で登録し直したデバイスに残ります。ゼロタッチ登録のデバイス（edge-03 など）も同じです。受け入れ予約のラベルは最初の登録のときの初期値なので、あとから運用者が変えたラベル（たとえば `line=line-1`）は、登録し直しても予約の値に戻りません。デプロイ、ポリシー、模擬デバイスは消えるので、必要なら作り直してください。

VM、証明書の基盤（CA と鍵）、カタログ、レジストリの中身は残ります。そのため、2 回目以降の切り替えは速く終わります。

### 画面から切り替える

同じ切り替えは、Margo Playground の画面からも実行できます。メニューの「デプロイモード」を開き、使っていないほうのモードの「このモードに切り替える」を押します。確認のダイアログで「切り替える」を押すと始まります。

![デプロイモードの画面。使っていないモードの「このモードに切り替える」に番号を付けている](../../images/screens/ja/mode.png)

- ① 使っていないほうのモードの「このモードに切り替える」です。いま使っているモードには「使用中」が付きます。

画面の下の「前回の切り替え」には、切り替えの段階ごとの進み具合とログが表示されます。

画面の裏では、上のコマンドと同じものが動きます。Gateway はコンテナの中にいて、ホストの podman や VM を操作できません。そこで Gateway は、データディレクトリに切り替えの依頼ファイル（`.state/margo/data/mode-switch/request.json`）を置くだけにしています。ホストの systemd（`margo-mode-switch.path`）がこのファイルに気づくと、`deploy/uninstall.sh --mode <いまのモード> -y` を実行し、VM を起動してから `MARGO_MODE=<新しいモード> deploy/up.sh` を実行します。

切り替えの途中で Gateway も作り直されるので、画面はしばらく管理サーバーにつながりません。進み具合とログは依頼ファイルと同じディレクトリに書かれるので、Gateway が戻ると続きが表示されます。終わると画面が読み込み直され、システム構成図などがすべて新しいモードの表示になります。

画面からの切り替えには、コマンドとの違いが 4 つあります。

- イメージはビルドし直しません（`SKIP_BUILD=1`）。ソースを変えたときは、先に `deploy/30-margo.sh --only gateway` などでビルドしてください。
- standalone モードへ切り替えると、ゼロタッチ登録の VM（edge-03）で工場出荷時のイメージを実行し直します。受け入れ済みなら、そのまま登録されます。
- flightctl モードへ切り替えると、ゼロタッチ登録の VM は停止します。VM が出荷時証明書で登録するのは standalone モードだけだからです。停止した VM は、デバイス一覧に「このモードでは使えません（standalone モードで登録）」と表示され、ポリシーの対象やデプロイ先になりません。記録とラベルは残るので、standalone モードに戻すと元どおり使えます。
- コンテナデバイスは作り直され、新しいモードで同じ名前のまま登録し直します。受け入れ予約が残るので、standalone モードでは出荷時証明書で、flightctl モードでは登録申請の自動承認で、人の操作なしに戻ります（[コンテナデバイスで試す](../using/zero-touch-onboarding.md#コンテナデバイスで試す)）。

この仕組みは `deploy/up.sh` が入れます（`deploy/mode-switch.sh install`）。入っていないときは、画面に案内が出ます。

## uninstall.sh がすること

オプションを付けずに実行すると、`.state/mode` に記録されたモードの部分だけを削除します。
次の図は、その段階と、オプションで広がる削除の範囲を描いたものです。

```mermaid
flowchart TB
  S1["1. デプロイの削除<br/>（Gateway が動いていれば）"] --> S2["2. デバイス側の片付け<br/>（動いている VM だけ、SSH）"]
  S2 --> S3["3. コントロールプレーン<br/>margo-gateway とモード固有のもの"]
  S3 --> S4["4. .state/mode を消す"]
  S4 -.->|"--all"| A["Margo 層のコンテナも消す"]
  S4 -.->|"--vms"| V["エッジ VM とディスクも消す"]
  S4 -.->|"--purge"| P["--all + --vms +<br/>.state/ 全体とネットワーク"]
```

実線の 4 段階が既定の動きで、点線がオプションで加わる削除です。順に見ていきます。

### 1. デプロイの削除

最初に、デバイス上のアプリを管理サーバー（Workload Fleet Manager）の側から片付けます。Gateway が動いているときだけ行う段階です。

standalone モードでは、まずデバイスシミュレーターの模擬デバイスを消します（`DELETE /wfm/v1/simulator/devices`）。
続けて、デモのリセット（`POST /wfm/v1/demo/reset`）で、フリートのポリシーとすべてのデプロイを消します。
そのあと、デバイスがアプリを片付けるのを最大 2 分待ちます。

先に管理サーバーの側で指示を取り消すのは、それが本来の片付け方だからです。指示がなくなれば、デバイス側（standalone ではクライアント、flightctl ではエージェント）がアプリを消します。

### 2. デバイス側の片付け

次に、動いている VM に SSH で入り、残ったものを直接消します。ゼロタッチ登録の edge-03 も対象です。
消すものは次のとおりです。

- flightctl エージェント: 有効なら停止・無効化します。登録情報（`/var/lib/flightctl`、`/etc/flightctl/config.yaml`）と、デバイス所有者の設定（`/etc/flightctl/conf.d/50-margo-system-info.yaml`、`/usr/lib/flightctl/custom-info.d/margo*`）も消します。
- Margo クライアントとコレクター: サービス、Quadlet ユニット、コンテナを消します。失敗状態の記録も消します（`systemctl reset-failed`）。
- Compose のアプリ: Margo が作った Compose プロジェクト（`m-*`、`child-*`、`margo-*`）を消します。
- Kubernetes のアプリ: MicroShift の `margo-*` namespace にある Helm リリースと、その namespace を消します。
- 設定ファイル: `/etc/margo`（工場で入れた出荷時証明書 `/etc/margo/idevid` は残します）、`/var/lib/margo`、`/etc/containers/containers.conf.d/50-margo-otel.conf` を消します。

### 3. コントロールプレーンの片付け

続いて、ホスト側のコンテナを消します。
どちらのモードでも、`margo-gateway` コンテナを消します。ただし、Gateway の状態は残します。

モードごとの追加の削除もあります。
standalone モードでは、デバイスシミュレーターのコンテナ `margo-device-sim` と、模擬デバイスの状態（`.state/margo/sim`）を消します。
flightctl モードでは、flightctl のコンテナ、データベースのボリューム、`.state/flightctl`、ファイアウォールのポート（3443、7443）を消します。

### 4. 記録の削除

最後に `.state/mode` を消します。これで「未インストール」の状態になり、どちらのモードでも構築できます。

### 残るもの

既定のアンインストールでは、モードに関係しない部分を残します。次に構築するときに、作り直さずに済むようにするためです。

残るのは、まず Margo 層です。レジストリ、UI、証明書の基盤、カタログ、デバイスの ID（受け入れリスト）がこれに当たります。
ゼロタッチ登録の設定（信頼するメーカー、実機の受け入れ予約）と、メーカー役の CA（`.state/factory`）も残ります。
VM（edge-01、edge-02、gw-01 と、作っていれば edge-03）も残ります。コンテナデバイスはコンテナだけを消し、出荷時証明書などの工場のデータを残すので、次の `deploy/up.sh` で作り直されます。VM とコンテナデバイスまで消したいときは `--vms` を付けます。

## オプション

削除の範囲は、オプションで広げられます。次の表は、使えるオプションの一覧です。

| オプション | 内容 |
|---|---|
| `--mode standalone\|flightctl` | 記録とは別のモードを指定して削除します（記録が無いときは flightctl のコンテナの有無で判定します） |
| `--all` | Margo 層のコンテナ（`margo-ui`、`margo-registry`、`margo-prometheus`、`margo-otel-central`）も消します |
| `--vms` | エッジ VM（`margo-*`）とそのディスクも消します |
| `--purge` | `--all` と `--vms` に加えて、`.state/` 全体、podman ネットワーク `margo-net`、libvirt ネットワーク `margo-edge` を消します |
| `-y` | 確認を求めません |

オプションを組み合わせたとき、何が消えるのかが気になるはずです。
次の表は、オプションごとに消える範囲をまとめたものです（○ = 消える、— = 残る）。

| 対象 | なし | `--all` | `--vms` | `--purge` |
|---|---|---|---|---|
| デバイス上の Margo のソフトとアプリ | ○ | ○ | ○（VM ごと） | ○（VM ごと） |
| `margo-gateway`、モード固有のコンテナ | ○ | ○ | ○ | ○ |
| UI・レジストリ・Prometheus・中央コレクター | — | ○ | — | ○ |
| エッジ VM | — | — | ○ | ○ |
| `.state/`（証明書の基盤、DB、レジストリの中身） | — | — | — | ○ |
| ネットワーク（`margo-net`、`margo-edge`） | — | — | — | ○ |

よく使う組み合わせは次の 2 つです。

```bash
deploy/uninstall.sh --all -y        # コンテナはすべて消すが、VM と状態は残す
deploy/uninstall.sh --purge -y      # すべてを消す（最初から作り直すとき）
```

> `--purge` は証明書の基盤も消します。次に構築するとルート CA が新しくなるため、以前に発行した証明書やインストールスクリプトは使えません。

## 一時的に止める

ホストの資源を一時的に空けたいだけなら、アンインストールする必要はありません。`deploy/down.sh` でコンテナを止めます。

```bash
deploy/down.sh            # Margo と flightctl のコンテナを止めて消します
deploy/down.sh --vms      # VM も消します
deploy/down.sh --purge    # VM に加えて、生成した状態（.state/ 全体。証明書の基盤、データベース、レジストリの中身）とネットワークも消します
```

`deploy/down.sh` では `.state/mode` が残ります。そのため、もう一度 `deploy/up.sh` を実行すると、同じモードで再開します。
ただし `--purge` を付けたときは、記録も消えます。

## flightctl エージェントのパッケージについて

flightctl モードから standalone に切り替えても、各 VM の flightctl エージェントのパッケージは消しません。無効にした状態で残します。
これは、flightctl モードに戻すときに、パッケージをダウンロードし直さずに済むようにするためです。
