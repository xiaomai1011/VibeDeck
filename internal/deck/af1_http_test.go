package deck

import (
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"testing/iotest"
	"testing/synctest"
	"time"
)

func TestAF1ResponseBodyRetry(t *testing.T) {
	const path = "/repos/example/repo/languages"
	scope := etagScope{endpoint: "languages", repoID: 1, branch: "main"}
	for _, tc := range []struct {
		name     string
		requests int32
		status   FetchStatus
	}{
		{"interrupted then complete", 2, FetchOK},
		{"malformed JSON", 1, FetchTransientError},
		{"oversized body", 1, FetchTransientError},
		{"oversized declared length", 1, FetchTransientError},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			client := testGitHubClient(t, "", func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != path {
					t.Errorf("unexpected request path %s", r.URL.Path)
				}
				if calls.Add(1) > 1 {
					w.Header().Set("ETag", `"complete"`)
					w.Header().Set("X-GitHub-Request-Id", "A0:01:02")
					fmt.Fprint(w, `{"Go":9}`)
					return
				}
				w.Header().Set("ETag", `"first"`)
				w.Header().Set("X-GitHub-Request-Id", "A0:01:01")
				switch tc.name {
				case "interrupted then complete":
					// The shorter JSON parses as-is. The wire length still proves
					// the response was interrupted and must not be published.
					w.Header().Set("Content-Length", "20")
					fmt.Fprint(w, `{"Go":1}`)
				case "malformed JSON":
					fmt.Fprint(w, `{"Go":`)
				case "oversized body":
					fmt.Fprint(w, strings.Repeat("a", maxGitHubBody+1))
				case "oversized declared length":
					w.Header().Set("Content-Length", strconv.Itoa(maxGitHubBody+1))
					fmt.Fprint(w, `{"Go":1}`)
				}
			})
			client.retry = deterministicGitHubRetry()
			client.etags = newETagRound("example", "", nil)
			got, headers := requestJSON(t.Context(), client, path, func(map[string]int) bool { return true }, scope)
			if calls.Load() != tc.requests || got.Meta.Status != tc.status || got.Meta.HTTPStatus != http.StatusOK {
				t.Fatalf("calls=%d, metadata=%+v; want %d and HTTP 200/%s", calls.Load(), got.Meta, tc.requests, tc.status)
			}
			if tc.status == FetchOK {
				key := client.etags.entry(path, githubJSON, scope).Key
				if got.Value["Go"] != 9 || got.Meta.RequestID != "A0:01:02" || headers.Get("ETag") != `"complete"` || client.etags.staged[key].ETag != `"complete"` {
					t.Fatal("only the complete retry response should be returned and staged")
				}
			} else if got.Value != nil || len(client.etags.staged) != 0 {
				t.Fatal("invalid representation was returned or staged")
			}
		})
	}
}

type af1RoundTripper func(*http.Request) (*http.Response, error)

func (tr af1RoundTripper) RoundTrip(req *http.Request) (*http.Response, error) { return tr(req) }

func TestAF1BodyReadRetryPolicy(t *testing.T) {
	for _, tc := range []struct {
		name       string
		bodyError  error
		retryAfter string
		timeout    time.Duration
		wantCalls  int
		wantWait   time.Duration
	}{
		{name: "attempt limit", bodyError: io.ErrUnexpectedEOF, wantCalls: 3, wantWait: 562500 * time.Microsecond},
		{name: "wait limit", bodyError: io.ErrUnexpectedEOF, retryAfter: "3", wantCalls: 2, wantWait: 3 * time.Second},
		{name: "cancellation during backoff", bodyError: io.ErrUnexpectedEOF, timeout: 10 * time.Millisecond, wantCalls: 1, wantWait: 10 * time.Millisecond},
		{name: "invalid gzip checksum", bodyError: gzip.ErrChecksum, wantCalls: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx := t.Context()
				if tc.timeout != 0 {
					var cancel context.CancelFunc
					ctx, cancel = context.WithTimeout(ctx, tc.timeout)
					defer cancel()
				}
				calls := 0
				client := newGitHubClient("")
				client.retry = deterministicGitHubRetry()
				client.http.Transport = af1RoundTripper(func(req *http.Request) (*http.Response, error) {
					calls++
					return &http.Response{
						Request: req, StatusCode: http.StatusOK,
						Header: http.Header{"Retry-After": {tc.retryAfter}},
						Body:   io.NopCloser(io.MultiReader(strings.NewReader("partial"), iotest.ErrReader(tc.bodyError))),
					}, nil
				})
				start := time.Now()
				got, _ := client.request(ctx, "/repos/example/repo/readme", githubRaw)
				if elapsed := time.Since(start); calls != tc.wantCalls || elapsed != tc.wantWait || got.Meta.Status != FetchTransientError || got.Meta.HTTPStatus != http.StatusOK || got.Value != nil {
					t.Fatalf("calls=%d elapsed=%s metadata=%+v body=%q; want %d/%s, HTTP 200 read failure and no body", calls, elapsed, got.Meta, got.Value, tc.wantCalls, tc.wantWait)
				}
			})
		})
	}
}

