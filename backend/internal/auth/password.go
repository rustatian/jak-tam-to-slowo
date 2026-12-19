// Package auth hashes and verifies passwords using Argon2id.
package auth

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/crypto/argon2"
)

const (
	argonMemory  uint32 = 65536 // 64 MiB
	argonTime    uint32 = 3
	argonThreads uint8  = 1
	argonKeyLen  uint32 = 32
	saltLen             = 16

	minPasswordRunes = 8
	// MaxPasswordRunes is the maximum password length in Unicode runes.
	MaxPasswordRunes = 128

	maxVerifyMemory  uint64 = 1 << 20 // 1 GiB
	maxVerifyTime    uint64 = 100
	maxVerifyThreads uint64 = 64

	// dummyPHCHash is a fixed all-zero salt and digest used to equalize Argon2id timing on unknown emails.
	dummyPHCHash = "$argon2id$v=19$m=65536,t=3,p=1$AAAAAAAAAAAAAAAAAAAAAA$AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"
)

// argonSem caps concurrent Argon2id calls to limit peak memory use on small Cloud Run instances (64 MiB each).
var argonSem = make(chan struct{}, 2)

type argonSlot struct{}

func (argonSlot) release() {
	<-argonSem
}

func acquireArgon(ctx context.Context) (argonSlot, error) {
	if err := ctx.Err(); err != nil {
		return argonSlot{}, err
	}
	select {
	case argonSem <- struct{}{}:
		return argonSlot{}, nil
	case <-ctx.Done():
		return argonSlot{}, ctx.Err()
	}
}

// ValidatePassword reports whether password is valid UTF-8, 8 to 128 runes, and free of control characters.
func ValidatePassword(password string) bool {
	if !utf8.ValidString(password) {
		return false
	}
	n := utf8.RuneCountInString(password)
	if n < minPasswordRunes || n > MaxPasswordRunes {
		return false
	}
	return !strings.ContainsFunc(password, unicode.IsControl)
}

// HashPassword hashes password with Argon2id (m=65536, t=3, p=1) and returns a PHC-formatted string.
func HashPassword(password string) (string, error) {
	return HashPasswordContext(context.Background(), password)
}

// HashPasswordContext hashes password while respecting ctx cancellation while waiting for an Argon2id slot.
func HashPasswordContext(ctx context.Context, password string) (string, error) {
	if !ValidatePassword(password) {
		return "", errors.New("password must be 8 to 128 non-control characters")
	}
	salt := make([]byte, saltLen)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("read salt: %w", err)
	}
	slot, err := acquireArgon(ctx)
	if err != nil {
		return "", err
	}
	defer slot.release()
	key := argon2.IDKey([]byte(password), salt, argonTime, argonMemory, argonThreads, argonKeyLen)
	return fmt.Sprintf(
		"$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
		argon2.Version,
		argonMemory,
		argonTime,
		argonThreads,
		base64.RawStdEncoding.EncodeToString(salt),
		base64.RawStdEncoding.EncodeToString(key),
	), nil
}

// VerifyPassword compares password against a PHC-formatted Argon2id hash in constant time.
func VerifyPassword(password, encoded string) (bool, error) {
	return VerifyPasswordContext(context.Background(), password, encoded)
}

// VerifyPasswordContext compares password against encoded while respecting ctx cancellation while waiting for an Argon2id slot.
func VerifyPasswordContext(ctx context.Context, password, encoded string) (bool, error) {
	p, err := parsePHC(encoded)
	if err != nil {
		return false, err
	}
	slot, err := acquireArgon(ctx)
	if err != nil {
		return false, err
	}
	defer slot.release()
	got := argon2.IDKey([]byte(password), p.salt, p.time, p.memory, p.threads, uint32(len(p.key)))
	return subtle.ConstantTimeCompare(got, p.key) == 1, nil
}

// DummyVerifyContext runs an Argon2id computation matching the production cost to limit user enumeration by timing,
// while respecting ctx cancellation while waiting for an Argon2id slot.
func DummyVerifyContext(ctx context.Context, password string) error {
	_, err := VerifyPasswordContext(ctx, password, dummyPHCHash)
	return err
}

type parsedPHC struct {
	memory  uint32
	time    uint32
	threads uint8
	salt    []byte
	key     []byte
}

func parsePHC(encoded string) (parsedPHC, error) {
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[0] != "" || parts[1] != "argon2id" {
		return parsedPHC{}, errors.New("invalid argon2id PHC format")
	}
	verStr, ok := strings.CutPrefix(parts[2], "v=")
	if !ok {
		return parsedPHC{}, errors.New("missing argon2id version")
	}
	ver, err := strconv.Atoi(verStr)
	if err != nil || ver != argon2.Version {
		return parsedPHC{}, errors.New("unsupported argon2id version")
	}
	kv := strings.Split(parts[3], ",")
	if len(kv) != 3 {
		return parsedPHC{}, errors.New("invalid argon2id parameters")
	}
	mStr, okM := strings.CutPrefix(kv[0], "m=")
	tStr, okT := strings.CutPrefix(kv[1], "t=")
	pStr, okP := strings.CutPrefix(kv[2], "p=")
	if !okM || !okT || !okP {
		return parsedPHC{}, errors.New("invalid argon2id parameter keys")
	}
	m, errM := strconv.ParseUint(mStr, 10, 32)
	t, errT := strconv.ParseUint(tStr, 10, 32)
	p, errP := strconv.ParseUint(pStr, 10, 8)
	if errM != nil || errT != nil || errP != nil ||
		m < 8 || m > maxVerifyMemory ||
		t < 1 || t > maxVerifyTime ||
		p < 1 || p > maxVerifyThreads {
		return parsedPHC{}, errors.New("argon2id parameters out of range")
	}
	salt, err := base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil || len(salt) < 8 || len(salt) > 64 {
		return parsedPHC{}, errors.New("invalid argon2id salt")
	}
	key, err := base64.RawStdEncoding.DecodeString(parts[5])
	if err != nil || len(key) < 16 || len(key) > 128 {
		return parsedPHC{}, errors.New("invalid argon2id digest")
	}
	return parsedPHC{
		memory:  uint32(m),
		time:    uint32(t),
		threads: uint8(p),
		salt:    salt,
		key:     key,
	}, nil
}
