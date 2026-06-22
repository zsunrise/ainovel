package agents

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/voocel/agentcore"
	"github.com/voocel/ainovel-cli/internal/domain"
	"github.com/voocel/ainovel-cli/internal/store"
	"github.com/voocel/ainovel-cli/internal/tools"
)

var expandArcVolumeRE = regexp.MustCompile(`volume\s*=\s*(\d+)`)
var expandArcArcRE = regexp.MustCompile(`arc\s*=\s*(\d+)`)
var writerChapterRE = regexp.MustCompile(`第\s*(\d+)\s*章`)
var writerChapterASCIIRE = regexp.MustCompile(`chapter\s*=\s*(\d+)`)

const expandArcFallbackModelTimeout = 45 * time.Second

type subagentFallbackTool struct {
	inner           agentcore.Tool
	store           *store.Store
	architectModel  agentcore.ChatModel
	architectPrompt string
}

func newSubagentFallbackTool(inner agentcore.Tool, st *store.Store, model agentcore.ChatModel, prompt string) agentcore.Tool {
	if inner == nil || st == nil {
		return inner
	}
	return &subagentFallbackTool{
		inner:           inner,
		store:           st,
		architectModel:  model,
		architectPrompt: prompt,
	}
}

func (t *subagentFallbackTool) Name() string           { return t.inner.Name() }
func (t *subagentFallbackTool) Description() string    { return t.inner.Description() }
func (t *subagentFallbackTool) Schema() map[string]any { return t.inner.Schema() }

func (t *subagentFallbackTool) Execute(ctx context.Context, args json.RawMessage) (json.RawMessage, error) {
	out, err := t.inner.Execute(ctx, args)
	if err == nil {
		return out, nil
	}
	if req, ok := parseExpandArcFallbackRequest(args, err); ok {
		out, fallbackErr := t.expandArcAfterStopGuard(ctx, req)
		if fallbackErr != nil {
			return nil, fmt.Errorf("%w; expand_arc fallback failed: %v", err, fallbackErr)
		}
		return out, nil
	}
	if req, ok := parseWriterCommitFallbackRequest(args, err); ok {
		out, fallbackErr := t.commitWriterDraftAfterStopGuard(ctx, req)
		if fallbackErr != nil {
			return nil, fmt.Errorf("%w; writer commit fallback failed: %v", err, fallbackErr)
		}
		return out, nil
	}
	return nil, err
}

type expandArcFallbackRequest struct {
	Volume int
	Arc    int
}

type writerCommitFallbackRequest struct {
	Chapter int
}

func parseExpandArcFallbackRequest(args json.RawMessage, err error) (expandArcFallbackRequest, bool) {
	if !isStopGuardEscalation(err) {
		return expandArcFallbackRequest{}, false
	}
	var p struct {
		Agent string `json:"agent"`
		Task  string `json:"task"`
	}
	if json.Unmarshal(args, &p) != nil || p.Agent != "architect_long" {
		return expandArcFallbackRequest{}, false
	}
	volume, arc, ok := parseExpandArcTarget(p.Task)
	if !ok {
		return expandArcFallbackRequest{}, false
	}
	return expandArcFallbackRequest{Volume: volume, Arc: arc}, true
}

func parseWriterCommitFallbackRequest(args json.RawMessage, err error) (writerCommitFallbackRequest, bool) {
	if !isStopGuardEscalation(err) {
		return writerCommitFallbackRequest{}, false
	}
	var p struct {
		Agent string `json:"agent"`
		Task  string `json:"task"`
	}
	if json.Unmarshal(args, &p) != nil || p.Agent != "writer" {
		return writerCommitFallbackRequest{}, false
	}
	return writerCommitFallbackRequest{Chapter: parseWriterChapter(p.Task)}, true
}

func isStopGuardEscalation(err error) bool {
	if err == nil {
		return false
	}
	text := err.Error()
	return strings.Contains(text, "stop guard escalated") && strings.Contains(text, "run terminated")
}

func parseExpandArcTarget(task string) (volume, arc int, ok bool) {
	if !strings.Contains(task, "type=expand_arc") {
		return 0, 0, false
	}
	volume = regexpInt(expandArcVolumeRE, task)
	arc = regexpInt(expandArcArcRE, task)
	return volume, arc, volume > 0 && arc > 0
}

