package api

import (
	"context"
	_ "embed"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/rustatian/jak-tam-to-slowo/backend/internal/apns"
)

var (
	errNotCurrent         = errors.New("the progress version is not current")
	errOtherCard          = errors.New("the attempt ID is stored for another card")
	errOtherRace          = errors.New("the attempt ID is stored for another race")
	errAskModel           = errors.New("the model must grade the answer")
	errCardNotFound       = errors.New("card not found")
	errRaceCardKind       = errors.New("only translation cards count in a race")
	errRaceDirection      = errors.New("direction must match the race direction")
	errNotRaceParticipant = errors.New("not a participant of this race")
	errAIGradeUnavailable = errors.New("AI grading unavailable")
)

// createReview grades an answer of the signed-in learner to a card of the group in the path, and counts it in the
// progress row of the learner for the card.
func (s *Server) createReview(w http.ResponseWriter, r *http.Request) {
	me, ok := s.member(w, r)
	if !ok {
		return
	}
	var body ReviewCreate
	if !decodeJSON(w, r, &body) {
		return
	}
	attempt, ok := parseUUID(body.AttemptId)
	if !ok {
		writeJSON(w, http.StatusBadRequest, Error{Message: "attemptId must be a UUID"})
		return
	}
	var raceID pgtype.UUID
	if body.RaceId != nil {
		raceID, ok = parseUUID(*body.RaceId)
		if !ok {
			writeJSON(w, http.StatusBadRequest, Error{Message: "raceId must be a UUID"})
			return
		}
	}
	cardID, cardValid := parseUUID(body.CardId)
	switch {
	case body.ProgressVersion < 0:
		writeJSON(w, http.StatusBadRequest, Error{Message: "progressVersion must be 0 or more"})
		return
	case !body.Direction.Valid():
		writeJSON(w, http.StatusBadRequest, Error{Message: "direction must be ru-pl or pl-ru"})
		return
	case utf8.RuneCountInString(body.Answer) > 500:
		writeJSON(w, http.StatusBadRequest, Error{Message: "answer must have at most 500 characters"})
		return
	case strings.ContainsRune(body.Answer, 0):
		writeJSON(w, http.StatusBadRequest, Error{Message: "answer must not contain null characters"})
		return
	}
	key := answerKey(body.Answer)
	useCache := key != "" && me.AiConsentAt != nil
	ctx := r.Context()
	groupID := r.PathValue("groupId")
	var review Review
	var status int
	var model *aiGrade // the grade of the AI model, nil before the call
	var asked Card     // the card for the call of the model
	var cacheHit bool
	lookupReplay := func(tx pgx.Tx) (found bool, err error) {
		var stored Grade
		var storedCardID pgtype.UUID
		err = tx.QueryRow(ctx, "SELECT grade, card_id FROM reviews WHERE user_id = $1 AND attempt_id = $2",
			me.Id, attempt).Scan(&stored, &storedCardID)
		if errors.Is(err, pgx.ErrNoRows) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		if !cardValid || storedCardID != cardID {
			return false, errOtherCard
		}
		var scored *RaceScore
		var ev RaceScore
		var storedRaceID pgtype.UUID
		err = tx.QueryRow(ctx,
			"SELECT e.race_id, e.delta, e.score_after, e.version, r.status, r.winner_id "+
				"FROM race_events e JOIN races r ON r.id = e.race_id "+
				"WHERE e.user_id = $1 AND e.attempt_id = $2",
			me.Id, attempt).Scan(&storedRaceID, &ev.Delta, &ev.ScoreAfter, &ev.Version, &ev.Status, &ev.WinnerId)
		switch {
		case err == nil:
			if body.RaceId == nil || storedRaceID != raceID {
				return false, errOtherRace
			}
			ev.RaceId = storedRaceID.String()
			scored = &ev
		case !errors.Is(err, pgx.ErrNoRows):
			return false, err
		}
		card, err := scanCard(tx.QueryRow(ctx, "SELECT "+cardColumns+" FROM cards WHERE group_id = $1 AND id = $2",
			groupID, cardID))
		if errors.Is(err, pgx.ErrNoRows) {
			return false, errCardNotFound
		}
		if err != nil {
			return false, err
		}
		review = Review{Grade: stored, Correction: gradeWithKey(card, body.Direction, key).Correction, Race: scored}
		status = http.StatusOK
		return true, nil
	}
	count := func(tx pgx.Tx) error {
		// A stored attempt gets its stored grade and counts nothing.
		found, err := lookupReplay(tx)
		if err != nil || found {
			return err
		}
		if !cardValid {
			return errCardNotFound
		}
		var version int
		// A card without a progress row of the learner has the version 0.
		var card Card
		var cachedGrade, cachedExplanation *string
		if model == nil && useCache {
			card, err = scanCard(tx.QueryRow(ctx,
				"SELECT "+cardColumns+", COALESCE(card_progress.version, 0), review_grade_cache.grade, review_grade_cache.explanation "+
					"FROM cards "+
					"LEFT JOIN card_progress ON card_progress.card_id = cards.id AND card_progress.user_id = $3 "+
					"LEFT JOIN review_grade_cache ON review_grade_cache.card_id = cards.id "+
					"AND review_grade_cache.direction = CASE WHEN cards.kind = 'grammar' THEN 'ru-pl' ELSE $4 END "+
					"AND review_grade_cache.answer_key = $5 "+
					"WHERE cards.group_id = $1 AND cards.id = $2 AND NOT cards.archived",
				groupID, cardID, me.Id, string(body.Direction), key), &version, &cachedGrade, &cachedExplanation)
		} else {
			cardQuery := "SELECT " + cardColumns + ", COALESCE(card_progress.version, 0) " +
				"FROM cards LEFT JOIN card_progress ON card_progress.card_id = cards.id AND card_progress.user_id = $3 " +
				"WHERE cards.group_id = $1 AND cards.id = $2 AND NOT cards.archived"
			// Serialize post-AI writes against patchCard and archiveCard so edits invalidate before stale grades can be cached.
			if model != nil {
				cardQuery += " FOR KEY SHARE OF cards"
			}
			card, err = scanCard(tx.QueryRow(ctx, cardQuery, groupID, cardID, me.Id), &version)
		}
		if errors.Is(err, pgx.ErrNoRows) {
			return errCardNotFound
		}
		if err != nil {
			return err
		}
		if version != body.ProgressVersion {
			found, err := lookupReplay(tx)
			if err != nil || found {
				return err
			}
			return errNotCurrent
		}
		var raceStatus RaceStatus
		var raceStartedAt *time.Time
		if body.RaceId != nil {
			if card.Kind != CardKindTranslation {
				return errRaceCardKind
			}
			var raceDir Direction
			err := tx.QueryRow(ctx,
				"SELECT direction, status, started_at FROM races WHERE group_id = $1 AND id = $2",
				groupID, raceID).Scan(&raceDir, &raceStatus, &raceStartedAt)
			if errors.Is(err, pgx.ErrNoRows) {
				return errRaceNotFound
			}
			if err != nil {
				return err
			}
			var participant bool
			if err := tx.QueryRow(ctx,
				"SELECT EXISTS (SELECT 1 FROM race_participants WHERE race_id = $1 AND user_id = $2)",
				raceID, me.Id).Scan(&participant); err != nil {
				return err
			}
			if !participant {
				return errNotRaceParticipant
			}
			if body.Direction != raceDir {
				return errRaceDirection
			}
		}
		review = gradeWithKey(card, body.Direction, key)
		status = http.StatusCreated
		writeCache := false
		if review.Grade == Again {
			switch {
			// The grade of the model counts only while no term matches the answer.
			case model != nil:
				review.Grade, review.Explanation = model.grade, &model.explanation
				writeCache = sameGradeInputs(asked, card)
			case cachedGrade != nil && cachedExplanation != nil:
				review.Grade, review.Explanation = Grade(*cachedGrade), cachedExplanation
				cacheHit = true
			case useCache:
				asked = card
				return errAskModel
			}
		}
		// Claim the attempt ID before updating progress so duplicate concurrent requests under READ COMMITTED
		// serialize here and replay cleanly without mutating card_progress twice.
		tag, err := tx.Exec(ctx, "INSERT INTO reviews (user_id, attempt_id, card_id, grade) VALUES ($1, $2, $3, $4) ON CONFLICT (user_id, attempt_id) DO NOTHING",
			me.Id, attempt, card.Id, review.Grade)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			found, err := lookupReplay(tx)
			if err != nil {
				return err
			}
			if found {
				return nil
			}
			return errOtherCard
		}
		now := s.now()
		// add is the counts and the time of this answer. Each grade that is not correct counts as a miss.
		add := progress{incorrect: 1, lastIncorrectAt: &now}
		if review.Grade == Correct {
			add = progress{correct: 1, lastCorrectAt: &now}
		}
		// Guard the progress version atomically; on conflict pgx.BeginFunc rolls back the reviews insert above.
		var rowsAffected int64
		if body.ProgressVersion == 0 {
			tag, execErr := tx.Exec(ctx, "INSERT INTO card_progress (user_id, card_id, correct, incorrect, last_correct_at, last_incorrect_at, version) "+
				"VALUES ($1, $2, $3, $4, $5, $6, 1) ON CONFLICT (card_id, user_id) DO NOTHING",
				me.Id, card.Id, add.correct, add.incorrect, add.lastCorrectAt, add.lastIncorrectAt)
			err = execErr
			rowsAffected = tag.RowsAffected()
		} else {
			tag, execErr := tx.Exec(ctx, "UPDATE card_progress SET "+
				"correct = card_progress.correct + $3, incorrect = card_progress.incorrect + $4, "+
				"last_correct_at = COALESCE($5, card_progress.last_correct_at), "+
				"last_incorrect_at = COALESCE($6, card_progress.last_incorrect_at), "+
				"version = card_progress.version + 1 "+
				"WHERE card_id = $1 AND user_id = $2 AND version = $7",
				card.Id, me.Id, add.correct, add.incorrect, add.lastCorrectAt, add.lastIncorrectAt, body.ProgressVersion)
			err = execErr
			rowsAffected = tag.RowsAffected()
		}
		if err != nil {
			return err
		}
		if rowsAffected == 0 {
			return errNotCurrent
		}
		if body.RaceId != nil && raceStatus == Open && raceStartedAt != nil {
			// Updating races.version first serializes concurrent scorers and cancellations via row lock.
			var newVersion, target int
			err := tx.QueryRow(ctx,
				"UPDATE races SET version = version + 1 "+
					"WHERE group_id = $1 AND id = $2 AND status = 'open' AND started_at IS NOT NULL "+
					"RETURNING version, target",
				groupID, raceID).Scan(&newVersion, &target)
			if err != nil && !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
			if err == nil {
				var oldScore int
				if err := tx.QueryRow(ctx,
					"SELECT score FROM race_participants WHERE race_id = $1 AND user_id = $2",
					raceID, me.Id).Scan(&oldScore); err != nil {
					return err
				}
				step := -1
				if review.Grade == Correct {
					step = 1
				}
				newScore := min(target, max(0, oldScore+step))
				delta := newScore - oldScore
				if _, err := tx.Exec(ctx,
					"UPDATE race_participants SET score = $3 WHERE race_id = $1 AND user_id = $2",
					raceID, me.Id, newScore); err != nil {
					return err
				}
				finalStatus := Open
				var winnerID *string
				if newScore == target {
					finalStatus = Finished
					winnerID = new(me.Id)
					if _, err := tx.Exec(ctx,
						"UPDATE races SET status = 'finished', winner_id = $3, finished_at = now() "+
							"WHERE group_id = $1 AND id = $2",
						groupID, raceID, me.Id); err != nil {
						return err
					}
				}
				if _, err := tx.Exec(ctx,
					"INSERT INTO race_events (race_id, version, user_id, attempt_id, card_id, grade, delta, score_after) "+
						"VALUES ($1, $2, $3, $4, $5, $6, $7, $8)",
					raceID, newVersion, me.Id, attempt, card.Id, review.Grade, delta, newScore); err != nil {
					return err
				}
				review.Race = &RaceScore{
					RaceId:     raceID.String(),
					Delta:      delta,
					ScoreAfter: newScore,
					Version:    newVersion,
					Status:     finalStatus,
					WinnerId:   winnerID,
				}
			}
		}
		if writeCache {
			return storeGradeCache(ctx, tx, card.Id, cacheDirection(card.Kind, body.Direction), key, *model, me.Id)
		}
		return nil
	}
	err := pgx.BeginFunc(ctx, s.DB, count)
	if errors.Is(err, errAskModel) {
		g, aiErr := s.gradeWithAI(ctx, me.Id, asked, body.Direction, body.Answer)
		if aiErr != nil {
			if !writeAILimitError(w, ctx, aiErr) {
				writeJSON(w, http.StatusServiceUnavailable, Error{Message: "AI grading is not available"})
			}
			return
		}
		model = &g
		err = pgx.BeginFunc(ctx, s.DB, count)
	}
	switch {
	case errors.Is(err, errCardNotFound):
		writeJSON(w, http.StatusNotFound, Error{Message: "card not found"})
	case errors.Is(err, errRaceNotFound):
		writeJSON(w, http.StatusNotFound, Error{Message: "race not found"})
	case errors.Is(err, errNotRaceParticipant):
		writeJSON(w, http.StatusForbidden, Error{Message: "not a participant of this race"})
	case errors.Is(err, errRaceCardKind):
		writeJSON(w, http.StatusBadRequest, Error{Message: "only translation cards count in a race"})
	case errors.Is(err, errRaceDirection):
		writeJSON(w, http.StatusBadRequest, Error{Message: "direction must match the race direction"})
	case errors.Is(err, errNotCurrent):
		writeJSON(w, http.StatusConflict, Error{Message: "progressVersion is not current"})
	case errors.Is(err, errOtherCard):
		writeJSON(w, http.StatusConflict, Error{Message: "attemptId is used for another card"})
	case errors.Is(err, errOtherRace):
		writeJSON(w, http.StatusConflict, Error{Message: "attemptId is used for another race"})
	case err != nil:
		serverError(w, r, me.Id, err)
	default:
		if status == http.StatusCreated && cacheHit {
			slog.InfoContext(ctx, "review grade cached", "sub", me.Id, "cardId", cardID.String(), "grade", review.Grade)
		}
		if status == http.StatusCreated && review.Race != nil && review.Race.Status == Finished {
			s.notifyRace(ctx, groupID, review.Race.RaceId, me.Id, me.DisplayName, apns.EventFinished, 0)
		}
		writeJSON(w, status, review)
	}
}

