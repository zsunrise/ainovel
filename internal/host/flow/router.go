// Package flow 实现垂类路由：Host 根据事实决定下一个调哪个子代理做什么。
//
// 设计原则：
//   - Route 是纯函数：输入 State，输出 *Instruction。无 IO、无 Store 调用，可单测。
//   - State 由 LoadState（非纯）从 Store 构造，一次性把路由需要的事实读齐。
//   - 返回 nil 是合法的：表示"裁定场景，让 Coordinator LLM 自主决策"。
//
// Router 覆盖的是"查表型"决策（每章下一步、弧末后处理、队列驱动），
// 不覆盖"语义理解型"决策（选规划师、处理用户 Steer、输出总结）。
package flow

import (
	"fmt"
	"strings"

	"github.com/voocel/ainovel-cli/internal/domain"
	storepkg "github.com/voocel/ainovel-cli/internal/store"
)

// Instruction 指示 Host 下一步要求 Coordinator 调用的子代理与任务。
type Instruction struct {
	Agent   string         // architect_long / architect_short / writer / editor
	Task    string         // 给子代理的任务描述
	Tasks   []SubAgentTask // subagent parallel 模式；非空时忽略 Agent/Task
	Reason  string         // 给 Coordinator 看的理由（可选，方便调试与日志）
	Chapter int            // 任务涉及的章节号；0 表示不涉及
}

// SubAgentTask 是 subagent parallel 模式的单个子任务。
type SubAgentTask struct {
	Agent string
	Task  string
}

// ContestWriter 是并行候选写手在 Router 层的可调度视图。
type ContestWriter struct {
	Agent       string
	WriterID    string
	DisplayName string
	Persona     string
	Done        bool
}

// ContestState 是写作竞赛流的路由事实。
type ContestState struct {
	Enabled            bool
	Chapter            int
	Writers            []ContestWriter
	RequiredCandidates int
	CandidateCount     int
	Selected           bool
	FormalDraftReady   bool
	RevisionBrief      string
}

// State 是 Route 的输入：所有事实必须在此显式声明，禁止 Route 内部读 Store。
type State struct {
	Progress *domain.Progress

	// 上一个已完成章节（Progress.CompletedChapters 末尾）；为 0 表示尚未开始写作。
	LastCompleted int

	// 上一章的弧边界信息；IsArcEnd=false 时其他字段无意义。
	// 当 LastCompleted=0 或非 Layered 模式时应为 nil。
	ArcBoundary *storepkg.ArcBoundary

	// 弧末后处理的三个事实：评审 / 弧摘要 / 卷摘要是否已完成。
	HasArcReview     bool
	HasArcSummary    bool
	HasVolumeSummary bool

	// 最近完成章是否已保存章级评审；黄金三章用它强制逐章 review。
	HasLastChapterReview bool

	// 基础设定缺项（规划阶段的补齐信号）。
	FoundationMissing []string

	// 写作竞赛状态；只在正常续写下一章时生效。
	Contest ContestState
}

