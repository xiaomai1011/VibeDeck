package deck

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"log"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"
)

const appVersion = fallbackAppVersion
const closeToTraySupported = runtime.GOOS == "windows"

// Service is the value bound to the frontend. Its exported methods become the
// typed client in src/mygo.ts. Every method is safe to call concurrently.
type Service struct {
	mu                   sync.Mutex
	state                *appState
	path                 string
	dataPath             string
	dataDir              string
	token                tokenInfo
	tokenDeps            *tokenPolicyDeps           // immutable; synthetic overrides only
	clientFactory        func(string) *githubClient // synthetic HTTP tests only
	initErr              error
	initFailStamp        workspaceStamp
	initialized          bool
	closeToTrayEnabled   atomic.Bool // committed preference, safe for the window thread to read
	syncing              atomic.Bool
	syncScheduleCancel   context.CancelFunc
	syncScheduleGen      uint64
	syncTickerDuration   func(int) time.Duration // synthetic scheduler tests only
	autoSyncAllowed      func() bool             // synthetic scheduler tests only
	listed               observedRepoList        // in-memory evidence only; v1 has no persisted scope proof
	etags                etagCache
	cacheGeneration      uint64
	settingsRevision     uint64
	requestScope         context.Context
	cancelRequests       context.CancelCauseFunc
	lastRun              SyncRun
	workspace            *workspaceGuard
	store                *JSONStore
	pendingImport        *pendingWorkspaceImport
	updaterBackend       appUpdaterBackend
	updateState          UpdateState
	updateCandidate      *appUpdateCandidate
	installedUpdate      *appUpdateCandidate
	updateOperation      *appUpdateOperation
	isolatedPreview      bool                                          // only the offline Electron host constructs this variant
	pickDirFn            func(context.Context, string) (string, error) // synthetic tests only
	discoverRootsFn      func() []string                               // synthetic tests only
	discoveredCandidates map[int64]map[string]bool                     // server-approved paths from latest discovery
	openLocalFn          func(string, string) error                    // synthetic tests only; replaces the whole local launch
	launchLocalFn        func(string, string, string, string) error    // synthetic tests only; receives the committed tool preferences
	statusFn             func(context.Context, string) (string, error) // synthetic tests only
}

// resetETagsLocked prevents a round started before a scope/dataset replacement
// from publishing either old credentials' results or old validation evidence.
func (s *Service) resetETagsLocked() {
	s.etags, s.listed = nil, observedRepoList{}
	s.cacheGeneration++
	if s.cancelRequests != nil {
		s.cancelRequests(errSyncScopeChanged)
		s.requestScope, s.cancelRequests = nil, nil
	}
}

// Bind the credential lookup or request to both its caller and the current
// workspace/credential generation. Revoking consent also cancels queued work.
func (s *Service) scopedRequest(ctx context.Context, generation uint64) (context.Context, func(), error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := context.Cause(ctx); err != nil {
		return nil, nil, err
	}
	if generation != s.cacheGeneration || s.state == nil {
		return nil, nil, errSyncScopeChanged
	}
	if err := s.checkWritableLocked(); err != nil {
		return nil, nil, err
	}
	request, cancel := context.WithCancelCause(ctx)
	stop := context.AfterFunc(s.requestScopeLocked(), func() { cancel(errSyncScopeChanged) })
	return request, func() { stop(); cancel(nil) }, nil
}

func (s *Service) requestScopeLocked() context.Context {
	if s.requestScope == nil {
		s.requestScope, s.cancelRequests = context.WithCancelCause(context.Background())
	}
	return s.requestScope
}

var errSyncScopeChanged = errors.New("同步期间更改了 GitHub 帐号或工作区，本轮结果未保存。")

type observedRepoList struct {
	login      string
	credential [sha256.Size]byte
	ids        map[int64]struct{}
}

// Init loads the local workspace and resolves a GitHub token. It runs from
// WhenReady, never during `mygo generate`, so generation stays free of side
// effects.
func (s *Service) Init() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.initialized {
		return s.initErr
	}
	s.initialized = true
	dir, err := userDataPath()
	if err != nil {
		s.initErr = err
		return err
	}
	s.initErr = s.openWorkspaceLocked(dir)
	if s.initErr != nil {
		return s.initErr
	}
	if s.workspace.readOnly == nil {
		s.token = s.resolveSelectedToken(context.Background(), s.state.CredentialSelection, s.state.Settings.AllowExternalToken, false)
	}
	if s.workspace.readOnly == nil && s.state.Settings.SyncOnStart && allowStartupSync() {
		go func() {
			if _, err := s.SyncNow(context.WithValue(context.Background(), startupSyncKey{}, true)); err != nil {
				log.Print("启动同步未完成，请在应用内查看同步状态")
			}
		}()
	}
	if s.workspace.readOnly == nil && !s.isolatedPreview && !s.state.Settings.DisableAutoUpdateCheck && s.updater().CanCheck() {
		go s.checkForUpdateOnStartup(s.requestScopeLocked())
	}
	s.rescheduleAutoSyncLocked()
	return nil
}

func (s *Service) openWorkspaceLocked(dir string) error {
	s.cancelAutoSyncLocked()
	s.dataDir = dir
	if s.store != nil {
		if err := s.store.Close(); err != nil {
			return err
		}
	}
	s.resetETagsLocked()
	s.closeToTrayEnabled.Store(false)
	s.state, s.pendingImport = nil, nil
	s.token = tokenInfo{tokenPolicyResult: tokenPolicyResult{Source: tokenSourceNone}}
	s.settingsRevision++
	s.store = openJSONStore(dir, s.isolatedPreview)
	s.path, s.workspace = s.store.path, s.store.guard
	s.dataPath = filepath.Dir(s.path)
	loaded, err := s.store.Load(context.Background())
	if err != nil {
		if s.store.guard != nil {
			s.initFailStamp = s.store.guard.stamp
		}
		_ = s.store.Close()
		s.store, s.path, s.workspace, s.dataPath = nil, "", nil, ""
		return err
	}
	s.initFailStamp = workspaceStamp{}
	s.state = loaded
	s.closeToTrayEnabled.Store(canCloseToTray() && loaded.Settings.closeAction() == closeActionTray)
	notifyDesktopCloseAction(loaded.Settings.closeAction())
	return nil
}

func (s *Service) checkWritableLocked() error {
	if s.path == "" {
		return errors.New("本地数据尚未就绪")
	}
	return s.workspace.check(s.path)
}

func (s *Service) commitStateLocked(next *appState) error {
	if err := s.checkWritableLocked(); err != nil {
		return err
	}
	if s.store == nil {
		return errors.New("本地数据存储未初始化")
	}
	if err := s.store.Save(context.Background(), next); err != nil {
		return err
	}
	s.state = next
	return nil
}

