package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func missingProjectFields() *ProjectFieldStates {
	fields := ProjectFieldStates{}
	for _, field := range []*FieldState{&fields.Repo, &fields.Readme, &fields.Commits, &fields.Releases, &fields.Languages} {
		field.Quality, field.Applicable = QualityUnknown, true
	}
	fields.Repo = FieldState{
		Quality: QualityStale, Applicable: true, FetchStatus: FetchUnavailable,
		Message: "MissingFromList：完整列表未列出仓库，已保留本地项目。",
	}
	return &fields
}

func remoteMissingProject(id int64) *Project {
	return &Project{ID: id, Name: fmt.Sprintf("repo-%d", id), FullName: fmt.Sprintf("example/repo-%d", id),
		Stage: StageBuilding, Fields: missingProjectFields()}
}

func TestRemoteMissingProjection(t *testing.T) {
	missing := remoteMissingProject(7)
	if !missing.isRemoteMissing() || missing.remoteNotice() == "" {
		t.Fatal("persisted MissingFromList record was not recognized")
	}
	normal := &Project{ID: 8, Stage: StageBuilding, Fields: &ProjectFieldStates{
		Repo: FieldState{Quality: QualityConfirmed, Applicable: true, FetchStatus: FetchOK},
	}}
	unrelated := &Project{ID: 9, Stage: StageBuilding, Fields: &ProjectFieldStates{
		Repo: FieldState{Quality: QualityStale, Applicable: true, FetchStatus: FetchUnavailable, Message: "请求超时"},
	}}
	for _, p := range []*Project{normal, unrelated, nil} {
		if p.isRemoteMissing() || p.remoteNotice() != "" {
			t.Fatalf("non-missing project %+v reported remote missing", p)
		}
	}

	card := projectCard(missing, time.Now())
	if !card.RemoteMissing || card.RemoteNotice != missing.remoteNotice() {
		t.Fatalf("card did not project the missing state: %+v", card)
	}
	if plain := projectCard(normal, time.Now()); plain.RemoteMissing || plain.RemoteNotice != "" {
		t.Fatalf("normal card reported remote missing: %+v", plain)
	}
	detail := projectDetail(missing)
	if detail.RemoteNotice == "" || !detail.Project.RemoteMissing {
		t.Fatalf("detail did not project the missing state: %+v", detail)
	}
	stats := ComputeStats([]*Project{missing, normal, unrelated}, time.Now())
	if stats.RemoteMissing != 1 || stats.Total != 3 {
		t.Fatalf("stats remoteMissing=%d total=%d", stats.RemoteMissing, stats.Total)
	}
}

const remoteMissingToken = "github_pat_synthetic_remote_missing_proof"

func remoteMissingHandler(t *testing.T, omitted *atomic.Bool) http.HandlerFunc {
	t.Helper()
	return func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/user", "/users/example":
			fmt.Fprint(w, `{"id":81,"login":"example"}`)
		case "/user/repos", "/users/example/repos":
			if omitted.Load() {
				fmt.Fprint(w, `[]`)
				return
			}
			fmt.Fprint(w, `[{"id":11,"name":"repo","full_name":"example/repo"}]`)
		case "/repos/example/repo/readme":
			fmt.Fprint(w, "# Kept contents")
		case "/repos/example/repo/languages":
			fmt.Fprint(w, `{}`)
		case "/repos/example/repo/commits", "/repos/example/repo/releases":
			fmt.Fprint(w, `[]`)
		default:
			t.Errorf("unexpected request %s", r.URL.Path)
			w.WriteHeader(404)
		}
	}
}

