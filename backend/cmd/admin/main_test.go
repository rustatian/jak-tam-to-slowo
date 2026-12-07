package main

import (
	"net/url"
	"testing"

	"github.com/rustatian/jak-tam-to-slowo/backend/internal/auth"
	"github.com/rustatian/jak-tam-to-slowo/backend/internal/db"
	"github.com/rustatian/jak-tam-to-slowo/backend/internal/dbtest"
	"github.com/rustatian/jak-tam-to-slowo/backend/migrations"
)

func TestAdminCreateUserAndSetPassword(t *testing.T) {
	ctx := t.Context()
	pool := dbtest.New(t)
	if _, err := db.Migrate(ctx, pool, migrations.FS); err != nil {
		t.Fatal(err)
	}
	dsn := pool.Config().ConnString()
	if sp := pool.Config().ConnConfig.RuntimeParams["search_path"]; sp != "" {
		u, err := url.Parse(dsn)
		if err != nil {
			t.Fatal(err)
		}
		q := u.Query()
		q.Set("search_path", sp)
		u.RawQuery = q.Encode()
		dsn = u.String()
	}

	const initialPass = "InitialPass9!"
	t.Setenv("ADMIN_PASSWORD", initialPass)

	// Omitting -display-name must store "" cleanly (display_name is NOT NULL DEFAULT '').
	if err := run([]string{"create-user", "-database-url", dsn, "-email", "  Ola@Example.COM  "}); err != nil {
		t.Fatalf("create-user without display-name: %v", err)
	}

	var userID, displayName, hash string
	if err := pool.QueryRow(ctx, "SELECT id, display_name, password_hash FROM users WHERE email = 'ola@example.com'").Scan(&userID, &displayName, &hash); err != nil {
		t.Fatalf("query user: %v", err)
	}
	if displayName != "" {
		t.Errorf("display_name = %q, want empty string", displayName)
	}
	if ok, err := auth.VerifyPassword(initialPass, hash); err != nil || !ok {
		t.Fatalf("VerifyPassword(initial) = (%t, %v), want (true, nil)", ok, err)
	}

	// Insert an active session, change the password, and verify the session is revoked.
	if _, err := pool.Exec(ctx,
		"INSERT INTO sessions (user_id, access_token_hash, refresh_token_hash, access_expires_at, refresh_expires_at) "+
			"VALUES ($1, 'acc1', 'ref1', now() + interval '1 hour', now() + interval '90 days')",
		userID); err != nil {
		t.Fatal(err)
	}

	const nextPass = "UpdatedPass9!"
	t.Setenv("ADMIN_PASSWORD", nextPass)
	if err := run([]string{"set-password", "-database-url", dsn, "-email", "ola@example.com"}); err != nil {
		t.Fatalf("set-password: %v", err)
	}

	var newHash string
	if err := pool.QueryRow(ctx, "SELECT password_hash FROM users WHERE id = $1", userID).Scan(&newHash); err != nil {
		t.Fatal(err)
	}
	if ok, err := auth.VerifyPassword(nextPass, newHash); err != nil || !ok {
		t.Fatalf("VerifyPassword(next) = (%t, %v), want (true, nil)", ok, err)
	}
	var sessionCount int
	if err := pool.QueryRow(ctx, "SELECT COUNT(*) FROM sessions WHERE user_id = $1", userID).Scan(&sessionCount); err != nil {
		t.Fatal(err)
	}
	if sessionCount != 0 {
		t.Errorf("sessions remaining = %d, want 0", sessionCount)
	}

	// Trailing positional arguments are rejected.
	if err := run([]string{"set-password", "-database-url", dsn, "-email", "ola@example.com", "extra"}); err == nil {
		t.Error("expected error on trailing argument, got nil")
	}
}
