package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type queryCounter struct {
	queries atomic.Int64
}

func (q *queryCounter) TraceQueryStart(ctx context.Context, _ *pgx.Conn, _ pgx.TraceQueryStartData) context.Context {
	q.queries.Add(1)
	return ctx
}

func (q *queryCounter) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

func tracedPool(t *testing.T, base *pgxpool.Pool) (*pgxpool.Pool, *queryCounter) {
	t.Helper()
	cfg := base.Config().Copy()
	counter := &queryCounter{}
	cfg.ConnConfig.Tracer = counter
	pool, err := pgxpool.NewWithConfig(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool, counter
}

type testResponse struct {
	StatusCode int
	Headers    http.Header
	Body       string
}

func tokenFor(sub string) string {
	if sub == "" {
		return ""
	}
	return "tok-" + sub
}

func insertTestSession(t testing.TB, pool *pgxpool.Pool, sub string) {
	t.Helper()
	if _, err := pool.Exec(t.Context(),
		"INSERT INTO sessions (user_id, access_token_hash, refresh_token_hash, access_expires_at, refresh_expires_at) "+
			"VALUES ($1, $2, $3, now() + interval '1 hour', now() + interval '90 days')",
		sub, hashToken(tokenFor(sub)), hashToken("ref-"+sub)); err != nil {
		t.Fatal(err)
	}
}

func callHandler(srv *Server, method, path, sub, body string) testResponse {
	return callWithToken(srv, method, path, tokenFor(sub), body, nil, "")
}

func callWithToken(srv *Server, method, path, bearer, body string, headers map[string]string, remoteAddr string) testResponse {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	if remoteAddr != "" {
		req.RemoteAddr = remoteAddr
	}
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	return testResponse{
		StatusCode: rec.Code,
		Headers:    rec.Header(),
		Body:       rec.Body.String(),
	}
}

func TestHandle(t *testing.T) {
	const groupID = "00000000-0000-4000-8000-000000000001"
	const cardID = "00000000-0000-4000-8000-000000000002"
	const raceID = "00000000-0000-4000-8000-000000000003"
	const userID = "00000000-0000-4000-8000-000000000004"
	devTok := strings.Repeat("a", 64)

	tests := []struct {
		name       string
		method     string
		path       string
		bearer     string
		authHeader string
		wantStatus int
		wantBody   string
	}{
		{name: "change password without auth", method: http.MethodPost, path: "/v1/auth/password", wantStatus: 401, wantBody: `{"message":"unauthorized"}`},
		{name: "me without auth", method: http.MethodGet, path: "/v1/me", wantStatus: 401, wantBody: `{"message":"unauthorized"}`},
		{name: "me with non-bearer auth", method: http.MethodGet, path: "/v1/me", authHeader: "Basic abc", wantStatus: 401, wantBody: `{"message":"unauthorized"}`},
		{name: "patch me without auth", method: http.MethodPatch, path: "/v1/me", wantStatus: 401, wantBody: `{"message":"unauthorized"}`},
		{name: "delete me without auth", method: http.MethodDelete, path: "/v1/me", wantStatus: 401, wantBody: `{"message":"unauthorized"}`},
		{name: "give consent without auth", method: http.MethodPut, path: "/v1/me/ai-consent", wantStatus: 401, wantBody: `{"message":"unauthorized"}`},
		{name: "withdraw consent without auth", method: http.MethodDelete, path: "/v1/me/ai-consent", wantStatus: 401, wantBody: `{"message":"unauthorized"}`},
		{name: "register device without auth", method: http.MethodPut, path: "/v1/me/devices/" + devTok, wantStatus: 401, wantBody: `{"message":"unauthorized"}`},
		{name: "delete device without auth", method: http.MethodDelete, path: "/v1/me/devices/" + devTok, wantStatus: 401, wantBody: `{"message":"unauthorized"}`},
		{name: "create group without auth", method: http.MethodPost, path: "/v1/groups", wantStatus: 401, wantBody: `{"message":"unauthorized"}`},
		{name: "read group without auth", method: http.MethodGet, path: "/v1/groups/" + groupID, wantStatus: 401, wantBody: `{"message":"unauthorized"}`},
		{name: "rename group without auth", method: http.MethodPatch, path: "/v1/groups/" + groupID, wantStatus: 401, wantBody: `{"message":"unauthorized"}`},
		{name: "list members without auth", method: http.MethodGet, path: "/v1/groups/" + groupID + "/members", wantStatus: 401, wantBody: `{"message":"unauthorized"}`},
		{name: "remove member without auth", method: http.MethodDelete, path: "/v1/groups/" + groupID + "/members/" + userID, wantStatus: 401, wantBody: `{"message":"unauthorized"}`},
		{name: "create card without auth", method: http.MethodPost, path: "/v1/groups/" + groupID + "/cards", wantStatus: 401, wantBody: `{"message":"unauthorized"}`},
		{name: "list cards without auth", method: http.MethodGet, path: "/v1/groups/" + groupID + "/cards", wantStatus: 401, wantBody: `{"message":"unauthorized"}`},
		{name: "update card without auth", method: http.MethodPatch, path: "/v1/groups/" + groupID + "/cards/" + cardID, wantStatus: 401, wantBody: `{"message":"unauthorized"}`},
		{name: "archive card without auth", method: http.MethodDelete, path: "/v1/groups/" + groupID + "/cards/" + cardID, wantStatus: 401, wantBody: `{"message":"unauthorized"}`},
		{name: "study queue without auth", method: http.MethodGet, path: "/v1/groups/" + groupID + "/study", wantStatus: 401, wantBody: `{"message":"unauthorized"}`},
		{name: "send review without auth", method: http.MethodPost, path: "/v1/groups/" + groupID + "/reviews", wantStatus: 401, wantBody: `{"message":"unauthorized"}`},
		{name: "create draft without auth", method: http.MethodPost, path: "/v1/groups/" + groupID + "/drafts", wantStatus: 401, wantBody: `{"message":"unauthorized"}`},
		{name: "create grammar check without auth", method: http.MethodPost, path: "/v1/groups/" + groupID + "/grammar-checks", wantStatus: 401, wantBody: `{"message":"unauthorized"}`},
		{name: "start race without auth", method: http.MethodPost, path: "/v1/groups/" + groupID + "/races", wantStatus: 401, wantBody: `{"message":"unauthorized"}`},
		{name: "list races without auth", method: http.MethodGet, path: "/v1/groups/" + groupID + "/races", wantStatus: 401, wantBody: `{"message":"unauthorized"}`},
		{name: "read current race without auth", method: http.MethodGet, path: "/v1/groups/" + groupID + "/races/current", wantStatus: 401, wantBody: `{"message":"unauthorized"}`},
		{name: "cancel race without auth", method: http.MethodDelete, path: "/v1/groups/" + groupID + "/races/" + raceID, wantStatus: 401, wantBody: `{"message":"unauthorized"}`},
		{name: "join race without auth", method: http.MethodPost, path: "/v1/groups/" + groupID + "/races/" + raceID + "/participants", wantStatus: 401, wantBody: `{"message":"unauthorized"}`},
		{name: "read race study queue without auth", method: http.MethodGet, path: "/v1/groups/" + groupID + "/races/" + raceID + "/study", wantStatus: 401, wantBody: `{"message":"unauthorized"}`},
		{name: "unknown route", method: http.MethodGet, path: "/nope", bearer: "tok-any", wantStatus: 404, wantBody: `{"message":"not found"}`},
	}

	srv := &Server{}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var headers map[string]string
			if tt.authHeader != "" {
				headers = map[string]string{"Authorization": tt.authHeader}
			}
			resp := callWithToken(srv, tt.method, tt.path, tt.bearer, "", headers, "")
			if resp.StatusCode != tt.wantStatus {
				t.Errorf("status = %d, want %d (body %s)", resp.StatusCode, tt.wantStatus, resp.Body)
			}
			if got := resp.Headers.Get("Content-Type"); got != "application/json" {
				t.Errorf("Content-Type = %q, want application/json", got)
			}
			if got := resp.Headers.Get("Cache-Control"); got != "private, no-store" {
				t.Errorf("Cache-Control = %q, want private, no-store", got)
			}
			if got := resp.Headers.Get("X-Content-Type-Options"); got != "nosniff" {
				t.Errorf("X-Content-Type-Options = %q, want nosniff", got)
			}
			if resp.Body != tt.wantBody {
				t.Errorf("body = %s, want %s", resp.Body, tt.wantBody)
			}
		})
	}
}
