package main

import (
	"cmp"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/mail"
	"os"
	"strings"
	"uuid"

	"github.com/jackc/pgx/v5"

	"github.com/rustatian/jak-tam-to-slowo/backend/internal/auth"
	"github.com/rustatian/jak-tam-to-slowo/backend/internal/db"
)

const usage = `usage:
  admin create-user [db flags] -email <email> [-display-name <name>] [-group-id <uuid>] [-id <uuid>]
  admin set-password [db flags] -email <email>

Password is read from ADMIN_PASSWORD or stdin`

type dbFlags struct {
	databaseURL string
	instance    string
	user        string
	database    string
	publicIP    bool
}

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) < 1 {
		return errors.New(usage)
	}

	switch args[0] {
	case "create-user":
		return runCreateUser(args[1:])
	case "set-password":
		return runSetPassword(args[1:])
	default:
		return errors.New(usage)
	}
}

func registerDBFlags(fs *flag.FlagSet) *dbFlags {
	cfg := &dbFlags{}
	fs.StringVar(&cfg.databaseURL, "database-url", os.Getenv("DATABASE_URL"), "Postgres connection URL")
	fs.StringVar(&cfg.instance, "instance", os.Getenv("CLOUDSQL_INSTANCE"), "Cloud SQL instance connection name")
	fs.StringVar(&cfg.user, "user", os.Getenv("CLOUDSQL_USER"), "Cloud SQL IAM database user")
	fs.StringVar(&cfg.database, "database", cmp.Or(os.Getenv("CLOUDSQL_DATABASE"), "slowo"), "Postgres database name")
	fs.BoolVar(&cfg.publicIP, "public-ip", false, "Connect to Cloud SQL public IP")
	return cfg
}

func (f *dbFlags) open(ctx context.Context) (*db.Pool, error) {
	if f.databaseURL != "" {
		return db.OpenURL(ctx, f.databaseURL)
	}
	if f.instance == "" || f.user == "" {
		return nil, errors.New("set -database-url or both -instance and -user")
	}
	return db.Open(ctx, db.Config{
		Instance: f.instance,
		User:     f.user,
		Database: f.database,
		PublicIP: f.publicIP,
	})
}

func runCreateUser(args []string) error {
	fs := flag.NewFlagSet("create-user", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	dbf := registerDBFlags(fs)
	email := fs.String("email", "", "User email address")
	displayName := fs.String("display-name", "", "Optional display name")
	groupID := fs.String("group-id", "", "Optional group UUID")
	userID := fs.String("id", "", "Optional user UUID")
	if err := fs.Parse(args); err != nil {
		return fmt.Errorf("create-user: %w\n%s", err, usage)
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("create-user: unexpected arguments %v\n%s", fs.Args(), usage)
	}

	normalizedEmail, err := normalizeEmail(*email)
	if err != nil {
		return fmt.Errorf("create-user: %w", err)
	}

	uid, err := resolveUserID(*userID)
	if err != nil {
		return fmt.Errorf("create-user -id: %w", err)
	}

	var gid any
	if *groupID != "" {
		parsed, err := uuid.Parse(strings.TrimSpace(*groupID))
		if err != nil {
			return fmt.Errorf("create-user -group-id: %w", err)
		}
		gid = parsed.String()
	}

	dn := strings.TrimSpace(*displayName)

	password, err := readPassword()
	if err != nil {
		return fmt.Errorf("create-user: %w", err)
	}
	hash, err := auth.HashPassword(password)
	if err != nil {
		return fmt.Errorf("create-user: %w", err)
	}

	ctx := context.Background()
	pool, err := dbf.open(ctx)
	if err != nil {
		return fmt.Errorf("open database: %w", err)
	}
	defer func() { _ = pool.Close() }()

	_, err = pool.Exec(ctx,
		`INSERT INTO users (id, email, password_hash, display_name, group_id)
		 VALUES ($1, $2, $3, $4, $5)`,
		uid, normalizedEmail, hash, dn, gid,
	)
	if err != nil {
		return fmt.Errorf("insert user: %w", err)
	}

	_, _ = fmt.Fprintf(os.Stdout, "created user %s (%s)\n", uid, normalizedEmail)
	return nil
}

func runSetPassword(args []string) error {
	fs := flag.NewFlagSet("set-password", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	dbf := registerDBFlags(fs)
	email := fs.String("email", "", "User email address")
	if err := fs.Parse(args); err != nil {
		return fmt.Errorf("set-password: %w\n%s", err, usage)
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("set-password: unexpected arguments %v\n%s", fs.Args(), usage)
	}

	normalizedEmail, err := normalizeEmail(*email)
	if err != nil {
		return fmt.Errorf("set-password: %w", err)
	}

	password, err := readPassword()
	if err != nil {
		return fmt.Errorf("set-password: %w", err)
	}
	hash, err := auth.HashPassword(password)
	if err != nil {
		return fmt.Errorf("set-password: %w", err)
	}

	ctx := context.Background()
	pool, err := dbf.open(ctx)
	if err != nil {
		return fmt.Errorf("open database: %w", err)
	}
	defer func() { _ = pool.Close() }()

	tx, err := pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var userID string
	err = tx.QueryRow(ctx,
		`UPDATE users SET password_hash = $1 WHERE email = $2 RETURNING id`,
		hash, normalizedEmail,
	).Scan(&userID)
	if errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("user not found: %s", normalizedEmail)
	}
	if err != nil {
		return fmt.Errorf("update password: %w", err)
	}

	tag, err := tx.Exec(ctx, `DELETE FROM sessions WHERE user_id = $1`, userID)
	if err != nil {
		return fmt.Errorf("revoke sessions: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit tx: %w", err)
	}

	_, _ = fmt.Fprintf(os.Stdout, "updated password and revoked %d session(s) for %s\n", tag.RowsAffected(), normalizedEmail)
	return nil
}

func normalizeEmail(raw string) (string, error) {
	trimmed := strings.ToLower(strings.TrimSpace(raw))
	if trimmed == "" {
		return "", errors.New("missing -email")
	}
	addr, err := mail.ParseAddress(trimmed)
	if err != nil || addr.Address != trimmed || addr.Name != "" {
		return "", fmt.Errorf("invalid email address %q", raw)
	}
	return trimmed, nil
}

func resolveUserID(raw string) (string, error) {
	if strings.TrimSpace(raw) == "" {
		return uuid.New().String(), nil
	}
	parsed, err := uuid.Parse(strings.TrimSpace(raw))
	if err != nil {
		return "", err
	}
	return parsed.String(), nil
}

func readPassword() (string, error) {
	pw := os.Getenv("ADMIN_PASSWORD")
	if pw == "" {
		raw, err := io.ReadAll(io.LimitReader(os.Stdin, 4096))
		if err != nil {
			return "", fmt.Errorf("read password from stdin: %w", err)
		}
		pw = strings.TrimRight(string(raw), "\r\n")
	}
	if !auth.ValidatePassword(pw) {
		return "", errors.New("password does not meet length or character requirements")
	}
	return pw, nil
}
