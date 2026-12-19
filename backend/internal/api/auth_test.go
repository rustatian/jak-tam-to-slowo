package api

import (
	"encoding/json/v2"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rustatian/jak-tam-to-slowo/backend/internal/auth"
)

const testPasswordPlain = "CorrectHorseBattery9!"

func authFixture(t *testing.T, nowFunc func() time.Time) (*Server, func(email, password, sub string, groupID *string)) {
	t.Helper()
	pool, srv, _, _ := groupFixture(t)
	srv.Now = nowFunc

	seedUser := func(email, password, sub string, groupID *string) {
		t.Helper()
		hash, err := auth.HashPassword(password)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(t.Context(),
			"INSERT INTO users (id, email, password_hash, display_name, group_id) VALUES ($1, $2, $3, $4, $5)",
			sub, email, hash, "Test", groupID); err != nil {
			t.Fatal(err)
		}
	}

	return srv, seedUser
}

func TestLogin(t *testing.T) {
	t0 := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	srv, seedUser := authFixture(t, func() time.Time { return t0 })
	const extraSub = "20000000-0000-4000-8000-000000000010"
	seedUser("kasia@example.com", testPasswordPlain, extraSub, nil)

	// Insert one expired session and one active session for extraSub, plus an active session for subOla.
	ctx := t.Context()
	if _, err := srv.DB.Exec(ctx,
		"INSERT INTO sessions (user_id, access_token_hash, refresh_token_hash, access_expires_at, refresh_expires_at) VALUES "+
			"($1, $2, $3, $4, $5), ($1, $6, $7, $8, $9)",
		extraSub,
		hashToken("expired-acc"), hashToken("expired-ref"), t0.Add(-2*time.Hour), t0.Add(-time.Minute),
		hashToken("active-acc"), hashToken("active-ref"), t0.Add(30*time.Minute), t0.Add(10*24*time.Hour),
	); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name       string
		body       string
		wantStatus int
		wantBody   string
	}{
		{name: "valid credentials normalize email", body: `{"email":"  KASIA@Example.COM ","password":"` + testPasswordPlain + `"}`, wantStatus: 200},
		{name: "unknown email returns 401", body: `{"email":"nobody@example.com","password":"` + testPasswordPlain + `"}`, wantStatus: 401, wantBody: `{"message":"invalid email or password"}`},
		{name: "wrong password returns 401", body: `{"email":"kasia@example.com","password":"WrongPassword1!"}`, wantStatus: 401, wantBody: `{"message":"invalid email or password"}`},
		{name: "empty email returns 400", body: `{"email":"   ","password":"` + testPasswordPlain + `"}`, wantStatus: 400, wantBody: `{"message":"email and password are required"}`},
		{name: "too long email returns 400", body: `{"email":"` + strings.Repeat("a", 250) + `@b.pl","password":"` + testPasswordPlain + `"}`, wantStatus: 400, wantBody: `{"message":"email and password are required"}`},
		{name: "empty password returns 400", body: `{"email":"kasia@example.com","password":""}`, wantStatus: 400, wantBody: `{"message":"email and password are required"}`},
		{name: "too long password returns 400", body: `{"email":"kasia@example.com","password":"` + strings.Repeat("p", 129) + `"}`, wantStatus: 400, wantBody: `{"message":"email and password are required"}`},
		{name: "invalid JSON returns 400", body: `{`, wantStatus: 400, wantBody: notJSON},
	}

	for i, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ip := fmtIP(i + 1)
			resp := callWithToken(srv, http.MethodPost, "/v1/auth/login", "", tt.body, map[string]string{"X-Forwarded-For": ip}, "")
			if resp.StatusCode != tt.wantStatus {
				t.Fatalf("status = %d, want %d (body %s)", resp.StatusCode, tt.wantStatus, resp.Body)
			}
			if got := resp.Headers.Get("Cache-Control"); got != "private, no-store" {
				t.Errorf("Cache-Control = %q, want private, no-store", got)
			}
			if got := resp.Headers.Get("X-Content-Type-Options"); got != "nosniff" {
				t.Errorf("X-Content-Type-Options = %q, want nosniff", got)
			}
			if tt.wantBody != "" {
				if resp.Body != tt.wantBody {
					t.Errorf("body = %s, want %s", resp.Body, tt.wantBody)
				}
				return
			}

			var tokens AuthTokens
			if err := json.Unmarshal([]byte(resp.Body), &tokens); err != nil {
				t.Fatalf("unmarshal tokens: %v", err)
			}
			if tokens.AccessToken == "" || tokens.RefreshToken == "" || tokens.AccessToken == tokens.RefreshToken {
				t.Errorf("invalid tokens returned: %+v", tokens)
			}
			if tokens.ExpiresIn != int(accessTTL.Seconds()) {
				t.Errorf("expiresIn = %d, want %d", tokens.ExpiresIn, int(accessTTL.Seconds()))
			}

			// Stored hashes match and expired sessions were pruned while active sessions remain.
			var accExp, refExp time.Time
			if err := srv.DB.QueryRow(ctx,
				"SELECT access_expires_at, refresh_expires_at FROM sessions WHERE user_id = $1 AND access_token_hash = $2 AND refresh_token_hash = $3",
				extraSub, hashToken(tokens.AccessToken), hashToken(tokens.RefreshToken)).Scan(&accExp, &refExp); err != nil {
				t.Fatalf("lookup inserted session: %v", err)
			}
			if !accExp.Equal(t0.Add(accessTTL)) || !refExp.Equal(t0.Add(refreshTTL)) {
				t.Errorf("expirations = (%v, %v), want (%v, %v)", accExp, refExp, t0.Add(accessTTL), t0.Add(refreshTTL))
			}
			if n := countQuery(t, srv.DB, "SELECT COUNT(*) FROM sessions WHERE user_id = $1", extraSub); n != 2 {
				t.Errorf("sessions for extraSub = %d, want 2 (active-ref kept, expired-ref pruned, new added)", n)
			}
			if meResp := callWithToken(srv, http.MethodGet, "/v1/me", tokens.AccessToken, "", nil, ""); meResp.StatusCode != http.StatusOK {
				t.Errorf("GET /v1/me with login token = %d %s, want 200", meResp.StatusCode, meResp.Body)
			}
		})
	}
}

