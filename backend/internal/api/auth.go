package api

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"maps"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/rustatian/jak-tam-to-slowo/backend/internal/auth"
)

const (
	accessTTL        = 7 * 24 * time.Hour
	refreshTTL       = 90 * 24 * time.Hour
	tokenByteLen     = 32
	maxTokenParamLen = 512
	argonWaitTimeout = 5 * time.Second

	rateWindow        = 60 * time.Second
	rateLimitMax      = 10
	maxLimiterBuckets = 4096
)

type callerKey struct{}

// callerSession identifies the authenticated user and session row for a request.
type callerSession struct {
	userID    string
	sessionID string
	me        Me
}

func withCaller(ctx context.Context, c *callerSession) context.Context {
	return context.WithValue(ctx, callerKey{}, c)
}

func caller(r *http.Request) *callerSession {
	c, ok := r.Context().Value(callerKey{}).(*callerSession)
	if !ok || c == nil {
		return new(callerSession)
	}
	return c
}

func newOpaqueToken() (raw, hashHex string, err error) {
	var b [tokenByteLen]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", "", err
	}
	raw = base64.RawURLEncoding.EncodeToString(b[:])
	return raw, hashToken(raw), nil
}

func hashToken(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

type rateLimiter struct {
	now     func() time.Time
	limit   int
	window  time.Duration
	mu      sync.Mutex
	buckets map[string][]time.Time
}

func newRateLimiter(now func() time.Time) *rateLimiter {
	return newRateLimiterWithConfig(now, rateLimitMax, rateWindow)
}

func newRateLimiterWithConfig(now func() time.Time, limit int, window time.Duration) *rateLimiter {
	return &rateLimiter{
		now:     now,
		limit:   limit,
		window:  window,
		buckets: make(map[string][]time.Time),
	}
}

func (l *rateLimiter) isLimited(key string) bool {
	cutoff := l.now().Add(-l.window)

	l.mu.Lock()
	defer l.mu.Unlock()

	count := 0
	for _, t := range l.buckets[key] {
		if t.After(cutoff) {
			count++
			if count >= l.limit {
				return true
			}
		}
	}
	return false
}

func (l *rateLimiter) allow(key string) bool {
	now := l.now()
	cutoff := now.Add(-l.window)

	l.mu.Lock()
	defer l.mu.Unlock()

	if _, exists := l.buckets[key]; !exists && len(l.buckets) >= maxLimiterBuckets {
		maps.DeleteFunc(l.buckets, func(_ string, times []time.Time) bool {
			return len(times) == 0 || !times[len(times)-1].After(cutoff)
		})
		if len(l.buckets) >= maxLimiterBuckets {
			var (
				oldestKey  string
				oldestTime time.Time
				haveOldest bool
			)
			for k, times := range l.buckets {
				if len(times) == 0 {
					oldestKey = k
					haveOldest = true
					break
				}
				last := times[len(times)-1]
				if !haveOldest || last.Before(oldestTime) {
					oldestKey = k
					oldestTime = last
					haveOldest = true
				}
			}
			if haveOldest {
				delete(l.buckets, oldestKey)
			}
		}
	}

	times := l.buckets[key]
	kept := times[:0]
	for _, t := range times {
		if t.After(cutoff) {
			kept = append(kept, t)
		}
	}
	if len(kept) >= l.limit {
		l.buckets[key] = kept
		return false
	}
	l.buckets[key] = append(kept, now)
	return true
}

// clientIP extracts the verified client IP added by Cloud Run at the right edge of X-Forwarded-For,
// falling back to RemoteAddr.
func clientIP(r *http.Request) string {
	if xffValues := r.Header.Values("X-Forwarded-For"); len(xffValues) > 0 {
		lastHeader := xffValues[len(xffValues)-1]
		if _, last, ok := strings.CutLast(lastHeader, ","); ok {
			lastHeader = last
		}
		if addr, err := netip.ParseAddr(strings.TrimSpace(lastHeader)); err == nil {
			return addr.String()
		}
	}
	host := r.RemoteAddr
	if splitHost, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
		host = splitHost
	}
	if addr, err := netip.ParseAddr(host); err == nil {
		return addr.String()
	}
	return r.RemoteAddr
}

func (s *Server) authLimiter() *rateLimiter {
	s.limitOnce.Do(func() {
		s.limiter = newRateLimiter(s.now)
	})
	return s.limiter
}

func (s *Server) rateLimit(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !s.authLimiter().allow(clientIP(r)) {
			writeJSON(w, http.StatusTooManyRequests, Error{Message: "too many requests"})
			return
		}
		next(w, r)
	}
}

