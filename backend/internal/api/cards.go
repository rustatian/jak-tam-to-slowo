package api

import (
	"cmp"
	"context"
	"encoding/base64"
	"encoding/json/v2"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/aws/aws-lambda-go/events"
	"github.com/jackc/pgx/v5"
	"golang.org/x/text/collate"
	"golang.org/x/text/language"
	"golang.org/x/text/unicode/norm"

	"github.com/rustatian/jak-tam-to-slowo/backend/internal/db"
)

var (
	errGrammarCard  = errors.New("the card is a grammar card")
	errTooManyWords = errors.New("pl must have at most 2 words")
)

// cardColumns are the columns of a card in the order of scanCard.
const cardColumns = "id, kind, pl, ru, example_pl, example_ru, meaning_ru, alternatives_pl, alternatives_ru, grammar"

// scanCard scans the columns of cardColumns, then the next columns of the row into more.
func scanCard(row pgx.Row, more ...any) (Card, error) {
	var c Card
	err := row.Scan(append([]any{&c.Id, &c.Kind, &c.Pl, &c.Ru, &c.ExamplePl, &c.ExampleRu, &c.MeaningRu, &c.AlternativesPl, &c.AlternativesRu, &c.Grammar}, more...)...)
	return c, err
}

// createCard adds a translation card or a grammar card to the group in the path. A body without kind is a translation
// card.
func (s *Server) createCard(ctx context.Context, req events.APIGatewayV2HTTPRequest) events.APIGatewayV2HTTPResponse {
	me, fail := s.member(ctx, req)
	if fail != nil {
		return *fail
	}
	var body CardCreate
	if err := json.Unmarshal([]byte(req.Body), &body); err != nil {
		return jsonResponse(http.StatusBadRequest, Error{Message: "invalid JSON body"})
	}
	// A list that the body does not have is stored as [].
	body.AlternativesPl, body.AlternativesRu = cmp.Or(body.AlternativesPl, &[]string{}), cmp.Or(body.AlternativesRu, &[]string{})
	kind := *cmp.Or(body.Kind, new(CardKindTranslation))
	var msg string
	switch {
	case !kind.Valid():
		msg = "kind must be translation, grammar, or idiom"
	case kind == CardKindGrammar:
		msg = checkGrammarCard(&body)
	case body.Grammar != nil:
		msg = "only a grammar card can have grammar"
	default:
		msg = checkCard(&CardUpdate{Pl: &body.Pl, Ru: &body.Ru, ExamplePl: &body.ExamplePl, ExampleRu: &body.ExampleRu, MeaningRu: &body.MeaningRu,
			AlternativesPl: body.AlternativesPl, AlternativesRu: body.AlternativesRu}, kind == CardKindTranslation)
	}
	if msg != "" {
		return jsonResponse(http.StatusBadRequest, Error{Message: msg})
	}
	var card Card
	err := db.Tx(ctx, s.DB, func(tx pgx.Tx) error {
		var err error
		card, err = scanCard(tx.QueryRow(ctx,
			"INSERT INTO cards (group_id, kind, pl, ru, example_pl, example_ru, meaning_ru, alternatives_pl, alternatives_ru, grammar) "+
				"VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10) RETURNING "+cardColumns,
			req.PathParameters["groupId"], kind, body.Pl, body.Ru, body.ExamplePl, body.ExampleRu, body.MeaningRu, body.AlternativesPl, body.AlternativesRu, body.Grammar))
		return err
	})
	if err != nil {
		return serverError(ctx, req, me.Id, err)
	}
	return jsonResponse(http.StatusCreated, card)
}

// cardKey is the sort key of a card in listCards. The next value of a page is the cardKey of its last card.
type cardKey struct {
	Rank int    `json:"rank"`
	Pl   string `json:"pl"`
	ID   string `json:"id"`
}

