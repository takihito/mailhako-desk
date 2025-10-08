## 開発概要

本プロジェクトは、メールサーバーに接続しメールを取得アーカイブするためのシステムです。
接続方法は以下の手段をサポートしています。

- Gmail API
- IMAP（単一メールボックス取得）
- POP3（将来対応予定）

IMAP では、ユーザー名＋パスワードに加えて Gmail などが要求する `XOAUTH2` での認証にも対応しています。

ローカル環境で動作し、取得したメールはメタ情報をデータベース(SQLite)に、本文をファイルシステムに保存します。


## 認証

Google Cloud で「OAuth 同意画面」→「デスクトップアプリ」クライアント作成。
リダイレクト: http://127.0.0.1:<any free port>/ を使用。

- スコープ:
  - IMAP/SMTP 用: https://mail.google.com/
  - Gmail API 用: https://www.googleapis.com/auth/gmail.readonly など
  - 初回はブラウザで同意→access_token と refresh_token をローカル安全保管。
  - IMAP/SMTP では SASL XOAUTH2 で送る:
  - user=<email>\x01auth=Bearer <access_token>\x01\x01
- プロトコル設定
  - IMAP: imap.gmail.com:993（TLS）
  - SMTP: smtp.gmail.com:465（TLS）または 587（STARTTLS）
  - POP3 は単端末運用以外は非推奨。

https://support.google.com/workspacemigrate/answer/9222992?hl=ja


## メールデータの保存

メタ情報（ID, 送信者,受信者,日時,件名）をデータベース(SQLite)に保存。
メール本文はファイルシステムに保存。


## 操作

以下のようなコマンドラインインターフェースを提供。

- メールの取得: `mailhako-desk pull --ago <duration>` (例: `--ago 30d` は過去30日分)
- メールの参照: `mailhako-desk view --message-id <message-id>`
- メールの参照: `mailhako-desk view --ago <duration>` 
  - 過去指定期間のメールのIDと件名一覧を表示
- メールの参照: `mailhako-desk view --ago <duration> --subject <keyword>` 
  - 過去指定期間のメールのIDと件名一覧を表示


## MCPサーバ機能

- MCP機能は、JSON-RPC (JSON Remote Procedure Call) プロトコルを使用してMCPサーバーと通信します。
- このプロトコルでは、コマンドの入力と出力はすべてJSON形式である必要があります。

## 設定ファイル仕様
- 既定設定ファイル: `~/.config/mailhako-desk/config.yaml`
- 機密値は環境変数で参照し、ファイルへ平文保存しない。
- 以下は設定ファイルの例:であり実際の構成は要件に応じて変更可能。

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
- 外部通信: Gmail (IMAP, Gmail API) // TODO: Other mail servers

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


