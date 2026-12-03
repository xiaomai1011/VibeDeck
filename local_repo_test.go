package main

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func localTestProject(id int64, fullName, stage, localPath string) *Project {
	return &Project{ID: id, Name: fullName, FullName: fullName, Stage: Stage(stage), LocalPath: localPath}
}

func loadLocalWorkspace(t *testing.T, s *Service) *appState {
	t.Helper()
	state, _, err := decodeWorkspace(workspaceBytes(t, s.path))
	if err != nil {
		t.Fatal(err)
	}
	return state
}

func TestNormalizeGitHubRemote(t *testing.T) {
	for _, tc := range []struct {
		raw  string
		want string
		ok   bool
	}{
		{raw: "https://github.com/Owner/Repo.git", want: "Owner/Repo", ok: true},
		{raw: "https://github.com/owner/repo", want: "owner/repo", ok: true},
		{raw: "HTTPS://GitHub.com/owner/repo.git", want: "owner/repo", ok: true},
		{raw: "git@github.com:owner/repo.git", want: "owner/repo", ok: true},
		{raw: "git@github.com:owner/repo", want: "owner/repo", ok: true},
		{raw: "GIT@GITHUB.COM:owner/repo.git", want: "owner/repo", ok: true},
		{raw: "ssh://git@github.com/owner/repo.git", want: "owner/repo", ok: true},
		{raw: "ssh://git@github.com/owner/repo", want: "owner/repo", ok: true},
		{raw: "https://github.com/owner/repo/"},
		{raw: "https://github.com/owner"},
		{raw: "https://github.com/owner/repo/extra"},
		{raw: "https://token@github.com/owner/repo.git"},
		{raw: "https://github.com:443/owner/repo.git"},
		{raw: "https://github.com/owner/repo.git?x=1"},
		{raw: "https://gitlab.com/owner/repo.git"},
		{raw: "ssh://git:secret@github.com/owner/repo.git"},
		{raw: "ssh://other@github.com/owner/repo.git"},
		{raw: "git@github.com:owner/repo/extra.git"},
		{raw: "file:///tmp/owner/repo"},
		{raw: ""},
	} {
		got, ok := normalizeGitHubRemote(tc.raw)
		if ok != tc.ok || got != tc.want {
			t.Errorf("normalizeGitHubRemote(%q) = %q, %v; want %q, %v", tc.raw, got, ok, tc.want, tc.ok)
		}
	}
}

