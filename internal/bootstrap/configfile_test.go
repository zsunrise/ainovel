package bootstrap

import (
	"path/filepath"
	"testing"

	"github.com/voocel/ainovel-cli/internal/domain"
)

func TestMergeConfigOverlaysWritingContest(t *testing.T) {
	base := Config{Style: "default"}
	overlay := Config{
		WritingContest: domain.WritingContestConfig{
			Enabled: true,
			Writers: []domain.WriterPersona{
				{ID: "plot", Name: "结构推进型", Persona: "重视因果推进。"},
				{ID: "hook", Name: "强钩子型", Persona: "重视章末追读。"},
			},
			ReviewerPersona: "选择最适合继续修订提交的一稿。",
		},
	}

	got := mergeConfig(base, overlay)

	if !got.WritingContest.Enabled {
		t.Fatal("WritingContest.Enabled = false, want true")
	}
	if len(got.WritingContest.Writers) != 2 {
		t.Fatalf("len(WritingContest.Writers) = %d, want 2", len(got.WritingContest.Writers))
	}
	if got.WritingContest.Writers[0].ID != "plot" {
		t.Fatalf("first writer ID = %q, want plot", got.WritingContest.Writers[0].ID)
	}
	if got.WritingContest.ReviewerPersona == "" {
		t.Fatal("ReviewerPersona is empty, want overlay value")
	}
}

func TestMergeConfigOverlaysReasoningEffort(t *testing.T) {
	base := Config{
		ReasoningEffort: "medium",
		Roles: map[string]RoleConfig{
			"architect": {
				Provider:        "openai-responses",
				Model:           "gpt-5.1",
				ReasoningEffort: "medium",
			},
		},
	}
	overlay := Config{
		ReasoningEffort: "high",
		Roles: map[string]RoleConfig{
			"architect": {ReasoningEffort: "high"},
		},
	}

	got := mergeConfig(base, overlay)

	if got.ReasoningEffort != "high" {
		t.Fatalf("ReasoningEffort = %q, want high", got.ReasoningEffort)
	}
	rc := got.Roles["architect"]
	if rc.Provider != "openai-responses" || rc.Model != "gpt-5.1" {
		t.Fatalf("role model should be preserved, got %+v", rc)
	}
	if rc.ReasoningEffort != "high" {
		t.Fatalf("role ReasoningEffort = %q, want high", rc.ReasoningEffort)
	}
}

func TestConfigExampleParses(t *testing.T) {
	path := filepath.Join("..", "..", "config.example.jsonc")
	if _, err := LoadConfigFile(path); err != nil {
		t.Fatalf("LoadConfigFile(%s) returned error: %v", path, err)
	}
}
