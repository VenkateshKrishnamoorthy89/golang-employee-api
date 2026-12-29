package migrations

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"embed"
	"errors"
	"fmt"

	"github.com/lib/pq"
)

//go:embed sql/*.sql
var scripts embed.FS

var versions = []string{
	"sql/001_employees.sql",
	"sql/002_users.sql",
}

// Apply serializes migration runners and commits schema changes with their
// version records in the same transaction.
func Apply(ctx context.Context, db *sql.DB) (int, error) {
	tx, err := db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return 0, migrationError("begin migration transaction", err)
	}
	defer tx.Rollback()

	// All versions of this command must use the same lock key.
	const lockKey int64 = 354357286990
	if _, err := tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock($1::bigint)", lockKey); err != nil {
		return 0, migrationError("acquire migration lock", err)
	}
	if _, err := tx.ExecContext(ctx, `
		CREATE TABLE IF NOT EXISTS public.employee_api_schema_migrations (
			version integer PRIMARY KEY,
			checksum text NOT NULL,
			applied_at timestamptz NOT NULL DEFAULT statement_timestamp()
		)`); err != nil {
		return 0, migrationError("initialize migration history", err)
	}

	history, err := readHistory(ctx, tx)
	if err != nil {
		return 0, err
	}
	if len(history) > len(versions) {
		return 0, errors.New("database migration history is newer than this command")
	}

	applied := 0
	for index, path := range versions {
		version := index + 1
		script, err := scripts.ReadFile(path)
		if err != nil {
			return 0, fmt.Errorf("embedded migration %03d is unavailable", version)
		}
		checksum := fmt.Sprintf("%x", sha256.Sum256(script))
		if index < len(history) {
			last := history[index]
			if last.version != version || last.checksum != checksum {
				return 0, fmt.Errorf("migration history mismatch at version %03d", version)
			}
			continue
		}
		if _, err := tx.ExecContext(ctx, string(script)); err != nil {
			return 0, migrationError(fmt.Sprintf("apply migration %03d", version), err)
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO public.employee_api_schema_migrations (version, checksum)
			VALUES ($1, $2)`, version, checksum); err != nil {
			return 0, migrationError(fmt.Sprintf("record migration %03d", version), err)
		}
		applied++
	}
	if err := tx.Commit(); err != nil {
		return 0, migrationError("commit migrations", err)
	}
	return applied, nil
}

type record struct {
	version  int
	checksum string
}

func readHistory(ctx context.Context, tx *sql.Tx) ([]record, error) {
	rows, err := tx.QueryContext(ctx, `
		SELECT version, checksum FROM public.employee_api_schema_migrations ORDER BY version`)
	if err != nil {
		return nil, migrationError("read migration history", err)
	}
	defer rows.Close()

	var history []record
	for rows.Next() {
		var row record
		if err := rows.Scan(&row.version, &row.checksum); err != nil {
			return nil, migrationError("decode migration history", err)
		}
		history = append(history, row)
	}
	if err := rows.Err(); err != nil {
		return nil, migrationError("read migration history", err)
	}
	return history, nil
}

func migrationError(operation string, err error) error {
	var postgresErr *pq.Error
	switch {
	case errors.As(err, &postgresErr):
		return fmt.Errorf("%s failed (SQLSTATE %s)", operation, postgresErr.Code)
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return fmt.Errorf("%s: %w", operation, err)
	default:
		return fmt.Errorf("%s failed", operation)
	}
}
