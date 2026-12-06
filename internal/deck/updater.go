package deck

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

const fallbackAppVersion = "1.3.1"
const appUpdateRepo = "xiaomai1011/VibeDeck"
const appReleasesURL = "https://github.com/" + appUpdateRepo + "/releases"
const maxAppReleaseBody = 1 << 20

type UpdateStatus string

const (
	UpdateIdle        UpdateStatus = "idle"
	UpdateChecking    UpdateStatus = "checking"
	UpdateAvailable   UpdateStatus = "available"
	UpdateDownloading UpdateStatus = "downloading"
	UpdateReady       UpdateStatus = "ready"
	UpdateError       UpdateStatus = "error"
)

type UpdateState struct {
	CurrentVersion    string       `json:"currentVersion"`
	Status            UpdateStatus `json:"status"`
	AvailableVersion  string       `json:"availableVersion,omitempty"`
	ReleaseNotes      string       `json:"releaseNotes,omitempty"`
	ReleaseURL        string       `json:"releaseURL,omitempty"`
	PublishedAt       string       `json:"publishedAt,omitempty"`
	DownloadedBytes   int64        `json:"downloadedBytes,omitempty"`
	TotalBytes        int64        `json:"totalBytes,omitempty"`
	Percent           int          `json:"percent,omitempty"`
	LastCheckedAt     string       `json:"lastCheckedAt,omitempty"`
	Error             string       `json:"error,omitempty"`
	CanCheck          bool         `json:"canCheck"`
	CanSelfUpdate     bool         `json:"canSelfUpdate"`
	DisabledReason    string       `json:"disabledReason,omitempty"`
	AutoCheck         bool         `json:"autoCheck"`
	IncludePrerelease bool         `json:"includePrerelease"`
	RestartRequired   bool         `json:"restartRequired"`
}

type appUpdateCandidate struct {
	Version     string
	Notes       string
	PublishedAt time.Time
	ReleaseURL  string
	Install     func(context.Context, func(downloaded, total int64)) error
}

type appUpdaterBackend interface {
	CurrentVersion() string
	CanCheck() bool
	CanSelfUpdate() bool
	DisabledReason() string
	Check(ctx context.Context, includePrerelease bool) (*appUpdateCandidate, error)
	Relaunch(ctx context.Context) error
}

var semVerPattern = regexp.MustCompile(`^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(?:-([0-9A-Za-z-]+(?:\.[0-9A-Za-z-]+)*))?(?:\+[0-9A-Za-z-]+(?:\.[0-9A-Za-z-]+)*)?$`)

func versionParts(version string) []string {
	parts := semVerPattern.FindStringSubmatch(strings.TrimPrefix(version, "v"))
	if parts != nil && parts[4] != "" {
		for _, id := range strings.Split(parts[4], ".") {
			if len(id) > 1 && id[0] == '0' && numericVersionID(id) {
				return nil
			}
		}
	}
	return parts
}

func numericVersionID(id string) bool {
	return strings.IndexFunc(id, func(r rune) bool { return r < '0' || r > '9' }) == -1
}

// Numeric identifiers have no leading zeroes, so length compares their
// magnitude without limiting versions to the range of a machine integer.
func compareVersionNumbers(a, b string) int {
	if order := cmp.Compare(len(a), len(b)); order != 0 {
		return order
	}
	return strings.Compare(a, b)
}

func compareVersions(a, b string) int {
	left, right := versionParts(a), versionParts(b)
	if left == nil || right == nil {
		return cmp.Compare(len(left), len(right))
	}
	for i := 1; i <= 3; i++ {
		if order := compareVersionNumbers(left[i], right[i]); order != 0 {
			return order
		}
	}
	if left[4] == "" || right[4] == "" {
		return cmp.Compare(len(right[4]), len(left[4]))
	}
	leftIDs, rightIDs := strings.Split(left[4], "."), strings.Split(right[4], ".")
	for i := 0; i < min(len(leftIDs), len(rightIDs)); i++ {
		l, r := leftIDs[i], rightIDs[i]
		ln, rn := numericVersionID(l), numericVersionID(r)
		switch {
		case ln && rn:
			if order := compareVersionNumbers(l, r); order != 0 {
				return order
			}
		case ln:
			return -1
		case rn:
			return 1
		default:
			if order := strings.Compare(l, r); order != 0 {
				return order
			}
		}
	}
	return cmp.Compare(len(leftIDs), len(rightIDs))
}

