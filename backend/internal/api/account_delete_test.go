package api

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/aws/aws-lambda-go/events"
	"github.com/jackc/pgx/v5/pgxpool"
)

func countQuery(t *testing.T, pool *pgxpool.Pool, query string, args ...any) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(context.Background(), query, args...).Scan(&n); err != nil {
		t.Fatalf("%s: %v", query, err)
	}
	return n
}

func deleteMeReq(sub string) events.APIGatewayV2HTTPRequest {
	return apiRequest("DELETE /v1/me", sub, "")
}

func TestDeleteMeWithRemainingMember(t *testing.T) {
	pool, srv, rodzina, _ := raceFixture(t)
	srv.deleteBatchSize = 2
	ctx := context.Background()

	// Create 5 translation cards, reviews, progress, jobs, an invitation, and a finished race won by Ola.
	cards := make([]string, 5)
	for i := range cards {
		cards[i] = insertTranslationCard(t, pool, rodzina, fmt.Sprintf("slowo%d", i), fmt.Sprintf("слово%d", i), false, time.Now().Add(time.Duration(i)*time.Second))
	}
	race := startRaceOK(t, srv, subOla, rodzina, `{"direction":"ru-pl","target":3}`)
	joinRaceOK(t, srv, subAdam, rodzina, race.Id)

	// Ola answers 3 cards correctly to win the race (creates 3 reviews, 3 progress rows, 3 race_events).
	for i := range 3 {
		body := fmt.Sprintf(`{"attemptId":"00000000-0000-0000-0000-00000000050%d","cardId":%q,"progressVersion":0,"direction":"ru-pl","answer":"slowo%d","raceId":%q}`, i, cards[i], i, race.Id)
		resp, err := srv.Handle(ctx, groupRequest("POST /v1/groups/{groupId}/reviews", subOla, body, map[string]string{"groupId": rodzina}))
		if err != nil || resp.StatusCode != 201 {
			t.Fatalf("review %d failed: %v %d %s", i, err, resp.StatusCode, resp.Body)
		}
	}
	// Adam also has progress on card 0; it must survive Ola deleting her account.
	adamReview := fmt.Sprintf(`{"attemptId":"00000000-0000-0000-0000-000000000599","cardId":%q,"progressVersion":0,"direction":"ru-pl","answer":"slowo0"}`, cards[0])
	if resp, err := srv.Handle(ctx, groupRequest("POST /v1/groups/{groupId}/reviews", subAdam, adamReview, map[string]string{"groupId": rodzina})); err != nil || resp.StatusCode != 201 {
		t.Fatalf("adam review failed: %v %d %s", err, resp.StatusCode, resp.Body)
	}
	// Insert 3 jobs and 1 invitation created by Ola.
	for i := range 3 {
		if _, err := pool.Exec(ctx, "INSERT INTO jobs (user_id, kind, status, input) VALUES ($1, 'draft', 'done', '{}')", subOla); err != nil {
			t.Fatalf("insert job %d: %v", i, err)
		}
	}
	if _, err := pool.Exec(ctx, "INSERT INTO invitations (group_id, email, token_hash, invited_by, expires_at) VALUES ($1, 'new@example.com', 'hash1', $2, now() + interval '1 day')", rodzina, subOla); err != nil {
		t.Fatalf("insert invitation: %v", err)
	}
	// Insert 3 devices for Ola (more than batch size 2) and 1 device for Adam.
	for i := range 3 {
		if _, err := pool.Exec(ctx, "INSERT INTO devices (token, user_id, environment) VALUES ($1, $2, 'production')", fmt.Sprintf("%064x", i+1), subOla); err != nil {
			t.Fatalf("insert ola device %d: %v", i, err)
		}
	}
	if _, err := pool.Exec(ctx, "INSERT INTO devices (token, user_id, environment) VALUES ($1, $2, 'production')", fmt.Sprintf("%064x", 99), subAdam); err != nil {
		t.Fatalf("insert adam device: %v", err)
	}

	resp, err := srv.Handle(ctx, deleteMeReq(subOla))
	if err != nil || resp.StatusCode != http.StatusNoContent {
		t.Fatalf("DELETE /v1/me = %v %d %s, want 204", err, resp.StatusCode, resp.Body)
	}

	// Ola's owned rows are gone.
	if n := countQuery(t, pool, "SELECT COUNT(*) FROM users WHERE id = $1", subOla); n != 0 {
		t.Errorf("users count for Ola = %d, want 0", n)
	}
	if n := countQuery(t, pool, "SELECT COUNT(*) FROM card_progress WHERE user_id = $1", subOla); n != 0 {
		t.Errorf("card_progress count for Ola = %d, want 0", n)
	}
	if n := countQuery(t, pool, "SELECT COUNT(*) FROM reviews WHERE user_id = $1", subOla); n != 0 {
		t.Errorf("reviews count for Ola = %d, want 0", n)
	}
	if n := countQuery(t, pool, "SELECT COUNT(*) FROM jobs WHERE user_id = $1", subOla); n != 0 {
		t.Errorf("jobs count for Ola = %d, want 0", n)
	}
	if n := countQuery(t, pool, "SELECT COUNT(*) FROM devices WHERE user_id = $1", subOla); n != 0 {
		t.Errorf("devices count for Ola = %d, want 0", n)
	}
	if n := countQuery(t, pool, "SELECT COUNT(*) FROM devices WHERE user_id = $1", subAdam); n != 1 {
		t.Errorf("devices count for Adam = %d, want 1", n)
	}

	// Group, cards, Adam's progress, invitation (with NULL invited_by), and past race (with NULL user link) survive.
	if n := countQuery(t, pool, "SELECT COUNT(*) FROM groups WHERE id = $1", rodzina); n != 1 {
		t.Errorf("group count = %d, want 1", n)
	}
	if n := countQuery(t, pool, "SELECT COUNT(*) FROM cards WHERE group_id = $1", rodzina); n != 5 {
		t.Errorf("cards count = %d, want 5", n)
	}
	if n := countQuery(t, pool, "SELECT COUNT(*) FROM card_progress WHERE user_id = $1", subAdam); n != 1 {
		t.Errorf("Adam progress count = %d, want 1", n)
	}
	if n := countQuery(t, pool, "SELECT COUNT(*) FROM invitations WHERE group_id = $1 AND invited_by IS NULL", rodzina); n != 1 {
		t.Errorf("unlinked invitation count = %d, want 1", n)
	}
	if n := countQuery(t, pool, "SELECT COUNT(*) FROM race_events WHERE race_id = $1 AND user_id IS NULL", race.Id); n != 3 {
		t.Errorf("unlinked race_events count = %d, want 3", n)
	}

	// Adam sees the past race with "Usunięte konto" and nil winnerId/createdBy.
	listResp, err := srv.Handle(ctx, groupRequest("GET /v1/groups/{groupId}/races", subAdam, "", map[string]string{"groupId": rodzina}))
	if err != nil || listResp.StatusCode != 200 {
		t.Fatalf("listRaces = %v %d %s", err, listResp.StatusCode, listResp.Body)
	}
	var listed Races
	if err := json.Unmarshal([]byte(listResp.Body), &listed); err != nil {
		t.Fatal(err)
	}
	if len(listed.Races) != 1 {
		t.Fatalf("listed races = %d, want 1", len(listed.Races))
	}
	past := listed.Races[0]
	if past.CreatedBy != nil || past.WinnerId != nil {
		t.Errorf("past createdBy=%v winnerId=%v, want nil", past.CreatedBy, past.WinnerId)
	}
	if len(past.Participants) != 2 || past.Participants[0].DisplayName != "Usunięte konto" || past.Participants[0].UserId != nil {
		t.Errorf("past participants = %+v, want deleted account first", past.Participants)
	}

	// Repeating DELETE /v1/me is idempotent and returns 204.
	resp2, err := srv.Handle(ctx, deleteMeReq(subOla))
	if err != nil || resp2.StatusCode != http.StatusNoContent {
		t.Fatalf("second DELETE /v1/me = %v %d %s, want 204", err, resp2.StatusCode, resp2.Body)
	}
}

