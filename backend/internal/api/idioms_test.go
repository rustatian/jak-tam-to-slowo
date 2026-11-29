package api

import (
	"context"
	"encoding/json/v2"
	"net/http"
	"testing"
)

func TestIdiomCardsCRUDFilterStudyAndRaces(t *testing.T) {
	pool, srv, rodzina, _ := raceFixture(t)
	ctx := context.Background()

	// Create a translation card, a grammar card, and a multi-word idiom card.
	wordResp, err := srv.Handle(ctx, groupRequest("POST /v1/groups/{groupId}/cards", subOla,
		`{"pl":"Słowo","ru":"Слово","examplePl":"Nie znam tego słowa.","exampleRu":"Я не знаю этого слова.","meaningRu":"Единица речи"}`,
		map[string]string{"groupId": rodzina}))
	if err != nil || wordResp.StatusCode != http.StatusCreated {
		t.Fatalf("create word = %v %d %s", err, wordResp.StatusCode, wordResp.Body)
	}
	var wordCard Card
	if err := json.Unmarshal([]byte(wordResp.Body), &wordCard); err != nil {
		t.Fatal(err)
	}

	gramResp, err := srv.Handle(ctx, groupRequest("POST /v1/groups/{groupId}/cards", subOla,
		grammarJSON(nil), map[string]string{"groupId": rodzina}))
	if err != nil || gramResp.StatusCode != http.StatusCreated {
		t.Fatalf("create grammar = %v %d %s", err, gramResp.StatusCode, gramResp.Body)
	}

	idiomBody := `{"kind":"idiom","pl":"Gdzie diabeł mówi dobranoc","ru":"У черта на куличиках","examplePl":"Mieszkają gdzie diabeł mówi dobranoc.","exampleRu":"Они живут у черта на куличиках.","meaningRu":"очень далеко, в глуши","alternativesPl":["Na końcu świata"],"alternativesRu":["У чёрта на куличках"]}`
	idiomResp, err := srv.Handle(ctx, groupRequest("POST /v1/groups/{groupId}/cards", subOla, idiomBody, map[string]string{"groupId": rodzina}))
	if err != nil || idiomResp.StatusCode != http.StatusCreated {
		t.Fatalf("create idiom = %v %d %s", err, idiomResp.StatusCode, idiomResp.Body)
	}
	var idiomCard Card
	if err := json.Unmarshal([]byte(idiomResp.Body), &idiomCard); err != nil {
		t.Fatal(err)
	}
	if idiomCard.Kind != CardKindIdiom {
		t.Fatalf("idiom kind = %q, want idiom", idiomCard.Kind)
	}

	// Patching an idiom allows a multi-word Polish expression, while patching a translation still rejects >2 words.
	patchIdiomResp, err := srv.Handle(ctx, groupRequest("PATCH /v1/groups/{groupId}/cards/{cardId}", subOla,
		`{"pl":"Prosto z mostu bez ogródek"}`, map[string]string{"groupId": rodzina, "cardId": idiomCard.Id}))
	if err != nil || patchIdiomResp.StatusCode != http.StatusOK {
		t.Fatalf("patch idiom = %v %d %s", err, patchIdiomResp.StatusCode, patchIdiomResp.Body)
	}
	patchWordResp, err := srv.Handle(ctx, groupRequest("PATCH /v1/groups/{groupId}/cards/{cardId}", subOla,
		`{"pl":"trzy słowa tutaj"}`, map[string]string{"groupId": rodzina, "cardId": wordCard.Id}))
	if err != nil || patchWordResp.StatusCode != http.StatusBadRequest {
		t.Fatalf("patch translation with 3 words = %v %d %s, want 400", err, patchWordResp.StatusCode, patchWordResp.Body)
	}

	// Filter listCards by kind.
	list := func(rawQuery string) (int, Cards) {
		req := groupRequest("GET /v1/groups/{groupId}/cards", subOla, "", map[string]string{"groupId": rodzina})
		req.RawQueryString = rawQuery
		resp, err := srv.Handle(ctx, req)
		if err != nil {
			t.Fatalf("listCards(%q): %v", rawQuery, err)
		}
		var out Cards
		if resp.StatusCode == http.StatusOK {
			if err := json.Unmarshal([]byte(resp.Body), &out); err != nil {
				t.Fatal(err)
			}
		}
		return resp.StatusCode, out
	}

	if status, all := list(""); status != 200 || len(all.Cards) != 3 {
		t.Fatalf("all cards = %d len=%d, want 200 len=3", status, len(all.Cards))
	}
	if status, idioms := list("kind=idiom"); status != 200 || len(idioms.Cards) != 1 || idioms.Cards[0].Id != idiomCard.Id {
		t.Fatalf("idiom cards = %d %+v, want 1 idiom", status, idioms.Cards)
	}
	if status, words := list("kind=translation&kind=grammar"); status != 200 || len(words.Cards) != 2 {
		t.Fatalf("translation+grammar cards = %d len=%d, want 2", status, len(words.Cards))
	}
	if status, _ := list("kind=unknown"); status != http.StatusBadRequest {
		t.Fatalf("invalid kind status = %d, want 400", status)
	}

	// Normal study queue includes the idiom card, and a review grades it.
	qResp, err := srv.Handle(ctx, groupRequest("GET /v1/groups/{groupId}/study", subOla, "", map[string]string{"groupId": rodzina}))
	if err != nil || qResp.StatusCode != 200 {
		t.Fatalf("study queue = %v %d %s", err, qResp.StatusCode, qResp.Body)
	}
	var sq StudyQueue
	if err := json.Unmarshal([]byte(qResp.Body), &sq); err != nil {
		t.Fatal(err)
	}
	if sq.Due != 3 {
		t.Fatalf("study queue due = %d, want 3 (word + grammar + idiom)", sq.Due)
	}

	revResp, err := srv.Handle(ctx, groupRequest("POST /v1/groups/{groupId}/reviews", subOla,
		`{"attemptId":"00000000-0000-0000-0000-000000000801","cardId":"`+idiomCard.Id+`","progressVersion":0,"direction":"ru-pl","answer":"Prosto z mostu bez ogródek"}`,
		map[string]string{"groupId": rodzina}))
	if err != nil || revResp.StatusCode != http.StatusCreated {
		t.Fatalf("idiom review = %v %d %s", err, revResp.StatusCode, revResp.Body)
	}
	var rev Review
	if err := json.Unmarshal([]byte(revResp.Body), &rev); err != nil {
		t.Fatal(err)
	}
	if rev.Grade != Correct {
		t.Fatalf("idiom review grade = %q, want correct", rev.Grade)
	}

	// Races keep only translation cards (excluding idioms).
	race := startRaceOK(t, srv, subOla, rodzina, `{"direction":"ru-pl","target":3}`)
	joinRaceOK(t, srv, subAdam, rodzina, race.Id)
	rqResp, err := srv.Handle(ctx, groupRequest("GET /v1/groups/{groupId}/races/{raceId}/study", subOla, "",
		map[string]string{"groupId": rodzina, "raceId": race.Id}))
	if err != nil || rqResp.StatusCode != 200 {
		t.Fatalf("race study queue = %v %d %s", err, rqResp.StatusCode, rqResp.Body)
	}
	var rq RaceStudyQueue
	if err := json.Unmarshal([]byte(rqResp.Body), &rq); err != nil {
		t.Fatal(err)
	}
	if rq.Total != 1 || len(rq.Cards) != 1 || rq.Cards[0].Card.Id != wordCard.Id {
		t.Fatalf("race queue = %+v, want only translation card", rq)
	}

	// Reviewing an idiom card during an active race does not score in the race.
	raceRevResp, err := srv.Handle(ctx, groupRequest("POST /v1/groups/{groupId}/reviews", subOla,
		`{"attemptId":"00000000-0000-0000-0000-000000000802","cardId":"`+idiomCard.Id+`","progressVersion":1,"direction":"ru-pl","answer":"Prosto z mostu bez ogródek"}`,
		map[string]string{"groupId": rodzina}))
	if err != nil || raceRevResp.StatusCode != http.StatusCreated {
		t.Fatalf("idiom review during race = %v %d %s", err, raceRevResp.StatusCode, raceRevResp.Body)
	}
	var raceRev Review
	if err := json.Unmarshal([]byte(raceRevResp.Body), &raceRev); err != nil {
		t.Fatal(err)
	}
	if raceRev.Race != nil {
		t.Fatalf("idiom review scored in race: %+v", raceRev.Race)
	}

	// Creating a draft with kind=idiom accepts multi-word text; invalid kind returns 400.
	srv.StartJob = func(context.Context, string, string) error { return nil }
	if _, err := srv.Handle(ctx, groupRequest("PUT /v1/me/ai-consent", subOla, "", nil)); err != nil {
		t.Fatal(err)
	}
	draftOK, err := srv.Handle(ctx, groupRequest("POST /v1/groups/{groupId}/drafts", subOla,
		`{"text":"gdzie diabeł mówi dobranoc","kind":"idiom"}`, map[string]string{"groupId": rodzina}))
	if err != nil || draftOK.StatusCode != http.StatusAccepted {
		t.Fatalf("idiom draft = %v %d %s, want 202", err, draftOK.StatusCode, draftOK.Body)
	}
	draftBadKind, err := srv.Handle(ctx, groupRequest("POST /v1/groups/{groupId}/drafts", subOla,
		`{"text":"słowo","kind":"grammar"}`, map[string]string{"groupId": rodzina}))
	if err != nil || draftBadKind.StatusCode != http.StatusBadRequest {
		t.Fatalf("invalid draft kind = %v %d %s, want 400", err, draftBadKind.StatusCode, draftBadKind.Body)
	}
	_ = pool
}

