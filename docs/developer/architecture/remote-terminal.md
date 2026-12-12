**日本語** | [English](remote-terminal.en.md)

# リモートターミナル

この文書は、UI の「ターミナル」画面の裏側を知りたい開発者のためのものです。ブラウザに表示した端末から、どうやってデバイスのログインシェルまでたどり着くのかを、2 つのモードに分けて説明します。

Margo 仕様には、遠隔からシェルを操作するための定めがありません。そこでこのデモは、仕様外の付加機能としてターミナルを用意しています。仕組みの中心はゲートウェイで、ブラウザからの WebSocket を受けてデバイスまで中継します。

## 2 つのモードの違い

デバイスまでの最後の区間は、モードによってまったく違います。

standalone モードでは、ゲートウェイがデバイス所有者の保守鍵で SSH 接続し、ブラウザのフレームと SSH セッションを相互に変換します（`console_ssh.go`）。シェルのユーザーは `margo` で、イベントログには `gateway` チャネルに `SSH` として残ります。

flightctl モードでは SSH を使いません。flightctl のリモートコンソールを使い、ゲートウェイはフレームをそのまま中継するだけです（`console.go`）。シェルのユーザーは `flightctl-console` で、イベントログには `flightctl` チャネルに残ります。

## 経路

ブラウザは、UI と同じオリジンの `/wfm/v1/clients/{id}/console` に WebSocket で接続します。nginx（`ui/nginx.conf`）はこのパスだけ `Upgrade` ヘッダーを通し、タイムアウトを 1 時間にして、ゲートウェイの `:8080` に中継します。

その先の接続先は、ゲートウェイがモードに応じて選びます（`console.go` の `apiConsole`）。次の図は、ブラウザからデバイスまでの 2 本の経路を描いたものです。

```mermaid
flowchart LR
    br["ブラウザ<br/>xterm.js（pages/terminal.js）"]
    ng["margo-ui<br/>nginx"]
    gw["margo-gateway<br/>apiConsole"]
    fapi["flightctl API<br/>/ws/v1/devices/{name}/console"]
    agent["flightctl-agent"]
    sshd["デバイスの sshd<br/>（ユーザー margo）"]

    br -- "WebSocket<br/>v5.channel.k8s.io" --> ng --> gw
    gw -- "flightctl モード<br/>フレームをそのまま中継" --> fapi --> agent
    gw -- "standalone モード<br/>SSH セッションに変換" --> sshd
```

ブラウザからゲートウェイまでは、どちらのモードでも同じです。分かれるのはゲートウェイから先だけなので、ブラウザ側のコードはモードを意識せずに済みます。

端末の大きさは、接続時のクエリ `cols` と `rows` で指定します。範囲外の値が来たときは 120 × 32 にします。

## フレーム形式

ブラウザとゲートウェイの間では、バイナリフレームとテキストフレームの 2 種類が流れます。

バイナリフレームは、Kubernetes の `v5.channel.k8s.io` ストリーミングプロトコルと同じ形式です。先頭 1 バイトがチャネル番号で、残りがデータです。flightctl のコンソールがこの形式を話すので、ブラウザ側（`pages/terminal.js` の `CH`）も同じ形式を直接扱います。次の表は、チャネル番号ごとの意味です。

| チャネル | 名前 | 向き | 内容 |
|---|---|---|---|
| `0` | stdin | ブラウザ → デバイス | キー入力 |
| `1` | stdout | デバイス → ブラウザ | 標準出力 |
| `2` | stderr | デバイス → ブラウザ | 標準エラー出力 |
| `3` | status（error） | デバイス → ブラウザ | 終了状態の JSON（`{"status":"Success"}` または `Failure` と `reason`、`message`） |
| `4` | resize | ブラウザ → デバイス | 端末の大きさの JSON（`{"Width":120,"Height":32}`） |
| `255` | close | ブラウザ → デバイス | セッションの終了 |

これとは別に、ゲートウェイはテキストフレームで接続の状態を JSON で知らせます。形は次のとおりです。

```json
{"status": "connecting" | "connected" | "error" | "closed", "message": "...", "device": "..."}
```

ブラウザは、テキストフレームを状態表示に、バイナリフレームを端末に振り分けます。`connected` の `message` には、接続にかかった秒数が入ります。

また、ゲートウェイは 25 秒ごとにブラウザへ WebSocket の ping を送ります。無通信の接続を途中のプロキシに切られないようにするためです。

## flightctl モード: コンソールの中継

flightctl モードでは、flightctl 自身のリモートコンソールに任せます。ゲートウェイの役目は、認証を付けてつなぎ、あとはフレームを流すことです。次の図は、接続からセッション終了までのやりとりです。

