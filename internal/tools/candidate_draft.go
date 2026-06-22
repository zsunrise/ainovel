package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/voocel/agentcore/schema"
	"github.com/voocel/ainovel-cli/internal/domain"
	"github.com/voocel/ainovel-cli/internal/errs"
	"github.com/voocel/ainovel-cli/internal/store"
)

// DraftCandidateChapterTool writes one isolated candidate draft for a chapter.
type DraftCandidateChapterTool struct {
	store *store.Store
}

type draftCandidateArgs struct {
	Chapter    int    `json:"chapter"`
	WriterID   string `json:"writer_id"`
	WriterName string `json:"writer_name"`
	Persona    string `json:"persona"`
	Content    string `json:"content"`
}

func NewDraftCandidateChapterTool(store *store.Store) *DraftCandidateChapterTool {
	return &DraftCandidateChapterTool{store: store}
}

func (t *DraftCandidateChapterTool) Name() string { return "draft_candidate_chapter" }
func (t *DraftCandidateChapterTool) Description() string {
	return "写入候选章节草稿。每个 writer_id 写入独立候选槽，不覆盖正式草稿"
}
func (t *DraftCandidateChapterTool) Label() string { return "写入候选稿" }

// 候选稿写入按 writer_id 隔离，底层 store 加锁，可并发执行。
func (t *DraftCandidateChapterTool) ReadOnly(_ json.RawMessage) bool        { return false }
func (t *DraftCandidateChapterTool) ConcurrencySafe(_ json.RawMessage) bool { return true }

func (t *DraftCandidateChapterTool) Schema() map[string]any {
	return schema.Object(
		schema.Property("chapter", schema.Int("章节号")).Required(),
		schema.Property("writer_id", schema.String("候选 writer ID，只能包含字母数字下划线和连字符")).Required(),
		schema.Property("writer_name", schema.String("候选 writer 名称")).Required(),
		schema.Property("persona", schema.String("本候选 writer 的写作人格摘要")).Required(),
		schema.Property("content", schema.String("完整候选章节正文")).Required(),
	)
}

func (t *DraftCandidateChapterTool) Execute(_ context.Context, args json.RawMessage) (json.RawMessage, error) {
	a, err := decodeDraftCandidateArgs(args)
	if err != nil {
		return nil, err
	}
	if t.store.Progress.IsChapterCompleted(a.Chapter) {
		return json.Marshal(map[string]any{
			"chapter":   a.Chapter,
			"writer_id": a.WriterID,
			"skipped":   true,
			"completed": true,
			"reason":    fmt.Sprintf("第 %d 章已提交完成，不能写候选稿", a.Chapter),
		})
	}
	if err := t.saveCandidate(a); err != nil {
		return nil, fmt.Errorf("save candidate draft: %w", err)
	}
	if _, err := t.store.Checkpoints.AppendArtifact(
		domain.ChapterScope(a.Chapter), "candidate_draft",
		fmt.Sprintf("drafts/%02d.candidates/%s.md", a.Chapter, a.WriterID),
	); err != nil {
		return nil, fmt.Errorf("checkpoint candidate draft: %w", err)
	}
	return json.Marshal(map[string]any{
		"written":    true,
		"chapter":    a.Chapter,
		"writer_id":  a.WriterID,
		"word_count": domain.WordCount(a.Content),
		"next_step":  "等待其它候选 writer 完成，由 draft_reviewer 统一评审选优",
	})
}

func decodeDraftCandidateArgs(args json.RawMessage) (draftCandidateArgs, error) {
	var a draftCandidateArgs
	if err := json.Unmarshal(args, &a); err != nil {
		return a, fmt.Errorf("invalid args: %w: %w", errs.ErrToolArgs, err)
	}
	a.WriterID = strings.TrimSpace(a.WriterID)
	if a.Chapter <= 0 {
		return a, fmt.Errorf("chapter must be > 0: %w", errs.ErrToolArgs)
	}
	if a.WriterID == "" {
		return a, fmt.Errorf("writer_id is required: %w", errs.ErrToolArgs)
	}
	if strings.TrimSpace(a.Content) == "" {
		return a, fmt.Errorf("content must not be empty: %w", errs.ErrToolArgs)
	}
	return a, nil
}

