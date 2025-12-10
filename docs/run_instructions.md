# mailhako-desk 実行手順

このドキュメントは、`mailhako-desk` をローカル環境で実行するための手順をまとめたものです。以下の手順に従ってセットアップを行い、CLI コマンドを実行してください。

## 1. 前提条件

- **Go**: バージョン 1.24 以降がインストールされていること。
- **クライアントの種類**: デスクトップアプリ
- **リダイレクトURI**: `http://127.0.0.1:<任意のポート>/` が利用可能であること。
- **OS**: Linux, macOS, Windows

### 1.1 Gmail API を利用する場合

- Gmail API を利用するための OAuth クライアントが Google Cloud Console 上で設定済みであること。
- 上記クライアントに対応する `clientId` と `clientSecret` を控えておく。

### 1.2 Outlook (Office 365) を利用する場合

- Outlook (Office 365) を利用する場合は Azure Active Directory にアプリ登録を行い、`clientId` / `clientSecret` / `tenantId` と IMAP スコープ (`IMAP.AccessAsUser.All`) の委任許可を取得しておく。

### 1.3 IMAP を利用する場合
- IMAP サーバーのホスト名、ポート、認証情報（ユーザ名、パスワード）を取得しておくこと

## 2. ソースコードの取得

```bash
# リポジトリを取得（未取得の場合）
git clone https://github.com/takeda-akihito/mailhako-desk.git
cd mailhako-desk

# 依存関係の取得
go mod download
```

## 3. 設定ファイルの作成

既定の設定ファイルは `~/.config/mailhako-desk/config.yaml` です（ファイルパスは `--config` オプションで変更可能）。
`fetch.markAsRead` を `true` にすると取得後にサーバー上のメールを既読にし、`false` だと未読のまま保持できます。CLI で `mailhako-desk pull --read` / `--unread` を指定した場合はその実行に限り設定値を上書きします。

### 3.1 Gmail API を利用する場合

```yaml
log:
  level: info
  format: text

gmail:
  clientId: <Google OAuth クライアントID>
  clientSecret: <Google OAuth クライアントシークレット>
  redirectUri: http://127.0.0.1:8888/
  credentialsPath: ~/.config/mailhako-desk/credentials.json
  account: me
  scopes:
    - https://mail.google.com/
    - https://www.googleapis.com/auth/gmail.readonly

database:
  path: ~/.local/share/mailhako-desk/emails.sqlite

storage:
  baseDir: ~/.local/share/mailhako-desk/messages

fetch:
  markAsRead: true
```

> `credentialsPath` に指定したファイルは CLI 実行時に自動生成され、OAuth 認証で取得したトークンが保存されます。

### 3.2 Outlook (Office 365) を利用する場合

Outlook を利用するには、Gmail 設定に加えて `outlook` セクションを有効化します。Azure AD で作成したアプリ登録の資格情報を設定してください。

```yaml
log:
  level: info
  format: json

gmail:
  clientId: <Google OAuth クライアントID>
  clientSecret: <Google OAuth クライアントシークレット>
  redirectUri: http://127.0.0.1:3017/callback
  account: gmail
  scopes:
    - https://mail.google.com/
    - https://www.googleapis.com/auth/gmail.readonly
  credentialsPath: ~/.config/mailhako-desk/credentials.json

outlook:
  enabled: true
  clientId: <Azure AD アプリケーションID>
  clientSecret: <Azure AD クライアントシークレット>
  tenantId: <テナントID または common>
  redirectUri: http://127.0.0.1:3017/callback
  account: user@example.com
  credentialsPath: ~/.config/mailhako-desk/outlook_credentials.json
  scopes:
    - openid
    - offline_access
    - https://outlook.office.com/IMAP.AccessAsUser.All

database:
  path: ~/.local/share/mailhako-desk/emails.sqlite

storage:
  baseDir: ~/.local/share/mailhako-desk/messages

fetch:
  markAsRead: true
```

> Outlook セクションを `enabled: true` にすると `pull`/`view` 時に Outlook IMAP コネクタが利用されます。初回ログインは `mailhako-desk login --provider outlook` を実行してください。

