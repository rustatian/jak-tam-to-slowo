package api

import (
	"context"
	"encoding/base64"
	"encoding/json/v2"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/aws/aws-lambda-go/events"
	"github.com/jackc/pgx/v5/pgxpool"
)

const subMarek = "sub-marek"

// raceFixture extends groupFixture by adding Marek to Rodzina so 3-member race cases work.
func raceFixture(t *testing.T) (pool *pgxpool.Pool, srv *Server, rodzina, praca string) {
	t.Helper()
	pool, srv, rodzina, praca = groupFixture(t)
	if _, err := pool.Exec(context.Background(),
		"INSERT INTO users (id, email, display_name, group_id) VALUES ($1, $2, $3, $4)",
		subMarek, "marek@example.com", "Marek", rodzina); err != nil {
		t.Fatal(err)
	}
	return pool, srv, rodzina, praca
}

func raceRequest(routeKey, sub, body string, params map[string]string, rawQuery string) events.APIGatewayV2HTTPRequest {
	req := groupRequest(routeKey, sub, body, params)
	req.RawQueryString = rawQuery
	return req
}

func startRaceOK(t *testing.T, srv *Server, sub, groupID, body string) Race {
	t.Helper()
	resp, err := srv.Handle(context.Background(), groupRequest("POST /v1/groups/{groupId}/races", sub, body, map[string]string{"groupId": groupID}))
	if err != nil {
		t.Fatalf("startRace error: %v", err)
	}
	if resp.StatusCode != 201 {
		t.Fatalf("startRace status = %d, want 201: %s", resp.StatusCode, resp.Body)
	}
	var race Race
	if err := json.Unmarshal([]byte(resp.Body), &race); err != nil {
		t.Fatalf("unmarshal race: %v", err)
	}
	return race
}

