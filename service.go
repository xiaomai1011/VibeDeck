package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo"
)

const appVersion = "1.0.0"

var syncProgressEvent = mygo.NewEvent[SyncProgress]("sync:progress")

// Service is the value bound to the frontend. Its exported methods become the
// typed client in src/mygo.ts. Every method is safe to call concurrently.
type Service struct {
	mu          sync.Mutex
	state       *appState
	path        string
	dataPath    string
	token       tokenInfo
	initErr     error
	initialized bool
	syncing     atomic.Bool
	listed      observedRepoList // in-memory evidence only; v1 has no persisted scope proof
}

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
	s.dataPath = dir
	path, err := statePath()
	if err != nil {
		s.initErr = err
		return err
	}
	s.path = path
	state, _, err := loadState(path)
	if err != nil {
		s.initErr = err
		return err
	}
	s.state = state
	s.token = resolveToken()
	if state.Settings.Username == "" {
		state.Settings.Username = state.User.Login
	}
	if state.Settings.SyncOnStart {
		go func() {
			if _, err := s.SyncNow(context.Background()); err != nil {
				log.Printf("startup sync: %v", err)
			}
		}()
	}
	return nil
}

func (s *Service) saveLocked() error {
	if s.path == "" {
		return errors.New("本地数据尚未就绪")
	}
	return saveState(s.path, s.state)
}

func (s *Service) settingsViewLocked() SettingsView {
	view := SettingsView{
		Username:     s.state.Settings.Username,
		IncludeForks: s.state.Settings.IncludeForks,
		SyncOnStart:  s.state.Settings.SyncOnStart,
		// TokenSaved means "this app owns a credential in the OS store".
		// A token picked up from gh or the environment is active but cannot be
		// cleared here, so the UI must not offer a delete button for it.
		TokenSaved:  s.token.Source == "keychain",
		TokenHint:   maskToken(s.token.Token),
		TokenSource: tokenSourceLabel(s.token.Source),
	}
	return view
}

// GetSnapshot returns the dashboard and list data in one round trip.
func (s *Service) GetSnapshot() (Snapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.state == nil {
		return Snapshot{}, errors.New("工作区还没有加载完成")
	}
	computeHealth(s.state.Projects, time.Now())
	cards := make([]ProjectCard, 0, len(s.state.Projects))
	for _, p := range s.state.Projects {
		cards = append(cards, projectCard(p))
	}
	sort.SliceStable(cards, func(i, j int) bool {
		if cards[i].Pinned != cards[j].Pinned {
			return cards[i].Pinned
		}
		return cards[i].PushedAt.After(cards[j].PushedAt)
	})
	lastSync := ""
	if !s.state.SyncedAt.IsZero() {
		lastSync = s.state.SyncedAt.Format(time.RFC3339)
	}
	snapshot := Snapshot{
		User:           s.state.User,
		Projects:       cards,
		Stats:          ComputeStats(s.state.Projects, time.Now()),
		Settings:       s.settingsViewLocked(),
		LastSync:       lastSync,
		LastSyncStatus: s.state.SyncStatus,
		LastSyncError:  s.state.SyncError,
		DataPath:       s.dataPath,
		AppVersion:     appVersion,
		SyncRunning:    s.syncing.Load(),
	}
	if s.initErr != nil {
		snapshot.LastSyncError = s.initErr.Error()
	}
	return snapshot, nil
}

// GetProject returns the detail page for one project.
func (s *Service) GetProject(id int64) (ProjectDetail, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p := s.findLocked(id)
	if p == nil {
		return ProjectDetail{}, errors.New("找不到这个项目")
	}
	return s.detailLocked(p), nil
}

func (s *Service) findLocked(id int64) *Project {
	for _, p := range s.state.Projects {
		if p.ID == id {
			return p
		}
	}
	return nil
}