// RestoreLastGood restores the last complete save after preserving the
// current bytes. It is intended for the explicit recovery path after Load
// reports a corrupt primary; it never runs automatically.
func (s *Service) RestoreLastGood() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	openedStore := false
	if s.store == nil {
		dir := s.dataDir
		if dir == "" {
			var err error
			dir, err = userDataPath()
			if err != nil {
				return err
			}
		}
		s.store = openJSONStore(dir, s.isolatedPreview)
		s.path, s.workspace = s.store.path, s.store.guard
		s.dataPath = filepath.Dir(s.path)
		openedStore = true
	}
	closeOnError := func(err error) error {
		if openedStore && s.store != nil {
			_ = s.store.Close()
			s.store, s.path, s.workspace, s.dataPath = nil, "", nil, ""
		}
		return err
	}
	if err := s.store.RestoreLastGood(context.Background()); err != nil {
		return closeOnError(err)
	}
	loaded, err := s.store.Load(context.Background())
	if err != nil {
		return closeOnError(err)
	}
	s.resetETagsLocked()
	s.state = loaded
	s.initErr = nil
	s.initFailStamp = workspaceStamp{}
	s.settingsRevision++
	s.token = tokenInfo{tokenPolicyResult: tokenPolicyResult{Source: tokenSourceNone}}
	if s.workspace == nil || s.workspace.readOnly == nil {
		s.token = s.resolveSelectedToken(context.Background(), loaded.CredentialSelection, loaded.Settings.AllowExternalToken, false)
	}
	s.closeToTrayEnabled.Store(canCloseToTray() && loaded.Settings.closeAction() == closeActionTray)
	notifyDesktopCloseAction(loaded.Settings.closeAction())
	s.rescheduleAutoSyncLocked()
	return nil
}

// Releases the workspace before MyGo launches a replacement process.
func (s *Service) closeWorkspace() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cancelAutoSyncLocked()
	s.resetETagsLocked()
	s.pendingImport = nil
	s.discoveredCandidates = nil
	if s.store == nil {
		return nil
	}
	err := s.store.Close()
	s.store, s.path = nil, ""
	return err
}

func (s *Service) settingsViewLocked() SettingsView {
	scope := s.state.githubIdentity()
	preferredEditor, preferredTerminal := s.state.Settings.normalizedLocalTools()
	action := s.state.Settings.closeAction()
	view := SettingsView{
		AccountLogin:        scope.login,
		AccountState:        scope.state,
		Username:            s.state.Settings.Username,
		IncludeForks:        s.state.Settings.IncludeForks,
		SyncOnStart:         s.state.Settings.SyncOnStart,
		SyncIntervalMinutes: sanitizeSyncInterval(s.state.Settings.SyncIntervalMinutes),
		IncludeOrgRepos:     s.state.Settings.IncludeOrgRepos,
		CloseToTray:         action == closeActionTray,
		CloseAction:         action,
		CanCloseToTray:      canCloseToTray(),
		// The renderer always gets a canonical tool name, never "".
		PreferredEditor:         localToolView(preferredEditor),
		PreferredTerminal:       localToolView(preferredTerminal),
		AutoCheckUpdates:        !s.state.Settings.DisableAutoUpdateCheck,
		UpdateIncludePrerelease: s.state.Settings.UpdateIncludePrerelease,
		// TokenSaved means "this app owns a credential in the OS store".
		// A token picked up from gh or the environment is active but cannot be
		// cleared here, so the UI must not offer a delete button for it.
		TokenSaved:         s.token.Source == tokenSourceKeychain,
		TokenHint:          maskToken(s.token.Token),
		TokenSource:        tokenSourceLabel(s.token.Source),
		TokenExternal:      s.token.External,
		TokenWarning:       s.token.Warning,
		TokenInvalid:       s.token.invalid,
		TokenValid:         s.token.verified && !s.token.invalid,
		TokenConsentSource: s.token.ConsentSource,
		AllowExternalToken: s.state.Settings.AllowExternalToken,
		CanConfigureToken:  !s.isolatedPreview && allowExternalCredentials(),
	}
	if view.TokenConsentSource != "" {
		view.TokenConsentSource = tokenSourceLabel(view.TokenConsentSource)
	}
	return view
}

// GetSnapshot returns the dashboard and list data in one round trip.
func (s *Service) GetSnapshot() (Snapshot, error) {
	snapshot, snapshots, err := s.snapshotWithHistory()
	if err != nil {
		return Snapshot{}, err
	}
	trends := healthTrends(snapshots, 0)
	for i := range snapshot.Projects {
		card := &snapshot.Projects[i]
		card.setHealthTrend(trends[card.ID])
		if !s.isolatedPreview && card.LocalPath != "" {
			card.HasAIRules = len(scanLocalAIRuleFiles(card.LocalPath, true)) > 0
		}
	}
	return snapshot, nil
}

func (s *Service) snapshotWithHistory() (Snapshot, []HealthSnapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.state == nil {
		if s.initErr != nil {
			if s.dataDir != "" {
				_, current, err := readWorkspaceFile(filepath.Join(s.dataDir, "vibedeck.json"))
				if err == nil && (!s.initFailStamp.equals(current) || errors.Is(s.initErr, ErrReadOnly)) {
					if retryErr := s.openWorkspaceLocked(s.dataDir); retryErr == nil {
						s.initErr = nil
						if s.workspace == nil || s.workspace.readOnly == nil {
							s.token = s.resolveSelectedToken(context.Background(), s.state.CredentialSelection, s.state.Settings.AllowExternalToken, false)
						}
					} else {
						s.initErr = retryErr
						return Snapshot{}, nil, s.initErr
					}
				} else {
					return Snapshot{}, nil, s.initErr
				}
			} else {
				return Snapshot{}, nil, s.initErr
			}
		} else {
			return Snapshot{}, nil, errors.New("工作区还没有加载完成")
		}
	}
	visible, snapshots := s.state.visibleProjects(), s.state.Snapshots
	now := time.Now()
	cards := make([]ProjectCard, 0, len(visible))
	for _, p := range visible {
		if p != nil {
			cards = append(cards, projectCard(p, now))
		}
	}
	sort.SliceStable(cards, func(i, j int) bool {
		if cards[i].Focus != cards[j].Focus {
			return cards[i].Focus
		}
		return cards[i].PushedAt.After(cards[j].PushedAt)
	})
	status, lastRun, lastComplete := s.state.syncSummary()
	settings := s.settingsViewLocked()
	profile := s.state.User
	if settings.AccountState != "bound" && (!s.state.exampleMode() || settings.Username != "") {
		// A configured target and historical owner evidence are not a live profile.
		profile = UserProfile{}
	}
	reviews := make([]ExampleReview, 0)
	for _, p := range s.state.Projects {
		if p != nil && p.HistoricalExample == historicalExamplePending {
			reviews = append(reviews, ExampleReview{ID: p.ID, FullName: p.FullName})
		}
	}
	snapshot := Snapshot{
		User:             profile,
		Projects:         cards,
		Stats:            ComputeStats(visible, now),
		Settings:         settings,
		ExampleReviews:   reviews,
		LastSync:         lastComplete,
		LastSyncRun:      lastRun,
		ExampleMode:      s.state.exampleMode(),
		ArchivedExamples: len(s.state.ExampleArchive),
		LastSyncStatus:   status,
		LastSyncError:    s.state.SyncError,
		DataPath:         s.dataPath,
		AppVersion:       appVersion,
		SyncRunning:      s.syncing.Load(),
		CanImport:        !s.isolatedPreview && s.store != nil && s.workspace != nil && s.workspace.readOnly == nil,
		CanManageLocal:   !s.isolatedPreview && s.store != nil && s.workspace != nil && s.workspace.readOnly == nil,
	}
	if s.workspace != nil && s.workspace.readOnly != nil {
		snapshot.ReadOnlyReason = s.workspace.readOnly.Error()
	}
	return snapshot, snapshots, nil
}

