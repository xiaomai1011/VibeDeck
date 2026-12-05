package deck

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

func curationFields(repo, readme, commits, releases DataQuality) *ProjectFieldStates {
	return &ProjectFieldStates{
		Repo: FieldState{Quality: repo}, Readme: FieldState{Quality: readme},
		Commits: FieldState{Quality: commits}, Releases: FieldState{Quality: releases},
	}
}

func TestManualRevisionIncludesCurationFields(t *testing.T) {
	base := Project{ID: 11, Stage: StageBuilding}
	revision := base.manualRevision()
	for _, tc := range []struct {
		name string
		edit func(*Project)
	}{
		{"focus", func(p *Project) { p.Focus = true }},
		{"blocked", func(p *Project) { p.Blocked = true }},
		{"blocker note", func(p *Project) { p.BlockerNote = "等待评审" }},
		{"local path", func(p *Project) { p.LocalPath = "D:/repos/example" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			changed := base
			tc.edit(&changed)
			if changed.manualRevision() == revision {
				t.Fatal("changing this field did not change the manual revision")
			}
		})
	}
	if len(revision) != 64 || strings.ToLower(revision) != revision {
		t.Fatalf("invalid revision %q", revision)
	}
}

func TestSaveProjectMetaCurationFields(t *testing.T) {
	s := testSyncService(t,
		&Project{ID: 1, Stage: StageBuilding, Tags: []string{}},
		&Project{ID: 2, Stage: StageBuilding, Tags: []string{}},
		&Project{ID: 3, Stage: StageBuilding, Tags: []string{}},
		&Project{ID: 4, Stage: StageBuilding, Tags: []string{}},
	)
	yes, no := true, false
	for id := int64(1); id <= 3; id++ {
		if _, err := s.SaveProjectMeta(ProjectMetaInput{ID: id, Stage: StageBuilding, Focus: &yes}); err != nil {
			t.Fatalf("focus project %d: %v", id, err)
		}
	}
	if _, err := s.SaveProjectMeta(ProjectMetaInput{ID: 4, Stage: StageBuilding, Focus: &yes}); err == nil ||
		err.Error() != "最多同时聚焦 3 个项目，请先取消一个聚焦项目。" {
		t.Fatalf("focus limit error = %v", err)
	}
	if _, err := s.SaveProjectMeta(ProjectMetaInput{ID: 1, Stage: StageBuilding, Focus: &yes}); err != nil {
		t.Fatalf("re-saving an already focused project was rejected: %v", err)
	}
	if _, err := s.SaveProjectMeta(ProjectMetaInput{ID: 1, Stage: StageBuilding, Focus: &no}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SaveProjectMeta(ProjectMetaInput{ID: 4, Stage: StageBuilding, Focus: &yes}); err != nil {
		t.Fatalf("focus slot was not released: %v", err)
	}

	note := strings.Repeat("阻", 400)
	blocked := true
	detail, err := s.SaveProjectMeta(ProjectMetaInput{ID: 2, Stage: StageBuilding, Blocked: &blocked, BlockerNote: &note})
	if err != nil {
		t.Fatal(err)
	}
	if !detail.Project.Blocked || len([]rune(detail.Project.BlockerNote)) != 300 {
		t.Fatalf("blocker fields = %+v, note runes=%d", detail.Project, len([]rune(detail.Project.BlockerNote)))
	}
	// Nil pointers preserve both the focus limit state and blocker fields.
	detail, err = s.SaveProjectMeta(ProjectMetaInput{ID: 2, Stage: StageBuilding})
	if err != nil {
		t.Fatal(err)
	}
	if !detail.Project.Blocked || detail.Project.BlockerNote == "" {
		t.Fatal("nil pointers did not preserve blocker fields")
	}
	stored := s.state.Projects[1]
	if !stored.Focus || !stored.Blocked {
		t.Fatalf("focus/blocked state was not committed: %+v", stored)
	}
}

func TestProjectCardCurationAndMaintenanceSignals(t *testing.T) {
	now := fixedNow()
	for _, tc := range []struct {
		name string
		p    *Project
		want MaintenanceStatus
	}{
		{"archived wins", &Project{Archived: true, Blocked: true, Stage: StagePaused}, "archived"},
		{"blocked", &Project{Blocked: true, Stage: StagePaused}, "blocked"},
		{"paused", &Project{Stage: StagePaused, PushedAt: now, Fields: curationFields(QualityConfirmed, QualityUnknown, QualityUnknown, QualityUnknown)}, "paused"},
		{"recent push", &Project{PushedAt: now.AddDate(0, 0, -10), Fields: curationFields(QualityConfirmed, QualityUnknown, QualityUnknown, QualityUnknown)}, "active"},
		{"steady", &Project{PushedAt: now.AddDate(0, 0, -60), Fields: curationFields(QualityConfirmed, QualityUnknown, QualityUnknown, QualityUnknown)}, "steady"},
		{"drifting", &Project{PushedAt: now.AddDate(0, 0, -120), Fields: curationFields(QualityConfirmed, QualityUnknown, QualityUnknown, QualityUnknown)}, "drifting"},
		{"commit activity without recency", &Project{PushedAt: now.AddDate(0, 0, -120),
			Commits: []Commit{{Date: now.AddDate(0, 0, -2)}},
			Fields:  curationFields(QualityUnknown, QualityUnknown, QualityConfirmed, QualityUnknown)}, "active"},
		{"unknown", &Project{PushedAt: now.AddDate(0, 0, -120), Fields: curationFields(QualityUnknown, QualityUnknown, QualityUnknown, QualityUnknown)}, "unknown"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := projectCard(tc.p, now).MaintenanceStatus; got != tc.want {
				t.Fatalf("maintenance status = %q, want %q", got, tc.want)
			}
		})
	}

	release := Release{Tag: "v2.0.0", Name: "Second", PublishedAt: now}
	p := &Project{
		ID: 7, Name: "repo", FullName: "example/repo", Stage: StageBuilding, PushedAt: now,
		Focus: true, Blocked: true, BlockerNote: "等待评审", LocalPath: "D:/repos/repo",
		Releases: []Release{release, {Tag: "v1.0.0"}},
		Commits: []Commit{
			{Date: now.AddDate(0, 0, -5)},
			{Date: now.AddDate(0, 0, -40)},
		},
		Fields: &ProjectFieldStates{
			Repo: FieldState{Quality: QualityConfirmed}, Commits: FieldState{Quality: QualityConfirmed},
			Readme:   FieldState{Quality: QualityConfirmed, FetchStatus: FetchAbsentConfirmed},
			Releases: FieldState{Quality: QualityConfirmed},
		},
	}
	card := projectCard(p, now)
	if !card.Focus || !card.Blocked || card.BlockerNote != "等待评审" || card.LocalPath != "D:/repos/repo" {
		t.Fatalf("curation fields = %+v", card)
	}
	if card.ReadmeQuality != QualityConfirmed || !card.ReadmeAbsentConfirmed || card.ReleasesQuality != QualityConfirmed {
		t.Fatalf("quality signals = %+v", card)
	}
	if card.Commits30 != 1 {
		t.Fatalf("commits30 = %d, want 1", card.Commits30)
	}
	if card.LatestRelease == nil || card.LatestRelease.Tag != "v2.0.0" || card.MaintenanceStatus != "blocked" {
		t.Fatalf("release/maintenance = %+v, %q", card.LatestRelease, card.MaintenanceStatus)
	}
	if card.HasReadme {
		t.Fatal("absent README reported hasReadme")
	}

	invalid := &Project{Commits: []Commit{{Date: now}, {Date: time.Time{}}},
		Fields: curationFields(QualityConfirmed, QualityUnknown, QualityConfirmed, QualityUnknown)}
	if got := projectCard(invalid, now).Commits30; got != 0 {
		t.Fatalf("invalid commit evidence produced %d recent commits", got)
	}
	none := &Project{Fields: curationFields(QualityConfirmed, QualityUnknown, QualityConfirmed, QualityUnknown)}
	if card := projectCard(none, now); card.LatestRelease != nil {
		t.Fatalf("project without releases has latestRelease=%+v", card.LatestRelease)
	}
}

