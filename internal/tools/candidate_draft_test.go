package tools

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/voocel/ainovel-cli/internal/store"
)

func TestCandidateDraftSelectionCopiesWinnerToDraft(t *testing.T) {
	dir := t.TempDir()
	s := store.NewStore(dir)
	if err := s.Init(); err != nil {
		t.Fatalf("Init: %v", err)
	}
	if err := s.Progress.Init("test", 10); err != nil {
		t.Fatalf("InitProgress: %v", err)
	}

	draftTool := NewDraftCandidateChapterTool(s)
	writeCandidate(t, draftTool, 1, "alpha", "结构推进型", "Alpha 版本正文。")
	writeCandidate(t, draftTool, 1, "beta", "强钩子型", "Beta 版本正文。")

	reader := NewReadCandidateDraftsTool(s)
	raw, err := reader.Execute(context.Background(), []byte(`{"chapter":1}`))
	if err != nil {
		t.Fatalf("Read candidates: %v", err)
	}
	var readOut struct {
		Chapter    int `json:"chapter"`
		Candidates []struct {
			WriterID  string `json:"writer_id"`
			WordCount int    `json:"word_count"`
			Content   string `json:"content"`
		} `json:"candidates"`
	}
	if err := json.Unmarshal(raw, &readOut); err != nil {
		t.Fatalf("Unmarshal read output: %v", err)
	}
	if len(readOut.Candidates) != 2 {
		t.Fatalf("expected 2 candidates, got %+v", readOut.Candidates)
	}

	selectTool := NewSelectCandidateDraftTool(s)
	args, _ := json.Marshal(map[string]any{
		"chapter":   1,
		"winner_id": "beta",
		"scores": []map[string]any{
			{"writer_id": "alpha", "score": 82, "comment": "结构稳，但钩子弱"},
			{"writer_id": "beta", "score": 91, "comment": "章末钩子更强"},
		},
		"rationale":      "beta 的悬念和推进更适合当前章。",
		"revision_brief": "保留 beta 主线，提交前补强角色动机。",
	})
	raw, err = selectTool.Execute(context.Background(), args)
	if err != nil {
		t.Fatalf("Select candidate: %v", err)
	}
	var selectOut struct {
		Selected      bool   `json:"selected"`
		WinnerID      string `json:"winner_id"`
		RevisionBrief string `json:"revision_brief"`
	}
	if err := json.Unmarshal(raw, &selectOut); err != nil {
		t.Fatalf("Unmarshal select output: %v", err)
	}
	if !selectOut.Selected || selectOut.WinnerID != "beta" {
		t.Fatalf("unexpected select output: %+v", selectOut)
	}

	draft, err := s.Drafts.LoadDraft(1)
	if err != nil {
		t.Fatalf("Load formal draft: %v", err)
	}
	if draft != "Beta 版本正文。" {
		t.Fatalf("formal draft = %q, want beta content", draft)
	}
	selection, err := s.Drafts.LoadCandidateSelection(1)
	if err != nil {
		t.Fatalf("LoadCandidateSelection: %v", err)
	}
	if selection == nil || selection.WinnerID != "beta" || selection.RevisionBrief == "" {
		t.Fatalf("selection not persisted correctly: %+v", selection)
	}
}

func writeCandidate(t *testing.T, tool *DraftCandidateChapterTool, chapter int, writerID, persona, content string) {
	t.Helper()
	args, _ := json.Marshal(map[string]any{
		"chapter":     chapter,
		"writer_id":   writerID,
		"writer_name": writerID,
		"persona":     persona,
		"content":     content,
	})
	if _, err := tool.Execute(context.Background(), args); err != nil {
		t.Fatalf("write candidate %s: %v", writerID, err)
	}
}
