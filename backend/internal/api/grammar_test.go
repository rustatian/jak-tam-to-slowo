package api

import (
	"context"
	"encoding/json/v2"
	"errors"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

const pieTable = `{"title":"Mianownik, liczba mnoga: końcówki według rodzaju","columns":["Rodzaj","Końcówka","Przykład"],"groups":[{"title":"W liczbie mnogiej: męskoosobowy","rows":[{"names":["męski osobowy"],"endings":"-i, -y, -owie, -e","examples":["student → studenci"],"hit":false}]},{"title":"W liczbie mnogiej: niemęskoosobowy","rows":[{"names":["męski żywotny","męski nieżywotny","żeński"],"endings":"-y, -i, -e","examples":["pies → psy","dom → domy","kobieta → kobiety"],"hit":true},{"names":["nijaki"],"endings":"-a","examples":["okno → okna"],"hit":false}]}]}`

const pieCard = `{"topic":"e ruchome","used":"dwa piesy","right":"dwa psy","sentence":"Na podwórku biegają dwa ___.","answer":"psy","alternatives":[],"hint":"(pies)","facts":["rzeczownik","rodzaj męski żywotny"],"slots":["Mianownik","liczba mnoga","niemęskoosobowy","końcówka -y"],"rule":"W liczbie mnogiej „pies” traci „e”: psy.","examples":["pies → psy","dom → domy","kobieta → kobiety"],"table":` + pieTable + `}`

const pieResult = `{"cards":[` + grammarBody + `]}`

func grammarAnswer(cards ...string) AIResponse {
	return AIResponse{FinishReason: "STOP", Text: `{"cards":[` + strings.Join(cards, ",") + `]}`}
}

func pieWith(oldNew ...string) string { return strings.NewReplacer(oldNew...).Replace(pieCard) }

func TestCreateGrammarCheckValidationAndGates(t *testing.T) {
	const textRule = `{"message":"text must have 1 to 500 characters"}`
	tests := []struct {
		name       string
		sub        string
		body       string
		nilAI      bool
		wantStatus int
		wantBody   string
		wantCalls  int
		wantInput  string
	}{
		{name: "trimmed input succeeds", sub: subOla, body: `{"text":"  Idę do sklep.  "}`, wantStatus: 200, wantCalls: 1, wantInput: `{"text":"Idę do sklep."}`},
		{name: "500 letters pass", sub: subOla, body: `{"text":"` + strings.Repeat("ż", 500) + `"}`, wantStatus: 200, wantCalls: 1, wantInput: `{"text":"` + strings.Repeat("ż", 500) + `"}`},
		{name: "unknown field is ignored", sub: subOla, body: `{"text":"Idę do sklep.","meaningRu":"x"}`, wantStatus: 200, wantCalls: 1, wantInput: `{"text":"Idę do sklep."}`},
		{name: "501 letters are rejected", sub: subOla, body: `{"text":"` + strings.Repeat("ż", 501) + `"}`, wantStatus: 400, wantBody: textRule},
		{name: "body without text is rejected", sub: subOla, body: `{}`, wantStatus: 400, wantBody: textRule},
		{name: "blank text is rejected", sub: subOla, body: `{"text":"   "}`, wantStatus: 400, wantBody: textRule},
		{name: "text with line break is rejected", sub: subOla, body: `{"text":"Idę do sklep.\nMam dwa siostry."}`, wantStatus: 400, wantBody: textRule},
		{name: "invalid JSON body is rejected", sub: subOla, body: `{"text":`, wantStatus: 400, wantBody: notJSON},
		{name: "unauthenticated returns 401", sub: "", body: `{"text":"Idę do sklep."}`, wantStatus: 401, wantBody: `{"message":"unauthorized"}`},
		{name: "user without AI consent is refused", sub: subAdam, body: `{"text":"Idę do sklep."}`, wantStatus: 403, wantBody: needsConsent},
		{name: "consent is checked before body", sub: subAdam, body: `{"text":`, wantStatus: 403, wantBody: needsConsent},
		{name: "member of another group is refused", sub: subEwa, body: `{"text":"Idę do sklep."}`, wantStatus: 403, wantBody: notMember},
		{name: "user without group is refused as non-member", sub: subJan, body: `{"text":"Idę do sklep."}`, wantStatus: 403, wantBody: notMember},
		{name: "nil AI returns 503", sub: subOla, body: `{"text":"Idę do sklep."}`, nilAI: true, wantStatus: 503, wantBody: `{"message":"AI service is unavailable"}`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := t.Context()
			pool, srv, rodzina, _ := groupFixture(t)
			if _, err := pool.Exec(ctx, "UPDATE users SET ai_consent_at = now() WHERE id IN ($1, $2)", subOla, subEwa); err != nil {
				t.Fatal(err)
			}
			var inputs []string
			if !tt.nilAI {
				srv.AI = func(_ context.Context, req AIRequest) (AIResponse, error) {
					inputs = append(inputs, req.Input)
					return grammarAnswer(pieCard), nil
				}
			}

			resp := callHandler(srv, http.MethodPost, "/v1/groups/"+rodzina+"/grammar-checks", tt.sub, tt.body)
			if resp.StatusCode != tt.wantStatus {
				t.Fatalf("status = %d, want %d (body %s)", resp.StatusCode, tt.wantStatus, resp.Body)
			}
			if len(inputs) != tt.wantCalls {
				t.Errorf("AI calls = %d, want %d", len(inputs), tt.wantCalls)
			}
			if tt.wantInput != "" && len(inputs) > 0 && inputs[0] != tt.wantInput {
				t.Errorf("AI input = %s, want %s", inputs[0], tt.wantInput)
			}
			if tt.wantBody != "" && resp.Body != tt.wantBody {
				t.Errorf("body = %s, want %s", resp.Body, tt.wantBody)
			}
		})
	}
}

