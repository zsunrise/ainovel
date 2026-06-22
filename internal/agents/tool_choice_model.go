package agents

import (
	"context"
	"log/slog"
	"strings"

	"github.com/voocel/agentcore"
	"github.com/voocel/agentcore/llm"
)

var terminalToolPriority = []string{
	"commit_chapter",
	"save_foundation",
	"save_review",
	"save_arc_summary",
	"save_volume_summary",
}

// withSubagentToolChoice makes work agents keep using tools instead of ending
// after reading context. It leaves explicit per-call tool_choice untouched.
func withSubagentToolChoice(model agentcore.ChatModel) agentcore.ChatModel {
	if model == nil {
		return nil
	}
	return &subagentToolChoiceModel{inner: model}
}

type subagentToolChoiceModel struct {
	inner agentcore.ChatModel
}

func (m *subagentToolChoiceModel) Generate(ctx context.Context, messages []agentcore.Message, tools []agentcore.ToolSpec, opts ...agentcore.CallOption) (*agentcore.LLMResponse, error) {
	messages, tools, opts = m.prepare(messages, tools, opts)
	return m.inner.Generate(ctx, messages, tools, opts...)
}

func (m *subagentToolChoiceModel) GenerateStream(ctx context.Context, messages []agentcore.Message, tools []agentcore.ToolSpec, opts ...agentcore.CallOption) (<-chan agentcore.StreamEvent, error) {
	messages, tools, opts = m.prepare(messages, tools, opts)
	return m.inner.GenerateStream(ctx, messages, tools, opts...)
}

func (m *subagentToolChoiceModel) SupportsTools() bool {
	return m.inner != nil && m.inner.SupportsTools()
}

func (m *subagentToolChoiceModel) ProviderName() string {
	if p, ok := m.inner.(agentcore.ProviderNamer); ok {
		return p.ProviderName()
	}
	return ""
}

func (m *subagentToolChoiceModel) ProviderTypeName() string {
	if p, ok := m.inner.(interface{ ProviderTypeName() string }); ok {
		return p.ProviderTypeName()
	}
	return ""
}

func (m *subagentToolChoiceModel) Info() llm.ModelInfo {
	if info, ok := m.inner.(interface{ Info() llm.ModelInfo }); ok {
		return info.Info()
	}
	return llm.ModelInfo{}
}

func (m *subagentToolChoiceModel) prepare(messages []agentcore.Message, tools []agentcore.ToolSpec, opts []agentcore.CallOption) ([]agentcore.Message, []agentcore.ToolSpec, []agentcore.CallOption) {
	if len(tools) == 0 || agentcore.ResolveCallConfig(opts).ToolChoice != nil {
		return messages, tools, opts
	}
	provider := m.ProviderName()
	providerType := m.ProviderTypeName()
	terminalTool := recoveryToolHint(messages, tools)
	if terminalTool == "" {
		terminalTool = terminalToolHint(messages, tools)
	}
	if terminalTool == "" {
		terminalTool = workflowToolHint(messages, tools)
	}
	choice := subagentToolChoice(terminalTool, provider, providerType)
	if terminalTool != "" {
		tools = filterToolSpecs(tools, terminalTool)
		messages = appendToolEnforcementMessage(messages, terminalTool)
	}
	next := append([]agentcore.CallOption(nil), opts...)
	next = append(next, agentcore.WithToolChoice(choice))
	slog.Debug("subagent tool_choice enforced",
		"module", "agent.tool_choice", "provider", provider, "provider_type", providerType,
		"choice", choice, "terminal_tool", terminalTool, "tool_count", len(tools))
	return messages, tools, next
}

func subagentToolChoice(terminalTool, provider, providerType string) any {
	if terminalTool != "" {
		if choice, ok := forcedToolChoice(terminalTool, provider, providerType); ok {
			return choice
		}
	}
	return "required"
}

// forcedToolChoice maps the same terminal-tool intent to each provider's native
// force-tool shape. Anthropic needs the named-tool form here: some compatible
// endpoints accept "any" but still allow an empty stop when only one tool remains.
func forcedToolChoice(toolName, provider, providerType string) (any, bool) {
	for _, name := range []string{providerType, provider} {
		switch {
		case strings.EqualFold(name, "openai-responses"),
			strings.EqualFold(name, "gemini"):
			return map[string]any{"type": "function", "name": toolName}, true
		case strings.EqualFold(name, "anthropic"):
			return map[string]any{"type": "tool", "name": toolName}, true
		}
	}
	return nil, false
}

