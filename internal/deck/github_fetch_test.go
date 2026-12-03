package deck

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	_ "time/tzdata"
	"unicode/utf16"
)

type testGitHubTransport struct {
	base *url.URL
	next http.RoundTripper
}

func (tr testGitHubTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if origin := req.URL.Scheme + "://" + req.URL.Host; origin != githubAPI && origin != "https://raw.githubusercontent.com" {
		return nil, fmt.Errorf("unexpected test origin")
	}
	copy := req.Clone(req.Context())
	copy.URL.Scheme, copy.URL.Host = tr.base.Scheme, tr.base.Host
	return tr.next.RoundTrip(copy)
}

func testGitHubClient(t testing.TB, token string, handler http.HandlerFunc) *githubClient {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	base, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	client := newGitHubClient(token)
	client.http.Transport = testGitHubTransport{base, server.Client().Transport}
	return client
}

func testSyncService(t *testing.T, projects ...*Project) *Service {
	t.Helper()
	dir := t.TempDir()
	store := openJSONStore(dir, false)
	t.Cleanup(func() { _ = store.Close() })
	return &Service{
		path: store.path, store: store, workspace: store.guard,
		state: &appState{Version: dataVersion, AccountID: 81, User: UserProfile{Login: "example"},
			Settings: Settings{Username: "example", IncludeForks: true}, Projects: projects},
	}
}

func TestSyncKeepsContentAndManualFieldsOnPartialFetch(t *testing.T) {
	var round atomic.Int32
	client := testGitHubClient(t, "", func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/users/example":
			fmt.Fprint(w, `{"id":81,"login":"example","name":"Example"}`)
		case "/users/example/repos":
			fmt.Fprint(w, `[{"id":1,"name":"repo","full_name":"example/repo","language":"Go"}]`)
		case "/repos/example/repo/readme":
			switch round.Load() {
			case 0:
				fmt.Fprint(w, "# good README")
			case 1:
				http.Error(w, "internal error", http.StatusInternalServerError)
			case 2:
				fmt.Fprint(w, "# updated README")
			}
		case "/repos/example/repo/commits":
			switch round.Load() {
			case 0:
				fmt.Fprint(w, `[{"sha":"abc","commit":{"message":"good commit"}}]`)
			case 1:
				http.Error(w, "unproven empty repository", http.StatusConflict)
			case 2:
				http.Error(w, "internal error", http.StatusInternalServerError)
			}
		case "/repos/example/repo/releases":
			fmt.Fprint(w, `[{"tag_name":"v1"}]`)
		case "/repos/example/repo/languages":
			if round.Load() == 0 {
				fmt.Fprint(w, `{"Go":123}`)
			} else {
				fmt.Fprint(w, `{"Go":456}`)
			}
		default:
			t.Errorf("unexpected request: %s", r.URL.Path)
			w.WriteHeader(404)
		}
	})
	s := testSyncService(t, &Project{ID: 1, Stage: StagePaused, Tags: []string{}, Notes: "my notes", NextStep: "my step", Pinned: true})
	if _, err := s.runSync(context.Background(), client, "example", true, false); err != nil {
		t.Fatal(err)
	}
	first := s.state.Projects[0]
	if first.Readme != "# good README" || len(first.Commits) != 1 {
		t.Fatalf("initial success was not committed: %#v", first)
	}
	first.Activity[0] = 7 // Distinct stored activity to catch unexpected recalculation.
	round.Store(1)
	report, err := s.runSync(context.Background(), client, "example", true, false)
	if err != nil {
		t.Fatal(err)
	}
	got := s.state.Projects[0]
	if got.Readme != first.Readme || !slices.Equal(got.Commits, first.Commits) || !slices.Equal(got.Activity, first.Activity) {
		t.Errorf("partial fetch lost old content: README=%q commits=%v activity=%v", got.Readme, got.Commits, got.Activity)
	}
	if got.Languages["Go"] != 456 || !slices.Equal(got.Releases, first.Releases) {
		t.Errorf("successful fields were not committed: languages=%v releases=%v", got.Languages, got.Releases)
	}
	if got.Stage != StagePaused || !reflect.DeepEqual(got.Tags, []string{}) || got.Notes != "my notes" || got.NextStep != "my step" || !got.Pinned {
		t.Errorf("manual fields changed: stage=%q tags=%#v notes=%q next=%q pinned=%v", got.Stage, got.Tags, got.Notes, got.NextStep, got.Pinned)
	}
	if len(report.Warnings) != 2 || report.Removed != 0 {
		t.Errorf("unexpected report: %+v", report)
	}
	if !t.Failed() {
		t.Log("README 500 and commits 409 preserved old content and activity; successful languages were updated; manual fields were unchanged")
	}

	round.Store(2)
	if _, err := s.runSync(context.Background(), client, "example", true, false); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(s.path)
	if err != nil {
		t.Fatal(err)
	}
	saved, version, err := decodeWorkspace(data)
	if err != nil || version != dataVersion {
		t.Fatalf("invalid saved workspace version %d: %v", version, err)
	}
	persisted := saved.Projects[0]
	if persisted.Readme != "# updated README" || !slices.Equal(persisted.Commits, first.Commits) || !slices.Equal(persisted.Activity, first.Activity) {
		t.Errorf("partially successful sync persisted the wrong data: %#v", persisted)
	}
}