func cacheDirection(kind CardKind, direction Direction) Direction {
	if kind == CardKindGrammar {
		return RuPl
	}
	return direction
}

func sameGradeInputs(a, b Card) bool {
	if a.Kind != b.Kind || a.Pl != b.Pl || a.ExamplePl != b.ExamplePl || !slices.Equal(a.AlternativesPl, b.AlternativesPl) {
		return false
	}
	if a.Kind == CardKindGrammar {
		return a.Grammar.Hint == b.Grammar.Hint
	}
	return a.Ru == b.Ru && a.ExampleRu == b.ExampleRu && a.MeaningRu == b.MeaningRu && slices.Equal(a.AlternativesRu, b.AlternativesRu)
}

func storeGradeCache(ctx context.Context, tx pgx.Tx, cardID string, direction Direction, key string, g aiGrade, createdBy string) error {
	_, err := tx.Exec(ctx,
		"INSERT INTO review_grade_cache (card_id, direction, answer_key, grade, explanation, created_by) VALUES ($1, $2, $3, $4, $5, $6) "+
			"ON CONFLICT (card_id, direction, answer_key) DO NOTHING",
		cardID, direction, key, g.grade, g.explanation, createdBy)
	return err
}

// grade grades an answer to the card for the direction of the prompt. Only the terms of the answer side count. A
// grammar card always asks for the Polish text of the gap, so its answer side is Polish in each direction.
func grade(card Card, direction Direction, answer string) Review {
	return gradeWithKey(card, direction, answerKey(answer))
}

