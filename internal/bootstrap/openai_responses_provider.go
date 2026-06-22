package bootstrap

import (
	"context"
	"fmt"
	"strings"

	"github.com/voocel/litellm"
)

const providerTypeOpenAIResponses = "openai-responses"

type responsesAPIClient interface {
	Responses(context.Context, *litellm.OpenAIResponsesRequest) (*litellm.Response, error)
	ResponsesStream(context.Context, *litellm.OpenAIResponsesRequest) (litellm.StreamReader, error)
}

type openAIResponsesProvider struct {
	client responsesAPIClient
}

func newOpenAIResponsesProvider(client responsesAPIClient) *openAIResponsesProvider {
	return &openAIResponsesProvider{client: client}
}

func (p *openAIResponsesProvider) Name() string { return providerTypeOpenAIResponses }

func (p *openAIResponsesProvider) Validate() error {
	if p == nil || p.client == nil {
		return fmt.Errorf("%s: responses client is required", providerTypeOpenAIResponses)
	}
	return nil
}

// Chat 将 agentcore/llm 已生成的通用 litellm.Request 转发到 OpenAI Responses API。
func (p *openAIResponsesProvider) Chat(ctx context.Context, req *litellm.Request) (*litellm.Response, error) {
	if err := p.Validate(); err != nil {
		return nil, err
	}
	return p.client.Responses(ctx, responsesRequestFromChat(req))
}

// Stream 复用 litellm 的 ResponsesStream reader，让上层继续收到标准 stream chunk。
func (p *openAIResponsesProvider) Stream(ctx context.Context, req *litellm.Request) (litellm.StreamReader, error) {
	if err := p.Validate(); err != nil {
		return nil, err
	}
	return p.client.ResponsesStream(ctx, responsesRequestFromChat(req))
}

func responsesRequestFromChat(req *litellm.Request) *litellm.OpenAIResponsesRequest {
	if req == nil {
		return &litellm.OpenAIResponsesRequest{}
	}
	out := &litellm.OpenAIResponsesRequest{
		Model:           req.Model,
		Messages:        req.Messages,
		MaxOutputTokens: req.MaxTokens,
		Temperature:     req.Temperature,
		TopP:            req.TopP,
		Tools:           responsesTools(req.Tools),
		ToolChoice:      req.ToolChoice,
		ResponseFormat:  req.ResponseFormat,
		Thinking:        req.Thinking,
		APIKey:          req.APIKey,
	}
	applyResponsesExtras(out, req.Extra)
	return out
}

func responsesTools(tools []litellm.Tool) []litellm.Tool {
	if len(tools) == 0 {
		return nil
	}
	out := make([]litellm.Tool, len(tools))
	for i, tool := range tools {
		out[i] = tool
		if out[i].Type == "function" && out[i].Function.Strict == nil {
			strict := false
			out[i].Function.Strict = &strict
		}
	}
	return out
}

func applyResponsesExtras(out *litellm.OpenAIResponsesRequest, extra map[string]any) {
	if out == nil || len(extra) == 0 {
		return
	}
	out.PromptCacheKey = stringExtra(extra, "prompt_cache_key", stringExtra(extra, "session_id", ""))
	out.PromptCacheRetention = stringExtra(extra, "prompt_cache_retention", stringExtra(extra, "cache_retention", ""))
	out.TextVerbosity = stringExtra(extra, "text_verbosity", "")
	out.Truncation = stringExtra(extra, "truncation", "")
	out.ServiceTier = stringExtra(extra, "service_tier", "")
	out.SafetyIdentifier = stringExtra(extra, "safety_identifier", "")
	out.Include = stringSliceExtra(extra, "include")
	out.ReasoningEffort = stringExtra(extra, "reasoning_effort", "")
	out.ReasoningSummary = stringExtra(extra, "reasoning_summary", "")
	out.MaxToolCalls = intPtrExtra(extra, "max_tool_calls")
	out.ParallelToolCalls = boolPtrExtra(extra, "parallel_tool_calls")
	out.Store = boolPtrExtra(extra, "store")
	out.Background = boolPtrExtra(extra, "background")
}

func stringExtra(extra map[string]any, key, fallback string) string {
	v, ok := extra[key]
	if !ok {
		return fallback
	}
	s, ok := v.(string)
	if !ok {
		return fallback
	}
	if strings.TrimSpace(s) == "" {
		return fallback
	}
	return s
}

func stringSliceExtra(extra map[string]any, key string) []string {
	v, ok := extra[key]
	if !ok {
		return nil
	}
	switch items := v.(type) {
	case []string:
		return append([]string(nil), items...)
	case []any:
		return stringsFromAny(items)
	default:
		return nil
	}
}

func stringsFromAny(items []any) []string {
	out := make([]string, 0, len(items))
	for _, item := range items {
		if s, ok := item.(string); ok && strings.TrimSpace(s) != "" {
			out = append(out, s)
		}
	}
	return out
}

func intPtrExtra(extra map[string]any, key string) *int {
	v, ok := extra[key]
	if !ok {
		return nil
	}
	switch n := v.(type) {
	case int:
		return &n
	case float64:
		i := int(n)
		return &i
	default:
		return nil
	}
}

func boolPtrExtra(extra map[string]any, key string) *bool {
	v, ok := extra[key]
	if !ok {
		return nil
	}
	b, ok := v.(bool)
	if !ok {
		return nil
	}
	return &b
}