func TestReadGitConfigOrigin(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config")
	config := "# fixture\n[core]\n\trepositoryformatversion = 0\n[remote \"upstream\"]\n\turl = https://github.com/example/upstream.git\n" +
		"[remote \"Origin\"]\n\turl = \"https://github.com/example/origin.git\"\n"
	if err := os.WriteFile(path, []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, ok := readGitConfigOrigin(path); !ok || got != "https://github.com/example/origin.git" {
		t.Fatalf("origin = %q, %v", got, ok)
	}
	if _, ok := readGitConfigOrigin(filepath.Join(dir, "missing")); ok {
		t.Fatal("missing config reported an origin")
	}
}

func TestPickAndClearLocalRepo(t *testing.T) {
	dir := t.TempDir()
	s := testSyncService(t, localTestProject(11, "example/repo", string(StageBuilding), ""))
	s.pickDirFn = func(_ context.Context, title string) (string, error) {
		if title != "选择本地仓库目录" {
			t.Errorf("unexpected picker title: %q", title)
		}
		return dir, nil
	}
	detail, err := s.PickLocalRepo(t.Context(), 11)
	if err != nil {
		t.Fatal(err)
	}
	if detail.Project.LocalPath != dir {
		t.Fatalf("bound local path = %q, want %q", detail.Project.LocalPath, dir)
	}
	state := loadLocalWorkspace(t, s)
	if len(state.Projects) != 1 || state.Projects[0].LocalPath != dir {
		t.Fatalf("local path was not persisted: %+v", state.Projects)
	}

	// Cancelling the picker returns the current detail without a write.
	before := workspaceBytes(t, s.path)
	s.pickDirFn = func(context.Context, string) (string, error) { return "", nil }
	cancelled, err := s.PickLocalRepo(t.Context(), 11)
	if err != nil || cancelled.Project.LocalPath != dir {
		t.Fatalf("cancel changed the binding: %+v, %v", cancelled.Project, err)
	}
	if string(workspaceBytes(t, s.path)) != string(before) {
		t.Fatal("cancel rewrote the workspace")
	}

	cleared, err := s.ClearLocalRepo(11)
	if err != nil || cleared.Project.LocalPath != "" {
		t.Fatalf("clear failed: %+v, %v", cleared.Project, err)
	}
	state = loadLocalWorkspace(t, s)
	if state.Projects[0].LocalPath != "" {
		t.Fatal("cleared local path was not persisted")
	}
}

func TestPickLocalRepoRejectsNonDirectory(t *testing.T) {
	file := filepath.Join(t.TempDir(), "not-a-directory")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	s := testSyncService(t, localTestProject(11, "example/repo", string(StageBuilding), ""))
	s.pickDirFn = func(context.Context, string) (string, error) { return file, nil }
	if _, err := s.PickLocalRepo(t.Context(), 11); err == nil {
		t.Fatal("a regular file was accepted as a local repository")
	}
	if s.state.Projects[0].LocalPath != "" {
		t.Fatal("validation failure changed the committed project")
	}
}

func writeLocalGitRepo(t *testing.T, dir, origin string) {
	t.Helper()
	gitDir := filepath.Join(dir, ".git")
	if err := os.MkdirAll(gitDir, 0o700); err != nil {
		t.Fatal(err)
	}
	config := "[remote \"origin\"]\n\turl = " + origin + "\n"
	if err := os.WriteFile(filepath.Join(gitDir, "config"), []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestAutoMatchLocalRepos(t *testing.T) {
	root := t.TempDir()
	for _, item := range []struct{ rel, origin string }{
		{"alpha", "https://github.com/Example/Alpha.git"},
		{"group/beta", "git@github.com:example/beta.git"},
		{"node_modules/ignored", "https://github.com/example/ignored.git"},
		{"deep/level", "ssh://git@github.com/example/level.git"},
	} {
		dir := filepath.Join(root, filepath.FromSlash(item.rel))
		if err := os.MkdirAll(filepath.Dir(dir), 0o700); err != nil {
			t.Fatal(err)
		}
		writeLocalGitRepo(t, dir, item.origin)
	}
	existing := t.TempDir()
	s := testSyncService(t,
		localTestProject(11, "example/alpha", string(StageBuilding), ""),
		localTestProject(12, "example/beta", string(StageBuilding), ""),
		localTestProject(13, "example/ignored", string(StageBuilding), ""),
		localTestProject(14, "example/level", string(StageBuilding), ""),
		localTestProject(15, "example/alpha", string(StageBuilding), existing),
		localTestProject(16, "example/unmatched", string(StageBuilding), ""),
	)
	s.pickDirFn = func(context.Context, string) (string, error) { return root, nil }
	report, err := s.AutoMatchLocalRepos(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if report.RootPath != root || report.Matched != 3 || len(report.Matches) != 3 || report.Scanned == 0 || report.Skipped == 0 {
		t.Fatalf("unexpected match report: %+v", report)
	}
	got := map[int64]string{}
	for _, item := range report.Matches {
		got[item.ProjectID] = item.Path
	}
	for id, rel := range map[int64]string{11: "alpha", 12: "group/beta", 14: "deep/level"} {
		want := filepath.Join(root, filepath.FromSlash(rel))
		if got[id] != want {
			t.Errorf("project %d path = %q, want %q", id, got[id], want)
		}
	}
	state := loadLocalWorkspace(t, s)
	paths := map[int64]string{}
	for _, p := range state.Projects {
		paths[p.ID] = p.LocalPath
	}
	if paths[11] != got[11] || paths[12] != got[12] || paths[14] != got[14] {
		t.Fatalf("matches were not persisted atomically: %+v", paths)
	}
	if paths[13] != "" || paths[16] != "" || paths[15] != existing {
		t.Fatalf("unexpected bindings: %+v", paths)
	}

	// Cancelling the picker returns a zero report.
	s.pickDirFn = func(context.Context, string) (string, error) { return "", nil }
	zero, err := s.AutoMatchLocalRepos(t.Context())
	if err != nil || zero.RootPath != "" || zero.Scanned != 0 || zero.Matched != 0 || zero.Skipped != 0 || zero.Matches != nil {
		t.Fatalf("cancel report = %+v, %v", zero, err)
	}
}

func TestAutoMatchLocalReposCapsDirectoryVisits(t *testing.T) {
	root := t.TempDir()
	for i := 0; i < localScanMaxDirs+20; i++ {
		if err := os.Mkdir(filepath.Join(root, "dir-"+strconv.Itoa(i)), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	s := testSyncService(t, localTestProject(11, "example/repo", string(StageBuilding), ""))
	s.pickDirFn = func(context.Context, string) (string, error) { return root, nil }
	report, err := s.AutoMatchLocalRepos(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if report.Scanned > localScanMaxDirs || report.Skipped == 0 {
		t.Fatalf("directory cap not enforced: %+v", report)
	}
}

func TestInspectLocalRepos(t *testing.T) {
	base := t.TempDir()
	missing := filepath.Join(base, "missing")
	plain := filepath.Join(base, "plain")
	if err := os.Mkdir(plain, 0o700); err != nil {
		t.Fatal(err)
	}
	var gitDirs []string
	for i := 0; i < 5; i++ {
		dir := filepath.Join(base, "git-"+string(rune('a'+i)))
		writeLocalGitRepo(t, dir, "https://github.com/example/repo.git")
		gitDirs = append(gitDirs, dir)
	}
	projects := []*Project{
		localTestProject(1, "example/missing", string(StageBuilding), missing),
		localTestProject(2, "example/plain", string(StageBuilding), plain),
	}
	for i, dir := range gitDirs {
		projects = append(projects, localTestProject(int64(10+i), "example/git", string(StageBuilding), dir))
	}
	s := testSyncService(t, projects...)
	var active, peak atomic.Int32
	s.statusFn = func(ctx context.Context, dir string) (string, error) {
		current := active.Add(1)
		defer active.Add(-1)
		for {
			seen := peak.Load()
			if current <= seen || peak.CompareAndSwap(seen, current) {
				break
			}
		}
		deadline, ok := ctx.Deadline()
		if !ok {
			t.Error("git status did not receive a per-repository deadline")
		} else if remaining := time.Until(deadline); remaining > localStatusTimeout || remaining < localStatusTimeout-500*time.Millisecond {
			t.Errorf("git status deadline = %v, want near %v", remaining, localStatusTimeout)
		}
		time.Sleep(30 * time.Millisecond)
		return "# branch.oid abc123\n# branch.head main\n# branch.upstream origin/main\n# branch.ab +2 -3\n" +
			"1 M. N... 100644 100644 100644 a b file-a\n" +
			"1 .M N... 100644 100644 100644 a b file-b\n" +
			"? untracked.txt\n", nil
	}
	statuses, err := s.InspectLocalRepos(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(statuses) != len(projects) {
		t.Fatalf("status count = %d, want %d", len(statuses), len(projects))
	}
	if peak.Load() > localInspectWorkers {
		t.Fatalf("inspect concurrency = %d, want <= %d", peak.Load(), localInspectWorkers)
	}
	if peak.Load() < 2 {
		t.Fatalf("inspection did not run concurrently: %d", peak.Load())
	}
	byID := map[int64]LocalRepoStatus{}
	for _, status := range statuses {
		byID[status.ProjectID] = status
	}
	if missing := byID[1]; missing.Exists || missing.IsGit || missing.Error == "" {
		t.Fatalf("missing directory status = %+v", missing)
	}
	if plain := byID[2]; !plain.Exists || plain.IsGit || plain.Error != "" {
		t.Fatalf("non-git directory status = %+v", plain)
	}
	git := byID[10]
	if !git.Exists || !git.IsGit || git.Branch != "main" || git.HeadSHA != "abc123" || !git.HasUpstream ||
		git.Ahead != 2 || git.Behind != 3 || git.Staged != 1 || git.Unstaged != 1 || git.Untracked != 1 || !git.Dirty || git.Error != "" {
		t.Fatalf("git status = %+v", git)
	}
}

func TestInspectLocalReposTimeoutAndIsolation(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "repo")
	writeLocalGitRepo(t, dir, "https://github.com/example/repo.git")
	s := testSyncService(t, localTestProject(1, "example/repo", string(StageBuilding), dir))
	s.statusFn = func(ctx context.Context, _ string) (string, error) {
		<-ctx.Done()
		return "", ctx.Err()
	}
	statuses, err := s.InspectLocalRepos(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(statuses) != 1 || statuses[0].Error != "读取本地 Git 状态超时" {
		t.Fatalf("timeout status = %+v", statuses)
	}

	preview := &Service{isolatedPreview: true}
	statuses, err = preview.InspectLocalRepos(t.Context())
	if err != nil || statuses == nil || len(statuses) != 0 {
		t.Fatalf("isolated preview statuses = %+v, %v", statuses, err)
	}
}

func TestParsePorcelainV2Detached(t *testing.T) {
	var status LocalRepoStatus
	parsePorcelainV2(&status, "# branch.oid deadbeef\n# branch.head (detached)\n")
	if !status.Detached || status.Branch != "" || status.HeadSHA != "deadbeef" || status.Dirty {
		t.Fatalf("detached status = %+v", status)
	}
}

func TestOpenLocalTargetUsesCommittedPath(t *testing.T) {
	dir := t.TempDir()
	s := testSyncService(t,
		localTestProject(11, "example/repo", string(StageBuilding), dir),
		localTestProject(12, "example/unbound", string(StageBuilding), ""),
		localTestProject(13, "example/missing", string(StageBuilding), filepath.Join(t.TempDir(), "gone")),
	)
	var opened []string
	s.openLocalFn = func(target, path string) error {
		opened = append(opened, target+":"+path)
		return nil
	}
	for _, target := range []string{"folder", "terminal", "editor"} {
		if err := s.OpenLocalTarget(11, target); err != nil {
			t.Fatalf("open %s: %v", target, err)
		}
	}
	want := []string{"folder:" + dir, "terminal:" + dir, "editor:" + dir}
	if strings.Join(opened, "|") != strings.Join(want, "|") {
		t.Fatalf("opened = %v, want %v", opened, want)
	}
	if err := s.OpenLocalTarget(11, "shell"); err == nil {
		t.Fatal("unknown target was accepted")
	}
	if err := s.OpenLocalTarget(12, "folder"); err == nil {
		t.Fatal("unbound project was opened")
	}
	if err := s.OpenLocalTarget(13, "folder"); err == nil {
		t.Fatal("missing directory was opened")
	}
	if err := s.OpenLocalTarget(99, "folder"); err == nil {
		t.Fatal("unknown project was opened")
	}
}

func TestLocalRepoMutationsRejectIsolatedPreview(t *testing.T) {
	s := &Service{isolatedPreview: true}
	if _, err := s.PickLocalRepo(t.Context(), 1); err == nil {
		t.Fatal("isolated preview opened a directory picker")
	}
	if _, err := s.ClearLocalRepo(1); err == nil {
		t.Fatal("isolated preview cleared a binding")
	}
	if _, err := s.AutoMatchLocalRepos(t.Context()); err == nil {
		t.Fatal("isolated preview scanned local directories")
	}
	if err := s.OpenLocalTarget(1, "folder"); err == nil {
		t.Fatal("isolated preview opened a local program")
	}
}

func TestScanLocalReposSkipsExcludedDirectories(t *testing.T) {
	root := t.TempDir()
	for _, rel := range []string{"node_modules/pkg", "vendor/pkg", "dist/pkg", "build/pkg", "target/pkg", ".gocache/pkg", ".gopath/pkg", ".gotmp/pkg"} {
		dir := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		writeLocalGitRepo(t, dir, "https://github.com/example/hidden.git")
	}
	scanned, skipped, candidates := scanLocalRepos(context.Background(), root)
	if len(candidates) != 0 {
		t.Fatalf("excluded directories produced candidates: %+v", candidates)
	}
	if scanned != 1 || skipped != 8 {
		t.Fatalf("scan = %d scanned, %d skipped; excluded directories were not skipped", scanned, skipped)
	}
}

func TestLocalRepoValidationLimits(t *testing.T) {
	longNote := strings.Repeat("阻", 301)
	if err := validateWorkspaceProject(&Project{ID: 1, Stage: StageBuilding, BlockerNote: longNote}); err == nil {
		t.Fatal("overlong blocker note was accepted")
	}
	longPath := strings.Repeat("a", 1025)
	if err := validateWorkspaceProject(&Project{ID: 1, Stage: StageBuilding, LocalPath: longPath}); err == nil {
		t.Fatal("overlong local path was accepted")
	}
	if err := validateWorkspaceProject(&Project{ID: 1, Stage: StageBuilding, BlockerNote: strings.Repeat("阻", 300), LocalPath: strings.Repeat("a", 1024)}); err != nil {
		t.Fatalf("valid limits were rejected: %v", err)
	}
}

func TestDiscoverLocalReposAndBindCandidate(t *testing.T) {
	root := t.TempDir()
	exactDir := filepath.Join(root, "alpha")
	dup1 := filepath.Join(root, "dup-one")
	dup2 := filepath.Join(root, "group", "dup-two")
	fuzzyDir := filepath.Join(root, "StudyNext")
	arbitraryDir := filepath.Join(root, "secret-unrelated")

	writeLocalGitRepo(t, exactDir, "https://github.com/owner/alpha.git")
	writeLocalGitRepo(t, dup1, "https://github.com/owner/beta.git")
	if err := os.MkdirAll(filepath.Dir(dup2), 0o700); err != nil {
		t.Fatal(err)
	}
	writeLocalGitRepo(t, dup2, "git@github.com:owner/beta.git")
	writeLocalGitRepo(t, fuzzyDir, "https://github.com/upstream/StudyNext.git")
	if err := os.MkdirAll(arbitraryDir, 0o700); err != nil {
		t.Fatal(err)
	}

	p1 := &Project{ID: 11, Name: "alpha", FullName: "owner/alpha", Stage: StageBuilding}
	p2 := &Project{ID: 12, Name: "beta", FullName: "owner/beta", Stage: StageBuilding}
	p3 := &Project{ID: 13, Name: "StudyNext", FullName: "owner/StudyNext", Stage: StageBuilding}
	p4 := &Project{ID: 14, Name: "ghost", FullName: "owner/ghost", Stage: StageBuilding}
	s := testSyncService(t, p1, p2, p3, p4)
	s.discoverRootsFn = func() []string { return []string{root} }

	report, err := s.DiscoverLocalRepos(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if report.Matched != 1 || len(report.Matches) != 1 || report.Matches[0].ProjectID != 11 || report.Matches[0].Path != exactDir {
		t.Fatalf("expected unique exact match for alpha only: %+v", report)
	}
	if len(report.Uncertain) != 2 {
		t.Fatalf("expected 2 uncertain entries (beta duplicates + StudyNext name-similar), got %+v", report.Uncertain)
	}
	if len(report.Unmatched) != 1 || report.Unmatched[0].ProjectID != 14 {
		t.Fatalf("expected ghost unmatched, got %+v", report.Unmatched)
	}

	// Renderer cannot bind an arbitrary path not returned by discovery.
	if _, err := s.BindLocalCandidate(12, arbitraryDir); err == nil {
		t.Fatal("expected arbitrary non-discovered path to be rejected")
	}
	// Confirming one of the server-discovered duplicate candidates binds cleanly.
	detail, err := s.BindLocalCandidate(12, dup2)
	if err != nil {
		t.Fatalf("BindLocalCandidate(12, dup2) failed: %v", err)
	}
	if detail.Project.LocalPath != dup2 {
		t.Fatalf("bound path = %q, want %q", detail.Project.LocalPath, dup2)
	}
	// Confirming the name-similar candidate binds cleanly too.
	detailFuzzy, err := s.BindLocalCandidate(13, fuzzyDir)
	if err != nil {
		t.Fatalf("BindLocalCandidate(13, fuzzyDir) failed: %v", err)
	}
	if detailFuzzy.Project.LocalPath != fuzzyDir {
		t.Fatalf("bound fuzzy path = %q, want %q", detailFuzzy.Project.LocalPath, fuzzyDir)
	}
}