func TestCreateGrammarCheckOutcomesAndRetries(t *testing.T) {
	type aiReply struct {
		resp AIResponse
		err  error
	}
	badHint := pieWith(`"hint":"(pies)"`, `"hint":"(dwa piesy, liczba mnoga)"`)
	secondCard := pieWith(`"used":"dwa piesy"`, `"used":"do sklep"`, `"right":"dwa psy"`, `"right":"do sklepu"`,
		`"sentence":"Na podwórku biegają dwa ___."`, `"sentence":"Idę do ___."`, `"answer":"psy"`, `"answer":"sklepu"`, `"hint":"(pies)"`, `"hint":"(sklep)"`)

	const refusedBody = `{"error":"refused","message":"the AI model refused the request"}`
	const invalidBody = `{"error":"invalid","message":"the AI model gave an invalid answer"}`
	const unavailBody = `{"message":"AI service is unavailable"}`

	tests := []struct {
		name       string
		replies    []aiReply
		wantCalls  int
		wantStatus int
		wantBody   string
		wantCards  int
	}{
		{name: "single card succeeds", replies: []aiReply{{resp: grammarAnswer(pieCard)}}, wantCalls: 1, wantStatus: 200, wantCards: 1},
		{name: "retries once after bad hint and succeeds", replies: []aiReply{{resp: grammarAnswer(badHint)}, {resp: grammarAnswer(pieCard)}}, wantCalls: 2, wantStatus: 200, wantCards: 1},
		{name: "no mistakes gives empty cards array", replies: []aiReply{{resp: grammarAnswer()}}, wantCalls: 1, wantStatus: 200, wantBody: `{"cards":[]}`, wantCards: 0},
		{name: "two cards preserve order", replies: []aiReply{{resp: grammarAnswer(pieCard, secondCard)}}, wantCalls: 1, wantStatus: 200, wantCards: 2},
		{name: "invalid twice returns 422 invalid", replies: []aiReply{{resp: grammarAnswer(badHint)}, {resp: grammarAnswer(badHint)}}, wantCalls: 2, wantStatus: 422, wantBody: invalidBody},
		{name: "11 cards returns 422 invalid after retry", replies: []aiReply{{resp: grammarAnswer(slices.Repeat([]string{pieCard}, 11)...)}, {resp: grammarAnswer(slices.Repeat([]string{pieCard}, 11)...)}}, wantCalls: 2, wantStatus: 422, wantBody: invalidBody},
		{name: "non-JSON returns 422 invalid after retry", replies: []aiReply{{resp: AIResponse{FinishReason: "STOP", Text: "psy"}}, {resp: AIResponse{FinishReason: "STOP", Text: "psy"}}}, wantCalls: 2, wantStatus: 422, wantBody: invalidBody},
		{name: "MAX_TOKENS returns 422 invalid after retry", replies: []aiReply{{resp: AIResponse{FinishReason: "MAX_TOKENS", Text: pieResult}}, {resp: AIResponse{FinishReason: "MAX_TOKENS", Text: pieResult}}}, wantCalls: 2, wantStatus: 422, wantBody: invalidBody},
		{name: "CONTINUATION returns 422 invalid after retry", replies: []aiReply{{resp: AIResponse{FinishReason: "CONTINUATION", Text: pieResult}}, {resp: AIResponse{FinishReason: "CONTINUATION", Text: pieResult}}}, wantCalls: 2, wantStatus: 422, wantBody: invalidBody},
		{name: "safety refusal returns 422 without retry", replies: []aiReply{{resp: AIResponse{FinishReason: "SAFETY"}}}, wantCalls: 1, wantStatus: 422, wantBody: refusedBody},
		{name: "blocked prompt returns 422 without retry", replies: []aiReply{{resp: AIResponse{BlockedReason: "PROHIBITED_CONTENT"}}}, wantCalls: 1, wantStatus: 422, wantBody: refusedBody},
		{name: "status 503 returns 503 without retry", replies: []aiReply{{err: &AIError{Status: 503}}}, wantCalls: 1, wantStatus: 503, wantBody: unavailBody},
		{name: "status 429 returns 503 without retry", replies: []aiReply{{err: &AIError{Status: 429}}}, wantCalls: 1, wantStatus: 503, wantBody: unavailBody},
		{name: "network error returns 503 without retry", replies: []aiReply{{err: errors.New("connection reset by peer")}}, wantCalls: 1, wantStatus: 503, wantBody: unavailBody},
		{name: "deadline exceeded returns 503 without retry", replies: []aiReply{{err: context.DeadlineExceeded}}, wantCalls: 1, wantStatus: 503, wantBody: unavailBody},
		{name: "status 400 returns 503 without retry", replies: []aiReply{{err: &AIError{Status: 400}}}, wantCalls: 1, wantStatus: 503, wantBody: unavailBody},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := t.Context()
			pool, srv, rodzina, _ := groupFixture(t)
			if _, err := pool.Exec(ctx, "UPDATE users SET ai_consent_at = now() WHERE id = $1", subOla); err != nil {
				t.Fatal(err)
			}
			calls := 0
			srv.AI = func(context.Context, AIRequest) (AIResponse, error) {
				calls++
				if calls > len(tt.replies) {
					t.Errorf("call %d, want at most %d", calls, len(tt.replies))
					return AIResponse{}, errors.New("no reply")
				}
				r := tt.replies[calls-1]
				return r.resp, r.err
			}

			resp := callHandler(srv, http.MethodPost, "/v1/groups/"+rodzina+"/grammar-checks", subOla, `{"text":"Idę do sklep."}`)
			if resp.StatusCode != tt.wantStatus {
				t.Fatalf("status = %d, want %d (body %s)", resp.StatusCode, tt.wantStatus, resp.Body)
			}
			if calls != tt.wantCalls {
				t.Errorf("calls = %d, want %d", calls, tt.wantCalls)
			}
			if tt.wantBody != "" {
				if resp.Body != tt.wantBody {
					t.Errorf("body = %s, want %s", resp.Body, tt.wantBody)
				}
				return
			}
			var got GrammarCheck
			if err := json.Unmarshal([]byte(resp.Body), &got); err != nil {
				t.Fatalf("body %s: %v", resp.Body, err)
			}
			if len(got.Cards) != tt.wantCards {
				t.Errorf("cards = %d, want %d (%s)", len(got.Cards), tt.wantCards, resp.Body)
			}
		})
	}
}

