package agents

import (
	"context"
	"strings"
	"testing"

	"github.com/voocel/agentcore"
	"github.com/voocel/agentcore/llm"
)

type recordingToolChoiceModel struct {
	last         agentcore.CallConfig
	lastMessages []agentcore.Message
	lastTools    []agentcore.ToolSpec
	provider     string
	providerType string
}

func (m *recordingToolChoiceModel) Generate(_ context.Context, messages []agentcore.Message, tools []agentcore.ToolSpec, opts ...agentcore.CallOption) (*agentcore.LLMResponse, error) {
	m.lastMessages = messages
	m.lastTools = tools
	m.last = agentcore.ResolveCallConfig(opts)
	return &agentcore.LLMResponse{Message: agentcore.Message{Role: agentcore.RoleAssistant}}, nil
}

func (m *recordingToolChoiceModel) GenerateStream(_ context.Context, messages []agentcore.Message, tools []agentcore.ToolSpec, opts ...agentcore.CallOption) (<-chan agentcore.StreamEvent, error) {
	m.lastMessages = messages
	m.lastTools = tools
	m.last = agentcore.ResolveCallConfig(opts)
	out := make(chan agentcore.StreamEvent)
	close(out)
	return out, nil
}

func (m *recordingToolChoiceModel) SupportsTools() bool { return true }
func (m *recordingToolChoiceModel) ProviderName() string {
	return m.provider
}
func (m *recordingToolChoiceModel) ProviderTypeName() string {
	return m.providerType
}
func (m *recordingToolChoiceModel) Info() llm.ModelInfo {
	return llm.ModelInfo{Provider: m.provider, Name: "test-model"}
}

func TestSubagentToolChoiceInjectsRequiredWhenToolsAvailable(t *testing.T) {
	base := &recordingToolChoiceModel{provider: "openai-responses"}
	model := withSubagentToolChoice(base)

	_, err := model.Generate(context.Background(), []agentcore.Message{agentcore.UserMsg("task")}, toolSpecs("novel_context"))
	if err != nil {
		t.Fatalf("Generate returned error: %v", err)
	}
	if base.last.ToolChoice != "required" {
		t.Fatalf("ToolChoice = %#v, want required", base.last.ToolChoice)
	}
}

func TestSubagentToolChoiceRespectsExplicitChoice(t *testing.T) {
	base := &recordingToolChoiceModel{provider: "openai-responses"}
	model := withSubagentToolChoice(base)

	_, err := model.Generate(
		context.Background(),
		[]agentcore.Message{agentcore.UserMsg("task")},
		toolSpecs("novel_context"),
		agentcore.WithToolChoice("auto"),
	)
	if err != nil {
		t.Fatalf("Generate returned error: %v", err)
	}
	if base.last.ToolChoice != "auto" {
		t.Fatalf("ToolChoice = %#v, want explicit auto", base.last.ToolChoice)
	}
}

func TestSubagentToolChoiceSkipsWhenNoTools(t *testing.T) {
	base := &recordingToolChoiceModel{provider: "openai-responses"}
	model := withSubagentToolChoice(base)

	_, err := model.Generate(context.Background(), []agentcore.Message{agentcore.UserMsg("task")}, nil)
	if err != nil {
		t.Fatalf("Generate returned error: %v", err)
	}
	if base.last.ToolChoice != nil {
		t.Fatalf("ToolChoice = %#v, want nil", base.last.ToolChoice)
	}
}

func TestSubagentToolChoiceForcesTerminalToolAfterContextResult(t *testing.T) {
	base := &recordingToolChoiceModel{provider: "openai-responses"}
	model := withSubagentToolChoice(base)
	messages := []agentcore.Message{
		agentcore.UserMsg("先 novel_context，然后必须调用 save_foundation，参数 type=expand_arc。"),
		agentcore.ToolResultMsg("call_context", []byte(`{"ok":true}`), false),
	}

	_, err := model.Generate(context.Background(), messages, toolSpecs("novel_context", "save_foundation"))
	if err != nil {
		t.Fatalf("Generate returned error: %v", err)
	}
	choice, ok := base.last.ToolChoice.(map[string]any)
	if !ok {
		t.Fatalf("ToolChoice = %#v, want map", base.last.ToolChoice)
	}
	if choice["type"] != "function" || choice["name"] != "save_foundation" {
		t.Fatalf("ToolChoice = %#v, want save_foundation function", choice)
	}
	if len(base.lastTools) != 1 || base.lastTools[0].Name != "save_foundation" {
		t.Fatalf("tools = %#v, want only save_foundation", base.lastTools)
	}
	if got := base.lastMessages[len(base.lastMessages)-1].TextContent(); !contains(got, "现在只允许调用 save_foundation") {
		t.Fatalf("last message missing save_foundation enforcement: %q", got)
	}
}

