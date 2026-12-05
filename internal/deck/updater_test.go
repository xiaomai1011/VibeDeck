package deck

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestCompareVersions(t *testing.T) {
	for _, tc := range []struct {
		a, b string
		want int
	}{
		{"1.0.0-preview.1", "1.0.0", -1},
		{"1.0.0", "1.1.0-preview.1", -1},
		{"1.1.0-preview.1", "1.1.0-preview.2", -1},
		{"1.1.0-preview.2", "1.1.0", -1},
		{"1.1.0-preview.2", "1.1.0-preview.10", -1},
		{"1.1.0-preview.1", "1.1.0-preview.1.extra", -1},
		{"1.1.0-preview.2", "1.1.0-preview.a", -1},
		{"1.1.0-alpha", "1.1.0-beta", -1},
		{"1.0.9", "1.0.10", -1},
		{"1.9.9", "1.10.0", -1},
		{"1.99.99", "2.0.0", -1},
		{"99999999999999999999.0.0", "100000000000000000000.0.0", -1},
		{"v1.1.0+build.1", "1.1.0+build.2", 0},
	} {
		if got := compareVersions(tc.a, tc.b); got != tc.want {
			t.Errorf("compareVersions(%q, %q) = %d, want %d", tc.a, tc.b, got, tc.want)
		}
		if got := compareVersions(tc.b, tc.a); got != -tc.want {
			t.Errorf("compareVersions(%q, %q) = %d, want %d", tc.b, tc.a, got, -tc.want)
		}
	}
}

func TestCheckGitHubReleaseUpdate(t *testing.T) {
	const stable = `{"tag_name":"v1.2.0","body":"更新说明","published_at":"2026-10-01T12:00:00Z"}`
	const releases = `[
		{"tag_name":"v9.0.0","draft":true},
		{"tag_name":"v9.0.0-preview.01","prerelease":true},
		{"tag_name":"v9.0"},
		{"tag_name":"v1.3.0-preview.2","prerelease":true},
		{"tag_name":"v1.3.0-preview.10","prerelease":true},
		` + stable + `]`
	for _, tc := range []struct {
		name, body, current, wantVersion, wantError string
		preview                                     bool
		status                                      int
	}{
		{name: "stable latest", body: stable, current: "1.1.0", wantVersion: "1.2.0"},
		{name: "preview skips drafts and malformed tags", body: releases, current: "1.1.0", wantVersion: "1.3.0-preview.10", preview: true},
		{name: "stable replaces preview", body: stable, current: "1.2.0-preview.1", wantVersion: "1.2.0"},
		{name: "already current", body: stable, current: "v1.2.0+build.1"},
		{name: "older release", body: stable, current: "1.3.0"},
		{name: "stable refuses preview", body: `{"tag_name":"v1.3.0-preview.1","prerelease":true}`, current: "1.1.0"},
		{name: "HTTP error", current: "1.1.0", status: http.StatusForbidden, wantError: "HTTP 403"},
		{name: "oversized response", body: stable + strings.Repeat(" ", maxAppReleaseBody), current: "1.1.0", wantError: "大小限制"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := testGitHubClient(t, "", func(w http.ResponseWriter, r *http.Request) {
				path := "/repos/" + appUpdateRepo + "/releases"
				if tc.preview {
					path += "?per_page=15"
				} else {
					path += "/latest"
				}
				if r.Method != http.MethodGet || r.URL.RequestURI() != path {
					t.Errorf("unexpected request: %s %s", r.Method, r.URL.RequestURI())
				}
				if r.Header.Get("Accept") != githubJSON || r.Header.Get("User-Agent") != "VibeDeck/"+tc.current ||
					r.Header.Get("X-GitHub-Api-Version") != "2022-11-28" || r.Header.Get("Authorization") != "" {
					t.Errorf("unexpected request headers: %v", r.Header)
				}
				if tc.status != 0 {
					w.WriteHeader(tc.status)
				}
				fmt.Fprint(w, tc.body)
			})
			candidate, err := checkGitHubReleaseUpdate(t.Context(), client.http.Transport, tc.current, tc.preview)
			if tc.wantError != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantError) || candidate != nil {
					t.Fatalf("candidate = %+v, err = %v, want %q", candidate, err, tc.wantError)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if tc.wantVersion == "" {
				if candidate != nil {
					t.Fatalf("unexpected update: %+v", candidate)
				}
				return
			}
			if candidate == nil || candidate.Version != tc.wantVersion || candidate.Install != nil || candidate.ReleaseURL != appReleasesURL+"/tag/v"+tc.wantVersion {
				t.Fatalf("unexpected candidate: %+v", candidate)
			}
			if tc.wantVersion == "1.2.0" && (candidate.Notes != "更新说明" || candidate.PublishedAt.Format(time.RFC3339) != "2026-10-01T12:00:00Z") {
				t.Fatalf("release metadata missing: %+v", candidate)
			}
		})
	}
}

