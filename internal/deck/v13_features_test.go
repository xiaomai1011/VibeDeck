//go:build !js

package deck

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"
)

func writeV13Rule(t *testing.T, root, name, content string) {
	t.Helper()
	file := filepath.Join(root, name)
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestV13LocalAIRules(t *testing.T) {
	root := t.TempDir()
	markdown := "# Rules\n\n<script>alert(1)</script>\n\n[Guide](docs/guide.md)\n\n![badge](https://example.test/badge.png)\n\n[unsafe](javascript:alert%281%29)"
	prefix := strings.Repeat("a", maxAIRuleBytes-1)
	writeV13Rule(t, root, "CLAUDE.md", markdown)
	writeV13Rule(t, root, "AGENTS.md", prefix+"中\nafter limit")
	writeV13Rule(t, root, ".cursorrules", "Rules\r\n")
	writeV13Rule(t, root, ".windsurfrules", "binary\x00")
	writeV13Rule(t, root, ".github/copilot-instructions.md", "\ufeffCopilot rules")
	writeV13Rule(t, root, "GEMINI.md", "\xff")
	writeV13Rule(t, root, "README.md", "Unrelated")
	writeV13Rule(t, root, ".cursor/rules/0-binary.mdc", "binary\x00")
	writeV13Rule(t, root, ".cursor/rules/archive.txt", "Unrelated")
	writeV13Rule(t, root, ".cursor/rules/nested/nested.md", "Unrelated")
	writeV13Rule(t, root, ".agents/rules/agent.md", "[Guide](../../docs/guide.md)")
	for i := 6; i >= 1; i-- {
		writeV13Rule(t, root, fmt.Sprintf(".cursor/rules/%d.mdc", i), "[Guide](guide.md)")
	}

	project := &Project{ID: 1, LocalPath: root, URL: "https://github.com/example/repo", DefaultBranch: "stable"}
	service := &Service{state: &appState{Projects: []*Project{project}}}
	detail, err := service.GetProject(1)
	if err != nil || !detail.Project.HasAIRules {
		t.Fatalf("project rules unavailable: %v", err)
	}
	paths := make([]string, 0, len(detail.AIRules))
	for _, rule := range detail.AIRules {
		paths = append(paths, rule.Path)
		if rule.Name != filepath.Base(rule.Path) || rule.Source != "local" {
			t.Fatalf("unexpected rule metadata for %q", rule.Path)
		}
	}
	want := []string{"CLAUDE.md", "AGENTS.md", ".cursorrules", ".github/copilot-instructions.md", ".cursor/rules/1.mdc", ".cursor/rules/2.mdc", ".cursor/rules/3.mdc", ".cursor/rules/4.mdc", ".cursor/rules/5.mdc", ".agents/rules/agent.md"}
	if !slices.Equal(paths, want) {
		t.Fatalf("rule paths = %v, want %v", paths, want)
	}
	if first := detail.AIRules[0]; first.Content != markdown || !strings.Contains(first.RenderHTML, "<h1") ||
		!strings.Contains(first.RenderHTML, `href="https://github.com/example/repo/blob/stable/docs/guide.md"`) ||
		strings.Contains(first.RenderHTML, "<script") || strings.Contains(first.RenderHTML, "alert(1)") ||
		strings.Contains(first.RenderHTML, "<img") || strings.Contains(first.RenderHTML, "javascript:") {
		t.Fatalf("unsafe or broken rule preview: %s", first.RenderHTML)
	}
	if large := detail.AIRules[1]; !large.Truncated || large.Content != prefix || !utf8.ValidString(large.Content) {
		t.Fatal("rule did not truncate at a UTF-8 boundary")
	}
	if detail.AIRules[2].Content != "Rules\r\n" || detail.AIRules[3].Content != "\ufeffCopilot rules" {
		t.Fatal("raw content changed")
	}
	if !strings.Contains(detail.AIRules[4].RenderHTML, "stable/.cursor/rules/guide.md") ||
		!strings.Contains(detail.AIRules[9].RenderHTML, "stable/docs/guide.md") {
		t.Fatal("nested rule links did not resolve relative to the rule file")
	}
	if snapshot, err := service.GetSnapshot(); err != nil || !snapshot.Projects[0].HasAIRules {
		t.Fatalf("snapshot rules flag missing: %v", err)
	}
	service.isolatedPreview = true
	if detail, err := service.GetProject(1); err != nil || detail.Project.HasAIRules || len(detail.AIRules) != 0 {
		t.Fatalf("preview exposed local rules: %v", err)
	}
	empty := t.TempDir()
	writeV13Rule(t, empty, "README.md", "Unrelated")
	if rules := readLocalAIRuleFiles(empty); rules == nil || len(rules) != 0 {
		t.Fatal("wanted an empty slice for a repository with no rules")
	}
}

func TestV13LocalAIRulesSkipEscapingLinks(t *testing.T) {
	root, outside := t.TempDir(), t.TempDir()
	writeV13Rule(t, outside, "copilot-instructions.md", "outside")
	writeV13Rule(t, outside, "also.md", "outside")
	for _, test := range []struct {
		name   string
		target string
		isDir  bool
	}{
		{"CLAUDE.md", filepath.Join(outside, "also.md"), false},
		{".github", outside, true},
		{".cursor/rules", outside, true},
		{".agents/rules/linked.md", filepath.Join(outside, "also.md"), false},
	} {
		t.Run(test.name, func(t *testing.T) {
			link := filepath.Join(root, test.name)
			if err := os.MkdirAll(filepath.Dir(link), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(test.target, link); err != nil {
				if runtime.GOOS != "windows" || !test.isDir {
					t.Skipf("symlinks unavailable: %v", err)
				}
				// Windows junctions exercise directory escapes without symlink privileges.
				if out, err := exec.Command("cmd.exe", "/d", "/c", "mklink", "/J", link, test.target).CombinedOutput(); err != nil {
					t.Fatalf("create junction: %v %s", err, out)
				}
			}
			if rules := readLocalAIRuleFiles(root); len(rules) != 0 {
				t.Fatalf("read rules through escaping links: %+v", rules)
			}
		})
	}
}

func TestV13ForkUpstream(t *testing.T) {
	var phase, parentCalls, compareCalls atomic.Int32
	const webCompare = "https://github.com/example/fork/compare/original:release/v1...work/v2"
	pushed := time.Now().UTC().Add(-time.Hour)
	client := testGitHubClient(t, "", func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/users/example":
			fmt.Fprint(w, `{"id":81,"login":"example"}`)
		case "/users/example/repos":
			fmt.Fprintf(w, `[{"id":1,"name":"fork","full_name":"example/fork","fork":%t,"default_branch":"work/v2","pushed_at":%q},{"id":2,"name":"repo","full_name":"example/repo"}]`, phase.Load() != 4, pushed.Format(time.RFC3339))
		case "/repos/example/fork", "/repos/example/fork/compare/original:release/v1...work/v2":
			parent := r.URL.Path == "/repos/example/fork"
			etag := `"compare"`
			if parent {
				parentCalls.Add(1)
				etag = `"parent"`
			} else {
				compareCalls.Add(1)
				if r.URL.EscapedPath() != "/repos/example/fork/compare/original:release%2Fv1...work%2Fv2" {
					t.Errorf("compare path = %q", r.URL.EscapedPath())
				}
			}
			w.Header().Set("ETag", etag)
			if phase.Load() > 0 && phase.Load() < 4 && r.Header.Get("If-None-Match") != etag {
				t.Errorf("missing %s ETag on phase %d", etag, phase.Load())
			}
			switch {
			case phase.Load() == 0 && parent:
				fmt.Fprint(w, `{"id":1,"full_name":"example/fork","parent":{"full_name":"original/base","default_branch":"release/v1","html_url":"https://github.com/original/base"}}`)
			case phase.Load() == 0:
				fmt.Fprintf(w, `{"status":"diverged","ahead_by":3,"behind_by":5,"html_url":%q}`, webCompare)
			case phase.Load() == 2 && !parent:
				w.WriteHeader(http.StatusServiceUnavailable)
			case phase.Load() == 3 && parent:
				w.WriteHeader(http.StatusNotFound)
			default:
				w.WriteHeader(http.StatusNotModified)
			}
		case "/repos/example/fork/readme", "/repos/example/repo/readme":
			fmt.Fprint(w, "# README")
		case "/repos/example/fork/languages", "/repos/example/repo/languages":
			fmt.Fprint(w, `{}`)
		case "/repos/example/fork/commits", "/repos/example/fork/releases", "/repos/example/repo/commits", "/repos/example/repo/releases":
			fmt.Fprint(w, `[]`)
		default:
			t.Errorf("unexpected request %s", r.URL.Path)
			http.NotFound(w, r)
		}
	})
	service := testSyncService(t)
	sync := func() {
		t.Helper()
		report, err := service.runSync(context.Background(), client, "example", true, false)
		if err != nil || !report.Run.Complete {
			t.Fatalf("sync failed with optional upstream data: %+v %v", report, err)
		}
	}
	upstream := func() *ForkUpstream {
		t.Helper()
		detail, err := service.GetProject(1)
		if err != nil {
			t.Fatal(err)
		}
		return detail.Project.Upstream
	}
	sync()
	if got := service.state.Snapshots; len(got) != 1 || got[0].ProjectID != 1 || got[0].Trigger != "manual" {
		t.Fatalf("sync did not record a point for the only project with complete health: %+v", got)
	}
	firstDate := service.state.Snapshots[0].Date
	confirmed := upstream()
	if confirmed == nil || confirmed.ParentFullName != "original/base" || confirmed.ParentBranch != "release/v1" ||
		confirmed.ParentURL != "https://github.com/original/base" || confirmed.CompareURL != webCompare ||
		confirmed.Status != "diverged" || confirmed.AheadBy != 3 || confirmed.BehindBy != 5 ||
		confirmed.Quality != QualityConfirmed || confirmed.CheckedAt.IsZero() {
		t.Fatalf("unexpected upstream: %+v", confirmed)
	}
	if parentCalls.Load() != 1 || compareCalls.Load() != 1 {
		t.Fatal("initial fork sync did not request exactly one parent and comparison")
	}
	for step := int32(1); step <= 4; step++ {
		phase.Store(step)
		sync()
		got := upstream()
		switch step {
		case 1:
			if got == nil || got.Quality != QualityConfirmed || got.CheckedAt.Before(confirmed.CheckedAt) {
				t.Fatalf("304 did not confirm cached comparison: %+v", got)
			}
			confirmed = got
		case 2, 3:
			want := *confirmed
			want.Quality = QualityStale
			if got == nil || *got != want {
				t.Fatalf("failure did not preserve stale comparison: %+v", got)
			}
			decoded, version, err := decodeWorkspace(workspaceBytes(t, service.path))
			if err != nil || version != 2 || decoded.Projects[0].Upstream == nil || *decoded.Projects[0].Upstream != want {
				t.Fatalf("comparison did not survive workspace round trip: %v", err)
			}
		case 4:
			if got != nil || parentCalls.Load() != 4 {
				t.Fatalf("non-fork retained upstream or fetched a parent: %+v", got)
			}
			if got := service.state.Snapshots; len(got) != 1 && (len(got) != 2 || got[1].Date == firstDate) {
				t.Fatal("repeated syncs produced duplicate snapshots on the same UTC day")
			}
		}
	}
}

