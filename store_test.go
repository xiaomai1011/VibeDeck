package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRenderReadmeRebasesAndSanitizes(t *testing.T) {
	p := &Project{
		FullName:      "example/demo",
		DefaultBranch: "main",
		Readme: "# 标题\n\n" +
			"![截图](docs/shot.png)\n\n" +
			"[指南](docs/guide.md)\n\n" +
			`<script>alert("x")</script>` + "\n\n" +
			`<img src="logo.png" onerror="alert(1)">`,
	}
	html := RenderReadme(p)
	if !strings.Contains(html, `https://raw.githubusercontent.com/example/demo/main/docs/shot.png`) {
		t.Fatalf("image not rebased:\n%s", html)
	}
	if !strings.Contains(html, `https://github.com/example/demo/blob/main/docs/guide.md`) {
		t.Fatalf("link not rebased:\n%s", html)
	}
	if strings.Contains(strings.ToLower(html), "script") || strings.Contains(html, "onerror") {
		t.Fatalf("unsafe markup survived:\n%s", html)
	}
	if !strings.Contains(html, `target="_blank"`) || !strings.Contains(html, `rel="noreferrer noopener"`) {
		t.Fatalf("external link hardening missing:\n%s", html)
	}
}

func TestRenderReadmeEmpty(t *testing.T) {
	if got := RenderReadme(&Project{Readme: "  \n"}); got != "" {
		t.Fatalf("empty readme = %q", got)
	}
}

func TestSeedIsUsable(t *testing.T) {
	state, err := stateFromSeed()
	if err != nil {
		t.Fatal(err)
	}
	if len(state.Projects) != 8 {
		t.Fatalf("projects = %d, want 8", len(state.Projects))
	}
	seen := map[int64]bool{}
	for _, p := range state.Projects {
		if p.ID == 0 || p.Name == "" || p.FullName == "" || p.URL == "" {
			t.Fatalf("incomplete project: %+v", p)
		}
		if seen[p.ID] {
			t.Fatalf("duplicate id %d", p.ID)
		}
		seen[p.ID] = true
		if !p.Stage.Valid() {
			t.Fatalf("%s has invalid stage %q", p.Name, p.Stage)
		}
		if len(p.Activity) != 12 {
			t.Fatalf("%s activity = %d weeks", p.Name, len(p.Activity))
		}
		if p.Health <= 0 || p.HealthGrade == "" {
			t.Fatalf("%s health not computed: %d/%s", p.Name, p.Health, p.HealthGrade)
		}
		if strings.TrimSpace(p.Readme) == "" {
			t.Fatalf("%s has no synthetic README", p.Name)
		}
	}
}

func TestLoadStateSeedsMissingFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "vibedeck.json")
	store := openJSONStore(dir, false)
	defer store.Close()
	state, err := store.Load(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if state.Version != 2 || len(state.Projects) != 8 {
		t.Fatalf("unexpected seed")
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("seed was not persisted: %v", err)
	}
}

func TestLoadStatePreservesCorruptFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "vibedeck.json")
	if err := os.WriteFile(path, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	store := openJSONStore(dir, false)
	defer store.Close()
	if state, err := store.Load(context.Background()); err == nil || state != nil {
		t.Fatalf("corrupt state accepted: %v", err)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "{not json" {
		t.Fatalf("original modified: %v", err)
	}
	matches, err := filepath.Glob(path + ".corrupt-*")
	if err != nil || len(matches) != 1 {
		t.Fatalf("backup files = %v, err = %v", matches, err)
	}
}

func TestNormalizeStateDefaultsAndCaps(t *testing.T) {
	longCommits := make([]Commit, 40)
	state := &appState{Projects: []*Project{{
		Name: "x", Stage: "unknown", Commits: longCommits,
		Activity: []int{1},
	}}}
	normalizeState(state)
	p := state.Projects[0]
	if p.Stage != StageBuilding || len(p.Commits) != 30 {
		t.Fatalf("stage=%q commits=%d", p.Stage, len(p.Commits))
	}
	if len(p.Activity) != 12 || p.Activity[11] != 1 {
		t.Fatalf("activity = %v", p.Activity)
	}
	if p.Tags == nil || p.Topics == nil || p.Releases == nil || p.Languages == nil {
		t.Fatal("empty slices or maps not initialized")
	}
}

func TestSaveStateAtomic(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "nested", "vibedeck.json")
	state := &appState{Version: 0, CreatedAt: time.Now()}
	if err := saveState(path, state); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal(err)
	}
	if stages := workspaceStages(t, path); len(stages) != 0 {
		t.Fatalf("staging files were left behind: %v", stages)
	}
}

func TestSaveStateRejectsChangedStagingFile(t *testing.T) {
	for _, scenario := range []struct {
		name   string
		mutate func(string) error
	}{
		{"truncated", func(path string) error { return os.Truncate(path, 1) }},
		{"replaced", func(path string) error {
			if err := os.Rename(path, path+".moved"); err != nil {
				return err
			}
			return os.WriteFile(path, []byte("external replacement"), 0o600)
		}},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "vibedeck.json")
			if err := saveState(path, &appState{Settings: Settings{Username: "original"}}); err != nil {
				t.Fatal(err)
			}
			original, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			next := &appState{Settings: Settings{Username: "updated"}}
			var staged string
			_, err = saveStateChecked(path, next, nil, nil, workspaceSaveOps{beforeCheck: func(tmp string) error {
				staged = tmp
				return scenario.mutate(tmp)
			}})
			if !errors.Is(err, ErrDataChanged) {
				t.Fatalf("save reported %v after a staging file change", err)
			}
			current, err := os.ReadFile(path)
			if err != nil || !bytes.Equal(current, original) || next.Version != 0 {
				t.Fatalf("save changed the original workspace or published the next state: %v", err)
			}
			if scenario.name == "replaced" {
				data, err := os.ReadFile(staged)
				if err != nil || string(data) != "external replacement" {
					t.Fatalf("save removed another writer's data: %v", err)
				}
			} else if stages := workspaceStages(t, path); len(stages) != 0 {
				t.Fatalf("failed save left its staging file: %v", stages)
			}
		})
	}
}
