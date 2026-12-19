**日本語** | [English](api-playground.en.md)

# API プレイグラウンド

この文書では、「API プレイグラウンド」画面から Margo のワークロード管理 API に相互 TLS の本物の要求を送り、応答の意味を確かめる方法を説明します。

デバイスの管理クライアントは、裏で管理サーバーと多くのやり取りをしています。ふだんは目に見えないこのやり取りを、1 つずつ手で試せるのがプレイグラウンドです。
仕様書を読んで「本当にこう返るのか」と気になったときに、その場で確かめられます。

## 仕組み

プレイグラウンドの要求は、ブラウザからワークロード管理 API へ直接送られるわけではありません。
ブラウザは証明書を持たないので、Gateway が代わりにデバイスになりきって送ります。次の図は、その流れを描いたものです。

```mermaid
sequenceDiagram
  autonumber
  participant U as 利用者（ブラウザ）
  participant G as Gateway（POST /wfm/v1/playground）
  participant W as ワークロード管理 API（192.168.150.2:443）
  U->>G: 要求を選んで「送信」
  G->>W: 仮想デバイス ui-playground の身元証明書で相互 TLS 接続し、要求を送る
  W-->>G: 応答（ステータス・ヘッダー・本文）
  G-->>U: 送った内容と返ってきた内容を表示
```

送り手になるのは、仮想デバイス `ui-playground` です。
Gateway がこの仮想デバイス用の身元証明書を持ち、実際のワークロード管理 API（`https://192.168.150.2:443`）に相互 TLS で接続します。
つまり、本物のデバイスと同じ入口を、同じ規則で通ります。この画面が使う API は `POST /wfm/v1/playground` です。

仮想デバイスは、最初に要求を送ったときに作られます。「リセット」を押すと消えます。

送信に使う証明書は、選び直せます。
「ui-playground の正しい証明書」のほか、「証明書なし」や「信頼されない CA が発行した証明書」などを選ぶと、管理サーバーが不正な相手をどう拒否するかを試せます。

指示書に関わる要求を試すには、先に仮想デバイスへ何かをデプロイしておく必要があります。
画面の「→ カタログから ui-playground へデプロイ」でデプロイすると、State Manifest やバンドルの取得を試せるようになります。

## 試せる要求

要求は、デバイスの一生に沿って 4 つのグループに分かれています。
自分の特性を報告し（1）、指示を受け取り（2）、結果を報告する（3）。そして、そのすべての前提として本人確認がある（4）、という並びです。

次の画面は、グループ 2 の「指示書一覧（State Manifest）を取得」を選んだところです。

![API プレイグラウンドの画面。要求の一覧、送信の行、証明書の選択、ヘッダーの追加に番号を付けている](../../images/screens/ja/playground.png)

- ① 試せる要求の一覧です。押すと、右側にその要求が入ります。
- ② メソッドとパスです。書き換えてから「送信」を押すこともできます。
- ③ 送信に使う証明書を選びます。正しい証明書のほか、拒否される証明書も選べます。
- ④ 「ヘッダーを追加」で、送るヘッダーを足します。

次の表は、試せる要求と、それぞれで確かめられることの一覧です。仕様の該当箇所へのリンクも付けています。