func TestComputeStatsCurationCounts(t *testing.T) {
	now := fixedNow()
	stats := ComputeStats([]*Project{
		{Focus: true, Blocked: true, LocalPath: "D:/one", Stage: StageBuilding},
		{Focus: true, LocalPath: "D:/two", Stage: StageBuilding},
		{Stage: StageBuilding},
	}, now)
	if stats.Focused != 2 || stats.Blocked != 1 || stats.LocalBound != 2 {
		t.Fatalf("curation stats = %+v", stats)
	}
}

func TestSnapshotSortsFocusedProjectsFirst(t *testing.T) {
	now := fixedNow()
	s := testSyncService(t,
		&Project{ID: 1, Pinned: true, PushedAt: now},
		&Project{ID: 2, Focus: true, PushedAt: now.AddDate(0, 0, -2)},
		&Project{ID: 3, Focus: true, PushedAt: now.AddDate(0, 0, -1)},
	)
	snapshot, err := s.GetSnapshot()
	if err != nil {
		t.Fatal(err)
	}
	want := []int64{3, 2, 1}
	if len(snapshot.Projects) != len(want) {
		t.Fatalf("got %d projects, want %d", len(snapshot.Projects), len(want))
	}
	for i, id := range want {
		if got := snapshot.Projects[i].ID; got != id {
			t.Errorf("project at position %d = %d, want %d", i, got, id)
		}
	}
}

