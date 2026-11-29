// Package vertex calls the Google Cloud Vertex AI API.
package vertex

import (
	"cmp"
	"context"
	"errors"
	"os"
	"strings"

	"cloud.google.com/go/auth"
	"cloud.google.com/go/auth/credentials/externalaccount"
	"google.golang.org/genai"

	"github.com/rustatian/jak-tam-to-slowo/backend/internal/api"
)

// NewClient builds a Vertex AI client from VERTEX_* environment variables and returns the client and location.
// With VERTEX_WIF_PROVIDER and VERTEX_SERVICE_ACCOUNT it exchanges the AWS Lambda IAM role through Google Cloud
// Workload Identity Federation. Without those two variables it uses Application Default Credentials for local runs.
// https://pkg.go.dev/cloud.google.com/go/auth/credentials/externalaccount
func NewClient(ctx context.Context) (*genai.Client, string, error) {
	project := os.Getenv("VERTEX_PROJECT")
	if project == "" {
		return nil, "", errors.New("VERTEX_PROJECT is required")
	}
	location := cmp.Or(os.Getenv("VERTEX_LOCATION"), "eu")
	provider := os.Getenv("VERTEX_WIF_PROVIDER")
	serviceAccount := os.Getenv("VERTEX_SERVICE_ACCOUNT")
	var creds *auth.Credentials
	if provider != "" || serviceAccount != "" {
		if provider == "" || serviceAccount == "" {
			return nil, "", errors.New("VERTEX_WIF_PROVIDER and VERTEX_SERVICE_ACCOUNT must both be set")
		}
		var err error
		creds, err = externalaccount.NewCredentials(&externalaccount.Options{
			Audience:                       "//iam.googleapis.com/" + provider,
			SubjectTokenType:               "urn:ietf:params:aws:token-type:aws4_request",
			TokenURL:                       "https://sts.googleapis.com/v1/token",
			ServiceAccountImpersonationURL: "https://iamcredentials.googleapis.com/v1/projects/-/serviceAccounts/" + serviceAccount + ":generateAccessToken",
			QuotaProjectID:                 project,
			CredentialSource: &externalaccount.CredentialSource{
				EnvironmentID:               "aws1",
				RegionalCredVerificationURL: "https://sts.{region}.amazonaws.com?Action=GetCallerIdentity&Version=2011-06-15",
			},
			Scopes: []string{"https://www.googleapis.com/auth/cloud-platform"},
		})
		if err != nil {
			return nil, "", err
		}
	}
	client, err := genai.NewClient(ctx, &genai.ClientConfig{
		Backend:     genai.BackendVertexAI,
		Project:     project,
		Location:    location,
		Credentials: creds,
	})
	if err != nil {
		return nil, "", err
	}
	return client, location, nil
}

// Caller returns the AI call function for api.Server.
// https://pkg.go.dev/google.golang.org/genai
func Caller(client *genai.Client, location string) func(context.Context, api.AIRequest) (api.AIResponse, error) {
	return func(ctx context.Context, req api.AIRequest) (api.AIResponse, error) {
		res, err := client.Models.GenerateContent(ctx, req.Model, genai.Text(req.Input), &genai.GenerateContentConfig{
			SystemInstruction:  &genai.Content{Parts: []*genai.Part{genai.NewPartFromText(req.System)}},
			MaxOutputTokens:    req.MaxTokens,
			ResponseMIMEType:   "application/json",
			ResponseJsonSchema: req.Schema,
			ThinkingConfig: &genai.ThinkingConfig{
				IncludeThoughts: false,
				ThinkingLevel:   genai.ThinkingLevel(req.Effort),
			},
			AutomaticContinuation: genai.Ptr(false),
		})
		// The text of the SDK error includes the response message, so only its status code and status go back.
		if apiErr, ok := errors.AsType[genai.APIError](err); ok {
			return api.AIResponse{}, &api.AIError{Status: apiErr.Code, Type: apiErr.Status}
		}
		if err != nil {
			return api.AIResponse{}, err
		}

		resp := api.AIResponse{
			Model:     cmp.Or(res.ModelVersion, req.Model),
			RequestID: res.ResponseID,
			Location:  location,
		}
		if res.PromptFeedback != nil && res.PromptFeedback.BlockReason != "" && res.PromptFeedback.BlockReason != genai.BlockedReasonUnspecified {
			resp.BlockedReason = string(res.PromptFeedback.BlockReason)
		}
		if len(res.Candidates) > 0 {
			cand := res.Candidates[0]
			if cand.FinishReason != "" && cand.FinishReason != genai.FinishReasonUnspecified {
				resp.FinishReason = string(cand.FinishReason)
			}
			if cand.Content != nil {
				var text strings.Builder
				for _, part := range cand.Content.Parts {
					if !part.Thought && part.Text != "" {
						text.WriteString(part.Text)
					}
				}
				resp.Text = text.String()
			}
		}
		if u := res.UsageMetadata; u != nil {
			resp.Usage = api.AIUsage{
				Input:    u.PromptTokenCount,
				Cached:   u.CachedContentTokenCount,
				Output:   u.CandidatesTokenCount,
				Thoughts: u.ThoughtsTokenCount,
			}
		}
		return resp, nil
	}
}
