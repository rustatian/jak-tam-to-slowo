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

const needsConsent = `{"message":"AI consent is required"}`

const draftCard = `{"pl":"Słowo","ru":"Слово","examplePl":"Nie znam tego słowa.","exampleRu":"Я не знаю этого слова.","meaningRu":"Единица речи","alternativesPl":["Wyraz"],"alternativesRu":[]}`

const secondDraftCard = `{"pl":"Łuk","ru":"Лук","examplePl":"Strzelam z łuku.","exampleRu":"Я стреляю из лука.","meaningRu":"оружие для стрельбы","alternativesPl":[],"alternativesRu":[]}`

const cardResult = `{"cards":[{"alternativesPl":["Wyraz"],"examplePl":"Nie znam tego słowa.","exampleRu":"Я не знаю этого слова.","meaningRu":"Единица речи","pl":"Słowo","ru":"Слово"}]}`

func draftReply(cards ...string) AIResponse {
	return AIResponse{FinishReason: "STOP", Text: `{"cards":[` + strings.Join(cards, ",") + `]}`}
}

func TestCreateDraftValidationAndGates(t *testing.T) {
	const textRule = `{"message":"text must have 1 to 200 characters"}`
	const textWordRule = `{"message":"text must have at most 2 words"}`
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
		{name: "valid trimmed input", sub: subOla, body: `{"text":"  słowo  "}`, wantStatus: 200, wantBody: cardResult, wantCalls: 1, wantInput: `{"text":"słowo"}`},
		{name: "two-word reflexive verb passes", sub: subOla, body: `{"text":"  angażować się  "}`, wantStatus: 200, wantBody: cardResult, wantCalls: 1, wantInput: `{"text":"angażować się"}`},
		{name: "two-word compound term passes", sub: subOla, body: `{"text":"kwas foliowy"}`, wantStatus: 200, wantBody: cardResult, wantCalls: 1, wantInput: `{"text":"kwas foliowy"}`},
		{name: "200 letters in text pass", sub: subOla, body: `{"text":"` + strings.Repeat("ż", 200) + `"}`, wantStatus: 200, wantBody: cardResult, wantCalls: 1, wantInput: `{"text":"` + strings.Repeat("ż", 200) + `"}`},
		{name: "unknown field is ignored", sub: subOla, body: `{"text":"dom","extra":"ignored"}`, wantStatus: 200, wantBody: cardResult, wantCalls: 1, wantInput: `{"text":"dom"}`},
		{name: "idiom draft accepts multi-word text", sub: subOla, body: `{"text":"  gdzie diabeł mówi dobranoc  ","kind":"idiom"}`, wantStatus: 200, wantCalls: 1, wantInput: `{"text":"gdzie diabeł mówi dobranoc"}`},
		{name: "unknown draft kind is rejected", sub: subOla, body: `{"text":"dom","kind":"grammar"}`, wantStatus: 400, wantBody: `{"message":"kind must be translation or idiom"}`},
		{name: "201 letters in text are rejected", sub: subOla, body: `{"text":"` + strings.Repeat("ż", 201) + `"}`, wantStatus: 400, wantBody: textRule},
		{name: "body without text is rejected", sub: subOla, body: `{}`, wantStatus: 400, wantBody: textRule},
		{name: "blank text is rejected", sub: subOla, body: `{"text":"   "}`, wantStatus: 400, wantBody: textRule},
		{name: "text with line break is rejected", sub: subOla, body: `{"text":"dom\nkot"}`, wantStatus: 400, wantBody: textRule},
		{name: "three words in text are rejected", sub: subOla, body: `{"text":"nie podejmuję się"}`, wantStatus: 400, wantBody: textWordRule},
		{name: "invalid JSON body is rejected", sub: subOla, body: `{"text":`, wantStatus: 400, wantBody: notJSON},
		{name: "unauthenticated returns 401", sub: "", body: `{"text":"słowo"}`, wantStatus: 401, wantBody: `{"message":"unauthorized"}`},
		{name: "user without AI consent is refused", sub: subAdam, body: `{"text":"słowo"}`, wantStatus: 403, wantBody: needsConsent},
		{name: "consent is checked before body", sub: subAdam, body: `{"text":`, wantStatus: 403, wantBody: needsConsent},
		{name: "member of another group is refused before consent", sub: subEwa, body: `{"text":"słowo"}`, wantStatus: 403, wantBody: notMember},
		{name: "user without group is refused as non-member", sub: subJan, body: `{"text":"słowo"}`, wantStatus: 403, wantBody: notMember},
		{name: "nil AI returns 503", sub: subOla, body: `{"text":"słowo"}`, nilAI: true, wantStatus: 503, wantBody: `{"message":"AI service is unavailable"}`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := t.Context()
			pool, srv, rodzina, _ := groupFixture(t)
			if _, err := pool.Exec(ctx, "UPDATE users SET ai_consent_at = now() WHERE id IN ($1, $2)", subOla, subEwa); err != nil {
				t.Fatal(err)
			}
			var gotInputs []string
			if !tt.nilAI {
				srv.AI = func(_ context.Context, req AIRequest) (AIResponse, error) {
					gotInputs = append(gotInputs, req.Input)
					return draftReply(draftCard), nil
				}
			}

			resp := callHandler(srv, http.MethodPost, "/v1/groups/"+rodzina+"/drafts", tt.sub, tt.body)
			if resp.StatusCode != tt.wantStatus {
				t.Fatalf("status = %d, want %d (body %s)", resp.StatusCode, tt.wantStatus, resp.Body)
			}
			if len(gotInputs) != tt.wantCalls {
				t.Errorf("AI calls = %d, want %d", len(gotInputs), tt.wantCalls)
			}
			if tt.wantInput != "" && len(gotInputs) > 0 && gotInputs[0] != tt.wantInput {
				t.Errorf("AI input = %s, want %s", gotInputs[0], tt.wantInput)
			}
			if tt.wantBody != "" && resp.Body != tt.wantBody {
				t.Errorf("body = %s, want %s", resp.Body, tt.wantBody)
			}
		})
	}
}

