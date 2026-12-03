package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// BenchmarkStageASync measures a full local round through HTTP, merge, and the
// locked JSON store. Loopback responses use the same payloads at each scale.
func BenchmarkStageASync(b *testing.B) {
	for _, total := range []int{8, 50, 200} {
		for _, revalidate := range []bool{false, true} {
			mode := "full"
			if revalidate {
				mode = "revalidate"
			}
			b.Run(fmt.Sprintf("%d/%s", total, mode), func(b *testing.B) {
				benchmarkStageASync(b, total, revalidate)
			})
		}
	}
}

func benchmarkStageASync(b *testing.B, total int, revalidate bool) {
	const pageSize = 100
	repos := make([]ghRepo, total)
	for i := range repos {
		name := fmt.Sprintf("project-%d", i+1)
		repos[i] = ghRepo{ID: int64(i + 1), Name: name, FullName: "example/" + name, DefaultBranch: "main", Language: "Go"}
	}
	pages := make([][]byte, 0, (total+pageSize-1)/pageSize)
	for start := 0; start < total; start += pageSize {
		page, err := json.Marshal(repos[start:min(start+pageSize, total)])
		if err != nil {
			b.Fatal(err)
		}
		pages = append(pages, page)
	}
	commits := make([]ghCommit, 30)
	for i := range commits {
		commits[i].SHA = fmt.Sprintf("%040x", i+1)
		commits[i].Commit.Message = "Update the synthetic sync fixture"
		commits[i].Commit.Author.Date = time.Date(2026, time.November, 20, 0, 0, 0, 0, time.UTC)
	}
	history, err := json.Marshal(commits)
	if err != nil {
		b.Fatal(err)
	}
	payloads := map[string]string{
		"readme":    "# Example project\n\n" + strings.Repeat("A paragraph used for the local sync performance fixture.\n\n", 40),
		"languages": `{"Go":84000,"TypeScript":12000}`,
		"commits":   string(history),
		"releases":  `[{"tag_name":"v1.0.0","name":"Example release"}]`,
	}
	var requests, notModified atomic.Int64
	client := testGitHubClient(b, "synthetic-benchmark-token", func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.URL.Path == "/user" {
			_, _ = io.WriteString(w, `{"id":81,"login":"example"}`)
			return
		}
		if r.URL.Path == "/user/repos" {
			page, err := strconv.Atoi(r.URL.Query().Get("page"))
			if err != nil || page < 1 || page > len(pages) {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			w.Header().Set("Link", fmt.Sprintf(`<https://api.github.com/user/repos?page=%d>; rel="last"`, len(pages)))
			if benchmarkEntity(w, r, &notModified) {
				_, _ = w.Write(pages[page-1])
			}
			return
		}
		path := r.URL.Path
		endpoint := path[strings.LastIndexByte(path, '/')+1:]
		body, ok := payloads[endpoint]
		if !ok || !strings.HasPrefix(path, "/repos/example/") {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if benchmarkEntity(w, r, &notModified) {
			_, _ = io.WriteString(w, body)
		}
	})
	store := openJSONStore(b.TempDir(), false)
	b.Cleanup(func() { _ = store.Close() })
	initial := &appState{Version: dataVersion, Settings: Settings{Username: "example", IncludeForks: true}}
	if err := store.Save(b.Context(), initial); err != nil {
		b.Fatal(err)
	}
	s := &Service{state: initial, path: store.path, workspace: store.guard, store: store}
	sync := func(forceFull bool) {
		report, err := s.runSyncAtGeneration(b.Context(), client, "example", true, true, s.cacheGeneration, forceFull)
		if err != nil || len(report.Warnings) != 0 || !s.lastRun.Complete || len(s.state.Projects) != total {
			b.Fatalf("sync did not produce a complete %d-project workspace after %d requests (%d returned 304): %+v; warnings %v", total, requests.Load(), notModified.Load(), err, report.Warnings)
		}
	}
	if revalidate {
		sync(false)
	}
	requests.Store(0)
	notModified.Store(0)
	b.ReportAllocs()
	for b.Loop() {
		sync(!revalidate)
	}
	wantRequests := int64(1 + len(pages) + 4*total)
	wantNotModified := int64(0)
	if revalidate {
		wantNotModified = wantRequests - 1
	}
	if requests.Load() != wantRequests*int64(b.N) || notModified.Load() != wantNotModified*int64(b.N) {
		b.Fatalf("incorrect request budget: %d requests, %d valid 304s in %d rounds", requests.Load(), notModified.Load(), b.N)
	}
	b.ReportMetric(float64(requests.Load())/float64(b.N), "requests/op")
	b.ReportMetric(float64(notModified.Load())/float64(b.N), "304s/op")
}

func benchmarkEntity(w http.ResponseWriter, r *http.Request, notModified *atomic.Int64) bool {
	const tag = `"stable-benchmark"`
	w.Header().Set("ETag", tag)
	if r.Header.Get("If-None-Match") == tag {
		notModified.Add(1)
		w.WriteHeader(http.StatusNotModified)
		return false
	}
	return true
}
