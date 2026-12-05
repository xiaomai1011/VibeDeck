package deck

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"reflect"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestETagKeyContext(t *testing.T) {
	a := newETagRound("Alice", "fake-1", nil)
	scope := etagScope{endpoint: "commits", repoID: 10, branch: "main"}
	path := "/repos/alice/repo/commits?ref=main&per_page=100"
	key := a.entry(path, githubJSON, scope)
	if key.Key != newETagRound("alice", "fake-1", nil).entry("/repos/alice/repo/commits?per_page=100&ref=main", githubJSON, scope).Key {
		t.Fatal("canonical query/login mismatched")
	}
	for _, modified := range []ETagEntry{
		newETagRound("bob", "fake-1", nil).entry(path, githubJSON, scope),
		newETagRound("Alice", "fake-2", nil).entry(path, githubJSON, scope),
		a.entry(path, githubRaw, scope),
		a.entry(strings.Replace(path, "/repo/", "/renamed/", 1), githubJSON, scope),
		a.entry(strings.Replace(path, "ref=main", "ref=dev", 1), githubJSON, scope),
		a.entry(path, githubJSON, etagScope{endpoint: "commits", repoID: 10, branch: "develop"}),
		a.entry(path, githubJSON, etagScope{endpoint: "commits", repoID: 11, branch: "main"}),
	} {
		if key.Key == modified.Key {
			t.Fatalf("collision for %+v", modified)
		}
	}
}

func TestETagRevalidationAndFallback(t *testing.T) {
	for _, tc := range []struct {
		name       string
		damage     string
		serverMode string
		wants      []string
		status     FetchStatus
		verified   bool
	}{
		{"verified", "", "conditional", []string{`"v1"`}, FetchNotModified, true},
		{"no-cache", "missing", "double304", []string{"", ""}, FetchTransientError, false},
		{"corrupt-value", "hash", "conditional", []string{""}, FetchOK, false},
		{"wrong-request-context", "context", "conditional", []string{""}, FetchOK, false},
		{"missing-current-value", "present", "conditional", []string{""}, FetchOK, false},
		{"mismatched-304-validator", "", "mismatch", []string{`"v1"`, ""}, FetchOK, false},
		{"malformed-200-isnt-cached", "missing", "malformed", []string{""}, FetchTransientError, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := "/repos/alice/repo/languages"
			scope := etagScope{endpoint: "languages", repoID: 1, branch: "main"}
			var requests []string
			client := testGitHubClient(t, "", func(w http.ResponseWriter, r *http.Request) {
				tag := r.Header.Get("If-None-Match")
				requests = append(requests, tag)
				w.Header().Set("ETag", `"v1"`)
				switch {
				case tc.serverMode == "double304":
					w.WriteHeader(304)
				case tc.serverMode == "mismatch" && tag != "":
					w.Header().Set("ETag", `"unexpected"`)
					w.WriteHeader(304)
				case tag != "":
					w.WriteHeader(304)
				case tc.serverMode == "malformed":
					fmt.Fprint(w, `null`)
				default:
					fmt.Fprint(w, `{"Go":3}`)
				}
			})
			round := newETagRound("alice", "", nil)
			entry := round.entry(path, githubJSON, scope)
			entry.ETag, entry.ValuePresent, entry.body = `"v1"`, true, []byte(`{"Go":3}`)
			entry.ValueHash = representationHash(entry.body, nil)
			entry.FetchedAt = time.Now().Add(-time.Hour)
			entry.LastVerifiedAt = entry.FetchedAt
			k := entry.Key
			switch tc.damage {
			case "hash":
				entry.body = []byte(`{"Go":9}`)
			case "present":
				entry.ValuePresent = false
			case "context":
				entry.AuthID = "wrong"
			}
			if tc.damage != "missing" {
				round.previous = etagCache{k: entry}
			}
			client.etags = round
			result, _ := requestJSON(context.Background(), client, path, func(v map[string]int) bool { return true }, scope)
			if result.Meta.Status != tc.status || result.Meta.CacheVerified != tc.verified || !reflect.DeepEqual(requests, tc.wants) {
				t.Fatalf("meta=%+v requests=%v want %s/%v %v", result.Meta, requests, tc.status, tc.verified, tc.wants)
			}
			if tc.verified && (result.Value["Go"] != 3 || !round.staged[k].LastVerifiedAt.After(entry.FetchedAt) || result.Meta.action() != ActionNoop) {
				t.Fatal("304 didn't preserve representation or update verification time")
			}
			if tc.serverMode == "malformed" && len(round.staged) != 0 {
				t.Fatal("malformed value cached")
			}
		})
	}
}

