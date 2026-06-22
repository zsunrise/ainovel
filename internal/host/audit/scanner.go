package audit

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	storepkg "github.com/voocel/ainovel-cli/internal/store"
)

// snippetRadius 命中上下文片段在命中词两侧各保留的字符数（rune）。
const snippetRadius = 18

// Deps 注入扫描所需依赖。
type Deps struct {
	Store    *storepkg.Store
	Wordlist *Wordlist
	// Now 可注入便于测试；nil 用 time.Now。
	Now func() time.Time
}

// Run 扫描 premise + 全部已完成章节，返回报告并落盘 meta/compliance_report.json。
//
// 与 exp.Run 同语义：只读创作产物，写报告文件，不要求 Coordinator 空闲。
func Run(ctx context.Context, deps Deps) (*Report, error) {
	if deps.Store == nil {
		return nil, fmt.Errorf("store is required")
	}
	if deps.Wordlist == nil || deps.Wordlist.Words() == 0 {
		return nil, fmt.Errorf("词表为空：内置词表加载失败且无用户词表")
	}
	now := deps.Now
	if now == nil {
		now = time.Now
	}

	report := &Report{
		Schema:      ReportSchema,
		GeneratedAt: now(),
		WordCount:   deps.Wordlist.Words(),
		Sources:     deps.Wordlist.Sources(),
	}

	// premise 也在送审材料里（简介/申报缘故），命中记为 chapter=0。
	if premise, _ := deps.Store.Outline.LoadPremise(); premise != "" {
		report.Findings = append(report.Findings, scanText(0, premise, deps.Wordlist)...)
	}

	progress, err := deps.Store.Progress.Load()
	if err != nil {
		return nil, fmt.Errorf("load progress: %w", err)
	}
	if progress != nil {
		chapters := append([]int(nil), progress.CompletedChapters...)
		sort.Ints(chapters)
		for _, ch := range chapters {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			text, err := deps.Store.Drafts.LoadChapterText(ch)
			if err != nil || text == "" {
				continue // 缺章不算错误：progress 与磁盘的偏差由 CheckConsistency 负责
			}
			report.ScannedChapters++
			report.Findings = append(report.Findings, scanText(ch, text, deps.Wordlist)...)
		}
	}

	sortFindings(report.Findings)
	if err := deps.Store.World.SaveComplianceReport(report); err != nil {
		return nil, fmt.Errorf("save report: %w", err)
	}
	return report, nil
}

// scanText 在单段文本里查找全部词条，按词条聚合为 Finding。
// 词条量级在千以内、章节 3k-5k 字，朴素 strings 扫描足够快，不引 Aho-Corasick。
func scanText(chapter int, text string, wl *Wordlist) []Finding {
	var out []Finding
	for word, category := range wl.words {
		count := strings.Count(text, word)
		if count == 0 {
			continue
		}
		out = append(out, Finding{
			Chapter:  chapter,
			Category: category,
			Word:     word,
			Count:    count,
			Snippet:  snippetAround(text, word),
		})
	}
	return out
}

// snippetAround 取首次命中位置前后 snippetRadius 个 rune 的上下文。
func snippetAround(text, word string) string {
	idx := strings.Index(text, word)
	if idx < 0 {
		return ""
	}
	runes := []rune(text)
	// byte index → rune index
	runeIdx := len([]rune(text[:idx]))
	start := runeIdx - snippetRadius
	if start < 0 {
		start = 0
	}
	end := runeIdx + len([]rune(word)) + snippetRadius
	if end > len(runes) {
		end = len(runes)
	}
	snippet := string(runes[start:end])
	snippet = strings.ReplaceAll(snippet, "\n", " ")
	prefix, suffix := "", ""
	if start > 0 {
		prefix = "…"
	}
	if end < len(runes) {
		suffix = "…"
	}
	return prefix + snippet + suffix
}

// sortFindings 按章节升序，同章按分类、词条排序，保证报告稳定可 diff。
func sortFindings(fs []Finding) {
	sort.Slice(fs, func(i, j int) bool {
		if fs[i].Chapter != fs[j].Chapter {
			return fs[i].Chapter < fs[j].Chapter
		}
		if fs[i].Category != fs[j].Category {
			return fs[i].Category < fs[j].Category
		}
		return fs[i].Word < fs[j].Word
	})
}
