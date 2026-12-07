package api

import (
	"context"
	"encoding/json/v2"
	"errors"
	"maps"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

const needsConsent = `{"message":"AI consent is required"}`

const draftCard = `{"pl":"Słowo","ru":"Слово","examplePl":"Nie znam tego słowa.","exampleRu":"Я не знаю этого слова.","meaningRu":"Единица речи","alternativesPl":["Wyraz"],"alternativesRu":[]}`

const cardResult = `{"card":{"alternativesPl":["Wyraz"],"examplePl":"Nie znam tego słowa.","exampleRu":"Я не знаю этого слова.","meaningRu":"Единица речи","pl":"Słowo","ru":"Слово"}}`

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
		{name: "picked meaning is trimmed and placed first", sub: subOla, body: `{"text":"лук","meaningRu":"  овощ  "}`, wantStatus: 200, wantBody: cardResult, wantCalls: 1, wantInput: `{"meaningRu":"овощ","text":"лук"}`},
		{name: "null meaningRu omits meaningRu", sub: subOla, body: `{"text":"лук","meaningRu":null}`, wantStatus: 200, wantBody: cardResult, wantCalls: 1, wantInput: `{"text":"лук"}`},
		{name: "200 letters in text pass", sub: subOla, body: `{"text":"` + strings.Repeat("ż", 200) + `"}`, wantStatus: 200, wantBody: cardResult, wantCalls: 1, wantInput: `{"text":"` + strings.Repeat("ż", 200) + `"}`},
		{name: "200 letters in meaningRu pass", sub: subOla, body: `{"text":"лук","meaningRu":"` + strings.Repeat("я", 200) + `"}`, wantStatus: 200, wantBody: cardResult, wantCalls: 1, wantInput: `{"meaningRu":"` + strings.Repeat("я", 200) + `","text":"лук"}`},
		{name: "unknown field is ignored", sub: subOla, body: `{"text":"dom","extra":"ignored"}`, wantStatus: 200, wantBody: cardResult, wantCalls: 1, wantInput: `{"text":"dom"}`},
		{name: "idiom draft accepts multi-word text", sub: subOla, body: `{"text":"  gdzie diabeł mówi dobranoc  ","kind":"idiom"}`, wantStatus: 200, wantCalls: 1, wantInput: `{"text":"gdzie diabeł mówi dobranoc"}`},
		{name: "unknown draft kind is rejected", sub: subOla, body: `{"text":"dom","kind":"grammar"}`, wantStatus: 400, wantBody: `{"message":"kind must be translation or idiom"}`},
		{name: "201 letters in text are rejected", sub: subOla, body: `{"text":"` + strings.Repeat("ż", 201) + `"}`, wantStatus: 400, wantBody: textRule},
		{name: "body without text is rejected", sub: subOla, body: `{}`, wantStatus: 400, wantBody: textRule},
		{name: "blank text is rejected", sub: subOla, body: `{"text":"   "}`, wantStatus: 400, wantBody: textRule},
		{name: "text with line break is rejected", sub: subOla, body: `{"text":"dom\nkot"}`, wantStatus: 400, wantBody: textRule},
		{name: "three words in text are rejected", sub: subOla, body: `{"text":"nie podejmuję się"}`, wantStatus: 400, wantBody: textWordRule},
		{name: "201 letters in meaningRu are rejected", sub: subOla, body: `{"text":"лук","meaningRu":"` + strings.Repeat("я", 201) + `"}`, wantStatus: 400, wantBody: meaningRuRule},
		{name: "empty meaningRu is rejected", sub: subOla, body: `{"text":"лук","meaningRu":""}`, wantStatus: 400, wantBody: meaningRuRule},
		{name: "first broken rule decides message", sub: subOla, body: `{"text":"","meaningRu":""}`, wantStatus: 400, wantBody: textRule},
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
			ctx := context.Background()
			pool, srv, rodzina, _ := groupFixture(t)
			if _, err := pool.Exec(ctx, "UPDATE users SET ai_consent_at = now() WHERE id IN ($1, $2)", subOla, subEwa); err != nil {
				t.Fatal(err)
			}
			var gotInputs []string
			if !tt.nilAI {
				srv.AI = func(_ context.Context, req AIRequest) (AIResponse, error) {
					gotInputs = append(gotInputs, req.Input)
					return AIResponse{
						FinishReason: "STOP",
						Text:         `{"result":{"kind":"draft","card":` + draftCard + `}}`,
					}, nil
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
	reply := func(result string) AIResponse {
		return AIResponse{FinishReason: "STOP", Text: `{"result":` + result + `}`}
	}
	draft := func(card string) AIResponse { return reply(`{"kind":"draft","card":` + card + `}`) }
	choices := func(list string) AIResponse { return reply(`{"kind":"choices","choices":` + list + `}`) }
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

	tests := []struct {
		name       string
		body       string
		answer     AIResponse
		callErr    error
		replies    []aiReply
		wantCalls  int
		wantStatus int
		wantBody   string
	}{
		{name: "draft gives card", answer: draft(draftCard), wantCalls: 1, wantStatus: 200, wantBody: cardResult},
		{name: "card without Polish alternatives passes", answer: draft(cardWith(`["Wyraz"]`, `[]`)), wantCalls: 1, wantStatus: 200,
			wantBody: `{"card":{"examplePl":"Nie znam tego słowa.","exampleRu":"Я не знаю этого слова.","meaningRu":"Единица речи","pl":"Słowo","ru":"Слово"}}`},
		{name: "retries once after invalid draft and succeeds", replies: []aiReply{{resp: draft(cardWith(`"pl":"Słowo"`, `"pl":" "`))}, {resp: draft(draftCard)}},
			wantCalls: 2, wantStatus: 200, wantBody: cardResult},
		{name: "card texts are trimmed", answer: draft(cardWith(`"pl":"Słowo"`, `"pl":"  Słowo  "`, `["Wyraz"]`, `[" Wyraz "]`)),
			wantCalls: 1, wantStatus: 200, wantBody: cardResult},
		{name: "two meanings give choices", body: `{"text":"лук"}`, answer: choices(`["Овощ"," Оружие "]`),
			wantCalls: 1, wantStatus: 200, wantBody: `{"choices":["Овощ","Оружие"]}`},
		{name: "kind is case-insensitive", answer: reply(`{"kind":"Draft","card":` + draftCard + `}`), wantCalls: 1, wantStatus: 200, wantBody: cardResult},
		{name: "8 meanings pass", body: `{"text":"лук"}`, answer: choices(`["м1","м2","м3","м4","м5","м6","м7","м8"]`),
			wantCalls: 1, wantStatus: 200, wantBody: `{"choices":["м1","м2","м3","м4","м5","м6","м7","м8"]}`},
		{name: "unknown kind fails invalid after retry", answer: reply(`{"kind":"other","card":` + draftCard + `}`), wantCalls: 2, wantStatus: 422, wantBody: invalidBody},
		{name: "card with choices fails invalid after retry", answer: reply(`{"kind":"draft","card":` + draftCard + `,"choices":["Овощ","Оружие"]}`), wantCalls: 2, wantStatus: 422, wantBody: invalidBody},
		{name: "blank term fails invalid after retry", answer: draft(cardWith(`"pl":"Słowo"`, `"pl":" "`)), wantCalls: 2, wantStatus: 422, wantBody: invalidBody},
		{name: "201-char term fails invalid after retry", answer: draft(cardWith(`"pl":"Słowo"`, `"pl":"`+strings.Repeat("ż", 201)+`"`)), wantCalls: 2, wantStatus: 422, wantBody: invalidBody},
		{name: "line break in example fails invalid after retry", answer: draft(cardWith(`"Nie znam tego słowa."`, string(lineBreak))), wantCalls: 2, wantStatus: 422, wantBody: invalidBody},
		{name: "9 alternatives fails invalid after retry", answer: draft(cardWith(`["Wyraz"]`, `["w1","w2","w3","w4","w5","w6","w7","w8","w9"]`)), wantCalls: 2, wantStatus: 422, wantBody: invalidBody},
		{name: "missing card field fails invalid after retry", answer: draft(cardWith(`,"alternativesRu":[]`, "")), wantCalls: 2, wantStatus: 422, wantBody: invalidBody},
		{name: "unknown member fails invalid after retry", answer: draft(cardWith(`"alternativesRu":[]`, `"alternativesRu":[],"note":"x"`)), wantCalls: 2, wantStatus: 422, wantBody: invalidBody},
		{name: "no choices fails invalid after retry", body: `{"text":"лук"}`, answer: choices(`[]`), wantCalls: 2, wantStatus: 422, wantBody: invalidBody},
		{name: "one choice fails invalid after retry", body: `{"text":"лук"}`, answer: choices(`["Овощ"]`), wantCalls: 2, wantStatus: 422, wantBody: invalidBody},
		{name: "9 choices fails invalid after retry", body: `{"text":"лук"}`, answer: choices(`["м1","м2","м3","м4","м5","м6","м7","м8","м9"]`), wantCalls: 2, wantStatus: 422, wantBody: invalidBody},
		{name: "blank choice fails invalid after retry", body: `{"text":"лук"}`, answer: choices(`["Овощ"," "]`), wantCalls: 2, wantStatus: 422, wantBody: invalidBody},
		{name: "equal choices fail invalid after retry", body: `{"text":"лук"}`, answer: choices(`["Овощ"," Овощ "]`), wantCalls: 2, wantStatus: 422, wantBody: invalidBody},
		{name: "201-char choice fails invalid after retry", body: `{"text":"лук"}`, answer: choices(`["Овощ","` + strings.Repeat("я", 201) + `"]`), wantCalls: 2, wantStatus: 422, wantBody: invalidBody},
		{name: "non-string choice fails invalid after retry", body: `{"text":"лук"}`, answer: choices(`["Овощ",1]`), wantCalls: 2, wantStatus: 422, wantBody: invalidBody},
		{name: "choices when meaningRu given fail invalid after retry", body: `{"text":"лук","meaningRu":"Овощ"}`, answer: choices(`["Овощ","Оружие"]`), wantCalls: 2, wantStatus: 422, wantBody: invalidBody},
		{name: "non-JSON text fails invalid after retry", answer: AIResponse{FinishReason: "STOP", Text: "Słowo"}, wantCalls: 2, wantStatus: 422, wantBody: invalidBody},
		{name: "MAX_TOKENS fails invalid after retry", answer: AIResponse{FinishReason: "MAX_TOKENS", Text: draft(draftCard).Text}, wantCalls: 2, wantStatus: 422, wantBody: invalidBody},
		{name: "CONTINUATION fails invalid after retry", answer: AIResponse{FinishReason: "CONTINUATION", Text: draft(draftCard).Text}, wantCalls: 2, wantStatus: 422, wantBody: invalidBody},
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
			ctx := context.Background()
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
			if resp.Body != tt.wantBody {
				t.Errorf("body = %s, want %s", resp.Body, tt.wantBody)
			}
			if resp.StatusCode == http.StatusOK {
				var members map[string]any
				if err := json.Unmarshal([]byte(resp.Body), &members); err != nil {
					t.Fatal(err)
				}
				keys := slices.Sorted(maps.Keys(members))
				if len(keys) != 1 || (keys[0] != "card" && keys[0] != "choices") {
					t.Errorf("unexpected top-level keys %v in %s", keys, resp.Body)
				}
			}
		})
	}
}

