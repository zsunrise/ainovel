package bootstrap

import "testing"

func TestNewSetupConfigEnablesWritingContest(t *testing.T) {
	cfg := newSetupConfig("openai-responses", "gpt-5.1", ProviderConfig{
		APIKey: "sk-test",
	})

	if cfg.ReasoningEffort != "high" {
		t.Fatalf("ReasoningEffort = %q, want high", cfg.ReasoningEffort)
	}
	if !cfg.WritingContest.Enabled {
		t.Fatal("WritingContest.Enabled = false, want true")
	}
	if len(cfg.WritingContest.Writers) < 2 {
		t.Fatalf("len(WritingContest.Writers) = %d, want at least 2", len(cfg.WritingContest.Writers))
	}
	if cfg.WritingContest.Writers[0].ID == "" || cfg.WritingContest.Writers[0].Persona == "" {
		t.Fatalf("default writer is incomplete: %+v", cfg.WritingContest.Writers[0])
	}
	if cfg.WritingContest.ReviewerPersona == "" {
		t.Fatal("ReviewerPersona is empty")
	}
}
