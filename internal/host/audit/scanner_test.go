package audit

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/voocel/ainovel-cli/internal/store"
)

func TestRunScansPremiseAndCompletedChaptersAndPersistsReport(t *testing.T) {
	s := store.NewStore(t.TempDir())
	if err := s.Init(); err != nil {
		t.Fatalf("Init: %v", err)
	}
	if err := s.Progress.Init("test", 10); err != nil {
		t.Fatalf("Progress.Init: %v", err)
	}
	if err := s.Outline.SavePremise("故事前提里出现项目词。"); err != nil {
		t.Fatalf("SavePremise: %v", err)
	}
	chapterText := "第一章含海洛因。\n第二次海洛因出现。"
	if err := s.Drafts.SaveFinalChapter(1, chapterText); err != nil {
		t.Fatalf("SaveFinalChapter: %v", err)
	}
	if err := s.Progress.MarkChapterComplete(1, len([]rune(chapterText)), "", ""); err != nil {
		t.Fatalf("MarkChapterComplete: %v", err)
	}

	now := time.Date(2026, 6, 11, 8, 0, 0, 0, time.UTC)
	report, err := Run(context.Background(), Deps{
		Store: s,
		Wordlist: &Wordlist{
			words:   map[string]string{"海洛因": "毒品违禁", "项目词": "项目词表"},
			sources: []string{"test"},
		},
		Now: func() time.Time { return now },
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}

	if report.Schema != ReportSchema {
		t.Fatalf("Schema = %q, want %q", report.Schema, ReportSchema)
	}
	if !report.GeneratedAt.Equal(now) {
		t.Fatalf("GeneratedAt = %s, want %s", report.GeneratedAt, now)
	}
	if report.ScannedChapters != 1 {
		t.Fatalf("ScannedChapters = %d, want 1", report.ScannedChapters)
	}
	if len(report.Findings) != 2 {
		t.Fatalf("Findings = %+v, want 2 findings", report.Findings)
	}
	byWord := map[string]Finding{}
	for _, finding := range report.Findings {
		byWord[finding.Word] = finding
	}
	if got := byWord["项目词"]; got.Chapter != 0 || got.Count != 1 {
		t.Fatalf("premise finding = %+v, want chapter=0 count=1", got)
	}
	if got := byWord["海洛因"]; got.Chapter != 1 || got.Count != 2 || !strings.Contains(got.Snippet, "海洛因") {
		t.Fatalf("chapter finding = %+v, want chapter=1 count=2 with snippet", got)
	}

	data, err := os.ReadFile(filepath.Join(s.Dir(), "meta", "compliance_report.json"))
	if err != nil {
		t.Fatalf("Read persisted report: %v", err)
	}
	var persisted Report
	if err := json.Unmarshal(data, &persisted); err != nil {
		t.Fatalf("Unmarshal persisted report: %v", err)
	}
	if persisted.Schema != ReportSchema || len(persisted.Findings) != 2 {
		t.Fatalf("persisted report = %+v, want schema and findings", persisted)
	}
}