func TestSyncRetainsProjectsMissingFromCompleteList(t *testing.T) {
	var round atomic.Int32
	client := testGitHubClient(t, "", func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/users/example":
			fmt.Fprint(w, `{"id":81,"login":"example"}`)
		case "/users/example/repos":
			if round.Load() == 0 {
				fmt.Fprint(w, `[{"id":1,"name":"repo","full_name":"example/repo"},{"id":2,"name":"fork","full_name":"example/fork","fork":true}]`)
			} else {
				fmt.Fprint(w, `[]`)
			}
		default:
			switch {
			case strings.HasSuffix(r.URL.Path, "/readme"):
				fmt.Fprint(w, "# README")
			case strings.HasSuffix(r.URL.Path, "/languages"):
				fmt.Fprint(w, `{}`)
			default:
				fmt.Fprint(w, `[]`)
			}
		}
	})
	s := testSyncService(t)
	for i, tc := range []struct {
		includeForks bool
		wantMissing  bool
	}{{true, false}, {false, false}, {true, true}} {
		if i == 2 {
			round.Store(1)
		}
		report, err := s.runSync(context.Background(), client, "example", tc.includeForks, false)
		if err != nil {
			t.Fatal(err)
		}
		if len(s.state.Projects) != 2 || report.Removed != 0 {
			t.Errorf("round %d removed projects: count=%d report=%+v", i, len(s.state.Projects), report)
		}
		missing := 0
		for _, warning := range report.Warnings {
			if strings.Contains(warning, "MissingFromList") {
				missing++
			}
		}
		if want := map[bool]int{false: 0, true: 2}[tc.wantMissing]; missing != want {
			t.Errorf("round %d: got %d missing warnings, want %d", i, missing, want)
		}
	}
}

const testRepoList = `[{"id":1,"name":"repo","full_name":"example/repo","html_url":"https://example.invalid/old"}]`

func oldTestProject() *Project {
	return &Project{ID: 1, Name: "repo", FullName: "example/repo", URL: "https://example.invalid/old",
		Readme: "old README", Commits: []Commit{{SHA: "old-commit"}}, Activity: []int{6, 5, 4, 3, 2, 1, 0, 0, 0, 0, 0, 0},
		Language: "Go", Languages: map[string]int64{"Go": 8}, Releases: []Release{{Tag: "old-release"}}, Stage: StagePaused, Notes: "keep me"}
}

