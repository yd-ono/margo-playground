**日本語** | [English](ui.en.md)

# UI

この文書は、Margo Playground の Web UI（`ui/`）に手を入れる開発者のためのものです。読み終えると、画面がどう組み立てられ、どこにどんなコードを足せばよいかがわかります。

UI は、Lit と Red Hat Design System（`@rhds/elements` 5.0.0）で作ったシングルページアプリケーションです。呼び出すのはゲートウェイの管理 API（`/wfm/v1`）だけで、デバイスや flightctl と直接は話しません。以下では、ファイル構成、ルーティングと画面、モードの出し分け、多言語対応、共通ヘルパー、ビルドと配信の順に説明します。

## ファイル構成

UI のソースは小さくまとまっています。中心になるのは次のファイルです。

- `src/index.html` はフォント、RHDS のトークン CSS、`styles.css`、`app.js` を読み込む HTML です。
- `src/app.js` はエントリポイントです。RHDS 要素の登録、ルート表、ナビゲーション、画面の描画と定期更新を受け持ちます。
- `src/i18n.js` は言語の切り替え（`tr`、`lang`、`setLang`、`locale`）です。
- `src/lib.js` は API クライアントと共通の UI 部品です。
- `src/manual.js` は画面の右側に並べて出すマニュアルです。開閉、幅の調整、文書の表示を受け持ちます。
- `src/pages/*.js` は画面ごとのモジュールで、`src/styles.css` が画面のスタイルです。
- `build.mjs` は esbuild によるバンドルと静的ファイルのコピー、`nginx.conf` は配信とゲートウェイへのプロキシです。

画面の部品は `lit` と `@rhds/elements`、`@rhds/icons`、`@rhds/tokens` で組みます。Markdown の表示には `marked` と `dompurify`、マニュアルの図には `mermaid`、ターミナルには `@xterm/xterm` と `@xterm/addon-fit` を使います。フォントは Red Hat Display、Red Hat Mono、Noto Sans JP です。

これらの依存関係を描くと、次のようになります。

```mermaid
flowchart LR
    app["app.js<br/>ルート表・ナビ・描画"]
    pages["pages/*.js<br/>画面モジュール"]
    lib["lib.js<br/>API・共通部品"]
    i18n["i18n.js<br/>tr()"]
    gw["ゲートウェイ<br/>/wfm/v1"]
    app --> pages
    app --> lib
    pages --> lib
    pages --> i18n
    lib --> i18n
    lib -- "fetch" --> gw
```

管理 API の呼び出しは `lib.js` の `api()` に集めてあります。画面モジュールはこれを通して通信するので、エラーの扱いを画面ごとに書かずに済みます。例外はターミナル画面の WebSocket で、`pages/terminal.js` が自分で開きます。

## ルーティングと画面

ルーティングはハッシュ（`#/...`）で行います。`app.js` の `routes` は、正規表現と画面モジュールを対応させた表です。`hashchange` が起きるたびに、一致したルートの画面を描画します。

### 画面の地図

左のナビゲーション（`app.js` の `nav`）は、「はじめに」「アプリケーション」「デバイス管理」「Margo プラットフォーム」の 4 グループに分かれています。次の図は、グループごとの画面と、画面から画面への主な移り方です。

```mermaid
flowchart LR
    subgraph start["はじめに"]
        home["ホーム<br/>#/"]
        tour["Margo 仕様ツアー<br/>#/tour"]
    end
    subgraph apps["アプリケーション"]
        cat["アプリカタログ<br/>#/catalog"]
        catd["詳細<br/>#/catalog/{repo}"]
        dep["デプロイの作成<br/>#/deploy/{repo}"]
        dl["デプロイメント<br/>#/deployments"]
        dd["詳細<br/>#/deployments/{id}"]
        cat --> catd --> dep --> dd
        dl --> dd
    end
    subgraph fleet["デバイス管理"]
        fl["フリート<br/>#/fleet"]
        dv["デバイス<br/>#/devices"]
        dvd["詳細<br/>#/devices/{id}"]
        ob["ゼロタッチ登録<br/>#/onboarding"]
        term["ターミナル<br/>#/terminal/{id}"]
        obs["モニタリング<br/>#/observability"]
        dv --> dvd --> term
    end
    subgraph plat["Margo プラットフォーム"]
        reg["アプリのレジストリ<br/>#/registry"]
        idn["証明書と信頼<br/>#/identity"]
        pg["API プレイグラウンド<br/>#/playground"]
        mon["通信モニター<br/>#/monitor"]
        conf["仕様準拠テスト<br/>#/conformance"]
        set["管理サーバーの設定<br/>#/settings"]
    end
```

