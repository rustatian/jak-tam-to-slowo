package api

import (
	"cmp"
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"time"
)

// DefaultAIModel is the default Vertex AI model used when Server.AIModel is unset.
const DefaultAIModel = "gemini-helium"

const (
	aiRateLimitMax  = 30
	aiRateWindow    = 60 * time.Second
	aiMaxConcurrent = 4
	aiWaitTimeout   = 5 * time.Second
)

func (s *Server) aiLimits() (*rateLimiter, chan struct{}) {
	s.aiInitOnce.Do(func() {
		s.aiLimiter = newRateLimiterWithConfig(s.now, aiRateLimitMax, aiRateWindow)
		s.aiSem = make(chan struct{}, aiMaxConcurrent)
	})
	return s.aiLimiter, s.aiSem
}

func (s *Server) acquireAISlot(ctx context.Context, userID string) (release func(), status int, retryAfter, message string) {
	limiter, sem := s.aiLimits()
	if limiter.isLimited(userID) {
		return nil, http.StatusTooManyRequests, "60", "too many AI requests"
	}
	waitCtx, cancel := context.WithTimeout(ctx, aiWaitTimeout)
	defer cancel()
	select {
	case sem <- struct{}{}:
		if !limiter.allow(userID) {
			<-sem
			return nil, http.StatusTooManyRequests, "60", "too many AI requests"
		}
		return func() { <-sem }, 0, "", ""
	case <-waitCtx.Done():
		if ctx.Err() != nil {
			return nil, -1, "", ""
		}
		return nil, http.StatusServiceUnavailable, "1", "AI service is busy, retry shortly"
	}
}

// AIRequest is one call of the AI model. Schema is the JSON schema of the answer, and Input is the text of the one
// user message.
type AIRequest struct {
	Model, Effort string
	MaxTokens     int32
	System        string
	Schema        map[string]any
	Input         string
}

// AIUsage is the token counts of one Vertex AI call.
// https://pkg.go.dev/google.golang.org/genai#GenerateContentResponseUsageMetadata
type AIUsage struct {
	Input, Cached, Output, Thoughts int32
}

// AIResponse is the answer of the AI model. Text is each non-thought text part of the first candidate together.
type AIResponse struct {
	FinishReason, BlockedReason, Text, Model, RequestID, Location string
	Usage                                                         AIUsage
}

// AIError is an answer of the AI API with a status outside 2xx. Each other failure of a call, such as the network or
// the time limit, is another error.
type AIError struct {
	Status int
	Type   string
}

func (e *AIError) Error() string {
	return fmt.Sprintf("AI API status %d, type %s", e.Status, e.Type)
}

// isRefusal reports whether Vertex AI blocked the prompt or stopped generation because of a safety or policy filter.
func isRefusal(resp AIResponse) bool {
	if resp.BlockedReason != "" && resp.BlockedReason != "BLOCKED_REASON_UNSPECIFIED" {
		return true
	}
	switch resp.FinishReason {
	case "SAFETY", "RECITATION", "LANGUAGE", "BLOCKLIST", "PROHIBITED_CONTENT", "SPII", "MODEL_ARMOR":
		return true
	default:
		return false
	}
}

// logAICall writes a structured log line without learner input or model response text.
func logAICall(ctx context.Context, msg, sub, outcome, cause string, resp AIResponse, duration time.Duration, callErr error, more ...any) {
	level := slog.LevelInfo
	args := []any{
		"sub", sub,
		"outcome", cmp.Or(outcome, "done"),
		"cause", cause,
		"model", resp.Model,
		"finishReason", resp.FinishReason,
		"blockedReason", resp.BlockedReason,
		"duration", duration,
		"requestId", resp.RequestID,
		"location", resp.Location,
		"usage", resp.Usage,
	}
	args = append(args, more...)
	if callErr != nil {
		level = slog.LevelError
		args = append(args, "error", callErr)
	}
	slog.Log(ctx, level, msg, args...)
}

// callSyncAI executes a synchronous AI call with one retry on Invalid answers, logs each attempt, and writes 503/422 errors.
func (s *Server) callSyncAI(w http.ResponseWriter, r *http.Request, msg, sub string, timeout time.Duration, req AIRequest, eval func(AIResponse, error) (AIFailureError, bool, string)) bool {
	if s.AI == nil {
		writeJSON(w, http.StatusServiceUnavailable, Error{Message: "AI service is unavailable"})
		return false
	}

	ctx := r.Context()
	release, limitStatus, retryAfter, limitMsg := s.acquireAISlot(ctx, sub)
	if limitStatus < 0 {
		return false
	}
	if limitStatus != 0 {
		w.Header().Set("Retry-After", retryAfter)
		writeJSON(w, limitStatus, Error{Message: limitMsg})
		return false
	}
	defer release()
	var (
		fail        AIFailureError
		unavailable bool
	)
	for n := 1; n <= 2; n++ {
		callCtx, cancel := context.WithTimeout(ctx, timeout)
		start := time.Now()
		resp, callErr := s.AI(callCtx, req)
		duration := time.Since(start)
		cancel()

		var cause string
		fail, unavailable, cause = eval(resp, callErr)
		outcome := cmp.Or(string(fail), "done")
		if unavailable {
			outcome = "unavailable"
		}
		logAICall(ctx, msg, sub, outcome, cause, resp, duration, callErr, "call", n)
		if fail != Invalid || ctx.Err() != nil {
			break
		}
	}

	switch {
	case unavailable:
		writeJSON(w, http.StatusServiceUnavailable, Error{Message: "AI service is unavailable"})
		return false
	case fail == Refused:
		writeJSON(w, http.StatusUnprocessableEntity, AIFailure{Error: Refused, Message: "the AI model refused the request"})
		return false
	case fail == Invalid:
		writeJSON(w, http.StatusUnprocessableEntity, AIFailure{Error: Invalid, Message: "the AI model gave an invalid answer"})
		return false
	default:
		return true
	}
}