// listCards answers the cards of the group in the path that are not archived and whose pl, ru, alternativesPl, or
// alternativesRu key contains the key of q. The order is the rank of the match (pl/ru matches before alternative
// matches), then the Polish order of pl, then the ID. When the key of q is empty, each card has the rank 1. With after,
// the page starts at the first card whose cardKey comes after the cardKey in after. With limit, the page has at most
// limit cards. When more cards follow, next is the cardKey of the last card of the page, as JSON in base64url.
func (s *Server) listCards(ctx context.Context, req events.APIGatewayV2HTTPRequest) events.APIGatewayV2HTTPResponse {
	me, fail := s.member(ctx, req)
	if fail != nil {
		return *fail
	}
	query, err := url.ParseQuery(req.RawQueryString)
	if err != nil {
		return jsonResponse(http.StatusBadRequest, Error{Message: "invalid query string"})
	}
	q := query.Get("q")
	if utf8.RuneCountInString(q) > 200 {
		return jsonResponse(http.StatusBadRequest, Error{Message: "q must have at most 200 characters"})
	}
	var limit int
	if query.Has("limit") {
		limit, err = strconv.Atoi(query.Get("limit"))
		if err != nil || limit < 1 {
			return jsonResponse(http.StatusBadRequest, Error{Message: "limit must be a whole number of 1 or more"})
		}
	}
	var kinds []string
	for _, raw := range query["kind"] {
		if !CardKind(raw).Valid() {
			return jsonResponse(http.StatusBadRequest, Error{Message: "kind must be translation, grammar, or idiom"})
		}
		kinds = append(kinds, raw)
	}
	var after *cardKey
	if query.Has("after") {
		b, err := base64.RawURLEncoding.DecodeString(query.Get("after"))
		if err != nil || json.Unmarshal(b, &after) != nil || after == nil {
			return jsonResponse(http.StatusBadRequest, Error{Message: "invalid after"})
		}
	}
	var rows pgx.Rows
	if len(kinds) == 0 {
		rows, err = s.DB.Query(ctx, "SELECT "+cardColumns+" FROM cards WHERE group_id = $1 AND NOT archived", req.PathParameters["groupId"])
	} else {
		rows, err = s.DB.Query(ctx, "SELECT "+cardColumns+" FROM cards WHERE group_id = $1 AND NOT archived AND kind = ANY($2::text[])", req.PathParameters["groupId"], kinds)
	}
	if err != nil {
		return serverError(ctx, req, me.Id, err)
	}
	cards, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Card, error) { return scanCard(row) })
	if err != nil {
		return serverError(ctx, req, me.Id, err)
	}
	k := searchKey(q)
	// termRank is the rank of one term for k. An empty term has the same key as an empty query, so the rank 0 needs
	// a k that is not empty. Primary matches get 0..2, alternative matches get 3..5, and 6 is no match.
	const noMatch = 6
	termRank := func(term string) int {
		key := searchKey(term)
		switch {
		case k != "" && key == k:
			return 0
		case strings.HasPrefix(key, k):
			return 1
		case strings.Contains(key, k):
			return 2
		}
		return noMatch
	}
	rank := make(map[string]int, len(cards))
	cards = slices.DeleteFunc(cards, func(c Card) bool {
		r := min(termRank(c.Pl), termRank(c.Ru))
		if k != "" && r == noMatch {
			for _, alt := range c.AlternativesPl {
				if ar := termRank(alt); ar < noMatch {
					r = min(r, ar+3)
				}
			}
			for _, alt := range c.AlternativesRu {
				if ar := termRank(alt); ar < noMatch {
					r = min(r, ar+3)
				}
			}
		}
		rank[c.Id] = r
		return r == noMatch
	})
	// Aurora DSQL sorts text only by bytes, so the order is made here with a new Collator, as in listMembers.
	// https://docs.aws.amazon.com/aurora-dsql/latest/userguide/working-with-postgresql-compatibility-migration-guide.html#working-with-postgresql-compatibility-unsupported-limitations
	polish := collate.New(language.Polish)
	compare := func(a, b cardKey) int {
		return cmp.Or(cmp.Compare(a.Rank, b.Rank), polish.CompareString(a.Pl, b.Pl), cmp.Compare(a.ID, b.ID))
	}
	key := func(c Card) cardKey { return cardKey{Rank: rank[c.Id], Pl: c.Pl, ID: c.Id} }
	slices.SortFunc(cards, func(a, b Card) int { return compare(key(a), key(b)) })
	if after != nil {
		cards = slices.DeleteFunc(cards, func(c Card) bool { return compare(key(c), *after) <= 0 })
	}
	list := Cards{Cards: cards}
	if limit > 0 && len(cards) > limit {
		list.Cards = cards[:limit]
		// The texts of a stored card are valid UTF-8, so its cardKey always marshals.
		b, _ := json.Marshal(key(cards[limit-1]))
		list.Next = new(base64.RawURLEncoding.EncodeToString(b))
	}
	return jsonResponse(http.StatusOK, list)
}