func (s *Service) detailLocked(p *Project) ProjectDetail {
	now := time.Now()
	computeHealth([]*Project{p}, now)
	_, _, parts := ScoreProject(p, now)
	commits := slices.Clone(p.Commits)
	if commits == nil {
		commits = []Commit{}
	}
	releases := slices.Clone(p.Releases)
	if releases == nil {
		releases = []Release{}
	}
	return ProjectDetail{
		Project:     projectCard(p),
		ReadmeHTML:  RenderReadme(p),
		Commits:     commits,
		Releases:    releases,
		HealthParts: parts,
	}
}

// SaveProjectMeta stores the fields the user edits by hand.
func (s *Service) SaveProjectMeta(in ProjectMetaInput) (ProjectDetail, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p := s.findLocked(in.ID)
	if p == nil {
		return ProjectDetail{}, errors.New("找不到这个项目")
	}
	if !in.Stage.Valid() {
		in.Stage = StageBuilding
	}
	p.Stage = in.Stage
	p.Tags = cleanTags(in.Tags)
	p.Notes = limitText(in.Notes, 5000)
	p.NextStep = limitText(in.NextStep, 300)
	p.Pinned = in.Pinned
	computeHealth(s.state.Projects, time.Now())
	if err := s.saveLocked(); err != nil {
		return ProjectDetail{}, fmt.Errorf("保存失败：%w", err)
	}
	return s.detailLocked(p), nil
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

// SaveSettings stores sync preferences and, when one is given, a new token.
// The token itself is never written to the JSON file.
func (s *Service) SaveSettings(in SettingsInput) (SettingsView, error) {
	username := strings.TrimSpace(in.Username)
	if username == "" {
		return SettingsView{}, errors.New("请填写 GitHub 用户名")
	}
	newToken := strings.TrimSpace(in.Token)
	s.mu.Lock()
	savedToken := s.token
	s.mu.Unlock()

	if newToken != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		user, err := newGitHubClient(newToken).getUser(ctx, username)
		cancel()
		if err != nil {
			return SettingsView{}, err
		}
		if !strings.EqualFold(user.Login, username) {
			return SettingsView{}, fmt.Errorf("这个 Token 属于 %s，不是 %s。", user.Login, username)
		}
		if err := mygo.Secrets.Set(tokenSecretKey, []byte(newToken)); err != nil {
			return SettingsView{}, fmt.Errorf("无法写入系统凭据：%w", err)
		}
		savedToken = tokenInfo{Token: newToken, Source: "keychain"}
	}
	if in.ClearToken {
		if err := mygo.Secrets.Delete(tokenSecretKey); err != nil {
			return SettingsView{}, fmt.Errorf("无法删除系统凭据：%w", err)
		}
		savedToken = resolveTokenWithoutSecret()
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.state == nil {
		return SettingsView{}, errors.New("工作区还没有加载完成")
	}
	s.state.Settings.Username = username
	s.state.Settings.IncludeForks = in.IncludeForks
	s.state.Settings.SyncOnStart = in.SyncOnStart
	if s.state.User.Login == "" {
		s.state.User.Login = username
	}
	s.token = savedToken
	if err := s.saveLocked(); err != nil {
		return SettingsView{}, fmt.Errorf("保存设置失败：%w", err)
	}
	return s.settingsViewLocked(), nil
}

// resolveTokenWithoutSecret looks at the environment and gh after the saved
// credential was deleted.
func resolveTokenWithoutSecret() tokenInfo {
	for _, key := range []string{"GITHUB_TOKEN", "GH_TOKEN"} {
		if token := strings.TrimSpace(os.Getenv(key)); token != "" {
			return tokenInfo{Token: token, Source: "environment"}
		}
	}
	if token := ghCLIToken(); token != "" {
		return tokenInfo{Token: token, Source: "gh"}
	}
	return tokenInfo{}
}

// TestConnection checks a username and token without saving either.
func (s *Service) TestConnection(username, token string) ConnectionInfo {
	s.mu.Lock()
	state := s.state
	saved := s.token
	s.mu.Unlock()
	if username == "" && state != nil {
		username = state.Settings.Username
	}
	if token == "" {
		token = saved.Token
	}
	info := ConnectionInfo{
		HasToken:    token != "",
		TokenSource: tokenSourceLabel(saved.Source),
	}
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	user, err := newGitHubClient(token).getUser(ctx, username)
	if err != nil {
		info.Message = err.Error()
		return info
	}
	if username != "" && !strings.EqualFold(user.Login, username) {
		info.Message = fmt.Sprintf("这个 Token 属于 %s，不是 %s。", user.Login, username)
		return info
	}
	info.Login = user.Login
	info.Name = user.Name
	info.Bio = user.Bio
	info.AvatarURL = user.AvatarURL
	info.PublicRepos = user.PublicRepos
	info.PrivateRepos = user.TotalPrivateRepos
	info.Message = "连接成功"
	return info
}

// SyncNow fetches every repository from GitHub, preserving the notes, stage,
// tags, next step and pin of projects that already exist.
func (s *Service) SyncNow(ctx context.Context) (SyncReport, error) {
	if !s.syncing.CompareAndSwap(false, true) {
		return SyncReport{}, errors.New("同步正在进行中，请稍候。")
	}
	defer s.syncing.Store(false)

	s.mu.Lock()
	if s.state == nil {
		s.mu.Unlock()
		return SyncReport{}, errors.New("工作区还没有加载完成")
	}
	username := s.state.Settings.Username
	includeForks := s.state.Settings.IncludeForks
	token := s.token.Token
	s.mu.Unlock()

	s.progress("connecting", 0, 0, "正在连接 GitHub…")
	client := newGitHubClient(token)
	start := time.Now()
	report, err := s.runSync(ctx, client, username, includeForks, token != "")
	if err != nil {
		s.mu.Lock()
		s.state.SyncStatus = "error"
		s.state.SyncError = err.Error()
		_ = s.saveLocked()
		s.mu.Unlock()
		s.progress("error", 0, 0, err.Error())
		return SyncReport{}, err
	}
	s.progress("done", report.Added+report.Updated, report.Added+report.Updated,
		fmt.Sprintf("同步完成，用时 %.1f 秒", time.Since(start).Seconds()))
	return report, nil
}

func (s *Service) runSync(ctx context.Context, client *githubClient, username string, includeForks, usedToken bool) (SyncReport, error) {
	lastAt := time.Time{}
	list, details, err := client.sync(ctx, username, includeForks, func(done, total int, message string) {
		// Keep at most roughly one event every 120ms; the final repository
		// always gets through.
		if time.Since(lastAt) > 120*time.Millisecond || done == total {
			lastAt = time.Now()
			s.progress("running", done, total, message)
		}
	})
	if err != nil {
		return SyncReport{}, err
	}
	now := time.Now()
	s.mu.Lock()
	defer s.mu.Unlock()

	profile := UserProfile{Login: list.login}
	var warnings []string
	if list.user.Meta.Status.DefaultAction() == ActionReplace {
		user := list.user.Value
		profile.Name, profile.Bio, profile.AvatarURL = user.Name, user.Bio, user.AvatarURL
	} else if err := list.user.Meta.Err(); err != nil {
		if strings.EqualFold(s.state.User.Login, list.login) {
			profile = s.state.User
		}
		warnings = append(warnings, "GitHub 用户资料未更新："+err.Error())
	}

	existing := make(map[int64]*Project, len(s.state.Projects))
	for _, p := range s.state.Projects {
		if p != nil {
			existing[p.ID] = p
		}
	}
	observation := observedRepoList{login: list.login, credential: sha256.Sum256([]byte(client.token)), ids: make(map[int64]struct{}, len(list.repos))}
	canReportMissing := !list.overlap && strings.EqualFold(s.listed.login, observation.login) && s.listed.credential == observation.credential
	merged := make([]*Project, 0, max(len(list.repos), len(existing)))
	added, updated := 0, 0
	var detailWarnings []string
	for _, repo := range list.repos {
		observation.ids[repo.ID] = struct{}{}
		detail, fetched := details[repo.ID]
		if !fetched {
			continue // The fork filter controls fetching, not retention or list membership.
		}
		old := existing[repo.ID]
		if detail.moved.Meta.Status.DefaultAction() == ActionMetadataOnly {
			repo = detail.moved.Value
		}
		p := projectFromGitHub(repo, detail, old)
		if old != nil {
			updated++
			delete(existing, repo.ID)
		} else {
			added++
		}
		detailWarnings = append(detailWarnings, detail.warnings(repo.ID)...)
		merged = append(merged, p)
	}
	for _, old := range s.state.Projects {
		if old == nil || existing[old.ID] == nil {
			continue
		}
		merged = append(merged, old)
		_, present := observation.ids[old.ID]
		_, seenBefore := s.listed.ids[old.ID]
		if canReportMissing && seenBefore && !present && (includeForks || !old.Fork) {
			warnings = append(warnings, fmt.Sprintf("MissingFromList：完整列表未列出仓库 #%d，已保留本地项目。", old.ID))
		}
	}
	warnings = append(warnings, detailWarnings...)
	computeHealth(merged, now)
	// /user can omit total_private_repos for tokens without extra scopes even
	// when private repositories are readable. Count what was actually fetched
	// so the profile card never says "0 private" next to private projects.
	profile.PublicRepos, profile.PrivateRepos = 0, 0
	for _, p := range merged {
		if p.Private {
			profile.PrivateRepos++
		} else {
			profile.PublicRepos++
		}
	}
	s.state.Projects = merged
	s.state.Settings.Username = list.login
	s.state.User = profile
	s.state.SyncedAt = now
	s.state.SyncStatus = "ok"
	if len(warnings) > 0 {
		s.state.SyncError = "同步有提示：" + strings.Join(limitWarnings(warnings), "；")
	} else {
		s.state.SyncError = ""
	}
	if err := s.saveLocked(); err != nil {
		s.state.SyncStatus = "error"
		s.state.SyncError = err.Error()
		return SyncReport{}, fmt.Errorf("同步结果无法保存：%w", err)
	}
	if list.overlap {
		s.listed = observedRepoList{}
	} else {
		s.listed = observation
	}
	if len(warnings) > 20 {
		warnings = warnings[:20]
	}
	return SyncReport{
		Added: added, Updated: updated,
		Warnings: warnings, SyncedAt: now, UsedToken: usedToken,
	}, nil
}

func limitWarnings(warnings []string) []string {
	if len(warnings) <= 5 {
		return warnings
	}
	return warnings[:5]
}

func (s *Service) progress(status string, done, total int, message string) {
	syncProgressEvent.Broadcast(SyncProgress{
		Status: status, Done: done, Total: total, Message: message, At: time.Now(),
	})
}

// OpenExternal opens a link in the user's browser. Only http(s) URLs are
// accepted so a README cannot ask the app to launch anything else.
func (s *Service) OpenExternal(rawURL string) error {
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return errors.New("链接格式不正确")
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return errors.New("只支持打开 http(s) 链接")
	}
	return mygo.Shell.OpenExternal(parsed.String())
}

