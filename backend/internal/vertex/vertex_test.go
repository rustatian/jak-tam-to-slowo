package vertex

import (
	"context"
	"encoding/json/v2"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"google.golang.org/genai"

	"github.com/rustatian/jak-tam-to-slowo/backend/internal/api"
)

func TestNewClient(t *testing.T) {
	const (
		provider       = "projects/1/locations/global/workloadIdentityPools/slowo-aws/providers/aws-iam"
		serviceAccount = "slowo-ai@rustatian.iam.gserviceaccount.com"
	)
	tests := []struct {
		name           string
		project        string
		location       string
		wifProvider    string
		serviceAccount string
		wantLocation   string
		wantErr        bool
	}{
		{name: "no project", wantErr: true},
		{name: "wif provider without service account", project: "rustatian", location: "eu", wifProvider: provider, wantErr: true},
		{name: "service account without wif provider", project: "rustatian", location: "eu", serviceAccount: serviceAccount, wantErr: true},
		{name: "adc with invalid credentials file", project: "rustatian", location: "eu", wantErr: true},
		{name: "wif credentials with explicit location", project: "rustatian", location: "europe-west4", wifProvider: provider, serviceAccount: serviceAccount, wantLocation: "europe-west4"},
		{name: "wif credentials with default location", project: "rustatian", wifProvider: provider, serviceAccount: serviceAccount, wantLocation: "eu"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("VERTEX_PROJECT", tt.project)
			t.Setenv("VERTEX_LOCATION", tt.location)
			t.Setenv("VERTEX_WIF_PROVIDER", tt.wifProvider)
			t.Setenv("VERTEX_SERVICE_ACCOUNT", tt.serviceAccount)
			t.Setenv("GOOGLE_APPLICATION_CREDENTIALS", os.DevNull)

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
		Model:     "gemini-4-neon",
		Effort:    "XHIGH",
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
		`"thinkingConfig":{"thinkingLevel":"XHIGH"}}}`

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
			body: `{"responseId":"resp_1","modelVersion":"gemini-4-neon-001",` +
				`"candidates":[{"finishReason":"STOP","content":{"role":"model","parts":[{"thought":true,"text":"Drafting."},{"text":"{\"a\":1}"}]}}],` +
				`"usageMetadata":{"promptTokenCount":10,"cachedContentTokenCount":20,"candidatesTokenCount":30,"thoughtsTokenCount":40,"totalTokenCount":80}}`,
			want: api.AIResponse{
				FinishReason: "STOP",
				Text:         `{"a":1}`,
				Model:        "gemini-4-neon-001",
				RequestID:    "resp_1",
				Location:     "eu",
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
				Model:        "gemini-4-neon",
				RequestID:    "resp_2",
				Location:     "eu",
			},
		},
		{
			name:   "prompt feedback block reason",
			status: http.StatusOK,
			body:   `{"responseId":"resp_3","modelVersion":"gemini-4-neon","promptFeedback":{"blockReason":"PROHIBITED_CONTENT"}}`,
			want: api.AIResponse{
				BlockedReason: "PROHIBITED_CONTENT",
				Model:         "gemini-4-neon",
				RequestID:     "resp_3",
				Location:      "eu",
			},
		},
		{
			name:   "candidate safety refusal",
			status: http.StatusOK,
			body:   `{"responseId":"resp_4","modelVersion":"gemini-4-neon","candidates":[{"finishReason":"SAFETY"}]}`,
			want: api.AIResponse{
				FinishReason: "SAFETY",
				Model:        "gemini-4-neon",
				RequestID:    "resp_4",
				Location:     "eu",
			},
		},
		{
			name:   "candidate max tokens",
			status: http.StatusOK,
			body:   `{"responseId":"resp_5","modelVersion":"gemini-4-neon","candidates":[{"finishReason":"MAX_TOKENS","content":{"role":"model","parts":[{"text":"{\"a\":"}]}}]}`,
			want: api.AIResponse{
				FinishReason: "MAX_TOKENS",
				Text:         `{"a":`,
				Model:        "gemini-4-neon",
				RequestID:    "resp_5",
				Location:     "eu",
			},
		},
		{
			name:   "candidate continuation does not send a follow-up request",
			status: http.StatusOK,
			body:   `{"responseId":"resp_6","modelVersion":"gemini-4-neon","candidates":[{"finishReason":"CONTINUATION","continuationToken":"dG9r","content":{"role":"model","parts":[{"text":"{\"a\":"}]}}]}`,
			want: api.AIResponse{
				FinishReason: "CONTINUATION",
				Text:         `{"a":`,
				Model:        "gemini-4-neon",
				RequestID:    "resp_6",
				Location:     "eu",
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
				Location:    "eu",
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
			got, err := Caller(client, "eu")(ctx, req)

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
			const wantPath = "/v1beta1/projects/test-project/locations/eu/publishers/google/models/gemini-4-neon:generateContent"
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
