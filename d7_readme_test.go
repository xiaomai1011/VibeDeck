package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
)

func d7Repo() ghRepo {
	return ghRepo{ID: 1, Name: "repo", FullName: "example/repo", DefaultBranch: "main"}
}

func d7Handler(t *testing.T, contents http.HandlerFunc) http.HandlerFunc {
	t.Helper()
	return func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/example/repo/readme":
			w.WriteHeader(http.StatusNotFound)
		case "/repos/example/repo/languages":
			fmt.Fprint(w, `{"Go":42}`)
		case "/repos/example/repo/commits":
			fmt.Fprint(w, `[{"sha":"abc","commit":{"message":"fixture","author":{"date":"2026-11-20T00:00:00Z"}}}]`)
		case "/repos/example/repo/releases":
			fmt.Fprint(w, `[]`)
		default:
			if contents != nil && strings.HasPrefix(r.URL.Path, "/repos/example/repo/contents") {
				contents(w, r)
				return
			}
			t.Errorf("unexpected request: %s", r.URL.Path)
			w.WriteHeader(http.StatusBadRequest)
		}
	}
}

func d7Now() time.Time {
	return time.Date(2026, time.November, 24, 0, 0, 0, 0, time.UTC)
}

func d7FetchDetail(t *testing.T, handler http.HandlerFunc) (repoDetail, context.Context) {
	t.Helper()
	client := testGitHubClient(t, "", handler)
	ctx, abort := context.WithCancelCause(context.Background())
	t.Cleanup(func() { abort(nil) })
	return client.fetchDetail(ctx, abort, d7Repo(), d7Now()), ctx
}

func assertD7Conservative(t *testing.T, detail repoDetail) {
	t.Helper()
	if detail.readme.Meta.Status != FetchUnavailable || detail.readme.Meta.HTTPStatus != http.StatusNotFound || detail.readme.Value != "" {
		t.Fatalf("ambiguous probe did not preserve the original 404: %+v", detail.readme.Meta)
	}
}

func TestD7ContentsConfirmsAbsentReadme(t *testing.T) {
	detail, _ := d7FetchDetail(t, d7Handler(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/repos/example/repo/contents" || r.URL.Query().Get("ref") != "main" {
			t.Errorf("unexpected contents probe: %s", r.URL.String())
		}
		fmt.Fprint(w, `[{"name":"main.go","type":"file"},{"name":"LICENSE","type":"file"}]`)
	}))
	if detail.readme.Meta.Status != FetchAbsentConfirmed || detail.readme.Meta.HTTPStatus != http.StatusOK || detail.readme.Value != "" {
		t.Fatalf("valid empty contents listing did not confirm absence: %+v", detail.readme)
	}
	if !detail.readme.Meta.FetchedAt.Equal(d7Now()) {
		t.Fatalf("probe did not use the round timestamp: %v", detail.readme.Meta.FetchedAt)
	}
	if got := detail.verifiedFields(); got != 4 {
		t.Fatalf("confirmed absence verified %d fields, want 4", got)
	}
}

func TestD7ConfirmedAbsenceClearsReadmeAndCompletesSync(t *testing.T) {
	client := testGitHubClient(t, "", func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/users/example":
			fmt.Fprint(w, `{"id":81,"login":"example"}`)
		case r.URL.Path == "/users/example/repos":
			fmt.Fprint(w, `[{"id":1,"name":"repo","full_name":"example/repo","default_branch":"main"}]`)
		case r.URL.Path == "/repos/example/repo/contents":
			fmt.Fprint(w, `[{"name":"main.go","type":"file"}]`)
		default:
			d7Handler(t, nil)(w, r)
		}
	})
	old := oldTestProject()
	s := testSyncService(t, old)
	report, err := s.runSync(context.Background(), client, "example", true, false)
	if err != nil {
		t.Fatal(err)
	}
	if !report.Run.Complete || report.Run.Coverage != syncComplete || len(report.Warnings) != 0 || report.Run.VerifiedFields != 4 {
		t.Fatalf("confirmed absence did not produce a complete round: %+v warnings=%v", report.Run, report.Warnings)
	}
	stored := s.state.Projects[0]
	if stored.Readme != "" || stored.Fields.Readme.Quality != QualityConfirmed || stored.Fields.Readme.FetchStatus != FetchAbsentConfirmed || stored.Fields.Readme.HTTPStatus != http.StatusOK {
		t.Fatalf("confirmed absence did not clear the old README: %q fields=%+v", stored.Readme, stored.Fields.Readme)
	}
	detail, err := s.GetProject(1)
	if err != nil {
		t.Fatal(err)
	}
	if detail.ReadmeNotice != "" || detail.Project.ReadmeAbsentConfirmed != true || detail.Project.HasReadme {
		t.Fatalf("project detail kept an unresolved notice: notice=%q card=%+v", detail.ReadmeNotice, detail.Project)
	}
}

func TestD7DotGitHubReadmeKeepsConservative404(t *testing.T) {
	for _, tc := range []struct {
		name string
		dir  string
	}{
		{name: "lowercase", dir: ".github"},
		{name: "mixed case", dir: ".GitHub"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			detail, _ := d7FetchDetail(t, d7Handler(t, func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/repos/example/repo/contents":
					fmt.Fprintf(w, `[{"name":%q,"type":"dir"},{"name":"main.go","type":"file"}]`, tc.dir)
				case "/repos/example/repo/contents/" + tc.dir:
					fmt.Fprint(w, `[{"name":"README.md","type":"file"}]`)
				default:
					t.Errorf("unexpected contents request: %s", r.URL.Path)
					w.WriteHeader(http.StatusBadRequest)
				}
			}))
			assertD7Conservative(t, detail)
		})
	}
}