func TestSyncDetailEvidence(t *testing.T) {
	for _, tc := range []struct {
		name, readme, commits, releases, languages string
		code                                       int
		clear                                      bool
	}{
		{name: "bare-304", code: 304},
		{name: "forbidden", code: 403},
		{name: "ambiguous-404-no-contents-probe", code: 404},
		{name: "empty-409-not-proof", code: 409},
		{name: "invalid-ref-422", code: 422},
		{name: "rate-limited-429", code: 429},
		{name: "remote-500", code: 500},
		{name: "invalid-json", code: 200, readme: "old README", commits: `[{`, releases: `[] trailing`, languages: `[`},
		{name: "null-is-not-empty", code: 200, readme: "old README", commits: `null`, releases: `null`, languages: `null`},
		{name: "bad-item-shape", code: 200, readme: "old README", commits: `[null]`, releases: `[{}]`, languages: `{"Go":null}`},
		{name: "oversized-readme", code: 200, commits: `null`, releases: `null`, languages: `null`},
		{name: "confirmed-200-empty", code: 200, commits: `[]`, releases: `[]`, languages: `{}`, clear: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := testGitHubClient(t, "", func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("X-GitHub-Api-Version") != "2022-11-28" || r.Header.Get("User-Agent") != "VibeDeck/1.0" || r.Header.Get("If-None-Match") != "" {
					t.Errorf("unexpected request headers")
				}
				switch r.URL.Path {
				case "/users/example/repos":
					fmt.Fprint(w, testRepoList)
				case "/users/example":
					fmt.Fprint(w, `{"id":81,"login":"example"}`)
				case "/repos/example/repo/readme", "/repos/example/repo/commits", "/repos/example/repo/releases", "/repos/example/repo/languages":
					field := r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]
					wantMedia := githubJSON
					if field == "readme" {
						wantMedia = githubRaw
					}
					if r.Header.Get("Accept") != wantMedia {
						t.Errorf("wrong media type for %s", field)
					}
					w.WriteHeader(tc.code)
					if tc.code != 200 {
						return
					}
					if field == "readme" && tc.name == "oversized-readme" {
						_, _ = w.Write([]byte(strings.Repeat("a", maxGitHubBody+1)))
						return
					}
					fmt.Fprint(w, map[string]string{"readme": tc.readme, "commits": tc.commits, "releases": tc.releases, "languages": tc.languages}[field])
				default:
					t.Errorf("unexpected URL, including any D7 probe: %s", r.URL.Path)
					w.WriteHeader(404)
				}
			})
			old := oldTestProject()
			s := testSyncService(t, old)
			report, err := s.runSync(context.Background(), client, "example", true, false)
			if err != nil {
				t.Fatal(err)
			}
			got := s.state.Projects[0]
			if tc.clear {
				if got.Readme != "" || got.Language != "" || got.Commits == nil || len(got.Commits) != 0 || got.Releases == nil || len(got.Releases) != 0 || got.Languages == nil || len(got.Languages) != 0 || !slices.Equal(got.Activity, make([]int, 12)) || len(report.Warnings) != 0 {
					t.Fatalf("valid empty responses did not replace old content: %+v; warnings=%v", got, report.Warnings)
				}
			} else if got.Readme != old.Readme || got.Language != old.Language || !reflect.DeepEqual(got.Languages, old.Languages) || !slices.Equal(got.Commits, old.Commits) || !slices.Equal(got.Activity, old.Activity) || !slices.Equal(got.Releases, old.Releases) || len(report.Warnings) == 0 {
				t.Fatalf("non-authoritative content changed: README bytes=%d languages=%v commits=%v releases=%v activity=%v warnings=%v", len(got.Readme), got.Languages, got.Commits, got.Releases, got.Activity, report.Warnings)
			}
		})
	}
}