// TestGrammarOutcomeCause checks the failure, availability, and cause values produced by grammarOutcome.
func TestGrammarOutcomeCause(t *testing.T) {
	badHint := pieWith(`"hint":"(pies)"`, `"hint":"(dwa piesy, liczba mnoga)"`)
	tests := []struct {
		name            string
		resp            AIResponse
		callErr         error
		wantFail        AIFailureError
		wantUnavailable bool
		wantCause       string
	}{
		{name: "cards have no cause", resp: grammarAnswer(pieCard), wantFail: "", wantCause: ""},
		{name: "failed call is unavailable with no cause", callErr: errors.New("connection reset by peer"), wantUnavailable: true, wantCause: ""},
		{name: "safety refusal has no cause", resp: AIResponse{FinishReason: "SAFETY"}, wantFail: Refused, wantCause: ""},
		{name: "blocked prompt has no cause", resp: AIResponse{BlockedReason: "PROHIBITED_CONTENT"}, wantFail: Refused, wantCause: ""},
		{name: "output limit", resp: AIResponse{FinishReason: "MAX_TOKENS", Text: grammarAnswer(pieCard).Text}, wantFail: Invalid, wantCause: "finish reason"},
		{name: "continuation stop", resp: AIResponse{FinishReason: "CONTINUATION", Text: grammarAnswer(pieCard).Text}, wantFail: Invalid, wantCause: "finish reason"},
		{name: "non-JSON text", resp: AIResponse{FinishReason: "STOP", Text: "psy"}, wantFail: Invalid, wantCause: "not the JSON of the schema"},
		{name: "unknown member", resp: grammarAnswer(pieWith(`"table":`, `"note":"x","table":`)), wantFail: Invalid, wantCause: "not the JSON of the schema"},
		{name: "11 cards", resp: grammarAnswer(slices.Repeat([]string{pieCard}, 11)...), wantFail: Invalid, wantCause: "11 cards"},
		{name: "hint with used form in second card", resp: grammarAnswer(pieCard, badHint), wantFail: Invalid,
			wantCause: "card 2: grammar.hint must not contain grammar.used"},
		{name: "card without hint", resp: grammarAnswer(pieWith(`"hint":"(pies)",`, "")), wantFail: Invalid,
			wantCause: "card 1: grammar.hint must have 1 to 200 characters"},
		{name: "sentence without gap", resp: grammarAnswer(pieWith(`"sentence":"Na podwórku biegają dwa ___."`, `"sentence":"Na podwórku biegają dwa psy."`)),
			wantFail: Invalid, wantCause: "card 1: examplePl must have ___ exactly once"},
		{name: "card without facts and slots has no cause",
			resp:     grammarAnswer(pieWith(`"facts":["rzeczownik","rodzaj męski żywotny"],`, "", `"slots":["Mianownik","liczba mnoga","niemęskoosobowy","końcówka -y"],`, "")),
			wantFail: "", wantCause: ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, fail, unavailable, cause := grammarOutcome(tt.resp, tt.callErr)
			if fail != tt.wantFail || unavailable != tt.wantUnavailable || cause != tt.wantCause {
				t.Errorf("got (%q, %t, %q), want (%q, %t, %q)", fail, unavailable, cause, tt.wantFail, tt.wantUnavailable, tt.wantCause)
			}
		})
	}
}

