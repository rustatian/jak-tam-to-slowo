package api

import "fmt"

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
