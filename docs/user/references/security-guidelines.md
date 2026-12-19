**日本語** | [English](security-guidelines.en.md)

# セキュリティガイドライン

このデモは、ローカルの検証環境のためのものです。本番の安全性は想定していません。この章では、Margo のワークロード管理 API（Workload Management API）と証明書発行サービス（Margo Identity Service）が実装しているセキュリティ機能、デモのために緩めている箇所、本番に近づけるときに変えるべき点を説明します。

デモを人に見せる前に危ないところを知っておきたい人や、このデモを本番の設計の参考にしたい人に向けた章です。読み終えると、何が仕様どおりに守られていて、何がわざと開けてあるのかを区別できるようになります。

## 守っている範囲と緩めている範囲

ひと言でいえば、デバイスと管理サーバー（Workload Fleet Manager）の間の通信は Margo 仕様どおりに守り、その周りは検証しやすさを優先して開けてあります。守っているのは、ワークロード管理 API（TLS 1.3 と相互 TLS、SPIFFE ID による認証、受け入れポリシー）と、証明書発行サービス（初期信頼アンカー、一回限りの登録トークン）です。

一方、北向き REST と UI には認証がありません。レジストリ、中央コレクター、デバイスへの SSH も緩めてあります。秘密情報は `.state/` の下に平文のファイルで置きます（[秘密情報の保存場所](#秘密情報の保存場所)）。

次の図は、守っている通信と緩めている通信を描き分けたものです。

```mermaid
flowchart LR
  user["ブラウザー（誰でも）"] -->|"認証なし :8800"| ui["UI"]
  ui -->|"認証なし"| north["北向き REST"]
  subgraph gw["margo-gateway"]
    north
    wm["ワークロード管理 API :443"]
    mis["証明書発行サービス :9443"]
  end
  dev["デバイス"] ==>|"相互 TLS（TLS 1.3）<br/>身元証明書と受け入れポリシー"| wm
  dev ==>|"HTTPS（初期信頼アンカー）<br/>登録トークン・身元証明書・出荷時証明書"| mis
  dev -->|"認証なし :5050"| reg["レジストリ"]
  dev -->|"平文 HTTP :4318"| otel["中央コレクター"]
  gw -->|"SSH（ホスト鍵を確かめない）"| dev
```

太い矢印が Margo 仕様で守っている通信、細い矢印がデモのために緩めている通信です。太い矢印が 2 本しかないことに注目してください。Margo 仕様が決めているのは、この 2 本の守り方です。

## 実装しているセキュリティ機能

ここでは、Margo 仕様の範囲で実装しているセキュリティ機能を、通信の守り、識別と認可、データの完全性、運用の順に紹介します。

### 通信の守り

ワークロード管理 API は、TLS 1.3 だけ、HTTP/1.1 だけで受け付け、クライアント証明書（身元証明書。SPIFFE Verifiable Identity Document）を必須にしています（[Transport](https://docs.margo.org/specification/margo-management-interface/api-requirements-and-security/#transport)、[Minimum TLS Baseline](https://docs.margo.org/specification/identity/tls-requirements/#minimum-tls-baseline)）。

デバイスが最初に話す証明書発行サービスとレジストリは、インフラ CA で検証します。初回接続で相手を無条件に信じる方式は使いません（[Initial Trust Bootstrap](https://docs.margo.org/specification/identity/tls-requirements/#initial-trust-bootstrap)）。

受け付ける鍵も絞っています。ECDSA P-256 / P-384、Ed25519、RSA 3072 ビット以上（公開指数 65537 以上）だけです（[Cryptographic Requirements](https://docs.margo.org/specification/identity/svids/#cryptographic-requirements)）。

### 識別と認可

呼び出し元の識別には、検証した SPIFFE ID だけを使います。要求の中身から呼び出し元を取ることはしません（[Identity and Authentication](https://docs.margo.org/specification/margo-management-interface/api-requirements-and-security/#identity-and-authentication)）。要求の本文は相手が自由に書けるので、信じる根拠にならないからです。

認可は受け入れポリシーで決めます。SPIFFE ID で登録したクライアントだけを受け入れ、関係を無効化（retire）すると、有効な証明書を持っていても `403` になります（[Authorization](https://docs.margo.org/specification/identity/wfm-identity-profile/#authorization)）。

反対向きの確認もあります。クライアントは管理サーバーを SPIFFE ID で確かめ、DNS 名は使いません（[管理クライアントによる識別](https://docs.margo.org/specification/identity/wfm-identity-profile/#recognition-by-the-wfm-client)）。

証明書の取得は、既定で enrolled モードです。秘密鍵はデバイスから出ません。初回の登録トークンは一回限りで、Gateway はそのハッシュだけを照合します（[Acquisition Modes](https://docs.margo.org/specification/identity/credential-provisioning/#acquisition-modes)、[Key Handling](https://docs.margo.org/specification/identity/credential-provisioning/#key-handling)）。

独自拡張のゼロタッチ登録も、同じ考え方で守ります（仕様の外、[Identity Layers](https://docs.margo.org/specification/identity/credential-provisioning/#identity-layers-informative)）。出荷時証明書（Initial Device Identifier）は、信頼するメーカーの CA までのパス検証と `clientAuth` の確認をしてから使います。受け入れるのは、運用者が受け入れ予約したシリアル番号（または自動で受け入れるメーカー）だけです。名前と SPIFFE ID は管理サーバーが決め、予約のないデバイスの試行は記録します。

### データの完全性

デバイスに届く指示書が途中で書き換えられていないことも確かめます。クライアントは、State Manifest の ETag が本文の digest と一致すること、`manifestVersion` が増えていることを確かめます。YAML とバンドルの digest も照合し、合わなければ採用しません（[Client Validation Rules](https://docs.margo.org/specification/margo-management-interface/desired-state/#client-validation-rules)）。

Compose Archive も検証します。最上位ディレクトリは 1 つだけで、絶対パス、`..`、外を指すリンクは拒否します。setuid などのビットは落とし、合計は 64 MiB までです（[Security Constraints](https://github.com/margo/deployment-specification-compose/blob/pre-draft/specification/applications/application-registry.md#security-constraints)）。

### 運用の守り

流量制限は、ワークロード管理 API ではクライアントごと（`rateLimitPerMinute`）、登録エンドポイントでは送信元 IP ごとに 1 分 30 回です（[Retry Semantics](https://docs.margo.org/specification/margo-management-interface/api-requirements-and-security/#retry-semantics)）。

クライアントは、`[SECURITY]` 付きのログで異常を記録します（[Security Event Logging](https://docs.margo.org/specification/identity/identity-security-considerations/#security-event-logging)）。対象は、バンドルの拒否・番号の逆戻り・期限切れ、ETag の不一致、`manifestVersion` の巻き戻し、digest の検証失敗です。

テレメトリは、エンドユーザーが許可したときだけデバイスから外に送ります（[Exporting Observability Data](https://docs.margo.org/specification/observability/collecting-workload-observability-data/#exporting-observability-data)）。

### flightctl モードでの扱い

このうちクライアント側の項目は、standalone モードのデバイス上の Margo 管理クライアントの機能です。具体的には、サーバーの識別、証明書の取得、望ましい状態の完全性、セキュリティログです。

flightctl モードのデバイスには Margo 管理クライアントがありません。デバイスと管理サーバーの間は、flightctl 自身のしくみ（エージェントの相互 TLS 証明書）で守ります。Margo のワークロード管理 API とその認証は、flightctl モードでも API プレイグラウンド、適合性チェック、外部のクライアントのために動いています。

## デモのために緩めている箇所

ここからは、わざと緩めている箇所です。どれも、検証のしやすさやデモの手軽さを優先した結果です。人に触らせる環境に置くときは、特にこの節を確かめてください。

### 北向き API と UI に認証がない

北向き REST `/wfm/v1/*` には、認証も認可もありません。Gateway は `127.0.0.1:8480` だけに公開しています。けれども UI（`0.0.0.0:8800`）の nginx が `/wfm/` をすべて Gateway に中継するので、UI に届く人は誰でも全操作ができます。

全操作には、強い操作も含まれます。デプロイの作成・削除、デモのリセット、トラストアンカーのローテーション（`force` 付きを含む）、証明書の発行申請（Certificate Signing Request）への署名（`sign-csr`）があります。ブートストラップスクリプトの取得（新しい登録トークンを含む）と、デバイスの端末もできます。

さらに、端末の WebSocket は `Origin` を確認しません（`CheckOrigin` が常に許可）。

### デバイスへの SSH

standalone モードの端末機能では、Gateway がデバイスに SSH で接続します。このとき `ssh.InsecureIgnoreHostKey()` を使い、デバイスのホスト鍵を確認しません。VM を頻繁に作り直すためです。デプロイスクリプトの `vm_ssh` も、`StrictHostKeyChecking=no`、`UserKnownHostsFile=/dev/null` で接続します。

SSH 秘密鍵 `.state/vms/id_ed25519` にはパスフレーズがなく、Gateway のコンテナにもマウントされます。

VM のユーザー `margo` には、固定の既知のパスワードが設定されています（値は `deploy/50-edge-vms.sh` にあります）。SSH のパスワード認証が有効で、`sudo` はパスワードなしです。つまり、端末からはデバイスの root 権限に届きます。

### flightctl（flightctl モード）

flightctl API の設定では、`auth.insecureSkipTlsVerify: true` を指定しています。OIDC 発行者は平文 HTTP（`http://margo-gateway:8090/oidc`）です。署名を確認できるトークンを持つ利用者には、すべて `flightctl-admin` ロールを与えます。流量制限も `rateLimit.enabled: false` で切っています。`tools/fctl-api.sh` は `curl -k`（サーバー証明書を確認しない）で呼び出します。

もう 1 つ、信頼の置き方にも注意が必要です。flightctl モードでは、Gateway の flightctl アダプターが flightctl のデバイス状態をそのまま信じて、Margo の Profile と Deployment Status を作ります。これはデバイスが自分で署名した報告ではありません。

### ゼロタッチ登録

「自動で受け入れ」（`autoClaim`）をオンにしたメーカーは、そのメーカーの出荷時証明書を持つデバイスなら、誰が持ち込んだものでも受け入れます。盗まれたデバイスや、ほかの組織向けに出荷されたデバイスも区別できません。既定はオフです。本番では、買ったデバイスのシリアル番号だけを予約する運用にします。

出荷時証明書の失効（CRL、OCSP）は確かめません。メーカーの信頼をやめる（`DELETE /wfm/v1/ztp/manufacturers/{id}`）と、それ以後の新しい登録を断ります。ただし、登録済みのデバイスは身元証明書で更新するので、メーカーの信頼をやめても影響を受けません。止めるときは、デバイスを retire するか廃止します。

鍵の置き方も本物とは違います。メーカー役の CA の鍵と出荷時証明書の鍵は、ホストの `.state/` に平文で置きます（[秘密情報の保存場所](#秘密情報の保存場所)）。本物のメーカーなら、CA の鍵は HSM などに、出荷時証明書の鍵はデバイスの TPM やセキュアエレメントに置きます。

`deploy/70-ztp-device.sh` の初回起動スクリプトには出荷時証明書の秘密鍵が入り、cloud-init の設定（`.state/vms/<VM>-user-data`）にも埋め込まれます。一方、共通イメージのスクリプト（`GET /wfm/v1/ztp/image`）は認証なしで取得できますが、中身に秘密情報（登録トークン、鍵）は入っていません。

受け入れ待ちの記録（`attempts`）は、正しい出荷時証明書を持つデバイスの試行だけを残します。証明書発行サービスの登録の流量制限（送信元 IP ごとに 1 分 30 回）は、ゼロタッチ登録にも同じようにかかります。

### テレメトリの送信

デバイスのコレクターから中央コレクターへの送信は、平文 HTTP（`tls.insecure: true`、`http://192.168.150.1:4318`）です。中央コレクターに認証はありません。Kubernetes 用コレクターの `kubeletstats` も `insecure_skip_verify: true` です。

### レジストリ

`margo-registry`（`0.0.0.0:5050`）に認証はなく、削除も有効です（`REGISTRY_STORAGE_DELETE_ENABLED=true`）。パッケージやイメージの署名は検証せず、完全性は OCI の digest 照合に頼っています。

### デバイス上の権限

管理クライアント（standalone）と OTEL コレクターは `privileged` で動き、SELinux のラベル付けを無効にし、podman のソケットをマウントします。コレクターはホストの `/` を読み取り専用でマウントし、root で動きます。秘密鍵はソフトウェアで保存し（ファイルモード `0600`）、TPM などのハードウェアは使いません。

### 秘密情報の保存場所

秘密情報は、`.state/` の下に平文のファイルで置きます。次の表は、どのファイルに何が入っているかの一覧です。環境を人に渡すときや片付けるときに、扱いに注意すべきファイルを確かめるのに使ってください。

| ファイル | 内容 |
|---|---|
| `.state/flightctl/secrets.env`（`0600`） | PostgreSQL（管理者・アプリ・マイグレーター）と valkey のパスワード |
| `.state/flightctl/pki/`、`.state/flightctl/encryption/key` | flightctl の CA 鍵と暗号鍵 |
| `.state/margo/data/pki/*.key` | トラストドメインのルート CA・発行 CA・インフラ CA・管理サーバーの鍵、installed モードのクライアント鍵、OIDC 署名鍵 |
| `.state/margo/data/state.json`（`0600`） | 未使用の登録トークン（使用されるまで平文で保持） |
| `.state/vms/id_ed25519` | デバイス保守用の SSH 秘密鍵 |
| `.state/factory/<メーカー>/ca.key`、`devices/*/device.key` | `deploy/70-ztp-device.sh` のメーカー CA と出荷時証明書の秘密鍵 |
| `.state/vms/<VM>-firstboot.sh`（`0600`） | ゼロタッチ登録の初回起動スクリプト（出荷時証明書の秘密鍵を含みます） |
| `.state/margo/sim/` | シミュレーターの模擬メーカー CA の鍵、模擬デバイスの出荷時証明書と身元証明書の鍵 |
| `.state/vms/<VM>-user-data` | cloud-init の設定。flightctl モードではエージェントの登録設定（鍵を含む）も入ります |

もう 1 つ注意があります。`deploy/20-flightctl.sh` は秘密情報を環境変数でコンテナに渡すので、`podman inspect` で見えます。

### 公開しているポート

どのポートが誰に開いているかは、守りを考えるときの基本の情報です。次の表は、公開しているポートと、そのポートで求める認証の一覧です。「バインド」が `0.0.0.0` のものは、ホストに届く誰からでも接続できます。

| ポート | バインド | 内容 | 認証 |
|---|---|---|---|
| `8800` | `0.0.0.0` | UI（北向き API を中継） | なし |
| `9443` | `0.0.0.0` | 証明書発行サービス | 登録のみ（登録トークン、身元証明書、またはゼロタッチ登録の出荷時証明書） |
| `5050` | `0.0.0.0` | OCI レジストリ | なし |
| `4318` | `0.0.0.0` | 中央 OTLP/HTTP | なし |
| `443` | `192.168.150.2` | Margo のワークロード管理 API | 相互 TLS |
| `3443`、`7443` | `0.0.0.0` | flightctl API・エージェント用（flightctl モード） | OIDC / 相互 TLS |
| `8480` | `127.0.0.1` | 北向き REST | なし |
| `9095` | `127.0.0.1` | Prometheus | なし |

`deploy/10-networks.sh` は、firewalld の `libvirt` ゾーンで `7443`、`3443`、`443`、`9443`、`5050`、`4318` を開けます。他のゾーンの設定は変えません。

### その他

ほかにも、細かな緩めがいくつかあります。

- 証明書発行サービスは TLS 1.2 も受け付けます。
- 失効リスト（CRL）や OCSP はありません。失効は、受け入れポリシー（retire、削除）とトラストアンカーの廃止で代わりにします。
- 構築時に `curl | bash`（MicroShift の `quickrpm.sh`）や、チェックサムを確認しない `kubectl`・`helm` のダウンロードを使います。
- イベントログには、ワークロード管理 API と証明書発行サービスの要求・応答のボディ（証明書の発行申請や証明書チェーンを含む）を残します（ワークロード管理 API は最大 4000 文字、証明書発行サービスは 1500 文字）。
- デモのリセットは、レート制限を切ります（`rateLimitPerMinute: 0`）。

## 本番に近づけるときに変えること

最後に、このデモを本番の設計に近づけるときの方向を示します。前の節で緩めた箇所を、ほぼ同じ順に締め直していく形です。

### 入口を締める

まず、北向き API と UI に、利用者の認証（OIDC など）とロールによる認可を入れ、TLS で公開します。端末の WebSocket では `Origin` を確認します。

ポートは、必要なものだけを必要なネットワークに公開し、ホストのファイアウォールで制限します。証明書発行サービスも、必要がなければ TLS 1.3 のみにします。

### デバイスへの保守接続を締める

デバイスへの保守接続では、ホスト鍵を固定して確認します（`known_hosts`）。パスワード認証とパスワードなしの `sudo` をやめ、鍵にはパスフレーズか専用の鍵管理を使います。VM の初期設定でも既定のパスワードを使わず、cloud-init の設定に秘密情報を残しません。

### 秘密と鍵を守る

`.state/` の平文ファイルをやめ、秘密情報の管理基盤（podman secret、Vault など）を使います。CA の鍵、特にルート CA の鍵は、オフラインか HSM で保管します。

デバイスでは、`privileged` を必要最小限にし、SELinux を有効にします。秘密鍵は TPM などで保護します。

### 周辺のサービスを締める

flightctl では、`insecureSkipTlsVerify` をやめ、HTTPS の OIDC 発行者を使います。利用者ごとにロールを割り当て、流量制限を有効にします。

テレメトリでは、中央コレクターを TLS と認証付きにし、デバイスからの送信で `insecure` をやめます。レジストリでは、認証と TLS を必須にし、削除を制限し、署名（cosign など）を検証します。

ワークロード管理 API の流量制限は、`rateLimitPerMinute` を 0 にしないでください。

### 識別情報の運用を固める

ゼロタッチ登録では、「自動で受け入れ」を使わず、購入したシリアル番号だけを予約します。出荷時証明書の鍵をハードウェアで守り、メーカー CA の失効情報を確かめます。FDO や BRSKI など標準の方式が Margo で決まれば、それに置き換えます。

失効については、身元証明書の有効期間を短く保ち、必要なら失効のしくみを加えます。

### 構築手順を確かめる

構築手順では、ダウンロードするバイナリやスクリプトのチェックサムか署名を確認します。
