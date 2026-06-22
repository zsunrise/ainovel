package bootstrap

import (
	"context"
	"testing"

	"github.com/voocel/agentcore"
	"github.com/voocel/agentcore/llm"
)

type recordingModel struct {
	last agentcore.CallConfig
}

func (m *recordingModel) Generate(_ context.Context, _ []agentcore.Message, _ []agentcore.ToolSpec, opts ...agentcore.CallOption) (*agentcore.LLMResponse, error) {
	m.last = agentcore.ResolveCallConfig(opts)
	return &agentcore.LLMResponse{
		Message: agentcore.Message{
			Role:    agentcore.RoleAssistant,
			Content: []agentcore.ContentBlock{agentcore.TextBlock("ok")},
		},
	}, nil
}

func (m *recordingModel) GenerateStream(_ context.Context, _ []agentcore.Message, _ []agentcore.ToolSpec, opts ...agentcore.CallOption) (<-chan agentcore.StreamEvent, error) {
	m.last = agentcore.ResolveCallConfig(opts)
	out := make(chan agentcore.StreamEvent, 1)
	close(out)
	return out, nil
}

func (m *recordingModel) SupportsTools() bool { return true }

func TestDefaultReasoningModelInjectsEffort(t *testing.T) {
	base := &recordingModel{}
	model := withDefaultReasoning(base, "high")

	_, err := model.Generate(context.Background(), nil, nil)
	if err != nil {
		t.Fatalf("Generate returned error: %v", err)
	}
	if base.last.ThinkingLevel != agentcore.ThinkingHigh {
		t.Fatalf("ThinkingLevel = %q, want high", base.last.ThinkingLevel)
	}
}

func TestDefaultReasoningModelRespectsExplicitThinking(t *testing.T) {
	base := &recordingModel{}
	model := withDefaultReasoning(base, "high")

	_, err := model.Generate(context.Background(), nil, nil, agentcore.WithThinking(agentcore.ThinkingLow))
	if err != nil {
		t.Fatalf("Generate returned error: %v", err)
	}
	if base.last.ThinkingLevel != agentcore.ThinkingLow {
		t.Fatalf("ThinkingLevel = %q, want explicit low", base.last.ThinkingLevel)
	}
}

func TestDefaultReasoningModelKeepsInfo(t *testing.T) {
	base := NewSwappableModel("openai-responses", "openai-responses", "gpt-5.1", &recordingModel{})
	model := withDefaultReasoning(base, "high")
	info, ok := model.(interface{ Info() llm.ModelInfo })
	if !ok {
		t.Fatal("wrapped model should expose Info")
	}
	if got := info.Info(); got.Provider != "openai-responses" || got.Name != "gpt-5.1" {
		t.Fatalf("Info = %+v", got)
	}
}

func TestReasoningEffortForOpenAIResponsesDefaultsHigh(t *testing.T) {
	cfg := Config{
		Provider:  "openai-responses",
		ModelName: "gpt-5.1",
		Providers: map[string]ProviderConfig{
			"openai-responses": {},
		},
	}

	if got := cfg.reasoningEffortFor("openai-responses", nil); got != "high" {
		t.Fatalf("reasoningEffortFor = %q, want high", got)
	}
}