// Route 根据事实返回下一步指令；返回 nil 表示让 Coordinator LLM 自主裁定。
//
// 决策优先级（互斥，自上而下匹配第一个）：
//  1. Phase=Complete        → nil（LLM 输出总结）
//  2. Phase!=Writing        → nil（LLM 裁定规划师选型 / 规划补齐）
//  3. PendingRewrites 非空  → writer 按队列重写/打磨
//  4. Flow=Reviewing        → nil（editor 刚保存 review，verdict 分叉由工具层处理）
//  5. Flow=Steering         → nil（用户干预处理中）
//  6. 黄金三章章级评审缺失    → editor(chapter review)
//  7. 弧末评审缺失           → editor(arc review)
//  8. 弧末评审有但弧摘要缺失  → editor(arc summary)
//  9. 卷末弧摘要有但卷摘要缺失 → editor(volume summary)
//
// 10. 下一弧是骨架           → architect_long(expand_arc)
//
// 11. 卷末需决策下一卷       → architect_long(append_volume / complete_book)
// 12. 其它                  → writer(写 next_chapter)
func Route(s State) *Instruction {
	p := s.Progress
	if p == nil {
		return nil
	}

	// 1. 终态：让 LLM 输出总结
	if p.Phase == domain.PhaseComplete {
		return nil
	}

	// 2. 规划阶段由 Coordinator 裁定（选 architect_long/short + 补齐循环）
	if p.Phase != domain.PhaseWriting {
		return nil
	}

	// 3. 重写/打磨队列优先（事实已在工具层落盘，Router 只照单派发）
	if len(p.PendingRewrites) > 0 {
		ch := p.PendingRewrites[0]
		verb := "重写"
		if p.Flow == domain.FlowPolishing {
			verb = "打磨"
		}
		return &Instruction{
			Agent:   "writer",
			Task:    fmt.Sprintf("%s第 %d 章", verb, ch),
			Reason:  fmt.Sprintf("PendingRewrites 队列剩余 %d 章", len(p.PendingRewrites)),
			Chapter: ch,
		}
	}

	// 4. 审阅中：save_review 刚落盘，verdict 升级/降级由工具层处理，路由不介入
	if p.Flow == domain.FlowReviewing {
		return nil
	}

	// 5. 用户干预处理中：Coordinator 正在裁定，Host 不抢占
	if p.Flow == domain.FlowSteering {
		return nil
	}

	if domain.IsGoldenChapter(s.LastCompleted) && !s.HasLastChapterReview {
		return &Instruction{
			Agent:   "editor",
			Task:    goldenChapterReviewTask(s.LastCompleted),
			Reason:  "黄金三章章级评审未完成",
			Chapter: s.LastCompleted,
		}
	}

	// 6-10. 分层模式的弧末后处理
	if p.Layered && s.ArcBoundary != nil && s.ArcBoundary.IsArcEnd {
		b := s.ArcBoundary
		switch {
		case !s.HasArcReview:
			return &Instruction{
				Agent:  "editor",
				Task:   arcReviewTask(b, s.LastCompleted),
				Reason: "弧末评审未完成",
			}
		case !s.HasArcSummary:
			return &Instruction{
				Agent:  "editor",
				Task:   arcSummaryTask(b, s.LastCompleted),
				Reason: "弧摘要未完成",
			}
		case b.IsVolumeEnd && !s.HasVolumeSummary:
			return &Instruction{
				Agent:  "editor",
				Task:   volumeSummaryTask(b, s.LastCompleted),
				Reason: "卷摘要未完成",
			}
		case b.NeedsExpansion && b.NextArc > 0:
			return &Instruction{
				Agent:  "architect_long",
				Task:   expandArcTask(b),
				Reason: "下一弧骨架待展开",
			}
		case b.NeedsNewVolume:
			return &Instruction{
				Agent:  "architect_long",
				Task:   "评估后调用 save_foundation type=append_volume（继续写）或 type=complete_book（全书结束）",
				Reason: "卷末需决定追加新卷或结束全书",
			}
		}
	}

	// 12. 正常续写
	next := p.NextChapter()
	if next <= 0 {
		return nil
	}
	if inst := routeWritingContest(s.Contest, next); inst != nil {
		return inst
	}
	return &Instruction{
		Agent:   "writer",
		Task:    fmt.Sprintf("写第 %d 章", next),
		Reason:  "续写下一章",
		Chapter: next,
	}
}

func goldenChapterReviewTask(chapter int) string {
	return fmt.Sprintf(
		"对黄金三章第 %d 章做章级评审：先调用 novel_context(chapter=%d)，必须调用 read_chapter(chapter=%d, source=\"final\") 读取原文，然后调用 save_review，参数 chapter=%d, scope=chapter。按黄金三章门禁执行：重点检查开篇钩子、人设立住、核心冲突、追读欲、信息密度和审美质感；评分未达更严门禁时必须给出 polish/rewrite。",
		chapter, chapter, chapter, chapter,
	)
}

func arcReviewTask(b *storepkg.ArcBoundary, lastCompleted int) string {
	return fmt.Sprintf(
		"对第 %d 卷第 %d 弧做弧级评审（弧末章：第 %d 章）：先调用 novel_context(chapter=%d)，然后必须调用 save_review，参数 chapter=%d, scope=arc。",
		b.Volume, b.Arc, lastCompleted, lastCompleted, lastCompleted,
	)
}

func arcSummaryTask(b *storepkg.ArcBoundary, lastCompleted int) string {
	return fmt.Sprintf(
		"生成第 %d 卷第 %d 弧摘要：先调用 novel_context(chapter=%d)，按需 read_chapter 回读本弧章节，然后必须调用 save_arc_summary，参数 volume=%d, arc=%d。",
		b.Volume, b.Arc, lastCompleted, b.Volume, b.Arc,
	)
}

func volumeSummaryTask(b *storepkg.ArcBoundary, lastCompleted int) string {
	return fmt.Sprintf(
		"生成第 %d 卷卷摘要：先调用 novel_context(chapter=%d)，按需 read_chapter 回读本卷章节，然后必须调用 save_volume_summary，参数 volume=%d。",
		b.Volume, lastCompleted, b.Volume,
	)
}

