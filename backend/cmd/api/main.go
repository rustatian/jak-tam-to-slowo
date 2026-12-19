package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/rustatian/jak-tam-to-slowo/backend/internal/api"
	"github.com/rustatian/jak-tam-to-slowo/backend/internal/apns"
	"github.com/rustatian/jak-tam-to-slowo/backend/internal/db"
	"github.com/rustatian/jak-tam-to-slowo/backend/internal/vertex"
)

const (
	defaultPort      = "8080"
	defaultDatabase  = "slowo"
	defaultAPNSTopic = "me.rustatian.slowo"
	pingMaxAttempts  = 10
	pingTimeout      = 2 * time.Second
	shutdownTimeout  = 10 * time.Second
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stderr, &slog.HandlerOptions{
		ReplaceAttr: cloudLogAttr,
	}))
	slog.SetDefault(logger)

	if err := run(); err != nil {
		logger.Error("server exited with error", "error", err)
		os.Exit(1)
	}
}

func run() error {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	pool, err := openDatabase(ctx)
	if err != nil {
		return fmt.Errorf("open database: %w", err)
	}
	defer func() {
		if closeErr := pool.Close(); closeErr != nil {
			slog.Warn("close database pool", "error", closeErr)
		}
	}()

	if err := pingWithRetry(ctx, pool.Pool); err != nil {
		return fmt.Errorf("database ping: %w", err)
	}

	aiFn, err := configureVertex(ctx)
	if err != nil {
		return fmt.Errorf("configure vertex: %w", err)
	}

	pushFn, err := configureAPNs()
	if err != nil {
		return fmt.Errorf("configure apns: %w", err)
	}

	srv := &api.Server{
		DB:      pool.Pool,
		AI:      aiFn,
		AIModel: os.Getenv("VERTEX_MODEL"),
		Push:    pushFn,
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /live", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	mux.HandleFunc("GET /ready", func(w http.ResponseWriter, r *http.Request) {
		pingCtx, cancel := context.WithTimeout(r.Context(), pingTimeout)
		defer cancel()
		if err := pool.Ping(pingCtx); err != nil {
			slog.Warn("readiness check failed", "error", err)
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusOK)
	})
	mux.Handle("/", srv.Handler())

	port := cmp.Or(os.Getenv("PORT"), defaultPort)
	httpSrv := &http.Server{
		Addr:              ":" + port,
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      300 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		slog.Info("listening", "addr", httpSrv.Addr)
		if err := httpSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
		close(errCh)
	}()

	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
		slog.Info("shutting down gracefully")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
		defer cancel()
		if err := httpSrv.Shutdown(shutdownCtx); err != nil {
			return fmt.Errorf("graceful shutdown: %w", err)
		}
		return <-errCh
	}
}

func openDatabase(ctx context.Context) (*db.Pool, error) {
	if dsn := os.Getenv("DATABASE_URL"); dsn != "" {
		return db.OpenURL(ctx, dsn)
	}

	instance := os.Getenv("CLOUDSQL_INSTANCE")
	user := os.Getenv("CLOUDSQL_USER")
	if instance == "" || user == "" {
		return nil, errors.New("set DATABASE_URL or CLOUDSQL_INSTANCE and CLOUDSQL_USER")
	}

	var publicIP bool
	if raw := os.Getenv("CLOUDSQL_PUBLIC_IP"); raw != "" {
		parsed, err := strconv.ParseBool(raw)
		if err != nil {
			return nil, fmt.Errorf("parse CLOUDSQL_PUBLIC_IP: %w", err)
		}
		publicIP = parsed
	}

	return db.Open(ctx, db.Config{
		Instance: instance,
		User:     user,
		Database: cmp.Or(os.Getenv("CLOUDSQL_DATABASE"), defaultDatabase),
		PublicIP: publicIP,
	})
}

func pingWithRetry(ctx context.Context, pool *pgxpool.Pool) error {
	backoff := 200 * time.Millisecond
	var lastErr error
	for attempt := 1; attempt <= pingMaxAttempts; attempt++ {
		pingCtx, cancel := context.WithTimeout(ctx, pingTimeout)
		lastErr = pool.Ping(pingCtx)
		cancel()
		if lastErr == nil {
			return nil
		}
		if attempt == pingMaxAttempts || ctx.Err() != nil {
			break
		}
		slog.Warn("waiting for database", "attempt", attempt, "error", lastErr)
		timer := time.NewTimer(backoff)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
		backoff = min(backoff*2, 2*time.Second)
	}
	return lastErr
}

func configureVertex(ctx context.Context) (func(context.Context, api.AIRequest) (api.AIResponse, error), error) {
	if os.Getenv("VERTEX_PROJECT") == "" {
		slog.Warn("vertex disabled: VERTEX_PROJECT is unset")
		return nil, nil
	}
	client, location, err := vertex.NewClient(ctx)
	if err != nil {
		return nil, err
	}
	return vertex.Caller(client, location), nil
}

func configureAPNs() (func(context.Context, apns.Notification) error, error) {
	privKey := os.Getenv("APNS_PRIVATE_KEY")
	keyID := os.Getenv("APNS_KEY_ID")
	teamID := os.Getenv("APNS_TEAM_ID")
	topic := cmp.Or(os.Getenv("APNS_TOPIC"), defaultAPNSTopic)

	if privKey == "" && keyID == "" && teamID == "" {
		slog.Warn("apns disabled: APNS_* variables are unset")
		return nil, nil
	}
	if privKey == "" || keyID == "" || teamID == "" {
		return nil, errors.New("incomplete APNS configuration: set APNS_PRIVATE_KEY, APNS_KEY_ID, and APNS_TEAM_ID")
	}

	client, err := apns.New(apns.Config{
		KeyID:         keyID,
		TeamID:        teamID,
		Topic:         topic,
		PrivateKeyPEM: []byte(privKey),
	})
	if err != nil {
		return nil, err
	}
	return client.Send, nil
}

func cloudLogAttr(groups []string, a slog.Attr) slog.Attr {
	if len(groups) > 0 {
		return a
	}
	switch a.Key {
	case slog.MessageKey:
		a.Key = "message"
	case slog.LevelKey:
		a.Key = "severity"
		if level, ok := a.Value.Any().(slog.Level); ok {
			switch {
			case level >= slog.LevelError:
				a.Value = slog.StringValue("ERROR")
			case level >= slog.LevelWarn:
				a.Value = slog.StringValue("WARNING")
			case level >= slog.LevelInfo:
				a.Value = slog.StringValue("INFO")
			default:
				a.Value = slog.StringValue("DEBUG")
			}
		}
	}
	return a
}