func TestAuthListProofDetectsMissingAfterRestart(t *testing.T) {
	var omitted atomic.Bool
	handler := remoteMissingHandler(t, &omitted)
	dir := t.TempDir()
	first := &Service{}
	if err := first.openWorkspaceLocked(dir); err != nil {
		t.Fatal(err)
	}
	client := testGitHubClient(t, remoteMissingToken, handler)
	report, err := first.runSync(t.Context(), client, "example", true, true)
	if err != nil || !report.Run.Complete || report.Removed != 0 {
		t.Fatalf("first round: %+v, %v", report.Run, err)
	}
	proof := first.state.AuthListProof
	if proof == nil || !validCredentialDigest(proof.CredentialDigest) || proof.UserID != 81 || !slices.Equal(proof.IDs, []int64{11}) {
		t.Fatalf("authenticated proof was not persisted: %+v", proof)
	}
	if proof.CredentialDigest == remoteMissingToken || strings.Contains(proof.CredentialDigest, remoteMissingToken) {
		t.Fatal("the persisted proof contains the raw token")
	}
	if first.state.PublicListProof != nil {
		t.Fatal("a token sync must not persist a public proof")
	}
	disk, err := os.ReadFile(first.path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(disk), remoteMissingToken) {
		t.Fatal("the raw token reached the workspace file")
	}
	if err := first.closeWorkspace(); err != nil {
		t.Fatal(err)
	}

	reopened := &Service{}
	if err := reopened.openWorkspaceLocked(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = reopened.closeWorkspace() })
	omitted.Store(true)
	report, err = reopened.runSync(t.Context(), client, "example", true, true)
	if err != nil || report.Removed != 0 {
		t.Fatalf("second round: %+v, %v", report.Run, err)
	}
	if len(reopened.state.Projects) != 1 || reopened.state.Projects[0].ID != 11 || reopened.state.Projects[0].Readme != "# Kept contents" {
		t.Fatal("the retained project was removed or rewritten")
	}
	if !reopened.state.Projects[0].isRemoteMissing() {
		t.Fatal("same credential after restart did not detect the missing repository")
	}
	if len(report.WarningDetails) != 1 || report.WarningDetails[0].Endpoint != "list" || report.WarningDetails[0].RepoID != 11 {
		t.Fatalf("missing warning was not reported: %+v", report.WarningDetails)
	}
	snapshot, err := reopened.GetSnapshot()
	if err != nil || snapshot.Stats.RemoteMissing != 1 || !snapshot.Projects[0].RemoteMissing || snapshot.Projects[0].RemoteNotice == "" {
		t.Fatalf("snapshot projection: %+v, %v", snapshot, err)
	}
}

func TestAuthListProofTokenChangeDoesNotProduceFalsePositive(t *testing.T) {
	var omitted atomic.Bool
	handler := remoteMissingHandler(t, &omitted)
	dir := t.TempDir()
	first := &Service{}
	if err := first.openWorkspaceLocked(dir); err != nil {
		t.Fatal(err)
	}
	if _, err := first.runSync(t.Context(), testGitHubClient(t, remoteMissingToken, handler), "example", true, true); err != nil {
		t.Fatal(err)
	}
	if err := first.closeWorkspace(); err != nil {
		t.Fatal(err)
	}

	reopened := &Service{}
	if err := reopened.openWorkspaceLocked(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = reopened.closeWorkspace() })
	omitted.Store(true)
	rotated := testGitHubClient(t, "github_pat_synthetic_rotated_token", handler)
	report, err := reopened.runSync(t.Context(), rotated, "example", true, true)
	if err != nil || report.Removed != 0 {
		t.Fatalf("rotated-token round: %+v, %v", report.Run, err)
	}
	if len(reopened.state.Projects) != 1 || reopened.state.Projects[0].isRemoteMissing() {
		t.Fatal("a different credential produced a false missing state")
	}
	for _, warning := range report.Warnings {
		if strings.Contains(warning, remoteMissingMarker) {
			t.Fatalf("rotated credential produced a missing warning: %s", warning)
		}
	}
}

func TestAuthListProofForkScopeChangeDoesNotProduceFalsePositive(t *testing.T) {
	var omitted atomic.Bool
	handler := remoteMissingHandler(t, &omitted)
	dir := t.TempDir()
	first := &Service{}
	if err := first.openWorkspaceLocked(dir); err != nil {
		t.Fatal(err)
	}
	client := testGitHubClient(t, remoteMissingToken, handler)
	if _, err := first.runSync(t.Context(), client, "example", true, true); err != nil {
		t.Fatal(err)
	}
	if err := first.closeWorkspace(); err != nil {
		t.Fatal(err)
	}
	reopened := &Service{}
	if err := reopened.openWorkspaceLocked(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = reopened.closeWorkspace() })
	omitted.Store(true)
	report, err := reopened.runSync(t.Context(), client, "example", false, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(reopened.state.Projects) != 1 || reopened.state.Projects[0].isRemoteMissing() {
		t.Fatal("a changed fork scope produced a false missing state")
	}
	for _, warning := range report.Warnings {
		if strings.Contains(warning, remoteMissingMarker) {
			t.Fatalf("changed fork scope produced a missing warning: %s", warning)
		}
	}
}

