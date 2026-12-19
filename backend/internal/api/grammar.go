package api

import (
	_ "embed"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"net/http"
	"time"
)

// createGrammarCheck synchronously checks the grammar of a Polish text via Vertex AI and returns grammar cards.
func (s *Server) createGrammarCheck(w http.ResponseWriter, r *http.Request) {
	me, ok := s.member(w, r)
	if !ok {
		return
	}
	if me.AiConsentAt == nil {
		writeJSON(w, http.StatusForbidden, Error{Message: "AI consent is required"})
		return
	}
	var body GrammarCheckCreate
	if !decodeJSON(w, r, &body) {
		return
	}
	if !checkText(&body.Text, 500) {
		writeJSON(w, http.StatusBadRequest, Error{Message: "text must have 1 to 500 characters"})
		return
	}

	// Validated strings always marshal.
	text, _ := json.Marshal(body)
	req := AIRequest{
		Model:     s.aiModel(),
		Effort:    "HIGH",
		MaxTokens: 64000,
		System:    grammarPrompt,
		Schema:    grammarSchema,
		Input:     string(text),
	}

	var cards []CardCreate
	ok = s.callSyncAI(w, r, "grammar check", me.Id, 120*time.Second, req, func(resp AIResponse, callErr error) (AIFailureError, bool, string) {
		var fail AIFailureError
		var unavail bool
		var cause string
		cards, fail, unavail, cause = grammarOutcome(resp, callErr)
		return fail, unavail, cause
	})
	if ok {
		writeJSON(w, http.StatusOK, GrammarCheck{Cards: cards})
	}
}

// grammarCards is the JSON schema of the cards in the answer of a grammar check. propertyOrdering keeps each object's
// properties in the order of the prompt.
const grammarCards = `{"type":"array","items":{"type":"object","properties":{"topic":{"type":"string"},"used":{"type":"string"},"right":{"type":"string"},"sentence":{"type":"string"},"answer":{"type":"string"},"alternatives":{"type":"array","items":{"type":"string"},"maxItems":8},"hint":{"type":"string"},"facts":{"type":"array","items":{"type":"string"},"maxItems":4},"slots":{"type":"array","items":{"type":"string"},"maxItems":5},"rule":{"type":"string"},"examples":{"type":"array","items":{"type":"string"},"minItems":2,"maxItems":3},"table":{"anyOf":[{"type":"object","properties":{"title":{"type":"string"},"columns":{"type":"array","items":{"type":"string"},"minItems":3,"maxItems":3},"groups":{"type":"array","items":{"type":"object","properties":{"title":{"anyOf":[{"type":"string"},{"type":"null"}]},"rows":{"type":"array","items":{"type":"object","properties":{"names":{"type":"array","items":{"type":"string"},"minItems":1,"maxItems":3},"endings":{"type":"string"},"examples":{"type":"array","items":{"type":"string"},"minItems":1,"maxItems":3},"hit":{"type":"boolean"}},"propertyOrdering":["names","endings","examples","hit"],"required":["names","endings","examples","hit"],"additionalProperties":false},"minItems":1,"maxItems":8}},"propertyOrdering":["title","rows"],"required":["title","rows"],"additionalProperties":false},"minItems":1,"maxItems":4}},"propertyOrdering":["title","columns","groups"],"required":["title","columns","groups"],"additionalProperties":false},{"type":"null"}]}},"propertyOrdering":["topic","used","right","sentence","answer","alternatives","hint","facts","slots","rule","examples","table"],"required":["topic","used","right","sentence","answer","alternatives","hint","facts","slots","rule","examples","table"],"additionalProperties":false},"maxItems":10}`

// grammarSchema is the JSON schema of the answer of a grammar check.
var grammarSchema = map[string]any{
	"type":                 "object",
	"properties":           map[string]any{"cards": jsontext.Value(grammarCards)},
	"propertyOrdering":     []any{"cards"},
	"required":             []any{"cards"},
	"additionalProperties": false,
}

// grammarPrompt is the system prompt of a grammar check.
//
//go:embed grammar_prompt.txt
var grammarPrompt string

// grammarOutcome validates the AI response for a grammar check request.
func grammarOutcome(resp AIResponse, callErr error) (cards []CardCreate, fail AIFailureError, unavailable bool, cause string) {
	switch {
	case callErr != nil:
		return nil, "", true, ""
	// A blocked prompt or safety stop can still carry text, so refusal is checked first.
	case isRefusal(resp):
		return nil, Refused, false, ""
	case resp.FinishReason != "STOP":
		return nil, Invalid, false, "finish reason"
	}
	var answer struct {
		Cards []struct {
			Topic        string        `json:"topic"`
			Used         string        `json:"used"`
			Right        string        `json:"right"`
			Sentence     string        `json:"sentence"`
			Answer       string        `json:"answer"`
			Alternatives *[]string     `json:"alternatives"`
			Hint         string        `json:"hint"`
			Facts        []string      `json:"facts"`
			Slots        []string      `json:"slots"`
			Rule         string        `json:"rule"`
			Examples     []string      `json:"examples"`
			Table        *GrammarTable `json:"table"`
		} `json:"cards"`
	}
	if err := json.Unmarshal([]byte(resp.Text), &answer, json.RejectUnknownMembers(true)); err != nil {
		return nil, Invalid, false, "not the JSON of the schema"
	}
	if len(answer.Cards) > 10 {
		return nil, Invalid, false, fmt.Sprintf("%d cards", len(answer.Cards))
	}
	cards = make([]CardCreate, len(answer.Cards))
	for i, a := range answer.Cards {
		cards[i] = CardCreate{Kind: new(CardKindGrammar), Pl: a.Answer, ExamplePl: a.Sentence, AlternativesPl: a.Alternatives, Grammar: &Grammar{
			Topic: a.Topic, Used: a.Used, Right: a.Right, Hint: a.Hint, Facts: a.Facts, Slots: a.Slots, Rule: a.Rule, Examples: a.Examples, Table: a.Table}}
		if msg := checkGrammarCard(&cards[i]); msg != "" {
			return nil, Invalid, false, fmt.Sprintf("card %d: %s", i+1, msg)
		}
	}
	return cards, "", false, ""
}