### 3.3 IMAP を利用する場合

// TODO 実装と動作確認 

IMAP セクションを設定します。

```yaml
log:
  level: info

imap:
  server: imap.example.com
  port: 993          # TLS 利用時の既定値
  useTLS: true
  username: user@example.com
  password: <メールサーバーのパスワード>
  mailbox: INBOX     # 省略時は INBOX
  oauth2:
    clientId: <client_id>        # XOAUTH2 を利用する場合のみ設定
    clientSecret: <client_secret>
    refreshToken: <refresh_token>
    tokenURL: https://oauth2.googleapis.com/token

database:
  path: ~/.local/share/mailhako-desk/emails.sqlite

storage:
  baseDir: ~/.local/share/mailhako-desk/messages

fetch:
  markAsRead: true
```

- パスワードは平文で保存されるため、環境変数やパスワードマネージャー等での管理を推奨します。アプリパスワードや専用ユーザーを用意すると安全に運用できます。
- Gmail など XOAUTH2 が必須のサーバーでは `oauth2` ブロックを設定してください。`password` は不要です。

### 3.4 Gmail IMAP (XOAUTH2) の設定例

// TODO 実装と動作確認

Gmail の IMAP で XOAUTH2 を利用する場合は、以下のように OAuth クライアントとリフレッシュトークンを設定します。`pull` 実行時にアクセストークンが自動取得され、IMAP の `AUTHENTICATE XOAUTH2` で認証されます。

1. Google Cloud Console で「OAuth 同意画面」と「デスクトップアプリ」クライアントを作成。
2. `https://mail.google.com/` スコープでリフレッシュトークンを取得（既存 API クライアントのトークンを流用可能）。
3. `config.yaml` に以下を設定：

   ```yaml
   imap:
     server: imap.gmail.com
     port: 993
     useTLS: true
     username: user@gmail.com
     mailbox: INBOX
     oauth2:
       clientId: <gmail_client_id>
       clientSecret: <gmail_client_secret>
       refreshToken: <gmail_refresh_token>
       tokenURL: https://oauth2.googleapis.com/token
   ```

> 注意: Gmail IMAP はパスワード認証を許可していない場合があります。その場合は必ず XOAUTH2 を利用してください。認証が失敗する場合はリフレッシュトークンの有効期限やスコープを確認してください。

## 4. ビルド（任意）

下記コマンドでバイナリを作成できます。`go run` を利用する場合はこの手順は不要です。

```bash
# バイナリを build/ ディレクトリに出力
GOFLAGS='-trimpath' go build -o build/mailhako-desk ./cmd/mailhako-desk
```

## 5. CLI の実行

### 5.1 ヘルプ表示

```bash
# go run で実行
GOFLAGS='-trimpath' go run ./cmd/mailhako-desk --help

# もしくはビルド済みバイナリを実行
./build/mailhako-desk --help
```

### 5.2 初回の メール取得

```bash
# プロバイダーを指定してログイン
# Gmail を利用する場合
go run ./cmd/mailhako-desk login --provider gmail
# Outlook を利用する場合
go run ./cmd/mailhako-desk login --provider outlook
# IMAP を利用する場合 // TODO

# 過去7日分のメールを取得（自動的に利用可能なプロバイダを選択）
go run ./cmd/mailhako-desk pull --ago 7d

# Gmail のみを取得対象にする場合
go run ./cmd/mailhako-desk pull --ago 7d --provider gmail

# Gmail と Outlook の両方を一度に取得する場合
go run ./cmd/mailhako-desk pull --ago 7d --all
```

- 事前に `mailhako-desk login` でトークンを取得してください。
  - Gmail を利用する場合は `mailhako-desk login --provider gmail` で Google アカウントにサインインし、取得したトークンを基に Gmail API へ接続します。
  - Outlook を利用する場合は `mailhako-desk login --provider outlook` で Azure AD にサインインし、取得したトークンを基に IMAP へ接続します。
  - TODO: IMAP 利用時は設定した認証方式でログインし（パスワード または XOAUTH2）、`mailbox` に設定したフォルダからメッセージが取得されます。
