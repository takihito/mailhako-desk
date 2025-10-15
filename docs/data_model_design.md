# データモデル設計

このドキュメントは、`mailhako-desk` が使用するデータベースのデータモデルを定義します。
データベースにはSQLiteを使用します。

## 1. `emails` テーブル

取得したメールのメタ情報を保存するためのテーブルです。

### 1.1. スキーマ

| カラム名         | データ型     | 制約                  | 説明                                         |
| ---------------- | ------------ | --------------------- | -------------------------------------------- |
| `id`             | `INTEGER`    | `PRIMARY KEY AUTOINCREMENT` | レコードの一意なID                               |
| `provider`       | `TEXT`       |                       | Provider                                |
| `message_id`     | `TEXT`       | `NOT NULL UNIQUE`     | メールの `Message-ID` ヘッダー値                 |
| `from_address`   | `TEXT`       | `NOT NULL`            | 送信者のメールアドレス                       |
| `to_addresses`   | `TEXT`       |                       | 受信者（カンマ区切り）                       |
| `cc_addresses`   | `TEXT`       |                       | CC（カンマ区切り）                           |
| `bcc_addresses`  | `TEXT`       |                       | BCC（カンマ区切り）                          |
| `subject`        | `TEXT`       |                       | 件名                                         |
| `received_at`    | `DATETIME`   | `NOT NULL`            | メールの受信日時                             |
| `body_file_path` | `TEXT`       | `NOT NULL`            | 本文が保存されているファイルへのパス         |
| `created_at`     | `DATETIME`   | `NOT NULL DEFAULT CURRENT_TIMESTAMP` | このレコードの作成日時                       |

### 1.2. CREATE TABLE文

```sql
CREATE TABLE IF NOT EXISTS emails (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    provider TEXT,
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
```

### 1.3. インデックス

高速な検索のため、以下のカラムにインデックスを作成します。

- `message_id`: メールIDによる高速な参照のため。（UNIQUE制約により多くのDBでは自動的にインデックスが作成されますが、明示的に指定を推奨します）
- `received_at`: 期間指定検索 (`--ago`) のため。
- `subject`: 件名検索 (`--subject`) のため。

```sql
CREATE INDEX IF NOT EXISTS idx_emails_received_at ON emails (received_at);
CREATE INDEX IF NOT EXISTS idx_emails_subject ON emails (subject);
```

## 2. スキーママイグレーション

将来的にスキーマの変更が必要になった場合に対応するため、シンプルなマイグレーション手順を定義します。

### 2.1. 方針

- `Alembic` や `go-migrate` のような高機能なマイグレーションツールは、プロジェクトの初期段階では導入しません。
- バージョン番号に基づき、順次SQLファイルを実行するシンプルな仕組みを採用します。

### 2.2. バージョン管理

- データベース内に、現在のスキーマバージョンを管理するための `schema_version` テーブルを作成します。
- このテーブルは単一の行と列（`version`）のみを持ち、現在のバージョン番号を整数で保持します。

```sql
CREATE TABLE IF NOT EXISTS schema_version (
    version INTEGER NOT NULL
);

-- 初期化時にバージョン1を挿入
INSERT INTO schema_version (version) SELECT 1 WHERE NOT EXISTS (SELECT * FROM schema_version);
```

### 2.3. マイグレーション手順

1.  **SQLファイルの準備**:
    - プロジェクト内に `migrations` ディレクトリを作成します。
    - スキーマを変更する場合、`up_2.sql`, `up_3.sql` のように、`up_<ターゲットバージョン>.sql` という命名規則でSQLファイルを配置します。
2.  **実行フロー**:
    - アプリケーション起動時に、まず `schema_version` テーブルから現在のDBバージョンを取得します。
    - アプリケーションが要求する最新のバージョンと比較します。
    - DBバージョンが古い場合、現在のバージョン+1から最新バージョンまでの `up_*.sql` ファイルを番号順に実行します。
    - 各SQLファイルの実行が成功するたびに、`schema_version` テーブルのバージョン番号を更新します。
    - すべてのマイグレーションが完了したら、通常のアプリケーション処理を開始します。
    - マイグレーションに失敗した場合は、エラーを報告してアプリケーションを終了します。