func TestSyncPagination(t *testing.T) {
	for _, scenario := range []string{"two-pages-deduplicated", "page-two-failed", "page-cap", "malformed-link", "bare-304"} {
		t.Run(scenario, func(t *testing.T) {
			var pages atomic.Int32
			var details atomic.Int32
			client := testGitHubClient(t, "", func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/users/example/repos" {
					attempt := pages.Add(1)
					page := attempt
					switch scenario {
					case "bare-304":
						page = 1 // one unconditional fallback repeats the same page
					case "page-two-failed":
						page = min(attempt, 2) // all retries of the second page fail
					}
					if r.URL.Query().Get("page") != fmt.Sprint(page) {
						t.Errorf("wrong page query on request %d: want page %d", attempt, page)
					}
					switch {
					case scenario == "bare-304":
						w.WriteHeader(304)
						return
					case scenario == "malformed-link":
						w.Header().Set("Link", `<https://invalid.example/?page=4>; rel="next"`)
					case scenario == "page-two-failed" && page == 2:
						w.WriteHeader(500)
						return
					case scenario == "page-cap" || page == 1:
						// Link tells us there is another page even with a short batch.
						w.Header().Set("Link", fmt.Sprintf(`<https://invalid.example/?page=%d>; rel="next"`, page+1))
					}
					if page == 2 && scenario == "two-pages-deduplicated" {
						w.Header().Set("Link", `<https://api.github.com/users/example/repos?page=1>; rel="prev"`)
						fmt.Fprint(w, `[{"id":1,"name":"repo","full_name":"example/repo"},{"id":2,"name":"new","full_name":"example/new","language":"Go"}]`)
					} else {
						fmt.Fprint(w, testRepoList)
					}
					return
				}
				if r.URL.Path == "/users/example" {
					fmt.Fprint(w, `{"id":81,"login":"example"}`)
					return
				}
				details.Add(1)
				switch {
				case strings.HasSuffix(r.URL.Path, "/readme"):
					fmt.Fprint(w, "# fresh")
				case strings.HasSuffix(r.URL.Path, "/languages"):
					fmt.Fprint(w, `{}`)
				default:
					fmt.Fprint(w, `[]`)
				}
			})
			s := testSyncService(t, oldTestProject(), &Project{ID: 42, Readme: "local", Stage: StageBuilding})
			if err := s.commitStateLocked(s.state); err != nil {
				t.Fatal(err)
			}
			before, err := os.ReadFile(s.path)
			if err != nil {
				t.Fatal(err)
			}
			report, err := s.runSync(context.Background(), client, "example", true, false)
			if scenario == "two-pages-deduplicated" {
				if err != nil || pages.Load() != 2 || details.Load() != 8 || len(s.state.Projects) != 3 || report.Removed != 0 || report.Added != 1 || report.Updated != 1 ||
					report.Run.Coverage != syncPartial || report.Run.Complete || len(report.WarningDetails) != 1 || report.WarningDetails[0].Endpoint != "list" {
					t.Fatalf("overlapping list did not merge with an explicit warning: err=%v pages=%d detail=%d report=%+v", err, pages.Load(), details.Load(), report)
				}
				if !slices.Equal(s.state.Projects[1].Tags, []string{"Go"}) {
					t.Fatal("new project did not get defaults")
				}
				if len(s.listed.ids) != 0 {
					t.Fatal("overlapping pages must not be retained as proof of missing projects")
				}
				return
			}
			if err == nil || details.Load() != 0 || s.state.Projects[0].Readme != "old README" || !s.state.SyncedAt.IsZero() {
				t.Fatalf("partial list reached merge: err=%v requests=%d", err, details.Load())
			}
			if scenario == "page-two-failed" && pages.Load() != 4 || scenario == "bare-304" && pages.Load() != 2 {
				t.Fatalf("unexpected request budget: %d", pages.Load())
			}
			if scenario == "page-cap" && (pages.Load() != 10 || !strings.Contains(err.Error(), "截断")) {
				t.Fatalf("wrong cap behavior: pages=%d err=%v", pages.Load(), err)
			}
			after, err := os.ReadFile(s.path)
			if err != nil || string(after) != string(before) {
				t.Fatalf("incomplete list changed disk data: %v", err)
			}
		})
	}
}

func TestSync401AbortsBeforePublishingAndRedactsToken(t *testing.T) {
	const token = "ABCD:CAFE:BEEF"
	for _, failAt := range []string{"/user", "/user/repos", "/repos/example/repo/languages"} {
		t.Run(failAt, func(t *testing.T) {
			var requests atomic.Int32
			client := testGitHubClient(t, token, func(w http.ResponseWriter, r *http.Request) {
				requests.Add(1)
				if r.Header.Get("Authorization") != "Bearer "+token {
					t.Error("mock request did not receive expected synthetic token")
				}
				if r.URL.Path == failAt {
					w.Header().Set("X-GitHub-Request-Id", token)
					http.Error(w, `{"message":"Authorization: Bearer `+token+`"}`, 401)
					return
				}
				switch r.URL.Path {
				case "/user":
					fmt.Fprint(w, `{"id":81,"login":"example"}`)
				case "/user/repos":
					fmt.Fprint(w, testRepoList)
				case "/repos/example/repo/readme":
					fmt.Fprint(w, "replacement should not be published")
				default:
					t.Errorf("sync continued after unauthorized: %s", r.URL.Path)
					w.WriteHeader(500)
				}
			})
			s := testSyncService(t, oldTestProject())
			_, err := s.runSync(context.Background(), client, "example", true, true)
			var fetch *fetchError
			if !errors.As(err, &fetch) || fetch.Meta.Status != FetchUnauthorized || strings.Contains(err.Error(), token) || strings.Contains(err.Error(), "Authorization") || s.state.Projects[0].Readme != "old README" {
				t.Fatalf("401 was published, misclassified, or leaked diagnostic: %v", err)
			}
			if want := map[string]int32{"/user": 1, "/user/repos": 2, "/repos/example/repo/languages": 4}[failAt]; requests.Load() != want {
				t.Errorf("requests=%d want %d", requests.Load(), want)
			}
			if _, err := os.Stat(s.path); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("unexpected publication to disk: %v", err)
			}
		})
	}
}