func gradeWithKey(card Card, direction Direction, key string) Review {
	polish := direction == RuPl || card.Kind == CardKindGrammar
	terms := append([]string{card.Ru}, card.AlternativesRu...)
	if polish {
		terms = append([]string{card.Pl}, card.AlternativesPl...)
	}
	if slices.ContainsFunc(terms, func(term string) bool { return answerKey(term) == key }) {
		return Review{Grade: Correct, Correction: terms[0]}
	}
	// A learner without a Polish keyboard types the nine Polish letters without their marks.
	if polish {
		stripped := polishBase.Replace(key)
		if i := slices.IndexFunc(terms, func(term string) bool { return searchKey(term) == stripped }); i >= 0 {
			return Review{Grade: Almost, Correction: terms[i]}
		}
	}
	return Review{Grade: Again, Correction: terms[0]}
}

// gradePrompt is the system prompt of a grade of the AI model for a translation card.
//
//go:embed grade_prompt.txt
var gradePrompt string

// gradeGrammarPrompt is the system prompt of a grade of the AI model for a grammar card.
//
//go:embed grade_grammar_prompt.txt
var gradeGrammarPrompt string

// gradeProperties is the JSON schema properties for an AI grade.
const gradeProperties = `{"explanation":{"type":"string"},"grade":{"type":"string","enum":["correct","almost","again"]}}`

