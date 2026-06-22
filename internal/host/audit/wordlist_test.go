package audit

import (
	"os"
	"path/filepath"
	"testing"
	"testing/fstest"
)

func TestLoadWordlistMergesSourcesInOverrideOrder(t *testing.T) {
	dir := t.TempDir()
	globalPath := filepath.Join(dir, "global.txt")
	projectPath := filepath.Join(dir, "project.txt")
	if err := os.WriteFile(globalPath, []byte("[全局]\n外挂词\n重复词\n"), 0o644); err != nil {
		t.Fatalf("WriteFile global: %v", err)
	}
	if err := os.WriteFile(projectPath, []byte("[项目]\n项目词\n重复词\n"), 0o644); err != nil {
		t.Fatalf("WriteFile project: %v", err)
	}

	wl := LoadWordlist(LoadOptions{
		BuiltinFS: fstest.MapFS{
			"default.txt": {Data: []byte("[内置]\n海洛因\n重复词\n")},
		},
		HomePath:    globalPath,
		ProjectPath: projectPath,
	})

	if got, want := wl.Words(), 4; got != want {
		t.Fatalf("Words() = %d, want %d", got, want)
	}
	if got := wl.words["重复词"]; got != "项目" {
		t.Fatalf("重复词 category = %q, want 项目", got)
	}
	wantSources := []string{"builtin", "global", "project"}
	if len(wl.Sources()) != len(wantSources) {
		t.Fatalf("Sources() = %v, want %v", wl.Sources(), wantSources)
	}
	for i, want := range wantSources {
		if wl.Sources()[i] != want {
			t.Fatalf("Sources()[%d] = %q, want %q", i, wl.Sources()[i], want)
		}
	}
}