func TestSubagentToolChoiceForcesTerminalToolForCustomResponsesProvider(t *testing.T) {
	base := &recordingToolChoiceModel{provider: "codex", providerType: "openai-responses"}
	model := withSubagentToolChoice(base)
	messages := []agentcore.Message{
		agentcore.UserMsg("first call novel_context, then must call save_foundation with type=expand_arc"),
		agentcore.ToolResultMsg("call_context", []byte(`{"ok":true}`), false),
	}

	_, err := model.Generate(context.Background(), messages, toolSpecs("novel_context", "save_foundation"))
	if err != nil {
		t.Fatalf("Generate returned error: %v", err)
	}
	choice, ok := base.last.ToolChoice.(map[string]any)
	if !ok {
		t.Fatalf("ToolChoice = %#v, want map", base.last.ToolChoice)
	}
	if choice["type"] != "function" || choice["name"] != "save_foundation" {
		t.Fatalf("ToolChoice = %#v, want save_foundation function", choice)
	}
	if len(base.lastTools) != 1 || base.lastTools[0].Name != "save_foundation" {
		t.Fatalf("tools = %#v, want only save_foundation", base.lastTools)
	}
}

func TestSubagentToolChoiceForcesTerminalToolForCustomAnthropicProvider(t *testing.T) {
	base := &recordingToolChoiceModel{provider: "codex", providerType: "anthropic"}
	model := withSubagentToolChoice(base)
	messages := []agentcore.Message{
		agentcore.UserMsg("first call novel_context, then must call save_foundation with type=expand_arc"),
		agentcore.ToolResultMsg("call_context", []byte(`{"ok":true}`), false),
	}

	_, err := model.Generate(context.Background(), messages, toolSpecs("novel_context", "save_foundation"))
	if err != nil {
		t.Fatalf("Generate returned error: %v", err)
	}
	choice, ok := base.last.ToolChoice.(map[string]any)
	if !ok {
		t.Fatalf("ToolChoice = %#v, want map", base.last.ToolChoice)
	}
	if choice["type"] != "tool" || choice["name"] != "save_foundation" {
		t.Fatalf("ToolChoice = %#v, want forced save_foundation tool", choice)
	}
	if len(base.lastTools) != 1 || base.lastTools[0].Name != "save_foundation" {
		t.Fatalf("tools = %#v, want only save_foundation", base.lastTools)
	}
}

func TestSubagentToolChoicePersistsTerminalToolAfterStopGuardHint(t *testing.T) {
	base := &recordingToolChoiceModel{provider: "codex", providerType: "anthropic"}
	model := withSubagentToolChoice(base)
	messages := []agentcore.Message{
		agentcore.UserMsg("first call novel_context, then must call save_foundation with type=expand_arc"),
		agentcore.ToolResultMsg("call_context", []byte(`{"ok":true}`), false),
		agentcore.Message{Role: agentcore.RoleAssistant, StopReason: agentcore.StopReasonStop},
		agentcore.UserMsg("must call save_foundation before ending\n\nterminal_tool=save_foundation"),
	}

	_, err := model.Generate(context.Background(), messages, toolSpecs("novel_context", "save_foundation"))
	if err != nil {
		t.Fatalf("Generate returned error: %v", err)
	}
	choice, ok := base.last.ToolChoice.(map[string]any)
	if !ok {
		t.Fatalf("ToolChoice = %#v, want map", base.last.ToolChoice)
	}
	if choice["type"] != "tool" || choice["name"] != "save_foundation" {
		t.Fatalf("ToolChoice = %#v, want forced save_foundation tool", choice)
	}
	if len(base.lastTools) != 1 || base.lastTools[0].Name != "save_foundation" {
		t.Fatalf("tools = %#v, want only save_foundation", base.lastTools)
	}
}

func TestSubagentToolChoiceDoesNotForceTerminalToolAfterStopGuardHint(t *testing.T) {
	base := &recordingToolChoiceModel{provider: "openai-responses"}
	model := withSubagentToolChoice(base)
	messages := []agentcore.Message{
		agentcore.UserMsg("先 novel_context，然后 save_foundation"),
		agentcore.ToolResultMsg("call_context", []byte(`{"ok":true}`), false),
		agentcore.Message{Role: agentcore.RoleAssistant, Content: []agentcore.ContentBlock{agentcore.TextBlock("done")}},
		agentcore.UserMsg("只调用 novel_context 不算完成，必须调用 save_foundation，参数 type=expand_arc。"),
	}

	_, err := model.Generate(context.Background(), messages, toolSpecs("novel_context", "save_foundation"))
	if err != nil {
		t.Fatalf("Generate returned error: %v", err)
	}
	if base.last.ToolChoice != "required" {
		t.Fatalf("ToolChoice = %#v, want required", base.last.ToolChoice)
	}
	if len(base.lastTools) != 2 {
		t.Fatalf("tools = %#v, want original tools", base.lastTools)
	}
}

