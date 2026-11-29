package api

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

func insertTranslationCard(t *testing.T, pool *pgxpool.Pool, groupID, pl, ru string, archived bool, createdAt time.Time) string {
	t.Helper()
	var id string
	if err := pool.QueryRow(context.Background(),
		"INSERT INTO cards (group_id, kind, pl, ru, example_pl, example_ru, meaning_ru, archived, created_at) "+
			"VALUES ($1, 'translation', $2, $3, 'Przykład.', 'Пример.', 'значение', $4, $5) RETURNING id",
		groupID, pl, ru, archived, createdAt).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

func insertGrammarCard(t *testing.T, pool *pgxpool.Pool, groupID string) string {
	t.Helper()
	var id string
	if err := pool.QueryRow(context.Background(),
		"INSERT INTO cards (group_id, kind, pl, ru, example_pl, example_ru, meaning_ru, grammar) "+
			`VALUES ($1, 'grammar', 'kota', '', 'Widzę ___.', '', '', '{"topic":"przypadek","sentence":"Widzę ___.","hint":"(kot)","rule":"Biernik.","examples":["Widzę psa."],"facts":[],"slots":[]}') RETURNING id`,
		groupID).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

func joinRaceOK(t *testing.T, srv *Server, sub, groupID, raceID string) Race {
	t.Helper()
	resp, err := srv.Handle(context.Background(), groupRequest(
		"POST /v1/groups/{groupId}/races/{raceId}/participants", sub, "",
		map[string]string{"groupId": groupID, "raceId": raceID},
	))
	if err != nil || (resp.StatusCode != 200 && resp.StatusCode != 201) {
		t.Fatalf("joinRace failed: %v %d %s", err, resp.StatusCode, resp.Body)
	}
	var race Race
	if err := json.Unmarshal([]byte(resp.Body), &race); err != nil {
		t.Fatalf("unmarshal race: %v", err)
	}
	return race
}

func TestGetRaceStudyQueue(t *testing.T) {
	t.Run("access and status checks", func(t *testing.T) {
		tests := []struct {
			name       string
			sub        string
			setup      func(t *testing.T, pool *pgxpool.Pool, srv *Server, rodzina, praca string) string
			wantStatus int
			wantBody   string
		}{
			{
				name: "participant gets queue while waiting",
				sub:  subOla,
				setup: func(t *testing.T, _ *pgxpool.Pool, srv *Server, rodzina, _ string) string {
					return startRaceOK(t, srv, subOla, rodzina, `{"direction":"ru-pl","target":10}`).Id
				},
				wantStatus: 200,
			},
			{
				name: "joined participant gets active queue",
				sub:  subAdam,
				setup: func(t *testing.T, _ *pgxpool.Pool, srv *Server, rodzina, _ string) string {
					r := startRaceOK(t, srv, subOla, rodzina, `{"direction":"pl-ru","target":10}`)
					joinRaceOK(t, srv, subAdam, rodzina, r.Id)
					return r.Id
				},
				wantStatus: 200,
			},
			{
				name: "non-participant member gets 403",
				sub:  subAdam,
				setup: func(t *testing.T, _ *pgxpool.Pool, srv *Server, rodzina, _ string) string {
					return startRaceOK(t, srv, subOla, rodzina, `{"direction":"ru-pl","target":10}`).Id
				},
				wantStatus: 403,
				wantBody:   `{"message":"not a participant of this race"}`,
			},
			{
				name: "member of another group gets 403",
				sub:  subEwa,
				setup: func(t *testing.T, _ *pgxpool.Pool, srv *Server, rodzina, _ string) string {
					return startRaceOK(t, srv, subOla, rodzina, `{"direction":"ru-pl","target":10}`).Id
				},
				wantStatus: 403,
				wantBody:   notMember,
			},
			{
				name: "race from another group gets 404",
				sub:  subOla,
				setup: func(t *testing.T, _ *pgxpool.Pool, srv *Server, _, praca string) string {
					return startRaceOK(t, srv, subEwa, praca, `{"direction":"ru-pl","target":10}`).Id
				},
				wantStatus: 404,
				wantBody:   `{"message":"race not found"}`,
			},
			{
				name: "unknown race UUID gets 404",
				sub:  subOla,
				setup: func(t *testing.T, _ *pgxpool.Pool, _ *Server, _, _ string) string {
					return "00000000-0000-0000-0000-000000000099"
				},
				wantStatus: 404,
				wantBody:   `{"message":"race not found"}`,
			},
			{
				name: "invalid race UUID gets 404",
				sub:  subOla,
				setup: func(t *testing.T, _ *pgxpool.Pool, _ *Server, _, _ string) string {
					return "not-a-uuid"
				},
				wantStatus: 404,
				wantBody:   `{"message":"race not found"}`,
			},
			{
				name: "cancelled race gets 409",
				sub:  subOla,
				setup: func(t *testing.T, _ *pgxpool.Pool, srv *Server, rodzina, _ string) string {
					r := startRaceOK(t, srv, subOla, rodzina, `{"direction":"ru-pl","target":10}`)
					resp, err := srv.Handle(context.Background(), groupRequest("DELETE /v1/groups/{groupId}/races/{raceId}", subOla, "", map[string]string{"groupId": rodzina, "raceId": r.Id}))
					if err != nil || resp.StatusCode != 204 {
						t.Fatalf("cancel failed: %v %d", err, resp.StatusCode)
					}
					return r.Id
				},
				wantStatus: 409,
				wantBody:   `{"message":"race is not open"}`,
			},
			{
				name: "finished race gets 409",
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
		}

		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				pool, srv, rodzina, praca := raceFixture(t)
				raceID := tt.setup(t, pool, srv, rodzina, praca)
				resp, err := srv.Handle(context.Background(), groupRequest(
					"GET /v1/groups/{groupId}/races/{raceId}/study", tt.sub, "",
					map[string]string{"groupId": rodzina, "raceId": raceID},
				))
				if err != nil {
					t.Fatalf("Handle error: %v", err)
				}
				if resp.StatusCode != tt.wantStatus {
					t.Fatalf("status = %d, want %d: %s", resp.StatusCode, tt.wantStatus, resp.Body)
				}
				if tt.wantBody != "" && resp.Body != tt.wantBody {
					t.Errorf("body = %s, want %s", resp.Body, tt.wantBody)
				}
				if tt.wantStatus == 200 {
					var q RaceStudyQueue
					if err := json.Unmarshal([]byte(resp.Body), &q); err != nil {
						t.Fatalf("unmarshal: %v", err)
					}
					if q.Total != 0 || len(q.Cards) != 0 {
						t.Errorf("empty group queue = %+v, want total 0 and 0 cards", q)
					}
				}
			})
		}
	})

	t.Run("filtering, miss-first ordering, cap of 10, and seen-in-race rotation", func(t *testing.T) {
		pool, srv, rodzina, _ := raceFixture(t)
		ctx := context.Background()
		base := time.Date(2026, 11, 20, 10, 0, 0, 0, time.UTC)

		// Excluded cards: grammar and archived.
		insertGrammarCard(t, pool, rodzina)
		insertTranslationCard(t, pool, rodzina, "archiwum", "архив", true, base)

		// Included translation cards (11 total to verify cap at 10 and total=11).
		cMostMissed := insertTranslationCard(t, pool, rodzina, "trudne", "трудное", false, base.Add(time.Minute))
		cTieMoreMiss := insertTranslationCard(t, pool, rodzina, "mieszane", "смешанное", false, base.Add(2*time.Minute))
		cNew := insertTranslationCard(t, pool, rodzina, "nowe", "новое", false, base.Add(3*time.Minute))
		cKnownNotDue := insertTranslationCard(t, pool, rodzina, "znane", "знакомое", false, base.Add(4*time.Minute))
		for i := range 7 {
			insertTranslationCard(t, pool, rodzina, fmt.Sprintf("extra-%d", i), fmt.Sprintf("доп-%d", i), false, base.Add(time.Duration(5+i)*time.Minute))
		}

		now := time.Now()
		// cMostMissed: 4 incorrect, 0 correct -> weight 5.0
		// cTieMoreMiss: 2 incorrect, 2 correct -> weight 1.0, incorrect 2
		// cNew: 0 incorrect, 0 correct -> weight 1.0, incorrect 0
		// cKnownNotDue: 0 incorrect, 5 correct, answered just now (NOT due in Nauka!) -> weight 1/6
		for _, p := range []struct {
			cardID             string
			correct, incorrect int
		}{
			{cMostMissed, 0, 4},
			{cTieMoreMiss, 2, 2},
			{cKnownNotDue, 5, 0},
		} {
			if _, err := pool.Exec(ctx,
				"INSERT INTO card_progress (user_id, card_id, correct, incorrect, last_correct_at, last_incorrect_at, version) "+
					"VALUES ($1, $2, $3, $4, $5, $5, 1)",
				subOla, p.cardID, p.correct, p.incorrect, now); err != nil {
				t.Fatal(err)
			}
		}

		race := startRaceOK(t, srv, subOla, rodzina, `{"direction":"pl-ru","target":10}`)
		joinRaceOK(t, srv, subAdam, rodzina, race.Id)

		readQueue := func() RaceStudyQueue {
			t.Helper()
			resp, err := srv.Handle(ctx, groupRequest(
				"GET /v1/groups/{groupId}/races/{raceId}/study", subOla, "",
				map[string]string{"groupId": rodzina, "raceId": race.Id},
			))
			if err != nil || resp.StatusCode != 200 {
				t.Fatalf("getRaceStudyQueue failed: %v %d %s", err, resp.StatusCode, resp.Body)
			}
			var q RaceStudyQueue
			if err := json.Unmarshal([]byte(resp.Body), &q); err != nil {
				t.Fatalf("unmarshal: %v", err)
			}
			return q
		}

		q := readQueue()
		if q.Direction != PlRu {
			t.Errorf("direction = %q, want pl-ru", q.Direction)
		}
		if q.Total != 11 {
			t.Errorf("total = %d, want 11", q.Total)
		}
		if len(q.Cards) != 10 {
			t.Fatalf("len(cards) = %d, want 10", len(q.Cards))
		}
		if q.Cards[0].Card.Id != cMostMissed {
			t.Errorf("cards[0] = %s, want cMostMissed %s", q.Cards[0].Card.Id, cMostMissed)
		}
		if q.Cards[1].Card.Id != cTieMoreMiss {
			t.Errorf("cards[1] = %s, want cTieMoreMiss %s", q.Cards[1].Card.Id, cTieMoreMiss)
		}
		if q.Cards[2].Card.Id != cNew {
			t.Errorf("cards[2] = %s, want cNew %s", q.Cards[2].Card.Id, cNew)
		}
		// cKnownNotDue is the 11th card (lowest weight 1/6), so after answering cMostMissed in this race,
		// cMostMissed rotates behind all unseen cards and cKnownNotDue enters the top 10.
		body := fmt.Sprintf(`{"attemptId":"00000000-0000-0000-0000-000000000101","cardId":%q,"progressVersion":1,"direction":"pl-ru","answer":"трудное","raceId":%q}`, cMostMissed, race.Id)
		resp, err := srv.Handle(ctx, groupRequest("POST /v1/groups/{groupId}/reviews", subOla, body, map[string]string{"groupId": rodzina}))
		if err != nil || resp.StatusCode != 201 {
			t.Fatalf("review failed: %v %d %s", err, resp.StatusCode, resp.Body)
		}

		q2 := readQueue()
		if q2.Cards[0].Card.Id != cTieMoreMiss {
			t.Errorf("after scoring cMostMissed, cards[0] = %s, want cTieMoreMiss %s", q2.Cards[0].Card.Id, cTieMoreMiss)
		}
		var ids []string
		for _, c := range q2.Cards {
			ids = append(ids, c.Card.Id)
		}
		if slices.Contains(ids, cMostMissed) {
			t.Errorf("cMostMissed should rotate behind the 10 unseen cards, got %v", ids)
		}
		if !slices.Contains(ids, cKnownNotDue) {
			t.Errorf("non-due card cKnownNotDue should be included in race training, got %v", ids)
		}
	})
}