func TestSyncRedirectNeedsSameRepositoryID(t *testing.T) {
	for _, id := range []int{1, 2} {
		t.Run(fmt.Sprint(id), func(t *testing.T) {
			client := testGitHubClient(t, "", func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/users/example":
					fmt.Fprint(w, `{"id":81,"login":"example"}`)
				case "/users/example/repos":
					fmt.Fprint(w, testRepoList)
				case "/repos/example/repo/readme":
					w.Header().Set("Location", githubAPI+"/repos/different/unsafe/readme?token=do-not-echo")
					w.WriteHeader(301)
				case "/repositories/1":
					fmt.Fprintf(w, `{"id":%d,"name":"new","full_name":"example/new","html_url":"https://example.invalid/new"}`, id)
				case "/repos/example/repo/languages":
					fmt.Fprint(w, `{}`)
				case "/repos/example/repo/commits", "/repos/example/repo/releases":
					fmt.Fprint(w, `[]`)
				default:
					t.Errorf("followed unverified URL: %s", r.URL.Path)
					w.WriteHeader(500)
				}
			})
			old := oldTestProject()
			s := testSyncService(t, old)
			report, err := s.runSync(context.Background(), client, "example", true, false)
			if err != nil {
				t.Fatal(err)
			}
			got := s.state.Projects[0]
			if id == 1 && (got.FullName != "example/new" || got.URL != "https://example.invalid/new") || id != 1 && (got.FullName != old.FullName || got.URL != old.URL) {
				t.Errorf("metadata applied without matching identity or lost valid move: %+v", got)
			}
			if got.ID != old.ID || got.Readme != old.Readme || !slices.Equal(got.Commits, old.Commits) || got.Notes != old.Notes || strings.Contains(strings.Join(report.Warnings, " "), "do-not-echo") {
				t.Error("redirect changed old content/notes or leaked query")
			}
		})
	}
}

func TestSyncKeepsOldRepositoryWhenRedirectVerificationReturns404(t *testing.T) {
	var verified atomic.Bool
	client := testGitHubClient(t, "", func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/users/example":
			fmt.Fprint(w, `{"id":81,"login":"example"}`)
		case "/users/example/repos":
			fmt.Fprint(w, `[{"id":1,"name":"repo","full_name":"example/repo","description":"unverified update","stargazers_count":0}]`)
		case "/repos/example/repo/readme":
			w.WriteHeader(http.StatusNotFound)
		case "/repos/example/repo/languages":
			w.Header().Set("Location", githubAPI+"/repos/example/moved/languages")
			w.WriteHeader(http.StatusMovedPermanently)
		case "/repos/example/repo/commits", "/repos/example/repo/releases":
			fmt.Fprint(w, `[]`)
		case "/repositories/1":
			verified.Store(true)
			w.WriteHeader(http.StatusNotFound)
		default:
			t.Errorf("unexpected request: %s", r.URL.Path)
			w.WriteHeader(http.StatusBadRequest)
		}
	})
	old := oldTestProject()
	old.Description, old.Stars = "saved description", 23
	s := testSyncService(t, old)
	report, err := s.runSync(t.Context(), client, "example", true, false)
	if err != nil {
		t.Fatal(err)
	}
	kept := s.state.Projects[0]
	if !verified.Load() || report.Removed != 0 || len(report.WarningDetails) != 1 || report.WarningDetails[0].Endpoint != "metadata" || report.WarningDetails[0].Status != FetchUnavailable {
		t.Fatalf("missing repository must remain in the workspace with a metadata warning: %+v", report)
	}
	if kept.Description != old.Description || kept.Stars != old.Stars || kept.Readme != old.Readme || kept.Notes != old.Notes || !slices.Equal(kept.Commits, old.Commits) {
		t.Fatal("repository confirmation failure modified previously saved metadata or content")
	}
	if kept.Fields.Repo.Quality != QualityStale || kept.Fields.Repo.FetchStatus != FetchUnavailable || kept.Fields.Repo.HTTPStatus != http.StatusNotFound || kept.Fields.Readme.Quality != QualityStale {
		t.Fatalf("repository confirmation failure has incorrect field quality: %+v", kept.Fields)
	}
}