func parseWriterChapter(task string) int {
	if n := regexpInt(writerChapterRE, task); n > 0 {
		return n
	}
	return regexpInt(writerChapterASCIIRE, task)
}

func regexpInt(re *regexp.Regexp, text string) int {
	m := re.FindStringSubmatch(text)
	if len(m) < 2 {
		return 0
	}
	n, _ := strconv.Atoi(m[1])
	return n
}

func (t *subagentFallbackTool) commitWriterDraftAfterStopGuard(ctx context.Context, req writerCommitFallbackRequest) (json.RawMessage, error) {
	chapter, err := t.resolveWriterFallbackChapter(req.Chapter)
	if err != nil {
		return nil, err
	}
	if err := t.ensureLatestDraftWasChecked(chapter); err != nil {
		return nil, err
	}
	content, _, err := t.store.Drafts.LoadChapterContent(chapter)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(content) == "" {
		return nil, fmt.Errorf("chapter %d draft is empty", chapter)
	}
	commitArgs, err := t.buildWriterFallbackCommitArgs(chapter, content)
	if err != nil {
		return nil, err
	}
	result, err := tools.NewCommitChapterTool(t.store).Execute(ctx, commitArgs)
	if err != nil {
		return nil, err
	}
	return marshalWriterCommitFallbackResult(chapter, result)
}

func (t *subagentFallbackTool) resolveWriterFallbackChapter(chapter int) (int, error) {
	if chapter > 0 {
		return chapter, nil
	}
	progress, err := t.store.Progress.Load()
	if err != nil {
		return 0, err
	}
	if progress != nil && progress.InProgressChapter > 0 {
		return progress.InProgressChapter, nil
	}
	if progress != nil && progress.CurrentChapter > 0 {
		return progress.CurrentChapter, nil
	}
	return 0, fmt.Errorf("writer fallback cannot determine chapter")
}

func (t *subagentFallbackTool) ensureLatestDraftWasChecked(chapter int) error {
	scope := domain.ChapterScope(chapter)
	draft := t.store.Checkpoints.LatestByStep(scope, "draft")
	if draft == nil || draft.Digest == "" {
		return fmt.Errorf("chapter %d has no draft checkpoint", chapter)
	}
	check := t.store.Checkpoints.LatestByStep(scope, "consistency_check")
	if check == nil {
		return fmt.Errorf("chapter %d has no consistency_check checkpoint", chapter)
	}
	if check.Digest != draft.Digest || check.Seq < draft.Seq {
		return fmt.Errorf("chapter %d latest draft was not checked", chapter)
	}
	return nil
}

func (t *subagentFallbackTool) buildWriterFallbackCommitArgs(chapter int, content string) (json.RawMessage, error) {
	events := fallbackKeyEvents(chapter, content)
	return json.Marshal(map[string]any{
		"chapter":         chapter,
		"summary":         fallbackSummary(chapter, content, events),
		"characters":      t.fallbackCharacters(content),
		"key_events":      events,
		"hook_type":       "crisis",
		"dominant_strand": "quest",
	})
}

func (t *subagentFallbackTool) fallbackCharacters(content string) []string {
	chars, err := t.store.Characters.Load()
	if err != nil {
		return nil
	}
	var out []string
	for _, ch := range chars {
		if ch.Name == "" {
			continue
		}
		names := append([]string{ch.Name}, ch.Aliases...)
		for _, name := range names {
			if name != "" && strings.Contains(content, name) {
				out = append(out, ch.Name)
				break
			}
		}
		if len(out) >= 12 {
			break
		}
	}
	return out
}

func fallbackSummary(chapter int, content string, events []string) string {
	if len(events) > 0 {
		return fmt.Sprintf("第 %d 章完成修订并通过一致性检查。%s", chapter, events[0])
	}
	return fmt.Sprintf("第 %d 章完成修订并通过一致性检查。%s", chapter, truncateRunes(normalizeInlineText(content), 120))
}

func fallbackKeyEvents(chapter int, content string) []string {
	paragraphs := strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n\n")
	events := make([]string, 0, 3)
	for _, para := range paragraphs {
		text := normalizeInlineText(para)
		if text == "" || strings.HasPrefix(text, "#") {
			continue
		}
		events = append(events, truncateRunes(text, 90))
		if len(events) >= 3 {
			break
		}
	}
	if len(events) == 0 {
		events = append(events, fmt.Sprintf("第 %d 章完成修订并保存为终稿", chapter))
	}
	return events
}