| グループ | 要求 | 確かめること | 仕様の該当箇所 |
|---|---|---|---|
| 1. プロファイル | プロファイルを報告 | 初回は 201、2 回目は 200（置き換え） | [Profiles](https://docs.margo.org/specification/margo-management-interface/profiles/#response-codes) |
| | キーの重複（422） | 意味の誤りは 422 と `errors[]` | [semantic-error](https://docs.margo.org/specification/problem-types/#semantic-error) |
| | ゲートウェイより先に配下の機器を報告（404） | 配下の機器の ID は URL で `/` を `%2F` にして送る。親が先。404 `gateway-not-found` | [Route Parameters](https://docs.margo.org/specification/margo-management-interface/profiles/#route-parameters)、[See-thru gateways](https://docs.margo.org/specification/margo-management-interface/profiles/#see-thru-gateways) |
| | 独自の用語の対応付けを登録 | Profile mapping（仕様では意図のみ） | [Profile Mapping](https://docs.margo.org/specification/margo-management-interface/profile-mapping/) |
| | プロファイルを削除 | 204、もう一度送ると 404 `workload-target-not-found` | [workload-target-not-found](https://docs.margo.org/specification/problem-types/#workload-target-not-found) |
| 2. 指示の受け取り | 指示書一覧（State Manifest）を取得 | `manifestVersion`、ETag、`Cache-Control: private` | [Endpoints: State Manifest](https://docs.margo.org/specification/margo-management-interface/desired-state/#endpoints-state-manifest) |
| | 変更があるときだけ取得（304） | `If-None-Match` に ETag を付けると 304 | [State Manifest Endpoint](https://docs.margo.org/specification/margo-management-interface/desired-state/#state-manifest-endpoint) |
| | 受け取れない形式を指定（406） | 対応しない `Accept` には 406 | [Request Headers](https://docs.margo.org/specification/margo-management-interface/desired-state/#request-headers) |
| | デプロイ指示書（YAML）を取得 | 本文の sha256 が URL のダイジェストと一致、`immutable` キャッシュ | [Endpoints: Individual Deployment YAML](https://docs.margo.org/specification/margo-management-interface/desired-state/#endpoints-individual-deployment-yaml) |
| | gzip で取得 | `Content-Encoding: gzip`、`Vary` | [Content-Addressable Endpoints](https://docs.margo.org/specification/margo-management-interface/desired-state/#content-addressable-endpoints) |
| | まとめて取得（tar.gz バンドル） | 参照している YAML がちょうど入っていること | [Endpoints: Deployment Bundle](https://docs.margo.org/specification/margo-management-interface/desired-state/#endpoints-deployment-bundle) |
| | 存在しないダイジェスト（404） | 404 `deployment-not-found` / `invalid-bundle` | [deployment-not-found](https://docs.margo.org/specification/problem-types/#deployment-not-found) |
| 3. 状態の報告 | デプロイの状態を報告 | 初回 201、以後 200。本文に `workloadTargetId`（どの配置先の報告か）が必ず入る | [Deployment Status](https://docs.margo.org/specification/margo-management-interface/deployment-status/#response-codes) |
| | 間違った状態を報告（422） | 列挙にない状態は 422 | [Status Attributes](https://docs.margo.org/specification/margo-management-interface/deployment-status/#status-attributes) |
| 4. 本人確認と許可 | クライアント証明書なし | TLS ハンドシェイクで拒否 | [Identity and Authentication](https://docs.margo.org/specification/margo-management-interface/api-requirements-and-security/#identity-and-authentication) |
| | 他の管理サーバー用の証明書 | この管理サーバーの名前空間外の身元証明書は拒否 | [管理サーバーによる識別](https://docs.margo.org/specification/identity/wfm-identity-profile/#recognition-by-the-wfm) |
| | 信頼されない CA の証明書 | ID が正しくても、bundle につながらなければ拒否 | [Certificate Validation](https://docs.margo.org/specification/identity/tls-requirements/#certificate-validation) |

はじめての方は、グループ 2 の最初の 2 つを続けて試してみてください。
1 回目の取得で返った ETag を付けて 2 回目を送ると、304 が返ります。デバイスが、変化がないときに無駄なデータを受け取らずに済む仕組みを体験できます。

## 応答の見方

結果の欄には、実際に送った内容と、返ってきた内容（ステータス、ヘッダー、本文）が並びます。
Margo の応答は、ヘッダーに多くの意味を持たせています。そのため、主なヘッダーには画面上で説明が付きます。

次の画面は、指示書一覧を取得した結果です。

![送信の結果。ステータス、返ってきたヘッダー、返ってきた内容に番号を付けている](../../images/screens/ja/playground-response.png)

- ① ステータスです。送信に使った証明書と、相手（管理サーバー）の証明書の ID も表示されます。
- ② 返ってきたヘッダーです。主なヘッダーには、右側に意味が添えられます。
- ③ 返ってきた内容（本文）です。

次の表は、とくに大事なヘッダーとその意味の一覧です。

| ヘッダー | 意味 |
|---|---|
| `ETag` | 本文の sha256（強い ETag）。次回 `If-None-Match` に付けると変化の有無が分かります |
| `Cache-Control` | 一覧は毎回確認（`private`、`no-cache`）、指示書とバンドルは内容が変わらない（`immutable`） |
| `Content-Type` | Margo で決められたデータ形式 |
| `Retry-After` | この秒数が過ぎるまで再試行してはいけない（429 / 503） |
| `Vary` | `Accept` / `Accept-Encoding` によって返す内容が変わる |
| `Location` | 作成したデータの URL |

エラーのときは、RFC 9457 の problem details（`type`、`title`、`status`、`detail`）が本文で返ります（[Error Responses](https://docs.margo.org/specification/margo-management-interface/api-requirements-and-security/#error-responses)）。
決まった形でエラーが返るので、デバイスは `type` を見るだけで、何が起きたかを機械的に判断できます。
`type` の一覧は、[ワークロード管理 API と証明書発行サービス](../references/wm-api.md) と、仕様の [Problem Types](https://docs.margo.org/specification/problem-types/) にあります。

## 再試行の挙動を試す

管理サーバーが忙しいときやメンテナンス中に、たくさんのデバイスが一斉にやり直すと、管理サーバーはさらに苦しくなります。
そこで仕様は、管理サーバーが「いつやり直してよいか」をデバイスに伝える決まりを定めています（[Retry Semantics](https://docs.margo.org/specification/margo-management-interface/api-requirements-and-security/#retry-semantics)）。

この決まりは、「管理サーバーの設定」のスイッチで試せます。
オンにすると、プレイグラウンドからの要求でも、デバイスからの要求でも、再試行の指示が返るようになります。

![管理サーバーの設定の画面。メンテナンスモードとアクセス回数の制限に番号を付けている](../../images/screens/ja/settings.png)

- ① 「メンテナンスモード」のスイッチをオンにすると、管理サーバーが 503 を返します。
- ② 「アクセス回数の制限」に 1 分あたりの回数を入れると、超えた要求に 429 を返します。0 は無制限です。

「メンテナンスモード（503 を返す）」をオンにすると、管理サーバーは 503 を返します。
応答には、`Retry-After`、`retryable: true`、`backoffStrategy: exponential` が含まれます。
メンテナンスモードの間は、画面上部に「メンテナンス中（503 を返しています）」と表示されます。

「アクセス回数の制限（429 を返す）」で回数（たとえば 2 回/分）を設定すると、それを超えた要求に 429 と `Retry-After` が返ります。

次の図は、再試行の指示を受けたクライアントの正しい振る舞いを描いたものです。

```mermaid
sequenceDiagram
  participant C as クライアント
  participant W as ワークロード管理 API
  C->>W: 要求
  W-->>C: 503 または 429（Retry-After: N 秒）
  Note over C: N 秒が過ぎるまで再試行しない
  C->>W: 再試行
  W-->>C: 200
```

大事なのは、クライアントが `Retry-After` の秒数をきちんと待つことです。これを守れば、管理サーバーは混雑から回復できます。