func TestRawReadmeOnlyFollowsTrustedSameRepoWithoutToken(t *testing.T) {
	for _, crossRepo := range []bool{false, true} {
		t.Run(fmt.Sprint(crossRepo), func(t *testing.T) {
			var rawRequests atomic.Int32
			client := testGitHubClient(t, "synthetic-token", func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/repos/example/repo/readme" {
					if r.Header.Get("Authorization") != "Bearer synthetic-token" {
						t.Error("required API authorization missing")
					}
					target := "https://raw.githubusercontent.com/example/repo/main/README.md"
					if crossRepo {
						target = "https://raw.githubusercontent.com/unrelated/repo/main/README.md"
					}
					w.Header().Set("Location", target)
					w.WriteHeader(302)
					return
				}
				rawRequests.Add(1)
				if r.Header.Get("Authorization") != "" {
					t.Error("raw redirect was sent the token")
				}
				fmt.Fprint(w, "real mock README")
			})
			got, _ := client.request(context.Background(), "/repos/example/repo/readme", githubRaw)
			if crossRepo {
				if got.Meta.Status != FetchUnavailable || got.Meta.HTTPStatus != 302 || rawRequests.Load() != 0 {
					t.Fatalf("incorrectly trusted cross-repo raw redirect: %+v", got.Meta)
				}
			} else if got.Meta.Status != FetchOK || string(got.Value) != "real mock README" || rawRequests.Load() != 1 {
				t.Fatalf("did not accept trusted final 200: %+v", got.Meta)
			}
		})
	}
}

func TestGitHubTimeoutPreservesData(t *testing.T) {
	client := testGitHubClient(t, "", func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() })
	client.http.Timeout = 50 * time.Millisecond
	s := testSyncService(t, oldTestProject())
	_, err := s.runSync(context.Background(), client, "example", true, false)
	var fetch *fetchError
	if !errors.As(err, &fetch) || fetch.Meta.Status != FetchTransientError || fetch.Meta.HTTPStatus != 0 || s.state.Projects[0].Readme != "old README" {
		t.Fatalf("wrong transport failure: %v", err)
	}
}

func TestFetchDetailProjectsFullActivityAndPublishedReleases(t *testing.T) {
	now := time.Date(2026, time.November, 23, 10, 0, 0, 0, time.UTC)
	client := testGitHubClient(t, "", func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/example/repo/readme":
			fmt.Fprint(w, "ok")
		case "/repos/example/repo/languages":
			fmt.Fprint(w, `{"Go":3}`)
		case "/repos/example/repo/commits":
			arr := make([]ghCommit, 100)
			for i := range arr {
				arr[i].SHA = fmt.Sprint(i)
				arr[i].Commit.Author.Date = now.Add(-time.Hour)
			}
			if err := json.NewEncoder(w).Encode(arr); err != nil {
				t.Error(err)
			}
		case "/repos/example/repo/releases":
			fmt.Fprint(w, `[{"tag_name":"v-new"},{"tag_name":"hidden","draft":true}]`)
		default:
			t.Errorf("unexpected endpoint: %s", r.URL.Path)
			w.WriteHeader(500)
		}
	})
	ctx, abort := context.WithCancelCause(context.Background())
	defer abort(nil)
	got := client.fetchDetail(ctx, abort, ghRepo{ID: 1, FullName: "example/repo"}, now)
	if len(got.history.Value.commits) != 30 || len(got.history.Value.activity) != 12 || got.history.Value.activity[11] != 100 || len(got.releases.Value) != 1 || got.releases.Value[0].Name != "v-new" {
		t.Fatalf("unexpected successful detail: %+v", got)
	}
}