// polishBase maps the nine Polish letters with a mark to their base letters.
var polishBase = strings.NewReplacer("ą", "a", "ć", "c", "ę", "e", "ł", "l", "ń", "n", "ó", "o", "ś", "s", "ź", "z", "ż", "z")

// answerKey is the form of an answer or a term that the grade compares. NFC makes a letter and its combining mark one
// code point, so the replacements find a decomposed letter. й stays й.
// https://www.unicode.org/reports/tr15/#Norm_Forms
func answerKey(s string) string {
	s = strings.ToLower(norm.NFC.String(s))
	s = strings.ReplaceAll(s, "ё", "е")
	return strings.Join(strings.Fields(s), " ")
}

// searchKey is the form of a term or a query that the search compares: the answer key without the marks of the Polish
// letters.
func searchKey(s string) string {
	return polishBase.Replace(answerKey(s))
}

// patchCard changes the card fields that the body names. A field that the body leaves out keeps its value. A grammar
// card cannot be changed, so its answer is 409.
func (s *Server) patchCard(ctx context.Context, req events.APIGatewayV2HTTPRequest) events.APIGatewayV2HTTPResponse {
	me, fail := s.member(ctx, req)
	if fail != nil {
		return *fail
	}
	var update CardUpdate
	if err := json.Unmarshal([]byte(req.Body), &update); err != nil {
		return jsonResponse(http.StatusBadRequest, Error{Message: "invalid JSON body"})
	}
	if msg := checkCard(&update, false); msg != "" {
		return jsonResponse(http.StatusBadRequest, Error{Message: msg})
	}
	cardID, ok := parseUUID(req.PathParameters["cardId"])
	if !ok {
		return jsonResponse(http.StatusNotFound, Error{Message: "card not found"})
	}
	var card Card
	err := db.Tx(ctx, s.DB, func(tx pgx.Tx) error {
		var kind CardKind
		if err := tx.QueryRow(ctx, "SELECT kind FROM cards WHERE group_id = $1 AND id = $2 AND NOT archived",
			req.PathParameters["groupId"], cardID).Scan(&kind); err != nil {
			return err
		}
		switch kind {
		case CardKindGrammar:
			return errGrammarCard
		case CardKindTranslation:
			if update.Pl != nil && len(strings.Fields(*update.Pl)) > 2 {
				return errTooManyWords
			}
		}
		var err error
		card, err = scanCard(tx.QueryRow(ctx,
			"UPDATE cards SET pl = COALESCE($3, pl), ru = COALESCE($4, ru), example_pl = COALESCE($5, example_pl), example_ru = COALESCE($6, example_ru), "+
				"meaning_ru = COALESCE($7, meaning_ru), alternatives_pl = COALESCE($8, alternatives_pl), alternatives_ru = COALESCE($9, alternatives_ru) "+
				"WHERE group_id = $1 AND id = $2 AND NOT archived AND kind IN ('translation', 'idiom') RETURNING "+cardColumns,
			req.PathParameters["groupId"], cardID,
			update.Pl, update.Ru, update.ExamplePl, update.ExampleRu, update.MeaningRu, update.AlternativesPl, update.AlternativesRu))
		return err
	})
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return jsonResponse(http.StatusNotFound, Error{Message: "card not found"})
	case errors.Is(err, errGrammarCard):
		return jsonResponse(http.StatusConflict, Error{Message: "a grammar card cannot be changed"})
	case errors.Is(err, errTooManyWords):
		return jsonResponse(http.StatusBadRequest, Error{Message: "pl must have at most 2 words"})
	case err != nil:
		return serverError(ctx, req, me.Id, err)
	}
	return jsonResponse(http.StatusOK, card)
}