func TestRunIdiomDraftJob(t *testing.T) {
	pool, srv, _, _ := groupFixture(t)
	ctx := context.Background()
	const j1 = "00000000-0000-0000-0000-0000000000b1"
	if _, err := pool.Exec(ctx,
		`INSERT INTO jobs (user_id, id, kind, status, input, created_at) VALUES ($1, $2, 'draft', 'queued', '{"text":"prosto z mostu","kind":"idiom"}', now())`,
		subOla, j1); err != nil {
		t.Fatal(err)
	}
	var gotReq AIRequest
	srv.AI = func(_ context.Context, req AIRequest) (AIResponse, error) {
		gotReq = req
		return AIResponse{
			FinishReason: "STOP",
			Text:         `{"result":{"kind":"draft","card":{"pl":"Prosto z mostu","ru":"Прямо, без обиняков","examplePl":"Powiedział mi prosto z mostu, że nie przyjdzie.","exampleRu":"Он сказал мне прямо, без обиняков, что не придёт.","meaningRu":"говорить откровенно, прямо","alternativesPl":["Bez ogródek"],"alternativesRu":["Откровенно"]}}}`,
		}, nil
	}
	if err := srv.RunJob(ctx, JobEvent{UserID: subOla, JobID: j1}); err != nil {
		t.Fatalf("RunJob: %v", err)
	}
	if gotReq.System != idiomDraftPrompt {
		t.Errorf("system prompt was not idiomDraftPrompt")
	}
	if gotReq.Input != `{"text":"prosto z mostu"}` {
		t.Errorf("AI input = %s, want {\"text\":\"prosto z mostu\"}", gotReq.Input)
	}
	var status string
	var card CardCreate
	if err := pool.QueryRow(ctx, "SELECT status, result->'card' FROM jobs WHERE user_id = $1 AND id = $2", subOla, j1).Scan(&status, &card); err != nil {
		t.Fatal(err)
	}
	if status != "done" {
		t.Fatalf("job status = %q, want done", status)
	}
	if card.Kind == nil || *card.Kind != CardKindIdiom {
		t.Fatalf("card.Kind = %v, want idiom", card.Kind)
	}
	if card.Pl != "Prosto z mostu" {
		t.Fatalf("card.Pl = %q, want Prosto z mostu", card.Pl)
	}
}