いちばん太い流れは「アプリケーション」の中にあります。カタログでアプリを選び、デプロイを作成し、その詳細で結果を見届けるという、デモの本筋です。

件数を出す項目（アプリカタログ、デプロイメント、デバイス）は、`/overview` の値を使います。ヘッダーのナビゲーションの件数は、10 秒ごとに `GET /wfm/v1/overview` で更新します。

### ルート表

次の表は、ハッシュごとの画面モジュールの一覧です。新しい画面を足すときや、ある画面のコードを探すときに引いてください。

| ハッシュ | モジュール | 画面 |
|---|---|---|
| `#/` | `overview.page` | ホーム（デモの進み具合、デバイスと状態の概要） |
| `#/tour` | `tour.page` | Margo 仕様ツアー（margo.org のユーザーストーリーと仕様の領域ごとの説明、進捗チェック。全 40 項目） |
| `#/catalog`、`#/catalog/{repo}` | `catalog.listPage`、`detailPage` | アプリカタログと詳細 |
| `#/deploy/{repo}` | `catalog.deployPage` | デプロイの作成（フォームまたは YAML） |
| `#/deployments`、`#/deployments/{id}` | `deployments.listPage`、`detailPage` | デプロイの一覧と詳細 |
| `#/fleet` | `fleet.fleetPage` | フリート（拠点ごとの状態、ポリシー、拠点ごとの更新時間帯、デプロイパターン） |
| `#/devices`、`#/devices/{id}` | `devices.listPage`、`detailPage` | デバイスの一覧と詳細、登録、ラベル、設定。模擬デバイスは要約で表示します |
| `#/onboarding` | `fleet.onboardingPage` | ゼロタッチ登録（メーカー、受け入れ待ち、受け入れ予約、デバイスシミュレーター） |
| `#/terminal`、`#/terminal/{id}` | `terminal.page` | デバイスのターミナル（[remote-terminal.md](remote-terminal.md)） |
| `#/registry` | `system.registryPage` | レジストリとパッケージの公開 |
| `#/monitor` | `system.monitorPage` | 通信モニター（イベントログ） |
| `#/identity` | `identity.page` | 証明書と信頼、ローテーション |
| `#/conformance` | `system.conformancePage` | 仕様準拠テスト |
| `#/observability` | `system.observabilityPage` | モニタリング（Prometheus のメトリクス） |
| `#/settings` | `system.settingsPage` | 管理サーバーの設定 |
| `#/playground` | `playground.page` | API プレイグラウンド |