// ExportData writes a self-contained JSON copy of the workspace.
func (s *Service) ExportData(ctx context.Context) (string, error) {
	s.mu.Lock()
	if s.state == nil {
		s.mu.Unlock()
		return "", errors.New("工作区还没有加载完成")
	}
	data, err := json.MarshalIndent(s.state, "", "  ")
	s.mu.Unlock()
	if err != nil {
		return "", err
	}
	win := mygo.CallerWindow(ctx)
	path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
		Parent:      win,
		Title:       "导出 VibeDeck 数据",
		DefaultPath: "vibedeck-" + time.Now().Format("20060102") + ".json",
	})
	if err != nil {
		return "", err
	}
	if path == "" {
		return "", nil
	}
	if filepath.Ext(path) == "" {
		path += ".json"
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		return "", err
	}
	return path, nil
}

// projectFromGitHub turns the API shapes into the stored project shape.
func projectFromGitHub(repo ghRepo, detail repoDetail, old *Project) *Project {
	license := ""
	if repo.License != nil {
		license = repo.License.SPDXID
	}
	if license == "NOASSERTION" {
		license = ""
	}
	branch := repo.DefaultBranch
	if branch == "" {
		branch = "main"
	}
	topics := slices.Clone(repo.Topics)
	if topics == nil {
		topics = []string{}
	}
	if detail.redirected {
		// Only verified metadata may change when a detail route moved mid-fetch.
		detail = repoDetail{}
	}
	isNew := old == nil
	if isNew {
		// v1's storage shape has no notion of field quality. These defaults
		// keep its existing JSON types; failures still emit warnings.
		old = &Project{Tags: []string{}, Commits: []Commit{}, Releases: []Release{},
			Languages: map[string]int64{}, Activity: make([]int, 12)}
	}
	history := applyDetail(commitHistory{commits: old.Commits, activity: old.Activity}, detail.history)
	primaryLanguage := repo.Language
	if primaryLanguage == "" && detail.languages.Meta.Status.DefaultAction() == ActionKeep {
		// A missing primary language alone should not put a project in the
		// dashboard's unlabeled bucket when its language fetch also failed.
		primaryLanguage = old.Language
	}
	p := &Project{
		ID: repo.ID, Name: repo.Name, FullName: repo.FullName,
		Description: repo.Description, URL: repo.HTMLURL, Homepage: repo.Homepage,
		Language: primaryLanguage, Languages: applyDetail(old.Languages, detail.languages), Topics: topics,
		Stars: repo.Stars, Forks: repo.Forks, OpenIssues: repo.OpenIssues,
		SizeKB: repo.SizeKB, License: license, DefaultBranch: branch,
		Private: repo.Private, Fork: repo.Fork, Archived: repo.Archived,
		CreatedAt: repo.CreatedAt, UpdatedAt: repo.UpdatedAt, PushedAt: repo.PushedAt,
		Readme: applyDetail(old.Readme, detail.readme), Commits: history.commits, Activity: history.activity,
		Releases: applyDetail(old.Releases, detail.releases),
		Stage:    old.Stage, Tags: slices.Clone(old.Tags), Notes: old.Notes, NextStep: old.NextStep, Pinned: old.Pinned,
	}
	if isNew {
		p.Stage, p.Tags = inferStage(p), autoTags(p)
	}
	return p
}

func applyDetail[T any](old T, fetched FetchResult[T]) T {
	switch fetched.Meta.Status.DefaultAction() {
	case ActionReplace:
		return fetched.Value
	case ActionClearConfirmed:
		var zero T
		return zero
	default:
		return old
	}
}

func inferStage(p *Project) Stage {
	switch {
	case p.Archived:
		return StagePaused
	case len(p.Releases) > 0:
		return StageReleased
	case p.Fork:
		return StageMaintaining
	case !p.PushedAt.IsZero() && time.Since(p.PushedAt) < 30*24*time.Hour:
		return StageBuilding
	default:
		return StageIdea
	}
}

func autoTags(p *Project) []string {
	tags := make([]string, 0, 3)
	if p.Language != "" {
		tags = append(tags, p.Language)
	}
	if p.Fork {
		tags = append(tags, "Fork")
	}
	if p.Private {
		tags = append(tags, "私有")
	}
	if p.Archived {
		tags = append(tags, "已归档")
	}
	return tags
}
