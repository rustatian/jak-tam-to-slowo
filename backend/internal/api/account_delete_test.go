package api

import (
	"encoding/json/v2"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

func countQuery(t *testing.T, pool *pgxpool.Pool, query string, args ...any) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(t.Context(), query, args...).Scan(&n); err != nil {
		t.Fatalf("%s: %v", query, err)
	}
	return n
}

func TestDeleteMeWithRemainingMember(t *testing.T) {
	pool, srv, rodzina, _ := raceFixture(t)
	ctx := t.Context()

	// Create 5 translation cards, reviews, progress, devices, and a finished race won by Ola.
	cards := make([]string, 5)
	for i := range cards {
		cards[i] = insertTranslationCard(t, pool, rodzina, fmt.Sprintf("slowo%d", i), fmt.Sprintf("слово%d", i), false, time.Now().Add(time.Duration(i)*time.Second))
	}
	race := startRaceOK(t, srv, subOla, rodzina, `{"direction":"ru-pl","target":3}`)
	joinRaceOK(t, srv, subAdam, rodzina, race.Id)

	// Ola answers 3 cards correctly to win the race (creates 3 reviews, 3 progress rows, 3 race_events).
	for i := range 3 {
		body := fmt.Sprintf(`{"attemptId":"00000000-0000-0000-0000-00000000050%d","cardId":%q,"progressVersion":0,"direction":"ru-pl","answer":"slowo%d","raceId":%q}`, i, cards[i], i, race.Id)
		resp := callHandler(srv, http.MethodPost, "/v1/groups/"+rodzina+"/reviews", subOla, body)
		if resp.StatusCode != 201 {
			t.Fatalf("review %d failed: %d %s", i, resp.StatusCode, resp.Body)
		}
	}
	// Adam also has progress on card 0; it must survive Ola deleting her account.
	adamReview := fmt.Sprintf(`{"attemptId":"00000000-0000-0000-0000-000000000599","cardId":%q,"progressVersion":0,"direction":"ru-pl","answer":"slowo0"}`, cards[0])
	if resp := callHandler(srv, http.MethodPost, "/v1/groups/"+rodzina+"/reviews", subAdam, adamReview); resp.StatusCode != 201 {
		t.Fatalf("adam review failed: %d %s", resp.StatusCode, resp.Body)
	}
	// Insert 3 devices for Ola and 1 device for Adam.
	for i := range 3 {
		if _, err := pool.Exec(ctx, "INSERT INTO devices (token, user_id, environment) VALUES ($1, $2, 'production')", fmt.Sprintf("%064x", i+1), subOla); err != nil {
			t.Fatalf("insert ola device %d: %v", i, err)
		}
	}
	if _, err := pool.Exec(ctx, "INSERT INTO devices (token, user_id, environment) VALUES ($1, $2, 'production')", fmt.Sprintf("%064x", 99), subAdam); err != nil {
		t.Fatalf("insert adam device: %v", err)
	}
	if _, err := pool.Exec(ctx,
		"INSERT INTO review_grade_cache (card_id, direction, answer_key, grade, explanation, created_by) VALUES "+
			"($1, 'ru-pl', 'chata', 'correct', 'To też znaczy dom.', $2), "+
			"($3, 'ru-pl', 'domek', 'correct', 'Dobrze.', $4)",
		cards[0], subOla, cards[1], subAdam); err != nil {
		t.Fatalf("insert review_grade_cache rows: %v", err)
	}

	resp := callHandler(srv, http.MethodDelete, "/v1/me", subOla, "")
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("DELETE /v1/me = %d %s, want 204", resp.StatusCode, resp.Body)
	}

	// Ola's owned rows and sessions are gone.
	if n := countQuery(t, pool, "SELECT COUNT(*) FROM users WHERE id = $1", subOla); n != 0 {
		t.Errorf("users count for Ola = %d, want 0", n)
	}
	if n := countQuery(t, pool, "SELECT COUNT(*) FROM sessions WHERE user_id = $1", subOla); n != 0 {
		t.Errorf("sessions count for Ola = %d, want 0", n)
	}
	if n := countQuery(t, pool, "SELECT COUNT(*) FROM sessions WHERE user_id = $1", subAdam); n != 1 {
		t.Errorf("sessions count for Adam = %d, want 1", n)
	}
	if n := countQuery(t, pool, "SELECT COUNT(*) FROM card_progress WHERE user_id = $1", subOla); n != 0 {
		t.Errorf("card_progress count for Ola = %d, want 0", n)
	}
	if n := countQuery(t, pool, "SELECT COUNT(*) FROM reviews WHERE user_id = $1", subOla); n != 0 {
		t.Errorf("reviews count for Ola = %d, want 0", n)
	}
	if n := countQuery(t, pool, "SELECT COUNT(*) FROM review_grade_cache WHERE created_by = $1", subOla); n != 0 {
		t.Errorf("review_grade_cache count for Ola = %d, want 0", n)
	}
	if n := countQuery(t, pool, "SELECT COUNT(*) FROM review_grade_cache WHERE created_by = $1", subAdam); n != 1 {
		t.Errorf("review_grade_cache count for Adam = %d, want 1", n)
	}
	if n := countQuery(t, pool, "SELECT COUNT(*) FROM devices WHERE user_id = $1", subOla); n != 0 {
		t.Errorf("devices count for Ola = %d, want 0", n)
	}
	if n := countQuery(t, pool, "SELECT COUNT(*) FROM devices WHERE user_id = $1", subAdam); n != 1 {
		t.Errorf("devices count for Adam = %d, want 1", n)
	}

	// Deleted user's old Bearer token returns 401 on subsequent requests.
	if resp2 := callHandler(srv, http.MethodGet, "/v1/me", subOla, ""); resp2.StatusCode != http.StatusUnauthorized {
		t.Fatalf("GET /v1/me after delete = %d %s, want 401", resp2.StatusCode, resp2.Body)
	}
	if resp2 := callHandler(srv, http.MethodDelete, "/v1/me", subOla, ""); resp2.StatusCode != http.StatusUnauthorized {
		t.Fatalf("second DELETE /v1/me = %d %s, want 401", resp2.StatusCode, resp2.Body)
	}

	// Group, cards, Adam's progress, and past race (with NULL user link) survive.
	if n := countQuery(t, pool, "SELECT COUNT(*) FROM groups WHERE id = $1", rodzina); n != 1 {
		t.Errorf("group count = %d, want 1", n)
	}
	if n := countQuery(t, pool, "SELECT COUNT(*) FROM cards WHERE group_id = $1", rodzina); n != 5 {
		t.Errorf("cards count = %d, want 5", n)
	}
	if n := countQuery(t, pool, "SELECT COUNT(*) FROM card_progress WHERE user_id = $1", subAdam); n != 1 {
		t.Errorf("Adam progress count = %d, want 1", n)
	}
	if n := countQuery(t, pool, "SELECT COUNT(*) FROM race_events WHERE race_id = $1 AND user_id IS NULL", race.Id); n != 3 {
		t.Errorf("unlinked race_events count = %d, want 3", n)
	}

	// Adam sees the past race with "Usunięte konto" and nil winnerId/createdBy.
	listResp := callHandler(srv, http.MethodGet, "/v1/groups/"+rodzina+"/races", subAdam, "")
	if listResp.StatusCode != 200 {
		t.Fatalf("listRaces = %d %s", listResp.StatusCode, listResp.Body)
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
}