func TestStartRace(t *testing.T) {
	tests := []struct {
		name       string
		sub        string
		group      string
		body       string
		openFirst  bool
		otherOpen  bool
		wantStatus int
		wantDir    Direction
		wantTarget int
		wantBody   string
	}{
		{
			name:       "valid ru-pl target 1",
			sub:        subOla,
			group:      "rodzina",
			body:       `{"direction":"ru-pl","target":1}`,
			wantStatus: 201,
			wantDir:    RuPl,
			wantTarget: 1,
		},
		{
			name:       "valid pl-ru target 100",
			sub:        subOla,
			group:      "rodzina",
			body:       `{"direction":"pl-ru","target":100}`,
			wantStatus: 201,
			wantDir:    PlRu,
			wantTarget: 100,
		},
		{
			name:       "open race in another group does not block start",
			sub:        subOla,
			group:      "rodzina",
			body:       `{"direction":"ru-pl","target":10}`,
			otherOpen:  true,
			wantStatus: 201,
			wantDir:    RuPl,
			wantTarget: 10,
		},
		{
			name:       "invalid JSON",
			sub:        subOla,
			group:      "rodzina",
			body:       `{`,
			wantStatus: 400,
			wantBody:   notJSON,
		},
		{
			name:       "missing direction",
			sub:        subOla,
			group:      "rodzina",
			body:       `{"target":10}`,
			wantStatus: 400,
			wantBody:   `{"message":"direction must be ru-pl or pl-ru"}`,
		},
		{
			name:       "invalid direction",
			sub:        subOla,
			group:      "rodzina",
			body:       `{"direction":"en-pl","target":10}`,
			wantStatus: 400,
			wantBody:   `{"message":"direction must be ru-pl or pl-ru"}`,
		},
		{
			name:       "missing target",
			sub:        subOla,
			group:      "rodzina",
			body:       `{"direction":"ru-pl"}`,
			wantStatus: 400,
			wantBody:   `{"message":"target must be a whole number from 1 to 100"}`,
		},
		{
			name:       "target 0",
			sub:        subOla,
			group:      "rodzina",
			body:       `{"direction":"ru-pl","target":0}`,
			wantStatus: 400,
			wantBody:   `{"message":"target must be a whole number from 1 to 100"}`,
		},
		{
			name:       "negative target",
			sub:        subOla,
			group:      "rodzina",
			body:       `{"direction":"ru-pl","target":-5}`,
			wantStatus: 400,
			wantBody:   `{"message":"target must be a whole number from 1 to 100"}`,
		},
		{
			name:       "target 101",
			sub:        subOla,
			group:      "rodzina",
			body:       `{"direction":"ru-pl","target":101}`,
			wantStatus: 400,
			wantBody:   `{"message":"target must be a whole number from 1 to 100"}`,
		},
		{
			name:       "second open race in same group returns 409",
			sub:        subAdam,
			group:      "rodzina",
			body:       `{"direction":"pl-ru","target":20}`,
			openFirst:  true,
			wantStatus: 409,
			wantBody:   `{"message":"a race is already open"}`,
		},
		{
			name:       "member of another group gets 403",
			sub:        subEwa,
			group:      "rodzina",
			body:       `{"direction":"ru-pl","target":10}`,
			wantStatus: 403,
			wantBody:   notMember,
		},
		{
			name:       "user without a group gets 403",
			sub:        subJan,
			group:      "rodzina",
			body:       `{"direction":"ru-pl","target":10}`,
			wantStatus: 403,
			wantBody:   notMember,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, srv, rodzina, praca := raceFixture(t)
			if tt.openFirst {
				startRaceOK(t, srv, subOla, rodzina, `{"direction":"ru-pl","target":10}`)
			}
			if tt.otherOpen {
				startRaceOK(t, srv, subEwa, praca, `{"direction":"ru-pl","target":10}`)
			}
			groupID := rodzina
			if tt.group == "praca" {
				groupID = praca
			}
			resp, err := srv.Handle(context.Background(), groupRequest("POST /v1/groups/{groupId}/races", tt.sub, tt.body, map[string]string{"groupId": groupID}))
			if err != nil {
				t.Fatalf("Handle error: %v", err)
			}
			if resp.StatusCode != tt.wantStatus {
				t.Fatalf("status = %d, want %d: %s", resp.StatusCode, tt.wantStatus, resp.Body)
			}
			if tt.wantBody != "" {
				if resp.Body != tt.wantBody {
					t.Errorf("body = %s, want %s", resp.Body, tt.wantBody)
				}
				return
			}
			var race Race
			if err := json.Unmarshal([]byte(resp.Body), &race); err != nil {
				t.Fatalf("unmarshal: %v", err)
			}
			if race.Id == "" {
				t.Error("race.Id is empty")
			}
			if race.Direction != tt.wantDir {
				t.Errorf("direction = %q, want %q", race.Direction, tt.wantDir)
			}
			if race.Target != tt.wantTarget {
				t.Errorf("target = %d, want %d", race.Target, tt.wantTarget)
			}
			if race.Status != Open {
				t.Errorf("status = %q, want open", race.Status)
			}
			if race.CreatedBy == nil || *race.CreatedBy != tt.sub {
				t.Errorf("createdBy = %v, want %q", race.CreatedBy, tt.sub)
			}
			if race.WinnerId != nil {
				t.Errorf("winnerId = %v, want nil", race.WinnerId)
			}
			if race.StartedAt != nil {
				t.Errorf("startedAt = %v, want nil", race.StartedAt)
			}
			if race.FinishedAt != nil {
				t.Errorf("finishedAt = %v, want nil", race.FinishedAt)
			}
			if race.Version != 0 {
				t.Errorf("version = %d, want 0", race.Version)
			}
			if len(race.Participants) != 1 {
				t.Fatalf("participants len = %d, want 1", len(race.Participants))
			}
			p := race.Participants[0]
			if p.UserId == nil || *p.UserId != tt.sub || p.DisplayName != "Ola" || p.Score != 0 {
				t.Errorf("participant = %+v, want Ola with score 0", p)
			}
		})
	}
}

func TestStartRaceConcurrent(t *testing.T) {
	pool, srv, rodzina, _ := raceFixture(t)
	var wg sync.WaitGroup
	statuses := make([]int, 2)
	subs := []string{subOla, subAdam}
	start := make(chan struct{})
	for i, sub := range subs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			resp, err := srv.Handle(context.Background(), groupRequest(
				"POST /v1/groups/{groupId}/races", sub, `{"direction":"ru-pl","target":10}`,
				map[string]string{"groupId": rodzina},
			))
			if err != nil {
				t.Errorf("Handle(%s) error: %v", sub, err)
				return
			}
			statuses[i] = resp.StatusCode
		}()
	}
	close(start)
	wg.Wait()
	slices.Sort(statuses)
	if !slices.Equal(statuses, []int{201, 409}) {
		t.Fatalf("statuses = %v, want [201 409]", statuses)
	}
	var openCount int
	if err := pool.QueryRow(context.Background(), "SELECT COUNT(*) FROM races WHERE group_id = $1 AND status = 'open'", rodzina).Scan(&openCount); err != nil {
		t.Fatal(err)
	}
	if openCount != 1 {
		t.Errorf("openCount = %d, want 1", openCount)
	}
}

