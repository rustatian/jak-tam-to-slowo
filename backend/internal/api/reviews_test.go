package api

import (
	"cmp"
	"context"
	"encoding/json/v2"
	"maps"
	"net/http"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

func TestGrade(t *testing.T) {
	slowo := Card{Pl: "Słowo", Ru: "Слово", AlternativesPl: []string{"Wyraz"}, AlternativesRu: []string{"словечко"}}
	zolw := Card{Pl: "Żółw", Ru: "Черепаха", AlternativesPl: []string{}, AlternativesRu: []string{}}
	tests := []struct {
		name           string
		card           Card
		direction      Direction
		answer         string
		wantGrade      Grade
		wantCorrection string
	}{
		{name: "Polish case and spaces at the ends", card: slowo, direction: RuPl, answer: " słowo ", wantGrade: Correct, wantCorrection: "Słowo"},
		{name: "Russian case and spaces at the ends", card: slowo, direction: PlRu, answer: "  СЛОВО  ", wantGrade: Correct, wantCorrection: "Слово"},
		{name: "a decomposed Polish answer", card: zolw, direction: RuPl, answer: "z\u0307o\u0301łw", wantGrade: Correct, wantCorrection: "Żółw"},
		{name: "a run of white space in an expression", card: Card{Pl: "Zielona herbata", Ru: "Зелёный чай"}, direction: RuPl, answer: " ZIELONA \n HERBATA ", wantGrade: Correct, wantCorrection: "Zielona herbata"},
		{name: "a Polish alternative", card: slowo, direction: RuPl, answer: " WYRAZ ", wantGrade: Correct, wantCorrection: "Słowo"},
		{name: "a Russian alternative", card: slowo, direction: PlRu, answer: "словечко", wantGrade: Correct, wantCorrection: "Слово"},
		{name: "е for ё", card: Card{Pl: "Zielony", Ru: "Зелёный"}, direction: PlRu, answer: "зеленый", wantGrade: Correct, wantCorrection: "Зелёный"},
		{name: "a missing ł", card: slowo, direction: RuPl, answer: "slowo", wantGrade: Almost, wantCorrection: "Słowo"},
		{name: "missing ż, ó and ł", card: zolw, direction: RuPl, answer: "zolw", wantGrade: Almost, wantCorrection: "Żółw"},
		{name: "a missing ó in an alternative gives that alternative", card: Card{Pl: "Słowo", Ru: "Слово", AlternativesPl: []string{"Słówko"}}, direction: RuPl, answer: "słowko", wantGrade: Almost, wantCorrection: "Słówko"},
		{name: "the first term that matches is the correction", card: Card{Pl: "Słowo", Ru: "Слово", AlternativesPl: []string{"Słówo"}}, direction: RuPl, answer: "slowo", wantGrade: Almost, wantCorrection: "Słowo"},
		{name: "an exact alternative wins over an almost term", card: Card{Pl: "Słowo", Ru: "Слово", AlternativesPl: []string{"slowo"}}, direction: RuPl, answer: "slowo", wantGrade: Correct, wantCorrection: "Słowo"},
		{name: "an extra Polish mark is almost", card: Card{Pl: "Dom", Ru: "Дом"}, direction: RuPl, answer: "dóm", wantGrade: Almost, wantCorrection: "Dom"},
		{name: "a Russian term with Polish letters has no almost grade", card: Card{Pl: "Żabka", Ru: "Żabka"}, direction: PlRu, answer: "zabka", wantGrade: Again, wantCorrection: "Żabka"},
		{name: "и for й is again", card: Card{Pl: "Mój", Ru: "Мой"}, direction: PlRu, answer: "мои", wantGrade: Again, wantCorrection: "Мой"},
		{name: "a Russian answer in the Polish direction", card: slowo, direction: RuPl, answer: "Слово", wantGrade: Again, wantCorrection: "Słowo"},
		{name: "a Polish alternative in the Russian direction", card: slowo, direction: PlRu, answer: "Wyraz", wantGrade: Again, wantCorrection: "Слово"},
		{name: "an empty answer", card: slowo, direction: RuPl, answer: "", wantGrade: Again, wantCorrection: "Słowo"},
		{name: "only white space", card: slowo, direction: PlRu, answer: " \t\n ", wantGrade: Again, wantCorrection: "Слово"},
		{name: "punctuation is a difference", card: slowo, direction: RuPl, answer: "słowo.", wantGrade: Again, wantCorrection: "Słowo"},
		{name: "a mark that is not Polish is again", card: Card{Pl: "Exposé", Ru: "Экспозе"}, direction: RuPl, answer: "expose", wantGrade: Again, wantCorrection: "Exposé"},
		{name: "an empty answer to a grammar card is again in the Russian direction", card: cardG1(), direction: PlRu, answer: "", wantGrade: Again, wantCorrection: "psy"},
		{name: "a grammar answer without a Polish mark is almost in the Russian direction", card: Card{Kind: CardKindGrammar, Pl: "kupuję"}, direction: PlRu, answer: "kupuje", wantGrade: Almost, wantCorrection: "kupuję"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := grade(tt.card, tt.direction, tt.answer)
			if got.Grade != tt.wantGrade || got.Correction != tt.wantCorrection {
				t.Errorf("grade(%q) = %+v, want {Grade:%s Correction:%s}", tt.answer, got, tt.wantGrade, tt.wantCorrection)
			}
		})
	}
}

func TestGradeOutcome(t *testing.T) {
	// text is an answer of the model that ends normally.
	text := func(s string) AIResponse { return AIResponse{FinishReason: "STOP", Text: s} }
	const dobrze = `{"grade":"correct","explanation":"Dobrze."}`
	tests := []struct {
		name      string
		answer    AIResponse
		callErr   error
		want      aiGrade
		wantCause string
	}{
		{name: "a grade correct", answer: text(dobrze), want: aiGrade{grade: Correct, explanation: "Dobrze."}},
		{name: "a grade almost", answer: text(`{"grade":"almost","explanation":"Popraw literę ł."}`), want: aiGrade{grade: Almost, explanation: "Popraw literę ł."}},
		{name: "a grade again", answer: text(`{"grade":"again","explanation":"To inne słowo."}`), want: aiGrade{grade: Again, explanation: "To inne słowo."}},
		{name: "a grade with a capital letter", answer: text(`{"grade":"Correct","explanation":"Dobrze."}`), want: aiGrade{grade: Correct, explanation: "Dobrze."}},
		{name: "spaces at the ends of the explanation", answer: text(`{"grade":"correct","explanation":" Dobrze. "}`), want: aiGrade{grade: Correct, explanation: "Dobrze."}},
		{name: "a line break in the explanation", answer: text(`{"grade":"again","explanation":"To inne słowo.\nSpróbuj jeszcze raz."}`),
			want: aiGrade{grade: Again, explanation: "To inne słowo.\nSpróbuj jeszcze raz."}},
		{name: "an explanation of 500 letters", answer: text(`{"grade":"correct","explanation":"` + strings.Repeat("ą", 500) + `"}`),
			want: aiGrade{grade: Correct, explanation: strings.Repeat("ą", 500)}},
		{name: "an explanation of 501 letters", answer: text(`{"grade":"correct","explanation":"` + strings.Repeat("ą", 501) + `"}`), wantCause: "explanation"},
		{name: "a blank explanation", answer: text(`{"grade":"correct","explanation":" "}`), wantCause: "explanation"},
		{name: "a grade outside the three", answer: text(`{"grade":"good","explanation":"Dobrze."}`), wantCause: "grade"},
		{name: "a text that is not JSON", answer: text("Dobrze."), wantCause: "not the JSON of the schema"},
		{name: "an unknown JSON field", answer: text(`{"grade":"correct","explanation":"Dobrze.","extra":"x"}`), wantCause: "not the JSON of the schema"},
		{name: "a safety refusal", answer: AIResponse{FinishReason: "SAFETY", Text: dobrze}, wantCause: "refusal"},
		{name: "a blocked prompt", answer: AIResponse{BlockedReason: "PROHIBITED_CONTENT"}, wantCause: "refusal"},
		{name: "the output limit", answer: AIResponse{FinishReason: "MAX_TOKENS", Text: dobrze}, wantCause: "finish reason"},
		{name: "a continuation stop", answer: AIResponse{FinishReason: "CONTINUATION", Text: dobrze}, wantCause: "finish reason"},
		{name: "a failed call", callErr: &AIError{Status: 503}, wantCause: "call"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, cause := gradeOutcome(tt.answer, tt.callErr)
			if got != tt.want || cause != tt.wantCause {
				t.Errorf("gradeOutcome = %+v, %q, want %+v, %q", got, cause, tt.want, tt.wantCause)
			}
		})
	}
}