func TestCreateDraftOutcomesAndRetries(t *testing.T) {
	cardWith := func(oldNew ...string) string { return strings.NewReplacer(oldNew...).Replace(draftCard) }
	lineBreak, err := json.Marshal("Nie znam\ntego słowa.")
	if err != nil {
		t.Fatal(err)
	}
	type aiReply struct {
		resp AIResponse
		err  error
	}

	const refusedBody = `{"error":"refused","message":"the AI model refused the request"}`
	const invalidBody = `{"error":"invalid","message":"the AI model gave an invalid answer"}`
	const unavailBody = `{"message":"AI service is unavailable"}`

	sixCards := []string{
		cardWith(`"meaningRu":"Единица речи"`, `"meaningRu":"значение 1"`),
		cardWith(`"meaningRu":"Единица речи"`, `"meaningRu":"значение 2"`),
		cardWith(`"meaningRu":"Единица речи"`, `"meaningRu":"значение 3"`),
		cardWith(`"meaningRu":"Единица речи"`, `"meaningRu":"значение 4"`),
		cardWith(`"meaningRu":"Единица речи"`, `"meaningRu":"значение 5"`),
		cardWith(`"meaningRu":"Единица речи"`, `"meaningRu":"значение 6"`),
	}

	tests := []struct {
		name         string
		body         string
		answer       AIResponse
		callErr      error
		replies      []aiReply
		wantCalls    int
		wantStatus   int
		wantBody     string
		wantPl       []string
		wantMeanings []string
	}{
		{name: "single card succeeds", answer: draftReply(draftCard), wantCalls: 1, wantStatus: 200, wantBody: cardResult},
		{name: "multiple meanings return all cards in order", body: `{"text":"лук"}`, answer: draftReply(draftCard, secondDraftCard),
			wantCalls: 1, wantStatus: 200,
			wantPl:       []string{"Słowo", "Łuk"},
			wantMeanings: []string{"Единица речи", "оружие для стрельбы"}},
		{name: "6 cards pass", body: `{"text":"zamek"}`, answer: draftReply(sixCards...),
			wantCalls: 1, wantStatus: 200,
			wantPl:       []string{"Słowo", "Słowo", "Słowo", "Słowo", "Słowo", "Słowo"},
			wantMeanings: []string{"значение 1", "значение 2", "значение 3", "значение 4", "значение 5", "значение 6"}},
		{name: "card without Polish alternatives passes", answer: draftReply(cardWith(`["Wyraz"]`, `[]`)), wantCalls: 1, wantStatus: 200,
			wantBody: `{"cards":[{"examplePl":"Nie znam tego słowa.","exampleRu":"Я не знаю этого слова.","meaningRu":"Единица речи","pl":"Słowo","ru":"Слово"}]}`},
		{name: "retries once after invalid draft and succeeds", replies: []aiReply{{resp: draftReply(cardWith(`"pl":"Słowo"`, `"pl":" "`))}, {resp: draftReply(draftCard)}},
			wantCalls: 2, wantStatus: 200, wantBody: cardResult},
		{name: "card texts are trimmed", answer: draftReply(cardWith(`"pl":"Słowo"`, `"pl":"  Słowo  "`, `["Wyraz"]`, `[" Wyraz "]`)),
			wantCalls: 1, wantStatus: 200, wantBody: cardResult},
		{name: "0 cards fails invalid after retry", answer: draftReply(), wantCalls: 2, wantStatus: 422, wantBody: invalidBody},
		{name: "7 cards fails invalid after retry", answer: draftReply(append(slices.Clone(sixCards), secondDraftCard)...), wantCalls: 2, wantStatus: 422, wantBody: invalidBody},
		{name: "duplicate cards fail invalid after retry", answer: draftReply(draftCard, cardWith(`"pl":"Słowo"`, `"pl":"  słowo  "`, `"meaningRu":"Единица речи"`, `"meaningRu":"единица речи"`)),
			wantCalls: 2, wantStatus: 422, wantBody: invalidBody},
		{name: "blank term fails invalid after retry", answer: draftReply(cardWith(`"pl":"Słowo"`, `"pl":" "`)), wantCalls: 2, wantStatus: 422, wantBody: invalidBody},
		{name: "201-char term fails invalid after retry", answer: draftReply(cardWith(`"pl":"Słowo"`, `"pl":"`+strings.Repeat("ż", 201)+`"`)), wantCalls: 2, wantStatus: 422, wantBody: invalidBody},
		{name: "line break in example fails invalid after retry", answer: draftReply(cardWith(`"Nie znam tego słowa."`, string(lineBreak))), wantCalls: 2, wantStatus: 422, wantBody: invalidBody},
		{name: "9 alternatives fails invalid after retry", answer: draftReply(cardWith(`["Wyraz"]`, `["w1","w2","w3","w4","w5","w6","w7","w8","w9"]`)), wantCalls: 2, wantStatus: 422, wantBody: invalidBody},
		{name: "missing card field in second card fails invalid after retry", answer: draftReply(draftCard, cardWith(`"pl":"Słowo"`, `"pl":"Inne"`, `,"alternativesRu":[]`, "")),
			wantCalls: 2, wantStatus: 422, wantBody: invalidBody},
		{name: "three-word pl in second card fails invalid after retry", answer: draftReply(draftCard, cardWith(`"pl":"Słowo"`, `"pl":"Nie podejmuję się"`)),
			wantCalls: 2, wantStatus: 422, wantBody: invalidBody},
		{name: "unknown member fails invalid after retry", answer: draftReply(cardWith(`"alternativesRu":[]`, `"alternativesRu":[],"note":"x"`)), wantCalls: 2, wantStatus: 422, wantBody: invalidBody},
		{name: "non-JSON text fails invalid after retry", answer: AIResponse{FinishReason: "STOP", Text: "Słowo"}, wantCalls: 2, wantStatus: 422, wantBody: invalidBody},
		{name: "MAX_TOKENS fails invalid after retry", answer: AIResponse{FinishReason: "MAX_TOKENS", Text: draftReply(draftCard).Text}, wantCalls: 2, wantStatus: 422, wantBody: invalidBody},
		{name: "CONTINUATION fails invalid after retry", answer: AIResponse{FinishReason: "CONTINUATION", Text: draftReply(draftCard).Text}, wantCalls: 2, wantStatus: 422, wantBody: invalidBody},
		{name: "safety refusal returns 422 without retry", answer: AIResponse{FinishReason: "SAFETY"}, wantCalls: 1, wantStatus: 422, wantBody: refusedBody},
		{name: "blocked prompt returns 422 without retry", answer: AIResponse{BlockedReason: "PROHIBITED_CONTENT"}, wantCalls: 1, wantStatus: 422, wantBody: refusedBody},
		{name: "status 503 returns 503 without retry", callErr: &AIError{Status: 503}, wantCalls: 1, wantStatus: 503, wantBody: unavailBody},
		{name: "status 429 returns 503 without retry", callErr: &AIError{Status: 429}, wantCalls: 1, wantStatus: 503, wantBody: unavailBody},
		{name: "network error returns 503 without retry", callErr: errors.New("connection reset by peer"), wantCalls: 1, wantStatus: 503, wantBody: unavailBody},
		{name: "deadline exceeded returns 503 without retry", callErr: context.DeadlineExceeded, wantCalls: 1, wantStatus: 503, wantBody: unavailBody},
		{name: "status 400 returns 503 without retry", callErr: &AIError{Status: 400}, wantCalls: 1, wantStatus: 503, wantBody: unavailBody},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := t.Context()
			pool, srv, rodzina, _ := groupFixture(t)
			if _, err := pool.Exec(ctx, "UPDATE users SET ai_consent_at = now() WHERE id = $1", subOla); err != nil {
				t.Fatal(err)
			}
			var calls []AIRequest
			srv.AI = func(_ context.Context, req AIRequest) (AIResponse, error) {
				calls = append(calls, req)
				if len(tt.replies) > 0 {
					r := tt.replies[min(len(calls)-1, len(tt.replies)-1)]
					return r.resp, r.err
				}
				return tt.answer, tt.callErr
			}

			body := tt.body
			if body == "" {
				body = `{"text":"słowo"}`
			}
			resp := callHandler(srv, http.MethodPost, "/v1/groups/"+rodzina+"/drafts", subOla, body)
			if resp.StatusCode != tt.wantStatus {
				t.Fatalf("status = %d, want %d (body %s)", resp.StatusCode, tt.wantStatus, resp.Body)
			}
			if len(calls) != tt.wantCalls {
				t.Errorf("calls = %d, want %d", len(calls), tt.wantCalls)
			}
			if tt.wantBody != "" {
				if resp.Body != tt.wantBody {
					t.Errorf("body = %s, want %s", resp.Body, tt.wantBody)
				}
				return
			}
			var got Draft
			if err := json.Unmarshal([]byte(resp.Body), &got); err != nil {
				t.Fatalf("body %s: %v", resp.Body, err)
			}
			gotPl := make([]string, len(got.Cards))
			gotMeanings := make([]string, len(got.Cards))
			for i, card := range got.Cards {
				gotPl[i] = card.Pl
				gotMeanings[i] = card.MeaningRu
			}
			if !slices.Equal(gotPl, tt.wantPl) || !slices.Equal(gotMeanings, tt.wantMeanings) {
				t.Errorf("cards = (pl=%v, meaningRu=%v), want (pl=%v, meaningRu=%v)", gotPl, gotMeanings, tt.wantPl, tt.wantMeanings)
			}
		})
	}
}