func TestGetCurrentRace(t *testing.T) {
	tests := []struct {
		name       string
		sub        string
		setup      func(t *testing.T, srv *Server, rodzina string) string
		wantStatus int
	}{
		{
			name:       "no open race returns 204",
			sub:        subOla,
			wantStatus: 204,
		},
		{
			name: "open race returns 200",
			sub:  subAdam,
			setup: func(t *testing.T, srv *Server, rodzina string) string {
				return startRaceOK(t, srv, subOla, rodzina, `{"direction":"pl-ru","target":15}`).Id
			},
			wantStatus: 200,
		},
		{
			name: "cancelled race is not current",
			sub:  subOla,
			setup: func(t *testing.T, srv *Server, rodzina string) string {
				r := startRaceOK(t, srv, subOla, rodzina, `{"direction":"ru-pl","target":10}`)
				resp, err := srv.Handle(context.Background(), groupRequest("DELETE /v1/groups/{groupId}/races/{raceId}", subOla, "", map[string]string{"groupId": rodzina, "raceId": r.Id}))
				if err != nil || resp.StatusCode != 204 {
					t.Fatalf("cancel failed: %v %d %s", err, resp.StatusCode, resp.Body)
				}
				return ""
			},
			wantStatus: 204,
		},
		{
			name:       "non-member gets 403",
			sub:        subEwa,
			wantStatus: 403,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, srv, rodzina, _ := raceFixture(t)
			var wantID string
			if tt.setup != nil {
				wantID = tt.setup(t, srv, rodzina)
			}
			resp, err := srv.Handle(context.Background(), groupRequest("GET /v1/groups/{groupId}/races/current", tt.sub, "", map[string]string{"groupId": rodzina}))
			if err != nil {
				t.Fatalf("Handle error: %v", err)
			}
			if resp.StatusCode != tt.wantStatus {
				t.Fatalf("status = %d, want %d: %s", resp.StatusCode, tt.wantStatus, resp.Body)
			}
			if tt.wantStatus == 200 {
				var race Race
				if err := json.Unmarshal([]byte(resp.Body), &race); err != nil {
					t.Fatalf("unmarshal: %v", err)
				}
				if race.Id != wantID {
					t.Errorf("race.Id = %q, want %q", race.Id, wantID)
				}
				if len(race.Participants) != 1 {
					t.Errorf("participants len = %d, want 1", len(race.Participants))
				}
			}
		})
	}
}

