//go:build e2e && !js

package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"testing"
)

// Stage A drives the real sync against this mock. Every draft endpoint the sync
// can reach must answer deterministically, otherwise a probe that fires later
// changes what the smoke run observes.
func TestDraftSmokeTransportAnswersEveryDraftEndpoint(t *testing.T) {
	transport := draftSmokeTransport{}
	for _, path := range []string{
		"/users/vibedeck-af5",
		"/users/vibedeck-af5/repos",
		"/repos/vibedeck-af5/draft/readme",
		"/repos/vibedeck-af5/draft/commits",
		"/repos/vibedeck-af5/draft/releases",
		"/repos/vibedeck-af5/draft/languages",
		"/repos/vibedeck-af5/draft/contents",
	} {
		response, err := transport.RoundTrip(mockGitHubRequest(path))
		if err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		body, err := io.ReadAll(response.Body)
		_ = response.Body.Close()
		if err != nil || response.StatusCode != http.StatusOK || len(body) == 0 {
			t.Fatalf("%s: status %d, body %q, %v", path, response.StatusCode, body, err)
		}
	}
	// A complete root listing that already contains a README keeps a D7
	// absence probe conservative instead of confirming an absent README.
	response, err := transport.RoundTrip(mockGitHubRequest("/repos/vibedeck-af5/draft/contents"))
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	var entries []ghContentEntry
	if err := json.NewDecoder(response.Body).Decode(&entries); err != nil {
		t.Fatalf("contents is not a JSON array: %v", err)
	}
	if candidate, _ := readmeCandidates(entries); !candidate {
		t.Fatalf("contents listing no longer holds a README: %+v", entries)
	}
	// An endpoint outside the mock must fail loudly rather than answer 200.
	if _, err := transport.RoundTrip(mockGitHubRequest("/repos/vibedeck-af5/draft/unknown")); err == nil {
		t.Fatal("the smoke transport answered an unknown draft endpoint")
	}
}

func mockGitHubRequest(path string) *http.Request {
	return &http.Request{
		Method: http.MethodGet,
		URL:    &url.URL{Scheme: "https", Host: "api.github.com", Path: path, RawQuery: "ref=main"},
		Header: make(http.Header),
	}
}