// GetProject returns the detail page for one project.
func (s *Service) GetProject(id int64) (ProjectDetail, error) {
	s.mu.Lock()
	p := s.findLocked(id)
	if s.state == nil {
		s.mu.Unlock()
		return ProjectDetail{}, errors.New("工作区还没有加载完成")
	}
	snapshots := s.state.Snapshots
	s.mu.Unlock()
	if p == nil {
		return ProjectDetail{}, errors.New("找不到这个项目")
	}
	return s.projectDetailWithHistory(p, snapshots), nil
}

func (s *Service) projectDetailWithHistory(p *Project, snapshots []HealthSnapshot) ProjectDetail {
	detail := projectDetail(p)
	detail.Project.setHealthTrend(healthTrends(snapshots, p.ID)[p.ID])
	if !s.isolatedPreview && p.LocalPath != "" {
		detail.AIRules = readLocalAIRuleFiles(p.LocalPath)
		detail.Project.HasAIRules = len(detail.AIRules) > 0
		renderAIRuleFiles(p, detail.AIRules)
	}
	return detail
}

func (s *Service) findLocked(id int64) *Project {
	if s.state == nil {
		return nil
	}
	for _, p := range s.state.visibleProjects() {
		if p != nil && p.ID == id {
			return p
		}
	}
	return nil
}

// Published projects are immutable. Reads can render an older, consistent
// snapshot while a sync or metadata save publishes a replacement.
func projectDetail(p *Project) ProjectDetail {
	now := time.Now()
	_, _, parts := ScoreProject(p, now)
	readme, previewNotice := renderReadmePreview(p)
	commits := slices.Clone(p.Commits)
	if commits == nil {
		commits = []Commit{}
	}
	releases := slices.Clone(p.Releases)
	if releases == nil {
		releases = []Release{}
	}
	return ProjectDetail{
		Project:             projectCard(p, now),
		ReadmeHTML:          readme,
		ReadmeNotice:        p.readmeNotice(),
		ReadmePreviewNotice: previewNotice,
		RemoteNotice:        p.remoteNotice(),
		Commits:             commits,
		Releases:            releases,
		HealthParts:         parts,
	}
}

// SaveProjectMeta stores the fields the user edits by hand.
func (s *Service) SaveProjectMeta(in ProjectMetaInput) (ProjectDetail, error) {
	p, snapshots, err := s.saveProjectMeta(in)
	if err != nil {
		return ProjectDetail{}, err
	}
	return s.projectDetailWithHistory(p, snapshots), nil
}

func (s *Service) saveProjectMeta(in ProjectMetaInput) (*Project, []HealthSnapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.state == nil {
		return nil, nil, errors.New("工作区还没有加载完成")
	}
	if err := s.checkWritableLocked(); err != nil {
		return nil, nil, err
	}
	original := s.findLocked(in.ID)
	if original == nil {
		return nil, nil, errors.New("找不到这个项目")
	}
	if in.IfUnchanged != "" && in.IfUnchanged != original.manualRevision() {
		return nil, nil, errors.New("项目手动信息已变更，保存冲突。请重新加载后再试。")
	}
	updated := *original
	p := &updated
	if !in.Stage.Valid() {
		in.Stage = StageBuilding
	}
	p.Stage = in.Stage
	p.Tags = cleanTags(in.Tags)
	p.Notes = limitText(in.Notes, 5000)
	p.NextStep = limitText(in.NextStep, 300)
	p.Pinned = in.Pinned
	if in.Focus != nil {
		if *in.Focus && !original.Focus {
			focused := 0
			for _, visible := range s.state.visibleProjects() {
				if visible != nil && visible.Focus {
					focused++
				}
			}
			if focused >= 3 {
				return nil, nil, errors.New("最多同时聚焦 3 个项目，请先取消一个聚焦项目。")
			}
		}
		p.Focus = *in.Focus
	}
	if in.Blocked != nil {
		p.Blocked = *in.Blocked
	}
	if in.BlockerNote != nil {
		p.BlockerNote = limitText(*in.BlockerNote, 300)
	}
	computeHealth([]*Project{p}, time.Now())
	next := *s.state
	next.Projects = slices.Clone(s.state.Projects)
	for i, existing := range next.Projects {
		if existing == original {
			next.Projects[i] = p
			break
		}
	}
	if err := s.commitStateLocked(&next); err != nil {
		return nil, nil, fmt.Errorf("保存失败：%w", err)
	}
	return p, next.Snapshots, nil
}

// RemoveProject removes one project record from the workspace. It only edits
// VibeDeck's own workspace data: the GitHub repository and every file at the
// project's local path are left untouched.
func (s *Service) RemoveProject(projectID int64) (Snapshot, error) {
	if projectID <= 0 {
		return Snapshot{}, errors.New("无效的项目 ID")
	}
	s.mu.Lock()
	err := s.removalGuardLocked()
	if err == nil && s.findLocked(projectID) == nil {
		err = errors.New("找不到这个项目")
	}
	if err == nil {
		err = s.removeProjectIDsLocked([]int64{projectID})
	}
	s.mu.Unlock()
	if err != nil {
		return Snapshot{}, err
	}
	return s.GetSnapshot()
}

// RemoveMissingProjects removes every visible project that a complete GitHub
// list already reported as missing. It is the same workspace-only removal as
// RemoveProject, applied to the current missing set.
func (s *Service) RemoveMissingProjects() (Snapshot, error) {
	s.mu.Lock()
	err := s.removalGuardLocked()
	var ids []int64
	if err == nil {
		for _, p := range s.state.visibleProjects() {
			if p != nil && p.isRemoteMissing() {
				ids = append(ids, p.ID)
			}
		}
		if len(ids) > 0 {
			err = s.removeProjectIDsLocked(ids)
		}
	}
	s.mu.Unlock()
	if err != nil {
		return Snapshot{}, err
	}
	return s.GetSnapshot()
}

func (s *Service) removalGuardLocked() error {
	if s.isolatedPreview {
		return errors.New("离线预览不支持移除项目")
	}
	if s.state == nil {
		return errors.New("工作区还没有加载完成")
	}
	if s.syncing.Load() {
		return errors.New("正在同步 GitHub，请等待同步完成后再移除项目。")
	}
	return s.checkWritableLocked()
}