```mermaid
sequenceDiagram
    autonumber
    participant BR as ブラウザ
    participant GW as margo-gateway
    participant FC as flightctl API
    participant AG as flightctl-agent
    BR->>GW: WebSocket /wfm/v1/clients/{id}/console?cols&rows
    GW-->>BR: テキスト {"status":"connecting"}
    GW->>FC: wss /ws/v1/devices/{name}/console<br/>v5.channel.k8s.io、Bearer（OIDC トークン）、metadata
    FC->>AG: コンソールの要求（最大 1 分待つ）
    AG-->>FC: ログインシェル（flightctl-console）
    FC-->>GW: 接続完了
    GW-->>BR: テキスト {"status":"connected"}
    loop セッション中
        BR->>GW: バイナリ（チャネル 0・4・255）
        GW->>FC: そのまま中継
        FC-->>GW: バイナリ（チャネル 1・2・3）
        GW-->>BR: そのまま中継
    end
    GW-->>BR: テキスト {"status":"closed"}
```

ゲートウェイは `wss://.../ws/v1/devices/{name}/console` に、サブプロトコル `v5.channel.k8s.io` で接続します。`metadata` クエリには `tty: true`、`term: xterm-256color` と初期の大きさを入れます。認証には、ゲートウェイの OIDC 発行者が作ったトークンを `Authorization: Bearer` で付けます。

flightctl はエージェントの応答を最大 1 分待ちます。そのため、ゲートウェイ側のハンドシェイクのタイムアウトは余裕を見て 75 秒にしています。

接続したあとは、バイナリフレームを両方向にそのまま流し、チャネル番号は解釈しません。セッションの開始と終了は `flightctl` チャネルに記録します。

デバイスのシェルは、flightctl エージェントが開くログインシェル（ユーザー `flightctl-console`）です。このモードのデバイスには Margo 管理クライアントがありません。そのため、ターミナル画面のコマンドボタンのうち「デバイス全体」の欄は、Margo クライアントの代わりに flightctl エージェントの状態（`systemctl status flightctl-agent`）とログ（`sudo journalctl -u flightctl-agent`）を出します（`pages/terminal.js` の `deviceChecks`）。

## standalone モード: SSH の中継

standalone モードのデバイスには、外からシェルを開いてくれるエージェントがありません。そこでゲートウェイは、デバイス所有者の保守経路である SSH を使います（`console_ssh.go` の `consoleSSH`）。次の図は、ゲートウェイがブラウザと SSH の間に立って変換する様子です。

```mermaid
sequenceDiagram
    autonumber
    participant BR as ブラウザ
    participant GW as margo-gateway（consoleSSH）
    participant SD as デバイスの sshd
    BR->>GW: WebSocket /wfm/v1/clients/{id}/console
    GW-->>BR: テキスト {"status":"connecting"}
    GW->>GW: 接続先を決める（Address、なければ Profile の host.address）
    GW->>SD: SSH 接続（SSH_KEY、SSH_USER）
    GW->>SD: PTY（xterm-256color）を要求してシェルを起動
    GW-->>BR: テキスト {"status":"connected"}
    loop セッション中
        BR->>GW: チャネル 0（キー入力）
        GW->>SD: stdin に書く
        SD-->>GW: stdout / stderr
        GW-->>BR: チャネル 1 / 2
        BR->>GW: チャネル 4（大きさ）
        GW->>SD: WindowChange
    end
    SD-->>GW: シェルの終了
    GW-->>BR: チャネル 3（終了状態）、{"status":"closed"}
```

flightctl モードとの大きな違いは、ゲートウェイがチャネル番号を読んで振り分けることです。チャネル `0` は SSH の stdin に書き、`4` は `WindowChange` で端末の大きさを変え、`255` は SSH セッションを閉じます。逆向きでは、SSH の stdout と stderr をチャネル `1` と `2` のフレームにします。シェルが終わると、チャネル `3` に終了状態の JSON を送り、続けて `closed` を送って閉じます。

### 接続先と資格情報

接続先のアドレスは、まずクライアントの記録の `Address`（`POST /wfm/v1/clients` で指定）を使います。なければ、デバイスのプロファイル拡張 `x-margo-demo-extensions.host.address` を使います。どちらもなければ 409 を返します。

鍵は `SSH_KEY`（既定 `/ssh/id_ed25519`、ホストでは `.state/vms/id_ed25519`）で、ユーザーは `SSH_USER`（既定 `margo`）です。ホスト鍵は検証しません。VM を頻繁に作り直すデモなので、検証すると作り直すたびに接続が失敗するからです。

セッションの開始と終了は、イベントログの `gateway` チャネルに `SSH` として記録します。

## see-thru ゲートウェイの子では使えない

see-thru ゲートウェイの配下にある子ターゲットは、実体のない仮想的なデバイスです。シェルを開く相手がいないので、ターミナルは使えません。

standalone モードの子ターゲットには接続先アドレスがないので、409 になります。flightctl モードには、そもそも子ターゲットがありません。ゲートウェイ機器に管理クライアントが必要なためです。また flightctl モードでも、flightctl のデバイスを持たないクライアントに接続しようとすると 409 になります。
