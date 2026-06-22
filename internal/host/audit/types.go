// Package audit 实现对已完成章节的合规敏感词扫描。
//
// 设计取向（与 exp 导出一致）：
//   - 纯本地确定性扫描，零 LLM 开销，可随时重跑
//   - 只读 store（章节终稿 + premise），不动 Progress / Checkpoint
//   - 报告落盘 meta/compliance_report.json，供 TUI 展示与外部工具消费
//
// 词表是平台审核的"最大公约数"基线，内置只收硬词条；平台差异
// 由用户词表（全局 ~/.ainovel/audit_words.txt + 项目 ./audit_words.txt）补齐。
package audit

import "time"

// Finding 是单条命中记录。
type Finding struct {
	Chapter  int    `json:"chapter"`  // 0 = premise（非章节正文）
	Category string `json:"category"` // 词表分类名
	Word     string `json:"word"`     // 命中的词条
	Count    int    `json:"count"`    // 本章命中次数
	Snippet  string `json:"snippet"`  // 首次命中的上下文片段（前后各 snippetRadius 字）
}

// Report 是一次扫描的完整结果。
type Report struct {
	Schema          string    `json:"schema"` // 报告格式版本
	GeneratedAt     time.Time `json:"generated_at"`
	ScannedChapters int       `json:"scanned_chapters"` // 实际扫描的章节数（不含 premise）
	WordCount       int       `json:"word_count"`       // 合并去重后的词条总数
	Sources         []string  `json:"sources"`          // 实际生效的词表来源
	Findings        []Finding `json:"findings"`         // 按章节升序、同章按分类排序
}

// ReportSchema 当前报告格式版本。
const ReportSchema = "compliance_report.v1"

// Clean 返回报告是否零命中。
func (r *Report) Clean() bool { return len(r.Findings) == 0 }