// TestDraftOutcomeCause checks the failure, availability, and cause values produced by draftOutcome.
func TestDraftOutcomeCause(t *testing.T) {
	answer := func(result string) AIResponse {
		return AIResponse{FinishReason: "STOP", Text: `{"result":` + result + `}`}
	}
	draft := func(oldNew ...string) AIResponse {
		return answer(`{"kind":"draft","card":` + strings.NewReplacer(oldNew...).Replace(draftCard) + `}`)
	}
	choices := func(list string) AIResponse { return answer(`{"kind":"choices","choices":` + list + `}`) }
	tests := []struct {
		name            string
		input           DraftCreate
		answer          AIResponse
		callErr         error
		wantFail        AIFailureError
		wantUnavailable bool
		wantCause       string
	}{
		{name: "card has no cause", answer: draft(), wantFail: "", wantCause: ""},
		{name: "call error is unavailable with no cause", callErr: errors.New("down"), wantUnavailable: true, wantCause: ""},
		{name: "safety refusal has no cause", answer: AIResponse{FinishReason: "SAFETY"}, wantFail: Refused, wantCause: ""},
		{name: "blocked prompt has no cause", answer: AIResponse{BlockedReason: "SAFETY"}, wantFail: Refused, wantCause: ""},
		{name: "output limit", answer: AIResponse{FinishReason: "MAX_TOKENS", Text: draft().Text}, wantFail: Invalid, wantCause: "finish reason"},
		{name: "non-JSON text", answer: AIResponse{FinishReason: "STOP", Text: "Słowo"}, wantFail: Invalid, wantCause: "not the JSON of the schema"},
		{name: "missing card field", answer: draft(`,"alternativesRu":[]`, ""), wantFail: Invalid, wantCause: "a card field is missing"},
		{name: "201-char meaning", answer: draft(`"meaningRu":"Единица речи"`, `"meaningRu":"`+strings.Repeat("я", 201)+`"`), wantFail: Invalid,
			wantCause: "meaningRu must have 1 to 200 characters"},
		{name: "three-word pl", answer: draft(`"pl":"Słowo"`, `"pl":"Nie podejmuję się"`), wantFail: Invalid,
			wantCause: "pl must have at most 2 words"},
		{name: "9 alternatives", answer: draft(`["Wyraz"]`, `["w1","w2","w3","w4","w5","w6","w7","w8","w9"]`), wantFail: Invalid,
			wantCause: "alternativesPl must have at most 8 terms of 1 to 200 characters"},
		{name: "9 choices", answer: choices(`["м1","м2","м3","м4","м5","м6","м7","м8","м9"]`), wantFail: Invalid,
			wantCause: "9 choices, 9 distinct, 0 invalid, card false, meaning false"},
		{name: "201-char choice", answer: choices(`["Овощ","` + strings.Repeat("я", 201) + `"]`), wantFail: Invalid,
			wantCause: "2 choices, 2 distinct, 1 invalid, card false, meaning false"},
		{name: "empty choice", answer: choices(`["Овощ",""]`), wantFail: Invalid,
			wantCause: "2 choices, 2 distinct, 1 invalid, card false, meaning false"},
		{name: "choice with line break", answer: choices(`["Овощ","Ору\nжие"]`), wantFail: Invalid,
			wantCause: "2 choices, 2 distinct, 1 invalid, card false, meaning false"},
		{name: "equal choices", answer: choices(`["Овощ"," Овощ "]`), wantFail: Invalid,
			wantCause: "2 choices, 1 distinct, 0 invalid, card false, meaning false"},
		{name: "choices when meaning given", input: DraftCreate{Text: "лук", MeaningRu: new("Овощ")}, answer: choices(`["Овощ","Оружие"]`), wantFail: Invalid,
			wantCause: "2 choices, 2 distinct, 0 invalid, card false, meaning true"},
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
	answerSchema := func(result string) string {
		return `{"additionalProperties":false,"properties":{"result":` + result + `},"propertyOrdering":["result"],"required":["result"],"type":"object"}`
	}
	tests := []struct {
		name       string
		body       string
		wantSystem string
		wantInput  string
		wantSchema string
	}{
		{name: "translation text", body: `{"text":"słowo"}`, wantSystem: draftPrompt, wantInput: `{"text":"słowo"}`,
			wantSchema: answerSchema(`{"anyOf":[` + choicesForm + `,` + draftForm + `]}`)},
		{name: "translation text with meaning", body: `{"text":"лук","meaningRu":"овощ"}`, wantSystem: draftPrompt, wantInput: `{"meaningRu":"овощ","text":"лук"}`,
			wantSchema: answerSchema(draftForm)},
		{name: "idiom text", body: `{"text":"prosto z mostu","kind":"idiom"}`, wantSystem: idiomDraftPrompt, wantInput: `{"text":"prosto z mostu"}`,
			wantSchema: answerSchema(`{"anyOf":[` + choicesForm + `,` + draftForm + `]}`)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.Background()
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
				return AIResponse{FinishReason: "STOP", Text: `{"result":{"kind":"draft","card":` + draftCard + `}}`}, nil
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
			if string(gotSchema) != tt.wantSchema {
				t.Errorf("schema = %s, want %s", gotSchema, tt.wantSchema)
			}
			got.Schema = nil
			if want := (AIRequest{Model: "gemini-4-neon", Effort: "MEDIUM", MaxTokens: 64000, System: tt.wantSystem, Input: tt.wantInput}); !reflect.DeepEqual(got, want) {
				t.Errorf("request = %+v, want %+v", got, want)
			}
			if earliest, latest := before.Add(80*time.Second), after.Add(80*time.Second); !hasDeadline || deadline.Before(earliest) || deadline.After(latest) {
				t.Errorf("deadline = %v (set: %t), want from %v to %v", deadline, hasDeadline, earliest, latest)
			}
		})
	}
}
