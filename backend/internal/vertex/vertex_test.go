package vertex

import (
	"context"
	"encoding/json/v2"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"google.golang.org/genai"

	"github.com/rustatian/jak-tam-to-slowo/backend/internal/api"
)

func TestNewClient(t *testing.T) {
	credsFile := filepath.Join(t.TempDir(), "adc.json")
	const fakeADC = `{"type":"authorized_user","client_id":"cid","client_secret":"secret","refresh_token":"tok"}`
	if err := os.WriteFile(credsFile, []byte(fakeADC), 0o600); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name         string
		project      string
		location     string
		creds        string
		wantLocation string
		wantErr      bool
	}{
		{name: "no project", creds: credsFile, wantErr: true},
		{name: "adc with invalid credentials file", project: "jak-tam-to-slowo", location: "eu", creds: os.DevNull, wantErr: true},
		{name: "adc with explicit location", project: "jak-tam-to-slowo", location: "europe-west4", creds: credsFile, wantLocation: "europe-west4"},
		{name: "adc with default location", project: "jak-tam-to-slowo", creds: credsFile, wantLocation: "global"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("VERTEX_PROJECT", tt.project)
			t.Setenv("VERTEX_LOCATION", tt.location)
			t.Setenv("GOOGLE_APPLICATION_CREDENTIALS", tt.creds)

			client, location, err := NewClient(t.Context())
			if (err != nil) != tt.wantErr {
				t.Fatalf("NewClient() error = %v, wantErr %v", err, tt.wantErr)
			}
			if tt.wantErr {
				if client != nil {
					t.Errorf("client = %v, want nil", client)
				}
				return
			}
			if client == nil {
				t.Fatal("client = nil, want non-nil")
			}
			if location != tt.wantLocation {
				t.Errorf("location = %q, want %q", location, tt.wantLocation)
			}
		})
	}
}

