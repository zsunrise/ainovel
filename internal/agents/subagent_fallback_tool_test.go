package agents

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/voocel/agentcore"
	"github.com/voocel/ainovel-cli/internal/domain"
	"github.com/voocel/ainovel-cli/internal/store"
)

func TestSubagentFallbackToolExpandsArcAfterStopGuardFailure(t *testing.T) {
	st := store.NewStore(t.TempDir())
	if err := st.Init(); err != nil {
		t.Fatalf("Init: %v", err)
	}
	if err := st.Progress.Save(&domain.Progress{
		Phase:             domain.PhaseWriting,
		Flow:              domain.FlowWriting,
		Layered:           true,
		CompletedChapters: []int{1},
		TotalChapters:     3,
	}); err != nil {
		t.Fatalf("save progress: %v", err)
	}
	if err := st.Outline.SaveLayeredOutline([]domain.VolumeOutline{{
		Index: 1,
		Title: "卷一",
		Theme: "主题",
		Arcs: []domain.ArcOutline{
			{
				Index: 1,
				Title: "已展开",
				Goal:  "完成开局",
				Chapters: []domain.OutlineEntry{{
					Title:     "旧章",
					CoreEvent: "旧事件",
					Hook:      "旧钩子",
				}},
			},
			{
				Index:             2,
				Title:             "待展开",
				Goal:              "夺回关键线索",
				EstimatedChapters: 2,
			},
		},
	}}); err != nil {
		t.Fatalf("SaveLayeredOutline: %v", err)
	}

	tool := newSubagentFallbackTool(
		failingSubagentTool{err: errors.New(`agent "architect_long" failed: stop guard escalated: run terminated (turns=5 tools=1)`)},
		st,
		staticArcModel{output: `[
			{"title":"线索现形","core_event":"主角发现关键线索的第一层代价。","hook":"敌人提前抵达。","scenes":["调查","反制"]},
			{"title":"反夺","core_event":"主角以代价夺回线索并暴露更深危机。","hook":"线索指向下一处险地。","scenes":["交锋","脱身"]}
		]`},
		"architect prompt",
	)

	args := json.RawMessage(`{"agent":"architect_long","task":"展开第 1 卷第 2 弧：先调用 novel_context，然后必须调用 save_foundation，参数 type=expand_arc, volume=1, arc=2, content=<章节数组>。"}`)
	out, err := tool.Execute(context.Background(), args)
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}

	var result map[string]any
	if err := json.Unmarshal(out, &result); err != nil {
		t.Fatalf("decode result: %v", err)
	}
	if result["fallback"] != true {
		t.Fatalf("fallback = %#v, want true; result=%s", result["fallback"], out)
	}

	volumes, err := st.Outline.LoadLayeredOutline()
	if err != nil {
		t.Fatalf("LoadLayeredOutline: %v", err)
	}
	chapters := volumes[0].Arcs[1].Chapters
	if len(chapters) != 2 {
		t.Fatalf("chapters len = %d, want 2", len(chapters))
	}
	if chapters[0].Title != "线索现形" || chapters[1].Title != "反夺" {
		t.Fatalf("chapters = %+v", chapters)
	}

	flat, err := st.Outline.LoadOutline()
	if err != nil {
		t.Fatalf("LoadOutline: %v", err)
	}
	if len(flat) != 3 {
		t.Fatalf("flat outline len = %d, want 3", len(flat))
	}
	progress, err := st.Progress.Load()
	if err != nil {
		t.Fatalf("Load progress: %v", err)
	}
	if progress.TotalChapters != 3 {
		t.Fatalf("TotalChapters = %d, want 3", progress.TotalChapters)
	}
	if cp := st.Checkpoints.LatestByStep(domain.ArcScope(1, 2), "expand_arc"); cp == nil {
		t.Fatal("expected expand_arc checkpoint")
	}
}