func normalizeInlineText(text string) string {
	return strings.Join(strings.Fields(strings.TrimSpace(text)), " ")
}

func truncateRunes(text string, limit int) string {
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	if limit <= 1 {
		return string(runes[:limit])
	}
	return string(runes[:limit-1]) + "…"
}

func (t *subagentFallbackTool) expandArcAfterStopGuard(ctx context.Context, req expandArcFallbackRequest) (json.RawMessage, error) {
	vol, arc, err := t.loadArc(req.Volume, req.Arc)
	if err != nil {
		return nil, err
	}
	chapters, source, err := t.generateArcChapters(ctx, vol, arc)
	if err != nil {
		slog.Warn("expand_arc model fallback failed; using synthetic outline",
			"module", "agent.subagent_fallback", "volume", req.Volume, "arc", req.Arc, "err", err)
		chapters = synthesizeArcChapters(vol, arc)
		source = "synthetic"
	}
	if len(chapters) == 0 {
		return nil, fmt.Errorf("fallback produced no chapters")
	}
	if err := t.store.ExpandArc(req.Volume, req.Arc, chapters); err != nil {
		return nil, err
	}
	if _, err := t.store.Checkpoints.AppendArtifact(domain.ArcScope(req.Volume, req.Arc), "expand_arc", "layered_outline.json"); err != nil {
		return nil, err
	}
	return marshalExpandArcFallbackResult(req, len(chapters), source)
}

func (t *subagentFallbackTool) loadArc(volume, arc int) (domain.VolumeOutline, domain.ArcOutline, error) {
	volumes, err := t.store.Outline.LoadLayeredOutline()
	if err != nil {
		return domain.VolumeOutline{}, domain.ArcOutline{}, err
	}
	for _, v := range volumes {
		if v.Index != volume {
			continue
		}
		for _, a := range v.Arcs {
			if a.Index == arc {
				return v, a, nil
			}
		}
	}
	return domain.VolumeOutline{}, domain.ArcOutline{}, fmt.Errorf("arc not found: volume=%d arc=%d", volume, arc)
}

func (t *subagentFallbackTool) generateArcChapters(ctx context.Context, vol domain.VolumeOutline, arc domain.ArcOutline) ([]domain.OutlineEntry, string, error) {
	if t.architectModel == nil {
		return nil, "", fmt.Errorf("architect model is nil")
	}
	messages := []agentcore.Message{
		agentcore.SystemMsg(t.architectPrompt),
		agentcore.UserMsg(buildExpandArcFallbackPrompt(vol, arc)),
	}
	modelCtx, cancel := context.WithTimeout(ctx, expandArcFallbackModelTimeout)
	defer cancel()
	resp, err := t.architectModel.Generate(modelCtx, messages, nil)
	if err != nil {
		return nil, "", err
	}
	if resp == nil {
		return nil, "", fmt.Errorf("llm returned nil response")
	}
	chapters, err := parseOutlineEntries(resp.Message.TextContent())
	if err != nil {
		return nil, "", err
	}
	return normalizeArcChapters(chapters, vol, arc), "model_json", nil
}

func buildExpandArcFallbackPrompt(vol domain.VolumeOutline, arc domain.ArcOutline) string {
	count := plannedArcChapterCount(arc)
	return fmt.Sprintf(
		"请展开分层大纲中的一个骨架弧，直接输出 JSON 数组，不要 Markdown，不要解释。\n"+
			"每个数组元素必须包含 title, core_event, hook, scenes。scenes 是字符串数组。\n"+
			"目标卷：V%d《%s》，主题：%s\n目标弧：A%d《%s》，目标：%s\n"+
			"预计章节数：%d。输出章节数尽量等于预计章节数。",
		vol.Index, vol.Title, vol.Theme, arc.Index, arc.Title, arc.Goal, count,
	)
}

func parseOutlineEntries(text string) ([]domain.OutlineEntry, error) {
	body := stripJSONFence(text)
	if body == "" {
		return nil, fmt.Errorf("empty model output")
	}
	var chapters []domain.OutlineEntry
	if err := json.Unmarshal([]byte(body), &chapters); err == nil {
		return chapters, nil
	}
	start, end := strings.Index(body, "["), strings.LastIndex(body, "]")
	if start < 0 || end <= start {
		return nil, fmt.Errorf("no JSON array in model output")
	}
	if err := json.Unmarshal([]byte(body[start:end+1]), &chapters); err != nil {
		return nil, err
	}
	return chapters, nil
}