func TestGrammarCheckAIRequest(t *testing.T) {
	const cardsSchema = `{"type":"array","items":{"type":"object","properties":{"topic":{"type":"string"},"used":{"type":"string"},"right":{"type":"string"},"sentence":{"type":"string"},"answer":{"type":"string"},"alternatives":{"type":"array","items":{"type":"string"},"maxItems":8},"hint":{"type":"string"},"facts":{"type":"array","items":{"type":"string"},"maxItems":4},"slots":{"type":"array","items":{"type":"string"},"maxItems":5},"rule":{"type":"string"},"examples":{"type":"array","items":{"type":"string"},"minItems":2,"maxItems":3},"table":{"anyOf":[{"type":"object","properties":{"title":{"type":"string"},"columns":{"type":"array","items":{"type":"string"},"minItems":3,"maxItems":3},"groups":{"type":"array","items":{"type":"object","properties":{"title":{"anyOf":[{"type":"string"},{"type":"null"}]},"rows":{"type":"array","items":{"type":"object","properties":{"names":{"type":"array","items":{"type":"string"},"minItems":1,"maxItems":3},"endings":{"type":"string"},"examples":{"type":"array","items":{"type":"string"},"minItems":1,"maxItems":3},"hit":{"type":"boolean"}},"propertyOrdering":["names","endings","examples","hit"],"required":["names","endings","examples","hit"],"additionalProperties":false},"minItems":1,"maxItems":8}},"propertyOrdering":["title","rows"],"required":["title","rows"],"additionalProperties":false},"minItems":1,"maxItems":4}},"propertyOrdering":["title","columns","groups"],"required":["title","columns","groups"],"additionalProperties":false},{"type":"null"}]}},"propertyOrdering":["topic","used","right","sentence","answer","alternatives","hint","facts","slots","rule","examples","table"],"required":["topic","used","right","sentence","answer","alternatives","hint","facts","slots","rule","examples","table"],"additionalProperties":false},"maxItems":10}`
	const wantSchema = `{"additionalProperties":false,"properties":{"cards":` + cardsSchema + `},"propertyOrdering":["cards"],"required":["cards"],"type":"object"}`
	badHint := pieWith(`"hint":"(pies)"`, `"hint":"(dwa piesy, liczba mnoga)"`)
	tests := []struct {
		name  string
		index int
	}{
		{name: "first call", index: 0},
		{name: "retry call", index: 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := t.Context()
			pool, srv, rodzina, _ := groupFixture(t)
			if _, err := pool.Exec(ctx, "UPDATE users SET ai_consent_at = now() WHERE id = $1", subOla); err != nil {
				t.Fatal(err)
			}
			type call struct {
				req         AIRequest
				deadline    time.Time
				hasDeadline bool
			}
			var calls []call
			replies := []AIResponse{grammarAnswer(badHint), grammarAnswer(pieCard)}
			srv.AI = func(ctx context.Context, req AIRequest) (AIResponse, error) {
				deadline, hasDeadline := ctx.Deadline()
				calls = append(calls, call{req: req, deadline: deadline, hasDeadline: hasDeadline})
				if len(calls) > len(replies) {
					return AIResponse{}, errors.New("no reply")
				}
				return replies[len(calls)-1], nil
			}

			before := time.Now()
			resp := callHandler(srv, http.MethodPost, "/v1/groups/"+rodzina+"/grammar-checks", subOla, `{"text":"Idę do sklep."}`)
			after := time.Now()
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("status = %d, want 200 (body %s)", resp.StatusCode, resp.Body)
			}
			if len(calls) != 2 {
				t.Fatalf("calls = %d, want 2", len(calls))
			}
			got := calls[tt.index]
			gotSchema, err := json.Marshal(got.req.Schema, json.Deterministic(true))
			if err != nil {
				t.Fatal(err)
			}
			if string(gotSchema) != wantSchema {
				t.Errorf("schema = %s, want %s", gotSchema, wantSchema)
			}
			got.req.Schema = nil
			if want := (AIRequest{Model: "gemini-helium", Effort: "HIGH", MaxTokens: 64000, System: grammarPrompt, Input: `{"text":"Idę do sklep."}`}); !reflect.DeepEqual(got.req, want) {
				t.Errorf("request = %+v, want %+v", got.req, want)
			}
			if earliest, latest := before.Add(120*time.Second), after.Add(120*time.Second); !got.hasDeadline || got.deadline.Before(earliest) || got.deadline.After(latest) {
				t.Errorf("deadline = %v (set: %t), want from %v to %v", got.deadline, got.hasDeadline, earliest, latest)
			}
		})
	}
}

// TestGrammarPromptExample checks that the worked example of the prompt parses cleanly with grammarOutcome.
func TestGrammarPromptExample(t *testing.T) {
	_, example, found := strings.Cut(grammarPrompt, `For input {"text":"dwa piesy"}, return `)
	if !found {
		t.Fatal("the prompt has no worked example")
	}
	cards, fail, unavailable, cause := grammarOutcome(AIResponse{FinishReason: "STOP", Text: strings.TrimSuffix(strings.TrimSpace(example), ".")}, nil)
	if fail != "" || unavailable || cause != "" || len(cards) != 1 {
		t.Errorf("got (fail=%q, unavail=%t, cause=%q, cards=%d), want clean 1 card", fail, unavailable, cause, len(cards))
	}
}
