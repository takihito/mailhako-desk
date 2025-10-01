## 開発概要

本プロジェクトは、メールサーバーに接続しメールを取得アーカイブするためのシステムです。
接続方法は以下の手段をサポートしています。

- IMAP
- POP3
- Gmail API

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


