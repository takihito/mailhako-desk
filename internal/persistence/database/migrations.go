package database

import (
	"context"
	"database/sql"
	"embed"
	"fmt"
	"strings"
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

func applyMigrations(ctx context.Context, db *sql.DB) error {
	if err := ensureSchemaVersionTable(ctx, db); err != nil {
		return err
	}

	current, err := currentVersion(ctx, db)
	if err != nil {
		return err
	}

	for version := current + 1; version <= targetSchemaVersion; version++ {
		script, err := migrationsFS.ReadFile(fmt.Sprintf("migrations/up_%d.sql", version))
		if err != nil {
			return fmt.Errorf("load migration up_%d.sql: %w", version, err)
		}

		if err := runMigration(ctx, db, version, string(script)); err != nil {
			return err
		}
	}

	return nil
}

func ensureSchemaVersionTable(ctx context.Context, db *sql.DB) error {
	if _, err := db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS schema_version (version INTEGER NOT NULL);`); err != nil {
		return fmt.Errorf("create schema_version table: %w", err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO schema_version (version)
        SELECT 0 WHERE NOT EXISTS (SELECT 1 FROM schema_version);
    `); err != nil {
		return fmt.Errorf("initialise schema version: %w", err)
	}
	return nil
}

func currentVersion(ctx context.Context, db *sql.DB) (int, error) {
	var version int
	if err := db.QueryRowContext(ctx, `SELECT version FROM schema_version LIMIT 1;`).Scan(&version); err != nil {
		return 0, fmt.Errorf("select schema version: %w", err)
	}
	return version, nil
}

func setVersion(ctx context.Context, db *sql.DB, version int) error {
	if _, err := db.ExecContext(ctx, `UPDATE schema_version SET version = ?;`, version); err != nil {
		return fmt.Errorf("update schema version: %w", err)
	}
	return nil
}

func runMigration(ctx context.Context, db *sql.DB, version int, script string) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin migration %d: %w", version, err)
	}

	if strings.TrimSpace(script) != "" {
		if _, err := tx.ExecContext(ctx, script); err != nil {
			if rbErr := tx.Rollback(); rbErr != nil {
				return fmt.Errorf("apply migration %d: %v (rollback error: %w)", version, err, rbErr)
			}
			return fmt.Errorf("apply migration %d: %w", version, err)
		}
	}

	if _, err := tx.ExecContext(ctx, `UPDATE schema_version SET version = ?;`, version); err != nil {
		if rbErr := tx.Rollback(); rbErr != nil {
			return fmt.Errorf("record migration %d: %v (rollback error: %w)", version, err, rbErr)
		}
		return fmt.Errorf("record migration %d: %w", version, err)
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit migration %d: %w", version, err)
	}

	return nil
}