func bearerToken(r *http.Request) (string, bool) {
	hdr := r.Header.Get("Authorization")
	if len(hdr) <= len("Bearer ") || !strings.EqualFold(hdr[:len("Bearer ")], "Bearer ") {
		return "", false
	}
	tok := hdr[len("Bearer "):]
	if len(tok) > maxTokenParamLen || strings.ContainsAny(tok, " \t\r\n") {
		return "", false
	}
	return tok, true
}

func (s *Server) requireAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		raw, ok := bearerToken(r)
		if !ok || s.DB == nil {
			writeJSON(w, http.StatusUnauthorized, Error{Message: "unauthorized"})
			return
		}
		now := s.now().UTC()
		var c callerSession
		err := s.DB.QueryRow(r.Context(),
			"SELECT s.id, u.id, u.email, u.display_name, u.direction, COALESCE(u.reminder, false), u.ai_consent_at, u.group_id "+
				"FROM sessions s JOIN users u ON u.id = s.user_id "+
				"WHERE s.access_token_hash = $1 AND s.access_expires_at > $2",
			hashToken(raw), now).Scan(
			&c.sessionID, &c.me.Id, &c.me.Email, &c.me.DisplayName,
			&c.me.Direction, &c.me.Reminder, &c.me.AiConsentAt, &c.me.GroupId,
		)
		if errors.Is(err, pgx.ErrNoRows) {
			writeJSON(w, http.StatusUnauthorized, Error{Message: "unauthorized"})
			return
		}
		if err != nil {
			serverError(w, r, "", err)
			return
		}
		c.userID = c.me.Id
		next(w, r.WithContext(withCaller(r.Context(), &c)))
	}
}

func handleArgonError(w http.ResponseWriter, r *http.Request, userID string, err error) {
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		w.Header().Set("Retry-After", "1")
		writeJSON(w, http.StatusServiceUnavailable, Error{Message: "server busy, retry shortly"})
	case errors.Is(err, context.Canceled):
		return
	default:
		serverError(w, r, userID, err)
	}
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	var body LoginRequest
	if !decodeJSON(w, r, &body) {
		return
	}
	email := strings.ToLower(strings.TrimSpace(body.Email))
	if email == "" || len(email) > 254 || !utf8.ValidString(body.Password) || body.Password == "" || utf8.RuneCountInString(body.Password) > auth.MaxPasswordRunes {
		writeJSON(w, http.StatusBadRequest, Error{Message: "email and password are required"})
		return
	}
	ctx := r.Context()
	var userID, storedHash string
	err := s.DB.QueryRow(ctx, "SELECT id, password_hash FROM users WHERE email = $1", email).Scan(&userID, &storedHash)
	if errors.Is(err, pgx.ErrNoRows) {
		argonCtx, cancel := context.WithTimeout(ctx, argonWaitTimeout)
		err = auth.DummyVerifyContext(argonCtx, body.Password)
		cancel()
		if err != nil {
			handleArgonError(w, r, "", err)
			return
		}
		writeJSON(w, http.StatusUnauthorized, Error{Message: "invalid email or password"})
		return
	}
	if err != nil {
		serverError(w, r, "", err)
		return
	}
	argonCtx, cancel := context.WithTimeout(ctx, argonWaitTimeout)
	ok, err := auth.VerifyPasswordContext(argonCtx, body.Password, storedHash)
	cancel()
	if err != nil {
		handleArgonError(w, r, userID, err)
		return
	}
	if !ok {
		writeJSON(w, http.StatusUnauthorized, Error{Message: "invalid email or password"})
		return
	}
	accessRaw, accessHash, err := newOpaqueToken()
	if err != nil {
		serverError(w, r, userID, err)
		return
	}
	refreshRaw, refreshHash, err := newOpaqueToken()
	if err != nil {
		serverError(w, r, userID, err)
		return
	}
	now := s.now().UTC()
	err = pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "DELETE FROM sessions WHERE user_id = $1 AND refresh_expires_at <= $2", userID, now); err != nil {
			return err
		}
		_, err := tx.Exec(ctx,
			"INSERT INTO sessions (user_id, access_token_hash, refresh_token_hash, access_expires_at, refresh_expires_at) "+
				"VALUES ($1, $2, $3, $4, $5)",
			userID, accessHash, refreshHash, now.Add(accessTTL), now.Add(refreshTTL))
		return err
	})
	if err != nil {
		serverError(w, r, userID, err)
		return
	}
	writeJSON(w, http.StatusOK, AuthTokens{
		AccessToken:  accessRaw,
		RefreshToken: refreshRaw,
		ExpiresIn:    int(accessTTL.Seconds()),
	})
}