func (t *DraftCandidateChapterTool) saveCandidate(a draftCandidateArgs) error {
	return t.store.Drafts.SaveCandidateDraft(domain.CandidateDraft{
		Chapter:    a.Chapter,
		WriterID:   a.WriterID,
		WriterName: a.WriterName,
		Persona:    a.Persona,
		Content:    a.Content,
	})
}

// ReadCandidateDraftsTool loads all candidate drafts for reviewer comparison.
type ReadCandidateDraftsTool struct {
	store *store.Store
}

func NewReadCandidateDraftsTool(store *store.Store) *ReadCandidateDraftsTool {
	return &ReadCandidateDraftsTool{store: store}
}

func (t *ReadCandidateDraftsTool) Name() string { return "read_candidate_drafts" }
func (t *ReadCandidateDraftsTool) Description() string {
	return "读取某章全部候选草稿，供评审比较选优"
}
func (t *ReadCandidateDraftsTool) Label() string                   { return "读取候选稿" }
func (t *ReadCandidateDraftsTool) ReadOnly(_ json.RawMessage) bool { return true }
func (t *ReadCandidateDraftsTool) ConcurrencySafe(_ json.RawMessage) bool {
	return true
}

func (t *ReadCandidateDraftsTool) Schema() map[string]any {
	return schema.Object(
		schema.Property("chapter", schema.Int("章节号")).Required(),
		schema.Property("max_runes", schema.Int("每个候选稿最大返回字符数，默认 20000")),
	)
}

func (t *ReadCandidateDraftsTool) Execute(_ context.Context, args json.RawMessage) (json.RawMessage, error) {
	var a struct {
		Chapter  int `json:"chapter"`
		MaxRunes int `json:"max_runes"`
	}
	if err := json.Unmarshal(args, &a); err != nil {
		return nil, fmt.Errorf("invalid args: %w: %w", errs.ErrToolArgs, err)
	}
	if a.Chapter <= 0 {
		return nil, fmt.Errorf("chapter must be > 0: %w", errs.ErrToolArgs)
	}
	maxRunes := a.MaxRunes
	if maxRunes <= 0 {
		maxRunes = 20000
	}
	candidates, err := t.store.Drafts.LoadCandidateDrafts(a.Chapter)
	if err != nil {
		return nil, fmt.Errorf("load candidate drafts: %w", err)
	}
	for i := range candidates {
		candidates[i].Content = truncateCandidateContent(candidates[i].Content, maxRunes)
	}
	return json.Marshal(map[string]any{
		"chapter":    a.Chapter,
		"candidates": candidates,
		"count":      len(candidates),
	})
}

// SelectCandidateDraftTool persists the review result and promotes the winner
// into the normal draft path so the regular writer can revise and commit.
type SelectCandidateDraftTool struct {
	store *store.Store
}

type selectCandidateArgs struct {
	Chapter       int                     `json:"chapter"`
	WinnerID      string                  `json:"winner_id"`
	Scores        []domain.CandidateScore `json:"scores"`
	Rationale     string                  `json:"rationale"`
	RevisionBrief string                  `json:"revision_brief"`
}

func NewSelectCandidateDraftTool(store *store.Store) *SelectCandidateDraftTool {
	return &SelectCandidateDraftTool{store: store}
}

func (t *SelectCandidateDraftTool) Name() string { return "select_candidate_draft" }
func (t *SelectCandidateDraftTool) Description() string {
	return "保存候选稿评审结果，选择 winner_id，并把优胜稿复制为正式草稿"
}
func (t *SelectCandidateDraftTool) Label() string                   { return "候选选优" }
func (t *SelectCandidateDraftTool) ReadOnly(_ json.RawMessage) bool { return false }
func (t *SelectCandidateDraftTool) ConcurrencySafe(_ json.RawMessage) bool {
	return false
}