// gradeSchema is the JSON schema of the answer of a grade of the AI model. propertyOrdering puts explanation before
// grade so the model writes the reason before it selects the grade.
var gradeSchema = map[string]any{
	"type":                 "object",
	"properties":           jsontext.Value(gradeProperties),
	"propertyOrdering":     []any{"explanation", "grade"},
	"required":             []any{"explanation", "grade"},
	"additionalProperties": false,
}

// aiGrade is the grade of the AI model for one answer.
type aiGrade struct {
	grade       Grade
	explanation string
}

// gradeOutcome checks the answer of the call for a grade. cause names the first broken rule for the log, and it is
// empty for a valid answer.
func gradeOutcome(resp AIResponse, callErr error) (g aiGrade, cause string) {
	switch {
	case callErr != nil:
		return aiGrade{}, "call"
	// A blocked prompt or safety stop can still carry text, so refusal is checked first.
	case isRefusal(resp):
		return aiGrade{}, "refusal"
	case resp.FinishReason != "STOP":
		return aiGrade{}, "finish reason"
	}
	var answer struct {
		Grade       string `json:"grade"`
		Explanation string `json:"explanation"`
	}
	if err := json.Unmarshal([]byte(resp.Text), &answer, json.RejectUnknownMembers(true)); err != nil {
		return aiGrade{}, "not the JSON of the schema"
	}
	g = aiGrade{grade: Grade(strings.ToLower(answer.Grade)), explanation: strings.TrimSpace(answer.Explanation)}
	if !g.grade.Valid() {
		return aiGrade{}, "grade"
	}
	if n := utf8.RuneCountInString(g.explanation); n < 1 || n > 500 {
		return aiGrade{}, "explanation"
	}
	return g, ""
}