func TestRaceReviewScoring(t *testing.T) {
	tests := []struct {
		name           string
		sub            string
		answer         string
		direction      Direction
		startScore     int
		target         int
		joinSecond     bool
		endStatus      string
		useGrammar     bool
		badRaceID      string
		otherGroupRace bool
		aiGrade        *Grade
		wantStatus     int
		wantGrade      Grade
		wantRaceNil    bool
		wantDelta      int
		wantScoreAfter int
		wantRaceStatus RaceStatus
		wantWinner     string
		wantAICalls    int
		wantBody       string
	}{
		{
			name:        "invalid raceId UUID returns 400",
			sub:         subOla,
			answer:      "żółw",
			direction:   RuPl,
			target:      10,
			badRaceID:   "not-a-uuid",
			wantStatus:  400,
			wantAICalls: 0,
			wantBody:    `{"message":"raceId must be a UUID"}`,
		},
		{
			name:        "grammar card with raceId returns 400 without calling AI",
			sub:         subOla,
			answer:      "wrong",
			direction:   RuPl,
			target:      10,
			joinSecond:  true,
			useGrammar:  true,
			wantStatus:  400,
			wantAICalls: 0,
			wantBody:    `{"message":"only translation cards count in a race"}`,
		},
		{
			name:           "race of another group returns 404",
			sub:            subOla,
			answer:         "żółw",
			direction:      RuPl,
			target:         10,
			otherGroupRace: true,
			wantStatus:     404,
			wantAICalls:    0,
			wantBody:       `{"message":"race not found"}`,
		},
		{
			name:        "non-participant member gets 403 without calling AI",
			sub:         subAdam,
			answer:      "wrong",
			direction:   RuPl,
			target:      10,
			joinSecond:  false,
			wantStatus:  403,
			wantAICalls: 0,
			wantBody:    `{"message":"not a participant of this race"}`,
		},
		{
			name:        "direction mismatch returns 400 without calling AI",
			sub:         subOla,
			answer:      "wrong",
			direction:   PlRu,
			target:      10,
			joinSecond:  true,
			wantStatus:  400,
			wantAICalls: 0,
			wantBody:    `{"message":"direction must match the race direction"}`,
		},
		{
			name:        "waiting race updates progress and omits race score",
			sub:         subOla,
			answer:      "żółw",
			direction:   RuPl,
			target:      10,
			joinSecond:  false,
			wantStatus:  201,
			wantGrade:   Correct,
			wantRaceNil: true,
		},
		{
			name:           "active race correct answer gives +1",
			sub:            subOla,
			answer:         "żółw",
			direction:      RuPl,
			startScore:     0,
			target:         10,
			joinSecond:     true,
			wantStatus:     201,
			wantGrade:      Correct,
			wantDelta:      1,
			wantScoreAfter: 1,
			wantRaceStatus: Open,
		},
		{
			name:           "active race almost answer gives -1",
			sub:            subOla,
			answer:         "zolw",
			direction:      RuPl,
			startScore:     2,
			target:         10,
			joinSecond:     true,
			wantStatus:     201,
			wantGrade:      Almost,
			wantDelta:      -1,
			wantScoreAfter: 1,
			wantRaceStatus: Open,
		},
		{
			name:           "active race again answer gives -1",
			sub:            subOla,
			answer:         "pies",
			direction:      RuPl,
			startScore:     2,
			target:         10,
			joinSecond:     true,
			wantStatus:     201,
			wantGrade:      Again,
			wantDelta:      -1,
			wantScoreAfter: 1,
			wantRaceStatus: Open,
		},
		{
			name:           "active race empty show-answer gives -1",
			sub:            subOla,
			answer:         "",
			direction:      RuPl,
			startScore:     2,
			target:         10,
			joinSecond:     true,
			wantStatus:     201,
			wantGrade:      Again,
			wantDelta:      -1,
			wantScoreAfter: 1,
			wantRaceStatus: Open,
		},
		{
			name:           "active race miss at score 0 clamps to 0 with delta 0",
			sub:            subOla,
			answer:         "",
			direction:      RuPl,
			startScore:     0,
			target:         10,
			joinSecond:     true,
			wantStatus:     201,
			wantGrade:      Again,
			wantDelta:      0,
			wantScoreAfter: 0,
			wantRaceStatus: Open,
		},
		{
			name:           "active race AI-graded correct answer gives +1",
			sub:            subOla,
			answer:         "kocur",
			direction:      RuPl,
			startScore:     1,
			target:         10,
			joinSecond:     true,
			aiGrade:        new(Correct),
			wantStatus:     201,
			wantGrade:      Correct,
			wantDelta:      1,
			wantScoreAfter: 2,
			wantRaceStatus: Open,
			wantAICalls:    1,
		},
		{
			name:           "reaching target finishes race and sets winner",
			sub:            subOla,
			answer:         "żółw",
			direction:      RuPl,
			startScore:     4,
			target:         5,
			joinSecond:     true,
			wantStatus:     201,
			wantGrade:      Correct,
			wantDelta:      1,
			wantScoreAfter: 5,
			wantRaceStatus: Finished,
			wantWinner:     subOla,
		},
		{
			name:        "cancelled race still updates study progress and omits race score",
			sub:         subOla,
			answer:      "żółw",
			direction:   RuPl,
			target:      10,
			joinSecond:  true,
			endStatus:   "cancelled",
			wantStatus:  201,
			wantGrade:   Correct,
			wantRaceNil: true,
		},
		{
			name:        "finished race still updates study progress and omits race score",
			sub:         subOla,
			answer:      "żółw",
			direction:   RuPl,
			target:      10,
			joinSecond:  true,
			endStatus:   "finished",
			wantStatus:  201,
			wantGrade:   Correct,
			wantRaceNil: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			pool, srv, rodzina, praca := raceFixture(t)
			ctx := context.Background()
			aiCalls := 0
			if tt.aiGrade != nil {
				if _, err := pool.Exec(ctx, "UPDATE users SET ai_consent_at = now() WHERE id = $1", tt.sub); err != nil {
					t.Fatal(err)
				}
				g := *tt.aiGrade
				srv.AI = func(context.Context, AIRequest) (AIResponse, error) {
					aiCalls++
					return AIResponse{FinishReason: "STOP", Text: fmt.Sprintf(`{"explanation":"Poprawny synonim.","grade":%q}`, g)}, nil
				}
			} else {
				srv.AI = func(context.Context, AIRequest) (AIResponse, error) {
					aiCalls++
					return AIResponse{FinishReason: "STOP", Text: `{"explanation":"Błąd.","grade":"again"}`}, nil
				}
			}

			cardID := insertTranslationCard(t, pool, rodzina, "żółw", "черепаха", false, time.Now())
			if tt.useGrammar {
				cardID = insertGrammarCard(t, pool, rodzina)
			}

			var raceID string
			switch {
			case tt.badRaceID != "":
				raceID = tt.badRaceID
			case tt.otherGroupRace:
				raceID = startRaceOK(t, srv, subEwa, praca, `{"direction":"ru-pl","target":10}`).Id
			default:
				r := startRaceOK(t, srv, subOla, rodzina, fmt.Sprintf(`{"direction":"ru-pl","target":%d}`, tt.target))
				raceID = r.Id
				if tt.joinSecond {
					joinRaceOK(t, srv, subAdam, rodzina, raceID)
				}
				if tt.startScore > 0 {
					if _, err := pool.Exec(ctx, "UPDATE race_participants SET score = $3 WHERE race_id = $1 AND user_id = $2", raceID, tt.sub, tt.startScore); err != nil {
						t.Fatal(err)
					}
				}
				if tt.endStatus != "" {
					var winner *string
					if tt.endStatus == "finished" {
						w := subAdam
						winner = &w
					}
					if _, err := pool.Exec(ctx,
						"UPDATE races SET status = $2, open_group_id = NULL, winner_id = $3, finished_at = now(), version = version + 1 WHERE id = $1",
						raceID, tt.endStatus, winner); err != nil {
						t.Fatal(err)
					}
				}
			}

			body := fmt.Sprintf(`{"attemptId":"00000000-0000-0000-0000-000000000201","cardId":%q,"progressVersion":0,"direction":%q,"answer":%q,"raceId":%q}`,
				cardID, tt.direction, tt.answer, raceID)
			resp, err := srv.Handle(ctx, groupRequest("POST /v1/groups/{groupId}/reviews", tt.sub, body, map[string]string{"groupId": rodzina}))
			if err != nil {
				t.Fatalf("Handle error: %v", err)
			}
			if aiCalls != tt.wantAICalls {
				t.Errorf("aiCalls = %d, want %d", aiCalls, tt.wantAICalls)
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
			var rev Review
			if err := json.Unmarshal([]byte(resp.Body), &rev); err != nil {
				t.Fatalf("unmarshal: %v", err)
			}
			if rev.Grade != tt.wantGrade {
				t.Errorf("grade = %q, want %q", rev.Grade, tt.wantGrade)
			}

			// Verify study progress updated on every 201 answer.
			var correctCount, incorrectCount int
			if err := pool.QueryRow(ctx, "SELECT correct, incorrect FROM card_progress WHERE user_id = $1 AND card_id = $2", tt.sub, cardID).Scan(&correctCount, &incorrectCount); err != nil {
				t.Fatalf("read card_progress: %v", err)
			}
			if tt.wantGrade == Correct && correctCount != 1 {
				t.Errorf("correct = %d, want 1", correctCount)
			}
			if tt.wantGrade != Correct && incorrectCount != 1 {
				t.Errorf("incorrect = %d, want 1", incorrectCount)
			}

			if tt.wantRaceNil {
				if rev.Race != nil {
					t.Errorf("race = %+v, want nil", rev.Race)
				}
				return
			}
			if rev.Race == nil {
				t.Fatal("race is nil, want non-nil RaceScore")
			}
			if rev.Race.RaceId != raceID || rev.Race.Delta != tt.wantDelta || rev.Race.ScoreAfter != tt.wantScoreAfter || rev.Race.Status != tt.wantRaceStatus {
				t.Errorf("race = %+v, want delta=%d scoreAfter=%d status=%s", rev.Race, tt.wantDelta, tt.wantScoreAfter, tt.wantRaceStatus)
			}
			if tt.wantWinner != "" {
				if rev.Race.WinnerId == nil || *rev.Race.WinnerId != tt.wantWinner {
					t.Errorf("winnerId = %v, want %q", rev.Race.WinnerId, tt.wantWinner)
				}
				// Winning clears open_group_id so a new race can start immediately.
				next := startRaceOK(t, srv, subOla, rodzina, `{"direction":"pl-ru","target":5}`)
				if next.Id == raceID {
					t.Error("expected a new race ID after win")
				}
			} else if rev.Race.WinnerId != nil {
				t.Errorf("winnerId = %v, want nil", rev.Race.WinnerId)
			}
		})
	}
}