func TestETagPageChainAndPriorStateOnFailure(t *testing.T) {
	var round atomic.Int32
	var details atomic.Int32
	client := testGitHubClient(t, "", func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/users/example":
			fmt.Fprint(w, `{"id":81,"login":"example"}`)
		case "/users/example/repos":
			switch r.URL.Query().Get("page") {
			case "1":
				w.Header().Set("ETag", `"p1"`)
				if round.Load() != 0 {
					if r.Header.Get("If-None-Match") != `"p1"` {
						t.Error("missing page 1 validator")
					}
					w.WriteHeader(304)
					return // Link is omitted on this 304.
				}
				w.Header().Set("Link", `<https://api.github.com/users/example/repos?page=2>; rel="next"`)
				fmt.Fprint(w, `[{"id":1,"name":"one","full_name":"example/one"}]`)
			case "2":
				if round.Load() == 2 {
					w.WriteHeader(500)
					return
				}
				if round.Load() == 1 && r.Header.Get("If-None-Match") != `"p2-v1"` {
					t.Error("missing page 2 validator")
				}
				n := round.Load() + 1
				w.Header().Set("ETag", fmt.Sprintf(`"p2-v%d"`, n))
				fmt.Fprintf(w, `[{"id":%d,"name":"p%d","full_name":"example/p%d"}]`, n+1, n, n)
			default:
				t.Error("unexpected page")
				w.WriteHeader(404)
			}
		default:
			details.Add(1)
			switch {
			case strings.HasSuffix(r.URL.Path, "/readme"):
				fmt.Fprint(w, "# demo")
			case strings.HasSuffix(r.URL.Path, "/languages"):
				fmt.Fprint(w, `{}`)
			default:
				fmt.Fprint(w, `[]`)
			}
		}
	})
	s := testSyncService(t)
	ctx := context.Background()
	for i := int32(0); i < 2; i++ {
		round.Store(i)
		if _, err := s.runSync(ctx, client, "example", true, false); err != nil {
			t.Fatal(err)
		}
	}
	if len(s.state.Projects) != 3 || details.Load() != 16 {
		t.Fatalf("did not read both pages and independent details: %d projects %d requests", len(s.state.Projects), details.Load())
	}
	if s.lastRun.StartedAt.IsZero() || s.lastRun.EndedAt.Before(s.lastRun.StartedAt) {
		t.Fatalf("invalid sync times: %v to %v", s.lastRun.StartedAt, s.lastRun.EndedAt)
	}
	before, _ := os.ReadFile(s.path)
	cache := s.etags
	oldState := s.state
	round.Store(2)
	if _, err := s.runSync(ctx, client, "example", true, false); err == nil {
		t.Fatal("partial page chain accepted")
	}
	after, _ := os.ReadFile(s.path)
	if !bytes.Equal(before, after) || s.state != oldState || !reflect.DeepEqual(cache, s.etags) || details.Load() != 16 {
		t.Fatal("failed list changed published data or started details")
	}
}

func TestETagScopeInvalidationAndForce(t *testing.T) {
	var round atomic.Int32
	var wants atomic.Value
	wants.Store("")
	handler := func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/user", "/users/example":
			fmt.Fprint(w, `{"id":81,"login":"example"}`)
		case "/user/repos", "/users/example/repos":
			name, branch := "repo", "main"
			if round.Load() >= 3 {
				name = "renamed"
			}
			if round.Load() >= 4 {
				branch = "dev"
			}
			fmt.Fprintf(w, `[{"id":1,"name":%q,"full_name":%q,"default_branch":%q}]`, name, "example/"+name, branch)
		default:
			if strings.HasSuffix(r.URL.Path, "/readme") {
				tag := r.Header.Get("If-None-Match")
				if tag != wants.Load().(string) {
					t.Errorf("round=%d If-None-Match=%q want %q", round.Load(), tag, wants.Load())
				}
				w.Header().Set("ETag", `"r1"`)
				if tag != "" {
					w.WriteHeader(304)
				} else {
					fmt.Fprint(w, "# original")
				}
			} else if strings.HasSuffix(r.URL.Path, "/languages") {
				fmt.Fprint(w, `{}`)
			} else {
				fmt.Fprint(w, `[]`)
			}
		}
	}
	s := testSyncService(t)
	original := testGitHubClient(t, "", handler)
	rotated := testGitHubClient(t, "synthetic-token", handler)
	for i, tc := range []struct {
		c            *githubClient
		tag          string
		force, reset bool
	}{
		{original, "", false, false}, {original, `"r1"`, false, false},
		{rotated, "", false, false}, {rotated, "", false, false}, {rotated, "", false, false},
		{rotated, `"r1"`, false, false}, {rotated, "", true, false}, {rotated, "", false, true},
		{rotated, "", false, false},
	} {
		if i == 8 {
			s.state.Projects[0].Readme = "tampered local value"
		}
		round.Store(int32(i))
		wants.Store(tc.tag)
		if tc.reset {
			s.resetETagsLocked()
		}
		if _, err := s.runSyncAtGeneration(context.Background(), tc.c, "example", true, tc.c.token != "", s.cacheGeneration, tc.force); err != nil {
			t.Fatal(err)
		}
		if s.state.Projects[0].Readme != "# original" || !s.lastRun.Complete {
			t.Fatalf("lost 304 README or incomplete: %+v", s.lastRun)
		}
	}
}