type fakeAppUpdater struct {
	check    func(context.Context, bool) (*appUpdateCandidate, error)
	relaunch func(context.Context) error
}

func (fakeAppUpdater) CurrentVersion() string { return fallbackAppVersion }
func (fakeAppUpdater) CanCheck() bool         { return true }
func (fakeAppUpdater) CanSelfUpdate() bool    { return true }
func (fakeAppUpdater) DisabledReason() string { return "" }
func (f fakeAppUpdater) Check(ctx context.Context, preview bool) (*appUpdateCandidate, error) {
	return f.check(ctx, preview)
}
func (f fakeAppUpdater) Relaunch(ctx context.Context) error { return f.relaunch(ctx) }

func TestServiceUpdateLifecycle(t *testing.T) {
	s := new(Service)
	checkCount, relaunchCount := 0, 0
	var next *appUpdateCandidate
	s.updaterBackend = fakeAppUpdater{
		check: func(_ context.Context, preview bool) (*appUpdateCandidate, error) {
			if preview {
				t.Error("preview updates must default to off")
			}
			checkCount++
			return next, nil
		},
		relaunch: func(context.Context) error { relaunchCount++; return nil },
	}
	next = &appUpdateCandidate{Version: "1.2.0", Notes: "更新说明", Install: func(_ context.Context, progress func(int64, int64)) error {
		progress(25, 100)
		if state := s.GetUpdateState(); state.Status != UpdateDownloading || state.Percent != 25 || state.DownloadedBytes != 25 || state.TotalBytes != 100 {
			t.Errorf("progress: %+v", state)
		}
		progress(100, 100)
		return nil
	}}
	if err := s.RelaunchForUpdate(t.Context()); err == nil || relaunchCount != 0 {
		t.Fatalf("relaunch was allowed before installation: %v", err)
	}
	state, err := s.CheckForUpdate(t.Context())
	if err != nil || state.Status != UpdateAvailable || state.AvailableVersion != "1.2.0" || state.ReleaseNotes != next.Notes || state.LastCheckedAt == "" {
		t.Fatalf("check: %+v, %v", state, err)
	}
	state, err = s.DownloadAndInstallUpdate(t.Context())
	if err != nil || state.Status != UpdateReady || !state.RestartRequired || state.Percent != 100 || checkCount != 1 {
		t.Fatalf("install: %+v, %v, %d checks", state, err, checkCount)
	}
	if err := s.RelaunchForUpdate(t.Context()); err != nil || relaunchCount != 1 {
		t.Fatalf("relaunch: %d calls, %v", relaunchCount, err)
	}
	// Both the same release and an empty feed preserve an installed update.
	for _, candidate := range []*appUpdateCandidate{next, nil} {
		next = candidate
		state, err = s.CheckForUpdate(t.Context())
		if err != nil || state.Status != UpdateReady || !state.RestartRequired || state.AvailableVersion != "1.2.0" {
			t.Fatalf("check after installation: %+v, %v", state, err)
		}
	}
}