- `--read` を付けると取得したメッセージをサーバー側で既読として扱い（IMAP/Outlook は `BODY[]` を使用し、Gmail API は `UNREAD` ラベルを削除）、`--unread` を付けると未読のまま取得します。どちらも省略した場合は `fetch.markAsRead` の値が利用されます。

`--provider` オプションは `imap` / `gmail` / `outlook` を明示的に選ぶ場合に利用し、`--all` は Gmail と Outlook を順番に処理します（両方の設定と認証情報が必要です）。

どちらのモードでも、メール本文が `storage.baseDir` 配下に、メタデータが SQLite データベースに保存されます。

### 5.3 保存済みメールの閲覧

- メール一覧
  ```bash
  go run ./cmd/mailhako-desk view --ago 3d --limit 20
  ```

- 特定の Message-ID を表示
  ```bash
  go run ./cmd/mailhako-desk view --message-id '<message-id>'
  ```

## 6. ログと出力

- ログレベルは `--verbose`（`-v`）で INFO、`-vv` で DEBUG まで拡張できます。
- エラーが発生した場合は JSON 形式で `stderr` に出力されます。内容を確認して設定ファイル・トークンなどをご確認ください。

## 7. 後片付け

- 認証情報をリセットしたい場合は、`mailhako-desk logout --provider gmail`（Gmail）または `mailhako-desk logout --provider outlook` を実行し、必要に応じて `credentialsPath` のファイルを削除してください。
- 保存済みデータを全て消去する際は、`database.path` の SQLite ファイルと `storage.baseDir` 配下のディレクトリを削除します。

---

上記手順で `mailhako-desk` の CLI をセットアップし、`pull`/`view` コマンドが正常に動作することが確認できます。


## 参考

- [Gmail 用に IMAP メール クライアントの設定を選択する](https://support.google.com/mail/answer/78892?sjid=9717983581548518648-NC)

### Google Cloud で OAuth クライアントID/シークレットを作成

- Google Cloud Console にアクセス。
- プロジェクトを選択（または新規作成）。
- 左メニュー → 「APIとサービス」 > 「認証情報」。
- 「認証情報を作成」 → OAuth クライアントID を選択。
- 事前に OAuth同意画面 を設定する必要があるので、最初に「外部/内部」「アプリ名」「サポートメール」「スコープ（email, profile, Gmail APIなど）」を入力。
- 「アプリケーションの種類」を選択（例: Webアプリ, デスクトップアプリ）。
- リダイレクトURI（例: http://localhost:8080/callback）を登録。
- 作成すると クライアントID と クライアントシークレット が表示される。

### Gmail IMAP 設定

- Gmail → 設定 → すべての設定 → メール転送と POP/IMAP → IMAP を有効。保存。
- 認証方式を選ぶ
- 推奨: OAuth 2.0 (XOAUTH2)。スコープは https://mail.google.com/ を要求。access_type=offline でリフレッシュトークン取得。
- 代替: アプリ パスワード（Google アカウントで2段階認証を有効化 → アプリパスワード発行）。通常パスワードは不可。
- 接続先
- IMAP: imap.gmail.com, ポート 993, SSL/TLS 必須
- SMTP(送信が必要なら): smtp.gmail.com, 587(STARTTLS) または 465(SSL)


### Outlook IMAP 設定
- Outlook (Office 365) の場合、IMAP は https://outlook.office365.com/ でホストされている。
- ポートは 993、SSL/TLS を使用。
- 認証には OAuth2 を利用する。Azure AD でアプリ登録し、IMAP.AccessAsUser.All スコープを付与。
- ユーザー名はメールアドレス、パスワードは不要（アクセストークンで認証）。
- 接続先情報
  - IMAP サーバー: outlook.office365.com
  - ポート: 993
  - セキュリティ: SSL/TLS
  - 認証方式: OAuth2 (IMAP.AccessAsUser.All スコープ)
  - アクセストークンの取得には、Azure AD の OAuth 2.0 フローを使用します。
  - リフレッシュトークンを利用してアクセストークンを更新します。 