func TestSubagentToolChoiceDoesNotForceTerminalToolBeforeAnyToolResult(t *testing.T) {
	base := &recordingToolChoiceModel{provider: "openai-responses"}
	model := withSubagentToolChoice(base)

	_, err := model.Generate(
		context.Background(),
		[]agentcore.Message{agentcore.UserMsg("必须调用 save_foundation，但先 novel_context。")},
		toolSpecs("novel_context", "save_foundation"),
	)
	if err != nil {
		t.Fatalf("Generate returned error: %v", err)
	}
	if base.last.ToolChoice != "required" {
		t.Fatalf("ToolChoice = %#v, want required before any tool result", base.last.ToolChoice)
	}
	if len(base.lastTools) != 2 {
		t.Fatalf("tools = %#v, want original tools before any tool result", base.lastTools)
	}
}

func TestSubagentToolChoiceForcesConsistencyAfterRepeatedDrafts(t *testing.T) {
	base := &recordingToolChoiceModel{provider: "codex", providerType: "anthropic"}
	model := withSubagentToolChoice(base)
	messages := []agentcore.Message{
		agentcore.UserMsg("revise and submit chapter 478"),
		assistantToolCall("draft-1", "draft_chapter"),
		agentcore.ToolResultMsg("draft-1", []byte(`{"written":true,"chapter":478}`), false),
		assistantToolCall("read-1", "read_chapter"),
		agentcore.ToolResultMsg("read-1", []byte(`{"chapter":478}`), false),
		assistantToolCall("draft-2", "draft_chapter"),
		agentcore.ToolResultMsg("draft-2", []byte(`{"written":true,"chapter":478}`), false),
	}

	_, err := model.Generate(context.Background(), messages, toolSpecs("draft_chapter", "read_chapter", "check_consistency", "commit_chapter"))
	if err != nil {
		t.Fatalf("Generate returned error: %v", err)
	}
	choice, ok := base.last.ToolChoice.(map[string]any)
	if !ok {
		t.Fatalf("ToolChoice = %#v, want map", base.last.ToolChoice)
	}
	if choice["type"] != "tool" || choice["name"] != "check_consistency" {
		t.Fatalf("ToolChoice = %#v, want forced check_consistency tool", choice)
	}
	if len(base.lastTools) != 1 || base.lastTools[0].Name != "check_consistency" {
		t.Fatalf("tools = %#v, want only check_consistency", base.lastTools)
	}
}

func TestSubagentToolChoiceForcesDraftAfterCommitPreconditionFailure(t *testing.T) {
	base := &recordingToolChoiceModel{provider: "codex", providerType: "anthropic"}
	model := withSubagentToolChoice(base)
	messages := []agentcore.Message{
		agentcore.UserMsg("polish chapter 493"),
		agentcore.UserMsg("process enforcement: only call commit_chapter"),
		assistantToolCall("commit-1", "commit_chapter"),
		agentcore.ToolResultMsg(
			"commit-1",
			[]byte(`"第 493 章 drafts 与 chapters 内容完全相同，未检测到打磨改动。请先调 draft_chapter(mode=write, chapter=493) 写入打磨后的新正文，再 commit_chapter: tool precondition failed"`),
			true,
		),
	}

	_, err := model.Generate(context.Background(), messages, toolSpecs("draft_chapter", "read_chapter", "check_consistency", "commit_chapter"))
	if err != nil {
		t.Fatalf("Generate returned error: %v", err)
	}
	choice, ok := base.last.ToolChoice.(map[string]any)
	if !ok {
		t.Fatalf("ToolChoice = %#v, want map", base.last.ToolChoice)
	}
	if choice["type"] != "tool" || choice["name"] != "draft_chapter" {
		t.Fatalf("ToolChoice = %#v, want forced draft_chapter tool", choice)
	}
	if len(base.lastTools) != 1 || base.lastTools[0].Name != "draft_chapter" {
		t.Fatalf("tools = %#v, want only draft_chapter", base.lastTools)
	}
}

func toolSpecs(names ...string) []agentcore.ToolSpec {
	out := make([]agentcore.ToolSpec, len(names))
	for i, name := range names {
		out[i] = agentcore.ToolSpec{Name: name}
	}
	return out
}

func assistantToolCall(id, name string) agentcore.Message {
	return agentcore.Message{
		Role: agentcore.RoleAssistant,
		Content: []agentcore.ContentBlock{agentcore.ToolCallBlock(agentcore.ToolCall{
			ID:   id,
			Name: name,
			Args: []byte(`{}`),
		})},
		StopReason: agentcore.StopReasonToolUse,
	}
}

func contains(s, sub string) bool {
	return strings.Contains(s, sub)
}