func TestSyncDoesNotInferMissingAfterVisibilityChange(t *testing.T) {
	handler := func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/user":
			fmt.Fprint(w, `{"id":81,"login":"example"}`)
		case "/user/repos":
			if r.Header.Get("Authorization") == "Bearer first-test-token" {
				fmt.Fprint(w, testRepoList)
			} else {
				fmt.Fprint(w, `[]`)
			}
		case "/repos/example/repo/readme":
			fmt.Fprint(w, "# README")
		case "/repos/example/repo/languages":
			fmt.Fprint(w, `{}`)
		case "/repos/example/repo/commits", "/repos/example/repo/releases":
			fmt.Fprint(w, `[]`)
		default:
			t.Errorf("unexpected path: %s", r.URL.Path)
			w.WriteHeader(500)
		}
	}
	s := testSyncService(t)
	for _, token := range []string{"first-test-token", "second-test-token"} {
		client := testGitHubClient(t, token, handler)
		report, err := s.runSync(context.Background(), client, "example", true, true)
		if err != nil || len(s.state.Projects) != 1 || report.Removed != 0 || len(report.Warnings) != 0 {
			t.Fatalf("changed credential must not prove a missing project: error=%v report=%+v projects=%d", err, report, len(s.state.Projects))
		}
	}
}

func TestGitHubErrorDoesNotEchoBodyOrURL(t *testing.T) {
	const token = "synthetic-token"
	client := testGitHubClient(t, token, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-GitHub-Request-Id", "A0:01:2B:00")
		http.Error(w, `{"message":"`+r.Header.Get("Authorization")+" "+r.URL.RawQuery+`"}`, 422)
	})
	got, _ := client.request(context.Background(), "/repos/example/repo/commits?fake=synthetic-query", githubJSON)
	if err := got.Meta.Err(); err == nil || got.Meta.Status != FetchUnavailable || strings.Contains(err.Error(), token) || strings.Contains(err.Error(), "synthetic-query") || !strings.Contains(err.Error(), "A0:01:2B:00") {
		t.Fatalf("wrong error classification or diagnostic: %v", err)
	}
}

func TestWeeklyActivityUsesLocalWeekBoundary(t *testing.T) {
	loc := time.FixedZone("UTC+8", 8*3600)
	now := time.Date(2026, 11, 23, 0, 30, 0, 0, loc) // Monday 00:30 local.
	commits := []Commit{
		{Date: now}, // Current local week, even though it is Sunday in UTC.
		{Date: time.Date(2026, 11, 22, 23, 30, 0, 0, loc)},      // Previous local week.
		{Date: time.Date(2026, 11, 22, 16, 30, 0, 0, time.UTC)}, // Same instant as now, but stored in UTC.
		{Date: time.Date(2026, 11, 16, 0, 30, 0, 0, loc)},       // Previous Monday.
	}
	got := weeklyActivity(commits, now)
	if got[11] != 2 || got[10] != 2 {
		t.Fatalf("weekly activity = %v, want current=2 previous=2", got)
	}
}

func TestWeeklyActivityAcrossDSTBoundary(t *testing.T) {
	loc, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name string
		now  time.Time
		prev time.Time
	}{
		{
			name: "spring forward 167-hour week",
			now:  time.Date(2026, 3, 9, 0, 30, 0, 0, loc),
			prev: time.Date(2026, 3, 2, 23, 30, 0, 0, loc),
		},
		{
			name: "fall back 169-hour week",
			now:  time.Date(2026, 11, 2, 0, 30, 0, 0, loc),
			prev: time.Date(2026, 10, 26, 23, 30, 0, 0, loc),
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			got := weeklyActivity([]Commit{{Date: test.now}, {Date: test.prev}}, test.now)
			if got[11] != 1 || got[10] != 1 {
				t.Fatalf("weekly activity = %v, want current=1 previous=1", got)
			}
		})
	}
}

func TestDecodeTextUTF16BE(t *testing.T) {
	units := utf16.Encode([]rune("宿舍签到\r\n第二行"))
	raw := []byte{0xfe, 0xff}
	for _, unit := range units {
		raw = append(raw, byte(unit>>8), byte(unit))
	}
	if got, want := decodeText(raw), "宿舍签到\n第二行"; got != want {
		t.Fatalf("decodeText utf16be = %q, want %q", got, want)
	}
}