func (t *SelectCandidateDraftTool) Schema() map[string]any {
	scoreSchema := schema.Object(
		schema.Property("writer_id", schema.String("候选 writer ID")).Required(),
		schema.Property("score", schema.Int("综合评分 0-100")).Required(),
		schema.Property("comment", schema.String("该候选稿的简短评语")).Required(),
	)
	return schema.Object(
		schema.Property("chapter", schema.Int("章节号")).Required(),
		schema.Property("winner_id", schema.String("胜出候选 writer ID")).Required(),
		schema.Property("scores", schema.Array("各候选稿评分", scoreSchema)).Required(),
		schema.Property("rationale", schema.String("选优理由")).Required(),
		schema.Property("revision_brief", schema.String("交给正式 writer 的修订重点")).Required(),
	)
}

func (t *SelectCandidateDraftTool) Execute(_ context.Context, args json.RawMessage) (json.RawMessage, error) {
	a, err := decodeSelectCandidateArgs(args)
	if err != nil {
		return nil, err
	}
	winner, err := t.store.Drafts.LoadCandidateDraft(a.Chapter, a.WinnerID)
	if err != nil {
		return nil, fmt.Errorf("load winning candidate: %w", err)
	}
	if winner == nil {
		return nil, fmt.Errorf("candidate %q not found for chapter %d: %w", a.WinnerID, a.Chapter, errs.ErrToolPrecondition)
	}
	if err := t.promoteWinner(a, winner); err != nil {
		return nil, err
	}
	return json.Marshal(map[string]any{
		"selected":       true,
		"chapter":        a.Chapter,
		"winner_id":      a.WinnerID,
		"word_count":     winner.WordCount,
		"revision_brief": a.RevisionBrief,
		"next_step":      "调用 writer 读取正式草稿，按 revision_brief 修订、自审并 commit_chapter",
	})
}

func decodeSelectCandidateArgs(args json.RawMessage) (selectCandidateArgs, error) {
	var a selectCandidateArgs
	if err := json.Unmarshal(args, &a); err != nil {
		return a, fmt.Errorf("invalid args: %w: %w", errs.ErrToolArgs, err)
	}
	a.WinnerID = strings.TrimSpace(a.WinnerID)
	if a.Chapter <= 0 {
		return a, fmt.Errorf("chapter must be > 0: %w", errs.ErrToolArgs)
	}
	if a.WinnerID == "" {
		return a, fmt.Errorf("winner_id is required: %w", errs.ErrToolArgs)
	}
	if strings.TrimSpace(a.Rationale) == "" {
		return a, fmt.Errorf("rationale is required: %w", errs.ErrToolArgs)
	}
	return a, nil
}

func (t *SelectCandidateDraftTool) promoteWinner(a selectCandidateArgs, winner *domain.CandidateDraft) error {
	selection := domain.CandidateSelection{
		Chapter:       a.Chapter,
		WinnerID:      a.WinnerID,
		Scores:        a.Scores,
		Rationale:     a.Rationale,
		RevisionBrief: a.RevisionBrief,
	}
	if err := t.store.Drafts.SaveCandidateSelection(selection); err != nil {
		return fmt.Errorf("save candidate selection: %w", err)
	}
	if err := t.store.Drafts.SaveDraft(a.Chapter, winner.Content); err != nil {
		return fmt.Errorf("promote winning draft: %w", err)
	}
	if _, err := t.store.Checkpoints.AppendArtifact(
		domain.ChapterScope(a.Chapter), "candidate_selection",
		fmt.Sprintf("drafts/%02d.candidates/selection.json", a.Chapter),
	); err != nil {
		return fmt.Errorf("checkpoint candidate selection: %w", err)
	}
	return nil
}

func truncateCandidateContent(content string, maxRunes int) string {
	if maxRunes <= 0 {
		return content
	}
	runes := []rune(content)
	if len(runes) <= maxRunes {
		return content
	}
	return string(runes[:maxRunes]) + "..."
}