ルートを持たないモジュールも 2 つあります。`params.js` は、アプリケーション記述（`margo.yaml`）の `configuration` からパラメーターの入力フォームを作り、ゲートウェイと同じ規則で検証します（[Defining Configurable Application Parameters](https://docs.margo.org/specification/applications/application-description/#defining-configurable-application-parameters)）。`reset.js` は、ヘッダーの「デモをリセット」から開くダイアログです。

### 画面モジュールの形

各画面は、決まった形のオブジェクトです。必須のプロパティは 2 つあります。

`load(params, prev)` はデータを取得する非同期関数で、`params` にはルートの正規表現のキャプチャが入ります。`view(data, params, refresh)` は、受け取ったデータから Lit の `html` テンプレートを返す関数です。

定期的に表示を新しくしたい画面は、`poll` に間隔（ミリ秒）を書きます。たとえば `devices` と `identity` は 5000 です。入力中などに更新を止めたいときは、`pausePoll()` を用意して `true` を返します。

次の図は、`app.js` が画面モジュールを呼び出す順序です。

```mermaid
sequenceDiagram
    participant H as hashchange
    participant A as app.js
    participant P as 画面モジュール
    participant G as /wfm/v1
    H->>A: ルートを照合
    A->>P: load(params, prev)
    P->>G: api(...)
    G-->>P: JSON
    P-->>A: data
    A->>A: current.key が同じか確認（古い応答は捨てる）
    A->>P: view(data, params, refresh)
    loop poll ミリ秒ごと（pausePoll が偽のとき）
        A->>P: load → view
    end
```

注目してほしいのは、`load` の応答が返ったあとに `current.key` を確かめている点です。応答を待つ間に利用者が別の画面へ移っていたら、古い応答は捨てます。こうして、遅れて届いた応答が新しい画面を上書きしないようにしています。

画面の部品から再描画したいときは `state.rerender()` を呼びます。

## モードの出し分け

UI は 1 つのビルドで standalone と flightctl の両方に対応します。standalone は Margo 仕様を完全に再現するリファレンス構成、flightctl は既存のソフトウェア（flightctl）を Margo 仕様に準拠させる構成です。

`app.js` は起動時にまず `GET /wfm/v1/info` を呼び、`mode` を `env.mode` に入れてから最初のルーティングを行います。画面ごとの出し分けには `isFctl()` と `byMode()` を使います（[deployment-modes.md](deployment-modes.md#ui)）。

flightctl モードのデバイスには Margo 管理クライアントがなく、ゲートウェイの flightctl アダプターがその役割を果たします。そのため、デバイスごとの判定には `isFctl()` に加えて、クライアントの `flightctlDevice` があるかどうかも使います。

### flightctl モードで変わる画面

出し分けがあるのは次の画面です。

ホーム（`overview.js`）は、モードの説明（既存のソフトウェアを Margo 仕様に準拠させる構成）を出します。あわせて、Margo ゲートウェイ（上位）から flightctl サーバー、さらに flightctl エージェント・ワークロード・OTEL collector へと続く構成図を載せます。

デバイス（`devices.js`）は、SPIFFE ID の代わりに flightctl のデバイス名を出します。証明書の更新ボタンと、「確認の間隔と停止時間」「配下の機器」のタブは出しません。登録申請の承認フォームに役割の選択はなく、「ホスト」タブの代わりに「flightctl」タブを出します。

デプロイ（`deployments.js`）は、「デバイスでのインストール」タブの代わりに flightctl での表現のタブを出し、flightctl から Margo への状態の対応表を載せます。カタログ（`catalog.js`）では、デプロイの流れの手順を、flightctl への変換とアダプターによる状態の変換に置き換えます。

証明書と信頼（`identity.js`）は、デバイス用の Margo 証明書を発行しないことの説明を先頭に出します。ターミナル（`terminal.js`）は、コマンドボタンに Margo クライアントの代わりに flightctl エージェントの状態とログを出します。

## 多言語対応

既定の言語は日本語で、ヘッダーの切り替えで英語にできます。翻訳ファイルは用意していません。文字列は、呼び出す場所に `tr('日本語', 'English')` の形で並べて書きます。

同じ行に両方の言語があるので、片方だけ直してもう片方を忘れることが起きにくくなります。仕組みは次の 2 行です。

```js
export let lang = localStorage.getItem('margo.lang') || 'ja';
export function tr(ja, en) { return lang === 'en' && en !== undefined ? en : ja; }
```

選んだ言語は `localStorage` の `margo.lang` に保存し、`<html lang>` にも反映します。日付や数値の書式には `locale()` を使います。`locale()` は `ja-JP` または `en-US` を返します。

第 2 引数を省略すると、英語表示でも日本語が出ます。新しい文字列を足すときは、日本語を第 1 引数に、英語を第 2 引数に書いてください。

## lib.js の主なヘルパー

`lib.js` には、API の呼び出し、整形、RHDS を使った共通部品がまとまっています。新しい画面を書く前にこの表を眺めると、同じものを二度作らずに済みます。

| 分類 | ヘルパー | 内容 |
|---|---|---|
| API | `api(path, opts)` | `/wfm/v1` + `path` を呼びます。`opts.body` は JSON に変換します（`FormData` はそのまま）。エラー時は `error.status` と `error.fields` を持つ例外を投げます |
| モード | `env`、`isFctl()`、`byMode(fctl, standalone)` | デプロイモードによる出し分け |
| 通知 | `toast()`、`confirmBox()`、`errorText()` | 通知、確認ダイアログ、エラー文の整形 |
| 整形 | `ago()`、`dur()`、`fmtTime()`、`short()`、`shortDigest()`、`fmtNum()` | 時刻、期間、ID、ダイジェスト、数値 |
| 状態 | `STATES`、`stateLabel()`、`stateTag()`、`lifecycle()`、`stateColors` | Margo のデプロイ状態の表示（[Status Attributes](https://docs.margo.org/specification/margo-management-interface/deployment-status/#status-attributes)） |
| デバイス | `isOnline()`、`devStatus()`、`sysInfo()`、`fctlStatus()`、`osBadge()`、`modeTag()` | デバイスの状態と情報。`sysInfo` は flightctl の情報、なければプロファイル拡張の `host` を使います（flightctl モードの `host` はアダプターが作ります） |
| レイアウト | `pageHeader()`、`specNote()`、`specRef()`、`empty()`、`icon()`、`seg()` | 見出し、仕様の説明欄、空表示、アイコン、セグメント切り替え |
| コード表示 | `code()`、`json()`、`editor()`、`toYAML()`、`markdown()` | YAML / JSON の強調表示、エディター、Markdown（DOMPurify で無害化） |
| グラフ | `donut()`、`spark()` | 状態の円グラフ、メトリクスの小さな折れ線 |
| 配置制約 | `exprText()`、`placementView()`、`reasonText()` | 配置制約と判定理由の日本語表示 |

## ビルドと配信

UI は `node:22` のコンテナで `node build.mjs` を実行してビルドし、`ubi9/nginx-124` で配信します（`images/ui/Containerfile`）。次の図は、ソースがどのファイルになり、nginx からどう配られるかを描いたものです。

```mermaid
flowchart LR
    src["ui/src<br/>app.js・pages・lib.js"] -- "esbuild<br/>minify・es2022" --> js["dist/app.js"]
    static["index.html・styles.css・favicon.svg"] --> dist["dist/"]
    icons["@rhds/icons"] --> di["dist/icons/（セット名）/"]
    tokens["@rhds/tokens・rh-table CSS・フォント"] --> dv["dist/vendor/"]
    js & dist & di & dv --> ng["nginx（ubi9/nginx-124）<br/>:8080 → ホスト :8800"]
    ng -- "/wfm/ をプロキシ" --> gw["margo-gateway:8080"]
```

### build.mjs がすること

`build.mjs` は次の順に処理します。

1. `src/app.js` を esbuild で 1 つの ES モジュール `dist/app.js` にまとめます（`minify`、`target: es2022`、CSS は文字列として読み込み）。
2. `index.html`、`styles.css`、`favicon.svg` を `dist/` にコピーします。
3. RHDS のアイコンを `dist/icons/<set>/` にコピーします。`rh-icon` は実行時に `/icons/<set>/<name>.js` を動的に読み込みます（`app.js` の `RhIcon.resolve`）。
4. RHDS のトークン CSS、`rh-table` の CSS、フォントを `dist/vendor/` にコピーします。
5. マニュアル用に、`docs/user/` と `docs/developer/` の Markdown（日本語と英語）を `dist/manual/` に、`docs/images/` を `dist/manual/images/` にコピーします。各文書のパス・分類・日英の題名を `dist/manual/index.json` に書き出し、`mermaid` の `mermaid.min.js` を `dist/vendor/` にコピーします。文書の場所は環境変数 `DOCS_DIR`（既定は `../docs`）で指定し、`images/ui/Containerfile` は `docs/` を `/docs` にコピーして渡します。

文書を直したときも、UI を作り直すとマニュアルに反映されます。

### マニュアルの表示

マニュアルは `index.html` の `#manual` に、`app.js` とは別に描画します。開いているあいだは `body` に `manual-open` を付け、CSS 変数 `--manual-w` の幅だけ `main.content` の右側を空けます。境目のつまみをドラッグすると、この変数を書き換えます。ページ側の幅は 560 ピクセルより狭くしません。

ページの幅がウィンドウより狭くなるので、`main.content` をコンテナ（`container-name: page`）にしてあります。段組みは `@container page` で、ウィンドウではなくページの幅に合わせて切り替えます。

文書は `marked` で HTML にし、`dompurify` で無害化してから表示します。見出しには GitHub と同じ規則でアンカーを付けるので、文書の中の `#見出し` へのリンクがそのまま使えます。文書間の相対リンクはマニュアルの中で開き、`mermaid` のコードブロックは初めて必要になったときに `mermaid.min.js` を読み込んで図にします。

仕様ツアー（`pages/tour.js`）は、項目ごとに説明する文書と見出し（日本語と英語）を `MANUAL` に持ち、`openManual()` でその見出しを開きます。右上の「マニュアル」で開いたときは、`manual.js` の `PAGE_DOCS` が開いている画面に合う文書を選びます。

### マニュアルのスクリーンショット

マニュアルの操作説明には、番号付きのスクリーンショット（`docs/images/screens/ja/`、`docs/images/screens/en/`）を使います。これらは `tools/manual-screenshots/run.sh` で、動いている UI から撮ります。

`run.sh` は Playwright のコンテナ（`mcr.microsoft.com/playwright`）で `shoot.mjs` を動かします。`shoot.mjs` は画面ごとに、開く URL、事前の操作、番号を付ける要素、切り出す範囲を持ちます。要素は日本語の表示名で指定し、英語版は `ui/src` の `tr('日本語', 'English')` から英語の表示名を引きます。そのため、1 つの定義で両方の言語を撮れます。撮った画像は `pngquant` で 256 色にして小さくします。

撮影は、ダイアログを閉じ、フォームを保存せずに終えるので、デモの状態を変えません。例外は、API プレイグラウンドの最初の送信で仮想デバイスが作られることと、仕様準拠テストを 1 回実行することです。`ONLY=fleet,devices` のように指定すると、その画面だけを撮り直します。撮り直したら、UI をビルドし直すとマニュアルに反映されます。

### nginx の設定

`nginx.conf` は、静的ファイルの配信とゲートウェイへのプロキシを 1 か所で受け持ちます。

`/` は静的ファイルで、見つからなければ `index.html` を返します（`Cache-Control: no-cache`）。`/manual/` だけは、見つからなければ 404 を返します。`/icons/` と `/vendor/` は 1 日キャッシュします。

`/wfm/` はゲートウェイへプロキシし、タイムアウトは 120 秒です。ただしターミナルの `~ ^/wfm/v1/clients/[^/]+/console$` だけは別扱いです。WebSocket として `Upgrade` を通し、タイムアウト 3600 秒、バッファなしでプロキシします。

プロキシ先は `margo-net` 上の `http://margo-gateway:8080` です。名前は podman ネットワークの DNS（`resolver 10.89.150.1`）で毎回引きます。そのため、ゲートウェイを再起動して IP が変わっても、UI を再起動する必要はありません。なお、この `:8080` は、ホストでは `127.0.0.1:8480` として公開されているポートと同じものです。

UI のコンテナは `:8080` で待ち受け、ホストの `:8800` に公開します。UI を変更したら、`deploy/30-margo.sh --only ui` で作り直します。