func TestRaceReviewIdempotency(t *testing.T) {
	t.Run("active race replay returns stored RaceScore and rejects cross-race reuse", func(t *testing.T) {
		pool, srv, rodzina, _ := raceFixture(t)
		ctx := context.Background()
		cardID := insertTranslationCard(t, pool, rodzina, "kot", "кот", false, time.Now())
		race := startRaceOK(t, srv, subOla, rodzina, `{"direction":"ru-pl","target":10}`)
		joinRaceOK(t, srv, subAdam, rodzina, race.Id)

		attempt := "00000000-0000-0000-0000-000000000301"
		body := fmt.Sprintf(`{"attemptId":%q,"cardId":%q,"progressVersion":0,"direction":"ru-pl","answer":"kot","raceId":%q}`, attempt, cardID, race.Id)
		resp1, err := srv.Handle(ctx, groupRequest("POST /v1/groups/{groupId}/reviews", subOla, body, map[string]string{"groupId": rodzina}))
		if err != nil || resp1.StatusCode != 201 {
			t.Fatalf("first review failed: %v %d %s", err, resp1.StatusCode, resp1.Body)
		}

		// Replay exact same request -> 200 with stored RaceScore, no double score.
		resp2, err := srv.Handle(ctx, groupRequest("POST /v1/groups/{groupId}/reviews", subOla, body, map[string]string{"groupId": rodzina}))
		if err != nil || resp2.StatusCode != 200 {
			t.Fatalf("replay failed: %v %d %s", err, resp2.StatusCode, resp2.Body)
		}
		var rev Review
		if err := json.Unmarshal([]byte(resp2.Body), &rev); err != nil {
			t.Fatalf("unmarshal replay: %v", err)
		}
		if rev.Race == nil || rev.Race.Delta != 1 || rev.Race.ScoreAfter != 1 || rev.Race.RaceId != race.Id {
			t.Errorf("replay race = %+v, want delta=1 scoreAfter=1", rev.Race)
		}
		var score int
		if err := pool.QueryRow(ctx, "SELECT score FROM race_participants WHERE race_id = $1 AND user_id = $2", race.Id, subOla).Scan(&score); err != nil {
			t.Fatal(err)
		}
		if score != 1 {
			t.Errorf("score = %d, want 1 after replay", score)
		}

		// Replay with omitted raceId -> 409.
		noRaceBody := fmt.Sprintf(`{"attemptId":%q,"cardId":%q,"progressVersion":0,"direction":"ru-pl","answer":"kot"}`, attempt, cardID)
		resp3, err := srv.Handle(ctx, groupRequest("POST /v1/groups/{groupId}/reviews", subOla, noRaceBody, map[string]string{"groupId": rodzina}))
		if err != nil || resp3.StatusCode != 409 {
			t.Fatalf("omitted raceId replay = %d, want 409: %s", resp3.StatusCode, resp3.Body)
		}

		// Replay with a different raceId -> 409.
		otherRaceBody := fmt.Sprintf(`{"attemptId":%q,"cardId":%q,"progressVersion":0,"direction":"ru-pl","answer":"kot","raceId":"00000000-0000-0000-0000-000000000999"}`, attempt, cardID)
		resp4, err := srv.Handle(ctx, groupRequest("POST /v1/groups/{groupId}/reviews", subOla, otherRaceBody, map[string]string{"groupId": rodzina}))
		if err != nil || resp4.StatusCode != 409 {
			t.Fatalf("other raceId replay = %d, want 409: %s", resp4.StatusCode, resp4.Body)
		}
	})

	t.Run("uppercase raceId normalizes to canonical UUID on create and replay", func(t *testing.T) {
		pool, srv, rodzina, _ := raceFixture(t)
		ctx := context.Background()
		cardID := insertTranslationCard(t, pool, rodzina, "kot", "кот", false, time.Now())
		race := startRaceOK(t, srv, subOla, rodzina, `{"direction":"ru-pl","target":10}`)
		joinRaceOK(t, srv, subAdam, rodzina, race.Id)

		attempt := "00000000-0000-0000-0000-000000000303"
		upperRaceID := strings.ToUpper(race.Id)
		body := fmt.Sprintf(`{"attemptId":%q,"cardId":%q,"progressVersion":0,"direction":"ru-pl","answer":"kot","raceId":%q}`, attempt, cardID, upperRaceID)
		resp1, err := srv.Handle(ctx, groupRequest("POST /v1/groups/{groupId}/reviews", subOla, body, map[string]string{"groupId": rodzina}))
		if err != nil || resp1.StatusCode != 201 {
			t.Fatalf("create with uppercase raceId failed: %v %d %s", err, resp1.StatusCode, resp1.Body)
		}
		var rev1 Review
		if err := json.Unmarshal([]byte(resp1.Body), &rev1); err != nil {
			t.Fatal(err)
		}
		if rev1.Race == nil || rev1.Race.RaceId != race.Id {
			t.Errorf("create raceId = %+v, want %q", rev1.Race, race.Id)
		}

		resp2, err := srv.Handle(ctx, groupRequest("POST /v1/groups/{groupId}/reviews", subOla, body, map[string]string{"groupId": rodzina}))
		if err != nil || resp2.StatusCode != 200 {
			t.Fatalf("replay with uppercase raceId failed: %v %d %s", err, resp2.StatusCode, resp2.Body)
		}
		var rev2 Review
		if err := json.Unmarshal([]byte(resp2.Body), &rev2); err != nil {
			t.Fatal(err)
		}
		if rev2.Race == nil || rev2.Race.RaceId != race.Id || rev2.Race.ScoreAfter != 1 {
			t.Errorf("replay race = %+v, want raceId=%q scoreAfter=1", rev2.Race, race.Id)
		}
	})

	t.Run("waiting race replay stays unscored even after second member joins", func(t *testing.T) {
		pool, srv, rodzina, _ := raceFixture(t)
		ctx := context.Background()
		cardID := insertTranslationCard(t, pool, rodzina, "kot", "кот", false, time.Now())
		race := startRaceOK(t, srv, subOla, rodzina, `{"direction":"ru-pl","target":10}`)

		attempt := "00000000-0000-0000-0000-000000000302"
		body := fmt.Sprintf(`{"attemptId":%q,"cardId":%q,"progressVersion":0,"direction":"ru-pl","answer":"kot","raceId":%q}`, attempt, cardID, race.Id)
		resp1, err := srv.Handle(ctx, groupRequest("POST /v1/groups/{groupId}/reviews", subOla, body, map[string]string{"groupId": rodzina}))
		if err != nil || resp1.StatusCode != 201 {
			t.Fatalf("waiting review failed: %v %d %s", err, resp1.StatusCode, resp1.Body)
		}
		joinRaceOK(t, srv, subAdam, rodzina, race.Id)

		resp2, err := srv.Handle(ctx, groupRequest("POST /v1/groups/{groupId}/reviews", subOla, body, map[string]string{"groupId": rodzina}))
		if err != nil || resp2.StatusCode != 200 {
			t.Fatalf("waiting replay failed: %v %d %s", err, resp2.StatusCode, resp2.Body)
		}
		var rev Review
		if err := json.Unmarshal([]byte(resp2.Body), &rev); err != nil {
			t.Fatalf("unmarshal: %v", err)
		}
		if rev.Race != nil {
			t.Errorf("waiting replay race = %+v, want nil", rev.Race)
		}
		var score int
		if err := pool.QueryRow(ctx, "SELECT score FROM race_participants WHERE race_id = $1 AND user_id = $2", race.Id, subOla).Scan(&score); err != nil {
			t.Fatal(err)
		}
		if score != 0 {
			t.Errorf("score = %d, want 0", score)
		}
	})
}