func TestV13HealthSnapshots(t *testing.T) {
	now := time.Date(2026, 11, 20, 1, 0, 0, 0, time.FixedZone("east", 2*60*60))
	p := &Project{ID: 1, Stage: StageBuilding, PushedAt: now, Stars: 10, Forks: 3, OpenIssues: 4,
		Commits: []Commit{{Date: now.Add(-time.Hour)}}, Fields: af1HealthFields(QualityConfirmed, QualityConfirmed, QualityConfirmed)}
	p.Fields.Releases.Quality, p.Fields.Languages.Quality = QualityUnknown, QualityUnknown
	example := *p
	example.Example, example.ID = true, 2
	stale := *p
	stale.ID = 3
	stale.Fields = af1HealthFields(QualityConfirmed, QualityStale, QualityConfirmed)
	computeHealth([]*Project{p}, now)
	first := recordHealthSnapshots(nil, []*Project{p, &example, &stale}, now, "manual")
	if len(first) != 1 || first[0].ProjectID != p.ID || first[0].Date != "2026-11-19" ||
		first[0].CapturedAt != now.UTC() || first[0].Trigger != "manual" ||
		first[0].Health.Score != p.Health || first[0].Health.Grade != p.HealthGrade || first[0].Health.Quality != "complete" ||
		first[0].Reach.Stars.Value != 10 || first[0].Reach.Forks.Value != 3 || first[0].Reach.OpenIssues.Value != 4 || first[0].Momentum.Commits30.Value != 1 {
		t.Fatalf("unexpected initial snapshots: %+v", first)
	}
	p.Stars = 100
	now = now.Add(30 * time.Minute)
	computeHealth([]*Project{p}, now)
	replaced := recordHealthSnapshots(first, []*Project{p}, now, "scheduled")
	if len(replaced) != 1 || replaced[0].Date != first[0].Date || replaced[0].Trigger != "scheduled" ||
		replaced[0].Health.Score != p.Health || replaced[0].Reach.Stars.Value != 100 || first[0].Reach.Stars.Value != 10 {
		t.Fatalf("same-day upsert changed the wrong point: %+v", replaced)
	}
	var existing []HealthSnapshot
	for i := 1; i <= 99; i++ {
		point := first[0]
		point.Date = now.AddDate(0, 0, -i).UTC().Format(time.DateOnly)
		point.Health.Score = 60
		existing = append(existing, point)
	}
	existing = append(existing, first[0], first[0])
	snapshots := recordHealthSnapshots(existing, []*Project{p}, now, "manual")
	if len(snapshots) != 90 || snapshots[0].Date != now.AddDate(0, 0, -89).UTC().Format(time.DateOnly) {
		t.Fatalf("retention kept %d samples from %s", len(snapshots), snapshots[0].Date)
	}
	service := &Service{state: &appState{Projects: []*Project{p}, Snapshots: snapshots}}
	data, err := encodeWorkspaceV2(service.state)
	if err != nil {
		t.Fatal(err)
	}
	decoded, _, err := decodeWorkspace(data)
	if err != nil || len(decoded.Snapshots) != 90 {
		t.Fatalf("snapshot round trip failed: %v", err)
	}
	slices.Reverse(decoded.Snapshots)
	service.state = decoded
	snapshot, err := service.GetSnapshot()
	if err != nil {
		t.Fatal(err)
	}
	detail, err := service.GetProject(p.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, card := range []ProjectCard{snapshot.Projects[0], detail.Project} {
		if len(card.HealthTrend) != 14 || card.HealthTrend[0].Date != now.AddDate(0, 0, -13).UTC().Format(time.DateOnly) ||
			card.HealthTrend[13].Score != p.Health || card.HealthDelta != p.Health-60 || !card.HealthDeltaKnown {
			t.Fatalf("incorrect trend or delta: %+v", card)
		}
	}
	latest, previous := snapshots[len(snapshots)-1], snapshots[len(snapshots)-2]
	previous.Health.Score = latest.Health.Score
	service.state.Snapshots = []HealthSnapshot{latest, previous}
	detail, err = service.GetProject(p.ID)
	if err != nil || !detail.Project.HealthDeltaKnown || detail.Project.HealthDelta != 0 {
		t.Fatalf("two equal scores should have a known zero delta: %+v %v", detail.Project.HealthTrend, err)
	}
	previous.Health.Quality = "stale"
	service.state.Snapshots = []HealthSnapshot{latest, previous}
	detail, err = service.GetProject(p.ID)
	if err != nil || len(detail.Project.HealthTrend) != 1 || detail.Project.HealthDeltaKnown {
		t.Fatalf("stale point supplied a delta: %+v %v", detail.Project.HealthTrend, err)
	}
}