func appReleaseTagURL(tag string) string {
	return appReleasesURL + "/tag/" + url.PathEscape(tag)
}

func checkGitHubReleaseUpdate(ctx context.Context, transport http.RoundTripper, currentVersion string, includePrerelease bool) (*appUpdateCandidate, error) {
	endpoint := githubAPI + "/repos/" + appUpdateRepo + "/releases"
	if includePrerelease {
		endpoint += "?per_page=15"
	} else {
		endpoint += "/latest"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", githubJSON)
	req.Header.Set("User-Agent", "VibeDeck/"+currentVersion)
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	client := &http.Client{Transport: transport, Timeout: 15 * time.Second, CheckRedirect: checkGitHubRedirect}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("无法连接 GitHub Releases：%w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GitHub Releases 返回 HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxAppReleaseBody+1))
	if err != nil {
		return nil, fmt.Errorf("读取 GitHub Releases 失败：%w", err)
	}
	if len(body) > maxAppReleaseBody {
		return nil, errors.New("GitHub Releases 响应超过大小限制")
	}
	type release struct {
		Tag         string    `json:"tag_name"`
		Notes       string    `json:"body"`
		PublishedAt time.Time `json:"published_at"`
		Draft       bool      `json:"draft"`
		Prerelease  bool      `json:"prerelease"`
	}
	var releases []release
	if includePrerelease {
		err = json.Unmarshal(body, &releases)
	} else {
		releases = make([]release, 1)
		err = json.Unmarshal(body, &releases[0])
	}
	if err != nil {
		return nil, fmt.Errorf("GitHub Releases 响应格式无效：%w", err)
	}
	var best *release
	for _, item := range releases {
		parts := versionParts(item.Tag)
		if item.Draft || parts == nil || (!includePrerelease && (item.Prerelease || parts[4] != "")) {
			continue
		}
		if best == nil || compareVersions(item.Tag, best.Tag) > 0 {
			best = &item
		}
	}
	if best == nil || compareVersions(best.Tag, currentVersion) <= 0 {
		return nil, nil
	}
	return &appUpdateCandidate{
		Version: strings.TrimPrefix(best.Tag, "v"), Notes: best.Notes,
		PublishedAt: best.PublishedAt, ReleaseURL: appReleaseTagURL(best.Tag),
	}, nil
}

type appUpdateOperation struct {
	done    chan struct{}
	install bool
	result  UpdateState
	err     error
}

// The backend and update state are owned by Service.mu. Network and installer
// calls run outside the mutex so workspace settings remain usable during them.
func (s *Service) updater() appUpdaterBackend {
	if s.updaterBackend == nil {
		s.updaterBackend = newPlatformUpdater()
	}
	return s.updaterBackend
}

func (s *Service) updateViewLocked() UpdateState {
	if s.updateState.Status == "" {
		s.updateState.Status = UpdateIdle
		s.updateState.CurrentVersion = s.updater().CurrentVersion()
		if s.isolatedPreview {
			s.updateState.DisabledReason = "离线预览不支持检查或安装更新。"
		} else {
			s.updateState.CanCheck = s.updater().CanCheck()
			s.updateState.CanSelfUpdate = s.updater().CanSelfUpdate()
			if !s.updateState.CanSelfUpdate {
				s.updateState.DisabledReason = s.updater().DisabledReason()
			}
		}
	}
	state := s.updateState
	state.AutoCheck = s.state == nil || !s.state.Settings.DisableAutoUpdateCheck
	state.IncludePrerelease = s.state != nil && s.state.Settings.UpdateIncludePrerelease
	return state
}

func (s *Service) publishUpdateLocked() UpdateState {
	state := s.updateViewLocked()
	broadcastUpdateState(state)
	return state
}

func (s *Service) GetUpdateState() UpdateState {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.updateViewLocked()
}

func (s *Service) SetUpdatePreferences(autoCheck bool, includePrerelease bool) (UpdateState, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	state := s.updateViewLocked()
	if s.isolatedPreview {
		return state, errors.New(state.DisabledReason)
	}
	if s.state == nil {
		return state, errors.New("工作区还没有加载完成")
	}
	if err := s.checkWritableLocked(); err != nil {
		return state, err
	}
	if state.AutoCheck == autoCheck && state.IncludePrerelease == includePrerelease {
		return state, nil
	}
	next := *s.state
	next.Settings.DisableAutoUpdateCheck = !autoCheck
	next.Settings.UpdateIncludePrerelease = includePrerelease
	if err := s.commitStateLocked(&next); err != nil {
		return state, fmt.Errorf("保存更新设置失败：%w", err)
	}
	if state.IncludePrerelease != includePrerelease {
		s.updateCandidate = nil
		if s.updateOperation == nil {
			s.restoreInstalledUpdateLocked()
			s.updateState.LastCheckedAt = ""
		}
	}
	return s.publishUpdateLocked(), nil
}

func (s *Service) checkForUpdateOnStartup(scope context.Context) {
	timer := time.NewTimer(3 * time.Second)
	defer timer.Stop()
	select {
	case <-scope.Done():
	case <-timer.C:
		_, _ = s.checkForUpdate(scope, true)
	}
}

func (s *Service) CheckForUpdate(ctx context.Context) (UpdateState, error) {
	return s.checkForUpdate(ctx, false)
}

func (s *Service) checkForUpdate(ctx context.Context, startup bool) (UpdateState, error) {
	s.mu.Lock()
	state := s.updateViewLocked()
	if !state.CanCheck {
		s.mu.Unlock()
		return state, errors.New(state.DisabledReason)
	}
	if err := ctx.Err(); err != nil {
		s.mu.Unlock()
		return state, err
	}
	if startup && (!state.AutoCheck || state.LastCheckedAt != "" || s.updateOperation != nil) {
		s.mu.Unlock()
		return state, nil
	}
	if op := s.updateOperation; op != nil {
		s.mu.Unlock()
		if op.install {
			return state, nil
		}
		return s.awaitUpdate(ctx, op)
	}
	op := s.beginUpdateLocked(false)
	s.updateState.Status, s.updateState.Error = UpdateChecking, ""
	s.publishUpdateLocked()
	backend := s.updater()
	s.mu.Unlock()

	candidate, err := backend.Check(ctx, state.IncludePrerelease)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.completeUpdateCheckLocked(candidate, err, state.IncludePrerelease)
	return s.finishUpdateLocked(op, err)
}

func (s *Service) beginUpdateLocked(install bool) *appUpdateOperation {
	op := &appUpdateOperation{done: make(chan struct{}), install: install}
	s.updateOperation = op
	return op
}

func (s *Service) setUpdateCandidateLocked(candidate *appUpdateCandidate, status UpdateStatus) {
	state := &s.updateState
	state.Status, state.Error = status, ""
	state.AvailableVersion, state.ReleaseNotes, state.ReleaseURL, state.PublishedAt = "", "", "", ""
	state.DownloadedBytes, state.TotalBytes, state.Percent = 0, 0, 0
	state.RestartRequired = status == UpdateReady
	if candidate != nil {
		state.AvailableVersion, state.ReleaseNotes, state.ReleaseURL = candidate.Version, candidate.Notes, candidate.ReleaseURL
		if !candidate.PublishedAt.IsZero() {
			state.PublishedAt = candidate.PublishedAt.UTC().Format(time.RFC3339)
		}
	}
	if status == UpdateReady {
		state.Percent = 100
	}
}

func (s *Service) restoreInstalledUpdateLocked() {
	if s.installedUpdate != nil {
		s.setUpdateCandidateLocked(s.installedUpdate, UpdateReady)
	} else {
		s.setUpdateCandidateLocked(nil, UpdateIdle)
	}
}

func (s *Service) completeUpdateCheckLocked(candidate *appUpdateCandidate, err error, includePrerelease bool) {
	s.updateCandidate = nil
	s.restoreInstalledUpdateLocked()
	if includePrerelease != s.updateViewLocked().IncludePrerelease {
		s.updateState.LastCheckedAt = ""
		return
	}
	s.updateState.LastCheckedAt = time.Now().UTC().Format(time.RFC3339)
	if err != nil {
		if s.installedUpdate == nil {
			s.updateState.Status = UpdateError
		}
		s.updateState.Error = err.Error()
	} else if candidate != nil && (s.installedUpdate == nil || compareVersions(candidate.Version, s.installedUpdate.Version) > 0) {
		s.updateCandidate = candidate
		s.setUpdateCandidateLocked(candidate, UpdateAvailable)
	}
}

func (s *Service) finishUpdateLocked(op *appUpdateOperation, err error) (UpdateState, error) {
	op.result, op.err = s.publishUpdateLocked(), err
	s.updateOperation = nil
	close(op.done)
	return op.result, op.err
}

func (s *Service) awaitUpdate(ctx context.Context, op *appUpdateOperation) (UpdateState, error) {
	select {
	case <-ctx.Done():
		return s.GetUpdateState(), ctx.Err()
	case <-op.done:
		return op.result, op.err
	}
}

func (s *Service) DownloadAndInstallUpdate(ctx context.Context) (UpdateState, error) {
	for {
		s.mu.Lock()
		state := s.updateViewLocked()
		if err := ctx.Err(); err != nil {
			s.mu.Unlock()
			return state, err
		}
		if !state.CanSelfUpdate {
			s.mu.Unlock()
			return state, errors.New(state.DisabledReason)
		}
		if op := s.updateOperation; op != nil {
			s.mu.Unlock()
			result, err := s.awaitUpdate(ctx, op)
			if op.install || err != nil || result.Status != UpdateAvailable {
				return result, err
			}
			continue
		}
		if state.Status == UpdateReady {
			s.mu.Unlock()
			return state, nil
		}
		op := s.beginUpdateLocked(true)
		return s.installUpdateLocked(ctx, op, state.IncludePrerelease)
	}
}

// installUpdateLocked takes ownership of the mutex held by the caller.
func (s *Service) installUpdateLocked(ctx context.Context, op *appUpdateOperation, includePrerelease bool) (UpdateState, error) {
	if s.updateCandidate == nil {
		backend := s.updater()
		s.setUpdateCandidateLocked(nil, UpdateChecking)
		s.publishUpdateLocked()
		s.mu.Unlock()
		candidate, err := backend.Check(ctx, includePrerelease)
		s.mu.Lock()
		s.completeUpdateCheckLocked(candidate, err, includePrerelease)
		if err != nil || s.updateCandidate == nil {
			state, err := s.finishUpdateLocked(op, err)
			s.mu.Unlock()
			return state, err
		}
	}
	candidate := s.updateCandidate
	if candidate.Install == nil {
		err := errors.New("此版本没有可在应用内安装的签名更新包。")
		s.updateState.Status, s.updateState.Error = UpdateError, err.Error()
		state, err := s.finishUpdateLocked(op, err)
		s.mu.Unlock()
		return state, err
	}
	s.setUpdateCandidateLocked(candidate, UpdateDownloading)
	s.publishUpdateLocked()
	s.mu.Unlock()

	var lastProgress time.Time
	err := candidate.Install(ctx, func(downloaded, total int64) {
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.updateOperation != op {
			return
		}
		s.updateState.DownloadedBytes, s.updateState.TotalBytes = max(0, downloaded), max(0, total)
		s.updateState.Percent = 0
		if total > 0 {
			s.updateState.Percent = int(float64(min(max(0, downloaded), total)) * 100 / float64(total))
		}
		now := time.Now()
		if now.Sub(lastProgress) >= 150*time.Millisecond {
			s.publishUpdateLocked()
			lastProgress = now
		}
	})

	s.mu.Lock()
	defer s.mu.Unlock()
	if err == nil {
		s.installedUpdate = candidate
		s.updateCandidate = nil
		s.updateState.Status = UpdateReady
		s.updateState.RestartRequired = true
		s.updateState.Percent = 100
	} else {
		err = fmt.Errorf("下载或验签安装失败：%w", err)
		s.restoreInstalledUpdateLocked()
		if s.installedUpdate == nil {
			s.updateState.Status = UpdateError
		}
		s.updateState.Error = err.Error()
	}
	return s.finishUpdateLocked(op, err)
}

func (s *Service) RelaunchForUpdate(ctx context.Context) error {
	s.mu.Lock()
	state := s.updateViewLocked()
	backend := s.updater()
	s.mu.Unlock()
	if state.Status != UpdateReady || !state.RestartRequired {
		return errors.New("更新尚未就绪，无法重启应用更新。")
	}
	return backend.Relaunch(ctx)
}