func terminalToolHint(messages []agentcore.Message, tools []agentcore.ToolSpec) string {
	lastUser := lastUserMessage(messages)
	if lastUser.index < 0 {
		return ""
	}
	text := lastUser.text
	for _, name := range terminalToolPriority {
		if strings.Contains(text, name) && hasTool(tools, name) {
			if hasLaterToolResult(messages, lastUser.index) ||
				hasTerminalToolMarker(text, name) && hasEarlierToolResult(messages, lastUser.index) {
				return name
			}
		}
	}
	return ""
}

func recoveryToolHint(messages []agentcore.Message, tools []agentcore.ToolSpec) string {
	if hasTool(tools, "draft_chapter") && failedCommitRequiresDraft(messages) {
		return "draft_chapter"
	}
	return ""
}

func workflowToolHint(messages []agentcore.Message, tools []agentcore.ToolSpec) string {
	if !hasTool(tools, "check_consistency") {
		return ""
	}
	if successfulDraftsSinceLastCheckOrCommit(messages) >= 2 {
		return "check_consistency"
	}
	return ""
}

func successfulDraftsSinceLastCheckOrCommit(messages []agentcore.Message) int {
	callNames := make(map[string]string)
	drafts := 0
	for _, msg := range messages {
		switch msg.Role {
		case agentcore.RoleAssistant:
			for _, call := range msg.ToolCalls() {
				if call.ID != "" {
					callNames[call.ID] = call.Name
				}
			}
		case agentcore.RoleTool:
			if toolResultIsError(msg) {
				continue
			}
			id, _ := msg.Metadata["tool_call_id"].(string)
			switch callNames[id] {
			case "draft_chapter":
				drafts++
			case "check_consistency", "commit_chapter":
				drafts = 0
			}
		}
	}
	return drafts
}

func failedCommitRequiresDraft(messages []agentcore.Message) bool {
	callNames := make(map[string]string)
	needsDraft := false
	for _, msg := range messages {
		switch msg.Role {
		case agentcore.RoleAssistant:
			for _, call := range msg.ToolCalls() {
				if call.ID != "" {
					callNames[call.ID] = call.Name
				}
			}
		case agentcore.RoleTool:
			id, _ := msg.Metadata["tool_call_id"].(string)
			switch callNames[id] {
			case "commit_chapter":
				if toolResultIsError(msg) && toolResultRequestsDraft(msg) {
					needsDraft = true
					continue
				}
				if !toolResultIsError(msg) {
					needsDraft = false
				}
			case "draft_chapter", "edit_chapter":
				if !toolResultIsError(msg) {
					needsDraft = false
				}
			}
		}
	}
	return needsDraft
}

func toolResultRequestsDraft(msg agentcore.Message) bool {
	text := msg.TextContent()
	return strings.Contains(text, "draft_chapter") && strings.Contains(text, "precondition failed")
}

func toolResultIsError(msg agentcore.Message) bool {
	isError, _ := msg.Metadata["is_error"].(bool)
	return isError
}

type indexedText struct {
	index int
	text  string
}

func lastUserMessage(messages []agentcore.Message) indexedText {
	for i := len(messages) - 1; i >= 0; i-- {
		if messages[i].Role == agentcore.RoleUser {
			return indexedText{index: i, text: messages[i].TextContent()}
		}
	}
	return indexedText{index: -1}
}

func hasLaterToolResult(messages []agentcore.Message, after int) bool {
	for i := after + 1; i < len(messages); i++ {
		if messages[i].Role == agentcore.RoleTool {
			return true
		}
	}
	return false
}

func hasEarlierToolResult(messages []agentcore.Message, before int) bool {
	for i := before - 1; i >= 0; i-- {
		if messages[i].Role == agentcore.RoleTool {
			return true
		}
	}
	return false
}

func hasTerminalToolMarker(text, name string) bool {
	return strings.Contains(text, "terminal_tool="+name)
}

func hasTool(tools []agentcore.ToolSpec, name string) bool {
	for _, tool := range tools {
		if tool.Name == name {
			return true
		}
	}
	return false
}

func filterToolSpecs(tools []agentcore.ToolSpec, name string) []agentcore.ToolSpec {
	for _, tool := range tools {
		if tool.Name == name {
			return []agentcore.ToolSpec{tool}
		}
	}
	return tools
}

func appendToolEnforcementMessage(messages []agentcore.Message, name string) []agentcore.Message {
	next := append([]agentcore.Message(nil), messages...)
	next = append(next, agentcore.UserMsg(
		"流程强制：你已经获取过上下文。现在只允许调用 "+name+
			" 完成本任务，不要调用 novel_context，不要输出文字，不要结束对话。",
	))
	return next
}
