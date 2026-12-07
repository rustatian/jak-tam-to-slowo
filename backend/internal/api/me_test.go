package api

import (
	"context"
	"encoding/json/v2"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/aws/aws-lambda-go/events"

	"github.com/rustatian/jak-tam-to-slowo/backend/internal/db"
	"github.com/rustatian/jak-tam-to-slowo/backend/internal/dbtest"
	"github.com/rustatian/jak-tam-to-slowo/backend/migrations"
)

func meRequest(sub string) events.APIGatewayV2HTTPRequest {
	return events.APIGatewayV2HTTPRequest{
		RouteKey: "GET /v1/me",
		RequestContext: events.APIGatewayV2HTTPRequestContext{
			Authorizer: &events.APIGatewayV2HTTPRequestContextAuthorizerDescription{
				JWT: &events.APIGatewayV2HTTPRequestContextAuthorizerJWTDescription{Claims: map[string]string{"sub": sub}},
			},
		},
	}
}

// equalMe compares the consent times by instant, because the database answers in its own time zone,
// and the group IDs by value.
func equalMe(a, b Me) bool {
	ta, tb := a.AiConsentAt, b.AiConsentAt
	ga, gb := a.GroupId, b.GroupId
	a.AiConsentAt, b.AiConsentAt, a.GroupId, b.GroupId = nil, nil, nil, nil
	return a == b && (ta == nil) == (tb == nil) && (ta == nil || ta.Equal(*tb)) &&
		(ga == nil) == (gb == nil) && (ga == nil || *ga == *gb)
}

func TestGetMe(t *testing.T) {
	const sub = "6c8f2a4e-1d3b-4f5a-9e7c-2b1a0d9e8f7a"
	created := Me{Id: sub, Email: "learner@example.com", DisplayName: "", Direction: RuPl}
	consentAt := time.Date(2026, 11, 11, 9, 0, 0, 0, time.UTC)
	existing := Me{Id: sub, Email: "old@example.com", DisplayName: "Ola", Direction: PlRu, Reminder: true, AiConsentAt: &consentAt}
	tests := []struct {
		name        string
		row         *Me
		inGroup     bool
		emailErr    error
		calls       int
		wantStatus  int
		wantMe      Me
		wantBody    string
		wantLookups int32
		wantRows    int
	}{
		{name: "first call creates the row with the Cognito email", calls: 1, wantStatus: 200, wantMe: created, wantLookups: 1, wantRows: 1},
		{name: "second call reads the row without Cognito", row: &existing, calls: 1, wantStatus: 200, wantMe: existing, wantLookups: 0, wantRows: 1},
		{name: "a member has the group ID", row: &existing, inGroup: true, calls: 1, wantStatus: 200, wantMe: existing, wantLookups: 0, wantRows: 1},
		{name: "email lookup fails", emailErr: errors.New("cognito down"), calls: 1, wantStatus: 500, wantBody: `{"message":"internal error"}`, wantLookups: 1, wantRows: 0},
		{name: "two first calls make one row", calls: 2, wantStatus: 200, wantMe: created, wantLookups: 2, wantRows: 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.Background()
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
				if _, err := pool.Exec(ctx, "INSERT INTO users (id, email, display_name, direction, reminder, ai_consent_at, group_id) VALUES ($1, $2, $3, $4, $5, $6, $7)",
					tt.row.Id, tt.row.Email, tt.row.DisplayName, string(tt.row.Direction), tt.row.Reminder, tt.row.AiConsentAt, groupID); err != nil {
					t.Fatal(err)
				}
			}
			var lookups atomic.Int32
			var together sync.WaitGroup
			together.Add(tt.calls)
			srv := &Server{DB: pool, EmailOf: func(context.Context, string) (string, error) {
				lookups.Add(1)
				// Every call misses the row before any call inserts it.
				together.Done()
				together.Wait()
				return "learner@example.com", tt.emailErr
			}}

			type result struct {
				resp events.APIGatewayV2HTTPResponse
				err  error
			}
			results := make(chan result, tt.calls)
			for range tt.calls {
				go func() {
					resp, err := srv.Handle(ctx, meRequest(sub))
					results <- result{resp, err}
				}()
			}
			for range tt.calls {
				r := <-results
				if r.err != nil {
					t.Fatalf("Handle returned error %v", r.err)
				}
				if r.resp.StatusCode != tt.wantStatus {
					t.Errorf("status = %d, want %d (body %s)", r.resp.StatusCode, tt.wantStatus, r.resp.Body)
				}
				if got := r.resp.Headers["Content-Type"]; got != "application/json" {
					t.Errorf("Content-Type = %q, want application/json", got)
				}
				if tt.wantBody != "" {
					if r.resp.Body != tt.wantBody {
						t.Errorf("body = %s, want %s", r.resp.Body, tt.wantBody)
					}
					continue
				}
				var me Me
				if err := json.Unmarshal([]byte(r.resp.Body), &me); err != nil {
					t.Fatalf("body %s: %v", r.resp.Body, err)
				}
				if !equalMe(me, want) {
					t.Errorf("me = %+v, want %+v", me, want)
				}
				// The contract: the member is absent without consent.
				if got := strings.Contains(r.resp.Body, `"aiConsentAt"`); got != (want.AiConsentAt != nil) {
					t.Errorf("body %s: aiConsentAt present = %v, want %v", r.resp.Body, got, want.AiConsentAt != nil)
				}
				// The contract: the member is absent without a group.
				if got := strings.Contains(r.resp.Body, `"groupId"`); got != (want.GroupId != nil) {
					t.Errorf("body %s: groupId present = %v, want %v", r.resp.Body, got, want.GroupId != nil)
				}
			}
			if got := lookups.Load(); got != tt.wantLookups {
				t.Errorf("Cognito lookups = %d, want %d", got, tt.wantLookups)
			}
			var rows int
			if err := pool.QueryRow(ctx, "SELECT count(*) FROM users WHERE id = $1", sub).Scan(&rows); err != nil {
				t.Fatal(err)
			}
			if rows != tt.wantRows {
				t.Errorf("rows = %d, want %d", rows, tt.wantRows)
			}
		})
	}

	t.Run("email collision with another user returns 500", func(t *testing.T) {
		ctx := t.Context()
		pool := dbtest.New(t)
		if _, err := db.Migrate(ctx, pool, migrations.FS); err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, "INSERT INTO users (id, email) VALUES ('11111111-1111-4111-8111-111111111111', 'learner@example.com')"); err != nil {
			t.Fatal(err)
		}
		srv := &Server{DB: pool, EmailOf: func(context.Context, string) (string, error) { return "learner@example.com", nil }}
		resp, err := srv.Handle(ctx, meRequest(sub))
		if err != nil {
			t.Fatalf("Handle returned error %v", err)
		}
		if resp.StatusCode != 500 || resp.Body != `{"message":"internal error"}` {
			t.Errorf("response = %d %s, want 500 internal error", resp.StatusCode, resp.Body)
		}
	})
}
