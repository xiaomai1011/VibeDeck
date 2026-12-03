package main

import (
	"bytes"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"
)

func TestAF5StaleProjectMetaDoesNotSave(t *testing.T) {
	for _, tc := range []struct {
		name string
		edit func(*ProjectMetaInput)
	}{
		{"newer pin", func(in *ProjectMetaInput) { in.Pinned = true }},
		{"newer note", func(in *ProjectMetaInput) { in.Notes = "newer fixture note" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := testSyncService(t, &Project{ID: 11, Stage: StageBuilding, Notes: "initial fixture note"})
			original, err := s.GetProject(11)
			if err != nil {
				t.Fatal(err)
			}
			newer := ProjectMetaInput{ID: 11, Stage: StageBuilding, Notes: original.Project.Notes}
			tc.edit(&newer)
			// An existing caller omits the revision and can still save.
			legacy, err := s.SaveProjectMeta(newer)
			if err != nil {
				t.Fatalf("legacy save: %v", err)
			}
			if legacy.Project.Pinned != newer.Pinned || legacy.Project.Notes != newer.Notes || legacy.Project.ManualRevision == original.Project.ManualRevision {
				t.Fatal("legacy save did not return the newer manual metadata and revision")
			}
			before, err := os.ReadFile(s.path)
			if err != nil {
				t.Fatal(err)
			}
			committed := s.state
			stale := ProjectMetaInput{ID: 11, Stage: StagePaused, Notes: original.Project.Notes, IfUnchanged: original.Project.ManualRevision}
			if _, err := s.SaveProjectMeta(stale); err == nil || err.Error() != "项目手动信息已变更，保存冲突。请重新加载后再试。" {
				t.Fatalf("expected a fixed conflict error, got %v", err)
			}
			after, err := os.ReadFile(s.path)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(after, before) || s.state != committed || s.state.Projects[0].Pinned != newer.Pinned || s.state.Projects[0].Notes != newer.Notes {
				t.Fatal("conflict changed the committed workspace or the in-memory project")
			}
		})
	}
}

func TestAF5ManualRevisionFields(t *testing.T) {
	now := time.Date(2026, 11, 24, 0, 0, 0, 0, time.UTC)
	p := Project{ID: 11, Stage: StageBuilding, Tags: []string{"演示"}, Notes: "fixture", NextStep: "review"}
	revision := projectCard(&p, now).ManualRevision
	if !regexp.MustCompile(`^[0-9a-f]{64}$`).MatchString(revision) {
		t.Fatalf("invalid manual revision %q", revision)
	}
	for _, tc := range []struct {
		name string
		edit func(*Project)
	}{
		{"id", func(p *Project) { p.ID++ }},
		{"example", func(p *Project) { p.Example = true }},
		{"stage", func(p *Project) { p.Stage = StagePaused }},
		{"tags", func(p *Project) { p.Tags = []string{"新版"} }},
		{"notes", func(p *Project) { p.Notes += " revised" }},
		{"next step", func(p *Project) { p.NextStep += " again" }},
		{"pinned", func(p *Project) { p.Pinned = true }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			changed := p
			tc.edit(&changed)
			if got := projectCard(&changed, now).ManualRevision; got == revision {
				t.Fatal("changing this field did not change the revision")
			}
		})
	}
	p.Tags = nil
	nilTags := projectCard(&p, now).ManualRevision
	p.Tags = []string{}
	if got := projectCard(&p, now).ManualRevision; got != nilTags {
		t.Fatal("nil and empty tags yielded different revisions")
	}
}

func TestAF5SaveUsingRevisionAfterSyncFieldsChange(t *testing.T) {
	p := &Project{ID: 11, Stage: StageBuilding, Tags: []string{"demo"}}
	s := testSyncService(t, p)
	original, err := s.GetSnapshot()
	if err != nil {
		t.Fatal(err)
	}
	revision := original.Projects[0].ManualRevision
	now := time.Date(2026, 11, 24, 0, 0, 0, 0, time.UTC)
	synced := mergeProject(ghRepo{ID: 11, Name: "renamed", Stars: 7, UpdatedAt: now}, FetchMeta{}, repoDetail{}, p, now)
	synced.Readme = "# Synced README"
	synced.Commits = []Commit{{SHA: "sync-fixture", Date: now}}
	s.state.Projects[0] = synced
	detail, err := s.GetProject(11)
	if err != nil {
		t.Fatal(err)
	}
	if detail.Project.ManualRevision != revision || detail.Project.Name != "renamed" || detail.Project.Stars != 7 {
		t.Fatal("sync-only changes did not preserve the snapshot revision")
	}
	in := ProjectMetaInput{ID: 11, Stage: StagePaused, Tags: []string{"demo"}, Notes: "new note", IfUnchanged: revision + "\n"}
	if _, err := s.SaveProjectMeta(in); err == nil || !strings.Contains(err.Error(), "保存冲突") {
		t.Fatalf("revision with a trailing newline did not conflict: %v", err)
	}
	in.IfUnchanged = revision
	saved, err := s.SaveProjectMeta(in)
	if err != nil {
		t.Fatalf("save after sync-only changes: %v", err)
	}
	if saved.Project.Stars != 7 || saved.Project.Notes != "new note" || saved.Project.ManualRevision == revision {
		t.Fatal("guarded save did not preserve synced fields and return the new revision")
	}
}
