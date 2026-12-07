package db

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/rustatian/jak-tam-to-slowo/backend/internal/dbtest"
)

func sqlFiles(files map[string]string) fstest.MapFS {
	fsys := fstest.MapFS{}
	for name, sql := range files {
		fsys[name] = &fstest.MapFile{Data: []byte(sql)}
	}
	return fsys
}

func TestMigrate(t *testing.T) {
	multi := map[string]string{
		"0001_init.sql": "CREATE TABLE a (id int PRIMARY KEY); CREATE TABLE b (id int REFERENCES a (id));",
		"0002_seed.sql": "INSERT INTO a VALUES (1); INSERT INTO b VALUES (1);",
	}
	tests := []struct {
		name         string
		files        map[string]string
		runs         int
		wantApplied  []string
		wantErr      string
		wantVersions []string
	}{
		{name: "applies multi-statement files in name order", files: multi, runs: 1, wantApplied: []string{"0001_init", "0002_seed"}, wantVersions: []string{"0001_init", "0002_seed"}},
		{name: "second run applies nothing", files: multi, runs: 2, wantApplied: nil, wantVersions: []string{"0001_init", "0002_seed"}},
		{
			name: "rolls back partial statements in a failing migration file",
			files: map[string]string{
				"0001_a.sql":   "CREATE TABLE a (id int PRIMARY KEY);",
				"0002_bad.sql": "CREATE TABLE partial_table (id int); CREATE TABLE;",
			},
			runs:         1,
			wantApplied:  []string{"0001_a"},
			wantErr:      "0002_bad.sql",
			wantVersions: []string{"0001_a"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := t.Context()
			pool := dbtest.New(t)
			var applied []string
			var err error
			for range tt.runs {
				applied, err = Migrate(ctx, pool, sqlFiles(tt.files))
			}
			if tt.wantErr == "" && err != nil {
				t.Fatalf("Migrate: %v", err)
			}
			if tt.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tt.wantErr)) {
				t.Fatalf("Migrate error = %v, want it to contain %q", err, tt.wantErr)
			}
			if !slices.Equal(applied, tt.wantApplied) {
				t.Errorf("applied = %v, want %v", applied, tt.wantApplied)
			}
			rows, err := pool.Query(ctx, "SELECT version FROM schema_migrations ORDER BY version")
			if err != nil {
				t.Fatal(err)
			}
			versions, err := pgx.CollectRows(rows, pgx.RowTo[string])
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(versions, tt.wantVersions) {
				t.Errorf("schema_migrations = %v, want %v", versions, tt.wantVersions)
			}
			if tt.wantErr != "" {
				var partialExists bool
				if err := pool.QueryRow(ctx, "SELECT to_regclass('partial_table') IS NOT NULL").Scan(&partialExists); err != nil {
					t.Fatal(err)
				}
				if partialExists {
					t.Error("partial_table survived failed migration transaction")
				}
			}
		})
	}
}

func TestGrantAppRoleValidation(t *testing.T) {
	ctx := t.Context()
	pool := dbtest.New(t)

	tests := []struct {
		name string
		role string
	}{
		{name: "rejects empty role", role: ""},
		{name: "rejects quote in role name", role: "app'role"},
		{name: "rejects uppercase role name", role: "AppRole"},
		{name: "rejects space in role name", role: "app role"},
		{name: "rejects nonexistent role", role: "nonexistent_role_12345"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := GrantAppRole(ctx, pool, tt.role); err == nil {
				t.Errorf("GrantAppRole(%q) = nil, want error", tt.role)
			}
		})
	}
}

func TestGrantAppRolePrivileges(t *testing.T) {
	ctx := t.Context()
	pool := dbtest.New(t)
	if _, err := Migrate(ctx, pool, sqlFiles(map[string]string{
		"0001_items.sql": "CREATE TABLE items (id int PRIMARY KEY);",
	})); err != nil {
		t.Fatal(err)
	}

	role := fmt.Sprintf("slowo-test-%x@jak-tam-to-slowo.iam", rand.Uint64())
	roleIdent := pgx.Identifier{role}.Sanitize()
	if _, err := pool.Exec(ctx, "CREATE ROLE "+roleIdent); err != nil {
		t.Fatal(err)
	}
	var schema string
	if err := pool.QueryRow(ctx, "SELECT current_schema()").Scan(&schema); err != nil {
		t.Fatal(err)
	}
	schemaIdent := pgx.Identifier{schema}.Sanitize()
	t.Cleanup(func() {
		_, _ = pool.Exec(ctx, "REVOKE ALL PRIVILEGES ON ALL TABLES IN SCHEMA "+schemaIdent+" FROM "+roleIdent)
		_, _ = pool.Exec(ctx, "ALTER DEFAULT PRIVILEGES IN SCHEMA "+schemaIdent+" REVOKE SELECT, INSERT, UPDATE, DELETE ON TABLES FROM "+roleIdent)
		_, _ = pool.Exec(ctx, "REVOKE ALL ON SCHEMA "+schemaIdent+" FROM "+roleIdent)
		_, _ = pool.Exec(ctx, "DROP ROLE IF EXISTS "+roleIdent)
	})

	if err := GrantAppRole(ctx, pool, role); err != nil {
		t.Fatalf("GrantAppRole: %v", err)
	}

	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if _, err := tx.Exec(ctx, "SET LOCAL ROLE "+roleIdent); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, "INSERT INTO items VALUES (1); SELECT count(*) FROM items;"); err != nil {
		t.Fatalf("app role DML failed: %v", err)
	}
	_, err = tx.Exec(ctx, "SELECT count(*) FROM schema_migrations")
	if pgErr, ok := errors.AsType[*pgconn.PgError](err); !ok || pgErr.Code != "42501" {
		t.Errorf("SELECT schema_migrations err = %v, want SQLSTATE 42501", err)
	}
}
