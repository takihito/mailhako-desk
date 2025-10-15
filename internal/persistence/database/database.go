package database

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

const targetSchemaVersion = 2

// ErrNotFound indicates that the requested email record does not exist.
var ErrNotFound = errors.New("email not found")

// Repository manages persistence for email metadata.
type Repository struct {
	db *sql.DB
}

// Email represents a row in the emails table.
type Email struct {
	ID           int64
	Provider     string
	MessageID    string
	FromAddress  string
	ToAddresses  string
	CCAddresses  string
	BCCAddresses string
	Subject      string
	ReceivedAt   time.Time
	BodyFilePath string
	CreatedAt    time.Time
}

// Open initialises the SQLite database at the given path and applies migrations.
func Open(ctx context.Context, path string) (*Repository, error) {
	if path == "" {
		return nil, errors.New("database path must not be empty")
	}

	if path != ":memory:" {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return nil, fmt.Errorf("create database directory: %w", err)
		}
	}

	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, fmt.Errorf("open sqlite database: %w", err)
	}

	db.SetConnMaxLifetime(0)
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)

	if err := enablePragmas(ctx, db); err != nil {
		db.Close()
		return nil, err
	}

	if err := applyMigrations(ctx, db); err != nil {
		db.Close()
		return nil, err
	}

	return &Repository{db: db}, nil
}

// Close releases the underlying database connection.
func (r *Repository) Close() error {
	if r == nil || r.db == nil {
		return nil
	}
	return r.db.Close()
}

// CreateEmail stores a new email metadata record and returns its row ID.
func (r *Repository) CreateEmail(ctx context.Context, email Email) (int64, error) {
	if err := validateEmail(email); err != nil {
		return 0, err
	}

	res, err := r.db.ExecContext(ctx, `
        INSERT INTO emails (
            provider,
            message_id,
            from_address,
            to_addresses,
            cc_addresses,
            bcc_addresses,
            subject,
            received_at,
            body_file_path
        ) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
    `,
		email.Provider,
		email.MessageID,
		email.FromAddress,
		email.ToAddresses,
		email.CCAddresses,
		email.BCCAddresses,
		email.Subject,
		toDBTime(email.ReceivedAt),
		email.BodyFilePath,
	)
	if err != nil {
		return 0, fmt.Errorf("insert email: %w", err)
	}

	id, err := res.LastInsertId()
	if err != nil {
		return 0, fmt.Errorf("retrieve inserted id: %w", err)
	}

	return id, nil
}

// GetEmailByMessageID retrieves an email by its Message-ID value.
func (r *Repository) GetEmailByMessageID(ctx context.Context, messageID string) (Email, error) {
	var email Email
	var (
		receivedAt string
		createdAt  string
		provider   sql.NullString
	)
	err := r.db.QueryRowContext(ctx, `
        SELECT
            id,
            provider,
            message_id,
            from_address,
            to_addresses,
            cc_addresses,
            bcc_addresses,
            subject,
            received_at,
            body_file_path,
            created_at
        FROM emails
        WHERE message_id = ?
    `, messageID).Scan(
		&email.ID,
		&provider,
		&email.MessageID,
		&email.FromAddress,
		&email.ToAddresses,
		&email.CCAddresses,
		&email.BCCAddresses,
		&email.Subject,
		&receivedAt,
		&email.BodyFilePath,
		&createdAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return Email{}, ErrNotFound
	}
	if err != nil {
		return Email{}, fmt.Errorf("query email: %w", err)
	}

	email.ReceivedAt, err = fromDBTime(receivedAt)
	if err != nil {
		return Email{}, fmt.Errorf("parse received_at: %w", err)
	}
	email.CreatedAt, err = fromDBTime(createdAt)
	if err != nil {
		return Email{}, fmt.Errorf("parse created_at: %w", err)
	}

	email.Provider = provider.String

	return email, nil
}

// GetEmailByID retrieves an email by its primary key.
func (r *Repository) GetEmailByID(ctx context.Context, id int64) (Email, error) {
	var email Email
	var (
		receivedAt string
		createdAt  string
		provider   sql.NullString
	)
	err := r.db.QueryRowContext(ctx, `
		SELECT
			id,
			provider,
			message_id,
			from_address,
			to_addresses,
			cc_addresses,
			bcc_addresses,
			subject,
			received_at,
			body_file_path,
			created_at
		FROM emails
		WHERE id = ?
	`, id).Scan(
		&email.ID,
		&provider,
		&email.MessageID,
		&email.FromAddress,
		&email.ToAddresses,
		&email.CCAddresses,
		&email.BCCAddresses,
		&email.Subject,
		&receivedAt,
		&email.BodyFilePath,
		&createdAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return Email{}, ErrNotFound
	}
	if err != nil {
		return Email{}, fmt.Errorf("query email by id: %w", err)
	}

	email.ReceivedAt, err = fromDBTime(receivedAt)
	if err != nil {
		return Email{}, fmt.Errorf("parse received_at: %w", err)
	}
	email.CreatedAt, err = fromDBTime(createdAt)
	if err != nil {
		return Email{}, fmt.Errorf("parse created_at: %w", err)
	}

	email.Provider = provider.String

	return email, nil
}