func TestSubagentFallbackToolCommitsCheckedWriterDraftAfterStopGuardFailure(t *testing.T) {
	st := store.NewStore(t.TempDir())
	if err := st.Init(); err != nil {
		t.Fatalf("Init: %v", err)
	}
	if err := st.Progress.Save(&domain.Progress{
		Phase:             domain.PhaseWriting,
		Flow:              domain.FlowWriting,
		CurrentChapter:    5,
		InProgressChapter: 5,
		CompletedChapters: []int{1, 2, 3, 4},
		TotalChapters:     8,
	}); err != nil {
		t.Fatalf("save progress: %v", err)
	}
	if err := st.Characters.Save([]domain.Character{
		{Name: "林砚", Role: "主角"},
		{Name: "沈玦", Role: "对手"},
	}); err != nil {
		t.Fatalf("save characters: %v", err)
	}
	draft := "林砚把空白待载衣送进主库试钉阵。\n\n沈玦收到样衣后意识到风险已经逼近。"
	if err := st.Drafts.SaveDraft(5, draft); err != nil {
		t.Fatalf("save draft: %v", err)
	}
	if _, err := st.Checkpoints.AppendArtifact(domain.ChapterScope(5), "draft", "drafts/05.draft.md"); err != nil {
		t.Fatalf("draft checkpoint: %v", err)
	}
	if _, err := st.Checkpoints.AppendArtifact(domain.ChapterScope(5), "consistency_check", "drafts/05.draft.md"); err != nil {
		t.Fatalf("consistency checkpoint: %v", err)
	}

	tool := newSubagentFallbackTool(
		failingSubagentTool{err: errors.New(`agent "writer" failed: stop guard escalated: run terminated (turns=10 tools=7)`)},
		st,
		nil,
		"",
	)

	args := json.RawMessage(`{"agent":"writer","task":"基于候选稿修订并提交第 5 章。必须 commit_chapter。"}`)
	out, err := tool.Execute(context.Background(), args)
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}

	var result map[string]any
	if err := json.Unmarshal(out, &result); err != nil {
		t.Fatalf("decode result: %v", err)
	}
	if result["fallback"] != true {
		t.Fatalf("fallback = %#v, want true; result=%s", result["fallback"], out)
	}
	if result["fallback_type"] != "writer_commit" {
		t.Fatalf("fallback_type = %#v, want writer_commit", result["fallback_type"])
	}
	if cp := st.Checkpoints.LatestByStep(domain.ChapterScope(5), "commit"); cp == nil {
		t.Fatal("expected commit checkpoint")
	}
	progress, err := st.Progress.Load()
	if err != nil {
		t.Fatalf("Load progress: %v", err)
	}
	if progress.CurrentChapter != 6 || progress.InProgressChapter != 0 {
		t.Fatalf("progress chapter=%d in_progress=%d, want 6/0", progress.CurrentChapter, progress.InProgressChapter)
	}
	sum, err := st.Summaries.LoadSummary(5)
	if err != nil {
		t.Fatalf("LoadSummary: %v", err)
	}
	if sum == nil || len(sum.Characters) != 2 || len(sum.KeyEvents) == 0 {
		t.Fatalf("summary = %+v, want fallback metadata with characters and events", sum)
	}
}

type failingSubagentTool struct {
	err error
}

func (t failingSubagentTool) Name() string        { return "subagent" }
func (t failingSubagentTool) Description() string { return "subagent" }
func (t failingSubagentTool) Schema() map[string]any {
	return map[string]any{}
}
func (t failingSubagentTool) Execute(context.Context, json.RawMessage) (json.RawMessage, error) {
	return nil, t.err
}

type staticArcModel struct {
	output string
}

func (m staticArcModel) Generate(context.Context, []agentcore.Message, []agentcore.ToolSpec, ...agentcore.CallOption) (*agentcore.LLMResponse, error) {
	return &agentcore.LLMResponse{Message: agentcore.Message{
		Role:    agentcore.RoleAssistant,
		Content: []agentcore.ContentBlock{agentcore.TextBlock(m.output)},
	}}, nil
}
func (m staticArcModel) GenerateStream(context.Context, []agentcore.Message, []agentcore.ToolSpec, ...agentcore.CallOption) (<-chan agentcore.StreamEvent, error) {
	ch := make(chan agentcore.StreamEvent)
	close(ch)
	return ch, nil
}
func (m staticArcModel) SupportsTools() bool { return false }