func TestDeleteMeAsLastMemberDeletesGroupInBatches(t *testing.T) {
	pool, srv, rodzina, _ := groupFixture(t)
	srv.deleteBatchSize = 2
	ctx := context.Background()

	// Remove Adam so Ola is the only member.
	if resp, err := srv.Handle(ctx, groupRequest("DELETE /v1/groups/{groupId}/members/{userId}", subAdam, "", map[string]string{"groupId": rodzina, "userId": subAdam})); err != nil || resp.StatusCode != 204 {
		t.Fatalf("remove Adam failed: %v %d %s", err, resp.StatusCode, resp.Body)
	}

	// Insert 5 cards, 5 progress/review rows, 3 races (2 cancelled + 1 open), and 3 invitations.
	for i := range 5 {
		cardID := insertTranslationCard(t, pool, rodzina, fmt.Sprintf("k%d", i), fmt.Sprintf("к%d", i), false, time.Now().Add(time.Duration(i)*time.Second))
		body := fmt.Sprintf(`{"attemptId":"00000000-0000-0000-0000-00000000060%d","cardId":%q,"progressVersion":0,"direction":"ru-pl","answer":"k%d"}`, i, cardID, i)
		if resp, err := srv.Handle(ctx, groupRequest("POST /v1/groups/{groupId}/reviews", subOla, body, map[string]string{"groupId": rodzina})); err != nil || resp.StatusCode != 201 {
			t.Fatalf("review %d failed: %v %d %s", i, err, resp.StatusCode, resp.Body)
		}
	}
	for range 2 {
		r := startRaceOK(t, srv, subOla, rodzina, `{"direction":"ru-pl","target":5}`)
		if resp, err := srv.Handle(ctx, groupRequest("DELETE /v1/groups/{groupId}/races/{raceId}", subOla, "", map[string]string{"groupId": rodzina, "raceId": r.Id})); err != nil || resp.StatusCode != 204 {
			t.Fatalf("cancel race failed: %v %d %s", err, resp.StatusCode, resp.Body)
		}
	}
	_ = startRaceOK(t, srv, subOla, rodzina, `{"direction":"pl-ru","target":5}`)
	for i := range 3 {
		if _, err := pool.Exec(ctx, "INSERT INTO invitations (group_id, email, token_hash, invited_by, expires_at) VALUES ($1, $2, $3, $4, now() + interval '1 day')",
			rodzina, fmt.Sprintf("u%d@example.com", i), fmt.Sprintf("h%d", i), subOla); err != nil {
			t.Fatalf("insert invitation %d: %v", i, err)
		}
	}
	for i := range 3 {
		if _, err := pool.Exec(ctx, "INSERT INTO invitations (group_id, email, token_hash, invited_by, expires_at) VALUES ($1, $2, $3, $4, now() - interval '1 day')",
			rodzina, fmt.Sprintf("exp%d@example.com", i), fmt.Sprintf("he%d", i), subOla); err != nil {
			t.Fatalf("insert expired invitation %d: %v", i, err)
		}
	}

	resp, err := srv.Handle(ctx, deleteMeReq(subOla))
	if err != nil || resp.StatusCode != http.StatusNoContent {
		t.Fatalf("DELETE /v1/me as last member = %v %d %s, want 204", err, resp.StatusCode, resp.Body)
	}

	for _, check := range []struct {
		name  string
		query string
		arg   string
	}{
		{"groups", "SELECT COUNT(*) FROM groups WHERE id = $1", rodzina},
		{"cards", "SELECT COUNT(*) FROM cards WHERE group_id = $1", rodzina},
		{"races", "SELECT COUNT(*) FROM races WHERE group_id = $1", rodzina},
		{"invitations", "SELECT COUNT(*) FROM invitations WHERE group_id = $1", rodzina},
		{"users", "SELECT COUNT(*) FROM users WHERE id = $1", subOla},
		{"card_progress", "SELECT COUNT(*) FROM card_progress WHERE user_id = $1", subOla},
		{"reviews", "SELECT COUNT(*) FROM reviews WHERE user_id = $1", subOla},
	} {
		if n := countQuery(t, pool, check.query, check.arg); n != 0 {
			t.Errorf("%s remaining = %d, want 0", check.name, n)
		}
	}
	// A repeat call for a deleted user is idempotent.
	resp, err = srv.Handle(ctx, deleteMeReq(subOla))
	if err != nil || resp.StatusCode != http.StatusNoContent {
		t.Fatalf("repeat DELETE /v1/me = %v %d %s, want 204", err, resp.StatusCode, resp.Body)
	}
}

