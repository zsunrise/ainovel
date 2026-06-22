package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/voocel/ainovel-cli/internal/host/audit"
)

func TestAuditCommandIsRegistered(t *testing.T) {
	spec, ok := commandRegistryInstance().Find("audit")
	if !ok {
		t.Fatal("expected /audit command to be registered")
	}
	if spec.Group != "analysis" || !spec.AutoExecute {
		t.Fatalf("unexpected /audit spec: %+v", spec)
	}
	if !hasPaletteItem(builtinCommandItems(), "audit") {
		t.Fatal("expected /audit in command palette")
	}
}

func TestHandleAuditDoneMessageEmitsRiskEvent(t *testing.T) {
	m := Model{eventIndex: map[string]int{}}
	next, _, handled := m.handleRuntimeMsg(auditDoneMsg{report: &audit.Report{
		Schema:          audit.ReportSchema,
		GeneratedAt:     time.Now(),
		ScannedChapters: 1,
		WordCount:       1,
		Sources:         []string{"test"},
		Findings: []audit.Finding{{
			Chapter:  1,
			Category: "毒品违禁",
			Word:     "海洛因",
			Count:    2,
			Snippet:  "含海洛因的片段",
		}},
	}})
	if !handled {
		t.Fatal("auditDoneMsg should be handled")
	}
	got := next.(Model)
	if len(got.events) != 1 {
		t.Fatalf("events = %+v, want one event", got.events)
	}
	ev := got.events[0]
	if ev.Category != "SYSTEM" || ev.Level != "warn" {
		t.Fatalf("event = %+v, want SYSTEM warn", ev)
	}
	if !strings.Contains(ev.Summary, "合规扫描发现") || !strings.Contains(ev.Detail, "海洛因") {
		t.Fatalf("unexpected audit event summary/detail: %+v", ev)
	}
}
