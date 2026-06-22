package bootstrap

import (
	"context"
	"testing"

	"github.com/voocel/litellm"
)

type fakeResponsesClient struct {
	req *litellm.OpenAIResponsesRequest
}

func (f *fakeResponsesClient) ProviderName() string { return "openai" }

func (f *fakeResponsesClient) Responses(_ context.Context, req *litellm.OpenAIResponsesRequest) (*litellm.Response, error) {
	f.req = req
	return &litellm.Response{
		Content:      "ok",
		Model:        req.Model,
		Provider:     "openai",
		FinishReason: litellm.FinishReasonStop,
		Usage: litellm.Usage{
			PromptTokens:     11,
			CompletionTokens: 7,
			TotalTokens:      18,
		},
	}, nil
}

func (f *fakeResponsesClient) ResponsesStream(context.Context, *litellm.OpenAIResponsesRequest) (litellm.StreamReader, error) {
	return nil, nil
}

func TestProviderTypeRecognizesOpenAIResponses(t *testing.T) {
	got, err := (ProviderConfig{}).ProviderType("openai-responses")
	if err != nil {
		t.Fatalf("ProviderType returned error: %v", err)
	}
	if got != "openai-responses" {
		t.Fatalf("ProviderType = %q, want openai-responses", got)
	}
}

func TestOpenAIResponsesProviderMapsChatRequest(t *testing.T) {
	client := &fakeResponsesClient{}
	provider := newOpenAIResponsesProvider(client)
	maxTokens := 123
	temperature := 0.7
	topP := 0.9
	strict := false

	resp, err := provider.Chat(context.Background(), &litellm.Request{
		Model: "gpt-5.1",
		Messages: []litellm.Message{
			{Role: "system", Content: "system prompt"},
			{Role: "user", Content: "hello"},
		},
		MaxTokens:   &maxTokens,
		Temperature: &temperature,
		TopP:        &topP,
		APIKey:      "sk-request",
		ToolChoice:  "required",
		Tools: []litellm.Tool{{
			Type: "function",
			Function: litellm.FunctionDef{
				Name:        "save",
				Description: "save data",
				Parameters:  map[string]any{"type": "object"},
				Strict:      &strict,
			},
		}},
		ResponseFormat: &litellm.ResponseFormat{Type: litellm.ResponseFormatJSONObject},
		Thinking:       litellm.NewThinkingWithLevel("high"),
		Extra:          map[string]any{"session_id": "run-1", "cache_retention": "24h"},
	})
	if err != nil {
		t.Fatalf("Chat returned error: %v", err)
	}
	if resp == nil || resp.Content != "ok" {
		t.Fatalf("response = %#v, want content ok", resp)
	}

	req := client.req
	if req == nil {
		t.Fatal("Responses was not called")
	}
	if req.Model != "gpt-5.1" {
		t.Fatalf("Model = %q", req.Model)
	}
	if req.MaxOutputTokens == nil || *req.MaxOutputTokens != maxTokens {
		t.Fatalf("MaxOutputTokens = %v, want %d", req.MaxOutputTokens, maxTokens)
	}
	if req.Temperature == nil || *req.Temperature != temperature {
		t.Fatalf("Temperature = %v, want %v", req.Temperature, temperature)
	}
	if req.TopP == nil || *req.TopP != topP {
		t.Fatalf("TopP = %v, want %v", req.TopP, topP)
	}
	if req.APIKey != "sk-request" {
		t.Fatalf("APIKey = %q", req.APIKey)
	}
	if req.ToolChoice != "required" {
		t.Fatalf("ToolChoice = %#v", req.ToolChoice)
	}
	if len(req.Tools) != 1 || req.Tools[0].Function.Name != "save" {
		t.Fatalf("Tools = %#v", req.Tools)
	}
	if req.ResponseFormat == nil || req.ResponseFormat.Type != litellm.ResponseFormatJSONObject {
		t.Fatalf("ResponseFormat = %#v", req.ResponseFormat)
	}
	if req.Thinking == nil || req.Thinking.Level != "high" {
		t.Fatalf("Thinking = %#v", req.Thinking)
	}
	if req.PromptCacheKey != "run-1" {
		t.Fatalf("PromptCacheKey = %q", req.PromptCacheKey)
	}
	if req.PromptCacheRetention != "24h" {
		t.Fatalf("PromptCacheRetention = %q", req.PromptCacheRetention)
	}
}

func TestOpenAIResponsesProviderDefaultsNilToolStrictToFalse(t *testing.T) {
	client := &fakeResponsesClient{}
	provider := newOpenAIResponsesProvider(client)

	_, err := provider.Chat(context.Background(), &litellm.Request{
		Model:    "gpt-5.1",
		Messages: []litellm.Message{{Role: "user", Content: "hello"}},
		Tools: []litellm.Tool{{
			Type: "function",
			Function: litellm.FunctionDef{
				Name:       "read",
				Parameters: map[string]any{"type": "object"},
			},
		}},
	})
	if err != nil {
		t.Fatalf("Chat returned error: %v", err)
	}
	if len(client.req.Tools) != 1 {
		t.Fatalf("Tools = %#v", client.req.Tools)
	}
	if client.req.Tools[0].Function.Strict == nil || *client.req.Tools[0].Function.Strict {
		t.Fatalf("Strict = %v, want explicit false", client.req.Tools[0].Function.Strict)
	}
}
