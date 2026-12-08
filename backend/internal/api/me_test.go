package api

import (
	"encoding/json/v2"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/rustatian/jak-tam-to-slowo/backend/internal/db"
	"github.com/rustatian/jak-tam-to-slowo/backend/internal/dbtest"
	"github.com/rustatian/jak-tam-to-slowo/backend/migrations"
)

// equalMe compares the consent times by instant and the group IDs by value.
func equalMe(a, b Me) bool {
	ta, tb := a.AiConsentAt, b.AiConsentAt
	ga, gb := a.GroupId, b.GroupId
	a.AiConsentAt, b.AiConsentAt, a.GroupId, b.GroupId = nil, nil, nil, nil
	return a == b && (ta == nil) == (tb == nil) && (ta == nil || ta.Equal(*tb)) &&
		(ga == nil) == (gb == nil) && (ga == nil || *ga == *gb)
}

func TestGetMe(t *testing.T) {
	const sub = "6c8f2a4e-1d3b-4f5a-9e7c-2b1a0d9e8f7a"
	consentAt := time.Date(2026, 11, 11, 9, 0, 0, 0, time.UTC)
	plainUser := Me{Id: sub, Email: "old@example.com", DisplayName: "Ola", Direction: RuPl}
	memberUser := Me{Id: sub, Email: "old@example.com", DisplayName: "Ola", Direction: PlRu, Reminder: true, AiConsentAt: &consentAt}

	tests := []struct {
		name       string
		row        *Me
		inGroup    bool
		expired    bool
		bearer     string
		wantStatus int
		wantMe     Me
		wantBody   string
	}{
		{name: "reads signed-in user without group or consent", row: &plainUser, bearer: tokenFor(sub), wantStatus: 200, wantMe: plainUser},
		{name: "reads signed-in member with group and consent", row: &memberUser, inGroup: true, bearer: tokenFor(sub), wantStatus: 200, wantMe: memberUser},
		{name: "missing bearer returns 401", row: &plainUser, wantStatus: 401, wantBody: `{"message":"unauthorized"}`},
		{name: "unknown bearer returns 401", row: &plainUser, bearer: "unknown-token", wantStatus: 401, wantBody: `{"message":"unauthorized"}`},
		{name: "expired session returns 401", row: &plainUser, expired: true, bearer: tokenFor(sub), wantStatus: 401, wantBody: `{"message":"unauthorized"}`},
		{name: "token with no user row returns 401", bearer: tokenFor(sub), wantStatus: 401, wantBody: `{"message":"unauthorized"}`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := t.Context()
			pool := dbtest.New(t)
			if _, err := db.Migrate(ctx, pool, migrations.FS); err != nil {
				t.Fatal(err)
			}

			want := tt.wantMe
			if tt.row != nil {
				var groupID *string
				if tt.inGroup {
					if err := pool.QueryRow(ctx, "INSERT INTO groups (name) VALUES ('Rodzina') RETURNING id").Scan(&groupID); err != nil {
						t.Fatal(err)
					}
					want.GroupId = groupID
				}
				if _, err := pool.Exec(ctx,
					"INSERT INTO users (id, email, password_hash, display_name, direction, reminder, ai_consent_at, group_id) VALUES ($1, $2, 'test-hash', $3, $4, $5, $6, $7)",
					tt.row.Id, tt.row.Email, tt.row.DisplayName, string(tt.row.Direction), tt.row.Reminder, tt.row.AiConsentAt, groupID); err != nil {
					t.Fatal(err)
				}
				exp := "now() + interval '1 hour'"
				if tt.expired {
					exp = "now() - interval '1 second'"
				}
				if _, err := pool.Exec(ctx,
					"INSERT INTO sessions (user_id, access_token_hash, refresh_token_hash, access_expires_at, refresh_expires_at) "+
						"VALUES ($1, $2, $3, "+exp+", now() + interval '90 days')",
					sub, hashToken(tokenFor(sub)), hashToken("ref-"+sub)); err != nil {
					t.Fatal(err)
				}
			}

			srv := &Server{DB: pool}
			resp := callWithToken(srv, http.MethodGet, "/v1/me", tt.bearer, "", nil, "")
			if resp.StatusCode != tt.wantStatus {
				t.Fatalf("status = %d, want %d (body %s)", resp.StatusCode, tt.wantStatus, resp.Body)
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
			if tt.wantBody != "" {
				if resp.Body != tt.wantBody {
					t.Errorf("body = %s, want %s", resp.Body, tt.wantBody)
				}
				return
			}

			var me Me
			if err := json.Unmarshal([]byte(resp.Body), &me); err != nil {
				t.Fatalf("body %s: %v", resp.Body, err)
			}
			if !equalMe(me, want) {
				t.Errorf("me = %+v, want %+v", me, want)
			}
			if got := strings.Contains(resp.Body, `"aiConsentAt"`); got != (want.AiConsentAt != nil) {
				t.Errorf("body %s: aiConsentAt present = %v, want %v", resp.Body, got, want.AiConsentAt != nil)
			}
			if got := strings.Contains(resp.Body, `"groupId"`); got != (want.GroupId != nil) {
				t.Errorf("body %s: groupId present = %v, want %v", resp.Body, got, want.GroupId != nil)
			}
		})
	}
}

func TestGetMeAndStudyQueryCount(t *testing.T) {
	pool, _, rodzina, _ := groupFixture(t)
	tPool, counter := tracedPool(t, pool)
	srv := &Server{DB: tPool}

	tests := []struct {
		name        string
		path        string
		wantQueries int64
	}{
		{name: "GET /v1/me runs 1 query", path: "/v1/me", wantQueries: 1},
		{name: "GET /v1/groups/{groupId}/study runs 2 queries", path: "/v1/groups/" + rodzina + "/study", wantQueries: 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			counter.queries.Store(0)
			resp := callHandler(srv, http.MethodGet, tt.path, subOla, "")
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("status = %d, want 200 (body %s)", resp.StatusCode, resp.Body)
			}
			if got := counter.queries.Load(); got != tt.wantQueries {
				t.Errorf("queries = %d, want %d", got, tt.wantQueries)
			}
		})
	}
}
