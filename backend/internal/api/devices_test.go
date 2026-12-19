package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rustatian/jak-tam-to-slowo/backend/internal/apns"
)

func testDeviceToken(fill string) string {
	return strings.Repeat(fill, 32)
}

func TestDeviceRoutes(t *testing.T) {
	pool, srv, _, _ := raceFixture(t)
	ctx := t.Context()

	tokUpper := strings.ToUpper(testDeviceToken("a1"))
	tokLower := strings.ToLower(tokUpper)

	// Missing auth -> 401.
	if resp := callHandler(srv, http.MethodPut, "/v1/me/devices/"+tokUpper, "", ""); resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauth PUT = %d, want 401", resp.StatusCode)
	}
	if resp := callHandler(srv, http.MethodDelete, "/v1/me/devices/"+tokUpper, "", ""); resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauth DELETE = %d, want 401", resp.StatusCode)
	}

	// Invalid tokens -> 400.
	for _, bad := range []string{"short", strings.Repeat("a", 63), strings.Repeat("a", 65), strings.Repeat("a", 202), strings.Repeat("zz", 32)} {
		if resp := callHandler(srv, http.MethodPut, "/v1/me/devices/"+bad, subOla, ""); resp.StatusCode != http.StatusBadRequest {
			t.Fatalf("PUT bad token %q = %d, want 400", bad, resp.StatusCode)
		}
		if resp := callHandler(srv, http.MethodDelete, "/v1/me/devices/"+bad, subOla, ""); resp.StatusCode != http.StatusBadRequest {
			t.Fatalf("DELETE bad token %q = %d, want 400", bad, resp.StatusCode)
		}
	}

	// Invalid body / environment -> 400.
	if resp := callHandler(srv, http.MethodPut, "/v1/me/devices/"+tokUpper, subOla, `{bad`); resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("PUT bad json = %d, want 400", resp.StatusCode)
	}
	if resp := callHandler(srv, http.MethodPut, "/v1/me/devices/"+tokUpper, subOla, `{"environment":"staging"}`); resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("PUT bad env = %d, want 400", resp.StatusCode)
	}

	// Register with empty body defaults to production and lowercases the token.
	if resp := callHandler(srv, http.MethodPut, "/v1/me/devices/"+tokUpper, subOla, ""); resp.StatusCode != http.StatusNoContent {
		t.Fatalf("PUT default = %d %s, want 204", resp.StatusCode, resp.Body)
	}
	var gotUser, gotEnv string
	if err := pool.QueryRow(ctx, "SELECT user_id, environment FROM devices WHERE token = $1", tokLower).Scan(&gotUser, &gotEnv); err != nil {
		t.Fatalf("select device: %v", err)
	}
	if gotUser != subOla || gotEnv != "production" {
		t.Fatalf("stored = (%q, %q), want (%q, production)", gotUser, gotEnv, subOla)
	}

	// Re-register with sandbox updates environment.
	if resp := callHandler(srv, http.MethodPut, "/v1/me/devices/"+tokLower, subOla, `{"environment":"sandbox"}`); resp.StatusCode != http.StatusNoContent {
		t.Fatalf("PUT sandbox = %d, want 204", resp.StatusCode)
	}
	if err := pool.QueryRow(ctx, "SELECT user_id, environment FROM devices WHERE token = $1", tokLower).Scan(&gotUser, &gotEnv); err != nil {
		t.Fatal(err)
	}
	if gotUser != subOla || gotEnv != "sandbox" {
		t.Fatalf("updated = (%q, %q), want (%q, sandbox)", gotUser, gotEnv, subOla)
	}

	// Registering the same physical device under another account transfers ownership.
	if resp := callHandler(srv, http.MethodPut, "/v1/me/devices/"+tokLower, subAdam, `{"environment":"production"}`); resp.StatusCode != http.StatusNoContent {
		t.Fatalf("PUT transfer = %d, want 204", resp.StatusCode)
	}
	if err := pool.QueryRow(ctx, "SELECT user_id, environment FROM devices WHERE token = $1", tokLower).Scan(&gotUser, &gotEnv); err != nil {
		t.Fatal(err)
	}
	if gotUser != subAdam || gotEnv != "production" {
		t.Fatalf("transferred = (%q, %q), want (%q, production)", gotUser, gotEnv, subAdam)
	}

	// Ola cannot delete Adam's token; Adam can delete it, and repeating delete is idempotent.
	if resp := callHandler(srv, http.MethodDelete, "/v1/me/devices/"+tokLower, subOla, ""); resp.StatusCode != http.StatusNoContent {
		t.Fatalf("DELETE by other user = %d, want 204", resp.StatusCode)
	}
	if n := countQuery(t, pool, "SELECT COUNT(*) FROM devices WHERE token = $1", tokLower); n != 1 {
		t.Fatalf("token deleted by wrong user, count = %d", n)
	}
	if resp := callHandler(srv, http.MethodDelete, "/v1/me/devices/"+tokLower, subAdam, ""); resp.StatusCode != http.StatusNoContent {
		t.Fatalf("DELETE by owner = %d, want 204", resp.StatusCode)
	}
	if resp := callHandler(srv, http.MethodDelete, "/v1/me/devices/"+tokLower, subAdam, ""); resp.StatusCode != http.StatusNoContent {
		t.Fatalf("repeat DELETE = %d, want 204", resp.StatusCode)
	}
	if n := countQuery(t, pool, "SELECT COUNT(*) FROM devices WHERE token = $1", tokLower); n != 0 {
		t.Fatalf("token remaining after delete = %d", n)
	}

	// Per-user device cap prunes oldest tokens beyond 20.
	for i := range 22 {
		tok := fmt.Sprintf("%064x", i+1)
		if resp := callHandler(srv, http.MethodPut, "/v1/me/devices/"+tok, subMarek, ""); resp.StatusCode != http.StatusNoContent {
			t.Fatalf("cap PUT %d = %d, want 204", i, resp.StatusCode)
		}
	}
	if n := countQuery(t, pool, "SELECT COUNT(*) FROM devices WHERE user_id = $1", subMarek); n != maxDevicesPerUser {
		t.Fatalf("device count = %d, want %d", n, maxDevicesPerUser)
	}
}