func TestD7DocsReadmeKeepsConservative404(t *testing.T) {
	detail, _ := d7FetchDetail(t, d7Handler(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/example/repo/contents":
			fmt.Fprint(w, `[{"name":"docs","type":"dir"}]`)
		case "/repos/example/repo/contents/docs":
			fmt.Fprint(w, `[{"name":"readme.MD","type":"symlink"}]`)
		default:
			t.Errorf("unexpected contents request: %s", r.URL.Path)
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	assertD7Conservative(t, detail)
}

func TestD7RootSymlinkReadmeKeepsConservative404(t *testing.T) {
	detail, _ := d7FetchDetail(t, d7Handler(t, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `[{"name":"README.md","type":"symlink"}]`)
	}))
	assertD7Conservative(t, detail)
}

func TestD7TruncatedContentsKeepsConservative404(t *testing.T) {
	detail, _ := d7FetchDetail(t, d7Handler(t, func(w http.ResponseWriter, r *http.Request) {
		var listing strings.Builder
		listing.WriteString("[")
		for i := 0; i < maxContentsEntries; i++ {
			if i > 0 {
				listing.WriteString(",")
			}
			fmt.Fprintf(&listing, `{"name":"file-%d.go","type":"file"}`, i)
		}
		listing.WriteString("]")
		fmt.Fprint(w, listing.String())
	}))
	assertD7Conservative(t, detail)
}

func TestD7ContentsFailuresKeepConservative404(t *testing.T) {
	for _, status := range []int{http.StatusForbidden, http.StatusNotFound, http.StatusInternalServerError} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			detail, _ := d7FetchDetail(t, d7Handler(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(status)
			}))
			assertD7Conservative(t, detail)
		})
	}
	t.Run("subdirectory failure", func(t *testing.T) {
		detail, _ := d7FetchDetail(t, d7Handler(t, func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/repos/example/repo/contents" {
				fmt.Fprint(w, `[{"name":".github","type":"dir"}]`)
				return
			}
			w.WriteHeader(http.StatusInternalServerError)
		}))
		assertD7Conservative(t, detail)
	})
	t.Run("malformed listing", func(t *testing.T) {
		for _, body := range []string{`null`, `{}`, `[null]`, `[{"name":"x","type":"file"}] trailing`} {
			detail, _ := d7FetchDetail(t, d7Handler(t, func(w http.ResponseWriter, r *http.Request) {
				fmt.Fprint(w, body)
			}))
			assertD7Conservative(t, detail)
		}
	})
}

func TestD7ContentsUnauthorizedAbortsTheRound(t *testing.T) {
	client := testGitHubClient(t, "", d7Handler(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	ctx, abort := context.WithCancelCause(context.Background())
	defer abort(nil)
	detail := client.fetchDetail(ctx, abort, d7Repo(), time.Now())
	var fetch *fetchError
	if cause := context.Cause(ctx); !errors.As(cause, &fetch) || fetch.Meta.Status != FetchUnauthorized {
		t.Fatalf("probe 401 did not abort the round: %v", cause)
	}
	assertD7Conservative(t, detail)
}

func TestD7ReadmeNoticeOnlyForUnresolved404(t *testing.T) {
	confirmed := &Project{Fields: &ProjectFieldStates{Readme: FieldState{
		Quality: QualityConfirmed, FetchStatus: FetchAbsentConfirmed, HTTPStatus: http.StatusOK,
	}}}
	if notice := confirmed.readmeNotice(); notice != "" {
		t.Fatalf("confirmed absence produced a notice: %q", notice)
	}
	unresolved := &Project{Fields: &ProjectFieldStates{Readme: FieldState{
		Quality: QualityStale, FetchStatus: FetchUnavailable, HTTPStatus: http.StatusNotFound,
	}}}
	if notice := unresolved.readmeNotice(); notice == "" {
		t.Fatal("unresolved 404 lost its project-detail notice")
	}
}

func TestD7ReadmeCandidatesDetectAmbiguousEntryTypes(t *testing.T) {
	for _, tc := range []struct {
		name    string
		entries []ghContentEntry
		want    bool
		subdirs []string
	}{
		{name: "readme without extension", entries: []ghContentEntry{{Name: "README", Type: "file"}}, want: true},
		{name: "readme with extension", entries: []ghContentEntry{{Name: "ReadMe.MD", Type: "file"}}, want: true},
		{name: "unknown type still ambiguous", entries: []ghContentEntry{{Name: "readme.rst", Type: "blob"}}, want: true},
		{name: "directory candidate", entries: []ghContentEntry{{Name: "readme", Type: "dir"}}, want: true},
		{name: "github and docs subdirectories", entries: []ghContentEntry{{Name: ".GitHub", Type: "dir"}, {Name: "docs", Type: "dir"}, {Name: "src", Type: "dir"}}, subdirs: []string{".GitHub", "docs"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, dirs := readmeCandidates(tc.entries)
			if got != tc.want || strings.Join(dirs, ",") != strings.Join(tc.subdirs, ",") {
				t.Fatalf("candidates = %v %v, want %v %v", got, dirs, tc.want, tc.subdirs)
			}
		})
	}
}
