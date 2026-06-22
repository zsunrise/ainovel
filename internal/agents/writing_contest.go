package agents

import (
	"fmt"
	"strings"

	"github.com/voocel/agentcore"
	"github.com/voocel/agentcore/subagent"
	"github.com/voocel/ainovel-cli/internal/bootstrap"
)

type writingContestDeps struct {
	Config               bootstrap.Config
	WriterModel          agentcore.ChatModel
	EditorModel          agentcore.ChatModel
	CandidateWriterTools []agentcore.Tool
	DraftReviewerTools   []agentcore.Tool
	WriterContextFactory func(agentcore.ChatModel) agentcore.ContextManager
	OnMessage            func(agentName, task string, msg agentcore.AgentMessage)
}

func buildWritingContestSubagents(deps writingContestDeps) []subagent.Config {
	if !deps.Config.WritingContest.Enabled {
		return nil
	}
	var configs []subagent.Config
	for _, writer := range deps.Config.WritingContest.Writers {
		name := "writer_candidate_" + writer.ID
		display := writer.Name
		if display == "" {
			display = writer.ID
		}
		configs = append(configs, subagent.Config{
			Name:                  name,
			Description:           fmt.Sprintf("候选写手：%s", display),
			Model:                 deps.WriterModel,
			SystemPrompt:          candidateWriterPrompt(writer.ID, display, writer.Persona),
			Tools:                 deps.CandidateWriterTools,
			MaxTurns:              12,
			MaxRetries:            subagentMaxRetries,
			ToolsAreIdempotent:    true,
			StopAfterTools:        []string{"draft_candidate_chapter"},
			OnMessage:             deps.OnMessage,
			ContextManagerFactory: deps.WriterContextFactory,
		})
	}
	configs = append(configs, subagent.Config{
		Name:               "draft_reviewer",
		Description:        "候选稿评审：比较多个候选章节并选择优胜稿",
		Model:              deps.EditorModel,
		SystemPrompt:       draftReviewerPrompt(deps.Config.WritingContest.ReviewerPersona),
		Tools:              deps.DraftReviewerTools,
		MaxTurns:           12,
		MaxRetries:         subagentMaxRetries,
		ToolsAreIdempotent: true,
		StopAfterTools:     []string{"select_candidate_draft"},
		OnMessage:          deps.OnMessage,
	})
	return configs
}

func candidateWriterPrompt(writerID, display, persona string) string {
	var b strings.Builder
	b.WriteString("你是并行候选小说写手，只负责为同一章节提交一份独立候选稿。\n\n")
	b.WriteString("## 身份\n")
	b.WriteString("- writer_id: " + writerID + "\n")
	b.WriteString("- 名称: " + display + "\n")
	if strings.TrimSpace(persona) != "" {
		b.WriteString("- 写作人格: " + persona + "\n")
	}
	b.WriteString("\n## 执行协议\n")
	b.WriteString("1. 调用 novel_context(chapter=N) 获取上下文。\n")
	b.WriteString("2. 按需调用 read_chapter 回读前文或相关章节。\n")
	b.WriteString("3. 在心中完成构思，不调用 plan_chapter。\n")
	b.WriteString("4. 调用 draft_candidate_chapter 写入完整候选正文，writer_id 必须使用你的 writer_id。\n")
	b.WriteString("5. draft_candidate_chapter 成功后立即结束，不输出额外总结。\n\n")
	b.WriteString("## 禁止\n")
	b.WriteString("- 不要调用 draft_chapter、check_consistency、commit_chapter 或 edit_chapter。\n")
	b.WriteString("- 不要把正文只输出在聊天里，候选稿必须通过工具落盘。\n")
	b.WriteString("- 人格描述只用于高层取向；不得模仿、复刻或搬运任何具体作者的原文句式、桥段、角色、地名或专有设定。\n")
	return b.String()
}

func draftReviewerPrompt(persona string) string {
	var b strings.Builder
	b.WriteString("你是候选稿评审，负责比较同一章节的多个候选草稿，选择最适合继续修订提交的一稿。\n\n")
	if strings.TrimSpace(persona) != "" {
		b.WriteString("## 评审人格\n")
		b.WriteString(persona)
		b.WriteString("\n\n")
	}
	b.WriteString("## 执行协议\n")
	b.WriteString("1. 调用 novel_context(chapter=N) 获取章节契约、设定和上下文。\n")
	b.WriteString("2. 调用 read_candidate_drafts(chapter=N) 读取全部候选稿原文。\n")
	b.WriteString("3. 从契约完成度、连续性、人设、节奏、钩子、审美执行力和可修订成本评分。\n")
	b.WriteString("4. 调用 select_candidate_draft，给出 winner_id、scores、rationale、revision_brief。\n")
	b.WriteString("5. select_candidate_draft 成功后立即结束。\n\n")
	b.WriteString("## 判定原则\n")
	b.WriteString("- 选择最适合进入正式修订链路的一稿，不追求把所有稿件融合。\n")
	b.WriteString("- revision_brief 要具体指出正式 writer 提交前必须补强的 1-3 点。\n")
	b.WriteString("- 如某候选稿明显模仿具体作者原文风格、桥段或专有设定，应降低评分。\n")
	return b.String()
}