func TestJoinRace(t *testing.T) {
	tests := []struct {
		name             string
		sub              string
		setup            func(t *testing.T, pool *pgxpool.Pool, srv *Server, rodzina, praca string) string
		wantStatus       int
		wantParticipants int
		wantStarted      bool
		wantVersion      int
		wantBody         string
	}{
		{
			name: "second member joins open race and starts it",
			sub:  subAdam,
			setup: func(t *testing.T, _ *pgxpool.Pool, srv *Server, rodzina, _ string) string {
				return startRaceOK(t, srv, subOla, rodzina, `{"direction":"ru-pl","target":10}`).Id
			},
			wantStatus:       201,
			wantParticipants: 2,
			wantStarted:      true,
			wantVersion:      1,
		},
		{
			name: "third member joins active race",
			sub:  subMarek,
			setup: func(t *testing.T, _ *pgxpool.Pool, srv *Server, rodzina, _ string) string {
				r := startRaceOK(t, srv, subOla, rodzina, `{"direction":"ru-pl","target":10}`)
				resp, err := srv.Handle(context.Background(), groupRequest("POST /v1/groups/{groupId}/races/{raceId}/participants", subAdam, "", map[string]string{"groupId": rodzina, "raceId": r.Id}))
				if err != nil || resp.StatusCode != 201 {
					t.Fatalf("adam join failed: %v %d %s", err, resp.StatusCode, resp.Body)
				}
				return r.Id
			},
			wantStatus:       201,
			wantParticipants: 3,
			wantStarted:      true,
			wantVersion:      2,
		},
		{
			name: "creator repeat join is idempotent",
			sub:  subOla,
			setup: func(t *testing.T, _ *pgxpool.Pool, srv *Server, rodzina, _ string) string {
				return startRaceOK(t, srv, subOla, rodzina, `{"direction":"ru-pl","target":10}`).Id
			},
			wantStatus:       200,
			wantParticipants: 1,
			wantStarted:      false,
			wantVersion:      0,
		},
		{
			name: "joined member repeat join is idempotent",
			sub:  subAdam,
			setup: func(t *testing.T, _ *pgxpool.Pool, srv *Server, rodzina, _ string) string {
				r := startRaceOK(t, srv, subOla, rodzina, `{"direction":"ru-pl","target":10}`)
				resp, err := srv.Handle(context.Background(), groupRequest("POST /v1/groups/{groupId}/races/{raceId}/participants", subAdam, "", map[string]string{"groupId": rodzina, "raceId": r.Id}))
				if err != nil || resp.StatusCode != 201 {
					t.Fatalf("adam join failed: %v %d %s", err, resp.StatusCode, resp.Body)
				}
				return r.Id
			},
			wantStatus:       200,
			wantParticipants: 2,
			wantStarted:      true,
			wantVersion:      1,
		},
		{
			name: "joining cancelled race returns 409",
			sub:  subAdam,
			setup: func(t *testing.T, _ *pgxpool.Pool, srv *Server, rodzina, _ string) string {
				r := startRaceOK(t, srv, subOla, rodzina, `{"direction":"ru-pl","target":10}`)
				resp, err := srv.Handle(context.Background(), groupRequest("DELETE /v1/groups/{groupId}/races/{raceId}", subOla, "", map[string]string{"groupId": rodzina, "raceId": r.Id}))
				if err != nil || resp.StatusCode != 204 {
					t.Fatalf("cancel failed: %v %d %s", err, resp.StatusCode, resp.Body)
				}
				return r.Id
			},
			wantStatus: 409,
			wantBody:   `{"message":"race is not open"}`,
		},
		{
			name: "joining finished race returns 409",
			sub:  subMarek,
			setup: func(t *testing.T, pool *pgxpool.Pool, srv *Server, rodzina, _ string) string {
				r := startRaceOK(t, srv, subOla, rodzina, `{"direction":"ru-pl","target":10}`)
				if _, err := pool.Exec(context.Background(),
					"UPDATE races SET status = 'finished', open_group_id = NULL, winner_id = $2, started_at = now(), finished_at = now(), version = 2 WHERE id = $1",
					r.Id, subOla); err != nil {
					t.Fatal(err)
				}
				return r.Id
			},
			wantStatus: 409,
			wantBody:   `{"message":"race is not open"}`,
		},
		{
			name: "joining race of another group returns 404",
			sub:  subOla,
			setup: func(t *testing.T, _ *pgxpool.Pool, srv *Server, _, praca string) string {
				return startRaceOK(t, srv, subEwa, praca, `{"direction":"ru-pl","target":10}`).Id
			},
			wantStatus: 404,
			wantBody:   `{"message":"race not found"}`,
		},
		{
			name: "unknown race UUID returns 404",
			sub:  subOla,
			setup: func(t *testing.T, _ *pgxpool.Pool, _ *Server, _, _ string) string {
				return "00000000-0000-0000-0000-000000000001"
			},
			wantStatus: 404,
			wantBody:   `{"message":"race not found"}`,
		},
		{
			name: "invalid race UUID returns 404",
			sub:  subOla,
			setup: func(t *testing.T, _ *pgxpool.Pool, _ *Server, _, _ string) string {
				return "not-a-uuid"
			},
			wantStatus: 404,
			wantBody:   `{"message":"race not found"}`,
		},
		{
			name: "non-member gets 403",
			sub:  subEwa,
			setup: func(t *testing.T, _ *pgxpool.Pool, srv *Server, rodzina, _ string) string {
				return startRaceOK(t, srv, subOla, rodzina, `{"direction":"ru-pl","target":10}`).Id
			},
			wantStatus: 403,
			wantBody:   notMember,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			pool, srv, rodzina, praca := raceFixture(t)
			raceID := tt.setup(t, pool, srv, rodzina, praca)
			resp, err := srv.Handle(context.Background(), groupRequest("POST /v1/groups/{groupId}/races/{raceId}/participants", tt.sub, "", map[string]string{"groupId": rodzina, "raceId": raceID}))
			if err != nil {
				t.Fatalf("Handle error: %v", err)
			}
			if resp.StatusCode != tt.wantStatus {
				t.Fatalf("status = %d, want %d: %s", resp.StatusCode, tt.wantStatus, resp.Body)
			}
			if tt.wantBody != "" {
				if resp.Body != tt.wantBody {
					t.Errorf("body = %s, want %s", resp.Body, tt.wantBody)
				}
				return
			}
			var race Race
			if err := json.Unmarshal([]byte(resp.Body), &race); err != nil {
				t.Fatalf("unmarshal: %v", err)
			}
			if len(race.Participants) != tt.wantParticipants {
				t.Errorf("participants len = %d, want %d", len(race.Participants), tt.wantParticipants)
			}
			if (race.StartedAt != nil) != tt.wantStarted {
				t.Errorf("startedAt = %v, wantStarted = %v", race.StartedAt, tt.wantStarted)
			}
			if race.Version != tt.wantVersion {
				t.Errorf("version = %d, want %d", race.Version, tt.wantVersion)
			}
		})
	}
}