// removeProjectIDsLocked expects the workspace lock and its guard checks.
func (s *Service) removeProjectIDsLocked(ids []int64) error {
	removed := make(map[int64]struct{}, len(ids))
	for _, id := range ids {
		if id > 0 {
			removed[id] = struct{}{}
		}
	}
	if len(removed) == 0 {
		return nil
	}
	next := *s.state
	next.Projects = make([]*Project, 0, len(s.state.Projects))
	for _, p := range s.state.Projects {
		if p == nil {
			next.Projects = append(next.Projects, nil)
			continue
		}
		if _, gone := removed[p.ID]; gone {
			continue
		}
		retained := *p // computeHealth mutates scalar fields; do not touch committed state.
		next.Projects = append(next.Projects, &retained)
	}
	if len(next.Projects) == len(s.state.Projects) {
		return nil // Nothing visible matched the requested IDs.
	}
	computeHealth(next.Projects, time.Now())
	next.User.PublicRepos, next.User.PrivateRepos = 0, 0
	for _, p := range next.visibleProjects() {
		if p.Private {
			next.User.PrivateRepos++
		} else {
			next.User.PublicRepos++
		}
	}
	next.PublicListProof = prunePublicListProof(next.PublicListProof, removed)
	next.AuthListProof = pruneAuthListProof(next.AuthListProof, removed)
	next.SyncError = clearRemovedMissingSyncError(next.SyncError, removed)
	if err := s.commitStateLocked(&next); err != nil {
		return fmt.Errorf("移除项目失败：%w", err)
	}
	for id := range removed {
		delete(s.listed.ids, id)
		for key, entry := range s.etags {
			if entry.RepoID == id {
				delete(s.etags, key)
			}
		}
	}
	return nil
}