// archiveCard archives the card in the path. The row stays, and no route returns it.
func (s *Server) archiveCard(ctx context.Context, req events.APIGatewayV2HTTPRequest) events.APIGatewayV2HTTPResponse {
	me, fail := s.member(ctx, req)
	if fail != nil {
		return *fail
	}
	cardID, ok := parseUUID(req.PathParameters["cardId"])
	if !ok {
		return jsonResponse(http.StatusNotFound, Error{Message: "card not found"})
	}
	var archived bool
	err := db.Tx(ctx, s.DB, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, "UPDATE cards SET archived = true WHERE group_id = $1 AND id = $2 AND NOT archived",
			req.PathParameters["groupId"], cardID)
		archived = tag.RowsAffected() == 1
		return err
	})
	if err != nil {
		return serverError(ctx, req, me.Id, err)
	}
	if !archived {
		return jsonResponse(http.StatusNotFound, Error{Message: "card not found"})
	}
	return noContent()
}

// checkCard trims each text and each term that u has, in place. msg is the 400 text of the first broken rule, in
// the order of the fields. It is empty when u passes. A field that u does not have stays nil.
func checkCard(u *CardUpdate, maxTwoWords bool) (msg string) {
	switch {
	case !checkText(u.Pl, 200):
		return "pl must have 1 to 200 characters"
	case maxTwoWords && u.Pl != nil && len(strings.Fields(*u.Pl)) > 2:
		return "pl must have at most 2 words"
	case !checkText(u.Ru, 200):
		return "ru must have 1 to 200 characters"
	case !checkText(u.ExamplePl, 500):
		return "examplePl must have 1 to 500 characters"
	case !checkText(u.ExampleRu, 500):
		return "exampleRu must have 1 to 500 characters"
	case !checkText(u.MeaningRu, 200):
		return "meaningRu must have 1 to 200 characters"
	case !checkTerms(u.AlternativesPl):
		return "alternativesPl must have at most 8 terms of 1 to 200 characters"
	case !checkTerms(u.AlternativesRu):
		return "alternativesRu must have at most 8 terms of 1 to 200 characters"
	}
	return ""
}

