package api

import (
	"context"
	"encoding/json/v2"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/rustatian/jak-tam-to-slowo/backend/internal/db"
	"github.com/rustatian/jak-tam-to-slowo/backend/internal/dbtest"
	"github.com/rustatian/jak-tam-to-slowo/backend/migrations"
)

func TestPatchMe(t *testing.T) {
	const sub = "6c8f2a4e-1d3b-4f5a-9e7c-2b1a0d9e8f7a"
	start := Me{Id: sub, Email: "old@example.com", DisplayName: "", Direction: RuPl}
	with := func(change func(*Me)) Me {
		me := start
		change(&me)
		return me
	}
	const nameRule = `{"message":"displayName must have 1 to 40 characters"}`
	tests := []struct {
		name       string
		noAuth     bool
		body       string
		wantStatus int
		wantBody   string
		wantMe     Me
	}{
		{name: "sets the display name, trimmed", body: `{"displayName":"  Ola  "}`, wantStatus: 200, wantMe: with(func(m *Me) { m.DisplayName = "Ola" })},
		{name: "sets direction and reminder", body: `{"direction":"pl-ru","reminder":true}`, wantStatus: 200, wantMe: with(func(m *Me) { m.Direction = PlRu; m.Reminder = true })},
		{name: "an empty body changes nothing", body: `{}`, wantStatus: 200, wantMe: start},
		{name: "40 letters with diacritics pass", body: `{"displayName":"` + strings.Repeat("ż", 40) + `"}`, wantStatus: 200, wantMe: with(func(m *Me) { m.DisplayName = strings.Repeat("ż", 40) })},
		{name: "41 letters are rejected", body: `{"displayName":"` + strings.Repeat("ż", 41) + `"}`, wantStatus: 400, wantBody: nameRule, wantMe: start},
		{name: "a blank display name is rejected", body: `{"displayName":"   "}`, wantStatus: 400, wantBody: nameRule, wantMe: start},
		{name: "a display name with a line break is rejected", body: `{"displayName":"Ola\nKliknij tu"}`, wantStatus: 400, wantBody: nameRule, wantMe: start},
		{name: "a display name with a line separator is rejected", body: `{"displayName":"Ola\u2028Kliknij tu"}`, wantStatus: 400, wantBody: nameRule, wantMe: start},
		{name: "a display name with a paragraph separator is rejected", body: `{"displayName":"Ola\u2029Kliknij tu"}`, wantStatus: 400, wantBody: nameRule, wantMe: start},
		{name: "a display name with a right-to-left override is rejected", body: `{"displayName":"Ola\u202eKliknij tu"}`, wantStatus: 400, wantBody: nameRule, wantMe: start},
		{name: "a display name with a joined emoji passes", body: `{"displayName":"Ola \ud83d\udc69\u200d\ud83d\udcbb"}`, wantStatus: 200, wantMe: with(func(m *Me) { m.DisplayName = "Ola \U0001F469\u200D\U0001F4BB" })},
		{name: "an unknown direction is rejected", body: `{"direction":"pl-de"}`, wantStatus: 400, wantBody: `{"message":"direction must be ru-pl or pl-ru"}`, wantMe: start},
		{name: "a body that is not JSON is rejected", body: `{"displayName":`, wantStatus: 400, wantBody: `{"message":"invalid JSON body"}`, wantMe: start},
		{name: "a member name in another case is not that member", body: `{"DisplayName":"Ola"}`, wantStatus: 200, wantMe: start},
		{name: "a duplicate member is rejected", body: `{"reminder":true,"reminder":false}`, wantStatus: 400, wantBody: `{"message":"invalid JSON body"}`, wantMe: start},
		{name: "missing session is rejected", noAuth: true, body: `{"reminder":true}`, wantStatus: 401, wantBody: `{"message":"unauthorized"}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.Background()
			pool := dbtest.New(t)
			if _, err := db.Migrate(ctx, pool, migrations.FS); err != nil {
				t.Fatal(err)
			}
			callerSub := sub
			if tt.noAuth {
				callerSub = ""
			} else {
				if _, err := pool.Exec(ctx, "INSERT INTO users (id, email, password_hash) VALUES ($1, $2, 'test-hash')", start.Id, start.Email); err != nil {
					t.Fatal(err)
				}
				insertTestSession(t, pool, sub)
			}
			srv := &Server{DB: pool}

			resp := callHandler(srv, http.MethodPatch, "/v1/me", callerSub, tt.body)
			if resp.StatusCode != tt.wantStatus {
				t.Errorf("status = %d, want %d (body %s)", resp.StatusCode, tt.wantStatus, resp.Body)
			}
			if tt.wantBody != "" {
				if resp.Body != tt.wantBody {
					t.Errorf("body = %s, want %s", resp.Body, tt.wantBody)
				}
			} else {
				var me Me
				if err := json.Unmarshal([]byte(resp.Body), &me); err != nil {
					t.Fatalf("body %s: %v", resp.Body, err)
				}
				if !equalMe(me, tt.wantMe) {
					t.Errorf("response = %+v, want %+v", me, tt.wantMe)
				}
			}
			if tt.noAuth {
				return
			}
			row, _, err := readUser(ctx, pool, sub)
			if err != nil {
				t.Fatal(err)
			}
			if !equalMe(row, tt.wantMe) {
				t.Errorf("row = %+v, want %+v", row, tt.wantMe)
			}
		})
	}
}

func TestConsent(t *testing.T) {
	const sub = "6c8f2a4e-1d3b-4f5a-9e7c-2b1a0d9e8f7a"
	type step struct {
		method     string
		wantStatus int
	}
	give := step{http.MethodPut, 204}
	withdraw := step{http.MethodDelete, 204}
	get := step{http.MethodGet, 200}
	tests := []struct {
		name        string
		steps       []step
		wantConsent bool
		keepsFirst  bool
		wantEmail   string
	}{
		{name: "giving consent stores the time", steps: []step{give}, wantConsent: true, wantEmail: "old@example.com"},
		{name: "giving consent again keeps the first time", steps: []step{give, give}, wantConsent: true, keepsFirst: true, wantEmail: "old@example.com"},
		{name: "withdrawing clears the time", steps: []step{give, withdraw}, wantConsent: false, wantEmail: "old@example.com"},
		{name: "withdrawing without consent", steps: []step{withdraw}, wantConsent: false, wantEmail: "old@example.com"},
		{name: "GET shows the consent", steps: []step{give, get}, wantConsent: true, wantEmail: "old@example.com"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.Background()
			pool := dbtest.New(t)
			if _, err := db.Migrate(ctx, pool, migrations.FS); err != nil {
				t.Fatal(err)
			}
			if _, err := pool.Exec(ctx, "INSERT INTO users (id, email, password_hash) VALUES ($1, $2, 'test-hash')", sub, "old@example.com"); err != nil {
				t.Fatal(err)
			}
			insertTestSession(t, pool, sub)
			srv := &Server{DB: pool}

			var firstConsent *time.Time
			for i, st := range tt.steps {
				path := "/v1/me/ai-consent"
				if st.method == http.MethodGet {
					path = "/v1/me"
				}
				resp := callHandler(srv, st.method, path, sub, "")
				if resp.StatusCode != st.wantStatus {
					t.Fatalf("step %d %s %s: status = %d, want %d (body %s)", i, st.method, path, resp.StatusCode, st.wantStatus, resp.Body)
				}
				row, _, err := readUser(ctx, pool, sub)
				if err != nil {
					t.Fatal(err)
				}
				switch {
				case st.wantStatus == 204 && resp.Body != "":
					t.Errorf("step %d %s: body = %s, want none", i, st.method, resp.Body)
				case st.method == http.MethodGet:
					var me Me
					if err := json.Unmarshal([]byte(resp.Body), &me); err != nil {
						t.Fatalf("body %s: %v", resp.Body, err)
					}
					if !equalMe(me, row) {
						t.Errorf("GET = %+v, want the row %+v", me, row)
					}
				}
				if i == 0 {
					firstConsent = row.AiConsentAt
				}
			}

			row, _, err := readUser(ctx, pool, sub)
			if err != nil {
				t.Fatal(err)
			}
			if got := row.AiConsentAt != nil; got != tt.wantConsent {
				t.Errorf("consent stored = %v, want %v", got, tt.wantConsent)
			}
			if tt.keepsFirst && (firstConsent == nil || row.AiConsentAt == nil || !row.AiConsentAt.Equal(*firstConsent)) {
				t.Errorf("consent time = %v, want the first time %v", row.AiConsentAt, firstConsent)
			}
			if row.Email != tt.wantEmail {
				t.Errorf("email = %q, want %q", row.Email, tt.wantEmail)
			}
		})
	}
}
