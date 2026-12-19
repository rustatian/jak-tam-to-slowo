// Package db connects to Cloud SQL PostgreSQL with IAM authentication or a PostgreSQL URL.
package db

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"time"

	"cloud.google.com/go/cloudsqlconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Config selects a Cloud SQL instance connection name, IAM database user, and database name.
// PublicIP selects a public Cloud SQL endpoint for operator CLI tools instead of Private IP.
type Config struct {
	Instance string
	User     string
	Database string
	PublicIP bool
}

// Pool wraps pgxpool.Pool together with an optional Cloud SQL connector dialer.
type Pool struct {
	*pgxpool.Pool
	closer io.Closer
}

// Close closes the connection pool and underlying Cloud SQL dialer, if any.
func (p *Pool) Close() error {
	if p == nil {
		return nil
	}
	if p.Pool != nil {
		p.Pool.Close()
	}
	if p.closer != nil {
		return p.closer.Close()
	}
	return nil
}

// Open returns a pool authenticated via Cloud SQL IAM.
func Open(ctx context.Context, cfg Config) (*Pool, error) {
	if cfg.Instance == "" || cfg.User == "" || cfg.Database == "" {
		return nil, errors.New("cloud sql instance, user, and database must all be set")
	}
	ipOpt := cloudsqlconn.WithPrivateIP()
	if cfg.PublicIP {
		ipOpt = cloudsqlconn.WithPublicIP()
	}
	dialer, err := cloudsqlconn.NewDialer(
		ctx,
		cloudsqlconn.WithIAMAuthN(),
		cloudsqlconn.WithLazyRefresh(),
		cloudsqlconn.WithDefaultDialOptions(ipOpt),
	)
	if err != nil {
		return nil, fmt.Errorf("cloud sql dialer: %w", err)
	}
	pc, err := poolConfig(cfg, func(ctx context.Context, _, _ string) (net.Conn, error) {
		return dialer.Dial(ctx, cfg.Instance)
	})
	if err != nil {
		_ = dialer.Close()
		return nil, err
	}
	pool, err := pgxpool.NewWithConfig(ctx, pc)
	if err != nil {
		_ = dialer.Close()
		return nil, err
	}
	return &Pool{Pool: pool, closer: dialer}, nil
}

// OpenURL returns a pool for a PostgreSQL connection string with UTC as the default session time zone.
func OpenURL(ctx context.Context, url string) (*Pool, error) {
	pc, err := urlConfig(url)
	if err != nil {
		return nil, err
	}
	pool, err := pgxpool.NewWithConfig(ctx, pc)
	if err != nil {
		return nil, err
	}
	return &Pool{Pool: pool}, nil
}

func urlConfig(url string) (*pgxpool.Config, error) {
	pc, err := pgxpool.ParseConfig(url)
	if err != nil {
		return nil, err
	}
	pc.ConnConfig.RuntimeParams = ensureUTCTimeZone(pc.ConnConfig.RuntimeParams)
	pc.MaxConns = 3
	pc.ConnConfig.ConnectTimeout = 5 * time.Second
	return pc, nil
}

func ensureUTCTimeZone(params map[string]string) map[string]string {
	if params == nil {
		params = map[string]string{}
	}
	for k := range params {
		if strings.EqualFold(k, "timezone") {
			return params
		}
	}
	params["TimeZone"] = "UTC"
	return params
}

func poolConfig(cfg Config, dial func(ctx context.Context, network, addr string) (net.Conn, error)) (*pgxpool.Config, error) {
	if cfg.Instance == "" || cfg.User == "" || cfg.Database == "" {
		return nil, errors.New("cloud sql instance, user, and database must all be set")
	}
	// The Cloud SQL connector wraps TCP in TLS 1.3 and handles server verification, so driver TLS is disabled.
	pc, err := pgxpool.ParseConfig("sslmode=disable")
	if err != nil {
		return nil, err
	}
	pc.ConnConfig.User = cfg.User
	pc.ConnConfig.Database = cfg.Database
	pc.ConnConfig.Host = "localhost"
	if pc.ConnConfig.RuntimeParams == nil {
		pc.ConnConfig.RuntimeParams = map[string]string{}
	}
	pc.ConnConfig.RuntimeParams["TimeZone"] = "UTC"
	pc.ConnConfig.DialFunc = dial
	// Refresh IAM database auth tokens before Cloud SQL's 60-minute session lifetime expires.
	// https://cloud.google.com/sql/docs/postgres/iam-authentication
	pc.MaxConnLifetime = 55 * time.Minute
	pc.MaxConns = 3
	pc.ConnConfig.ConnectTimeout = 5 * time.Second
	return pc, nil
}