// checkGrammarCard checks the create body of a grammar card. It trims each text of c in place. It sets each list that
// can be empty and that c does not have to an empty list, so the stored card has [] and not null. msg is the 400 text
// of the first broken rule. It is empty when c passes.
func checkGrammarCard(c *CardCreate) (msg string) {
	c.AlternativesPl, c.AlternativesRu = cmp.Or(c.AlternativesPl, &[]string{}), cmp.Or(c.AlternativesRu, &[]string{})
	c.Ru, c.ExampleRu, c.MeaningRu = strings.TrimSpace(c.Ru), strings.TrimSpace(c.ExampleRu), strings.TrimSpace(c.MeaningRu)
	g := c.Grammar
	switch {
	case !checkText(&c.Pl, 200):
		return "pl must have 1 to 200 characters"
	case !checkText(&c.ExamplePl, 500):
		return "examplePl must have 1 to 500 characters"
	case strings.Count(c.ExamplePl, "___") != 1:
		return "examplePl must have ___ exactly once"
	case !checkTerms(c.AlternativesPl):
		return "alternativesPl must have at most 8 terms of 1 to 200 characters"
	case c.Ru != "" || c.ExampleRu != "" || c.MeaningRu != "":
		return "ru, exampleRu and meaningRu must be empty for a grammar card"
	case len(*c.AlternativesRu) > 0:
		return "alternativesRu must be empty for a grammar card"
	case g == nil:
		return "grammar is required for a grammar card"
	case !checkText(&g.Topic, 40):
		return "grammar.topic must have 1 to 40 characters"
	case !checkText(&g.Used, 200):
		return "grammar.used must have 1 to 200 characters"
	case !checkText(&g.Right, 200):
		return "grammar.right must have 1 to 200 characters"
	case answerKey(g.Right) == answerKey(g.Used):
		return "grammar.right must be different from grammar.used"
	case !checkText(&g.Hint, 200):
		return "grammar.hint must have 1 to 200 characters"
	case hintContainsUsed(g.Hint, g.Used):
		return "grammar.hint must not contain grammar.used"
	case !checkTexts(g.Facts, 0, 4, 40):
		return "grammar.facts must have at most 4 labels of 1 to 40 characters"
	case !checkTexts(g.Slots, 0, 5, 40):
		return "grammar.slots must have at most 5 labels of 1 to 40 characters"
	case !checkText(&g.Rule, 500):
		return "grammar.rule must have 1 to 500 characters"
	case !checkTexts(g.Examples, 2, 3, 200):
		return "grammar.examples must have 2 or 3 texts of 1 to 200 characters"
	}
	if g.Facts == nil {
		g.Facts = []string{}
	}
	if g.Slots == nil {
		g.Slots = []string{}
	}
	table := g.Table
	switch {
	case table == nil:
		return ""
	case !checkText(&table.Title, 100):
		return "grammar.table.title must have 1 to 100 characters"
	case !checkTexts(table.Columns, 3, 3, 40):
		return "grammar.table.columns must have 3 texts of 1 to 40 characters"
	case len(table.Groups) < 1 || len(table.Groups) > 4:
		return "grammar.table.groups must have 1 to 4 groups"
	}
	rows, hits := 0, 0
	for i := range table.Groups {
		group := &table.Groups[i]
		switch {
		case !checkText(group.Title, 80):
			return "grammar.table.groups.title must have 1 to 80 characters"
		case len(group.Rows) < 1 || len(group.Rows) > 8:
			return "grammar.table.groups.rows must have 1 to 8 rows in each group"
		}
		for j := range group.Rows {
			row := &group.Rows[j]
			switch {
			case !checkTexts(row.Names, 1, 3, 40):
				return "grammar.table.groups.rows.names must have 1 to 3 texts of 1 to 40 characters"
			case !checkText(&row.Endings, 60):
				return "grammar.table.groups.rows.endings must have 1 to 60 characters"
			case !checkTexts(row.Examples, len(row.Names), len(row.Names), 80):
				return "grammar.table.groups.rows.examples must have one text of 1 to 80 characters for each name"
			}
			if row.Hit {
				hits++
			}
		}
		rows += len(group.Rows)
	}
	switch {
	case rows > 12:
		return "grammar.table must have at most 12 rows"
	case hits != 1:
		return "grammar.table must have exactly one row with hit true"
	}
	return ""
}

// hintContainsUsed reports that the hint has more words than used, and that the words of used are next to each other
// in the hint in the same order. The words of a text are the runs of letters and digits in its answer key.
func hintContainsUsed(hint, used string) bool {
	notWord := func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }
	h, u := strings.FieldsFunc(answerKey(hint), notWord), strings.FieldsFunc(answerKey(used), notWord)
	if len(h) <= len(u) {
		return false
	}
	for i := range len(h) - len(u) + 1 {
		if slices.Equal(h[i:i+len(u)], u) {
			return true
		}
	}
	return false
}

// checkText applies trimmedText to the text that p points to, in place. A nil p passes.
func checkText(p *string, max int) bool {
	if p == nil {
		return true
	}
	var ok bool
	*p, ok = trimmedText(*p, max)
	return ok
}

// checkTerms applies checkText with 200 characters to each term of the list that p points to, in place. It
// reports that the list has at most 8 terms and that each term passes. A nil p passes. The slice stays the same, so
// a decoded list stays not nil: pgx encodes jsonb with json.Marshal, which encodes a nil slice as the JSON value null.
// https://pkg.go.dev/encoding/json#Marshal
// https://github.com/jackc/pgx/blob/v5.12.0/pgtype/pgtype_default.go#L69
func checkTerms(p *[]string) bool {
	return p == nil || checkTexts(*p, 0, 8, 200)
}

// checkTexts applies checkText with length characters to each text of the list, in place. It reports that the list
// has min to max texts and that each text passes.
func checkTexts(list []string, min, max, length int) bool {
	if len(list) < min || len(list) > max {
		return false
	}
	for i := range list {
		if !checkText(&list[i], length) {
			return false
		}
	}
	return true
}
