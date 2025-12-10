## 開発概要

本プロジェクトは、メールサーバーに接続しメールを取得アーカイブするためのシステムです。
接続方法は以下の手段をサポートしています。

- Gmail API（Google アカウントの OAuth 2.0 認証を利用）
- Outlook (Microsoft 365) IMAP（OAuth 2.0 / XOAUTH2 認証）
- 汎用 IMAP（ユーザー名 + パスワード、または XOAUTH2）

IMAP では、ユーザー名＋パスワードに加えて Gmail などが要求する `XOAUTH2` での認証にも対応しています。

ローカル環境で動作し、取得したメールはメタ情報をデータベース(SQLite)に、本文をファイルシステムに保存します。


## 認証

### Gmail OAuth 2.0

- Google Cloud で「OAuth 同意画面」→「デスクトップアプリ」クライアントを作成。
- リダイレクト URI 例: `http://127.0.0.1:8888/`
- スコープ例:
  - Gmail API: `https://www.googleapis.com/auth/gmail.readonly`
  - IMAP/SMTP: `https://mail.google.com/`
- 初回ログインでブラウザ承認を実施し、取得したアクセストークンとリフレッシュトークンを `credentials.json` に保存。
- IMAP/SMTP では SASL XOAUTH2 で以下の形式を送信: `user=<email>\x01auth=Bearer <access_token>\x01\x01`
- プロトコル設定例:
  - IMAP: `imap.gmail.com:993`（TLS）
  - SMTP: `smtp.gmail.com:465`（TLS）または 587（STARTTLS）

### Outlook OAuth 2.0 (Microsoft Entra ID)

- Azure Portal でアプリ登録を行い、クライアント ID / シークレット / テナント ID を取得。
- リダイレクト URI 例: `http://127.0.0.1:8889/`
- スコープ例:
  - `openid`
  - `offline_access`
  - `https://outlook.office.com/IMAP.AccessAsUser.All`
- `mailhako-desk login --provider outlook` でブラウザフローを起動し、取得したトークンを `outlook_credentials.json` に保存。
- IMAP 接続先: `outlook.office365.com:993`（TLS）


## メールデータの保存

メタ情報（ID, 送信者,受信者,日時,件名）をデータベース(SQLite)に保存。
メール本文はファイルシステムに保存。


## 操作

以下のようなコマンドラインインターフェースを提供。

- 認証
  - Gmail: `mailhako-desk login --provider gmail`
  - Outlook: `mailhako-desk login --provider outlook`
  - 認証情報削除: `mailhako-desk logout --provider <gmail|outlook>`
- メールの取得: `mailhako-desk pull --ago <duration>` (例: `--ago 30d` は過去30日分)
- メールの参照: `mailhako-desk view --message-id <message-id>`
- メールの参照: `mailhako-desk view --ago <duration>` 
  - 過去指定期間のメールのIDと件名一覧を表示
- メールの参照: `mailhako-desk view --ago <duration> --subject <keyword>` 
  - 過去指定期間のメールのIDと件名一覧を表示


## MCPサーバ機能

現行バージョンには MCP サーバー機能は含まれていません。（将来追加する場合は JSON-RPC ベースの設計を検討）

## 設定ファイル仕様
- 既定設定ファイル: `~/.config/mailhako-desk/config.yaml`
- 機密値は環境変数で参照し、ファイルへ平文保存しない。
- 以下は設定ファイルの例:であり実際の構成は要件に応じて変更可能。
- `fetch.markAsRead` で取得後にサーバー上のメールを既読にするか未読のまま残すかを制御する（既定値は `true`）。CLI から `mailhako-desk pull --read/--unread` で一時的に上書きできる。

```yaml
# mailhako-desk.yaml
# Gmail OAuth2 Client settings
gmail:
  clientId: <client_id>
  clientSecret: <client_secret>
  redirectUri: http://127.0.0.1:<any free port>/
  credentialsPath: ~/.config/mailhako-desk/credentials.json
  scopes:
    - https://mail.google.com/
    - https://www.googleapis.com/auth/gmail.readonly
# Outlook OAuth2 settings
outlook:
  enabled: true
  clientId: <client_id>
  clientSecret: <client_secret>
  tenantId: <tenant_id>
  redirectUri: http://127.0.0.1:8889/
  credentialsPath: ~/.config/mailhako-desk/outlook_credentials.json
  account: work
# IMAP settings
imap:
  server: imap.example.com
  port: 993
  useTLS: true
  username: <email>
  password: <password or app password>
  mailbox: INBOX
  oauth2:
    clientId: <client_id>
    clientSecret: <client_secret>
    refreshToken: <refresh_token>
    tokenURL: https://oauth2.googleapis.com/token
fetch:
  markAsRead: true
```

## システム構成

- 開発言語: Go (1.24以上)
- 依存管理: Go Modules
- データベース: SQLite
- パッケージ: 標準ライブラリを中心に使用
  - net/mail, golang.org/x/oauth2, google.golang.org
- ビルド/テスト/Lint: Makefile経由
- CI: GitHub Actions
- 対応OS: macOS, Linux Windows
- 外部通信: Gmail (IMAP, Gmail API), Outlook IMAP

### Makefile

システム構成に合わせたMakefileの例を以下に示します。
状況要件に応じて適宜修正してください。

```Makefile

APP_NAME := mailhako-desk
BUILD_DIR := ./build
VERSION := 0.1.0
BUILD_TIME := $(shell date -u +"%Y-%m-%dT%H:% M:%SZ")
GIT_COMMIT := $(shell git rev-parse --short HEAD)
LDFLAGS := -X main.version=$(VERSION) -X main.buildTime=$(BUILD_TIME) -X main.gitCommit=$(GIT_COMMIT)
GO_FILES := $(shell find . -type f -name '*.go' -not -path "./vendor/*")

.PHONY: all build test lint clean

all: build
build:
    go build -ldflags "$(LDFLAGS)" -o $(BUILD_DIR)/$(APP_NAME) cmd/mailhako-desk/main.go
test:
    go test -v ./...
lint:
    golangci-lint run
clean:
    rm -f $(BUILD_DIR)/$(APP_NAME)
```