// TestDraftOutcomeCause checks the failure, availability, and cause values produced by draftOutcome.
func TestDraftOutcomeCause(t *testing.T) {
	cardWith := func(oldNew ...string) string { return strings.NewReplacer(oldNew...).Replace(draftCard) }
	tests := []struct {
		name            string
		input           DraftCreate
		answer          AIResponse
		callErr         error
		wantFail        AIFailureError
		wantUnavailable bool
		wantCause       string
	}{
		{name: "single card has no cause", answer: draftReply(draftCard), wantFail: "", wantCause: ""},
		{name: "two distinct cards have no cause", answer: draftReply(draftCard, secondDraftCard), wantFail: "", wantCause: ""},
		{name: "call error is unavailable with no cause", callErr: errors.New("down"), wantUnavailable: true, wantCause: ""},
		{name: "safety refusal has no cause", answer: AIResponse{FinishReason: "SAFETY"}, wantFail: Refused, wantCause: ""},
		{name: "blocked prompt has no cause", answer: AIResponse{BlockedReason: "SAFETY"}, wantFail: Refused, wantCause: ""},
		{name: "output limit", answer: AIResponse{FinishReason: "MAX_TOKENS", Text: draftReply(draftCard).Text}, wantFail: Invalid, wantCause: "finish reason"},
		{name: "non-JSON text", answer: AIResponse{FinishReason: "STOP", Text: "Słowo"}, wantFail: Invalid, wantCause: "not the JSON of the schema"},
		{name: "0 cards", answer: draftReply(), wantFail: Invalid, wantCause: "0 cards"},
		{name: "7 cards", answer: draftReply(draftCard, draftCard, draftCard, draftCard, draftCard, draftCard, draftCard), wantFail: Invalid, wantCause: "7 cards"},
		{name: "missing card field", answer: draftReply(cardWith(`,"alternativesRu":[]`, "")), wantFail: Invalid, wantCause: "card 1: a card field is missing"},
		{name: "missing field in card 2", answer: draftReply(draftCard, cardWith(`,"alternativesRu":[]`, "")), wantFail: Invalid, wantCause: "card 2: a card field is missing"},
		{name: "201-char meaning", answer: draftReply(cardWith(`"meaningRu":"Единица речи"`, `"meaningRu":"`+strings.Repeat("я", 201)+`"`)), wantFail: Invalid,
			wantCause: "card 1: meaningRu must have 1 to 200 characters"},
		{name: "three-word pl", answer: draftReply(cardWith(`"pl":"Słowo"`, `"pl":"Nie podejmuję się"`)), wantFail: Invalid,
			wantCause: "card 1: pl must have at most 2 words"},
		{name: "three-word pl allowed for idiom", input: DraftCreate{Text: "prosto z mostu", Kind: new(DraftKindIdiom)},
			answer: draftReply(cardWith(`"pl":"Słowo"`, `"pl":"Prosto z mostu"`)), wantFail: "", wantCause: ""},
		{name: "9 alternatives", answer: draftReply(cardWith(`["Wyraz"]`, `["w1","w2","w3","w4","w5","w6","w7","w8","w9"]`)), wantFail: Invalid,
			wantCause: "card 1: alternativesPl must have at most 8 terms of 1 to 200 characters"},
		{name: "duplicate meaning", answer: draftReply(draftCard, cardWith(`"pl":"Słowo"`, `"pl":"slowo"`, `"meaningRu":"Единица речи"`, `"meaningRu":"единица речи"`)),
			wantFail: Invalid, wantCause: "card 2: duplicate meaning"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, fail, unavailable, cause := draftOutcome(tt.input, tt.answer, tt.callErr)
			if fail != tt.wantFail || unavailable != tt.wantUnavailable || cause != tt.wantCause {
				t.Errorf("got (%q, %t, %q), want (%q, %t, %q)", fail, unavailable, cause, tt.wantFail, tt.wantUnavailable, tt.wantCause)
			}
		})
	}
}

