package tui

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/voocel/ainovel-cli/internal/host"
	"github.com/voocel/ainovel-cli/internal/host/audit"
)

// auditDoneMsg 是 /audit 命令的最终结果。
// 与 /export 同模式：本地确定性扫描没有中间进度，goroutine 跑完一次性回投。
type auditDoneMsg struct {
	report *audit.Report
	err    error
}

// startAudit 返回执行合规扫描的 tea.Cmd。
func startAudit(rt *host.Host) tea.Cmd {
	return func() tea.Msg {
		// 500 章 × 朴素扫描在数秒内完成；60s 兜底防词表异常膨胀时卡死 UI。
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		report, err := rt.Audit(ctx)
		return auditDoneMsg{report: report, err: err}
	}
}

// formatAuditResult 把报告渲染成事件 Summary（单行）与 Detail（命中明细）。
func formatAuditResult(r *audit.Report) (summary, detail string) {
	if r.Clean() {
		return fmt.Sprintf("✓ 合规扫描通过：%d 章 / %d 词条无命中（词表：%s）",
			r.ScannedChapters, r.WordCount, strings.Join(r.Sources, "+")), ""
	}

	chapterSet := make(map[int]struct{})
	categoryCount := make(map[string]int)
	for _, f := range r.Findings {
		chapterSet[f.Chapter] = struct{}{}
		categoryCount[f.Category] += f.Count
	}
	categories := make([]string, 0, len(categoryCount))
	for c := range categoryCount {
		categories = append(categories, c)
	}
	sort.Strings(categories)
	catParts := make([]string, 0, len(categories))
	for _, c := range categories {
		catParts = append(catParts, fmt.Sprintf("%s×%d", c, categoryCount[c]))
	}

	summary = fmt.Sprintf("⚠ 合规扫描发现 %d 处风险（%d 个章节；%s），明细见 meta/compliance_report.json",
		len(r.Findings), len(chapterSet), strings.Join(catParts, "，"))

	var b strings.Builder
	for _, f := range r.Findings {
		loc := fmt.Sprintf("第%d章", f.Chapter)
		if f.Chapter == 0 {
			loc = "premise"
		}
		fmt.Fprintf(&b, "%s [%s] %q ×%d：%s\n", loc, f.Category, f.Word, f.Count, f.Snippet)
	}
	return summary, strings.TrimRight(b.String(), "\n")
}
