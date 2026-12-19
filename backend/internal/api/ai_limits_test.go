package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestAILimitsRateAndConcurrency(t *testing.T) {
	now := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	srv := &Server{
		Now: func() time.Time { return now },
		AI: func(_ context.Context, _ AIRequest) (AIResponse, error) {
			return AIResponse{FinishReason: "STOP", Text: `{}`}, nil
		},
	}
	evalOK := func(AIResponse, error) (AIFailureError, bool, string) { return "", false, "" }

	// Per-user rate limit allows aiRateLimitMax calls and rejects the next with 429 + Retry-After: 60.
	for i := range aiRateLimitMax {
		rec := httptest.NewRecorder()
		req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/v1/groups/g1/drafts", strings.NewReader(`{}`))
		ok := srv.callSyncAI(rec, req, "draft", "user-1", time.Second, AIRequest{}, evalOK)
		if !ok || rec.Code != http.StatusOK {
			t.Fatalf("call %d = (ok=%v, status=%d), want (true, 200)", i+1, ok, rec.Code)
		}
	}

	rec := httptest.NewRecorder()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/v1/groups/g1/drafts", strings.NewReader(`{}`))
	ok := srv.callSyncAI(rec, req, "draft", "user-1", time.Second, AIRequest{}, evalOK)
	if ok || rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") != "60" {
		t.Fatalf("over-limit call = (ok=%v, status=%d, Retry-After=%q), want (false, 429, 60)", ok, rec.Code, rec.Header().Get("Retry-After"))
	}

	// Advancing past aiRateWindow lets user-1 call again.
	now = now.Add(aiRateWindow + time.Second)
	recRecovered := httptest.NewRecorder()
	reqRecovered := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/v1/groups/g1/drafts", strings.NewReader(`{}`))
	if !srv.callSyncAI(recRecovered, reqRecovered, "draft", "user-1", time.Second, AIRequest{}, evalOK) {
		t.Fatalf("call after window recovery failed: status=%d", recRecovered.Code)
	}

	// Pre-canceled context returns false without consuming a token or writing 429/503.
	canceledCtx, cancel := context.WithCancel(t.Context())
	cancel()
	recCanceled := httptest.NewRecorder()
	reqCanceled := httptest.NewRequestWithContext(canceledCtx, http.MethodPost, "/v1/groups/g1/drafts", strings.NewReader(`{}`))
	if srv.callSyncAI(recCanceled, reqCanceled, "draft", "user-canceled", time.Second, AIRequest{}, evalOK) {
		t.Fatal("canceled call unexpectedly succeeded")
	}
	if recCanceled.Header().Get("Retry-After") != "" {
		t.Fatalf("canceled call set Retry-After=%q, want empty", recCanceled.Header().Get("Retry-After"))
	}
	srv.aiLimiter.mu.Lock()
	canceledTokens := len(srv.aiLimiter.buckets["user-canceled"])
	srv.aiLimiter.mu.Unlock()
	if canceledTokens != 0 {
		t.Fatalf("canceled call consumed %d tokens, want 0", canceledTokens)
	}

	// Another user is unaffected while user-1 has used a slot.
	recOther := httptest.NewRecorder()
	reqOther := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/v1/groups/g1/drafts", strings.NewReader(`{}`))
	if !srv.callSyncAI(recOther, reqOther, "draft", "user-2", time.Second, AIRequest{}, evalOK) {
		t.Fatalf("other user blocked: status=%d", recOther.Code)
	}

	// Full concurrency semaphore returns 503 + Retry-After: 1 after aiWaitTimeout.
	_, sem := srv.aiLimits()
	for range cap(sem) {
		sem <- struct{}{}
	}
	t.Cleanup(func() {
		for range cap(sem) {
			<-sem
		}
	})

	recBusy := httptest.NewRecorder()
	reqBusy := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/v1/groups/g1/drafts", strings.NewReader(`{}`))
	ok = srv.callSyncAI(recBusy, reqBusy, "draft", "user-3", time.Second, AIRequest{}, evalOK)
	if ok || recBusy.Code != http.StatusServiceUnavailable || recBusy.Header().Get("Retry-After") != "1" {
		t.Fatalf("busy call = (ok=%v, status=%d, Retry-After=%q), want (false, 503, 1)", ok, recBusy.Code, recBusy.Header().Get("Retry-After"))
	}
	srv.aiLimiter.mu.Lock()
	busyTokens := len(srv.aiLimiter.buckets["user-3"])
	srv.aiLimiter.mu.Unlock()
	if busyTokens != 0 {
		t.Fatalf("503 busy call consumed %d rate-limit tokens for user-3, want 0", busyTokens)
	}
}

func TestCreateReviewAILimits(t *testing.T) {
	ctx := t.Context()
	pool, srv, rodzina, _ := groupFixture(t)
	if _, err := pool.Exec(ctx, cardFixture+";"+giveConsent); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	srv.Now = func() time.Time { return now }
	srv.AI = func(context.Context, AIRequest) (AIResponse, error) {
		return modelAnswer("almost", "Popraw formę."), nil
	}

	// Saturate Ola's AI rate limiter so createReview returns 429 + Retry-After: 60.
	limiter, sem := srv.aiLimits()
	for range aiRateLimitMax {
		if !limiter.allow(subOla) {
			t.Fatal("failed to fill AI limiter")
		}
	}
	body := reviewBody(attemptA1, cardK1.Id, 0, RuPl, "chata")
	resp429 := callHandler(srv, http.MethodPost, "/v1/groups/"+rodzina+"/reviews", subOla, body)
	if resp429.StatusCode != http.StatusTooManyRequests || resp429.Headers.Get("Retry-After") != "60" {
		t.Fatalf("rate-limited review = (%d, Retry-After=%q, body=%s), want (429, 60)", resp429.StatusCode, resp429.Headers.Get("Retry-After"), resp429.Body)
	}

	// Reset limiter and saturate semaphore so createReview returns 503 + Retry-After: 1.
	now = now.Add(aiRateWindow + time.Second)
	for range cap(sem) {
		sem <- struct{}{}
	}
	t.Cleanup(func() {
		for range cap(sem) {
			<-sem
		}
	})
	resp503 := callHandler(srv, http.MethodPost, "/v1/groups/"+rodzina+"/reviews", subOla, body)
	if resp503.StatusCode != http.StatusServiceUnavailable || resp503.Headers.Get("Retry-After") != "1" {
		t.Fatalf("busy review = (%d, Retry-After=%q, body=%s), want (503, 1)", resp503.StatusCode, resp503.Headers.Get("Retry-After"), resp503.Body)
	}
}