func TestCaller(t *testing.T) {
	req := api.AIRequest{
		Model:     "gemini-helium",
		Effort:    "HIGH",
		MaxTokens: 64000,
		System:    "PROMPT",
		Schema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"kind": map[string]any{"type": "string"},
				"card": map[string]any{"type": "string"},
			},
			"propertyOrdering":     []any{"kind", "card"},
			"required":             []any{"kind", "card"},
			"additionalProperties": false,
		},
		Input: `{"text":"słowo"}`,
	}
	const wantBody = `{"systemInstruction":{"role":"user","parts":[{"text":"PROMPT"}]},` +
		`"contents":[{"role":"user","parts":[{"text":"{\"text\":\"słowo\"}"}]}],` +
		`"generationConfig":{"maxOutputTokens":64000,"responseMimeType":"application/json",` +
		`"responseJsonSchema":{"type":"object","properties":{"card":{"type":"string"},"kind":{"type":"string"}},"propertyOrdering":["kind","card"],"required":["kind","card"],"additionalProperties":false},` +
		`"thinkingConfig":{"thinkingLevel":"HIGH"}}}`

	tests := []struct {
		name    string
		hang    bool
		status  int
		body    string
		want    api.AIResponse
		wantErr *api.AIError
	}{
		{
			name:   "a thought part comes before the text",
			status: http.StatusOK,
			body: `{"responseId":"resp_1","modelVersion":"gemini-helium-001",` +
				`"candidates":[{"finishReason":"STOP","content":{"role":"model","parts":[{"thought":true,"text":"Drafting."},{"text":"{\"a\":1}"}]}}],` +
				`"usageMetadata":{"promptTokenCount":10,"cachedContentTokenCount":20,"candidatesTokenCount":30,"thoughtsTokenCount":40,"totalTokenCount":80}}`,
			want: api.AIResponse{
				FinishReason: "STOP",
				Text:         `{"a":1}`,
				Model:        "gemini-helium-001",
				RequestID:    "resp_1",
				Location:     "global",
				Usage:        api.AIUsage{Input: 10, Cached: 20, Output: 30, Thoughts: 40},
			},
		},
		{
			name:   "multiple text parts are joined and empty modelVersion falls back to request model",
			status: http.StatusOK,
			body: `{"responseId":"resp_2",` +
				`"candidates":[{"finishReason":"STOP","content":{"role":"model","parts":[{"text":"{\"a\":"},{"thought":true,"text":"secret"},{"text":"1}"}]}}]}`,
			want: api.AIResponse{
				FinishReason: "STOP",
				Text:         `{"a":1}`,
				Model:        "gemini-helium",
				RequestID:    "resp_2",
				Location:     "global",
			},
		},
		{
			name:   "prompt feedback block reason",
			status: http.StatusOK,
			body:   `{"responseId":"resp_3","modelVersion":"gemini-helium","promptFeedback":{"blockReason":"PROHIBITED_CONTENT"}}`,
			want: api.AIResponse{
				BlockedReason: "PROHIBITED_CONTENT",
				Model:         "gemini-helium",
				RequestID:     "resp_3",
				Location:      "global",
			},
		},
		{
			name:   "candidate safety refusal",
			status: http.StatusOK,
			body:   `{"responseId":"resp_4","modelVersion":"gemini-helium","candidates":[{"finishReason":"SAFETY"}]}`,
			want: api.AIResponse{
				FinishReason: "SAFETY",
				Model:        "gemini-helium",
				RequestID:    "resp_4",
				Location:     "global",
			},
		},
		{
			name:   "candidate max tokens",
			status: http.StatusOK,
			body:   `{"responseId":"resp_5","modelVersion":"gemini-helium","candidates":[{"finishReason":"MAX_TOKENS","content":{"role":"model","parts":[{"text":"{\"a\":"}]}}]}`,
			want: api.AIResponse{
				FinishReason: "MAX_TOKENS",
				Text:         `{"a":`,
				Model:        "gemini-helium",
				RequestID:    "resp_5",
				Location:     "global",
			},
		},
		{
			name:   "candidate continuation does not send a follow-up request",
			status: http.StatusOK,
			body:   `{"responseId":"resp_6","modelVersion":"gemini-helium","candidates":[{"finishReason":"CONTINUATION","continuationToken":"dG9r","content":{"role":"model","parts":[{"text":"{\"a\":"}]}}]}`,
			want: api.AIResponse{
				FinishReason: "CONTINUATION",
				Text:         `{"a":`,
				Model:        "gemini-helium",
				RequestID:    "resp_6",
				Location:     "global",
			},
		},
		{
			name:    "status 401 is an AIError without message body",
			status:  http.StatusUnauthorized,
			body:    `{"error":{"code":401,"message":"Invalid auth token secret","status":"UNAUTHENTICATED"}}`,
			wantErr: &api.AIError{Status: 401, Type: "UNAUTHENTICATED"},
		},
		{
			name:    "status 429 is an AIError",
			status:  http.StatusTooManyRequests,
			body:    `{"error":{"code":429,"message":"Quota exceeded","status":"RESOURCE_EXHAUSTED"}}`,
			wantErr: &api.AIError{Status: 429, Type: "RESOURCE_EXHAUSTED"},
		},
		{
			name:    "status 503 is an AIError",
			status:  http.StatusServiceUnavailable,
			body:    `{"error":{"code":503,"message":"Overloaded","status":"UNAVAILABLE"}}`,
			wantErr: &api.AIError{Status: 503, Type: "UNAVAILABLE"},
		},
		{name: "the time limit is not an AIError", hang: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			type request struct {
				method, path string
				body         []byte
			}
			requests := make(chan request, 2)
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				body, _ := io.ReadAll(r.Body)
				requests <- request{r.Method, r.URL.Path, body}
				if tt.hang {
					select {
					case <-r.Context().Done():
					case <-t.Context().Done():
					}
					return
				}
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(tt.status)
				_, _ = io.WriteString(w, tt.body)
			}))
			t.Cleanup(srv.Close)

			client, err := genai.NewClient(t.Context(), &genai.ClientConfig{
				Backend:     genai.BackendVertexAI,
				Project:     "test-project",
				Location:    "global",
				HTTPClient:  srv.Client(),
				HTTPOptions: genai.HTTPOptions{BaseURL: srv.URL},
			})
			if err != nil {
				t.Fatal(err)
			}

			ctx := t.Context()
			if tt.hang {
				var cancel context.CancelFunc
				ctx, cancel = context.WithTimeout(ctx, 50*time.Millisecond)
				defer cancel()
			}
			got, err := Caller(client, "global")(ctx, req)

			apiErr, isAPIErr := errors.AsType[*api.AIError](err)
			if tt.hang {
				if err == nil || !errors.Is(err, context.DeadlineExceeded) || isAPIErr {
					t.Fatalf("err = %v, want context.DeadlineExceeded that is not an AIError", err)
				}
				return
			}
			switch {
			case tt.wantErr == nil && err != nil:
				t.Errorf("err = %v, want nil", err)
			case tt.wantErr != nil && (!isAPIErr || *apiErr != *tt.wantErr || err.Error() != tt.wantErr.Error() || strings.Contains(err.Error(), "secret")):
				t.Errorf("err = %v, want %v", err, tt.wantErr)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("response = %+v, want %+v", got, tt.want)
			}

			if len(requests) != 1 {
				t.Fatalf("request count = %d, want 1", len(requests))
			}
			r := <-requests
			const wantPath = "/v1beta1/projects/test-project/locations/global/publishers/google/models/gemini-helium:generateContent"
			if r.method != http.MethodPost || r.path != wantPath {
				t.Errorf("request = %s %s, want POST %s", r.method, r.path, wantPath)
			}
			var gotBody, want any
			if err := json.Unmarshal(r.body, &gotBody); err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal([]byte(wantBody), &want); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(gotBody, want) {
				t.Errorf("body = %s, want %s", r.body, wantBody)
			}
		})
	}
}