// UpdateEmail updates metadata for an existing email identified by Message-ID.
func (r *Repository) UpdateEmail(ctx context.Context, email Email) error {
	if err := validateEmail(email); err != nil {
		return err
	}

	res, err := r.db.ExecContext(ctx, `
        UPDATE emails SET
            provider = ?,
            from_address = ?,
            to_addresses = ?,
            cc_addresses = ?,
            bcc_addresses = ?,
            subject = ?,
            received_at = ?,
            body_file_path = ?
        WHERE message_id = ?
    `,
		email.Provider,
		email.FromAddress,
		email.ToAddresses,
		email.CCAddresses,
		email.BCCAddresses,
		email.Subject,
		toDBTime(email.ReceivedAt),
		email.BodyFilePath,
		email.MessageID,
	)
	if err != nil {
		return fmt.Errorf("update email: %w", err)
	}

	affected, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("check affected rows: %w", err)
	}
	if affected == 0 {
		return ErrNotFound
	}

	return nil
}

// DeleteEmailByMessageID removes a record that matches the provided Message-ID.
func (r *Repository) DeleteEmailByMessageID(ctx context.Context, messageID string) error {
	res, err := r.db.ExecContext(ctx, `DELETE FROM emails WHERE message_id = ?`, messageID)
	if err != nil {
		return fmt.Errorf("delete email: %w", err)
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("check affected rows: %w", err)
	}
	if affected == 0 {
		return ErrNotFound
	}
	return nil
}

// ListEmailsSince returns emails received at or after the provided timestamp.
// Results are ordered by received_at descending.
func (r *Repository) ListEmailsSince(ctx context.Context, since time.Time, subjectFilter string, limit int) ([]Email, error) {
	if limit <= 0 {
		return nil, fmt.Errorf("limit must be positive")
	}

	query := `
		SELECT
			id,
			provider,
			message_id,
			from_address,
			to_addresses,
			cc_addresses,
			bcc_addresses,
			subject,
			received_at,
			body_file_path,
			created_at
		FROM emails
		WHERE received_at >= ?`
	args := []any{toDBTime(since)}

	if strings.TrimSpace(subjectFilter) != "" {
		query += " AND LOWER(subject) LIKE ? ESCAPE '\\'"
		args = append(args, "%"+escapeLike(strings.ToLower(subjectFilter))+"%")
	}

	query += " ORDER BY received_at DESC LIMIT ?"
	args = append(args, limit)

	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("query emails: %w", err)
	}
	defer rows.Close()

	var emails []Email
	for rows.Next() {
		var (
			email      Email
			receivedAt string
			createdAt  string
			provider   sql.NullString
		)
		if err := rows.Scan(
			&email.ID,
			&provider,
			&email.MessageID,
			&email.FromAddress,
			&email.ToAddresses,
			&email.CCAddresses,
			&email.BCCAddresses,
			&email.Subject,
			&receivedAt,
			&email.BodyFilePath,
			&createdAt,
		); err != nil {
			return nil, fmt.Errorf("scan email: %w", err)
		}
		received, err := fromDBTime(receivedAt)
		if err != nil {
			return nil, fmt.Errorf("parse received_at: %w", err)
		}
		created, err := fromDBTime(createdAt)
		if err != nil {
			return nil, fmt.Errorf("parse created_at: %w", err)
		}
		email.ReceivedAt = received
		email.CreatedAt = created
		email.Provider = provider.String
		emails = append(emails, email)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate emails: %w", err)
	}

	return emails, nil
}

func enablePragmas(ctx context.Context, db *sql.DB) error {
	if _, err := db.ExecContext(ctx, `PRAGMA foreign_keys = ON;`); err != nil {
		return fmt.Errorf("enable foreign keys: %w", err)
	}
	if _, err := db.ExecContext(ctx, `PRAGMA busy_timeout = 5000;`); err != nil {
		return fmt.Errorf("set busy_timeout: %w", err)
	}
	return nil
}

func validateEmail(email Email) error {
	if email.MessageID == "" {
		return errors.New("message_id must not be empty")
	}
	if email.FromAddress == "" {
		return errors.New("from_address must not be empty")
	}
	if email.BodyFilePath == "" {
		return errors.New("body_file_path must not be empty")
	}
	if email.ReceivedAt.IsZero() {
		return errors.New("received_at must not be zero")
	}
	return nil
}

func toDBTime(t time.Time) string {
	return t.UTC().Format(time.RFC3339Nano)
}

func fromDBTime(value string) (time.Time, error) {
	parsed, err := time.Parse(time.RFC3339Nano, value)
	if err != nil {
		return time.Time{}, err
	}
	return parsed, nil
}

func escapeLike(value string) string {
	value = strings.ReplaceAll(value, "\\", "\\\\")
	value = strings.ReplaceAll(value, "%", "\\%")
	value = strings.ReplaceAll(value, "_", "\\_")
	return value
}