func TestRemoteMissingClearsWhenRepositoryReappears(t *testing.T) {
	var omitted atomic.Bool
	client := testGitHubClient(t, "", remoteMissingHandler(t, &omitted))
	s := testSyncService(t)
	if _, err := s.runSync(t.Context(), client, "example", true, false); err != nil {
		t.Fatal(err)
	}
	omitted.Store(true)
	if _, err := s.runSync(t.Context(), client, "example", true, false); err != nil {
		t.Fatal(err)
	}
	if len(s.state.Projects) != 1 || !s.state.Projects[0].isRemoteMissing() {
		t.Fatalf("expected a retained missing project: %+v", s.state.Projects)
	}
	omitted.Store(false)
	if _, err := s.runSync(t.Context(), client, "example", true, false); err != nil {
		t.Fatal(err)
	}
	project := s.state.Projects[0]
	if project.isRemoteMissing() || project.Fields == nil || project.Fields.Repo.FetchStatus != FetchOK || project.Fields.Repo.Message != "" {
		t.Fatalf("reappeared repository did not clear the missing state: %+v", project.Fields)
	}
	if snapshot, err := s.GetSnapshot(); err != nil || snapshot.Stats.RemoteMissing != 0 || snapshot.Projects[0].RemoteMissing {
		t.Fatalf("snapshot kept the missing projection: %+v, %v", snapshot.Stats, err)
	}
}

func TestAlreadyMissingProjectStaysMissingWithoutProof(t *testing.T) {
	missing := remoteMissingProject(11)
	kept := &Project{ID: 12, Name: "kept", FullName: "example/kept", Stage: StageBuilding}
	s := testSyncService(t, missing, kept)
	var omitted atomic.Bool
	omitted.Store(true)
	client := testGitHubClient(t, "", remoteMissingHandler(t, &omitted))
	report, err := s.runSync(t.Context(), client, "example", true, false)
	if err != nil || report.Removed != 0 {
		t.Fatalf("sync: %+v, %v", report.Run, err)
	}
	if len(s.state.Projects) != 2 {
		t.Fatal("retention policy was broken")
	}
	if !s.state.Projects[0].isRemoteMissing() {
		t.Fatal("a previously persisted missing marker was silently lost")
	}
	if s.state.Projects[1].isRemoteMissing() {
		t.Fatal("an unproven omission was marked missing")
	}
	if len(report.WarningDetails) != 1 || report.WarningDetails[0].RepoID != 11 {
		t.Fatalf("unexpected missing warnings: %+v", report.WarningDetails)
	}
}

func TestRemoveProjectOnlyRemovesWorkspaceRecord(t *testing.T) {
	dir := t.TempDir()
	local := filepath.Join(dir, "checkout")
	if err := os.MkdirAll(local, 0o755); err != nil {
		t.Fatal(err)
	}
	note := filepath.Join(local, "README.md")
	if err := os.WriteFile(note, []byte("keep me on disk"), 0o600); err != nil {
		t.Fatal(err)
	}
	removed := remoteMissingProject(11)
	removed.Private, removed.LocalPath, removed.Notes = true, local, "my notes"
	kept := &Project{ID: 12, Name: "kept", FullName: "example/kept", Stage: StageBuilding}
	s := testSyncService(t, removed, kept)
	s.state.User = UserProfile{Login: "example", PublicRepos: 1, PrivateRepos: 1}
	s.listed = observedRepoList{login: "example", ids: map[int64]struct{}{11: {}, 12: {}}}
	s.etags = etagCache{
		"gone": {RepoID: 11, Endpoint: "readme"},
		"kept": {RepoID: 12, Endpoint: "readme"},
	}
	s.state.PublicListProof = &publicRepoListProof{UserID: 81, IncludeForks: true, IDs: []int64{11, 12}}
	s.state.AuthListProof = &authRepoListProof{UserID: 81, CredentialDigest: strings.Repeat("ab", 32), IncludeForks: true, IDs: []int64{11, 12}}
	s.state.SyncStatus = syncPartial
	s.state.SyncError = "仓库 #11 list (unavailable)：MissingFromList：完整列表未列出仓库，已保留本地项目。"
	s.state.SyncRuns = []SyncRun{{Coverage: syncPartial, Listed: 2}}

	snapshot, err := s.RemoveProject(11)
	if err != nil {
		t.Fatal(err)
	}
	if len(snapshot.Projects) != 1 || snapshot.Projects[0].ID != 12 || snapshot.Stats.Total != 1 || snapshot.Stats.RemoteMissing != 0 {
		t.Fatalf("unexpected snapshot after removal: %+v", snapshot)
	}
	if s.state.User.PublicRepos != 1 || s.state.User.PrivateRepos != 0 {
		t.Fatalf("user counts were not recomputed: %+v", s.state.User)
	}
	if len(s.listed.ids) != 1 {
		t.Fatalf("in-memory list evidence was not pruned: %+v", s.listed.ids)
	}
	if _, present := s.listed.ids[11]; present {
		t.Fatal("removed id still present in the observed list")
	}
	if s.state.PublicListProof == nil || !slices.Equal(s.state.PublicListProof.IDs, []int64{12}) {
		t.Fatalf("public proof was not pruned: %+v", s.state.PublicListProof)
	}
	if s.state.AuthListProof == nil || !slices.Equal(s.state.AuthListProof.IDs, []int64{12}) {
		t.Fatalf("auth proof was not pruned: %+v", s.state.AuthListProof)
	}
	if _, present := s.etags["gone"]; present {
		t.Fatal("stale ETags for the removed repository were kept")
	}
	if _, present := s.etags["kept"]; !present {
		t.Fatal("unrelated ETags were removed")
	}
	if s.state.SyncError != "" {
		t.Fatalf("missing-only sync diagnostic was not cleaned: %q", s.state.SyncError)
	}
	if len(s.state.SyncRuns) != 1 {
		t.Fatal("sync run history was modified")
	}
	if data, err := os.ReadFile(note); err != nil || string(data) != "keep me on disk" {
		t.Fatal("a file in the local checkout was modified or deleted")
	}
	if _, err := os.Stat(local); err != nil {
		t.Fatal("the local directory was deleted")
	}
	persisted, err := os.ReadFile(s.path)
	if err != nil {
		t.Fatal(err)
	}
	loaded, _, err := decodeWorkspace(persisted)
	if err != nil || len(loaded.Projects) != 1 || loaded.Projects[0].ID != 12 {
		t.Fatalf("removal was not persisted atomically: %+v, %v", loaded, err)
	}
}