func TestArchiveEditedExamplesPreservesFocusEdits(t *testing.T) {
	state, err := stateFromSeed()
	if err != nil {
		t.Fatal(err)
	}
	if archive := archiveEditedExamples(state); len(archive) != 0 {
		t.Fatalf("archived %d unedited examples", len(archive))
	}
	project := state.Projects[0]
	project.Focus = !project.Focus
	archive := archiveEditedExamples(state)
	if len(archive) != 1 || archive[0] != project {
		t.Fatalf("expected only the example with edited focus to be archived, got %v", archive)
	}
}

func TestSnapshotCanManageLocal(t *testing.T) {
	s := testSyncService(t, &Project{ID: 1, Stage: StageBuilding})
	snapshot, err := s.GetSnapshot()
	if err != nil {
		t.Fatal(err)
	}
	if !snapshot.CanManageLocal {
		t.Fatal("writable desktop workspace cannot manage local repositories")
	}
	s.isolatedPreview = true
	snapshot, err = s.GetSnapshot()
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.CanManageLocal {
		t.Fatal("isolated preview can manage local repositories")
	}
}

func TestWorkspaceMappingPreservesCurationFields(t *testing.T) {
	state := &appState{
		Version: dataVersion,
		Projects: []*Project{{
			ID: 1, Name: "repo", FullName: "example/repo", Stage: StageBuilding,
			Focus: true, Blocked: true, BlockerNote: "等待评审", LocalPath: "D:/repos/repo",
		}},
		ExampleArchive: []*Project{{
			ID: 2, FullName: "example/archived", Stage: StagePaused, Example: true, LocalPath: "D:/repos/archived",
		}},
	}
	assertWorkspaceRoundTrip(t, state)
	project := workspaceProjectFrom(state.Projects[0])
	if !project.Manual.Focus || !project.Manual.Blocked || project.Manual.BlockerNote != "等待评审" || project.Manual.LocalPath != "D:/repos/repo" {
		t.Fatalf("workspace manual mapping lost curation fields: %+v", project.Manual)
	}
	if roundTrip := project.project(); !roundTrip.Focus || !roundTrip.Blocked || roundTrip.LocalPath != "D:/repos/repo" {
		t.Fatalf("workspace project mapping lost curation fields: %+v", roundTrip)
	}
}

func TestWorkspaceExportRedactsLocalPaths(t *testing.T) {
	secret := "D:/private/secret-folder/repo"
	state := &appState{
		Version: dataVersion,
		Projects: []*Project{{
			ID: 1, Name: "repo", FullName: "example/repo", Stage: StageBuilding, LocalPath: secret,
		}},
		ExampleArchive: []*Project{{
			ID: 2, FullName: "example/archived", Stage: StagePaused, Example: true, LocalPath: secret + "-archive",
		}},
	}
	data, err := encodeWorkspaceExport(state, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(data, []byte("secret-folder")) {
		t.Fatal("export leaked a local directory path")
	}
	if state.Projects[0].LocalPath != secret || state.ExampleArchive[0].LocalPath != secret+"-archive" {
		t.Fatal("export mutated the in-memory workspace")
	}
	decoded, err := decodeWorkspaceExport(data)
	if err != nil {
		t.Fatal(err)
	}
	if decoded.Projects[0].LocalPath != "" || decoded.ExampleArchive[0].LocalPath != "" {
		t.Fatalf("imported workspace kept local paths: %+v", decoded)
	}
	if decoded.Projects[0].FullName != "example/repo" || decoded.Projects[0].Stage != StageBuilding {
		t.Fatal("export lost non-sensitive project fields")
	}
}

func TestMergeProjectPreservesCurationFields(t *testing.T) {
	now := fixedNow()
	old := &Project{
		ID: 1, Name: "repo", FullName: "example/repo", Stage: StageBuilding,
		Focus: true, Blocked: true, BlockerNote: "等待评审", LocalPath: "D:/repos/repo",
		Readme: "# old", Commits: []Commit{{SHA: "old"}}, Releases: []Release{{Tag: "v1"}},
	}
	merged := mergeProject(ghRepo{ID: 1, Name: "repo", FullName: "example/repo", DefaultBranch: "main"},
		FetchMeta{Status: FetchUnavailable, HTTPStatus: 404}, repoDetail{}, old, now)
	if !merged.Focus || !merged.Blocked || merged.BlockerNote != "等待评审" || merged.LocalPath != "D:/repos/repo" {
		t.Fatalf("merge lost curation fields: %+v", merged)
	}
	if merged.Readme != "# old" || len(merged.Commits) != 1 || len(merged.Releases) != 1 {
		t.Fatal("merge changed content that had no verified replacement")
	}
}
