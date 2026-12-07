package db

import (
	"context"
	"fmt"
	"io/fs"
	"regexp"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Migrate applies *.sql files from files in name order inside atomic transactions and records them in schema_migrations.
func Migrate(ctx context.Context, pool *pgxpool.Pool, files fs.FS) ([]string, error) {
	conn, err := pool.Acquire(ctx)
	if err != nil {
		return nil, err
	}
	defer conn.Release()

	if _, err := conn.Exec(ctx, "CREATE TABLE IF NOT EXISTS schema_migrations (version text PRIMARY KEY, applied_at timestamptz NOT NULL DEFAULT now())"); err != nil {
		return nil, err
	}
	rows, err := conn.Query(ctx, "SELECT version FROM schema_migrations")
	if err != nil {
		return nil, err
	}
	done, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, err
	}

	names, err := fs.Glob(files, "*.sql")
	if err != nil {
		return nil, err
	}
	slices.Sort(names)

	var applied []string
	for _, name := range names {
		version := strings.TrimSuffix(name, ".sql")
		if slices.Contains(done, version) {
			continue
		}
		b, err := fs.ReadFile(files, name)
		if err != nil {
			return applied, err
		}
		sql := string(b)
		if err := pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, sql); err != nil {
				return err
			}
			_, err := tx.Exec(ctx, "INSERT INTO schema_migrations (version) VALUES ($1)", version)
			return err
		}); err != nil {
			return applied, fmt.Errorf("%s: %w", name, err)
		}
		applied = append(applied, version)
	}
	return applied, nil
}

// appRolePattern matches PostgreSQL and Cloud SQL IAM principal names such as slowo-api@jak-tam-to-slowo.iam.
var appRolePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._@-]{0,62}$`)

// GrantAppRole grants DML-only privileges in the current schema to role while revoking access to schema_migrations.
func GrantAppRole(ctx context.Context, pool *pgxpool.Pool, role string) error {
	if !appRolePattern.MatchString(role) {
		return fmt.Errorf("invalid PostgreSQL role name %q", role)
	}
	var exists bool
	if err := pool.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = $1)", role).Scan(&exists); err != nil {
		return err
	}
	if !exists {
		return fmt.Errorf("role %q does not exist", role)
	}
	var schema string
	if err := pool.QueryRow(ctx, "SELECT current_schema()").Scan(&schema); err != nil {
		return err
	}
	schemaIdent := pgx.Identifier{schema}.Sanitize()
	roleIdent := pgx.Identifier{role}.Sanitize()
	migrationsIdent := pgx.Identifier{schema, "schema_migrations"}.Sanitize()

	return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		statements := []string{
			"GRANT USAGE ON SCHEMA " + schemaIdent + " TO " + roleIdent,
			"GRANT SELECT, INSERT, UPDATE, DELETE ON ALL TABLES IN SCHEMA " + schemaIdent + " TO " + roleIdent,
			"ALTER DEFAULT PRIVILEGES IN SCHEMA " + schemaIdent + " GRANT SELECT, INSERT, UPDATE, DELETE ON TABLES TO " + roleIdent,
			"REVOKE ALL ON TABLE " + migrationsIdent + " FROM " + roleIdent,
		}
		for _, stmt := range statements {
			if _, err := tx.Exec(ctx, stmt); err != nil {
				return fmt.Errorf("%s: %w", stmt, err)
			}
		}
		return nil
	})
}
