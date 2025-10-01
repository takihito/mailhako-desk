# データモデル設計

このドキュメントは、`mailhako-desk` が使用するデータベースのデータモデルを定義します。
データベースにはSQLiteを使用します。

## 1. `emails` テーブル

取得したメールのメタ情報を保存するためのテーブルです。

### 1.1. スキーマ

| カラム名         | データ型     | 制約                  | 説明                                         |
| ---------------- | ------------ | --------------------- | -------------------------------------------- |
| `id`             | `INTEGER`    | `PRIMARY KEY AUTOINCREMENT` | レコードの一意なID                               |
| `message_id`     | `TEXT`       | `NOT NULL UNIQUE`     | メールの `Message-ID` ヘッダー値                 |
| `from_address`   | `TEXT`       | `NOT NULL`            | 送信者のメールアドレス                       |
| `to_addresses`   | `TEXT`       |                       | 受信者（カンマ区切り）                       |
| `cc_addresses`   | `TEXT`       |                       | CC（カンマ区切り）                           |
| `bcc_addresses`  | `TEXT`       |                       | BCC（カンマ区切り）                          |
| `subject`        | `TEXT`       |                       | 件名                                         |
| `received_at`    | `DATETIME`   | `NOT NULL`            | メールの受信日時                             |
| `body_file_path` | `TEXT`       | `NOT NULL`            | 本文が保存されているファイルへのパス         |
| `created_at`     | `DATETIME`   | `NOT NULL DEFAULT CURRENT_TIMESTAMP` | このレコードの作成日時                       |

### 1.2. インデックス

高速な検索のため、以下のカラムにインデックスを作成します。

- `message_id`: メールIDによる高速な参照のため。
- `received_at`: 期間指定検索 (`--ago`) のため。
- `subject`: 件名検索 (`--subject`) のため。

### 1.3. CREATE TABLE文

```sql
CREATE TABLE IF NOT EXISTS emails (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    message_id TEXT NOT NULL UNIQUE,
    from_address TEXT NOT NULL,
    to_addresses TEXT,
    cc_addresses TEXT,
    bcc_addresses TEXT,
    subject TEXT,
    received_at DATETIME NOT NULL,
    body_file_path TEXT NOT NULL,
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_emails_message_id ON emails (message_id);
CREATE INDEX IF NOT EXISTS idx_emails_received_at ON emails (received_at);
CREATE INDEX IF NOT EXISTS idx_emails_subject ON emails (subject);
```