func TestCancelRace(t *testing.T) {
	tests := []struct {
		name       string
		sub        string
		setup      func(t *testing.T, pool *pgxpool.Pool, srv *Server, rodzina, praca string) string
		wantStatus int
		wantBody   string
	}{
		{
			name: "creator cancels waiting race",
			sub:  subOla,
			setup: func(t *testing.T, _ *pgxpool.Pool, srv *Server, rodzina, _ string) string {
				return startRaceOK(t, srv, subOla, rodzina, `{"direction":"ru-pl","target":10}`).Id
			},
			wantStatus: 204,
		},
		{
			name: "joined participant cancels active race",
			sub:  subAdam,
			setup: func(t *testing.T, _ *pgxpool.Pool, srv *Server, rodzina, _ string) string {
				r := startRaceOK(t, srv, subOla, rodzina, `{"direction":"ru-pl","target":10}`)
				resp, err := srv.Handle(context.Background(), groupRequest("POST /v1/groups/{groupId}/races/{raceId}/participants", subAdam, "", map[string]string{"groupId": rodzina, "raceId": r.Id}))
				if err != nil || resp.StatusCode != 201 {
					t.Fatalf("join failed: %v %d %s", err, resp.StatusCode, resp.Body)
				}
				return r.Id
			},
			wantStatus: 204,
		},
		{
			name: "non-participant member of the group gets 403",
			sub:  subAdam,
			setup: func(t *testing.T, _ *pgxpool.Pool, srv *Server, rodzina, _ string) string {
				return startRaceOK(t, srv, subOla, rodzina, `{"direction":"ru-pl","target":10}`).Id
			},
			wantStatus: 403,
			wantBody:   `{"message":"only a participant can cancel the race"}`,
		},
		{
			name: "non-participant member gets 403 even on cancelled race",
			sub:  subAdam,
			setup: func(t *testing.T, _ *pgxpool.Pool, srv *Server, rodzina, _ string) string {
				r := startRaceOK(t, srv, subOla, rodzina, `{"direction":"ru-pl","target":10}`)
				resp, err := srv.Handle(context.Background(), groupRequest("DELETE /v1/groups/{groupId}/races/{raceId}", subOla, "", map[string]string{"groupId": rodzina, "raceId": r.Id}))
				if err != nil || resp.StatusCode != 204 {
					t.Fatalf("cancel failed: %v %d %s", err, resp.StatusCode, resp.Body)
				}
				return r.Id
			},
			wantStatus: 403,
			wantBody:   `{"message":"only a participant can cancel the race"}`,
		},
		{
			name: "participant repeats cancel returns 409",
			sub:  subOla,
			setup: func(t *testing.T, _ *pgxpool.Pool, srv *Server, rodzina, _ string) string {
				r := startRaceOK(t, srv, subOla, rodzina, `{"direction":"ru-pl","target":10}`)
				resp, err := srv.Handle(context.Background(), groupRequest("DELETE /v1/groups/{groupId}/races/{raceId}", subOla, "", map[string]string{"groupId": rodzina, "raceId": r.Id}))
				if err != nil || resp.StatusCode != 204 {
					t.Fatalf("cancel failed: %v %d %s", err, resp.StatusCode, resp.Body)
				}
				return r.Id
			},
			wantStatus: 409,
			wantBody:   `{"message":"race is not open"}`,
		},
		{
			name: "participant cancels finished race returns 409",
			sub:  subOla,
			setup: func(t *testing.T, pool *pgxpool.Pool, srv *Server, rodzina, _ string) string {
				r := startRaceOK(t, srv, subOla, rodzina, `{"direction":"ru-pl","target":10}`)
				if _, err := pool.Exec(context.Background(),
					"UPDATE races SET status = 'finished', open_group_id = NULL, winner_id = $2, started_at = now(), finished_at = now(), version = 2 WHERE id = $1",
					r.Id, subOla); err != nil {
					t.Fatal(err)
				}
				return r.Id
			},
			wantStatus: 409,
			wantBody:   `{"message":"race is not open"}`,
		},
		{
			name: "race from another group returns 404",
			sub:  subOla,
			setup: func(t *testing.T, _ *pgxpool.Pool, srv *Server, _, praca string) string {
				return startRaceOK(t, srv, subEwa, praca, `{"direction":"ru-pl","target":10}`).Id
			},
			wantStatus: 404,
			wantBody:   `{"message":"race not found"}`,
		},
		{
			name: "unknown race UUID returns 404",
			sub:  subOla,
			setup: func(t *testing.T, _ *pgxpool.Pool, _ *Server, _, _ string) string {
				return "00000000-0000-0000-0000-000000000002"
			},
			wantStatus: 404,
			wantBody:   `{"message":"race not found"}`,
		},
		{
			name: "invalid race UUID returns 404",
			sub:  subOla,
			setup: func(t *testing.T, _ *pgxpool.Pool, _ *Server, _, _ string) string {
				return "bad-id"
			},
			wantStatus: 404,
			wantBody:   `{"message":"race not found"}`,
		},
		{
			name: "non-member gets 403",
			sub:  subEwa,
			setup: func(t *testing.T, _ *pgxpool.Pool, srv *Server, rodzina, _ string) string {
				return startRaceOK(t, srv, subOla, rodzina, `{"direction":"ru-pl","target":10}`).Id
			},
			wantStatus: 403,
			wantBody:   notMember,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			pool, srv, rodzina, praca := raceFixture(t)
			raceID := tt.setup(t, pool, srv, rodzina, praca)
			resp, err := srv.Handle(context.Background(), groupRequest("DELETE /v1/groups/{groupId}/races/{raceId}", tt.sub, "", map[string]string{"groupId": rodzina, "raceId": raceID}))
			if err != nil {
				t.Fatalf("Handle error: %v", err)
			}
			if resp.StatusCode != tt.wantStatus {
				t.Fatalf("status = %d, want %d: %s", resp.StatusCode, tt.wantStatus, resp.Body)
			}
			if tt.wantBody != "" && resp.Body != tt.wantBody {
				t.Errorf("body = %s, want %s", resp.Body, tt.wantBody)
			}
			if tt.wantStatus == 204 {
				// Starting a new race in the same group succeeds immediately after cancel.
				next := startRaceOK(t, srv, subOla, rodzina, `{"direction":"pl-ru","target":5}`)
				if next.Id == raceID {
					t.Error("expected a new race ID after cancel")
				}
			}
		})
	}
}