func TestServiceUpdateDeduplicatesRequests(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	var checks, installs atomic.Int32
	installing := make(chan struct{})
	finish := make(chan struct{})
	s := &Service{updaterBackend: fakeAppUpdater{check: func(context.Context, bool) (*appUpdateCandidate, error) {
		checks.Add(1)
		return &appUpdateCandidate{Version: "1.2.0", Install: func(ctx context.Context, _ func(int64, int64)) error {
			if installs.Add(1) == 1 {
				close(installing)
			}
			select {
			case <-finish:
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		}}, nil
	}}}
	type result struct {
		state UpdateState
		err   error
	}
	done := make(chan result, 2)
	download := func() {
		state, err := s.DownloadAndInstallUpdate(ctx)
		done <- result{state, err}
	}
	go download()
	select {
	case <-installing:
	case <-ctx.Done():
		t.Fatal("install did not start")
	}
	if state, err := s.CheckForUpdate(ctx); err != nil || state.Status != UpdateDownloading {
		t.Errorf("check during install: %+v, %v", state, err)
	}
	go download()
	close(finish)
	for range 2 {
		select {
		case got := <-done:
			if got.err != nil || got.state.Status != UpdateReady || !got.state.RestartRequired {
				t.Errorf("install: %+v, %v", got.state, got.err)
			}
		case <-ctx.Done():
			t.Fatal("install did not finish")
		}
	}
	if checks.Load() != 1 || installs.Load() != 1 {
		t.Fatalf("checks = %d, installs = %d", checks.Load(), installs.Load())
	}
}

func TestServiceUpdateIgnoresInflightCheckAfterChangingChannel(t *testing.T) {
	s := testSyncService(t)
	s.updaterBackend = fakeAppUpdater{check: func(_ context.Context, preview bool) (*appUpdateCandidate, error) {
		if !preview {
			t.Error("check did not use the selected channel")
		}
		if state, err := s.SetUpdatePreferences(true, false); err != nil || state.Status != UpdateChecking {
			t.Errorf("change channel during check: %+v, %v", state, err)
		}
		return &appUpdateCandidate{Version: "1.2.0-preview.1"}, nil
	}}
	if _, err := s.SetUpdatePreferences(true, true); err != nil {
		t.Fatal(err)
	}
	state, err := s.CheckForUpdate(t.Context())
	if err != nil || state.Status != UpdateIdle || state.IncludePrerelease || state.AvailableVersion != "" || state.LastCheckedAt != "" {
		t.Fatalf("stale check result: %+v, %v", state, err)
	}
}

func TestServiceUpdateInstallFailureCanRetry(t *testing.T) {
	failure := errors.New("invalid Ed25519 signature")
	attempts := 0
	s := &Service{updaterBackend: fakeAppUpdater{check: func(context.Context, bool) (*appUpdateCandidate, error) {
		return &appUpdateCandidate{Version: "1.2.0", Install: func(context.Context, func(int64, int64)) error {
			attempts++
			if attempts == 1 {
				return failure
			}
			return nil
		}}, nil
	}}}
	state, err := s.DownloadAndInstallUpdate(t.Context())
	if !errors.Is(err, failure) || state.Status != UpdateError || state.RestartRequired {
		t.Fatalf("install failure: %+v, %v", state, err)
	}
	state, err = s.DownloadAndInstallUpdate(t.Context())
	if err != nil || state.Status != UpdateReady || !state.RestartRequired {
		t.Fatalf("install retry: %+v, %v", state, err)
	}
}

func TestServiceUpdatePreferencesStayLocal(t *testing.T) {
	dir := t.TempDir()
	open := func() *Service {
		s := &Service{updaterBackend: fakeAppUpdater{}}
		if err := s.openWorkspaceLocked(dir); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = s.closeWorkspace() })
		return s
	}
	s := open()
	if state := s.GetUpdateState(); !state.AutoCheck || state.IncludePrerelease {
		t.Fatalf("incorrect defaults: %+v", state)
	}
	if state, err := s.SetUpdatePreferences(false, true); err != nil || state.AutoCheck || !state.IncludePrerelease {
		t.Fatalf("save preferences: %+v, %v", state, err)
	}
	if err := s.closeWorkspace(); err != nil {
		t.Fatal(err)
	}
	s = open()
	if state := s.GetUpdateState(); state.AutoCheck || !state.IncludePrerelease {
		t.Fatalf("reloaded preferences: %+v", state)
	}
	if view := s.settingsViewLocked(); view.AutoCheckUpdates || !view.UpdateIncludePrerelease {
		t.Fatalf("settings view: %+v", view)
	}
	reader := open()
	if _, err := reader.SetUpdatePreferences(true, false); !errors.Is(err, ErrReadOnly) {
		t.Fatalf("read-only preferences: %v", err)
	}
	data, err := encodeWorkspaceExport(s.state, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(data, []byte(`"disableAutoUpdateCheck"`)) || bytes.Contains(data, []byte(`"updateIncludePrerelease"`)) {
		t.Fatal("export includes local preferences")
	}
	imported, err := decodeWorkspaceExport(data)
	if err != nil {
		t.Fatal(err)
	}
	s.pendingImport = &pendingWorkspaceImport{id: "test-import", state: imported, base: s.workspace.stamp, expires: time.Now().Add(time.Minute)}
	if err := s.ConfirmImport(t.Context(), "test-import", true); err != nil {
		t.Fatal(err)
	}
	if state := s.GetUpdateState(); state.AutoCheck || !state.IncludePrerelease {
		t.Fatalf("import replaced local preferences: %+v", state)
	}
}