func (s *Server) refreshTokens(w http.ResponseWriter, r *http.Request) {
	var body RefreshRequest
	if !decodeJSON(w, r, &body) {
		return
	}
	if body.RefreshToken == "" || len(body.RefreshToken) > maxTokenParamLen {
		writeJSON(w, http.StatusBadRequest, Error{Message: "refreshToken is required"})
		return
	}
	accessRaw, accessHash, err := newOpaqueToken()
	if err != nil {
		serverError(w, r, "", err)
		return
	}
	refreshRaw, refreshHash, err := newOpaqueToken()
	if err != nil {
		serverError(w, r, "", err)
		return
	}
	now := s.now().UTC()
	var sessionID string
	err = s.DB.QueryRow(r.Context(),
		"UPDATE sessions SET access_token_hash = $2, refresh_token_hash = $3, access_expires_at = $4, refresh_expires_at = $5 "+
			"WHERE refresh_token_hash = $1 AND refresh_expires_at > $6 RETURNING id",
		hashToken(body.RefreshToken), accessHash, refreshHash, now.Add(accessTTL), now.Add(refreshTTL), now).Scan(&sessionID)
	if errors.Is(err, pgx.ErrNoRows) {
		writeJSON(w, http.StatusUnauthorized, Error{Message: "unauthorized"})
		return
	}
	if err != nil {
		serverError(w, r, "", err)
		return
	}
	writeJSON(w, http.StatusOK, AuthTokens{
		AccessToken:  accessRaw,
		RefreshToken: refreshRaw,
		ExpiresIn:    int(accessTTL.Seconds()),
	})
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	var body LogoutRequest
	if !decodeJSON(w, r, &body) {
		return
	}
	if body.RefreshToken == "" || len(body.RefreshToken) > maxTokenParamLen {
		writeJSON(w, http.StatusBadRequest, Error{Message: "refreshToken is required"})
		return
	}
	if _, err := s.DB.Exec(r.Context(), "DELETE FROM sessions WHERE refresh_token_hash = $1", hashToken(body.RefreshToken)); err != nil {
		serverError(w, r, "", err)
		return
	}
	writeNoContent(w)
}

func (s *Server) changePassword(w http.ResponseWriter, r *http.Request) {
	c := caller(r)
	var body PasswordChange
	if !decodeJSON(w, r, &body) {
		return
	}
	if !utf8.ValidString(body.CurrentPassword) || body.CurrentPassword == "" || utf8.RuneCountInString(body.CurrentPassword) > auth.MaxPasswordRunes {
		writeJSON(w, http.StatusBadRequest, Error{Message: "currentPassword is required"})
		return
	}
	if !auth.ValidatePassword(body.NewPassword) {
		writeJSON(w, http.StatusBadRequest, Error{Message: "newPassword must have 8 to 128 characters"})
		return
	}
	ctx := r.Context()
	var currentHash string
	err := s.DB.QueryRow(ctx, "SELECT password_hash FROM users WHERE id = $1", c.userID).Scan(&currentHash)
	if errors.Is(err, pgx.ErrNoRows) {
		writeJSON(w, http.StatusUnauthorized, Error{Message: "unauthorized"})
		return
	}
	if err != nil {
		serverError(w, r, c.userID, err)
		return
	}
	argonCtx, cancel := context.WithTimeout(ctx, argonWaitTimeout)
	ok, err := auth.VerifyPasswordContext(argonCtx, body.CurrentPassword, currentHash)
	cancel()
	if err != nil {
		handleArgonError(w, r, c.userID, err)
		return
	}
	if !ok {
		writeJSON(w, http.StatusForbidden, Error{Message: "current password is incorrect"})
		return
	}
	hashCtx, hashCancel := context.WithTimeout(ctx, argonWaitTimeout)
	newHash, err := auth.HashPasswordContext(hashCtx, body.NewPassword)
	hashCancel()
	if err != nil {
		handleArgonError(w, r, c.userID, err)
		return
	}
	err = pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "UPDATE users SET password_hash = $2 WHERE id = $1", c.userID, newHash); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, "DELETE FROM sessions WHERE user_id = $1 AND id <> $2", c.userID, c.sessionID)
		return err
	})
	if err != nil {
		serverError(w, r, c.userID, err)
		return
	}
	writeNoContent(w)
}