func TestRemoveProjectKeepsUnrelatedSyncError(t *testing.T) {
	s := testSyncService(t, remoteMissingProject(11))
	s.state.SyncError = "仓库 #11 list (unavailable)：MissingFromList：完整列表未列出仓库，已保留本地项目。；README：读取失败"
	if _, err := s.RemoveProject(11); err != nil {
		t.Fatal(err)
	}
	if s.state.SyncError != "README：读取失败" {
		t.Fatalf("expected only unrelated sync error to remain, got %q", s.state.SyncError)
	}
}

func TestRemoveProjectClearsSyncErrorSequentially(t *testing.T) {
	s := testSyncService(t, remoteMissingProject(11), remoteMissingProject(13))
	s.state.SyncError = "仓库 #11 list (unavailable)：MissingFromList：完整列表未列出仓库，已保留本地项目。；仓库 #13 list (unavailable)：MissingFromList：完整列表未列出仓库，已保留本地项目。"
	if _, err := s.RemoveProject(11); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(s.state.SyncError, "#11") || !strings.Contains(s.state.SyncError, "#13") {
		t.Fatalf("expected only #13 warning to remain after removing #11, got %q", s.state.SyncError)
	}
	if _, err := s.RemoveProject(13); err != nil {
		t.Fatal(err)
	}
	if s.state.SyncError != "" {
		t.Fatalf("expected SyncError to clear once all missing repos were removed, got %q", s.state.SyncError)
	}
}

func TestRemoveProjectRejectsWhileSyncRunningAndPreservesStateOnCommitFailure(t *testing.T) {
	s := testSyncService(t, remoteMissingProject(11), &Project{ID: 12, Stage: StageBuilding})
	s.listed = observedRepoList{login: "example", ids: map[int64]struct{}{11: {}, 12: {}}}
	s.etags = etagCache{"gone": {RepoID: 11, Endpoint: "readme"}, "kept": {RepoID: 12, Endpoint: "readme"}}

	// Guard against racing with an in-flight sync.
	s.syncing.Store(true)
	if _, err := s.RemoveProject(11); err == nil || !strings.Contains(err.Error(), "正在同步") {
		t.Fatalf("expected sync-in-flight error for RemoveProject, got %v", err)
	}
	if _, err := s.RemoveMissingProjects(); err == nil || !strings.Contains(err.Error(), "正在同步") {
		t.Fatalf("expected sync-in-flight error for RemoveMissingProjects, got %v", err)
	}
	s.syncing.Store(false)

	// Force commit failure by pointing workspace store at a non-writable path (directory replacing file).
	badStore := &JSONStore{path: t.TempDir()}
	s.store = badStore
	if _, err := s.RemoveProject(11); err == nil {
		t.Fatal("expected commit failure when store target is a directory")
	}
	if _, ok := s.listed.ids[11]; !ok {
		t.Fatal("failed commit mutated in-memory observed repo list")
	}
	if _, ok := s.etags["gone"]; !ok {
		t.Fatal("failed commit mutated in-memory ETag cache")
	}
}