func TestA2CanceledRoundLeavesStateAndCacheUnchanged(t *testing.T) {
	var phase atomic.Bool
	var cancel context.CancelFunc
	var postCancel atomic.Int32
	client := testGitHubClient(t, "", func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/users/example":
			fmt.Fprint(w, `{"id":81,"login":"example"}`)
		case "/users/example/repos":
			fmt.Fprint(w, `[{"id":1,"name":"repo","full_name":"example/repo"}]`)
		case "/repos/example/repo/readme":
			w.Header().Set("ETag", `"readme"`)
			if phase.Load() {
				cancel()
				return
			}
			fmt.Fprint(w, "# first")
		default:
			if phase.Load() {
				postCancel.Add(1)
			}
			if strings.HasSuffix(r.URL.Path, "/languages") {
				fmt.Fprint(w, `{}`)
			} else {
				fmt.Fprint(w, `[]`)
			}
		}
	})
	s := testSyncService(t)
	if _, err := s.runSync(context.Background(), client, "example", true, false); err != nil {
		t.Fatal(err)
	}
	old := s.state
	saved, _ := os.ReadFile(s.path)
	cache, lastRun := s.etags, s.lastRun
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	cancel = stop
	phase.Store(true)
	if _, err := s.runSync(ctx, client, "example", true, false); !errors.Is(err, context.Canceled) {
		t.Fatalf("wanted cancellation, got %v", err)
	}
	now, _ := os.ReadFile(s.path)
	if postCancel.Load() != 0 || s.state != old || !bytes.Equal(saved, now) || !reflect.DeepEqual(cache, s.etags) || s.lastRun != lastRun {
		t.Fatal("canceled round advanced requests or changed state")
	}
}

func TestA2ProgressWorkerAndRequestBudget(t *testing.T) {
	for _, total := range []int{8, 50} {
		t.Run(strconv.Itoa(total), func(t *testing.T) {
			var active, peak, requests atomic.Int32
			client := testGitHubClient(t, "", func(w http.ResponseWriter, r *http.Request) {
				requests.Add(1)
				switch r.URL.Path {
				case "/users/example":
					fmt.Fprint(w, `{"id":81,"login":"example"}`)
				case "/users/example/repos":
					fmt.Fprint(w, "[")
					for i := 1; i <= total; i++ {
						if i > 1 {
							fmt.Fprint(w, ",")
						}
						fmt.Fprintf(w, `{"id":%d,"name":"r%d","full_name":"example/r%d"}`, i, i, i)
					}
					fmt.Fprint(w, "]")
				default:
					n := active.Add(1)
					defer active.Add(-1)
					for p := peak.Load(); n > p && !peak.CompareAndSwap(p, n); p = peak.Load() {
					}
					if strings.HasSuffix(r.URL.Path, "/languages") {
						fmt.Fprint(w, `{}`)
					} else if strings.HasSuffix(r.URL.Path, "/readme") {
						fmt.Fprint(w, "# test")
					} else {
						fmt.Fprint(w, `[]`)
					}
				}
			})
			last := -1
			if _, all, err := client.sync(context.Background(), "example", true, false, workspaceIdentity{}, func(done, count int, _ string) {
				if done != last+1 || count != total {
					t.Errorf("progress %d/%d after %d", done, count, last)
				}
				last = done
			}); err != nil || len(all) != total {
				t.Fatalf("sync %d: %v", len(all), err)
			}
			if last != total || peak.Load() > 4 || requests.Load() != int32(2+4*total) {
				t.Fatalf("last=%d peak=%d requests=%d", last, peak.Load(), requests.Load())
			}
		})
	}
}
