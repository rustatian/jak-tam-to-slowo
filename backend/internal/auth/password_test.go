package auth

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestValidatePassword(t *testing.T) {
	tests := []struct {
		name     string
		password string
		want     bool
	}{
		{name: "minimum 8 runes", password: "zażółć12", want: true},
		{name: "maximum 128 runes", password: strings.Repeat("ą", 128), want: true},
		{name: "spaces allowed inside passphrase", password: "dobry dom 123", want: true},
		{name: "7 runes rejected", password: "zażółć1", want: false},
		{name: "129 runes rejected", password: strings.Repeat("ą", 129), want: false},
		{name: "newline rejected", password: "password\n123", want: false},
		{name: "tab rejected", password: "password\t123", want: false},
		{name: "null byte rejected", password: "password\x00123", want: false},
		{name: "invalid UTF-8 rejected", password: "password\xff123", want: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := ValidatePassword(tt.password); got != tt.want {
				t.Errorf("ValidatePassword() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestHashAndVerifyPassword(t *testing.T) {
	const password = "correct-horse-battery-staple"
	hash1, err := HashPassword(password)
	if err != nil {
		t.Fatalf("HashPassword: %v", err)
	}
	hash2, err := HashPassword(password)
	if err != nil {
		t.Fatalf("HashPassword second call: %v", err)
	}
	if !strings.HasPrefix(hash1, "$argon2id$v=19$m=65536,t=3,p=1$") {
		t.Errorf("hash prefix = %q, want argon2id v=19 m=65536,t=3,p=1", hash1)
	}
	if hash1 == hash2 {
		t.Error("two hashes of the same password matched; random salt missing")
	}

	ok, err := VerifyPassword(password, hash1)
	if err != nil || !ok {
		t.Errorf("VerifyPassword(correct) = (%v, %v), want (true, nil)", ok, err)
	}
	wrong, err := VerifyPassword("wrong-password", hash1)
	if err != nil || wrong {
		t.Errorf("VerifyPassword(wrong) = (%v, %v), want (false, nil)", wrong, err)
	}
}

func TestVerifyPasswordErrors(t *testing.T) {
	tests := []struct {
		name string
		hash string
	}{
		{name: "empty", hash: ""},
		{name: "wrong algorithm", hash: "$bcrypt$v=19$m=65536,t=3,p=1$AAAAAAAAAAAAAAAAAAAAAA$AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"},
		{name: "unsupported version", hash: "$argon2id$v=18$m=65536,t=3,p=1$AAAAAAAAAAAAAAAAAAAAAA$AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"},
		{name: "missing parameter", hash: "$argon2id$v=19$m=65536,t=3$AAAAAAAAAAAAAAAAAAAAAA$AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"},
		{name: "memory out of range", hash: "$argon2id$v=19$m=99999999,t=3,p=1$AAAAAAAAAAAAAAAAAAAAAA$AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"},
		{name: "bad salt base64", hash: "$argon2id$v=19$m=65536,t=3,p=1$%%%$AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"},
		{name: "short digest", hash: "$argon2id$v=19$m=65536,t=3,p=1$AAAAAAAAAAAAAAAAAAAAAA$AAAA"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ok, err := VerifyPassword("some-password", tt.hash)
			if err == nil || ok {
				t.Errorf("VerifyPassword() = (%v, %v), want (false, error)", ok, err)
			}
		})
	}
}

func TestDummyVerify(t *testing.T) {
	ok, err := VerifyPassword("unlikely-password", dummyPHCHash)
	if err != nil {
		t.Fatalf("dummyPHCHash invalid: %v", err)
	}
	if ok {
		t.Fatal("dummyPHCHash unexpectedly matched")
	}
	if err := DummyVerifyContext(t.Context(), "another-password"); err != nil {
		t.Errorf("DummyVerifyContext err = %v, want nil", err)
	}
}

func TestArgonSemaphoreTimeout(t *testing.T) {
	for range cap(argonSem) {
		argonSem <- struct{}{}
	}
	t.Cleanup(func() {
		for range cap(argonSem) {
			<-argonSem
		}
	})

	tests := []struct {
		name string
		call func(context.Context) error
	}{
		{
			name: "HashPasswordContext",
			call: func(ctx context.Context) error {
				_, err := HashPasswordContext(ctx, "valid-password-1")
				return err
			},
		},
		{
			name: "VerifyPasswordContext",
			call: func(ctx context.Context) error {
				_, err := VerifyPasswordContext(ctx, "valid-password-1", dummyPHCHash)
				return err
			},
		},
		{
			name: "DummyVerifyContext",
			call: func(ctx context.Context) error {
				return DummyVerifyContext(ctx, "valid-password-1")
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Millisecond)
			defer cancel()
			if err := tt.call(ctx); !errors.Is(err, context.DeadlineExceeded) {
				t.Errorf("%s err = %v, want DeadlineExceeded", tt.name, err)
			}
		})
	}
}

func TestAcquireArgonCanceledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := acquireArgon(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("acquireArgon(canceled) err = %v, want context.Canceled", err)
	}
}