func TestRefreshAndLogout(t *testing.T) {
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	srv, seedUser := authFixture(t, func() time.Time { return now })
	const extraSub = "20000000-0000-4000-8000-000000000011"
	seedUser("marek2@example.com", testPasswordPlain, extraSub, nil)

	loginResp := callHandler(srv, http.MethodPost, "/v1/auth/login", "", `{"email":"marek2@example.com","password":"`+testPasswordPlain+`"}`)
	if loginResp.StatusCode != 200 {
		t.Fatalf("login = %d %s", loginResp.StatusCode, loginResp.Body)
	}
	var tok1 AuthTokens
	if err := json.Unmarshal([]byte(loginResp.Body), &tok1); err != nil {
		t.Fatal(err)
	}

	// Advance clock by 89 days (within 90d refresh TTL, past 7d access TTL).
	now = now.Add(89 * 24 * time.Hour)
	if meExpired := callWithToken(srv, http.MethodGet, "/v1/me", tok1.AccessToken, "", nil, ""); meExpired.StatusCode != 401 {
		t.Fatalf("expired access token = %d, want 401", meExpired.StatusCode)
	}

	refResp := callHandler(srv, http.MethodPost, "/v1/auth/refresh", "", `{"refreshToken":"`+tok1.RefreshToken+`"}`)
	if refResp.StatusCode != 200 {
		t.Fatalf("refresh = %d %s", refResp.StatusCode, refResp.Body)
	}
	var tok2 AuthTokens
	if err := json.Unmarshal([]byte(refResp.Body), &tok2); err != nil {
		t.Fatal(err)
	}
	if tok2.AccessToken == tok1.AccessToken || tok2.RefreshToken == tok1.RefreshToken || tok2.ExpiresIn != 604800 {
		t.Errorf("tokens not rotated: tok1=%+v tok2=%+v", tok1, tok2)
	}

	// Reusing old refresh token fails with 401.
	if replayResp := callHandler(srv, http.MethodPost, "/v1/auth/refresh", "", `{"refreshToken":"`+tok1.RefreshToken+`"}`); replayResp.StatusCode != 401 {
		t.Errorf("reused refresh token = %d, want 401", replayResp.StatusCode)
	}

	// Sliding 90d TTL: advance another 89 days from refresh -> still valid!
	now = now.Add(89 * 24 * time.Hour)
	refResp2 := callWithToken(srv, http.MethodPost, "/v1/auth/refresh", "", `{"refreshToken":"`+tok2.RefreshToken+`"}`, map[string]string{"X-Forwarded-For": "198.51.100.2"}, "")
	if refResp2.StatusCode != 200 {
		t.Fatalf("sliding TTL refresh = %d %s", refResp2.StatusCode, refResp2.Body)
	}
	var tok3 AuthTokens
	if err := json.Unmarshal([]byte(refResp2.Body), &tok3); err != nil {
		t.Fatal(err)
	}

	// Concurrent refresh with same token: one succeeds (200), one fails (401).
	var wg sync.WaitGroup
	statuses := make([]int, 2)
	start := make(chan struct{})
	for i := range 2 {
		wg.Go(func() {
			<-start
			resp := callWithToken(srv, http.MethodPost, "/v1/auth/refresh", "", `{"refreshToken":"`+tok3.RefreshToken+`"}`, map[string]string{"X-Forwarded-For": fmtIP(50 + i)}, "")
			statuses[i] = resp.StatusCode
		})
	}
	close(start)
	wg.Wait()
	slices.Sort(statuses)
	if !slices.Equal(statuses, []int{200, 401}) {
		t.Fatalf("concurrent refresh statuses = %v, want [200 401]", statuses)
	}

	// Find active refresh token after concurrent rotation for logout test.
	loginResp2 := callWithToken(srv, http.MethodPost, "/v1/auth/login", "", `{"email":"marek2@example.com","password":"`+testPasswordPlain+`"}`, map[string]string{"X-Forwarded-For": "198.51.100.3"}, "")
	var tok4 AuthTokens
	if err := json.Unmarshal([]byte(loginResp2.Body), &tok4); err != nil {
		t.Fatal(err)
	}
	if resp := callHandler(srv, http.MethodPost, "/v1/auth/logout", "", `{"refreshToken":"`+tok4.RefreshToken+`"}`); resp.StatusCode != 204 {
		t.Fatalf("logout = %d %s, want 204", resp.StatusCode, resp.Body)
	}
	if resp := callWithToken(srv, http.MethodGet, "/v1/me", tok4.AccessToken, "", nil, ""); resp.StatusCode != 401 {
		t.Errorf("access after logout = %d, want 401", resp.StatusCode)
	}
	if resp := callWithToken(srv, http.MethodPost, "/v1/auth/refresh", "", `{"refreshToken":"`+tok4.RefreshToken+`"}`, map[string]string{"X-Forwarded-For": "198.51.100.4"}, ""); resp.StatusCode != 401 {
		t.Errorf("refresh after logout = %d, want 401", resp.StatusCode)
	}
	if resp := callHandler(srv, http.MethodPost, "/v1/auth/logout", "", `{"refreshToken":"`+tok4.RefreshToken+`"}`); resp.StatusCode != 204 {
		t.Errorf("repeat logout = %d, want 204", resp.StatusCode)
	}

	// Bad refresh/logout inputs -> 400; past 90d -> 401.
	if resp := callWithToken(srv, http.MethodPost, "/v1/auth/refresh", "", `{"refreshToken":""}`, map[string]string{"X-Forwarded-For": "198.51.100.5"}, ""); resp.StatusCode != 400 {
		t.Errorf("empty refreshToken = %d, want 400", resp.StatusCode)
	}
	if resp := callHandler(srv, http.MethodPost, "/v1/auth/logout", "", `{"refreshToken":""}`); resp.StatusCode != 400 {
		t.Errorf("empty logout refreshToken = %d, want 400", resp.StatusCode)
	}
	now = now.Add(91 * 24 * time.Hour)
	loginResp3 := callWithToken(srv, http.MethodPost, "/v1/auth/login", "", `{"email":"marek2@example.com","password":"`+testPasswordPlain+`"}`, map[string]string{"X-Forwarded-For": "198.51.100.6"}, "")
	var tok5 AuthTokens
	if err := json.Unmarshal([]byte(loginResp3.Body), &tok5); err != nil {
		t.Fatal(err)
	}
	now = now.Add(90 * 24 * time.Hour)
	if resp := callWithToken(srv, http.MethodPost, "/v1/auth/refresh", "", `{"refreshToken":"`+tok5.RefreshToken+`"}`, map[string]string{"X-Forwarded-For": "198.51.100.7"}, ""); resp.StatusCode != 401 {
		t.Errorf("expired refresh = %d, want 401", resp.StatusCode)
	}
}