func TestDraftAIRequest(t *testing.T) {
	const wantCardsSchema = `{"type":"array","items":{"type":"object","properties":{"pl":{"type":"string"},"ru":{"type":"string"},"examplePl":{"type":"string"},"exampleRu":{"type":"string"},"meaningRu":{"type":"string"},"alternativesPl":{"type":"array","items":{"type":"string"},"maxItems":8},"alternativesRu":{"type":"array","items":{"type":"string"},"maxItems":8}},"propertyOrdering":["pl","ru","examplePl","exampleRu","meaningRu","alternativesPl","alternativesRu"],"required":["pl","ru","examplePl","exampleRu","meaningRu","alternativesPl","alternativesRu"],"additionalProperties":false},"minItems":1,"maxItems":6}`
	const wantSchema = `{"additionalProperties":false,"properties":{"cards":` + wantCardsSchema + `},"propertyOrdering":["cards"],"required":["cards"],"type":"object"}`
	tests := []struct {
		name       string
		body       string
		wantSystem string
		wantInput  string
	}{
		{name: "translation text", body: `{"text":"słowo"}`, wantSystem: draftPrompt, wantInput: `{"text":"słowo"}`},
		{name: "idiom text", body: `{"text":"prosto z mostu","kind":"idiom"}`, wantSystem: idiomDraftPrompt, wantInput: `{"text":"prosto z mostu"}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := t.Context()
			pool, srv, rodzina, _ := groupFixture(t)
			if _, err := pool.Exec(ctx, "UPDATE users SET ai_consent_at = now() WHERE id = $1", subOla); err != nil {
				t.Fatal(err)
			}
			var calls []AIRequest
			var deadline time.Time
			var hasDeadline bool
			srv.AI = func(ctx context.Context, req AIRequest) (AIResponse, error) {
				calls = append(calls, req)
				deadline, hasDeadline = ctx.Deadline()
				return draftReply(draftCard), nil
			}

			before := time.Now()
			resp := callHandler(srv, http.MethodPost, "/v1/groups/"+rodzina+"/drafts", subOla, tt.body)
			after := time.Now()
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("status = %d, want 200 (body %s)", resp.StatusCode, resp.Body)
			}
			if len(calls) != 1 {
				t.Fatalf("calls = %d, want 1", len(calls))
			}
			got := calls[0]
			gotSchema, err := json.Marshal(got.Schema, json.Deterministic(true))
			if err != nil {
				t.Fatal(err)
			}
			if string(gotSchema) != wantSchema {
				t.Errorf("schema = %s, want %s", gotSchema, wantSchema)
			}
			got.Schema = nil
			if want := (AIRequest{Model: "gemini-helium", Effort: "HIGH", MaxTokens: 64000, System: tt.wantSystem, Input: tt.wantInput}); !reflect.DeepEqual(got, want) {
				t.Errorf("request = %+v, want %+v", got, want)
			}
			if earliest, latest := before.Add(80*time.Second), after.Add(80*time.Second); !hasDeadline || deadline.Before(earliest) || deadline.After(latest) {
				t.Errorf("deadline = %v (set: %t), want from %v to %v", deadline, hasDeadline, earliest, latest)
			}
		})
	}
}
