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

	// Per-user rate limit allows aiRateLimitMax calls and rejects the next with 429 + Retry-After: 60.
	for i := range aiRateLimitMax {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/v1/groups/g1/drafts", strings.NewReader(`{}`))
		ok := srv.callSyncAI(rec, req, "draft", "user-1", time.Second, AIRequest{}, func(AIResponse, error) (AIFailureError, bool, string) {
			return "", false, ""
		})
		if !ok || rec.Code != http.StatusOK {
			t.Fatalf("call %d = (ok=%v, status=%d), want (true, 200)", i+1, ok, rec.Code)
		}
	}

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/v1/groups/g1/drafts", strings.NewReader(`{}`))
	ok := srv.callSyncAI(rec, req, "draft", "user-1", time.Second, AIRequest{}, func(AIResponse, error) (AIFailureError, bool, string) {
		return "", false, ""
	})
	if ok || rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") != "60" {
		t.Fatalf("over-limit call = (ok=%v, status=%d, Retry-After=%q), want (false, 429, 60)", ok, rec.Code, rec.Header().Get("Retry-After"))
	}

	// Another user is unaffected while user-1 is rate-limited.
	recOther := httptest.NewRecorder()
	reqOther := httptest.NewRequest(http.MethodPost, "/v1/groups/g1/drafts", strings.NewReader(`{}`))
	if !srv.callSyncAI(recOther, reqOther, "draft", "user-2", time.Second, AIRequest{}, func(AIResponse, error) (AIFailureError, bool, string) {
		return "", false, ""
	}) {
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
	reqBusy := httptest.NewRequest(http.MethodPost, "/v1/groups/g1/drafts", strings.NewReader(`{}`))
	ok = srv.callSyncAI(recBusy, reqBusy, "draft", "user-3", time.Second, AIRequest{}, func(AIResponse, error) (AIFailureError, bool, string) {
		return "", false, ""
	})
	if ok || recBusy.Code != http.StatusServiceUnavailable || recBusy.Header().Get("Retry-After") != "1" {
		t.Fatalf("busy call = (ok=%v, status=%d, Retry-After=%q), want (false, 503, 1)", ok, recBusy.Code, recBusy.Header().Get("Retry-After"))
	}
	if n := len(srv.aiLimiter.buckets["user-3"]); n != 0 {
		t.Fatalf("503 busy call consumed %d rate-limit tokens for user-3, want 0", n)
	}
}
