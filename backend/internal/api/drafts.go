package api

import (
	_ "embed"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"
)

// createDraft synchronously generates a card draft or disambiguating Russian meanings via Vertex AI.
func (s *Server) createDraft(w http.ResponseWriter, r *http.Request) {
	me, ok := s.member(w, r)
	if !ok {
		return
	}
	if me.AiConsentAt == nil {
		writeJSON(w, http.StatusForbidden, Error{Message: "AI consent is required"})
		return
	}
	var body DraftCreate
	if !decodeJSON(w, r, &body) {
		return
	}
	if body.Kind != nil && !body.Kind.Valid() {
		writeJSON(w, http.StatusBadRequest, Error{Message: "kind must be translation or idiom"})
		return
	}
	if !checkText(&body.Text, 200) {
		writeJSON(w, http.StatusBadRequest, Error{Message: "text must have 1 to 200 characters"})
		return
	}
	if draftKind(body) == DraftKindTranslation && len(strings.Fields(body.Text)) > 2 {
		writeJSON(w, http.StatusBadRequest, Error{Message: "text must have at most 2 words"})
		return
	}
	if !checkText(body.MeaningRu, 200) {
		writeJSON(w, http.StatusBadRequest, Error{Message: "meaningRu must have 1 to 200 characters"})
		return
	}

	prompt := draftPrompt
	if draftKind(body) == DraftKindIdiom {
		prompt = idiomDraftPrompt
	}
	// Validated strings always marshal.
	text, _ := json.Marshal(struct {
		MeaningRu *string `json:"meaningRu,omitempty"`
		Text      string  `json:"text"`
	}{MeaningRu: body.MeaningRu, Text: body.Text})
	req := AIRequest{
		Model:     "gemini-4-hydrogen",
		Effort:    "HIGH",
		MaxTokens: 64000,
		System:    prompt,
		Schema:    draftSchema(body),
		Input:     string(text),
	}

	var draft Draft
	ok = s.callSyncAI(w, r, "draft", me.Id, 80*time.Second, req, func(resp AIResponse, callErr error) (AIFailureError, bool, string) {
		var fail AIFailureError
		var unavail bool
		var cause string
		draft, fail, unavail, cause = draftOutcome(body, resp, callErr)
		return fail, unavail, cause
	})
	if ok {
		writeJSON(w, http.StatusOK, draft)
	}
}

// choicesForm and draftForm are the two forms of a draft result: the meanings of the text, or a draft of a card.
// propertyOrdering puts kind before the payload and keeps card fields in prompt order.
const (
	choicesForm = `{"type":"object","properties":{"kind":{"type":"string","enum":["choices"]},"choices":{"type":"array","items":{"type":"string"}}},"propertyOrdering":["kind","choices"],"required":["kind","choices"],"additionalProperties":false}`
	draftForm   = `{"type":"object","properties":{"kind":{"type":"string","enum":["draft"]},"card":{"type":"object","properties":{"pl":{"type":"string"},"ru":{"type":"string"},"examplePl":{"type":"string"},"exampleRu":{"type":"string"},"meaningRu":{"type":"string"},"alternativesPl":{"type":"array","items":{"type":"string"}},"alternativesRu":{"type":"array","items":{"type":"string"}}},"propertyOrdering":["pl","ru","examplePl","exampleRu","meaningRu","alternativesPl","alternativesRu"],"required":["pl","ru","examplePl","exampleRu","meaningRu","alternativesPl","alternativesRu"],"additionalProperties":false}},"propertyOrdering":["kind","card"],"required":["kind","card"],"additionalProperties":false}`
)

// draftSchema is the JSON schema of the answer for the input. An input with a picked meaning allows only a card draft.
func draftSchema(input DraftCreate) map[string]any {
	result := `{"anyOf":[` + choicesForm + `,` + draftForm + `]}`
	if input.MeaningRu != nil {
		result = draftForm
	}
	return map[string]any{
		"type":                 "object",
		"properties":           map[string]any{"result": jsontext.Value(result)},
		"propertyOrdering":     []any{"result"},
		"required":             []any{"result"},
		"additionalProperties": false,
	}
}

// draftPrompt is the system prompt of a translation draft.
//
//go:embed draft_prompt.txt
var draftPrompt string

// idiomDraftPrompt is the system prompt of an idiom draft.
//
//go:embed idiom_draft_prompt.txt
var idiomDraftPrompt string

func draftKind(input DraftCreate) DraftKind {
	if input.Kind != nil {
		return *input.Kind
	}
	return DraftKindTranslation
}

// draftOutcome validates the AI response for a draft request.
func draftOutcome(input DraftCreate, resp AIResponse, callErr error) (draft Draft, fail AIFailureError, unavailable bool, cause string) {
	switch {
	case callErr != nil:
		return Draft{}, "", true, ""
	// A blocked prompt or safety stop can still carry text, so refusal is checked first.
	case isRefusal(resp):
		return Draft{}, Refused, false, ""
	case resp.FinishReason != "STOP":
		return Draft{}, Invalid, false, "finish reason"
	}
	var answer struct {
		Result struct {
			Kind    string      `json:"kind"`
			Card    *CardUpdate `json:"card"`
			Choices []string    `json:"choices"`
		} `json:"result"`
	}
	if err := json.Unmarshal([]byte(resp.Text), &answer, json.RejectUnknownMembers(true)); err != nil {
		return Draft{}, Invalid, false, "not the JSON of the schema"
	}
	r := answer.Result
	switch {
	case strings.EqualFold(r.Kind, "draft") && r.Card != nil && r.Choices == nil:
		c := r.Card
		// checkCard lets a nil field pass, and a card needs each of the seven fields.
		if c.Pl == nil || c.Ru == nil || c.ExamplePl == nil || c.ExampleRu == nil || c.MeaningRu == nil || c.AlternativesPl == nil || c.AlternativesRu == nil {
			return Draft{}, Invalid, false, "a card field is missing"
		}
		isIdiom := draftKind(input) == DraftKindIdiom
		if msg := checkCard(c, !isIdiom); msg != "" {
			return Draft{}, Invalid, false, msg
		}
		card := CardCreate{
			Pl:             *c.Pl,
			Ru:             *c.Ru,
			ExamplePl:      *c.ExamplePl,
			ExampleRu:      *c.ExampleRu,
			MeaningRu:      *c.MeaningRu,
			AlternativesPl: c.AlternativesPl,
			AlternativesRu: c.AlternativesRu,
		}
		if isIdiom {
			card.Kind = new(CardKindIdiom)
		}
		return Draft{Card: &card}, "", false, ""
	case strings.EqualFold(r.Kind, "choices") && r.Card == nil && input.MeaningRu == nil && len(r.Choices) >= 2 && checkTerms(&r.Choices) &&
		len(slices.Compact(slices.Sorted(slices.Values(r.Choices)))) == len(r.Choices):
		choices := r.Choices
		return Draft{Choices: &choices}, "", false, ""
	}
	invalid := 0
	terms := make([]string, len(r.Choices))
	for i, choice := range r.Choices {
		var ok bool
		if terms[i], ok = trimmedText(choice, 200); !ok {
			invalid++
		}
	}
	slices.Sort(terms)
	return Draft{}, Invalid, false, fmt.Sprintf("%d choices, %d distinct, %d invalid, card %t, meaning %t",
		len(terms), len(slices.Compact(terms)), invalid, r.Card != nil, input.MeaningRu != nil)
}
