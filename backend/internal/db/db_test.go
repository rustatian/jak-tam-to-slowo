package db

import (
	"context"
	"net"
	"testing"
	"time"
)

func TestOpenValidation(t *testing.T) {
	tests := []struct {
		name string
		cfg  Config
	}{
		{name: "missing instance", cfg: Config{User: "slowo-api@jak-tam-to-slowo.iam", Database: "slowo"}},
		{name: "missing user", cfg: Config{Instance: "jak-tam-to-slowo:europe-west4:slowo-pg18", Database: "slowo"}},
		{name: "missing database", cfg: Config{Instance: "jak-tam-to-slowo:europe-west4:slowo-pg18", User: "slowo-api@jak-tam-to-slowo.iam"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := Open(t.Context(), tt.cfg); err == nil {
				t.Error("Open() = nil, want error")
			}
			if _, err := poolConfig(tt.cfg, nil); err == nil {
				t.Error("poolConfig() = nil, want error")
			}
		})
	}
}

func TestPoolConfig(t *testing.T) {
	dialCalled := false
	dial := func(context.Context, string, string) (net.Conn, error) {
		dialCalled = true
		return nil, nil
	}
	cfg, err := poolConfig(Config{
		Instance: "jak-tam-to-slowo:europe-west4:slowo-pg18",
		User:     "slowo-api@jak-tam-to-slowo.iam",
		Database: "slowo",
	}, dial)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.MaxConnLifetime != 55*time.Minute {
		t.Errorf("MaxConnLifetime = %v, want 55m", cfg.MaxConnLifetime)
	}
	if cfg.MaxConns != 3 {
		t.Errorf("MaxConns = %d, want 3", cfg.MaxConns)
	}
	if cfg.ConnConfig.ConnectTimeout != 5*time.Second {
		t.Errorf("ConnectTimeout = %v, want 5s", cfg.ConnConfig.ConnectTimeout)
	}
	if cfg.ConnConfig.User != "slowo-api@jak-tam-to-slowo.iam" || cfg.ConnConfig.Host != "localhost" || cfg.ConnConfig.Database != "slowo" {
		t.Errorf("conn config = %s@%s/%s", cfg.ConnConfig.User, cfg.ConnConfig.Host, cfg.ConnConfig.Database)
	}
	if cfg.ConnConfig.RuntimeParams["TimeZone"] != "UTC" {
		t.Errorf("TimeZone = %q, want UTC", cfg.ConnConfig.RuntimeParams["TimeZone"])
	}
	if cfg.ConnConfig.TLSConfig != nil {
		t.Error("driver TLS must be nil because Cloud SQL connector provides TLS 1.3")
	}
	if cfg.ConnConfig.DialFunc == nil {
		t.Fatal("DialFunc is nil")
	}
	_, _ = cfg.ConnConfig.DialFunc(t.Context(), "", "")
	if !dialCalled {
		t.Error("DialFunc did not invoke the provided dialer")
	}
}

func TestURLConfigTimeZone(t *testing.T) {
	tests := []struct {
		name  string
		url   string
		key   string
		want  string
		noUTC bool
	}{
		{name: "defaults to UTC", url: "postgres://postgres:test@localhost:5432/slowo", key: "TimeZone", want: "UTC"},
		{name: "preserves TimeZone parameter", url: "postgres://postgres:test@localhost:5432/slowo?TimeZone=Europe/Warsaw", key: "TimeZone", want: "Europe/Warsaw"},
		{name: "preserves lowercase timezone parameter", url: "postgres://postgres:test@localhost:5432/slowo?timezone=Europe/Warsaw", key: "timezone", want: "Europe/Warsaw", noUTC: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg, err := urlConfig(tt.url)
			if err != nil {
				t.Fatal(err)
			}
			if got := cfg.ConnConfig.RuntimeParams[tt.key]; got != tt.want {
				t.Errorf("RuntimeParams[%q] = %q, want %q", tt.key, got, tt.want)
			}
			if tt.noUTC {
				if _, ok := cfg.ConnConfig.RuntimeParams["TimeZone"]; ok {
					t.Errorf("RuntimeParams[TimeZone] unexpectedly set when lowercase timezone was given")
				}
			}
		})
	}
}

func TestCloseNilPool(t *testing.T) {
	var p *Pool
	if err := p.Close(); err != nil {
		t.Errorf("(*Pool)(nil).Close() = %v, want nil", err)
	}
}