func TestDeleteMeAsLastMemberDeletesGroup(t *testing.T) {
	pool, srv, rodzina, _ := groupFixture(t)

	// Remove Adam so Ola is the only member.
	if resp := callHandler(srv, http.MethodDelete, "/v1/groups/"+rodzina+"/members/"+subAdam, subAdam, ""); resp.StatusCode != 204 {
		t.Fatalf("remove Adam failed: %d %s", resp.StatusCode, resp.Body)
	}

	// Insert 5 cards, 5 progress/review rows, 3 races (2 cancelled + 1 open).
	for i := range 5 {
		cardID := insertTranslationCard(t, pool, rodzina, fmt.Sprintf("k%d", i), fmt.Sprintf("к%d", i), false, time.Now().Add(time.Duration(i)*time.Second))
		body := fmt.Sprintf(`{"attemptId":"00000000-0000-0000-0000-00000000060%d","cardId":%q,"progressVersion":0,"direction":"ru-pl","answer":"k%d"}`, i, cardID, i)
		if resp := callHandler(srv, http.MethodPost, "/v1/groups/"+rodzina+"/reviews", subOla, body); resp.StatusCode != 201 {
			t.Fatalf("review %d failed: %d %s", i, resp.StatusCode, resp.Body)
		}
	}
	for range 2 {
		r := startRaceOK(t, srv, subOla, rodzina, `{"direction":"ru-pl","target":5}`)
		if resp := callHandler(srv, http.MethodDelete, "/v1/groups/"+rodzina+"/races/"+r.Id, subOla, ""); resp.StatusCode != 204 {
			t.Fatalf("cancel race failed: %d %s", resp.StatusCode, resp.Body)
		}
	}
	_ = startRaceOK(t, srv, subOla, rodzina, `{"direction":"pl-ru","target":5}`)

	resp := callHandler(srv, http.MethodDelete, "/v1/me", subOla, "")
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("DELETE /v1/me as last member = %d %s, want 204", resp.StatusCode, resp.Body)
	}

	for _, check := range []struct {
		name  string
		query string
		arg   string
	}{
		{"groups", "SELECT COUNT(*) FROM groups WHERE id = $1", rodzina},
		{"cards", "SELECT COUNT(*) FROM cards WHERE group_id = $1", rodzina},
		{"races", "SELECT COUNT(*) FROM races WHERE group_id = $1", rodzina},
		{"users", "SELECT COUNT(*) FROM users WHERE id = $1", subOla},
		{"sessions", "SELECT COUNT(*) FROM sessions WHERE user_id = $1", subOla},
		{"card_progress", "SELECT COUNT(*) FROM card_progress WHERE user_id = $1", subOla},
		{"reviews", "SELECT COUNT(*) FROM reviews WHERE user_id = $1", subOla},
	} {
		if n := countQuery(t, pool, check.query, check.arg); n != 0 {
			t.Errorf("%s remaining = %d, want 0", check.name, n)
		}
	}

	// Deleted user's old Bearer token returns 401.
	if resp2 := callHandler(srv, http.MethodDelete, "/v1/me", subOla, ""); resp2.StatusCode != http.StatusUnauthorized {
		t.Fatalf("repeat DELETE /v1/me = %d %s, want 401", resp2.StatusCode, resp2.Body)
	}
}

