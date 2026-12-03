package deck

import (
	"strings"
	"testing"
	"time"
)

func TestAF2ConcurrentSettingsDoNotLoseSyncOnStart(t *testing.T) {
	s := testSyncService(t)
	firstResolving, finishFirst := make(chan struct{}), make(chan struct{})
	s.tokenDeps = &tokenPolicyDeps{ReadEnv: func(name string) string {
		if name == tokenSourceDedicatedEnv {
			close(firstResolving)
			<-finishFirst
		}
		return ""
	}}
	allow := true
	edit := SettingsInput{Username: "example", IncludeForks: true, AllowExternalToken: &allow}
	result := make(chan error, 1)
	go func() {
		_, err := s.SaveSettings(edit)
		result <- err
	}()
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	select {
	case <-firstResolving:
	case <-timer.C:
		close(finishFirst)
		t.Fatal("slow save did not reach its isolated credential resolution")
	}
	_, err := s.SaveSettings(SettingsInput{Username: "example", IncludeForks: true, SyncOnStart: true})
	close(finishFirst)
	if err != nil {
		t.Fatal(err)
	}
	select {
	case err = <-result:
	case <-timer.C:
		t.Fatal("slow save did not finish")
	}
	if err == nil || !s.state.Settings.SyncOnStart || s.state.Settings.AllowExternalToken {
		t.Fatalf("earlier save overwrote a committed setting: state=%+v err=%v", s.state.Settings, err)
	}
	data := workspaceBytes(t, s.path)
	reopened, _, err := decodeWorkspace(data)
	if err != nil || !reopened.Settings.SyncOnStart || reopened.Settings.AllowExternalToken {
		t.Fatalf("disk and memory disagree: %v", err)
	}
}

func TestAF2EmptyProjectArrayAcceptedButNullIsAmbiguous(t *testing.T) {
	for _, document := range []string{
		`{"version":1,"user":{"login":"example"},"settings":{"username":"example"},"projects":null}`,
		`{"version":2,"user":{},"settings":{},"projects":null}`,
	} {
		if state, _, err := decodeWorkspace([]byte(document)); state != nil || err == nil {
			t.Errorf("accepted an ambiguous project collection as empty: %+v, %v", state, err)
		}
		state, _, err := decodeWorkspace([]byte(strings.Replace(document, "null", "[]", 1)))
		if err != nil || state == nil || state.Projects == nil || len(state.Projects) != 0 {
			t.Errorf("rejected an explicitly empty project collection: %+v, %v", state, err)
		}
	}
}

func TestAF2ImportRejectsInvalidURLsAndProjectText(t *testing.T) {
	for _, tc := range []struct {
		name   string
		modify func(*appState)
	}{
		{"unsupported homepage protocol", func(s *appState) { s.Projects[0].Homepage = "ftp://example.invalid/" }},
		{"invalid repository URL", func(s *appState) { s.Projects[0].URL = "https:///missing-host" }},
		{"relative commit URL", func(s *appState) { s.Projects[0].Commits = []Commit{{URL: "relative/commit"}} }},
		{"oversized description", func(s *appState) { s.Projects[0].Description = strings.Repeat("x", 4097) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := &appState{Projects: []*Project{{ID: 1, Name: "fixture", Stage: StageIdea, URL: "https://github.com/example/fixture"}}}
			tc.modify(s)
			exported, err := encodeWorkspaceExport(s, time.Now())
			if err != nil {
				t.Fatal(err)
			}
			if got, err := decodeWorkspaceExport(exported); got != nil || err == nil {
				t.Fatal("invalid portable data was accepted")
			}
		})
	}
}