func TestRaceReviewConcurrent(t *testing.T) {
	t.Run("two participants at target-1 racing to win produce one winner", func(t *testing.T) {
		pool, srv, rodzina, _ := raceFixture(t)
		ctx := context.Background()
		cardID := insertTranslationCard(t, pool, rodzina, "kot", "кот", false, time.Now())
		race := startRaceOK(t, srv, subOla, rodzina, `{"direction":"ru-pl","target":5}`)
		joinRaceOK(t, srv, subAdam, rodzina, race.Id)
		if _, err := pool.Exec(ctx, "UPDATE race_participants SET score = 4 WHERE race_id = $1", race.Id); err != nil {
			t.Fatal(err)
		}

		subs := []string{subOla, subAdam}
		attempts := []string{"00000000-0000-0000-0000-000000000401", "00000000-0000-0000-0000-000000000402"}
		reviews := make([]Review, 2)
		statuses := make([]int, 2)
		start := make(chan struct{})
		var wg sync.WaitGroup
		for i := range 2 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				body := fmt.Sprintf(`{"attemptId":%q,"cardId":%q,"progressVersion":0,"direction":"ru-pl","answer":"kot","raceId":%q}`, attempts[i], cardID, race.Id)
				resp, err := srv.Handle(ctx, groupRequest("POST /v1/groups/{groupId}/reviews", subs[i], body, map[string]string{"groupId": rodzina}))
				if err != nil {
					t.Errorf("Handle(%s) error: %v", subs[i], err)
					return
				}
				statuses[i] = resp.StatusCode
				if err := json.Unmarshal([]byte(resp.Body), &reviews[i]); err != nil {
					t.Errorf("unmarshal(%s): %v", subs[i], err)
				}
			}()
		}
		close(start)
		wg.Wait()

		if statuses[0] != 201 || statuses[1] != 201 {
			t.Fatalf("statuses = %v, want [201 201]", statuses)
		}
		winners := 0
		unscored := 0
		for _, r := range reviews {
			if r.Race == nil {
				unscored++
			} else if r.Race.Status == Finished && r.Race.ScoreAfter == 5 {
				winners++
			}
		}
		if winners != 1 || unscored != 1 {
			t.Fatalf("winners=%d unscored=%d, want 1 and 1 (reviews=%+v)", winners, unscored, reviews)
		}
		var eventCount int
		if err := pool.QueryRow(ctx, "SELECT COUNT(*) FROM race_events WHERE race_id = $1", race.Id).Scan(&eventCount); err != nil {
			t.Fatal(err)
		}
		if eventCount != 1 {
			t.Errorf("eventCount = %d, want 1", eventCount)
		}
	})

	t.Run("same participant answering two cards concurrently loses no points", func(t *testing.T) {
		pool, srv, rodzina, _ := raceFixture(t)
		ctx := context.Background()
		c1 := insertTranslationCard(t, pool, rodzina, "kot", "кот", false, time.Now())
		c2 := insertTranslationCard(t, pool, rodzina, "pies", "собака", false, time.Now())
		race := startRaceOK(t, srv, subOla, rodzina, `{"direction":"ru-pl","target":10}`)
		joinRaceOK(t, srv, subAdam, rodzina, race.Id)

		cards := []struct {
			id, answer, attempt string
		}{
			{c1, "kot", "00000000-0000-0000-0000-000000000501"},
			{c2, "pies", "00000000-0000-0000-0000-000000000502"},
		}
		statuses := make([]int, 2)
		start := make(chan struct{})
		var wg sync.WaitGroup
		for i, c := range cards {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				body := fmt.Sprintf(`{"attemptId":%q,"cardId":%q,"progressVersion":0,"direction":"ru-pl","answer":%q,"raceId":%q}`, c.attempt, c.id, c.answer, race.Id)
				resp, err := srv.Handle(ctx, groupRequest("POST /v1/groups/{groupId}/reviews", subOla, body, map[string]string{"groupId": rodzina}))
				if err != nil {
					t.Errorf("Handle error: %v", err)
					return
				}
				statuses[i] = resp.StatusCode
			}()
		}
		close(start)
		wg.Wait()

		if statuses[0] != 201 || statuses[1] != 201 {
			t.Fatalf("statuses = %v, want [201 201]", statuses)
		}
		var score, events int
		if err := pool.QueryRow(ctx, "SELECT score FROM race_participants WHERE race_id = $1 AND user_id = $2", race.Id, subOla).Scan(&score); err != nil {
			t.Fatal(err)
		}
		if err := pool.QueryRow(ctx, "SELECT COUNT(*) FROM race_events WHERE race_id = $1", race.Id).Scan(&events); err != nil {
			t.Fatal(err)
		}
		if score != 2 || events != 2 {
			t.Errorf("score=%d events=%d, want 2 and 2", score, events)
		}
	})
}