func stripJSONFence(s string) string {
	s = strings.TrimSpace(s)
	if !strings.HasPrefix(s, "```") {
		return s
	}
	s = strings.TrimPrefix(s, "```")
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[i+1:]
	}
	if j := strings.LastIndex(s, "```"); j >= 0 {
		s = s[:j]
	}
	return strings.TrimSpace(s)
}

func normalizeArcChapters(chapters []domain.OutlineEntry, vol domain.VolumeOutline, arc domain.ArcOutline) []domain.OutlineEntry {
	for i := range chapters {
		chapters[i].Chapter = 0
		fillChapterDefaults(&chapters[i], vol, arc, i+1)
	}
	return chapters
}

func fillChapterDefaults(ch *domain.OutlineEntry, vol domain.VolumeOutline, arc domain.ArcOutline, idx int) {
	if strings.TrimSpace(ch.Title) == "" {
		ch.Title = fmt.Sprintf("%s·%02d", arc.Title, idx)
	}
	if strings.TrimSpace(ch.CoreEvent) == "" {
		ch.CoreEvent = fmt.Sprintf("围绕《%s》推进第 %d 个关键转折：%s", arc.Title, idx, arc.Goal)
	}
	if strings.TrimSpace(ch.Hook) == "" {
		ch.Hook = fmt.Sprintf("第 %d 个转折后，%s 暴露新的代价。", idx, arc.Title)
	}
	if len(ch.Scenes) == 0 {
		ch.Scenes = []string{vol.Title, arc.Title, fmt.Sprintf("第 %d 个关键场面", idx)}
	}
}

func synthesizeArcChapters(vol domain.VolumeOutline, arc domain.ArcOutline) []domain.OutlineEntry {
	count := plannedArcChapterCount(arc)
	chapters := make([]domain.OutlineEntry, 0, count)
	for i := 1; i <= count; i++ {
		ch := domain.OutlineEntry{
			Title:     syntheticArcTitle(arc.Title, i, count),
			CoreEvent: fmt.Sprintf("围绕《%s》推进第 %d 个关键转折：%s", arc.Title, i, arc.Goal),
			Hook:      fmt.Sprintf("转折完成后，%s 的更深风险浮出水面。", arc.Title),
			Scenes:    []string{vol.Title, arc.Title, fmt.Sprintf("第 %d 个关键场面", i)},
		}
		chapters = append(chapters, ch)
	}
	return chapters
}

func syntheticArcTitle(title string, idx, total int) string {
	stages := []string{"起势", "试探", "逼近", "反噬", "夺回", "余波"}
	if total <= len(stages) {
		return title + "·" + stages[idx-1]
	}
	return fmt.Sprintf("%s·%02d", title, idx)
}

func plannedArcChapterCount(arc domain.ArcOutline) int {
	n := arc.EstimatedChapters
	if n <= 0 {
		n = 8
	}
	if n > 24 {
		n = 24
	}
	return n
}

func marshalExpandArcFallbackResult(req expandArcFallbackRequest, chapterCount int, source string) (json.RawMessage, error) {
	terminal, err := json.Marshal(map[string]any{
		"saved":            true,
		"type":             "expand_arc",
		"volume":           req.Volume,
		"arc":              req.Arc,
		"chapters":         chapterCount,
		"fallback":         true,
		"fallback_source":  source,
		"foundation_ready": true,
	})
	if err != nil {
		return nil, err
	}
	return json.Marshal(map[string]any{
		"output":          fmt.Sprintf("expand_arc fallback saved V%d A%d with %d chapters", req.Volume, req.Arc, chapterCount),
		"terminal_result": json.RawMessage(terminal),
		"fallback":        true,
	})
}

func marshalWriterCommitFallbackResult(chapter int, terminal json.RawMessage) (json.RawMessage, error) {
	return json.Marshal(map[string]any{
		"output":          fmt.Sprintf("writer commit fallback saved chapter %d", chapter),
		"terminal_result": terminal,
		"fallback":        true,
		"fallback_type":   "writer_commit",
	})
}