func TestChangePassword(t *testing.T) {
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	srv, seedUser := authFixture(t, func() time.Time { return now })
	const extraSub = "20000000-0000-4000-8000-000000000012"
	const newPass = "UpdatedHorseBattery9!"
	seedUser("piotr@example.com", testPasswordPlain, extraSub, nil)

	login := func(ip, pass string) AuthTokens {
		resp := callWithToken(srv, http.MethodPost, "/v1/auth/login", "",
			`{"email":"piotr@example.com","password":"`+pass+`"}`,
			map[string]string{"X-Forwarded-For": ip}, "")
		if resp.StatusCode != 200 {
			t.Fatalf("login(%s) = %d %s", ip, resp.StatusCode, resp.Body)
		}
		var tok AuthTokens
		if err := json.Unmarshal([]byte(resp.Body), &tok); err != nil {
			t.Fatal(err)
		}
		return tok
	}

	s1 := login("198.51.100.10", testPasswordPlain)
	s2 := login("198.51.100.11", testPasswordPlain)

	badTests := []struct {
		name       string
		bearer     string
		body       string
		wantStatus int
		wantBody   string
	}{
		{name: "unauthenticated", bearer: "", body: `{"currentPassword":"x","newPassword":"` + newPass + `"}`, wantStatus: 401, wantBody: `{"message":"unauthorized"}`},
		{name: "missing currentPassword", bearer: s1.AccessToken, body: `{"currentPassword":"","newPassword":"` + newPass + `"}`, wantStatus: 400, wantBody: `{"message":"currentPassword is required"}`},
		{name: "short newPassword", bearer: s1.AccessToken, body: `{"currentPassword":"` + testPasswordPlain + `","newPassword":"short"}`, wantStatus: 400, wantBody: `{"message":"newPassword must have 8 to 128 characters"}`},
		{name: "newline in newPassword", bearer: s1.AccessToken, body: `{"currentPassword":"` + testPasswordPlain + `","newPassword":"validpass\n1"}`, wantStatus: 400, wantBody: `{"message":"newPassword must have 8 to 128 characters"}`},
		{name: "wrong currentPassword", bearer: s1.AccessToken, body: `{"currentPassword":"WrongPassword1!","newPassword":"` + newPass + `"}`, wantStatus: 403, wantBody: `{"message":"current password is incorrect"}`},
	}
	for i, tt := range badTests {
		t.Run(tt.name, func(t *testing.T) {
			resp := callWithToken(srv, http.MethodPost, "/v1/auth/password", tt.bearer, tt.body, map[string]string{"X-Forwarded-For": fmtIP(20 + i)}, "")
			if resp.StatusCode != tt.wantStatus || resp.Body != tt.wantBody {
				t.Errorf("got %d %s, want %d %s", resp.StatusCode, resp.Body, tt.wantStatus, tt.wantBody)
			}
		})
	}

	// Successful password change revokes s2, keeps s1 active, and preserves Ola's session.
	resp := callWithToken(srv, http.MethodPost, "/v1/auth/password", s1.AccessToken,
		`{"currentPassword":"`+testPasswordPlain+`","newPassword":"`+newPass+`"}`,
		map[string]string{"X-Forwarded-For": "198.51.100.30"}, "")
	if resp.StatusCode != 204 {
		t.Fatalf("password change = %d %s, want 204", resp.StatusCode, resp.Body)
	}
	if got := callWithToken(srv, http.MethodGet, "/v1/me", s1.AccessToken, "", nil, ""); got.StatusCode != 200 {
		t.Errorf("current session after password change = %d, want 200", got.StatusCode)
	}
	if got := callWithToken(srv, http.MethodGet, "/v1/me", s2.AccessToken, "", nil, ""); got.StatusCode != 401 {
		t.Errorf("other session after password change = %d, want 401", got.StatusCode)
	}
	if got := callHandler(srv, http.MethodGet, "/v1/me", subOla, ""); got.StatusCode != 200 {
		t.Errorf("unrelated user session after password change = %d, want 200", got.StatusCode)
	}
	if got := callWithToken(srv, http.MethodPost, "/v1/auth/login", "", `{"email":"piotr@example.com","password":"`+testPasswordPlain+`"}`, map[string]string{"X-Forwarded-For": "198.51.100.31"}, ""); got.StatusCode != 401 {
		t.Errorf("login with old password = %d, want 401", got.StatusCode)
	}
	_ = login("198.51.100.32", newPass)
}

