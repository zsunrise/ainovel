package bootstrap

import (
	"context"
	"strings"

	"github.com/voocel/agentcore"
	"github.com/voocel/agentcore/llm"
)

// withDefaultReasoning 为未显式设置 Thinking 的调用补上默认推理强度。
// 显式 CallOption（包括 ThinkingOff）优先，避免覆盖摘要压缩等内部低成本调用。
func withDefaultReasoning(model agentcore.ChatModel, effort string) agentcore.ChatModel {
	if model == nil {
		return nil
	}
	level := reasoningLevel(effort)
	if level == "" {
		return model
	}
	return &defaultReasoningModel{inner: model, level: level}
}

type defaultReasoningModel struct {
	inner agentcore.ChatModel
	level agentcore.ThinkingLevel
}

func (m *defaultReasoningModel) Generate(ctx context.Context, messages []agentcore.Message, tools []agentcore.ToolSpec, opts ...agentcore.CallOption) (*agentcore.LLMResponse, error) {
	return m.inner.Generate(ctx, messages, tools, m.withDefault(opts)...)
}

func (m *defaultReasoningModel) GenerateStream(ctx context.Context, messages []agentcore.Message, tools []agentcore.ToolSpec, opts ...agentcore.CallOption) (<-chan agentcore.StreamEvent, error) {
	return m.inner.GenerateStream(ctx, messages, tools, m.withDefault(opts)...)
}

func (m *defaultReasoningModel) SupportsTools() bool {
	return m.inner != nil && m.inner.SupportsTools()
}

func (m *defaultReasoningModel) ProviderName() string {
	if p, ok := m.inner.(agentcore.ProviderNamer); ok {
		return p.ProviderName()
	}
	return ""
}

func (m *defaultReasoningModel) Info() llm.ModelInfo {
	if info, ok := m.inner.(interface{ Info() llm.ModelInfo }); ok {
		return info.Info()
	}
	return llm.ModelInfo{}
}

func (m *defaultReasoningModel) withDefault(opts []agentcore.CallOption) []agentcore.CallOption {
	if m.level == "" {
		return opts
	}
	if agentcore.ResolveCallConfig(opts).ThinkingLevel != "" {
		return opts
	}
	next := append([]agentcore.CallOption(nil), opts...)
	next = append(next, agentcore.WithThinking(m.level))
	return next
}

func reasoningLevel(effort string) agentcore.ThinkingLevel {
	switch strings.ToLower(strings.TrimSpace(effort)) {
	case "off", "none":
		return agentcore.ThinkingOff
	case "low":
		return agentcore.ThinkingLow
	case "medium":
		return agentcore.ThinkingMedium
	case "high":
		return agentcore.ThinkingHigh
	case "xhigh":
		return agentcore.ThinkingXHigh
	default:
		return ""
	}
}