func prunePublicListProof(proof *publicRepoListProof, removed map[int64]struct{}) *publicRepoListProof {
	if proof == nil {
		return nil
	}
	ids := make([]int64, 0, len(proof.IDs))
	for _, id := range proof.IDs {
		if _, gone := removed[id]; !gone {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	clone := *proof
	clone.IDs = ids
	return &clone
}

func pruneAuthListProof(proof *authRepoListProof, removed map[int64]struct{}) *authRepoListProof {
	if proof == nil {
		return nil
	}
	ids := make([]int64, 0, len(proof.IDs))
	for _, id := range proof.IDs {
		if _, gone := removed[id]; !gone {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	clone := *proof
	clone.IDs = ids
	return &clone
}

// clearRemovedMissingSyncError strips only MissingFromList warnings that belong
// to removed projects. Warnings for retained projects and unrelated sync errors
// are always preserved.
func clearRemovedMissingSyncError(message string, removed map[int64]struct{}) string {
	if message == "" {
		return ""
	}
	parts := strings.Split(message, "；")
	kept := make([]string, 0, len(parts))
	for _, part := range parts {
		if id, ok := missingWarningRepoID(part); ok {
			if _, gone := removed[id]; gone {
				continue
			}
		}
		kept = append(kept, part)
	}
	return strings.Join(kept, "；")
}

func missingWarningRepoID(part string) (int64, bool) {
	rest, ok := strings.CutPrefix(strings.TrimSpace(part), "仓库 #")
	if !ok {
		return 0, false
	}
	digits, rest, ok := strings.Cut(rest, " ")
	if !ok || digits == "" {
		return 0, false
	}
	id, err := strconv.ParseInt(digits, 10, 64)
	if err != nil || id <= 0 || !strings.HasPrefix(rest, "list (unavailable)：") {
		return 0, false
	}
	return id, strings.Contains(rest, remoteMissingMarker)
}

func cleanTags(tags []string) []string {
	out := make([]string, 0, len(tags))
	seen := map[string]bool{}
	for _, tag := range tags {
		tag = strings.TrimSpace(tag)
		tag = strings.TrimSpace(strings.TrimLeft(tag, "#"))
		if tag == "" || utf8.RuneCountInString(tag) > 20 {
			continue
		}
		key := strings.ToLower(tag)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, tag)
		if len(out) == 12 {
			break
		}
	}
	return out
}

func limitText(text string, max int) string {
	text = strings.TrimSpace(text)
	if utf8.RuneCountInString(text) <= max {
		return text
	}
	runes := []rune(text)
	return string(runes[:max])
}

// SetCloseToTray saves the Windows close behavior independently of GitHub settings.
// It is kept for older renderers; SetCloseAction is the richer interface. Both
// stored fields are updated so a legacy CloseToTray reader stays correct.
func (s *Service) SetCloseToTray(enabled bool) error {
	if !canCloseToTray() {
		return errors.New("当前平台不支持关闭到系统托盘")
	}
	action := closeActionExit
	if enabled {
		action = closeActionTray
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.state == nil {
		return errors.New("工作区还没有加载完成")
	}
	if s.state.Settings.CloseToTray == enabled && s.state.Settings.closeAction() == action {
		return nil
	}
	next := *s.state
	next.Settings.CloseToTray = enabled
	next.Settings.CloseAction = action
	if err := s.commitStateLocked(&next); err != nil {
		return fmt.Errorf("保存托盘设置失败：%w", err)
	}
	s.closeToTrayEnabled.Store(enabled)
	notifyDesktopCloseAction(action)
	return nil
}

// SaveSettings stores sync preferences and, when one is given, a new token.
// The token itself is never written to the JSON file.
func (s *Service) SaveSettings(in SettingsInput) (SettingsView, error) {
	username := strings.TrimSpace(in.Username)
	if username != "" && !validGitHubLogin(username) {
		return SettingsView{}, errors.New("请填写有效的 GitHub 用户名")
	}
	newToken := strings.TrimSpace(in.Token)
	if (newToken != "" || in.ClearToken) && (s.isolatedPreview || !allowExternalCredentials()) {
		return SettingsView{}, errors.New("离线预览不支持配置 Token")
	}
	if newToken != "" && in.ClearToken {
		return SettingsView{}, errors.New("不能同时保存与断开 Token")
	}
	s.mu.Lock()
	if s.state == nil {
		s.mu.Unlock()
		return SettingsView{}, errors.New("工作区还没有加载完成")
	}
	if err := s.checkWritableLocked(); err != nil {
		s.mu.Unlock()
		return SettingsView{}, err
	}
	generation, revision := s.cacheGeneration, s.settingsRevision
	scope, settings := s.state.githubIdentity(), s.state.Settings
	previousSelection, currentToken := s.state.CredentialSelection, s.token
	s.mu.Unlock()

	selection, consent := previousSelection, settings.AllowExternalToken
	if in.AllowExternalToken != nil {
		consent = *in.AllowExternalToken && !s.isolatedPreview && allowExternalCredentials()
		if consent && selection == disconnectedCredential {
			selection = externalCredential
		}
	}
	if in.ClearToken {
		selection, consent = disconnectedCredential, false
	}
	savedToken := currentToken
	needResolve := selection != previousSelection ||
		(currentToken.Source != tokenSourceKeychain && settings.AllowExternalToken != consent) ||
		(consent && currentToken.Token == "" && currentToken.Source != tokenSourceKeychain && !isCredentialSlot(selection))
	if newToken == "" && needResolve {
		if consent {
			resolveTimeout, resolveCancel := context.WithTimeout(context.Background(), 4*time.Second)
			resolveCtx, finishResolve, err := s.scopedRequest(resolveTimeout, generation)
			if err != nil {
				resolveCancel()
				return SettingsView{}, err
			}
			savedToken = s.resolveSelectedToken(resolveCtx, selection, consent, true)
			cause := context.Cause(resolveCtx)
			finishResolve()
			resolveCancel()
			if cause != nil && !errors.Is(cause, context.DeadlineExceeded) {
				return SettingsView{}, cause
			}
		} else {
			savedToken = s.resolveSelectedToken(context.Background(), selection, consent, false)
		}
	}
	usernameChanged := !strings.EqualFold(settings.Username, username)
	if scope.state == "historical-review" && (usernameChanged || in.ConfirmLegacyOwner || newToken != "") {
		return SettingsView{}, errHistoricalReview
	}
	if usernameChanged || in.ConfirmLegacyOwner || newToken != "" {
		if err := scope.checkLegacyTarget(username); err != nil {
			return SettingsView{}, err
		}
	}
	if in.ConfirmLegacyOwner && !scope.canConfirm() {
		return SettingsView{}, errLegacyIdentityUnknown
	}
	checked := false
	var user ghUser
	if newToken != "" || in.ConfirmLegacyOwner || usernameChanged && (scope.id > 0 || scope.state == "unbound" && savedToken.Token != "") {
		token := savedToken.Token
		if newToken != "" {
			token = newToken
		}
		ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		defer cancel()
		request, finish, err := s.scopedRequest(ctx, generation)
		if err != nil {
			return SettingsView{}, err
		}
		defer finish()
		fetched, warning, err := s.githubClient(token).identify(request, username, scope, in.ConfirmLegacyOwner)
		if err != nil {
			return SettingsView{}, err
		}
		user, checked = fetched.Value, true
		if newToken != "" {
			savedToken = tokenInfo{tokenPolicyResult: makeTokenPolicyResult(newToken, tokenSourceKeychain)}
		}
		savedToken.verified, savedToken.invalid, savedToken.Warning = token != "", false, warning
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if generation != s.cacheGeneration {
		return SettingsView{}, errSyncScopeChanged
	}
	if revision != s.settingsRevision {
		return SettingsView{}, errors.New("设置已在另一项操作中更新，请刷新后重试。")
	}
	if err := s.checkWritableLocked(); err != nil {
		return SettingsView{}, err
	}
	next := *s.state
	if checked {
		if err := next.githubIdentity().check(user, username, in.ConfirmLegacyOwner); err != nil {
			return SettingsView{}, err
		}
		username = user.Login
		next.AccountID, next.User.Login = user.ID, user.Login
		next.LegacyLoginFromSettings, next.ImportedIdentityPending = false, false
		next.User.Name, next.User.Bio, next.User.AvatarURL = user.Name, user.Bio, user.AvatarURL
	}
	if newToken != "" {
		var err error
		selection, err = s.stageCredential(newToken)
		if err != nil {
			return SettingsView{}, err
		}
	}
	if in.SyncIntervalMinutes != nil {
		next.Settings.SyncIntervalMinutes = sanitizeSyncInterval(*in.SyncIntervalMinutes)
	}
	if in.IncludeOrgRepos != nil {
		next.Settings.IncludeOrgRepos = *in.IncludeOrgRepos
	}
	changedScope := next.AccountID != s.state.AccountID || !strings.EqualFold(settings.Username, username) ||
		savedToken.Token != s.token.Token || savedToken.Source != s.token.Source || selection != previousSelection ||
		settings.IncludeForks != in.IncludeForks || settings.AllowExternalToken != consent ||
		settings.IncludeOrgRepos != next.Settings.IncludeOrgRepos
	next.Settings.Username, next.Settings.IncludeForks, next.Settings.SyncOnStart = username, in.IncludeForks, in.SyncOnStart
	next.Settings.AllowExternalToken = consent
	next.CredentialSelection = selection
	if changedScope {
		next.PublicListProof = nil
		next.AuthListProof = nil
	}
	if err := s.commitStateLocked(&next); err != nil {
		if newToken != "" {
			_ = s.dropStagedCredential(selection)
		}
		return SettingsView{}, fmt.Errorf("保存设置失败：%w", err)
	}
	s.settingsRevision++
	s.token = savedToken
	if changedScope {
		s.resetETagsLocked()
	}
	if previousSelection != selection && isCredentialSlot(previousSelection) {
		if err := s.dropStagedCredential(previousSelection); err != nil {
			s.token.Warning = "设置已保存。系统未清理旧凭据，此工作区已停用它。"
		}
	}
	s.rescheduleAutoSyncLocked()
	return s.settingsViewLocked(), nil
}

func (s *Service) githubClient(token string) *githubClient {
	if s.clientFactory != nil {
		return s.clientFactory(token)
	}
	return newGitHubClient(token)
}

// Resolve a potentially slow credential helper outside the workspace mutex.
// Recheck that the account/consent/workspace hasn't changed before using it.
func (s *Service) refreshToken(ctx context.Context, selection string, consent bool, generation uint64) (tokenInfo, uint64, error) {
	lookup, finish, err := s.scopedRequest(ctx, generation)
	if err != nil {
		return tokenInfo{}, generation, err
	}
	defer finish()
	resolved := s.resolveSelectedToken(lookup, selection, consent, true)
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := context.Cause(lookup); err != nil {
		return tokenInfo{}, generation, err
	}
	if generation != s.cacheGeneration || s.state == nil {
		return tokenInfo{}, generation, errSyncScopeChanged
	}
	if err := s.checkWritableLocked(); err != nil {
		return tokenInfo{}, generation, err
	}
	if resolved.Token != s.token.Token || resolved.Source != s.token.Source {
		s.resetETagsLocked()
	} else {
		resolved.invalid, resolved.verified = s.token.invalid, s.token.verified
		if s.token.Warning != "" {
			resolved.Warning = s.token.Warning
		}
	}
	s.token = resolved
	return resolved, s.cacheGeneration, nil
}

func (s *Service) noteTokenResultLocked(token string, generation uint64, valid, invalid bool, warning string) {
	if token == "" || token != s.token.Token || generation != s.cacheGeneration {
		return
	}
	if valid || invalid {
		s.token.verified, s.token.invalid = valid, invalid
	}
	if valid {
		s.token.Warning = warning
	}
}

func (s *Service) noteTokenCheckLocked(token string, generation uint64, err error, warning string) {
	switch {
	case err == nil:
		s.noteTokenResultLocked(token, generation, true, false, warning)
	case isTokenUnauthorized(err):
		s.noteTokenResultLocked(token, generation, false, true, "")
	case errors.Is(err, errGitHubIdentityMismatch), errors.Is(err, errGitHubLoginMismatch), errors.Is(err, errGitHubIdentityMissing):
		if token != "" && token == s.token.Token && generation == s.cacheGeneration {
			s.token.verified, s.token.invalid = false, true
			s.token.Warning = err.Error()
		}
	}
}

// TestConnection checks a username and token without saving either.
func (s *Service) TestConnection(username, token string) ConnectionInfo {
	return s.TestConnectionWithOptions(username, token, TestConnectionOptions{})
}

// TestConnectionWithOptions checks a username, token, and optional unsaved form
// choices without mutating persisted workspace state or credentials.
func (s *Service) TestConnectionWithOptions(username, token string, opts TestConnectionOptions) ConnectionInfo {
	s.mu.Lock()
	if s.state == nil {
		s.mu.Unlock()
		return ConnectionInfo{Message: "工作区还没有加载完成"}
	}
	if err := s.checkWritableLocked(); err != nil {
		s.mu.Unlock()
		return ConnectionInfo{Message: err.Error()}
	}
	settings, generation := s.state.Settings, s.cacheGeneration
	selection, scope := s.state.CredentialSelection, s.state.githubIdentity()
	s.mu.Unlock()
	username = strings.TrimSpace(username)
	if username == "" {
		username = settings.Username
	} else if !validGitHubLogin(username) {
		return ConnectionInfo{Message: "请填写有效的 GitHub 用户名"}
	}
	if opts.ConfirmLegacyOwner && !scope.canConfirm() {
		return ConnectionInfo{Message: errLegacyIdentityUnknown.Error()}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	token = strings.TrimSpace(token)
	useSaved := token == ""
	if !useSaved && (s.isolatedPreview || !allowExternalCredentials()) {
		return ConnectionInfo{Message: "离线预览不支持测试 Token"}
	}
	effectiveConsent := settings.AllowExternalToken
	effectiveSelection := selection
	if opts.AllowExternalToken != nil {
		effectiveConsent = *opts.AllowExternalToken && !s.isolatedPreview && allowExternalCredentials()
		if effectiveConsent && effectiveSelection == disconnectedCredential {
			effectiveSelection = externalCredential
		}
	}
	unsavedOverride := opts.ConfirmLegacyOwner ||
		!strings.EqualFold(username, settings.Username) ||
		effectiveConsent != settings.AllowExternalToken ||
		effectiveSelection != selection
	saved := tokenInfo{}
	persistTokenCheck := false
	if useSaved {
		if !unsavedOverride {
			var err error
			saved, generation, err = s.refreshToken(ctx, selection, settings.AllowExternalToken, generation)
			if err != nil {
				return ConnectionInfo{Message: err.Error()}
			}
			persistTokenCheck = true
		} else {
			lookup, finishLookup, err := s.scopedRequest(ctx, generation)
			if err != nil {
				return ConnectionInfo{Message: err.Error()}
			}
			saved = s.resolveSelectedToken(lookup, effectiveSelection, effectiveConsent, effectiveConsent)
			cause := context.Cause(lookup)
			finishLookup()
			if cause != nil {
				return ConnectionInfo{Message: cause.Error()}
			}
		}
		token = saved.Token
	}
	info := ConnectionInfo{HasToken: token != "", TokenSource: tokenSourceLabel(saved.Source), TokenExternal: saved.External, TokenWarning: saved.Warning}
	if !useSaved {
		info.TokenSource = "本次输入（未保存）"
	}
	requestCtx, finish, err := s.scopedRequest(ctx, generation)
	if err != nil {
		return ConnectionInfo{Message: err.Error()}
	}
	defer finish()
	client := s.githubClient(token)
	fetched, warning, err := client.identify(requestCtx, username, scope, opts.ConfirmLegacyOwner)
	if cause := context.Cause(requestCtx); cause != nil {
		return ConnectionInfo{Message: cause.Error()}
	}
	user := fetched.Value
	if err == nil {
		info.TokenWarning = warning
	}
	info.TokenValid = token != "" && err == nil
	if err == nil && token != "" {
		if count, ok := user.privateRepoCount(); ok {
			info.PrivateRepos = count
			info.PrivateReposKnown = true
			info.HasPrivateAccess = count > 0
		} else {
			probeCtx, probeCancel := context.WithTimeout(requestCtx, 6*time.Second)
			count, known, hasAccess := client.probePrivateRepoCount(probeCtx)
			probeCancel()
			if errors.Is(context.Cause(requestCtx), errSyncScopeChanged) {
				return ConnectionInfo{Message: errSyncScopeChanged.Error()}
			}
			if known {
				info.PrivateRepos = count
				info.PrivateReposKnown = true
				info.HasPrivateAccess = count > 0
			} else if hasAccess {
				info.PrivateRepos = count
				info.PrivateReposKnown = false
				info.HasPrivateAccess = true
			}
		}
		if !info.PrivateReposKnown && user.hasRepoScope {
			info.HasPrivateAccess = true
		}
	}
	s.mu.Lock()
	if generation != s.cacheGeneration {
		s.mu.Unlock()
		return ConnectionInfo{Message: errSyncScopeChanged.Error()}
	}
	if persistTokenCheck && strings.EqualFold(username, settings.Username) {
		s.noteTokenCheckLocked(token, generation, err, warning)
	}
	s.mu.Unlock()
	if err != nil {
		info.Message = err.Error()
		return info
	}
	info.Login = user.Login
	info.Name = user.Name
	info.Bio = user.Bio
	info.AvatarURL = user.AvatarURL
	info.PublicRepos = user.PublicRepos
	info.Message = "连接成功"
	return info
}

// SyncNow fetches every repository from GitHub, preserving the notes, stage,
// tags, next step and pin of projects that already exist.
func (s *Service) SyncNow(ctx context.Context) (report SyncReport, err error) {
	start := time.Now()
	if !s.syncing.CompareAndSwap(false, true) {
		err := errors.New("同步正在进行中，请稍候。")
		return failedSyncReport(start, err, false), err
	}
	scheduled, background := scheduledSyncFrom(ctx)
	defer func() {
		s.syncing.Store(false)
		if !report.Run.EndedAt.IsZero() && (!background || ctx.Err() == nil && report.Run.Coverage != syncCancelled) {
			s.publishSyncReport(report, background)
		}
	}()

	s.mu.Lock()
	if background && (scheduled != s.syncScheduleGen || ctx.Err() != nil) {
		s.mu.Unlock()
		return SyncReport{}, context.Canceled
	}
	if s.state == nil {
		s.mu.Unlock()
		return s.finishSyncError(ctx, start, "", 0, false, errors.New("工作区还没有加载完成"))
	}
	if err := s.checkWritableLocked(); err != nil {
		s.mu.Unlock()
		return s.finishSyncError(ctx, start, "", 0, false, err)
	}
	username := s.state.Settings.Username
	includeForks := s.state.Settings.IncludeForks
	consent, selection := s.state.Settings.AllowExternalToken, s.state.CredentialSelection
	generation := s.cacheGeneration
	s.mu.Unlock()

	s.progress(ctx, "connecting", 0, 0, "正在连接 GitHub…")
	credential, generation, err := s.refreshToken(ctx, selection, consent, generation)
	if err != nil {
		return s.finishSyncError(ctx, start, "", generation, false, err)
	}
	requestCtx, finish, err := s.scopedRequest(ctx, generation)
	if err != nil {
		return s.finishSyncError(ctx, start, "", generation, false, err)
	}
	defer finish()
	token := credential.Token
	report, err = s.runSyncStarted(requestCtx, s.githubClient(token), username, includeForks, token != "", generation, false, start)
	if err != nil {
		return s.finishSyncError(requestCtx, start, token, generation, true, err)
	}
	return report, nil
}

func (s *Service) finishSyncError(ctx context.Context, start time.Time, token string, generation uint64, attempted bool, err error) (SyncReport, error) {
	if cause := context.Cause(ctx); cause != nil {
		err = cause
	}
	report := failedSyncReport(start, err, token != "")
	if attempted && report.Run.Coverage == syncFailed {
		s.mu.Lock()
		if s.state != nil && s.cacheGeneration == generation && !errors.Is(err, ErrReadOnly) {
			s.noteTokenCheckLocked(token, generation, err, "")
			next := *s.state
			next.recordSyncRun(report.Run, report.Message)
			if saveErr := s.commitStateLocked(&next); saveErr == nil {
				s.lastRun = report.Run
			} else {
				report.Message += " 同步诊断未能写入工作区。"
				err = fmt.Errorf("%s: %w", report.Message, err)
			}
		}
		s.mu.Unlock()
	}
	return report, err
}

func (s *Service) publishSyncReport(report SyncReport, background bool) {
	broadcastSyncProgress(SyncProgress{Status: report.Run.Coverage, Done: report.Run.Read, Total: report.Run.Read,
		Message: report.Message, At: report.Run.EndedAt, Report: &report, Background: background})
}

func (s *Service) runSync(ctx context.Context, client *githubClient, username string, includeForks, usedToken bool) (SyncReport, error) {
	s.mu.Lock()
	generation := s.cacheGeneration
	s.mu.Unlock()
	return s.runSyncAtGeneration(ctx, client, username, includeForks, usedToken, generation, false)
}

func (s *Service) runSyncAtGeneration(ctx context.Context, input *githubClient, username string, includeForks, usedToken bool, generation uint64, forceFull bool) (SyncReport, error) {
	return s.runSyncStarted(ctx, input, username, includeForks, usedToken, generation, forceFull, time.Now())
}

func (s *Service) runSyncStarted(ctx context.Context, input *githubClient, username string, includeForks, usedToken bool, generation uint64, forceFull bool, start time.Time) (SyncReport, error) {
	if cause := context.Cause(ctx); cause != nil {
		return SyncReport{}, cause
	}
	s.mu.Lock()
	if s.state == nil || generation != s.cacheGeneration {
		s.mu.Unlock()
		return SyncReport{}, errSyncScopeChanged
	}
	if err := s.checkWritableLocked(); err != nil {
		s.mu.Unlock()
		return SyncReport{}, err
	}
	previous := s.etags
	if forceFull {
		previous = nil
	}
	client := *input
	if client.retry == nil {
		client.retry = newGitHubRetry()
	}
	client.etags = newETagRound(username, client.token, previous)
	client.etags.previousLocal = etagLocalValues(previous, s.state.Projects)
	scope := s.state.githubIdentity()
	includeOrgRepos := s.state.Settings.IncludeOrgRepos
	s.mu.Unlock()
	lastAt := time.Time{} // githubClient.sync serializes all progress callbacks.
	list, details, err := client.sync(ctx, username, includeForks, includeOrgRepos, scope, func(done, total int, message string) {
		// Keep at most roughly one event every 120ms; the final repository
		// always gets through.
		if time.Since(lastAt) > 120*time.Millisecond || done == total {
			lastAt = time.Now()
			s.progress(ctx, "running", done, total, message)
		}
	})
	if cause := context.Cause(ctx); cause != nil {
		return SyncReport{}, cause
	}
	if err != nil {
		return SyncReport{}, err
	}
	now := time.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	if generation != s.cacheGeneration {
		return SyncReport{}, errSyncScopeChanged
	}

	profile := UserProfile{Login: list.login}
	var warningLog roundWarnings
	if list.user.Meta.hasRepresentation() {
		user := list.user.Value
		profile.Name, profile.Bio, profile.AvatarURL = user.Name, user.Bio, user.AvatarURL
	} else if list.user.Meta.Err() != nil {
		if strings.EqualFold(s.state.User.Login, list.login) {
			profile = s.state.User
		}
		warningLog.add(warningFor(0, "GitHub 用户资料未更新", list.user.Meta))
	}
	if list.overlap {
		warningLog.add(SyncWarning{Endpoint: "list", Status: FetchUnavailable, Message: "GitHub 分页重复列出仓库。本轮清单不能确认缺失，已保留本地项目。"})
	}
	identityProven := list.user.Meta.hasRepresentation() && list.user.Value.ID > 0 && strings.EqualFold(list.login, list.user.Value.Login)
	verified, failedFields := 0, 0
	for _, detail := range details {
		verified += detail.verifiedFields()
		failedFields += detail.failedFields()
	}
	demoOnly := s.state.exampleMode()
	blockedDemo := demoOnly && (!identityProven || list.overlap || failedFields > 0 && verified == 0)
	if demoOnly && !identityProven {
		warningLog.add(SyncWarning{Endpoint: "profile", Status: FetchUnavailable, Message: "未能确认 GitHub 账号，继续保留示例。"})
	}
	retireExamples := identityProven && !list.overlap && (failedFields == 0 || verified > 0)

	existing := make(map[int64]*Project, len(s.state.Projects))
	for _, p := range s.state.Projects {
		if p != nil && !p.Example {
			existing[p.ID] = p
		}
	}
	observation := observedRepoList{login: list.login, credential: sha256.Sum256([]byte(client.token)), ids: make(map[int64]struct{}, len(list.repos))}
	canReportMissing := !list.overlap && strings.EqualFold(s.listed.login, observation.login) && s.listed.credential == observation.credential
	previousPublic := s.state.PublicListProof
	comparePublic := client.token == "" && identityProven && !list.overlap && previousPublic.matches(list.user.Value.ID, includeForks)
	previousAuth := s.state.AuthListProof
	authDigest := credentialDigest(s.state.CreatedAt, client.token)
	compareAuth := client.token != "" && identityProven && !list.overlap && previousAuth.matches(list.user.Value.ID, includeForks, includeOrgRepos, authDigest)
	merged := make([]*Project, 0, max(len(list.repos), len(existing)))
	mergedIDs := make(map[int64]struct{}, len(list.repos))
	exampleArchive := s.state.ExampleArchive
	if retireExamples {
		exampleArchive = archiveEditedExamples(s.state)
	}
	added, updated := 0, 0
	for _, repo := range list.repos {
		observation.ids[repo.ID] = struct{}{}
		detail, fetched := details[repo.ID]
		if !fetched {
			continue // The fork filter controls fetching, not retention or list membership.
		}
		detail.warn(repo.ID, &warningLog)
		if blockedDemo {
			continue
		}
		old := existing[repo.ID]
		p := mergeProject(repo, list.meta[repo.ID], detail, old, now)
		if old != nil {
			if projectRemoteChanged(old, p) {
				updated++
			}
			delete(existing, repo.ID)
		} else {
			added++
		}
		merged = append(merged, p)
		mergedIDs[p.ID] = struct{}{}
	}
	for _, old := range s.state.Projects {
		if old == nil {
			continue
		}
		if old.Example {
			if !retireExamples {
				if _, collision := mergedIDs[old.ID]; collision {
					exampleArchive = append(slices.Clone(exampleArchive), old)
				} else {
					copy := *old
					merged = append(merged, &copy)
				}
			}
			continue
		}
		if existing[old.ID] == nil {
			continue
		}
		retained := *old // computeHealth mutates scalar fields; do not touch committed state.
		merged = append(merged, &retained)
		_, present := observation.ids[old.ID]
		_, seenBefore := s.listed.ids[old.ID]
		provenMissing := canReportMissing && seenBefore ||
			comparePublic && slices.Contains(previousPublic.IDs, old.ID) ||
			compareAuth && slices.Contains(previousAuth.IDs, old.ID)
		// An already-persisted MissingFromList marker is durable evidence. Keep
		// it when a complete, identity-proven list still omits the repository,
		// even if the in-memory proof was lost by a restart or a scope change.
		keepMissing := !list.overlap && identityProven && !blockedDemo && old.isRemoteMissing()
		if !list.overlap && !blockedDemo && (!present || !includeForks) {
			retained.Upstream = mergedForkUpstream(retained.Fork, retained.Upstream, nil)
		}
		if !present && (includeForks || !old.Fork) && (provenMissing || keepMissing) {
			meta := FetchMeta{Status: FetchUnavailable, Message: "MissingFromList：完整列表未列出仓库，已保留本地项目。"}
			fields := previousFields(old)
			fields.Repo = fields.Repo.observe(meta, now)
			retained.Fields = &fields
			retained.keepUnknownCollections()
			warningLog.add(warningFor(old.ID, "list", meta))
		}
	}
	warnings := warningLog.text()
	computeHealth(merged, now)
	next := *s.state
	next.Projects = merged
	if !blockedDemo {
		next.AccountID = list.user.Value.ID
		next.LegacyLoginFromSettings, next.ImportedIdentityPending = false, false
		next.Settings.Username = list.login
		next.User = profile
		next.User.PublicRepos, next.User.PrivateRepos = 0, 0
		for _, p := range next.visibleProjects() {
			if p.Private {
				next.User.PrivateRepos++
			} else {
				next.User.PublicRepos++
			}
		}
	}
	next.ExampleArchive = exampleArchive
	if list.overlap || client.token != "" {
		next.PublicListProof = nil
	} else if identityProven && !blockedDemo {
		ids := make([]int64, 0, len(list.repos))
		for _, repo := range list.repos {
			ids = append(ids, repo.ID)
		}
		next.PublicListProof = &publicRepoListProof{UserID: list.user.Value.ID, IncludeForks: includeForks, IDs: ids}
	}
	if list.overlap || client.token == "" {
		next.AuthListProof = nil
	} else if identityProven && !blockedDemo {
		ids := make([]int64, 0, len(list.repos))
		for _, repo := range list.repos {
			ids = append(ids, repo.ID)
		}
		next.AuthListProof = &authRepoListProof{
			UserID: list.user.Value.ID, CredentialDigest: authDigest, IncludeForks: includeForks,
			IncludeOrgRepos: includeOrgRepos, IDs: ids,
		}
	}
	coverage := syncComplete
	switch {
	case failedFields > 0 && verified == 0:
		coverage = syncFailed
	case failedFields > 0 || warningLog.count > 0 || warningLog.readmeNotices > 0:
		coverage = syncPartial
	}
	run := SyncRun{StartedAt: start, EndedAt: time.Now(), Listed: len(list.repos), Read: len(details),
		ErrorCount: warningLog.count + warningLog.readmeNotices, Coverage: coverage, Complete: coverage == syncComplete,
		VerifiedFields: verified, FailedFields: failedFields, Added: added, Updated: updated}
	diagnostic := ""
	if len(warnings) > 0 {
		diagnostic = strings.Join(limitWarnings(warnings), "；")
	}
	next.recordSyncRun(run, diagnostic)
	if !s.isolatedPreview && identityProven && !list.overlap && coverage != syncFailed && !next.exampleMode() {
		trigger := "manual"
		if _, scheduled := scheduledSyncFrom(ctx); scheduled {
			trigger = "scheduled"
		} else if ctx.Value(startupSyncKey{}) == true {
			trigger = "startup"
		}
		// Only projects observed with fresh health evidence in this sync can
		// contribute a point. Retained and filtered repositories keep their history.
		observed := make([]*Project, 0, len(mergedIDs))
		for _, p := range next.visibleProjects() {
			if _, ok := mergedIDs[p.ID]; ok {
				observed = append(observed, p)
			}
		}
		next.Snapshots = recordHealthSnapshots(next.Snapshots, observed, now, trigger)
	}
	// This is the commit point. Cancellation before it publishes nothing;
	// once saving starts, a successful write is not rolled back.
	if cause := context.Cause(ctx); cause != nil {
		return SyncReport{}, cause
	}
	identityChanged := next.AccountID != s.state.AccountID || !strings.EqualFold(next.User.Login, s.state.User.Login)
	if err := s.commitStateLocked(&next); err != nil {
		return SyncReport{}, fmt.Errorf("同步结果无法保存：%w", err)
	}
	if demoOnly && retireExamples {
		s.rescheduleAutoSyncLocked()
	}
	s.noteTokenResultLocked(client.token, generation, true, false, list.tokenWarning)
	if identityChanged {
		s.settingsRevision++
		s.resetETagsLocked()
	}
	s.lastRun = run
	if list.overlap || blockedDemo {
		s.etags, s.listed = nil, observedRepoList{}
	} else {
		s.etags = client.etags.finish(merged)
		s.listed = observation
	}
	report := SyncReport{Run: run, Message: syncReportMessage(run), Added: added, Updated: updated,
		Warnings: warnings, WarningDetails: warningLog.items, UsedToken: usedToken}
	if run.Complete {
		report.SyncedAt = run.EndedAt
	}
	return report, nil
}

func limitWarnings(warnings []string) []string {
	if len(warnings) <= 5 {
		return warnings
	}
	return warnings[:5]
}

func (s *Service) progress(ctx context.Context, status string, done, total int, message string) {
	if _, background := scheduledSyncFrom(ctx); background {
		return
	}
	broadcastSyncProgress(SyncProgress{
		Status: status, Done: done, Total: total, Message: message, At: time.Now(),
	})
}

// OpenExternal opens a link in the user's browser. Only http(s) URLs are
// accepted so a README cannot ask the app to launch anything else.
func (s *Service) OpenExternal(rawURL string) error {
	parsed, ok := parseWebURL(rawURL)
	if !ok {
		return errors.New("只支持有效的 HTTP(S) 网页链接")
	}
	return openExternalLink(parsed.String())
}

// ExportData writes a self-contained JSON copy of the workspace.
func (s *Service) ExportData(ctx context.Context) (string, error) {
	s.mu.Lock()
	if s.state == nil {
		s.mu.Unlock()
		return "", errors.New("工作区还没有加载完成")
	}
	data, err := encodeWorkspaceExport(s.state, time.Now())
	s.mu.Unlock()
	if err != nil {
		return "", err
	}
	path, err := promptExportPath(ctx, "vibedeck-"+time.Now().Format("20060102-150405")+".json")
	if err != nil {
		return "", err
	}
	if path == "" {
		return "", nil
	}
	if filepath.Ext(path) == "" {
		path += ".json"
	}
	if err := writeWorkspaceExport(path, data); err != nil {
		return "", err
	}
	return path, nil
}