func TestAuthRateLimitAndBodyLimit(t *testing.T) {
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	srv, _ := authFixture(t, func() time.Time { return now })

	// 10 requests from the same client IP (rightmost X-Forwarded-For entry) pass; 11th returns 429.
	for i := range rateLimitMax {
		spoofedLeft := fmtIP(100 + i)
		resp := callWithToken(srv, http.MethodPost, "/v1/auth/login", "", `{"email":"","password":""}`,
			map[string]string{"X-Forwarded-For": spoofedLeft + ", 203.0.113.9"}, "")
		if resp.StatusCode != 400 {
			t.Fatalf("request %d = %d, want 400 (not rate-limited)", i+1, resp.StatusCode)
		}
	}
	limited := callWithToken(srv, http.MethodPost, "/v1/auth/login", "", `{"email":"","password":""}`,
		map[string]string{"X-Forwarded-For": "192.0.2.1, 203.0.113.9"}, "")
	if limited.StatusCode != http.StatusTooManyRequests || limited.Body != `{"message":"too many requests"}` {
		t.Fatalf("11th request = %d %s, want 429", limited.StatusCode, limited.Body)
	}

	// Another client IP is unaffected.
	other := callWithToken(srv, http.MethodPost, "/v1/auth/login", "", `{"email":"","password":""}`,
		map[string]string{"X-Forwarded-For": "203.0.113.10"}, "")
	if other.StatusCode != 400 {
		t.Fatalf("other IP = %d, want 400", other.StatusCode)
	}

	// Advancing clock past rateWindow lifts the limit for 203.0.113.9.
	now = now.Add(rateWindow + time.Second)
	recovered := callWithToken(srv, http.MethodPost, "/v1/auth/login", "", `{"email":"","password":""}`,
		map[string]string{"X-Forwarded-For": "203.0.113.9"}, "")
	if recovered.StatusCode != 400 {
		t.Fatalf("after window = %d, want 400", recovered.StatusCode)
	}

	// Request body above 64 KiB returns 413 Request Entity Too Large.
	hugeBody := `{"name":"` + strings.Repeat("a", maxRequestBodyBytes+64) + `"}`
	tooBig := callHandler(srv, http.MethodPost, "/v1/groups", subJan, hugeBody)
	if tooBig.StatusCode != http.StatusRequestEntityTooLarge || tooBig.Body != `{"message":"request body too large"}` {
		t.Fatalf("oversized body = %d %s, want 413 request body too large", tooBig.StatusCode, tooBig.Body)
	}
}