// gradeWithAI asks the AI model for a grade of the answer to the card for the direction, and writes one log line. A
// grammar card gets the grammar prompt, the grammar schema and an input without the direction, because it always asks
// for the Polish text of the gap. It returns an error when AI is unavailable, rate-limited, or breaks gradeOutcome.
func (s *Server) gradeWithAI(ctx context.Context, sub string, card Card, direction Direction, answer string) (aiGrade, error) {
	if s.AI == nil {
		return aiGrade{}, errAIGradeUnavailable
	}
	slot, err := s.acquireAISlot(ctx, sub)
	if err != nil {
		return aiGrade{}, err
	}
	defer slot.release()
	system, input := gradePrompt, any(nil)
	if card.Kind == CardKindGrammar {
		// The input has no slots and no topic, because they name the form of pl, and the grade must accept each
		// correct form of the word of pl.
		var grammar struct {
			Card struct {
				ExamplePl      string   `json:"examplePl"`
				Hint           string   `json:"hint"`
				Pl             string   `json:"pl"`
				AlternativesPl []string `json:"alternativesPl"`
			} `json:"card"`
			Answer string `json:"answer"`
		}
		c := &grammar.Card
		c.ExamplePl = card.ExamplePl
		c.Hint = card.Grammar.Hint
		c.Pl = card.Pl
		c.AlternativesPl = card.AlternativesPl
		grammar.Answer = answer
		system, input = gradeGrammarPrompt, grammar
	} else {
		// The members have the names and the order of the input of the old app.
		var translation struct {
			Card struct {
				Pl             string   `json:"pl"`
				Ru             string   `json:"ru"`
				ExamplePl      string   `json:"examplePl"`
				ExampleRu      string   `json:"exampleRu"`
				MeaningRu      string   `json:"meaningRu"`
				AlternativesPl []string `json:"alternativesPl"`
				AlternativesRu []string `json:"alternativesRu"`
			} `json:"card"`
			Direction Direction `json:"direction"`
			Answer    string    `json:"answer"`
		}
		c := &translation.Card
		c.Pl = card.Pl
		c.Ru = card.Ru
		c.ExamplePl = card.ExamplePl
		c.ExampleRu = card.ExampleRu
		c.MeaningRu = card.MeaningRu
		c.AlternativesPl = card.AlternativesPl
		c.AlternativesRu = card.AlternativesRu
		translation.Direction, translation.Answer = direction, answer
		input = translation
	}
	// The texts of a stored card and of a decoded body are valid UTF-8, so the input always marshals.
	text, _ := json.Marshal(input)
	callCtx, cancel := context.WithTimeout(ctx, 45*time.Second)
	start := time.Now()
	resp, callErr := s.AI(callCtx, AIRequest{Model: s.aiModel(), Effort: "MEDIUM", MaxTokens: 64000, System: system, Schema: gradeSchema, Input: string(text)})
	duration := time.Since(start)
	cancel()
	g, cause := gradeOutcome(resp, callErr)
	logAICall(ctx, "review grade", sub, "", cause, resp, duration, callErr)
	if cause != "" {
		return aiGrade{}, errAIGradeUnavailable
	}
	return g, nil
}