func TestListRaces(t *testing.T) {
	t.Run("empty list returns empty JSON array", func(t *testing.T) {
		_, srv, rodzina, _ := raceFixture(t)
		resp, err := srv.Handle(context.Background(), raceRequest("GET /v1/groups/{groupId}/races", subOla, "", map[string]string{"groupId": rodzina}, ""))
		if err != nil {
			t.Fatalf("Handle error: %v", err)
		}
		if resp.StatusCode != 200 {
			t.Fatalf("status = %d, want 200: %s", resp.StatusCode, resp.Body)
		}
		if resp.Body != `{"races":[]}` {
			t.Errorf("body = %s, want {\"races\":[]}", resp.Body)
		}
	})

	t.Run("query validation and auth", func(t *testing.T) {
		badAfter := base64.RawURLEncoding.EncodeToString([]byte(`{"finishedAt":"2026-11-29T10:00:00Z","id":"not-a-uuid"}`))
		missingTime := base64.RawURLEncoding.EncodeToString([]byte(`{"id":"00000000-0000-0000-0000-000000000001"}`))
		tests := []struct {
			name       string
			sub        string
			rawQuery   string
			wantStatus int
			wantBody   string
		}{
			{name: "limit 0", sub: subOla, rawQuery: "limit=0", wantStatus: 400, wantBody: `{"message":"limit must be a whole number from 1 to 100"}`},
			{name: "limit 101", sub: subOla, rawQuery: "limit=101", wantStatus: 400, wantBody: `{"message":"limit must be a whole number from 1 to 100"}`},
			{name: "limit non-integer", sub: subOla, rawQuery: "limit=abc", wantStatus: 400, wantBody: `{"message":"limit must be a whole number from 1 to 100"}`},
			{name: "after invalid base64", sub: subOla, rawQuery: "after=!!!", wantStatus: 400, wantBody: `{"message":"invalid after"}`},
			{name: "after invalid JSON", sub: subOla, rawQuery: "after=" + base64.RawURLEncoding.EncodeToString([]byte(`{`)), wantStatus: 400, wantBody: `{"message":"invalid after"}`},
			{name: "after missing finishedAt", sub: subOla, rawQuery: "after=" + missingTime, wantStatus: 400, wantBody: `{"message":"invalid after"}`},
			{name: "after non-UUID id", sub: subOla, rawQuery: "after=" + badAfter, wantStatus: 400, wantBody: `{"message":"invalid after"}`},
			{name: "non-member gets 403", sub: subEwa, rawQuery: "", wantStatus: 403, wantBody: notMember},
		}
		_, srv, rodzina, _ := raceFixture(t)
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				resp, err := srv.Handle(context.Background(), raceRequest("GET /v1/groups/{groupId}/races", tt.sub, "", map[string]string{"groupId": rodzina}, tt.rawQuery))
				if err != nil {
					t.Fatalf("Handle error: %v", err)
				}
				if resp.StatusCode != tt.wantStatus {
					t.Fatalf("status = %d, want %d: %s", resp.StatusCode, tt.wantStatus, resp.Body)
				}
				if resp.Body != tt.wantBody {
					t.Errorf("body = %s, want %s", resp.Body, tt.wantBody)
				}
			})
		}
	})

	t.Run("order, pagination, participant sort, and deleted user fallback", func(t *testing.T) {
		pool, srv, rodzina, praca := raceFixture(t)
		ctx := context.Background()
		t1 := time.Date(2026, 11, 20, 10, 0, 0, 0, time.UTC)
		t2 := time.Date(2026, 11, 21, 10, 0, 0, 0, time.UTC)
		t3 := time.Date(2026, 11, 22, 10, 0, 0, 0, time.UTC)

		insertPast := func(groupID, id, status string, createdBy, winnerID *string, finishedAt time.Time) {
			if _, err := pool.Exec(ctx,
				"INSERT INTO races (group_id, id, open_group_id, direction, target, status, created_by, winner_id, created_at, started_at, finished_at, version) "+
					"VALUES ($1, $2, NULL, 'ru-pl', 10, $3, $4, $5, $6, $6, $6, 3)",
				groupID, id, status, createdBy, winnerID, finishedAt); err != nil {
				t.Fatal(err)
			}
		}
		ola := subOla
		adam := subAdam
		idOld := "00000000-0000-0000-0000-000000000010"
		idTieLow := "00000000-0000-0000-0000-000000000020"
		idTieHigh := "00000000-0000-0000-0000-000000000021"
		idNewest := "00000000-0000-0000-0000-000000000030"
		idOther := "00000000-0000-0000-0000-000000000040"

		insertPast(rodzina, idOld, "cancelled", nil, nil, t1)
		insertPast(rodzina, idTieLow, "finished", &ola, &ola, t2)
		insertPast(rodzina, idTieHigh, "finished", &adam, &adam, t2)
		insertPast(rodzina, idNewest, "finished", &ola, &adam, t3)
		insertPast(praca, idOther, "finished", nil, nil, t3)
		// Also create an open race in rodzina: must be excluded from past races.
		startRaceOK(t, srv, subOla, rodzina, `{"direction":"ru-pl","target":10}`)

		// Add participants to idNewest: Adam (score 10), Ola (score 7), deleted user (score 7, joined earlier).
		if _, err := pool.Exec(ctx,
			"INSERT INTO race_participants (race_id, user_id, score, joined_at) VALUES "+
				"($1, $2, 7, $4), ($1, $3, 10, $5), ($1, NULL, 7, $6)",
			idNewest, subOla, subAdam, t3.Add(2*time.Minute), t3.Add(3*time.Minute), t3.Add(time.Minute)); err != nil {
			t.Fatal(err)
		}

		// Paginate with limit=2 across all 4 past races.
		var gotIDs []string
		var all []Race
		after := ""
		for page := 0; page < 5; page++ {
			q := "limit=2"
			if after != "" {
				q += "&after=" + after
			}
			resp, err := srv.Handle(ctx, raceRequest("GET /v1/groups/{groupId}/races", subOla, "", map[string]string{"groupId": rodzina}, q))
			if err != nil {
				t.Fatalf("page %d error: %v", page, err)
			}
			if resp.StatusCode != 200 {
				t.Fatalf("page %d status = %d: %s", page, resp.StatusCode, resp.Body)
			}
			var out Races
			if err := json.Unmarshal([]byte(resp.Body), &out); err != nil {
				t.Fatalf("unmarshal page %d: %v", page, err)
			}
			for _, r := range out.Races {
				gotIDs = append(gotIDs, r.Id)
				all = append(all, r)
			}
			if out.Next == nil {
				break
			}
			after = *out.Next
		}

		wantIDs := []string{idNewest, idTieHigh, idTieLow, idOld}
		if !slices.Equal(gotIDs, wantIDs) {
			t.Fatalf("gotIDs = %v, want %v", gotIDs, wantIDs)
		}

		newest := all[0]
		if len(newest.Participants) != 3 {
			t.Fatalf("newest participants len = %d, want 3", len(newest.Participants))
		}
		if newest.Participants[0].DisplayName != "Adam" || newest.Participants[0].Score != 10 {
			t.Errorf("participant[0] = %+v, want Adam score 10", newest.Participants[0])
		}
		if newest.Participants[1].DisplayName != "Usunięte konto" || newest.Participants[1].UserId != nil || newest.Participants[1].Score != 7 {
			t.Errorf("participant[1] = %+v, want Usunięte konto (nil userId) score 7", newest.Participants[1])
		}
		if newest.Participants[2].DisplayName != "Ola" || newest.Participants[2].Score != 7 {
			t.Errorf("participant[2] = %+v, want Ola score 7", newest.Participants[2])
		}

		oldest := all[3]
		if oldest.CreatedBy != nil || oldest.WinnerId != nil || oldest.Status != Cancelled {
			t.Errorf("oldest = %+v, want cancelled with nil createdBy and winnerId", oldest)
		}
	})
}