func TestNewClientConfigAttachesRetryOptions(t *testing.T) {
	cfg := newClientConfig("test-project", "global")
	if cfg.Backend != genai.BackendVertexAI || cfg.Project != "test-project" || cfg.Location != "global" {
		t.Fatalf("config = (%v, %q, %q), want (BackendVertexAI, test-project, global)", cfg.Backend, cfg.Project, cfg.Location)
	}
	opts := cfg.HTTPOptions.RetryOptions
	if opts == nil || opts.Attempts == nil || *opts.Attempts != 3 {
		t.Fatalf("RetryOptions.Attempts = %+v, want 3", opts)
	}
	wantCodes := []int32{429, 500, 502, 503, 504}
	if !reflect.DeepEqual(opts.HTTPStatusCodes, wantCodes) {
		t.Errorf("RetryOptions.HTTPStatusCodes = %v, want %v", opts.HTTPStatusCodes, wantCodes)
	}
}

func TestDefaultRetryOptionsBehavior(t *testing.T) {
	const okBody = `{"responseId":"resp_retry","modelVersion":"gemini-helium","candidates":[{"finishReason":"STOP","content":{"role":"model","parts":[{"text":"{\"ok\":true}"}]}}]}`
	const err503Body = `{"error":{"code":503,"message":"Overloaded","status":"UNAVAILABLE"}}`
	const err400Body = `{"error":{"code":400,"message":"Bad request","status":"INVALID_ARGUMENT"}}`

	tests := []struct {
		name      string
		statuses  []int
		bodies    []string
		wantCalls int
		wantText  string
		wantErr   *api.AIError
	}{
		{
			name:      "transient 503 recovers on attempt 2",
			statuses:  []int{http.StatusServiceUnavailable, http.StatusOK},
			bodies:    []string{err503Body, okBody},
			wantCalls: 2,
			wantText:  `{"ok":true}`,
		},
		{
			name:      "persistent 503 exhausts all 3 attempts",
			statuses:  []int{http.StatusServiceUnavailable, http.StatusServiceUnavailable, http.StatusServiceUnavailable},
			bodies:    []string{err503Body, err503Body, err503Body},
			wantCalls: 3,
			wantErr:   &api.AIError{Status: 503, Type: "UNAVAILABLE"},
		},
		{
			name:      "non-retryable 400 fails on attempt 1",
			statuses:  []int{http.StatusBadRequest},
			bodies:    []string{err400Body},
			wantCalls: 1,
			wantErr:   &api.AIError{Status: 400, Type: "INVALID_ARGUMENT"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			opts := defaultRetryOptions()
			// Use short delays so retry exhaustion executes quickly in unit tests.
			opts.InitialDelay = new(0.01)
			opts.MaxDelay = new(0.05)

			var calls int
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				idx := min(calls, len(tt.statuses)-1)
				calls++
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(tt.statuses[idx])
				_, _ = io.WriteString(w, tt.bodies[idx])
			}))
			t.Cleanup(srv.Close)

			client, err := genai.NewClient(t.Context(), &genai.ClientConfig{
				Backend:     genai.BackendVertexAI,
				Project:     "test-project",
				Location:    "global",
				HTTPClient:  srv.Client(),
				HTTPOptions: genai.HTTPOptions{BaseURL: srv.URL, RetryOptions: opts},
			})
			if err != nil {
				t.Fatal(err)
			}
			resp, err := Caller(client, "global")(t.Context(), api.AIRequest{Model: "gemini-helium", Effort: "MEDIUM", MaxTokens: 100, System: "S", Input: "I"})
			apiErr, isAPIErr := errors.AsType[*api.AIError](err)
			switch {
			case tt.wantErr == nil && err != nil:
				t.Fatalf("Caller() error = %v, want nil", err)
			case tt.wantErr != nil && (!isAPIErr || *apiErr != *tt.wantErr):
				t.Fatalf("Caller() error = %v, want %v", err, tt.wantErr)
			}
			if calls != tt.wantCalls {
				t.Errorf("calls = %d, want %d", calls, tt.wantCalls)
			}
			if tt.wantErr == nil && (resp.Text != tt.wantText || resp.Location != "global") {
				t.Errorf("resp = %+v, want text=%q location=global", resp, tt.wantText)
			}
		})
	}
}