func TestRacePushNotificationsAnd410Cleanup(t *testing.T) {
	pool, srv, rodzina, _ := raceFixture(t)

	cardID := insertTranslationCard(t, pool, rodzina, "Dom", "Дом", false, time.Now())

	tokOla := testDeviceToken("11")
	tokAdamProd := testDeviceToken("22")
	tokAdamSandbox := testDeviceToken("33")
	tokMarek := testDeviceToken("44")

	for _, reg := range []struct {
		sub, tok, body string
	}{
		{subOla, tokOla, ""},
		{subAdam, tokAdamProd, `{"environment":"production"}`},
		{subAdam, tokAdamSandbox, `{"environment":"sandbox"}`},
		{subMarek, tokMarek, ""},
	} {
		if resp := callHandler(srv, http.MethodPut, "/v1/me/devices/"+reg.tok, reg.sub, reg.body); resp.StatusCode != http.StatusNoContent {
			t.Fatalf("register %s: %d", reg.sub, resp.StatusCode)
		}
	}

	var (
		mu       sync.Mutex
		sent     []apns.Notification
		pushHook func(apns.Notification) error
	)
	resetSent := func() {
		mu.Lock()
		sent = nil
		mu.Unlock()
	}
	getSent := func() []apns.Notification {
		mu.Lock()
		defer mu.Unlock()
		cp := make([]apns.Notification, len(sent))
		copy(cp, sent)
		return cp
	}
	srv.Push = func(_ context.Context, n apns.Notification) error {
		mu.Lock()
		sent = append(sent, n)
		hook := pushHook
		mu.Unlock()
		if hook != nil {
			return hook(n)
		}
		return nil
	}

	// 1. Start race -> notify Adam (both devices) and Marek, never Ola.
	race := startRaceOK(t, srv, subOla, rodzina, `{"direction":"ru-pl","target":1}`)
	got := getSent()
	if len(got) != 3 {
		t.Fatalf("start pushes = %d (%+v), want 3", len(got), got)
	}
	seenTokens := map[string]apns.Notification{}
	for _, n := range got {
		seenTokens[n.Token] = n
		if n.Event != apns.EventStarted || n.RaceID != race.Id || n.Title != "Nowe zawody" || !strings.Contains(n.Body, "Ola") {
			t.Errorf("unexpected start push: %+v", n)
		}
	}
	if _, ok := seenTokens[tokOla]; ok {
		t.Errorf("actor Ola received own start push")
	}
	if !seenTokens[tokAdamSandbox].Sandbox || seenTokens[tokAdamProd].Sandbox || seenTokens[tokMarek].Sandbox {
		t.Errorf("sandbox flags wrong: %+v", seenTokens)
	}

	// 2. Adam joins -> notify Ola only (Marek is not a participant); repeat join sends nothing.
	resetSent()
	joinRaceOK(t, srv, subAdam, rodzina, race.Id)
	got = getSent()
	if len(got) != 1 || got[0].Token != tokOla || got[0].Event != apns.EventJoined || !strings.Contains(got[0].Body, "Adam") {
		t.Fatalf("join pushes = %+v, want 1 push to Ola", got)
	}
	resetSent()
	if resp := callHandler(srv, http.MethodPost, "/v1/groups/"+rodzina+"/races/"+race.Id+"/participants", subAdam, ""); resp.StatusCode != http.StatusOK {
		t.Fatalf("repeat join = %d, want 200", resp.StatusCode)
	}
	if len(getSent()) != 0 {
		t.Fatalf("repeat join sent pushes: %+v", getSent())
	}

	// 3. Ola wins -> notify Adam's two devices; HTTP 410 on tokAdamSandbox deletes only that token.
	resetSent()
	mu.Lock()
	pushHook = func(n apns.Notification) error {
		if n.Token == tokAdamSandbox {
			return apns.ErrUnregistered
		}
		return nil
	}
	mu.Unlock()

	winBody := fmt.Sprintf(`{"attemptId":"00000000-0000-0000-0000-000000000901","cardId":%q,"progressVersion":0,"direction":"ru-pl","answer":"Dom","raceId":%q}`, cardID, race.Id)
	if resp := callHandler(srv, http.MethodPost, "/v1/groups/"+rodzina+"/reviews", subOla, winBody); resp.StatusCode != http.StatusCreated {
		t.Fatalf("winning review = %d %s", resp.StatusCode, resp.Body)
	}
	got = getSent()
	if len(got) != 2 {
		t.Fatalf("finish pushes = %d (%+v), want 2 (Adam's devices)", len(got), got)
	}
	for _, n := range got {
		if n.Event != apns.EventFinished || n.Title != "Koniec zawodów" || !strings.Contains(n.Body, "Ola") {
			t.Errorf("unexpected finish push: %+v", n)
		}
	}
	if n := countQuery(t, pool, "SELECT COUNT(*) FROM devices WHERE token = $1", tokAdamSandbox); n != 0 {
		t.Fatalf("HTTP 410 token still in DB, count = %d", n)
	}
	if n := countQuery(t, pool, "SELECT COUNT(*) FROM devices WHERE token = $1", tokAdamProd); n != 1 {
		t.Fatalf("healthy token removed, count = %d", n)
	}

	// Replay of the winning review returns 200 and sends no push.
	resetSent()
	if resp := callHandler(srv, http.MethodPost, "/v1/groups/"+rodzina+"/reviews", subOla, winBody); resp.StatusCode != http.StatusOK {
		t.Fatalf("replay winning review = %d", resp.StatusCode)
	}
	if len(getSent()) != 0 {
		t.Fatalf("replayed winning review sent pushes: %+v", getSent())
	}

	// 4. Cancel race -> notify other participants even when APNs fails, without failing the HTTP response.
	mu.Lock()
	pushHook = func(apns.Notification) error { return errors.New("apns unavailable") }
	mu.Unlock()

	race2 := startRaceOK(t, srv, subOla, rodzina, `{"direction":"pl-ru","target":5}`)
	joinRaceOK(t, srv, subAdam, rodzina, race2.Id)
	resetSent()
	if resp := callHandler(srv, http.MethodDelete, "/v1/groups/"+rodzina+"/races/"+race2.Id, subAdam, ""); resp.StatusCode != http.StatusNoContent {
		t.Fatalf("cancel race = %d %s, want 204", resp.StatusCode, resp.Body)
	}
	got = getSent()
	if len(got) != 1 || got[0].Token != tokOla || got[0].Event != apns.EventCancelled || !strings.Contains(got[0].Body, "Adam") {
		t.Fatalf("cancel pushes = %+v, want 1 push to Ola", got)
	}

	// 5. Removed group member does not receive participant notifications.
	race3 := startRaceOK(t, srv, subOla, rodzina, `{"direction":"pl-ru","target":5}`)
	joinRaceOK(t, srv, subAdam, rodzina, race3.Id)
	if resp := callHandler(srv, http.MethodDelete, "/v1/groups/"+rodzina+"/members/"+subOla, subAdam, ""); resp.StatusCode != http.StatusNoContent {
		t.Fatalf("remove Ola from group = %d %s, want 204", resp.StatusCode, resp.Body)
	}
	resetSent()
	if resp := callHandler(srv, http.MethodDelete, "/v1/groups/"+rodzina+"/races/"+race3.Id, subAdam, ""); resp.StatusCode != http.StatusNoContent {
		t.Fatalf("cancel race after member removal = %d %s, want 204", resp.StatusCode, resp.Body)
	}
	if len(getSent()) != 0 {
		t.Fatalf("removed group member received push: %+v", getSent())
	}
}