func TestJoinRacePreservesStartedAt(t *testing.T) {
	_, srv, rodzina, _ := raceFixture(t)
	ctx := context.Background()
	r := startRaceOK(t, srv, subOla, rodzina, `{"direction":"ru-pl","target":10}`)

	resp2, err := srv.Handle(ctx, groupRequest("POST /v1/groups/{groupId}/races/{raceId}/participants", subAdam, "", map[string]string{"groupId": rodzina, "raceId": r.Id}))
	if err != nil || resp2.StatusCode != 201 {
		t.Fatalf("second join failed: %v %d %s", err, resp2.StatusCode, resp2.Body)
	}
	var after2 Race
	if err := json.Unmarshal([]byte(resp2.Body), &after2); err != nil {
		t.Fatalf("unmarshal after2: %v", err)
	}
	if after2.StartedAt == nil {
		t.Fatal("startedAt is nil after second join")
	}

	time.Sleep(5 * time.Millisecond)

	resp3, err := srv.Handle(ctx, groupRequest("POST /v1/groups/{groupId}/races/{raceId}/participants", subMarek, "", map[string]string{"groupId": rodzina, "raceId": r.Id}))
	if err != nil || resp3.StatusCode != 201 {
		t.Fatalf("third join failed: %v %d %s", err, resp3.StatusCode, resp3.Body)
	}
	var after3 Race
	if err := json.Unmarshal([]byte(resp3.Body), &after3); err != nil {
		t.Fatalf("unmarshal after3: %v", err)
	}
	if after3.StartedAt == nil || !after3.StartedAt.Equal(*after2.StartedAt) {
		t.Errorf("startedAt changed on third join: got %v, want %v", after3.StartedAt, after2.StartedAt)
	}
}