func TestRemoveLastMemberDeletesGroupInBatches(t *testing.T) {
	pool, srv, rodzina, _ := groupFixture(t)
	srv.deleteBatchSize = 2
	ctx := context.Background()

	if resp, err := srv.Handle(ctx, groupRequest("DELETE /v1/groups/{groupId}/members/{userId}", subAdam, "", map[string]string{"groupId": rodzina, "userId": subAdam})); err != nil || resp.StatusCode != 204 {
		t.Fatalf("remove Adam failed: %v %d %s", err, resp.StatusCode, resp.Body)
	}
	for i := range 5 {
		cardID := insertTranslationCard(t, pool, rodzina, fmt.Sprintf("m%d", i), fmt.Sprintf("м%d", i), false, time.Now().Add(time.Duration(i)*time.Second))
		body := fmt.Sprintf(`{"attemptId":"00000000-0000-0000-0000-00000000070%d","cardId":%q,"progressVersion":0,"direction":"ru-pl","answer":"m%d"}`, i, cardID, i)
		if resp, err := srv.Handle(ctx, groupRequest("POST /v1/groups/{groupId}/reviews", subOla, body, map[string]string{"groupId": rodzina})); err != nil || resp.StatusCode != 201 {
			t.Fatalf("review %d failed: %v %d %s", i, err, resp.StatusCode, resp.Body)
		}
	}

	if resp, err := srv.Handle(ctx, groupRequest("DELETE /v1/groups/{groupId}/members/{userId}", subOla, "", map[string]string{"groupId": rodzina, "userId": subOla})); err != nil || resp.StatusCode != 204 {
		t.Fatalf("leave as last member = %v %d %s, want 204", err, resp.StatusCode, resp.Body)
	}
	if n := countQuery(t, pool, "SELECT COUNT(*) FROM groups WHERE id = $1", rodzina); n != 0 {
		t.Errorf("groups remaining = %d, want 0", n)
	}
	if n := countQuery(t, pool, "SELECT COUNT(*) FROM cards WHERE group_id = $1", rodzina); n != 0 {
		t.Errorf("cards remaining = %d, want 0", n)
	}
	if n := countQuery(t, pool, "SELECT COUNT(*) FROM card_progress WHERE user_id = $1", subOla); n != 0 {
		t.Errorf("card_progress remaining = %d, want 0", n)
	}
}