func TestRemoveMissingProjectsOnlyRemovesMissing(t *testing.T) {
	normal := &Project{ID: 12, Name: "kept", FullName: "example/kept", Stage: StageBuilding}
	s := testSyncService(t, remoteMissingProject(11), normal, remoteMissingProject(13))
	s.state.User = UserProfile{Login: "example", PublicRepos: 3}
	snapshot, err := s.RemoveMissingProjects()
	if err != nil {
		t.Fatal(err)
	}
	if len(snapshot.Projects) != 1 || snapshot.Projects[0].ID != 12 || snapshot.Stats.Total != 1 {
		t.Fatalf("batch removal kept the wrong records: %+v", snapshot)
	}
	if s.state.User.PublicRepos != 1 || s.state.User.PrivateRepos != 0 {
		t.Fatalf("user counts were not recomputed: %+v", s.state.User)
	}
	// A second call is a clean no-op.
	again, err := s.RemoveMissingProjects()
	if err != nil || len(again.Projects) != 1 || again.Projects[0].ID != 12 {
		t.Fatalf("idempotent batch removal failed: %+v, %v", again, err)
	}
}

func TestRemoveProjectGuards(t *testing.T) {
	s := testSyncService(t, &Project{ID: 11, Stage: StageBuilding})
	for _, id := range []int64{0, -3} {
		if _, err := s.RemoveProject(id); err == nil {
			t.Fatalf("invalid id %d was accepted", id)
		}
	}
	if _, err := s.RemoveProject(99); err == nil || !strings.Contains(err.Error(), "找不到这个项目") {
		t.Fatalf("missing project error = %v", err)
	}
	if _, err := s.RemoveProject(11); err != nil {
		t.Fatalf("valid removal failed: %v", err)
	}
	s2 := testSyncService(t, &Project{ID: 21, Stage: StageBuilding})
	s2.workspace.readOnly = ErrReadOnly
	if _, err := s2.RemoveProject(21); !errors.Is(err, ErrReadOnly) {
		t.Fatalf("read-only removal error = %v", err)
	}
	s3 := testSyncService(t, &Project{ID: 31, Stage: StageBuilding})
	s3.isolatedPreview = true
	if _, err := s3.RemoveProject(31); err == nil {
		t.Fatal("isolated preview removal was accepted")
	}
	s4 := testSyncService(t, remoteMissingProject(41))
	s4.workspace.readOnly = ErrReadOnly
	if _, err := s4.RemoveMissingProjects(); !errors.Is(err, ErrReadOnly) {
		t.Fatalf("read-only batch removal error = %v", err)
	}
	s5 := testSyncService(t, remoteMissingProject(51))
	s5.isolatedPreview = true
	if _, err := s5.RemoveMissingProjects(); err == nil {
		t.Fatal("isolated preview batch removal was accepted")
	}
	empty := &Service{}
	if _, err := empty.RemoveMissingProjects(); err == nil {
		t.Fatal("removal without a loaded workspace was accepted")
	}
}

func TestAuthListProofIsLocalOnly(t *testing.T) {
	digest := strings.Repeat("ab", 32)
	state := &appState{
		Version: dataVersion, CreatedAt: time.Now(), Settings: Settings{Username: "example"},
		Projects:        []*Project{{ID: 11, Stage: StageBuilding}},
		PublicListProof: &publicRepoListProof{UserID: 81, IncludeForks: true, IDs: []int64{11}},
		AuthListProof:   &authRepoListProof{UserID: 81, CredentialDigest: digest, IncludeForks: true, IDs: []int64{11}},
	}
	exported, err := encodeWorkspaceExport(state, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"authListProof", "credentialDigest", digest, "publicListProof"} {
		if bytes.Contains(exported, []byte(secret)) {
			t.Fatalf("portable export leaked %q", secret)
		}
	}
	imported, err := decodeWorkspaceExport(exported)
	if err != nil {
		t.Fatal(err)
	}
	if imported.AuthListProof != nil || imported.PublicListProof != nil {
		t.Fatal("imported workspace kept local-only list evidence")
	}

	inner, err := encodeWorkspaceV2(state)
	if err != nil {
		t.Fatal(err)
	}
	wrapped, err := json.Marshal(workspaceExport{dataVersion, appVersion, time.Now().UTC(), inner})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := decodeWorkspaceExport(wrapped); err == nil {
		t.Fatal("an export carrying an authenticated list proof was accepted")
	}
}
