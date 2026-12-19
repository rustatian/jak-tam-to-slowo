package api

import (
	_ "embed"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"net/http"
	"strings"
	"time"
)

const (
	minDraftCards = 1
	maxDraftCards = 6
)

// createDraft synchronously generates one draft card per common meaning of a word or idiom via Vertex AI.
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

	prompt := draftPrompt
	if draftKind(body) == DraftKindIdiom {
		prompt = idiomDraftPrompt
	}
	// Validated strings always marshal.
	text, _ := json.Marshal(struct {
		Text string `json:"text"`
	}{Text: body.Text})
	req := AIRequest{
		Model:     s.aiModel(),
		Effort:    "HIGH",
		MaxTokens: 64000,
		System:    prompt,
		Schema:    draftSchema,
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

// draftCardsSchema keeps each card's properties in prompt order and bounds array sizes to the API contract.
const draftCardsSchema = `{"type":"array","items":{"type":"object","properties":{"pl":{"type":"string"},"ru":{"type":"string"},"examplePl":{"type":"string"},"exampleRu":{"type":"string"},"meaningRu":{"type":"string"},"alternativesPl":{"type":"array","items":{"type":"string"},"maxItems":8},"alternativesRu":{"type":"array","items":{"type":"string"},"maxItems":8}},"propertyOrdering":["pl","ru","examplePl","exampleRu","meaningRu","alternativesPl","alternativesRu"],"required":["pl","ru","examplePl","exampleRu","meaningRu","alternativesPl","alternativesRu"],"additionalProperties":false},"minItems":1,"maxItems":6}`

// draftSchema is the JSON schema of a multi-meaning draft response.
var draftSchema = map[string]any{
	"type":                 "object",
	"properties":           map[string]any{"cards": jsontext.Value(draftCardsSchema)},
	"propertyOrdering":     []any{"cards"},
	"required":             []any{"cards"},
	"additionalProperties": false,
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

// draftOutcome validates the AI response for a multi-meaning draft request.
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
		Cards []CardUpdate `json:"cards"`
	}
	if err := json.Unmarshal([]byte(resp.Text), &answer, json.RejectUnknownMembers(true)); err != nil {
		return Draft{}, Invalid, false, "not the JSON of the schema"
	}
	if len(answer.Cards) < minDraftCards || len(answer.Cards) > maxDraftCards {
		return Draft{}, Invalid, false, fmt.Sprintf("%d cards", len(answer.Cards))
	}
	isIdiom := draftKind(input) == DraftKindIdiom
	cards := make([]CardCreate, len(answer.Cards))
	seen := make(map[string]struct{}, len(answer.Cards))
	for i := range answer.Cards {
		c := &answer.Cards[i]
		// checkCard lets a nil field pass, and a card needs each of the seven fields.
		if c.Pl == nil || c.Ru == nil || c.ExamplePl == nil || c.ExampleRu == nil || c.MeaningRu == nil || c.AlternativesPl == nil || c.AlternativesRu == nil {
			return Draft{}, Invalid, false, fmt.Sprintf("card %d: a card field is missing", i+1)
		}
		if msg := checkCard(c, !isIdiom); msg != "" {
			return Draft{}, Invalid, false, fmt.Sprintf("card %d: %s", i+1, msg)
		}
		dupKey := searchKey(*c.Pl) + "\x00" + searchKey(*c.Ru) + "\x00" + searchKey(*c.MeaningRu)
		if _, dup := seen[dupKey]; dup {
			return Draft{}, Invalid, false, fmt.Sprintf("card %d: duplicate meaning", i+1)
		}
		seen[dupKey] = struct{}{}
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
		cards[i] = card
	}
	return Draft{Cards: cards}, "", false, ""
}