func expandArcTask(b *storepkg.ArcBoundary) string {
	return fmt.Sprintf(
		"展开第 %d 卷第 %d 弧：先调用 novel_context，然后必须调用 save_foundation，参数 type=expand_arc, volume=%d, arc=%d, content=<章节数组>。",
		b.NextVolume, b.NextArc, b.NextVolume, b.NextArc,
	)
}

func routeWritingContest(c ContestState, next int) *Instruction {
	if !c.Enabled {
		return nil
	}
	chapter := c.Chapter
	if chapter <= 0 {
		chapter = next
	}
	if chapter != next {
		return nil
	}
	if c.FormalDraftReady {
		if c.Selected {
			return selectedDraftInstruction(c, chapter)
		}
		return nil
	}

	if candidateQuotaMet(c) {
		return reviewerInstruction(c, chapter)
	}

	tasks := candidateWriterTasks(c.Writers, chapter)
	if len(tasks) == 0 {
		return nil
	}
	return &Instruction{
		Tasks:   tasks,
		Reason:  "并行候选写作",
		Chapter: chapter,
	}
}

func selectedDraftInstruction(c ContestState, chapter int) *Instruction {
	task := fmt.Sprintf("基于候选选优结果修订并提交第 %d 章", chapter)
	if c.RevisionBrief != "" {
		task += "。修订重点：" + c.RevisionBrief
	}
	return &Instruction{
		Agent:   "writer",
		Task:    task,
		Reason:  "候选优胜稿已复制为正式草稿",
		Chapter: chapter,
	}
}

func candidateQuotaMet(c ContestState) bool {
	required := c.RequiredCandidates
	if required <= 0 {
		required = len(c.Writers)
	}
	return required > 0 && c.CandidateCount >= required
}

func reviewerInstruction(c ContestState, chapter int) *Instruction {
	return &Instruction{
		Agent:   "draft_reviewer",
		Task:    fmt.Sprintf("评审第 %d 章的 %d 份候选稿，调用 read_candidate_drafts 后用 select_candidate_draft 选出优胜稿", chapter, c.CandidateCount),
		Reason:  "候选稿已齐，进入选优",
		Chapter: chapter,
	}
}

func candidateWriterTasks(writers []ContestWriter, chapter int) []SubAgentTask {
	tasks := make([]SubAgentTask, 0, len(writers))
	for _, writer := range writers {
		if writer.Done {
			continue
		}
		name := writer.DisplayName
		if name == "" {
			name = writer.WriterID
		}
		task := fmt.Sprintf("以 writer_id=%q（%s）写第 %d 章候选稿。必须先 novel_context，再按需 read_chapter，最后只调用 draft_candidate_chapter；不要调用 draft_chapter/check_consistency/commit_chapter。",
			writer.WriterID, name, chapter)
		if writer.Persona != "" {
			task += " 写作人格：" + writer.Persona
		}
		tasks = append(tasks, SubAgentTask{Agent: writer.Agent, Task: task})
	}
	return tasks
}

// FormatMessage 把 Instruction 格式化为发给 Coordinator 的用户消息。
// 格式固定，便于 Coordinator prompt 识别与 LLM 直接响应。
func FormatMessage(i *Instruction) string {
	if len(i.Tasks) > 0 {
		var b strings.Builder
		b.WriteString("[Host 下达指令] 下一步：调用 subagent 的 parallel 模式，参数必须使用 tasks 数组：\n")
		b.WriteString(`{"tasks":[`)
		for idx, task := range i.Tasks {
			if idx > 0 {
				b.WriteString(",")
			}
			b.WriteString(fmt.Sprintf(`{"agent":%q,"task":%q}`, task.Agent, task.Task))
		}
		b.WriteString("]}\n")
		b.WriteString("理由：")
		b.WriteString(i.Reason)
		b.WriteString("\n这是流程层的明确指令，请立即执行，不要拆成多个单独 subagent 调用，不要先调 novel_context，不要先输出推理。")
		return b.String()
	}
	return fmt.Sprintf(
		"[Host 下达指令] 下一步：调用 subagent，参数必须使用这个 JSON 对象：\n{\"agent\":%q,\"task\":%q}\n理由：%s\n这是流程层的明确指令，请立即执行，不要把参数写成字符串，不要先调 novel_context，不要先输出推理。",
		i.Agent, i.Task, i.Reason,
	)
}