func TestRateLimiterBucketEviction(t *testing.T) {
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	l := newRateLimiter(func() time.Time { return now })

	for i := range maxLimiterBuckets {
		ip := "10.0." + strconv.Itoa(i/256) + "." + strconv.Itoa(i%256)
		if !l.allow(ip) {
			t.Fatalf("initial allow(%s) = false", ip)
		}
	}
	now = now.Add(rateWindow + time.Second)
	if !l.allow("10.1.0.1") {
		t.Fatal("allow after window = false")
	}
	if len(l.buckets) != 1 {
		t.Fatalf("buckets after expired prune = %d, want 1", len(l.buckets))
	}

	// Filling with active buckets evicts only the oldest single bucket, preserving active limits.
	l2 := newRateLimiter(func() time.Time { return now })
	for i := range maxLimiterBuckets {
		ip := "10.2." + strconv.Itoa(i/256) + "." + strconv.Itoa(i%256)
		if i <= 1 {
			for range rateLimitMax {
				if !l2.allow(ip) {
					t.Fatalf("fill oldest ip %s failed", ip)
				}
			}
			now = now.Add(time.Millisecond)
			continue
		}
		if !l2.allow(ip) {
			t.Fatalf("fill active ip %s failed", ip)
		}
	}
	// A new IP evicts only the single oldest bucket (10.2.0.0), leaving 10.2.0.1 rate-limited.
	now = now.Add(time.Millisecond)
	if !l2.allow("10.3.0.1") {
		t.Fatal("allow new IP at capacity = false")
	}
	if len(l2.buckets) != maxLimiterBuckets {
		t.Fatalf("buckets after oldest eviction = %d, want %d", len(l2.buckets), maxLimiterBuckets)
	}
	if l2.allow("10.2.0.1") {
		t.Fatal("second oldest bucket 10.2.0.1 was unexpectedly evicted")
	}
	if _, ok := l2.buckets["10.2.0.0"]; ok {
		t.Fatal("oldest bucket 10.2.0.0 was not evicted")
	}
	if !l2.allow("10.2.0.0") {
		t.Fatal("evicted bucket 10.2.0.0 stayed rate-limited")
	}
}

func fmtIP(n int) string {
	return "198.51.100." + strconv.Itoa(n)
}
