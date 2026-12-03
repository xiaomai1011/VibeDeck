package main

import (
	"fmt"
	"net/http"
	"testing"
)

func TestR2LegalRenameIsPartialNotFailed(t *testing.T) {
	client := testGitHubClient(t, "", func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/users/example":
			fmt.Fprint(w, `{"id":81,"login":"example"}`)
		case "/users/example/repos":
			fmt.Fprint(w, testRepoList)
		case "/repos/example/repo/readme":
			w.Header().Set("Location", githubAPI+"/repos/example/new/readme")
			w.WriteHeader(http.StatusMovedPermanently)
		case "/repositories/1":
			fmt.Fprint(w, `{"id":1,"name":"new","full_name":"example/new","html_url":"https://example.invalid/new"}`)
		case "/repos/example/repo/languages":
			fmt.Fprint(w, `{}`)
		case "/repos/example/repo/commits", "/repos/example/repo/releases":
			fmt.Fprint(w, `[]`)
		default:
			t.Errorf("followed unverified URL: %s", r.URL.Path)
			w.WriteHeader(http.StatusInternalServerError)
		}
	})
	s := testSyncService(t, oldTestProject())
	report, err := s.runSync(t.Context(), client, "example", true, false)
	if err != nil {
		t.Fatal(err)
	}
	run := report.Run
	if run.Coverage != syncPartial || run.Complete || run.FailedFields != 0 || run.VerifiedFields != 0 {
		t.Fatalf("legal rename was counted as failed details: coverage=%q complete=%t verified=%d failed=%d warnings=%+v", run.Coverage, run.Complete, run.VerifiedFields, run.FailedFields, report.WarningDetails)
	}
	if len(report.WarningDetails) != 1 || report.WarningDetails[0].Endpoint != "metadata" {
		t.Fatalf("legal move did not produce one metadata warning: %+v", report.WarningDetails)
	}
	if got := s.state.Projects[0]; got.FullName != "example/new" || got.Name != "new" {
		t.Fatalf("legal rename was not applied: %+v", got)
	}
}