func TestGradeRequest(t *testing.T) {
	// propertyOrdering puts explanation before grade so the model writes the reason before selecting the grade.
	const reasonFirst = `{"additionalProperties":false,"properties":{"explanation":{"type":"string"},"grade":{"type":"string","enum":["correct","almost","again"]}},"propertyOrdering":["explanation","grade"],"required":["explanation","grade"],"type":"object"}`
	dom := Card{Pl: "Dom", Ru: "Дом", ExamplePl: "To jest dom.", ExampleRu: "Это дом.", MeaningRu: "здание", AlternativesPl: []string{"Budynek"}}
	tests := []struct {
		name       string
		card       Card
		direction  Direction
		wantSystem string
		wantSchema string
		wantInput  string // the user message
	}{
		{name: "ru-pl", card: dom, direction: RuPl, wantSystem: gradePrompt, wantSchema: reasonFirst,
			wantInput: `{"card":{"pl":"Dom","ru":"Дом","examplePl":"To jest dom.","exampleRu":"Это дом.","meaningRu":"здание","alternativesPl":["Budynek"],"alternativesRu":[]},"direction":"ru-pl","answer":" Chata "}`},
		{name: "pl-ru", card: dom, direction: PlRu, wantSystem: gradePrompt, wantSchema: reasonFirst,
			wantInput: `{"card":{"pl":"Dom","ru":"Дом","examplePl":"To jest dom.","exampleRu":"Это дом.","meaningRu":"здание","alternativesPl":["Budynek"],"alternativesRu":[]},"direction":"pl-ru","answer":" Chata "}`},
		{name: "a grammar card", card: cardG1(), direction: PlRu, wantSystem: gradeGrammarPrompt, wantSchema: reasonFirst,
			wantInput: `{"card":{"examplePl":"Na podwórku biegają dwa ___.","hint":"(pies)","pl":"psy","alternativesPl":[]},"answer":" Chata "}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var calls []AIRequest
			var deadline time.Time
			var hasDeadline bool
			srv := &Server{AI: func(ctx context.Context, req AIRequest) (AIResponse, error) {
				calls = append(calls, req)
				deadline, hasDeadline = ctx.Deadline()
				return AIResponse{FinishReason: "STOP", Text: `{"grade":"correct","explanation":"Dobrze."}`}, nil
			}}

			before := time.Now()
			got, err := srv.gradeWithAI(t.Context(), subOla, tt.card, tt.direction, " Chata ")
			after := time.Now()
			if want := (aiGrade{grade: Correct, explanation: "Dobrze."}); got != want || err != nil {
				t.Errorf("gradeWithAI = %+v, err=%v, want %+v, nil", got, err, want)
			}
			if len(calls) != 1 {
				t.Fatalf("calls = %d, want 1", len(calls))
			}
			req := calls[0]
			gotSchema, err := json.Marshal(req.Schema, json.Deterministic(true))
			if err != nil {
				t.Fatal(err)
			}
			if string(gotSchema) != tt.wantSchema {
				t.Errorf("schema = %s, want %s", gotSchema, tt.wantSchema)
			}
			req.Schema = nil
			if want := (AIRequest{Model: "gemini-helium", Effort: "MEDIUM", MaxTokens: 64000, System: tt.wantSystem, Input: tt.wantInput}); !reflect.DeepEqual(req, want) {
				t.Errorf("request = %+v, want %+v", req, want)
			}
			if earliest, latest := before.Add(45*time.Second), after.Add(45*time.Second); !hasDeadline || deadline.Before(earliest) || deadline.After(latest) {
				t.Errorf("deadline = %v (set: %t), want from %v to %v", deadline, hasDeadline, earliest, latest)
			}
		})
	}
}

// The attempt IDs of the review tests.
const (
	attemptA1 = "00000000-0000-0000-0000-0000000000a1"
	attemptA2 = "00000000-0000-0000-0000-0000000000a2"
)

// giveConsent gives Ola of groupFixture the AI consent.
const giveConsent = "UPDATE users SET ai_consent_at = now() WHERE id = '" + subOla + "';"

// modelAnswer is an answer of the model with the grade g and the explanation e.
func modelAnswer(g, e string) AIResponse {
	return AIResponse{FinishReason: "STOP", Text: `{"grade":"` + g + `","explanation":"` + e + `"}`}
}

// reviewBody is the JSON body of a review with the five members.
func reviewBody(attemptID, cardID string, progressVersion int, direction Direction, answer string) string {
	// A ReviewCreate always marshals.
	b, _ := json.Marshal(ReviewCreate{AttemptId: attemptID, CardId: cardID, ProgressVersion: progressVersion, Direction: direction, Answer: answer})
	return string(b)
}

// reviewRow is a row of the table reviews.
type reviewRow struct {
	userID, attemptID, cardID string
	grade                     Grade
}

// reviewRows reads all reviews rows.
func reviewRows(t *testing.T, pool *pgxpool.Pool) map[reviewRow]bool {
	t.Helper()
	rows, err := pool.Query(t.Context(), "SELECT user_id, attempt_id::text, card_id::text, grade FROM reviews")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	m := map[reviewRow]bool{}
	for rows.Next() {
		var r reviewRow
		if err := rows.Scan(&r.userID, &r.attemptID, &r.cardID, &r.grade); err != nil {
			t.Fatal(err)
		}
		m[r] = true
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return m
}

// progressKey names the progress row of a learner for a card.
type progressKey struct{ userID, cardID string }

// progressRows reads all progress rows.
func progressRows(t *testing.T, pool *pgxpool.Pool) map[progressKey]progress {
	t.Helper()
	rows, err := pool.Query(t.Context(), "SELECT user_id, card_id, correct, incorrect, last_correct_at, last_incorrect_at, version FROM card_progress")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	m := map[progressKey]progress{}
	for rows.Next() {
		var k progressKey
		var p progress
		if err := rows.Scan(&k.userID, &k.cardID, &p.correct, &p.incorrect, &p.lastCorrectAt, &p.lastIncorrectAt, &p.version); err != nil {
			t.Fatal(err)
		}
		m[k] = p
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return m
}

// equalProgress compares the times by instant.
func equalProgress(a, b progress) bool {
	equalTime := func(x, y *time.Time) bool { return x == nil && y == nil || x != nil && y != nil && x.Equal(*y) }
	return a.correct == b.correct && a.incorrect == b.incorrect && a.version == b.version &&
		equalTime(a.lastCorrectAt, b.lastCorrectAt) && equalTime(a.lastIncorrectAt, b.lastIncorrectAt)
}

// wantProgress is the progress row of the caller for the card of the row after the request. A time is "new" for a
// time of the request, "kept" for the time that the setup stored, and empty for NULL. The zero value is no row,
// because a row that progressRows does not have reads as the zero progress.
type wantProgress struct {
	correct, incorrect             int
	lastCorrectAt, lastIncorrectAt string
	version                        int
}

// checkProgress checks the row got against want. setup is the row before the request. A new time is not more than
// 1 second before start and not more than 1 second after end.
func checkProgress(t *testing.T, got, setup progress, want wantProgress, start, end time.Time) {
	t.Helper()
	if got.correct != want.correct || got.incorrect != want.incorrect || got.version != want.version {
		t.Errorf("progress = (%d, %d, version %d), want (%d, %d, version %d)", got.correct, got.incorrect, got.version, want.correct, want.incorrect, want.version)
	}
	checkTime := func(column string, got, setup *time.Time, want string) {
		var ok bool
		switch want {
		case "":
			ok = got == nil
		case "new":
			ok = got != nil && !got.Before(start.Add(-time.Second)) && !got.After(end.Add(time.Second))
		case "kept":
			ok = got != nil && setup != nil && got.Equal(*setup)
		}
		if !ok {
			t.Errorf("%s = %v, want %q (setup %v, request from %v to %v)", column, got, want, setup, start, end)
		}
	}
	checkTime("last_correct_at", got.lastCorrectAt, setup.lastCorrectAt, want.lastCorrectAt)
	checkTime("last_incorrect_at", got.lastIncorrectAt, setup.lastIncorrectAt, want.lastIncorrectAt)
}

func TestCreateReview(t *testing.T) {
	// addProgress takes the rows (learner, card, correct, incorrect, last correct, last incorrect, version).
	const addProgress = "INSERT INTO card_progress (user_id, card_id, correct, incorrect, last_correct_at, last_incorrect_at, version) VALUES "
	// addReview takes the rows (learner, attempt, card, grade).
	const addReview = "INSERT INTO reviews (user_id, attempt_id, card_id, grade) VALUES "
	const (
		attemptRule   = `{"message":"attemptId must be a UUID"}`
		versionRule   = `{"message":"progressVersion must be 0 or more"}`
		directionRule = `{"message":"direction must be ru-pl or pl-ru"}`
		answerRule    = `{"message":"answer must have at most 500 characters"}`
		notCurrent    = `{"message":"progressVersion is not current"}`
		otherCard     = `{"message":"attemptId is used for another card"}`
		noAIGrade     = `{"message":"AI grading is not available"}`
	)
	// modelInput is the input of the model for the answer chata to K1 in the direction ru-pl.
	const modelInput = `{"card":{"pl":"dom","ru":"дом","examplePl":"To jest dom.","exampleRu":"Это дом.","meaningRu":"здание","alternativesPl":["domek"],"alternativesRu":["жилище"]},"direction":"ru-pl","answer":"chata"}`
	tests := []struct {
		name        string
		setup       string // the SQL text that runs after groupFixture and cardFixture
		sub         string
		card        string // the card of wantRow; K1 when empty
		body        string
		nilAI       bool
		model       AIResponse // the answer of the fake model
		modelErr    error
		duringModel string // the SQL text that the fake model runs before it answers
		wantStatus  int
		wantBody    string // the body for a status that is not 200 or 201
		wantReview  Review // the body for 200 and 201
		wantRow     wantProgress
		wantCalls   int    // the calls of the model
		wantInput   string // the input of the model; modelInput when empty
	}{
		{name: "the first correct answer makes the progress row", sub: subOla, body: reviewBody(attemptA1, cardK1.Id, 0, RuPl, "dom"),
			wantStatus: 201, wantReview: Review{Grade: Correct, Correction: "dom"}, wantRow: wantProgress{1, 0, "new", "", 1}},
		{name: "the first miss makes the progress row", sub: subOla, body: reviewBody(attemptA1, cardK1.Id, 0, RuPl, "kot"),
			wantStatus: 201, wantReview: Review{Grade: Again, Correction: "dom"}, wantRow: wantProgress{0, 1, "", "new", 1}},
		{name: "an almost answer counts as a miss", sub: subOla, body: reviewBody(attemptA1, cardK1.Id, 0, RuPl, "dóm"),
			wantStatus: 201, wantReview: Review{Grade: Almost, Correction: "dom"}, wantRow: wantProgress{0, 1, "", "new", 1}},
		{name: "an empty answer counts as a miss", sub: subOla, body: reviewBody(attemptA1, cardK1.Id, 0, RuPl, ""),
			wantStatus: 201, wantReview: Review{Grade: Again, Correction: "dom"}, wantRow: wantProgress{0, 1, "", "new", 1}},
		{name: "a correct answer in the Russian direction", sub: subOla, body: reviewBody(attemptA1, cardK1.Id, 0, PlRu, "ДОМ"),
			wantStatus: 201, wantReview: Review{Grade: Correct, Correction: "дом"}, wantRow: wantProgress{1, 0, "new", "", 1}},
		{name: "a correct answer after a miss keeps the time of the miss", sub: subOla, body: reviewBody(attemptA1, cardK1.Id, 1, RuPl, "dom"),
			setup:      addProgress + "('" + subOla + "', '00000000-0000-0000-0000-000000000001', 0, 1, NULL, now() - interval '1 hour', 1)",
			wantStatus: 201, wantReview: Review{Grade: Correct, Correction: "dom"}, wantRow: wantProgress{1, 1, "new", "kept", 2}},
		// After 2 correct answers the card waits 3 days, so it is not due.
		{name: "a miss on a card that is not due keeps the time of the correct answer", sub: subOla, body: reviewBody(attemptA1, cardK1.Id, 2, RuPl, "kot"),
			setup:      addProgress + "('" + subOla + "', '00000000-0000-0000-0000-000000000001', 2, 0, now() - interval '2 days', NULL, 2)",
			wantStatus: 201, wantReview: Review{Grade: Again, Correction: "dom"}, wantRow: wantProgress{2, 1, "kept", "new", 3}},
		{name: "the progress of another learner stays", sub: subOla, body: reviewBody(attemptA1, cardK1.Id, 0, RuPl, "dom"),
			setup:      addProgress + "('" + subAdam + "', '00000000-0000-0000-0000-000000000001', 3, 1, now() - interval '1 day', now() - interval '2 days', 4)",
			wantStatus: 201, wantReview: Review{Grade: Correct, Correction: "dom"}, wantRow: wantProgress{1, 0, "new", "", 1}},
		{name: "an answer of 500 characters outside the BMP passes", sub: subOla, body: reviewBody(attemptA1, cardK1.Id, 0, RuPl, strings.Repeat("\U0001F600", 500)),
			wantStatus: 201, wantReview: Review{Grade: Again, Correction: "dom"}, wantRow: wantProgress{0, 1, "", "new", 1}},
		{name: "a body that is not JSON", sub: subOla, body: `{`, wantStatus: 400, wantBody: notJSON},
		{name: "a negative progress version", sub: subOla, body: reviewBody(attemptA1, cardK1.Id, -1, RuPl, "dom"), wantStatus: 400, wantBody: versionRule},
		{name: "a direction outside the two values", sub: subOla, body: reviewBody(attemptA1, cardK1.Id, 0, "en-pl", "dom"), wantStatus: 400, wantBody: directionRule},
		{name: "a body without a direction", sub: subOla, body: `{"attemptId":"00000000-0000-0000-0000-0000000000a1","cardId":"00000000-0000-0000-0000-000000000001","progressVersion":0,"answer":"dom"}`,
			wantStatus: 400, wantBody: directionRule},
		{name: "an answer of 501 characters", sub: subOla, body: reviewBody(attemptA1, cardK1.Id, 0, RuPl, strings.Repeat("a", 501)), wantStatus: 400, wantBody: answerRule},
		{name: "an answer with a null character is rejected", setup: giveConsent, sub: subOla, body: reviewBody(attemptA1, cardK1.Id, 0, RuPl, "chata\x00"),
			wantStatus: 400, wantBody: `{"message":"answer must not contain null characters"}`},
		{name: "the first broken rule gives the text", sub: subOla, body: reviewBody(attemptA1, cardK1.Id, -1, "en-pl", "dom"), wantStatus: 400, wantBody: versionRule},
		{name: "a body without an attempt ID", sub: subOla, body: `{"cardId":"00000000-0000-0000-0000-000000000001","progressVersion":0,"direction":"ru-pl","answer":"dom"}`,
			wantStatus: 400, wantBody: attemptRule},
		{name: "the attempt ID is the first rule", sub: subOla, body: reviewBody("abc", cardK1.Id, -1, RuPl, "dom"), wantStatus: 400, wantBody: attemptRule},
		{name: "a card ID that is not a UUID", sub: subOla, body: reviewBody(attemptA1, "abc", 0, RuPl, "dom"), wantStatus: 404, wantBody: cardNotFound},
		{name: "a card that does not exist", sub: subOla, body: reviewBody(attemptA1, "00000000-0000-0000-0000-000000000009", 0, RuPl, "dom"), wantStatus: 404, wantBody: cardNotFound},
		{name: "an archived card", sub: subOla, body: reviewBody(attemptA1, cardK2.Id, 0, RuPl, "dom"), wantStatus: 404, wantBody: cardNotFound},
		{name: "a card of another group", sub: subOla, body: reviewBody(attemptA1, cardK3.Id, 0, RuPl, "dom"), wantStatus: 404, wantBody: cardNotFound},
		{name: "a grammar card takes the Polish answer in the Russian direction", setup: grammarFixture, sub: subOla, card: cardG1().Id,
			body: reviewBody(attemptA1, cardG1().Id, 0, PlRu, "psy"), wantStatus: 201, wantReview: Review{Grade: Correct, Correction: "psy"}, wantRow: wantProgress{1, 0, "new", "", 1}},
		{name: "the model grades an answer to a grammar card with the grammar input", setup: giveConsent + grammarFixture, sub: subOla, card: cardG1().Id,
			body:  reviewBody(attemptA1, cardG1().Id, 0, RuPl, "piesy"),
			model: modelAnswer("again", "W liczbie mnogiej „pies” traci „e”: psy."), wantInput: `{"card":{"examplePl":"Na podwórku biegają dwa ___.","hint":"(pies)","pl":"psy","alternativesPl":[]},"answer":"piesy"}`,
			wantStatus: 201, wantReview: Review{Grade: Again, Correction: "psy", Explanation: new("W liczbie mnogiej „pies” traci „e”: psy.")}, wantRow: wantProgress{0, 1, "", "new", 1}, wantCalls: 1},
		{name: "a repeat of a grammar card in the Russian direction gives the Polish answer", sub: subOla, card: cardG1().Id, body: reviewBody(attemptA1, cardG1().Id, 0, PlRu, "piesy"),
			setup: grammarFixture + ";" + addProgress + "('" + subOla + "', '00000000-0000-0000-0000-000000000011', 0, 1, NULL, now() - interval '1 hour', 1);" +
				addReview + "('" + subOla + "', '00000000-0000-0000-0000-0000000000a1', '00000000-0000-0000-0000-000000000011', 'again')",
			wantStatus: 200, wantReview: Review{Grade: Again, Correction: "psy"}, wantRow: wantProgress{0, 1, "", "kept", 1}},
		{name: "the version 0 for a card with a progress row", sub: subOla, body: reviewBody(attemptA1, cardK1.Id, 0, RuPl, "dom"),
			setup:      addProgress + "('" + subOla + "', '00000000-0000-0000-0000-000000000001', 1, 0, now() - interval '2 days', NULL, 1)",
			wantStatus: 409, wantBody: notCurrent, wantRow: wantProgress{1, 0, "kept", "", 1}},
		{name: "an old version", sub: subOla, body: reviewBody(attemptA1, cardK1.Id, 2, RuPl, "dom"),
			setup:      addProgress + "('" + subOla + "', '00000000-0000-0000-0000-000000000001', 2, 1, now() - interval '2 days', now() - interval '3 days', 3)",
			wantStatus: 409, wantBody: notCurrent, wantRow: wantProgress{2, 1, "kept", "kept", 3}},
		{name: "a version for a card without a progress row", sub: subOla, body: reviewBody(attemptA1, cardK1.Id, 1, RuPl, "dom"), wantStatus: 409, wantBody: notCurrent},
		{name: "a repeat gives the stored grade and counts nothing", sub: subOla, body: reviewBody(attemptA1, cardK1.Id, 0, RuPl, "dom"),
			setup: addProgress + "('" + subOla + "', '00000000-0000-0000-0000-000000000001', 1, 0, now() - interval '1 hour', NULL, 1);" +
				addReview + "('" + subOla + "', '00000000-0000-0000-0000-0000000000a1', '00000000-0000-0000-0000-000000000001', 'correct')",
			wantStatus: 200, wantReview: Review{Grade: Correct, Correction: "dom"}, wantRow: wantProgress{1, 0, "kept", "", 1}},
		{name: "a repeat with another answer gives the stored grade", sub: subOla, body: reviewBody(attemptA1, cardK1.Id, 0, RuPl, "dom"),
			setup: addProgress + "('" + subOla + "', '00000000-0000-0000-0000-000000000001', 0, 1, NULL, now() - interval '1 hour', 1);" +
				addReview + "('" + subOla + "', '00000000-0000-0000-0000-0000000000a1', '00000000-0000-0000-0000-000000000001', 'again')",
			wantStatus: 200, wantReview: Review{Grade: Again, Correction: "dom"}, wantRow: wantProgress{0, 1, "", "kept", 1}},
		{name: "a repeat of an almost grade gives the term that the answer matches", sub: subOla, body: reviewBody(attemptA1, cardK1.Id, 0, RuPl, "dómek"),
			setup: addProgress + "('" + subOla + "', '00000000-0000-0000-0000-000000000001', 0, 1, NULL, now() - interval '1 hour', 1);" +
				addReview + "('" + subOla + "', '00000000-0000-0000-0000-0000000000a1', '00000000-0000-0000-0000-000000000001', 'almost')",
			wantStatus: 200, wantReview: Review{Grade: Almost, Correction: "domek"}, wantRow: wantProgress{0, 1, "", "kept", 1}},
		{name: "a repeat of an almost grade whose answer matches no term gives the main term", sub: subOla, body: reviewBody(attemptA1, cardK1.Id, 0, RuPl, "kot"),
			setup: addProgress + "('" + subOla + "', '00000000-0000-0000-0000-000000000001', 0, 1, NULL, now() - interval '1 hour', 1);" +
				addReview + "('" + subOla + "', '00000000-0000-0000-0000-0000000000a1', '00000000-0000-0000-0000-000000000001', 'almost')",
			wantStatus: 200, wantReview: Review{Grade: Almost, Correction: "dom"}, wantRow: wantProgress{0, 1, "", "kept", 1}},
		{name: "a repeat in the Russian direction gives the Russian term", sub: subOla, body: reviewBody(attemptA1, cardK1.Id, 0, PlRu, "дом"),
			setup: addProgress + "('" + subOla + "', '00000000-0000-0000-0000-000000000001', 1, 0, now() - interval '1 hour', NULL, 1);" +
				addReview + "('" + subOla + "', '00000000-0000-0000-0000-0000000000a1', '00000000-0000-0000-0000-000000000001', 'correct')",
			wantStatus: 200, wantReview: Review{Grade: Correct, Correction: "дом"}, wantRow: wantProgress{1, 0, "kept", "", 1}},
		{name: "a repeat with the attempt ID in upper case", sub: subOla, body: reviewBody("00000000-0000-0000-0000-0000000000A1", cardK1.Id, 0, RuPl, "dom"),
			setup: addProgress + "('" + subOla + "', '00000000-0000-0000-0000-000000000001', 1, 0, now() - interval '1 hour', NULL, 1);" +
				addReview + "('" + subOla + "', '00000000-0000-0000-0000-0000000000a1', '00000000-0000-0000-0000-000000000001', 'correct')",
			wantStatus: 200, wantReview: Review{Grade: Correct, Correction: "dom"}, wantRow: wantProgress{1, 0, "kept", "", 1}},
		{name: "a repeat after the archive of the card", sub: subOla, body: reviewBody(attemptA1, cardK2.Id, 0, RuPl, "stary"),
			setup: addProgress + "('" + subOla + "', '00000000-0000-0000-0000-000000000002', 1, 0, now() - interval '1 hour', NULL, 1);" +
				addReview + "('" + subOla + "', '00000000-0000-0000-0000-0000000000a1', '00000000-0000-0000-0000-000000000002', 'correct')",
			wantStatus: 200, wantReview: Review{Grade: Correct, Correction: "stary"}},
		{name: "the attempt ID of another card", sub: subOla, body: reviewBody(attemptA1, cardK1.Id, 0, RuPl, "dom"),
			setup:      addReview + "('" + subOla + "', '00000000-0000-0000-0000-0000000000a1', '00000000-0000-0000-0000-000000000002', 'correct')",
			wantStatus: 409, wantBody: otherCard},
		{name: "the attempt ID of another learner is free", sub: subOla, body: reviewBody(attemptA1, cardK1.Id, 0, RuPl, "dom"),
			setup:      addReview + "('" + subAdam + "', '00000000-0000-0000-0000-0000000000a1', '00000000-0000-0000-0000-000000000001', 'again')",
			wantStatus: 201, wantReview: Review{Grade: Correct, Correction: "dom"}, wantRow: wantProgress{1, 0, "new", "", 1}},
		{name: "a repeat for a card of another group", sub: subOla, body: reviewBody(attemptA1, cardK3.Id, 0, RuPl, "dom"),
			setup:      addReview + "('" + subOla + "', '00000000-0000-0000-0000-0000000000a1', '00000000-0000-0000-0000-000000000003', 'correct')",
			wantStatus: 404, wantBody: cardNotFound},
		{name: "a member of another group is refused", sub: subEwa, body: reviewBody(attemptA1, cardK1.Id, 0, RuPl, "dom"), wantStatus: 403, wantBody: notMember},
		{name: "a user without a group is refused", sub: subJan, body: reviewBody(attemptA1, cardK1.Id, 0, RuPl, "dom"), wantStatus: 403, wantBody: notMember},
		{name: "the model grades an answer that no term matches", setup: giveConsent, sub: subOla, body: reviewBody(attemptA1, cardK1.Id, 0, RuPl, "chata"),
			model:      modelAnswer("correct", "To też znaczy dom."),
			wantStatus: 201, wantReview: Review{Grade: Correct, Correction: "dom", Explanation: new("To też znaczy dom.")}, wantRow: wantProgress{1, 0, "new", "", 1}, wantCalls: 1},
		{name: "a grade almost of the model is a miss", setup: giveConsent, sub: subOla, body: reviewBody(attemptA1, cardK1.Id, 0, RuPl, "chata"),
			model:      modelAnswer("almost", "Popraw formę."),
			wantStatus: 201, wantReview: Review{Grade: Almost, Correction: "dom", Explanation: new("Popraw formę.")}, wantRow: wantProgress{0, 1, "", "new", 1}, wantCalls: 1},
		{name: "a grade again of the model is a miss", setup: giveConsent, sub: subOla, body: reviewBody(attemptA1, cardK1.Id, 0, RuPl, "chata"),
			model:      modelAnswer("again", "To inne słowo."),
			wantStatus: 201, wantReview: Review{Grade: Again, Correction: "dom", Explanation: new("To inne słowo.")}, wantRow: wantProgress{0, 1, "", "new", 1}, wantCalls: 1},
		{name: "consent and an exact answer", setup: giveConsent, sub: subOla, body: reviewBody(attemptA1, cardK1.Id, 0, RuPl, "dom"),
			wantStatus: 201, wantReview: Review{Grade: Correct, Correction: "dom"}, wantRow: wantProgress{1, 0, "new", "", 1}},
		{name: "consent and an almost answer", setup: giveConsent, sub: subOla, body: reviewBody(attemptA1, cardK1.Id, 0, RuPl, "dóm"),
			wantStatus: 201, wantReview: Review{Grade: Almost, Correction: "dom"}, wantRow: wantProgress{0, 1, "", "new", 1}},
		{name: "consent and an empty answer", setup: giveConsent, sub: subOla, body: reviewBody(attemptA1, cardK1.Id, 0, RuPl, ""),
			wantStatus: 201, wantReview: Review{Grade: Again, Correction: "dom"}, wantRow: wantProgress{0, 1, "", "new", 1}},
		{name: "consent and a stored attempt", sub: subOla, body: reviewBody(attemptA1, cardK1.Id, 0, RuPl, "chata"),
			setup: giveConsent + addProgress + "('" + subOla + "', '00000000-0000-0000-0000-000000000001', 0, 1, NULL, now() - interval '1 hour', 1);" +
				addReview + "('" + subOla + "', '00000000-0000-0000-0000-0000000000a1', '00000000-0000-0000-0000-000000000001', 'again')",
			wantStatus: 200, wantReview: Review{Grade: Again, Correction: "dom"}, wantRow: wantProgress{0, 1, "", "kept", 1}},
		{name: "consent and a stale version", setup: giveConsent, sub: subOla, body: reviewBody(attemptA1, cardK1.Id, 1, RuPl, "chata"), wantStatus: 409, wantBody: notCurrent},
		{name: "consent and a card of another group", setup: giveConsent, sub: subOla, body: reviewBody(attemptA1, cardK3.Id, 0, RuPl, "chata"), wantStatus: 404, wantBody: cardNotFound},
		{name: "a failed call of the model", setup: giveConsent, sub: subOla, body: reviewBody(attemptA1, cardK1.Id, 0, RuPl, "chata"),
			modelErr: &AIError{Status: 529}, wantStatus: 503, wantBody: noAIGrade, wantCalls: 1},
		{name: "a nil AI caller returns 503", setup: giveConsent, sub: subOla, body: reviewBody(attemptA1, cardK1.Id, 0, RuPl, "chata"),
			nilAI: true, wantStatus: 503, wantBody: noAIGrade},
		{name: "the attempt is stored while the model grades", setup: giveConsent, sub: subOla, body: reviewBody(attemptA1, cardK1.Id, 0, RuPl, "chata"),
			model: modelAnswer("correct", "x"),
			duringModel: addProgress + "('" + subOla + "', '00000000-0000-0000-0000-000000000001', 0, 1, NULL, now(), 1);" +
				addReview + "('" + subOla + "', '00000000-0000-0000-0000-0000000000a1', '00000000-0000-0000-0000-000000000001', 'again')",
			wantStatus: 200, wantReview: Review{Grade: Again, Correction: "dom"}, wantRow: wantProgress{0, 1, "", "kept", 1}, wantCalls: 1},
		{name: "another answer is counted while the model grades", setup: giveConsent, sub: subOla, body: reviewBody(attemptA1, cardK1.Id, 0, RuPl, "chata"),
			model: modelAnswer("correct", "x"),
			duringModel: addProgress + "('" + subOla + "', '00000000-0000-0000-0000-000000000001', 0, 1, NULL, now(), 1);" +
				addReview + "('" + subOla + "', '00000000-0000-0000-0000-0000000000a2', '00000000-0000-0000-0000-000000000001', 'again')",
			wantStatus: 409, wantBody: notCurrent, wantRow: wantProgress{0, 1, "", "kept", 1}, wantCalls: 1},
		{name: "the card gets the answer as a term while the model grades", setup: giveConsent, sub: subOla, body: reviewBody(attemptA1, cardK1.Id, 0, RuPl, "chata"),
			model: modelAnswer("again", "To inne słowo."), duringModel: "UPDATE cards SET pl = 'Chata' WHERE id = '00000000-0000-0000-0000-000000000001'",
			wantStatus: 201, wantReview: Review{Grade: Correct, Correction: "Chata"}, wantRow: wantProgress{1, 0, "new", "", 1}, wantCalls: 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := t.Context()
			pool, srv, rodzina, _ := groupFixture(t)
			if _, err := pool.Exec(ctx, cardFixture+";"+tt.setup); err != nil {
				t.Fatal(err)
			}
			key := progressKey{tt.sub, cmp.Or(tt.card, cardK1.Id)}
			before := progressRows(t, pool)
			wantReviews := reviewRows(t, pool)
			// The rows of duringModel are not changes of the request, so the fake reads the snapshots again.
			var calls atomic.Int64
			if !tt.nilAI {
				srv.AI = func(_ context.Context, req AIRequest) (AIResponse, error) {
					calls.Add(1)
					if want := cmp.Or(tt.wantInput, modelInput); req.Input != want {
						t.Errorf("input of the model = %s, want %s", req.Input, want)
					}
					if _, err := pool.Exec(ctx, tt.duringModel); err != nil {
						t.Fatal(err)
					}
					before = progressRows(t, pool)
					wantReviews = reviewRows(t, pool)
					return tt.model, tt.modelErr
				}
			}

			start := time.Now()
			resp := callHandler(srv, http.MethodPost, "/v1/groups/"+rodzina+"/reviews", tt.sub, tt.body)
			end := time.Now()
			if resp.StatusCode != tt.wantStatus {
				t.Errorf("status = %d, want %d (body %s)", resp.StatusCode, tt.wantStatus, resp.Body)
			}
			if tt.wantStatus == http.StatusOK || tt.wantStatus == http.StatusCreated {
				var review Review
				if err := json.Unmarshal([]byte(resp.Body), &review); err != nil {
					t.Fatalf("body %s: %v", resp.Body, err)
				}
				if !reflect.DeepEqual(review, tt.wantReview) {
					t.Errorf("review = %s, want %+v", resp.Body, tt.wantReview)
				}
			} else if resp.Body != tt.wantBody {
				t.Errorf("body = %s, want %s", resp.Body, tt.wantBody)
			}
			if got := int(calls.Load()); got != tt.wantCalls {
				t.Errorf("calls of the model = %d, want %d", got, tt.wantCalls)
			}
			after := progressRows(t, pool)
			checkProgress(t, after[key], before[key], tt.wantRow, start, end)
			delete(after, key)
			delete(before, key)
			if !maps.EqualFunc(after, before, equalProgress) {
				t.Errorf("the other progress rows = %v, want %v", after, before)
			}
			// Only a new review stores a row.
			if tt.wantStatus == http.StatusCreated {
				var sent ReviewCreate
				if err := json.Unmarshal([]byte(tt.body), &sent); err != nil {
					t.Fatal(err)
				}
				wantReviews[reviewRow{tt.sub, sent.AttemptId, sent.CardId, tt.wantReview.Grade}] = true
			}
			if got := reviewRows(t, pool); !maps.Equal(got, wantReviews) {
				t.Errorf("reviews = %v, want %v", got, wantReviews)
			}
		})
	}
}

// TestCreateReviewAtTheSameInstant sends two answers of Ola to K1 with one progressVersion, and makes both of them
// read the progress version before the other one writes the row. For a new card, the held transaction locks the card
// row: INSERT INTO reviews acquires FOR KEY SHARE on cards via reviews_card_id_fkey, so both requests wake together
// on rollback and either request can commit first with 201.
func TestCreateReviewAtTheSameInstant(t *testing.T) {
	tests := []struct {
		name                        string
		setup                       string // the SQL text that runs after groupFixture and cardFixture
		lock                        string // the SQL text that locks a row in the held transaction
		progressVersion             int
		firstAnswer                 string
		secondAttempt, secondAnswer string
		wantLoserStatus             int    // 409 for conflicting attempts, 200 for replay of the same attempt
		wantReplayReview            Review // the body of a losing status 200
		wantFirstWinsRow            wantProgress
		wantSecondWinsRow           wantProgress
		wantReviews                 int // the reviews rows of Ola after the two requests
		wantCalls                   int // the calls of the model
	}{
		{name: "a card with a progress row",
			setup: "INSERT INTO card_progress (user_id, card_id, correct, incorrect, last_correct_at, last_incorrect_at, version) " +
				"VALUES ('" + subOla + "', '00000000-0000-0000-0000-000000000001', 1, 0, now() - interval '2 days', NULL, 1)",
			lock:              "SELECT version FROM card_progress WHERE card_id = '00000000-0000-0000-0000-000000000001' AND user_id = '" + subOla + "' FOR UPDATE",
			progressVersion:   1,
			firstAnswer:       "dom",
			secondAttempt:     attemptA2,
			secondAnswer:      "kot",
			wantLoserStatus:   http.StatusConflict,
			wantFirstWinsRow:  wantProgress{2, 0, "new", "", 2},
			wantSecondWinsRow: wantProgress{1, 1, "kept", "new", 2},
			wantReviews:       1},
		{name: "a new card",
			lock:              "SELECT id FROM cards WHERE id = '00000000-0000-0000-0000-000000000001' FOR UPDATE",
			progressVersion:   0,
			firstAnswer:       "dom",
			secondAttempt:     attemptA2,
			secondAnswer:      "kot",
			wantLoserStatus:   http.StatusConflict,
			wantFirstWinsRow:  wantProgress{1, 0, "new", "", 1},
			wantSecondWinsRow: wantProgress{0, 1, "", "new", 1},
			wantReviews:       1},
		{name: "one attempt sent two times, a card with a progress row",
			setup: "INSERT INTO card_progress (user_id, card_id, correct, incorrect, last_correct_at, last_incorrect_at, version) " +
				"VALUES ('" + subOla + "', '00000000-0000-0000-0000-000000000001', 1, 0, now() - interval '2 days', NULL, 1)",
			lock:              "SELECT version FROM card_progress WHERE card_id = '00000000-0000-0000-0000-000000000001' AND user_id = '" + subOla + "' FOR UPDATE",
			progressVersion:   1,
			firstAnswer:       "dom",
			secondAttempt:     attemptA1,
			secondAnswer:      "dom",
			wantLoserStatus:   http.StatusOK,
			wantReplayReview:  Review{Grade: Correct, Correction: "dom"},
			wantFirstWinsRow:  wantProgress{2, 0, "new", "", 2},
			wantSecondWinsRow: wantProgress{2, 0, "new", "", 2},
			wantReviews:       1},
		{name: "one attempt sent two times, a new card",
			lock:              "SELECT id FROM cards WHERE id = '00000000-0000-0000-0000-000000000001' FOR UPDATE",
			progressVersion:   0,
			firstAnswer:       "dom",
			secondAttempt:     attemptA1,
			secondAnswer:      "dom",
			wantLoserStatus:   http.StatusOK,
			wantReplayReview:  Review{Grade: Correct, Correction: "dom"},
			wantFirstWinsRow:  wantProgress{1, 0, "new", "", 1},
			wantSecondWinsRow: wantProgress{1, 0, "new", "", 1},
			wantReviews:       1},
		{name: "one attempt sent two times, the model grades both", setup: giveConsent,
			lock:              "SELECT id FROM cards WHERE id = '00000000-0000-0000-0000-000000000001' FOR UPDATE",
			progressVersion:   0,
			firstAnswer:       "chata",
			secondAttempt:     attemptA1,
			secondAnswer:      "chata",
			wantLoserStatus:   http.StatusOK,
			wantReplayReview:  Review{Grade: Almost, Correction: "dom"},
			wantFirstWinsRow:  wantProgress{0, 1, "", "new", 1},
			wantSecondWinsRow: wantProgress{0, 1, "", "new", 1},
			wantReviews:       1,
			wantCalls:         2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := t.Context()
			pool, srv, rodzina, _ := groupFixture(t)
			if _, err := pool.Exec(ctx, cardFixture+";"+tt.setup); err != nil {
				t.Fatal(err)
			}
			// The two requests call the model in two goroutines.
			var calls atomic.Int64
			srv.AI = func(context.Context, AIRequest) (AIResponse, error) {
				calls.Add(1)
				return modelAnswer("almost", "Popraw formę."), nil
			}
			key := progressKey{subOla, cardK1.Id}
			before := progressRows(t, pool)
			send := func(attemptID, answer string) <-chan testResponse {
				body := reviewBody(attemptID, cardK1.Id, tt.progressVersion, RuPl, answer)
				out := make(chan testResponse, 1)
				go func() {
					out <- callHandler(srv, http.MethodPost, "/v1/groups/"+rodzina+"/reviews", subOla, body)
				}()
				return out
			}

			// The held lock blocks both requests after they read progressVersion, so both race when rollback releases it.
			held, err := pool.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = held.Rollback(ctx) }()
			if _, err := held.Exec(ctx, tt.lock); err != nil {
				t.Fatal(err)
			}
			start := time.Now()
			first := send(attemptA1, tt.firstAnswer)
			waitForLockWaits(t, pool, 1)
			second := send(tt.secondAttempt, tt.secondAnswer)
			waitForLockWaits(t, pool, 2)
			if err := held.Rollback(ctx); err != nil {
				t.Fatal(err)
			}

			resp1 := <-first
			resp2 := <-second
			var (
				loser   testResponse
				wantRow wantProgress
			)
			switch {
			case resp1.StatusCode == http.StatusCreated && resp2.StatusCode == tt.wantLoserStatus:
				loser = resp2
				wantRow = tt.wantFirstWinsRow
			case resp2.StatusCode == http.StatusCreated && resp1.StatusCode == tt.wantLoserStatus:
				loser = resp1
				wantRow = tt.wantSecondWinsRow
			default:
				t.Fatalf("statuses = (%d, %d), want {201, %d}", resp1.StatusCode, resp2.StatusCode, tt.wantLoserStatus)
			}
			if tt.wantLoserStatus == http.StatusOK {
				var review Review
				if err := json.Unmarshal([]byte(loser.Body), &review); err != nil {
					t.Fatalf("body %s: %v", loser.Body, err)
				}
				if !reflect.DeepEqual(review, tt.wantReplayReview) {
					t.Errorf("replay review = %s, want %+v", loser.Body, tt.wantReplayReview)
				}
			}
			if got := int(calls.Load()); got != tt.wantCalls {
				t.Errorf("calls of the model = %d, want %d", got, tt.wantCalls)
			}
			end := time.Now()
			checkProgress(t, progressRows(t, pool)[key], before[key], wantRow, start, end)
			var reviews int
			if err := pool.QueryRow(ctx, "SELECT count(*) FROM reviews WHERE user_id = '"+subOla+"'").Scan(&reviews); err != nil {
				t.Fatal(err)
			}
			if reviews != tt.wantReviews {
				t.Errorf("reviews of Ola = %d, want %d", reviews, tt.wantReviews)
			}
		})
	}
}

func TestCreateReviewTimestampAfterAI(t *testing.T) {
	ctx := t.Context()
	pool, srv, rodzina, _ := groupFixture(t)
	if _, err := pool.Exec(ctx, cardFixture+";"+giveConsent); err != nil {
		t.Fatal(err)
	}
	var afterAI time.Time
	srv.AI = func(context.Context, AIRequest) (AIResponse, error) {
		time.Sleep(50 * time.Millisecond)
		afterAI = time.Now()
		return modelAnswer("correct", "Dobrze."), nil
	}

	resp := callHandler(srv, http.MethodPost, "/v1/groups/"+rodzina+"/reviews", subOla, reviewBody(attemptA1, cardK1.Id, 0, RuPl, "chata"))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("status = %d, want 201 (body %s)", resp.StatusCode, resp.Body)
	}
	row := progressRows(t, pool)[progressKey{subOla, cardK1.Id}]
	if row.lastCorrectAt == nil || row.lastCorrectAt.Before(afterAI.Truncate(time.Microsecond)) {
		t.Errorf("last_correct_at = %v, want at or after %v", row.lastCorrectAt, afterAI)
	}
}

func TestCreateReviewUsesServerNow(t *testing.T) {
	pool, srv, rodzina, _ := groupFixture(t)
	fixedNow := time.Date(2025, 1, 2, 3, 4, 5, 123000000, time.UTC)
	srv.Now = func() time.Time { return fixedNow }
	if _, err := pool.Exec(t.Context(), cardFixture); err != nil {
		t.Fatal(err)
	}

	resp := callHandler(srv, http.MethodPost, "/v1/groups/"+rodzina+"/reviews", subOla, reviewBody(attemptA1, cardK1.Id, 0, RuPl, "dom"))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("status = %d, want 201 (body %s)", resp.StatusCode, resp.Body)
	}
	row := progressRows(t, pool)[progressKey{subOla, cardK1.Id}]
	if row.lastCorrectAt == nil || !row.lastCorrectAt.Equal(fixedNow) {
		t.Errorf("last_correct_at = %v, want %v", row.lastCorrectAt, fixedNow)
	}
}

type gradeCacheKey struct {
	cardID    string
	direction Direction
	answerKey string
}

func gradeCacheRows(t *testing.T, pool *pgxpool.Pool) map[gradeCacheKey]aiGrade {
	t.Helper()
	rows, err := pool.Query(t.Context(), "SELECT card_id::text, direction, answer_key, grade, explanation FROM review_grade_cache")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	m := map[gradeCacheKey]aiGrade{}
	for rows.Next() {
		var k gradeCacheKey
		var g aiGrade
		if err := rows.Scan(&k.cardID, &k.direction, &k.answerKey, &g.grade, &g.explanation); err != nil {
			t.Fatal(err)
		}
		m[k] = g
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return m
}

func TestCreateReviewGradeCacheReuse(t *testing.T) {
	const giveBothConsent = "UPDATE users SET ai_consent_at = now() WHERE id IN ('" + subOla + "', '" + subAdam + "');"
	tests := []struct {
		name         string
		setup        string
		card         string
		firstDir     Direction
		firstAnswer  string
		secondDir    Direction
		secondAnswer string
		model        AIResponse
		wantReview   Review
		wantRow      wantProgress
		wantCache    map[gradeCacheKey]aiGrade
	}{
		{
			name:         "caches correct grade and reuses across learner and case/whitespace",
			setup:        giveBothConsent,
			firstDir:     RuPl,
			firstAnswer:  "chata",
			secondDir:    RuPl,
			secondAnswer: "  CHATA  ",
			model:        modelAnswer("correct", "To też znaczy dom."),
			wantReview:   Review{Grade: Correct, Correction: "dom", Explanation: new("To też znaczy dom.")},
			wantRow:      wantProgress{1, 0, "new", "", 1},
			wantCache: map[gradeCacheKey]aiGrade{
				{cardK1.Id, RuPl, "chata"}: {grade: Correct, explanation: "To też znaczy dom."},
			},
		},
		{
			name:         "caches almost grade and reuses decomposed Unicode answer",
			setup:        giveBothConsent,
			firstDir:     RuPl,
			firstAnswer:  "żabka",
			secondDir:    RuPl,
			secondAnswer: "z\u0307abka",
			model:        modelAnswer("almost", "Sprawdź pisownię."),
			wantReview:   Review{Grade: Almost, Correction: "dom", Explanation: new("Sprawdź pisownię.")},
			wantRow:      wantProgress{0, 1, "", "new", 1},
			wantCache: map[gradeCacheKey]aiGrade{
				{cardK1.Id, RuPl, "żabka"}: {grade: Almost, explanation: "Sprawdź pisownię."},
			},
		},
		{
			name:         "caches again grade and reuses ё/е variant",
			setup:        giveBothConsent,
			firstDir:     PlRu,
			firstAnswer:  "ёлка",
			secondDir:    PlRu,
			secondAnswer: "елка",
			model:        modelAnswer("again", "To inne słowo."),
			wantReview:   Review{Grade: Again, Correction: "дом", Explanation: new("To inne słowo.")},
			wantRow:      wantProgress{0, 1, "", "new", 1},
			wantCache: map[gradeCacheKey]aiGrade{
				{cardK1.Id, PlRu, "елка"}: {grade: Again, explanation: "To inne słowo."},
			},
		},
		{
			name:         "normalizes grammar card cache direction to ru-pl",
			setup:        giveBothConsent + grammarFixture + ";",
			card:         cardG1().Id,
			firstDir:     RuPl,
			firstAnswer:  "piesy",
			secondDir:    PlRu,
			secondAnswer: "PIESY",
			model:        modelAnswer("again", "W liczbie mnogiej „pies” traci „e”: psy."),
			wantReview:   Review{Grade: Again, Correction: "psy", Explanation: new("W liczbie mnogiej „pies” traci „e”: psy.")},
			wantRow:      wantProgress{0, 1, "", "new", 1},
			wantCache: map[gradeCacheKey]aiGrade{
				{cardG1().Id, RuPl, "piesy"}: {grade: Again, explanation: "W liczbie mnogiej „pies” traci „e”: psy."},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := t.Context()
			pool, srv, rodzina, _ := groupFixture(t)
			if _, err := pool.Exec(ctx, cardFixture+";"+tt.setup); err != nil {
				t.Fatal(err)
			}
			var calls atomic.Int64
			srv.AI = func(context.Context, AIRequest) (AIResponse, error) {
				calls.Add(1)
				return tt.model, nil
			}
			cardID := cmp.Or(tt.card, cardK1.Id)

			start1 := time.Now()
			resp1 := callHandler(srv, http.MethodPost, "/v1/groups/"+rodzina+"/reviews", subOla, reviewBody(attemptA1, cardID, 0, tt.firstDir, tt.firstAnswer))
			end1 := time.Now()
			if resp1.StatusCode != http.StatusCreated {
				t.Fatalf("first status = %d, want 201 (body %s)", resp1.StatusCode, resp1.Body)
			}
			var got1 Review
			if err := json.Unmarshal([]byte(resp1.Body), &got1); err != nil {
				t.Fatalf("first body %s: %v", resp1.Body, err)
			}
			if !reflect.DeepEqual(got1, tt.wantReview) {
				t.Errorf("first review = %+v, want %+v", got1, tt.wantReview)
			}
			checkProgress(t, progressRows(t, pool)[progressKey{subOla, cardID}], progress{}, tt.wantRow, start1, end1)

			start2 := time.Now()
			resp2 := callHandler(srv, http.MethodPost, "/v1/groups/"+rodzina+"/reviews", subAdam, reviewBody(attemptA2, cardID, 0, tt.secondDir, tt.secondAnswer))
			end2 := time.Now()
			if resp2.StatusCode != http.StatusCreated {
				t.Fatalf("second status = %d, want 201 (body %s)", resp2.StatusCode, resp2.Body)
			}
			var got2 Review
			if err := json.Unmarshal([]byte(resp2.Body), &got2); err != nil {
				t.Fatalf("second body %s: %v", resp2.Body, err)
			}
			if !reflect.DeepEqual(got2, tt.wantReview) {
				t.Errorf("second review = %+v, want %+v", got2, tt.wantReview)
			}
			checkProgress(t, progressRows(t, pool)[progressKey{subAdam, cardID}], progress{}, tt.wantRow, start2, end2)

			if gotCalls := int(calls.Load()); gotCalls != 1 {
				t.Errorf("AI calls = %d, want 1", gotCalls)
			}
			if gotCache := gradeCacheRows(t, pool); !maps.Equal(gotCache, tt.wantCache) {
				t.Errorf("review_grade_cache = %+v, want %+v", gotCache, tt.wantCache)
			}
		})
	}
}

func TestCreateReviewGradeCache(t *testing.T) {
	const (
		addProgress = "INSERT INTO card_progress (user_id, card_id, correct, incorrect, last_correct_at, last_incorrect_at, version) VALUES "
		addReview   = "INSERT INTO reviews (user_id, attempt_id, card_id, grade) VALUES "
		addCache    = "INSERT INTO review_grade_cache (card_id, direction, answer_key, grade, explanation, created_by) VALUES "
	)
	tests := []struct {
		name       string
		setup      string
		withRace   bool
		raceScore  int
		nilAI      bool
		model      AIResponse
		modelErr   error
		duringAI   string
		direction  Direction
		answer     string
		wantStatus int
		wantReview Review
		wantRow    wantProgress
		wantDelta  *int
		wantScore  *int
		wantCalls  int
		wantCache  map[gradeCacheKey]aiGrade
	}{
		{
			name:       "serves cache hit when AI caller is nil",
			setup:      giveConsent + addCache + "('" + cardK1.Id + "', 'ru-pl', 'chata', 'correct', 'To też znaczy dom.', '" + subOla + "');",
			nilAI:      true,
			direction:  RuPl,
			answer:     "chata",
			wantStatus: 201,
			wantReview: Review{Grade: Correct, Correction: "dom", Explanation: new("To też znaczy dom.")},
			wantRow:    wantProgress{1, 0, "new", "", 1},
			wantCache: map[gradeCacheKey]aiGrade{
				{cardK1.Id, RuPl, "chata"}: {grade: Correct, explanation: "To też znaczy dom."},
			},
		},
		{
			name:       "isolates directions for translation cards",
			setup:      giveConsent + addCache + "('" + cardK1.Id + "', 'ru-pl', 'chata', 'correct', 'To też znaczy dom.', '" + subOla + "');",
			model:      modelAnswer("again", "To polskie słowo."),
			direction:  PlRu,
			answer:     "chata",
			wantStatus: 201,
			wantReview: Review{Grade: Again, Correction: "дом", Explanation: new("To polskie słowo.")},
			wantRow:    wantProgress{0, 1, "", "new", 1},
			wantCalls:  1,
			wantCache: map[gradeCacheKey]aiGrade{
				{cardK1.Id, RuPl, "chata"}: {grade: Correct, explanation: "To też znaczy dom."},
				{cardK1.Id, PlRu, "chata"}: {grade: Again, explanation: "To polskie słowo."},
			},
		},
		{
			name:       "keeps Polish diacritics distinct in answer_key",
			setup:      giveConsent + addCache + "('" + cardK1.Id + "', 'ru-pl', 'łuk', 'again', 'Łuk to broń.', '" + subOla + "');",
			model:      modelAnswer("again", "Nieznane słowo."),
			direction:  RuPl,
			answer:     "luk",
			wantStatus: 201,
			wantReview: Review{Grade: Again, Correction: "dom", Explanation: new("Nieznane słowo.")},
			wantRow:    wantProgress{0, 1, "", "new", 1},
			wantCalls:  1,
			wantCache: map[gradeCacheKey]aiGrade{
				{cardK1.Id, RuPl, "łuk"}: {grade: Again, explanation: "Łuk to broń."},
				{cardK1.Id, RuPl, "luk"}: {grade: Again, explanation: "Nieznane słowo."},
			},
		},
		{
			name:       "skips cache when learner has no AI consent",
			setup:      addCache + "('" + cardK1.Id + "', 'ru-pl', 'chata', 'correct', 'To też znaczy dom.', '" + subOla + "');",
			direction:  RuPl,
			answer:     "chata",
			wantStatus: 201,
			wantReview: Review{Grade: Again, Correction: "dom"},
			wantRow:    wantProgress{0, 1, "", "new", 1},
			wantCache: map[gradeCacheKey]aiGrade{
				{cardK1.Id, RuPl, "chata"}: {grade: Correct, explanation: "To też znaczy dom."},
			},
		},
		{
			name:       "does not populate cache when AI call fails",
			setup:      giveConsent,
			modelErr:   &AIError{Status: 529},
			direction:  RuPl,
			answer:     "chata",
			wantStatus: 503,
			wantCalls:  1,
			wantCache:  map[gradeCacheKey]aiGrade{},
		},
		{
			name:       "does not cache stale grade when card is edited during AI call",
			setup:      giveConsent,
			model:      modelAnswer("correct", "Stara ocena."),
			duringAI:   "UPDATE cards SET meaning_ru = 'жилой дом' WHERE id = '" + cardK1.Id + "'",
			direction:  RuPl,
			answer:     "chata",
			wantStatus: 201,
			wantReview: Review{Grade: Correct, Correction: "dom", Explanation: new("Stara ocena.")},
			wantRow:    wantProgress{1, 0, "new", "", 1},
			wantCalls:  1,
			wantCache:  map[gradeCacheKey]aiGrade{},
		},
		{
			name:       "uses cache during active race for correct grade without calling AI",
			setup:      giveConsent + addCache + "('" + cardK1.Id + "', 'ru-pl', 'chata', 'correct', 'To też znaczy dom.', '" + subOla + "');",
			withRace:   true,
			direction:  RuPl,
			answer:     "chata",
			wantStatus: 201,
			wantReview: Review{Grade: Correct, Correction: "dom", Explanation: new("To też znaczy dom.")},
			wantRow:    wantProgress{1, 0, "new", "", 1},
			wantDelta:  new(1),
			wantScore:  new(1),
			wantCache: map[gradeCacheKey]aiGrade{
				{cardK1.Id, RuPl, "chata"}: {grade: Correct, explanation: "To też znaczy dom."},
			},
		},
		{
			name:       "uses cache during active race for again grade without calling AI",
			setup:      giveConsent + addCache + "('" + cardK1.Id + "', 'ru-pl', 'pies', 'again', 'To zwierzę.', '" + subOla + "');",
			withRace:   true,
			raceScore:  1,
			direction:  RuPl,
			answer:     "pies",
			wantStatus: 201,
			wantReview: Review{Grade: Again, Correction: "dom", Explanation: new("To zwierzę.")},
			wantRow:    wantProgress{0, 1, "", "new", 1},
			wantDelta:  new(-1),
			wantScore:  new(0),
			wantCache: map[gradeCacheKey]aiGrade{
				{cardK1.Id, RuPl, "pies"}: {grade: Again, explanation: "To zwierzę."},
			},
		},
		{
			name:       "populates cache on active race cache miss",
			setup:      giveConsent,
			withRace:   true,
			model:      modelAnswer("correct", "To też znaczy dom."),
			direction:  RuPl,
			answer:     "chata",
			wantStatus: 201,
			wantReview: Review{Grade: Correct, Correction: "dom", Explanation: new("To też znaczy dom.")},
			wantRow:    wantProgress{1, 0, "new", "", 1},
			wantDelta:  new(1),
			wantScore:  new(1),
			wantCalls:  1,
			wantCache: map[gradeCacheKey]aiGrade{
				{cardK1.Id, RuPl, "chata"}: {grade: Correct, explanation: "To też znaczy dom."},
			},
		},
		{
			name: "idempotent replay takes precedence over cache",
			setup: giveConsent +
				addProgress + "('" + subOla + "', '" + cardK1.Id + "', 0, 1, NULL, now() - interval '1 hour', 1);" +
				addReview + "('" + subOla + "', '" + attemptA1 + "', '" + cardK1.Id + "', 'again');" +
				addCache + "('" + cardK1.Id + "', 'ru-pl', 'chata', 'correct', 'To też znaczy dom.', '" + subOla + "');",
			direction:  RuPl,
			answer:     "chata",
			wantStatus: 200,
			wantReview: Review{Grade: Again, Correction: "dom"},
			wantRow:    wantProgress{0, 1, "", "kept", 1},
			wantCache: map[gradeCacheKey]aiGrade{
				{cardK1.Id, RuPl, "chata"}: {grade: Correct, explanation: "To też znaczy dom."},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := t.Context()
			pool, srv, rodzina, _ := groupFixture(t)
			if _, err := pool.Exec(ctx, cardFixture+";"+tt.setup); err != nil {
				t.Fatal(err)
			}
			var raceID string
			if tt.withRace {
				race := startRaceOK(t, srv, subOla, rodzina, `{"direction":"ru-pl","target":5}`)
				raceID = race.Id
				if resp := callHandler(srv, http.MethodPost, "/v1/groups/"+rodzina+"/races/"+raceID+"/participants", subAdam, ""); resp.StatusCode != http.StatusCreated {
					t.Fatalf("joinRace status = %d, body %s", resp.StatusCode, resp.Body)
				}
				if tt.raceScore > 0 {
					if _, err := pool.Exec(ctx, "UPDATE race_participants SET score = $1 WHERE race_id = $2 AND user_id = $3", tt.raceScore, raceID, subOla); err != nil {
						t.Fatal(err)
					}
				}
			}
			var calls atomic.Int64
			if !tt.nilAI {
				srv.AI = func(context.Context, AIRequest) (AIResponse, error) {
					calls.Add(1)
					if tt.duringAI != "" {
						if _, err := pool.Exec(ctx, tt.duringAI); err != nil {
							t.Fatal(err)
						}
					}
					return tt.model, tt.modelErr
				}
			}
			before := progressRows(t, pool)[progressKey{subOla, cardK1.Id}]
			rc := ReviewCreate{AttemptId: attemptA1, CardId: cardK1.Id, ProgressVersion: 0, Direction: tt.direction, Answer: tt.answer}
			if tt.withRace {
				rc.RaceId = new(raceID)
			}
			body, err := json.Marshal(rc)
			if err != nil {
				t.Fatal(err)
			}
			start := time.Now()
			resp := callHandler(srv, http.MethodPost, "/v1/groups/"+rodzina+"/reviews", subOla, string(body))
			end := time.Now()
			if resp.StatusCode != tt.wantStatus {
				t.Fatalf("status = %d, want %d (body %s)", resp.StatusCode, tt.wantStatus, resp.Body)
			}
			if gotCalls := int(calls.Load()); gotCalls != tt.wantCalls {
				t.Errorf("AI calls = %d, want %d", gotCalls, tt.wantCalls)
			}
			if tt.wantStatus == http.StatusOK || tt.wantStatus == http.StatusCreated {
				var got Review
				if err := json.Unmarshal([]byte(resp.Body), &got); err != nil {
					t.Fatalf("body %s: %v", resp.Body, err)
				}
				if tt.withRace {
					if got.Race == nil || got.Race.Delta != *tt.wantDelta || got.Race.ScoreAfter != *tt.wantScore {
						t.Errorf("race = %+v, want delta=%d score=%d", got.Race, *tt.wantDelta, *tt.wantScore)
					}
					got.Race = nil
				}
				if !reflect.DeepEqual(got, tt.wantReview) {
					t.Errorf("review = %+v, want %+v", got, tt.wantReview)
				}
				after := progressRows(t, pool)[progressKey{subOla, cardK1.Id}]
				checkProgress(t, after, before, tt.wantRow, start, end)
			}
			if gotCache := gradeCacheRows(t, pool); !maps.Equal(gotCache, tt.wantCache) {
				t.Errorf("review_grade_cache = %+v, want %+v", gotCache, tt.wantCache)
			}
		})
	}
}

func TestCreateReviewGradeCacheConcurrent(t *testing.T) {
	ctx := t.Context()
	pool, srv, rodzina, _ := groupFixture(t)
	if _, err := pool.Exec(ctx, cardFixture+";UPDATE users SET ai_consent_at = now() WHERE id IN ('"+subOla+"', '"+subAdam+"');"); err != nil {
		t.Fatal(err)
	}
	var entered atomic.Int64
	release := make(chan struct{})
	srv.AI = func(context.Context, AIRequest) (AIResponse, error) {
		if entered.Add(1) == 2 {
			close(release)
		}
		select {
		case <-release:
		case <-time.After(5 * time.Second):
			t.Error("timed out waiting for both requests to enter AI")
		}
		return modelAnswer("correct", "To też znaczy dom."), nil
	}

	var wg sync.WaitGroup
	resps := make([]testResponse, 2)
	subs := []string{subOla, subAdam}
	attempts := []string{attemptA1, attemptA2}
	for i := range 2 {
		wg.Go(func() {
			body := reviewBody(attempts[i], cardK1.Id, 0, RuPl, "chata")
			resps[i] = callHandler(srv, http.MethodPost, "/v1/groups/"+rodzina+"/reviews", subs[i], body)
		})
	}
	wg.Wait()

	wantReview := Review{Grade: Correct, Correction: "dom", Explanation: new("To też znaczy dom.")}
	for i, resp := range resps {
		if resp.StatusCode != http.StatusCreated {
			t.Fatalf("request %d status = %d, want 201 (body %s)", i, resp.StatusCode, resp.Body)
		}
		var got Review
		if err := json.Unmarshal([]byte(resp.Body), &got); err != nil {
			t.Fatalf("request %d body %s: %v", i, resp.Body, err)
		}
		if !reflect.DeepEqual(got, wantReview) {
			t.Errorf("request %d review = %+v, want %+v", i, got, wantReview)
		}
	}
	wantCache := map[gradeCacheKey]aiGrade{
		{cardK1.Id, RuPl, "chata"}: {grade: Correct, explanation: "To też znaczy dom."},
	}
	if gotCache := gradeCacheRows(t, pool); !maps.Equal(gotCache, wantCache) {
		t.Errorf("review_grade_cache = %+v, want %+v", gotCache, wantCache)
	}
}
