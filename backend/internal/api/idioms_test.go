package api

import (
	"context"
	"encoding/json/v2"
	"net/http"
	"testing"
)

func TestIdiomCardsCRUDFilterStudyAndRaces(t *testing.T) {
	_, srv, rodzina, _ := raceFixture(t)

	// Create a translation card, a grammar card, and a multi-word idiom card.
	wordResp := callHandler(srv, http.MethodPost, "/v1/groups/"+rodzina+"/cards", subOla,
		`{"pl":"Słowo","ru":"Слово","examplePl":"Nie znam tego słowa.","exampleRu":"Я не знаю этого слова.","meaningRu":"Единица речи"}`)
	if wordResp.StatusCode != http.StatusCreated {
		t.Fatalf("create word = %d %s", wordResp.StatusCode, wordResp.Body)
	}
	var wordCard Card
	if err := json.Unmarshal([]byte(wordResp.Body), &wordCard); err != nil {
		t.Fatal(err)
	}

	if gramResp := callHandler(srv, http.MethodPost, "/v1/groups/"+rodzina+"/cards", subOla, grammarJSON(nil)); gramResp.StatusCode != http.StatusCreated {
		t.Fatalf("create grammar = %d %s", gramResp.StatusCode, gramResp.Body)
	}

	idiomBody := `{"kind":"idiom","pl":"Gdzie diabeł mówi dobranoc","ru":"У черта на куличиках","examplePl":"Mieszkają gdzie diabeł mówi dobranoc.","exampleRu":"Они живут у черта на куличиках.","meaningRu":"очень далеко, в глуши","alternativesPl":["Na końcu świata"],"alternativesRu":["У чёрта на куличках"]}`
	idiomResp := callHandler(srv, http.MethodPost, "/v1/groups/"+rodzina+"/cards", subOla, idiomBody)
	if idiomResp.StatusCode != http.StatusCreated {
		t.Fatalf("create idiom = %d %s", idiomResp.StatusCode, idiomResp.Body)
	}
	var idiomCard Card
	if err := json.Unmarshal([]byte(idiomResp.Body), &idiomCard); err != nil {
		t.Fatal(err)
	}
	if idiomCard.Kind != CardKindIdiom {
		t.Fatalf("idiom kind = %q, want idiom", idiomCard.Kind)
	}

	// Patching an idiom allows a multi-word Polish expression, while patching a translation still rejects >2 words.
	if patchIdiomResp := callHandler(srv, http.MethodPatch, "/v1/groups/"+rodzina+"/cards/"+idiomCard.Id, subOla, `{"pl":"Prosto z mostu bez ogródek"}`); patchIdiomResp.StatusCode != http.StatusOK {
		t.Fatalf("patch idiom = %d %s", patchIdiomResp.StatusCode, patchIdiomResp.Body)
	}
	if patchWordResp := callHandler(srv, http.MethodPatch, "/v1/groups/"+rodzina+"/cards/"+wordCard.Id, subOla, `{"pl":"trzy słowa tutaj"}`); patchWordResp.StatusCode != http.StatusBadRequest {
		t.Fatalf("patch translation with 3 words = %d %s, want 400", patchWordResp.StatusCode, patchWordResp.Body)
	}

	// Filter listCards by kind.
	list := func(rawQuery string) (int, Cards) {
		path := "/v1/groups/" + rodzina + "/cards"
		if rawQuery != "" {
			path += "?" + rawQuery
		}
		resp := callHandler(srv, http.MethodGet, path, subOla, "")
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
	qResp := callHandler(srv, http.MethodGet, "/v1/groups/"+rodzina+"/study", subOla, "")
	if qResp.StatusCode != 200 {
		t.Fatalf("study queue = %d %s", qResp.StatusCode, qResp.Body)
	}
	var sq StudyQueue
	if err := json.Unmarshal([]byte(qResp.Body), &sq); err != nil {
		t.Fatal(err)
	}
	if sq.Due != 3 {
		t.Fatalf("study queue due = %d, want 3 (word + grammar + idiom)", sq.Due)
	}

	revResp := callHandler(srv, http.MethodPost, "/v1/groups/"+rodzina+"/reviews", subOla,
		`{"attemptId":"00000000-0000-0000-0000-000000000801","cardId":"`+idiomCard.Id+`","progressVersion":0,"direction":"ru-pl","answer":"Prosto z mostu bez ogródek"}`)
	if revResp.StatusCode != http.StatusCreated {
		t.Fatalf("idiom review = %d %s", revResp.StatusCode, revResp.Body)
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
	rqResp := callHandler(srv, http.MethodGet, "/v1/groups/"+rodzina+"/races/"+race.Id+"/study", subOla, "")
	if rqResp.StatusCode != 200 {
		t.Fatalf("race study queue = %d %s", rqResp.StatusCode, rqResp.Body)
	}
	var rq RaceStudyQueue
	if err := json.Unmarshal([]byte(rqResp.Body), &rq); err != nil {
		t.Fatal(err)
	}
	if rq.Total != 1 || len(rq.Cards) != 1 || rq.Cards[0].Card.Id != wordCard.Id {
		t.Fatalf("race queue = %+v, want only translation card", rq)
	}

	// Reviewing an idiom card during an active race does not score in the race.
	raceRevResp := callHandler(srv, http.MethodPost, "/v1/groups/"+rodzina+"/reviews", subOla,
		`{"attemptId":"00000000-0000-0000-0000-000000000802","cardId":"`+idiomCard.Id+`","progressVersion":1,"direction":"ru-pl","answer":"Prosto z mostu bez ogródek"}`)
	if raceRevResp.StatusCode != http.StatusCreated {
		t.Fatalf("idiom review during race = %d %s", raceRevResp.StatusCode, raceRevResp.Body)
	}
	var raceRev Review
	if err := json.Unmarshal([]byte(raceRevResp.Body), &raceRev); err != nil {
		t.Fatal(err)
	}
	if raceRev.Race != nil {
		t.Fatalf("idiom review scored in race: %+v", raceRev.Race)
	}

	// Creating a draft with kind=idiom calls Vertex AI with idiomDraftPrompt and returns kind=idiom synchronously; invalid kind returns 400.
	if resp := callHandler(srv, http.MethodPut, "/v1/me/ai-consent", subOla, ""); resp.StatusCode != http.StatusNoContent {
		t.Fatalf("consent = %d %s", resp.StatusCode, resp.Body)
	}
	var gotReq AIRequest
	srv.AI = func(_ context.Context, req AIRequest) (AIResponse, error) {
		gotReq = req
		return AIResponse{
			FinishReason: "STOP",
			Text:         `{"cards":[{"pl":"Prosto z mostu","ru":"Прямо, без обиняков","examplePl":"Powiedział mi prosto z mostu, że nie przyjdzie.","exampleRu":"Он сказал мне прямо, без обиняков, что не придёт.","meaningRu":"говорить откровенно, прямо","alternativesPl":["Bez ogródek"],"alternativesRu":["Откровенно"]},{"pl":"Prosto z mostu","ru":"Сразу, без предисловий","examplePl":"Przejdźmy prosto z mostu do konkretów.","exampleRu":"Перейдём сразу, без предисловий, к делу.","meaningRu":"без долгого вступления, сразу к делу","alternativesPl":[],"alternativesRu":["Сразу к делу"]}]}`,
		}, nil
	}

	draftOK := callHandler(srv, http.MethodPost, "/v1/groups/"+rodzina+"/drafts", subOla, `{"text":"prosto z mostu","kind":"idiom"}`)
	if draftOK.StatusCode != http.StatusOK {
		t.Fatalf("idiom draft = %d %s, want 200", draftOK.StatusCode, draftOK.Body)
	}
	if gotReq.System != idiomDraftPrompt {
		t.Errorf("system prompt was not idiomDraftPrompt")
	}
	if gotReq.Input != `{"text":"prosto z mostu"}` {
		t.Errorf("AI input = %s, want {\"text\":\"prosto z mostu\"}", gotReq.Input)
	}
	var draft Draft
	if err := json.Unmarshal([]byte(draftOK.Body), &draft); err != nil {
		t.Fatal(err)
	}
	if len(draft.Cards) != 2 ||
		draft.Cards[0].Kind == nil || *draft.Cards[0].Kind != CardKindIdiom ||
		draft.Cards[0].Pl != "Prosto z mostu" || draft.Cards[0].Ru != "Прямо, без обиняков" ||
		draft.Cards[0].MeaningRu != "говорить откровенно, прямо" ||
		draft.Cards[1].Kind == nil || *draft.Cards[1].Kind != CardKindIdiom ||
		draft.Cards[1].Pl != "Prosto z mostu" || draft.Cards[1].Ru != "Сразу, без предисловий" ||
		draft.Cards[1].MeaningRu != "без долгого вступления, сразу к делу" {
		t.Fatalf("draft = %+v, want 2 ordered idiom cards for Prosto z mostu", draft)
	}

	draftBadKind := callHandler(srv, http.MethodPost, "/v1/groups/"+rodzina+"/drafts", subOla, `{"text":"słowo","kind":"grammar"}`)
	if draftBadKind.StatusCode != http.StatusBadRequest {
		t.Fatalf("invalid draft kind = %d %s, want 400", draftBadKind.StatusCode, draftBadKind.Body)
	}
}