func TestAF1PaginationAtRepositoryLimit(t *testing.T) {
	for _, tc := range []struct {
		name     string
		lastLink string
		complete bool
	}{
		{"continuation", `<https://pagination.invalid/repos?page=11>; rel="next"`, false},
		{"full page without evidence of ending", "", false},
		{"known final page", `<https://pagination.invalid/repos?page=9>; rel="prev"`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			client := testGitHubClient(t, "", func(w http.ResponseWriter, r *http.Request) {
				page := int(calls.Add(1))
				if r.URL.Path != "/users/example/repos" || r.URL.Query().Get("page") != strconv.Itoa(page) || r.URL.Query().Get("per_page") != "100" || page > 10 {
					t.Errorf("unexpected pagination request %d: %s", page, r.URL)
					http.NotFound(w, r)
					return
				}
				if page < 10 {
					w.Header().Set("Link", fmt.Sprintf(`<https://pagination.invalid/repos?page=%d>; rel="next"`, page+1))
				} else if tc.lastLink != "" {
					w.Header().Set("Link", tc.lastLink)
				}
				fmt.Fprint(w, "[")
				for i := range 100 {
					if i > 0 {
						fmt.Fprint(w, ",")
					}
					id := (page-1)*100 + i + 1
					fmt.Fprintf(w, `{"id":%d,"name":"r%d","full_name":"example/r%d"}`, id, id, id)
				}
				fmt.Fprint(w, "]")
			})
			got, err := client.listRepos(t.Context(), "example", false)
			if calls.Load() != 10 {
				t.Fatalf("requested %d pages; want exactly 10", calls.Load())
			}
			if tc.complete {
				if err != nil || len(got.repos) != 1000 || len(got.meta) != 1000 || got.overlap {
					t.Fatalf("complete list failed: repos=%d meta=%d overlap=%v error=%v", len(got.repos), len(got.meta), got.overlap, err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), "截断") || !strings.Contains(err.Error(), "10 页") || !strings.Contains(err.Error(), "1000") || !strings.Contains(err.Error(), "原有项目已保留") {
				t.Fatalf("expected a readable truncation error with both limits and retention, got %v", err)
			}
			if len(got.repos) != 0 || len(got.meta) != 0 {
				t.Fatal("partial list was returned")
			}
		})
	}
}

func TestAF1RedirectedREADMEKeepsCacheAtAPIIdentity(t *testing.T) {
	const token = "synthetic-af1-token"
	const apiPath = "/repos/example/repo/readme"
	const rawPath = "/example/repo/main/README.md"
	scope := etagScope{endpoint: "readme", repoID: 1, branch: "main"}
	var apiCalls, rawCalls atomic.Int32
	client := testGitHubClient(t, token, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case apiPath:
			if r.Header.Get("Authorization") != "Bearer "+token {
				t.Error("API request lost its authorization")
			}
			call := apiCalls.Add(1)
			var wantTag string
			if call == 2 {
				wantTag = `"api"`
			}
			if got := r.Header.Get("If-None-Match"); got != wantTag {
				t.Errorf("API request %d: validator=%q, want %q", call, got, wantTag)
			}
			if call == 1 {
				w.Header().Set("ETag", `"api"`)
				fmt.Fprint(w, "direct README")
				return
			}
			w.Header().Set("Location", "https://raw.githubusercontent.com"+rawPath)
			w.WriteHeader(http.StatusFound)
		case rawPath:
			if r.Header.Get("Authorization") != "" || r.Header.Get("If-None-Match") != "" {
				t.Error("redirect sent authorization or an API validator to the raw host")
			}
			if rawCalls.Add(1) == 1 {
				w.Header().Set("ETag", `"api"`)
				w.WriteHeader(http.StatusNotModified)
				return
			}
			w.Header().Set("ETag", `"raw"`)
			fmt.Fprint(w, "raw README")
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
			http.NotFound(w, r)
		}
	})
	client.retry = deterministicGitHubRetry()
	var previous etagCache
	for _, want := range []struct {
		body       string
		redirected bool
		cacheLen   int
	}{
		{"direct README", false, 1},
		{"raw README", true, 0},
		{"raw README", true, 0},
	} {
		client.etags = newETagRound("example", token, previous)
		got, _ := client.fetchRepresentation(t.Context(), apiPath, githubRaw, scope, func([]byte) bool { return true })
		previous = client.etags.staged
		if got.Meta.Status != FetchOK || got.Meta.Redirected != want.redirected || got.Meta.CacheVerified || string(got.Value) != want.body || len(previous) != want.cacheLen {
			t.Fatalf("metadata=%+v body=%q cache size=%d; want %+v", got.Meta, got.Value, len(previous), want)
		}
	}
	if apiCalls.Load() != 4 || rawCalls.Load() != 3 {
		t.Fatalf("API/raw request counts = %d/%d; want 4/3", apiCalls.Load(), rawCalls.Load())
	}
}