func TestRemoveLastMemberDeletesGroup(t *testing.T) {
	pool, srv, rodzina, _ := groupFixture(t)

	if resp := callHandler(srv, http.MethodDelete, "/v1/groups/"+rodzina+"/members/"+subAdam, subAdam, ""); resp.StatusCode != 204 {
		t.Fatalf("remove Adam failed: %d %s", resp.StatusCode, resp.Body)
	}
	for i := range 5 {
		cardID := insertTranslationCard(t, pool, rodzina, fmt.Sprintf("m%d", i), fmt.Sprintf("м%d", i), false, time.Now().Add(time.Duration(i)*time.Second))
		body := fmt.Sprintf(`{"attemptId":"00000000-0000-0000-0000-00000000070%d","cardId":%q,"progressVersion":0,"direction":"ru-pl","answer":"m%d"}`, i, cardID, i)
		if resp := callHandler(srv, http.MethodPost, "/v1/groups/"+rodzina+"/reviews", subOla, body); resp.StatusCode != 201 {
			t.Fatalf("review %d failed: %d %s", i, resp.StatusCode, resp.Body)
		}
	}

	if resp := callHandler(srv, http.MethodDelete, "/v1/groups/"+rodzina+"/members/"+subOla, subOla, ""); resp.StatusCode != 204 {
		t.Fatalf("leave as last member = %d %s, want 204", resp.StatusCode, resp.Body)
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