func TestJoinAndCancelRaceConcurrent(t *testing.T) {
	pool, srv, rodzina, _ := raceFixture(t)
	ctx := context.Background()
	r := startRaceOK(t, srv, subOla, rodzina, `{"direction":"ru-pl","target":10}`)

	var wg sync.WaitGroup
	var joinStatus, cancelStatus int
	start := make(chan struct{})

	wg.Add(2)
	go func() {
		defer wg.Done()
		<-start
		resp, err := srv.Handle(ctx, groupRequest("POST /v1/groups/{groupId}/races/{raceId}/participants", subAdam, "", map[string]string{"groupId": rodzina, "raceId": r.Id}))
		if err != nil {
			t.Errorf("join error: %v", err)
			return
		}
		joinStatus = resp.StatusCode
	}()
	go func() {
		defer wg.Done()
		<-start
		resp, err := srv.Handle(ctx, groupRequest("DELETE /v1/groups/{groupId}/races/{raceId}", subOla, "", map[string]string{"groupId": rodzina, "raceId": r.Id}))
		if err != nil {
			t.Errorf("cancel error: %v", err)
			return
		}
		cancelStatus = resp.StatusCode
	}()
	close(start)
	wg.Wait()

	if cancelStatus != 204 {
		t.Fatalf("cancelStatus = %d, want 204", cancelStatus)
	}
	if joinStatus != 201 && joinStatus != 409 {
		t.Fatalf("joinStatus = %d, want 201 or 409", joinStatus)
	}
	var count int
	if err := pool.QueryRow(ctx, "SELECT COUNT(*) FROM race_participants WHERE race_id = $1", r.Id).Scan(&count); err != nil {
		t.Fatal(err)
	}
	wantCount := 1
	if joinStatus == 201 {
		wantCount = 2
	}
	if count != wantCount {
		t.Errorf("participant count = %d, want %d (joinStatus=%d)", count, wantCount, joinStatus)
	}
}
