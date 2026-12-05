package deck

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	localScanMaxDepth     = 2
	localScanMaxDirs      = 500
	localDiscoverMaxDepth = 3
	localDiscoverMaxDirs  = 1200
	localStatusTimeout    = 2500 * time.Millisecond
	localOriginTimeout    = 1500 * time.Millisecond
	localInspectWorkers   = 4
	maxGitConfigBytes     = 1 << 20
	localRepoOriginLabel  = "origin"
)

var localScanSkipDirs = map[string]bool{
	".git": true, "node_modules": true, "vendor": true, ".gocache": true, ".gopath": true,
	".gotmp": true, "dist": true, "build": true, "target": true,
	".venv": true, "venv": true, "__pycache__": true, ".cache": true, ".next": true,
	".nuxt": true, ".idea": true, ".vscode": true, ".gradle": true, ".cargo": true,
	"appdata": true, "program files": true, "program files (x86)": true, "windows": true,
	"$recycle.bin": true, "system volume information": true, "onedrivetemp": true,
	"wechat files": true, "tencent files": true, "my games": true, "my pictures": true,
	"my music": true, "my videos": true, "downloads": true,
}

type LocalRepoStatus struct {
	ProjectID   int64     `json:"projectId"`
	Path        string    `json:"path"`
	Exists      bool      `json:"exists"`
	IsGit       bool      `json:"isGit"`
	Branch      string    `json:"branch"`
	HeadSHA     string    `json:"headSHA"`
	Detached    bool      `json:"detached"`
	Dirty       bool      `json:"dirty"`
	Staged      int       `json:"staged"`
	Unstaged    int       `json:"unstaged"`
	Untracked   int       `json:"untracked"`
	Ahead       int       `json:"ahead"`
	Behind      int       `json:"behind"`
	HasUpstream bool      `json:"hasUpstream"`
	CheckedAt   time.Time `json:"checkedAt"`
	Error       string    `json:"error,omitempty"`
}

type LocalMatchItem struct {
	ProjectID int64  `json:"projectId"`
	FullName  string `json:"fullName"`
	Path      string `json:"path"`
}

// LocalMatchKind describes how a local candidate was matched to a project.
type LocalMatchKind string

const (
	LocalMatchExactDuplicate LocalMatchKind = "exact-duplicate"
	LocalMatchNameSimilar    LocalMatchKind = "name-similar"
)

type LocalCandidateOption struct {
	Path      string         `json:"path"`
	Remote    string         `json:"remote,omitempty"`
	MatchKind LocalMatchKind `json:"matchKind"`
	Reason    string         `json:"reason"`
}

type LocalUncertainMatch struct {
	ProjectID  int64                  `json:"projectId"`
	Name       string                 `json:"name"`
	FullName   string                 `json:"fullName"`
	Reason     string                 `json:"reason"`
	Candidates []LocalCandidateOption `json:"candidates"`
}

type LocalUnmatchedProject struct {
	ProjectID int64  `json:"projectId"`
	Name      string `json:"name"`
	FullName  string `json:"fullName"`
}

type LocalMatchReport struct {
	RootPath      string                  `json:"rootPath"`
	SearchedRoots []string                `json:"searchedRoots,omitempty"`
	Scanned       int                     `json:"scanned"`
	Matched       int                     `json:"matched"`
	Skipped       int                     `json:"skipped"`
	Matches       []LocalMatchItem        `json:"matches"`
	Uncertain     []LocalUncertainMatch   `json:"uncertain,omitempty"`
	Unmatched     []LocalUnmatchedProject `json:"unmatched,omitempty"`
}

type gitStatusRunner func(context.Context, string) (string, error)

type localMatchCandidate struct {
	path      string
	fullName  string
	rawOrigin string
	dirName   string
}

func (s *Service) chooseDirectory(ctx context.Context, title string) (string, error) {
	if s.pickDirFn != nil {
		return s.pickDirFn(ctx, title)
	}
	return promptDirectoryPath(ctx, title)
}

// PickLocalRepo binds a project to a directory chosen through the native
// picker. The renderer never supplies a path. Cancelling the picker keeps the
// current detail page.
func (s *Service) PickLocalRepo(ctx context.Context, projectID int64) (ProjectDetail, error) {
	s.mu.Lock()
	if s.isolatedPreview {
		s.mu.Unlock()
		return ProjectDetail{}, errors.New("离线预览不支持绑定本地仓库")
	}
	if s.state == nil {
		s.mu.Unlock()
		return ProjectDetail{}, errors.New("工作区还没有加载完成")
	}
	if err := s.checkWritableLocked(); err != nil {
		s.mu.Unlock()
		return ProjectDetail{}, err
	}
	if s.findLocked(projectID) == nil {
		s.mu.Unlock()
		return ProjectDetail{}, errors.New("找不到这个项目")
	}
	s.mu.Unlock()

	if err := ctx.Err(); err != nil {
		return ProjectDetail{}, err
	}
	dir, err := s.chooseDirectory(ctx, "选择本地仓库目录")
	if err != nil {
		return ProjectDetail{}, err
	}
	if dir == "" {
		return s.GetProject(projectID)
	}
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		return ProjectDetail{}, errors.New("请选择一个存在的目录")
	}
	clean := normalizeLocalPath(dir)
	s.mu.Lock()
	p, err := s.setLocalPathLocked(projectID, clean)
	if err != nil {
		s.mu.Unlock()
		return ProjectDetail{}, err
	}
	snapshots := s.state.Snapshots
	s.mu.Unlock()
	return s.projectDetailWithHistory(p, snapshots), nil
}

// ClearLocalRepo unbinds the local directory while keeping all other manual
// fields and content intact.
func (s *Service) ClearLocalRepo(projectID int64) (ProjectDetail, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.isolatedPreview {
		return ProjectDetail{}, errors.New("离线预览不支持绑定本地仓库")
	}
	if s.state == nil {
		return ProjectDetail{}, errors.New("工作区还没有加载完成")
	}
	p, err := s.setLocalPathLocked(projectID, "")
	if err != nil {
		return ProjectDetail{}, err
	}
	return s.projectDetailWithHistory(p, s.state.Snapshots), nil
}

// setLocalPathLocked requires the caller to hold s.mu.
func (s *Service) setLocalPathLocked(projectID int64, localPath string) (*Project, error) {
	if err := s.checkWritableLocked(); err != nil {
		return nil, err
	}
	original := s.findLocked(projectID)
	if original == nil {
		return nil, errors.New("找不到这个项目")
	}
	if original.LocalPath == localPath {
		return original, nil
	}
	updated := *original
	updated.LocalPath = localPath
	next := *s.state
	next.Projects = slices.Clone(s.state.Projects)
	replaced := false
	for i, existing := range next.Projects {
		if existing == original {
			next.Projects[i] = &updated
			replaced = true
			break
		}
	}
	if !replaced {
		return nil, errors.New("找不到这个项目")
	}
	if err := s.commitStateLocked(&next); err != nil {
		return nil, fmt.Errorf("保存本地仓库路径失败：%w", err)
	}
	return &updated, nil
}

// AutoMatchLocalRepos scans a chosen code root (two levels deep), binds
// unique high-confidence GitHub remote matches automatically, and reports any
// ambiguous duplicates or name-similar candidates for user confirmation.
func (s *Service) AutoMatchLocalRepos(ctx context.Context) (LocalMatchReport, error) {
	s.mu.Lock()
	if s.isolatedPreview {
		s.mu.Unlock()
		return LocalMatchReport{}, errors.New("离线预览不支持绑定本地仓库")
	}
	if s.state == nil {
		s.mu.Unlock()
		return LocalMatchReport{}, errors.New("工作区还没有加载完成")
	}
	if err := s.checkWritableLocked(); err != nil {
		s.mu.Unlock()
		return LocalMatchReport{}, err
	}
	hasUnbound := false
	for _, p := range s.state.visibleProjects() {
		if p != nil && p.LocalPath == "" {
			hasUnbound = true
			break
		}
	}
	s.mu.Unlock()
	if !hasUnbound {
		return LocalMatchReport{}, nil
	}

	if err := ctx.Err(); err != nil {
		return LocalMatchReport{}, err
	}
	root, err := s.chooseDirectory(ctx, "选择代码根目录")
	if err != nil {
		return LocalMatchReport{}, err
	}
	if root == "" {
		return LocalMatchReport{}, nil
	}
	info, err := os.Stat(root)
	if err != nil || !info.IsDir() {
		return LocalMatchReport{}, errors.New("请选择一个存在的目录")
	}
	cleanRoot := normalizeLocalPath(root)
	scanned, skipped, candidates := scanLocalRepos(ctx, cleanRoot)
	if err := ctx.Err(); err != nil {
		return LocalMatchReport{}, err
	}
	return s.commitDiscoveredMatches(cleanRoot, []string{cleanRoot}, scanned, skipped, candidates)
}

// DiscoverLocalRepos automatically searches common local workspace and code
// directories (plus parents of already-bound repos), auto-binds unique
// high-confidence GitHub origin matches, and returns ambiguous duplicates or
// name-similar candidates so the user can choose without guessing.
func (s *Service) DiscoverLocalRepos(ctx context.Context) (LocalMatchReport, error) {
	s.mu.Lock()
	if s.isolatedPreview {
		s.mu.Unlock()
		return LocalMatchReport{}, errors.New("离线预览不支持自动检索本地仓库")
	}
	if s.state == nil {
		s.mu.Unlock()
		return LocalMatchReport{}, errors.New("工作区还没有加载完成")
	}
	if err := s.checkWritableLocked(); err != nil {
		s.mu.Unlock()
		return LocalMatchReport{}, err
	}
	hasUnbound := false
	var boundParents []string
	for _, p := range s.state.visibleProjects() {
		if p == nil {
			continue
		}
		if p.LocalPath == "" {
			hasUnbound = true
		} else if parent := filepath.Dir(p.LocalPath); parent != "" && parent != "." && parent != p.LocalPath {
			boundParents = append(boundParents, parent)
		}
	}
	rootsFn := s.discoverRootsFn
	s.mu.Unlock()
	if !hasUnbound {
		return LocalMatchReport{}, nil
	}
	if err := ctx.Err(); err != nil {
		return LocalMatchReport{}, err
	}

	var rawRoots []string
	rawRoots = append(rawRoots, boundParents...)
	if rootsFn != nil {
		rawRoots = append(rawRoots, rootsFn()...)
	} else {
		rawRoots = append(rawRoots, platformDiscoverSearchRoots()...)
	}

	seenRoots := map[string]bool{}
	roots := make([]string, 0, len(rawRoots))
	for _, r := range rawRoots {
		clean := normalizeLocalPath(strings.TrimSpace(r))
		if clean == "" {
			continue
		}
		key := strings.ToLower(clean)
		if seenRoots[key] {
			continue
		}
		if info, err := os.Stat(clean); err == nil && info.IsDir() {
			seenRoots[key] = true
			roots = append(roots, clean)
		}
	}
	if len(roots) == 0 {
		return LocalMatchReport{Matches: []LocalMatchItem{}}, nil
	}

	scanned, skipped, candidates := scanLocalRoots(ctx, roots, localDiscoverMaxDepth, localDiscoverMaxDirs)
	if err := ctx.Err(); err != nil {
		return LocalMatchReport{}, err
	}
	return s.commitDiscoveredMatches(roots[0], roots, scanned, skipped, candidates)
}

// BindLocalCandidate binds a project to a directory that was explicitly
// discovered by the server in the most recent DiscoverLocalRepos or
// AutoMatchLocalRepos scan. Arbitrary renderer-supplied paths are rejected.
func (s *Service) BindLocalCandidate(projectID int64, candidatePath string) (ProjectDetail, error) {
	clean := normalizeLocalPath(strings.TrimSpace(candidatePath))
	if clean == "" {
		return ProjectDetail{}, errors.New("无效的本地目录路径")
	}
	p, snapshots, err := s.bindLocalCandidate(projectID, clean)
	if err != nil {
		return ProjectDetail{}, err
	}
	return s.projectDetailWithHistory(p, snapshots), nil
}

func (s *Service) bindLocalCandidate(projectID int64, clean string) (*Project, []HealthSnapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.isolatedPreview {
		return nil, nil, errors.New("离线预览不支持绑定本地仓库")
	}
	if s.state == nil {
		return nil, nil, errors.New("工作区还没有加载完成")
	}
	allowed := s.discoveredCandidates[projectID]
	if allowed == nil || !allowed[strings.ToLower(clean)] {
		return nil, nil, errors.New("该路径不在本轮自动检索候选中，请重新检索或手动选择目录")
	}
	info, err := os.Stat(clean)
	if err != nil || !info.IsDir() {
		return nil, nil, errors.New("候选目录不存在或无法访问")
	}
	p, err := s.setLocalPathLocked(projectID, clean)
	if err != nil {
		return nil, nil, err
	}
	delete(s.discoveredCandidates, projectID)
	return p, s.state.Snapshots, nil
}

func normalizeRepoSlug(name string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(name)) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r > 127 {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func remoteRepoName(fullName string) string {
	if _, repo, ok := strings.Cut(fullName, "/"); ok {
		return repo
	}
	return fullName
}

func (s *Service) commitDiscoveredMatches(
	rootPath string,
	searchedRoots []string,
	scanned, skipped int,
	candidates []localMatchCandidate,
) (LocalMatchReport, error) {
	report := LocalMatchReport{
		RootPath:      rootPath,
		SearchedRoots: searchedRoots,
		Scanned:       scanned,
		Skipped:       skipped,
		Matches:       []LocalMatchItem{},
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.checkWritableLocked(); err != nil {
		return LocalMatchReport{}, err
	}

	// Deduplicate discovered candidates by canonical lowercase path.
	seenCand := map[string]bool{}
	deduped := make([]localMatchCandidate, 0, len(candidates))
	for _, c := range candidates {
		clean := normalizeLocalPath(c.path)
		if clean == "" {
			continue
		}
		key := strings.ToLower(clean)
		if seenCand[key] {
			continue
		}
		seenCand[key] = true
		c.path = clean
		if c.dirName == "" {
			c.dirName = filepath.Base(clean)
		}
		deduped = append(deduped, c)
	}

	visible := make(map[int64]bool, len(s.state.Projects))
	boundPaths := make(map[string]bool, len(s.state.Projects))
	for _, p := range s.state.visibleProjects() {
		if p != nil {
			visible[p.ID] = true
		}
	}
	for _, p := range s.state.Projects {
		if p != nil && strings.TrimSpace(p.LocalPath) != "" {
			boundPaths[strings.ToLower(normalizeLocalPath(p.LocalPath))] = true
		}
	}

	next := *s.state
	next.Projects = slices.Clone(s.state.Projects)
	updates := make(map[*Project]*Project)
	matches := make([]LocalMatchItem, 0)
	uncertain := make([]LocalUncertainMatch, 0)
	unmatched := make([]LocalUnmatchedProject, 0)
	approved := make(map[int64]map[string]bool)
	usedExactPaths := make(map[string]bool)

	// Pass 1: exact origin matches (auto-bind only when uniquely matched).
	pendingForFuzzy := make([]*Project, 0)
	for _, p := range next.Projects {
		if p == nil || !visible[p.ID] || p.LocalPath != "" {
			continue
		}
		var exact []localMatchCandidate
		for _, c := range deduped {
			key := strings.ToLower(c.path)
			if boundPaths[key] || usedExactPaths[key] {
				continue
			}
			if c.fullName != "" && strings.EqualFold(c.fullName, p.FullName) {
				exact = append(exact, c)
			}
		}
		if len(exact) == 1 {
			chosen := exact[0]
			updated := *p
			updated.LocalPath = chosen.path
			updates[p] = &updated
			usedExactPaths[strings.ToLower(chosen.path)] = true
			matches = append(matches, LocalMatchItem{ProjectID: p.ID, FullName: p.FullName, Path: chosen.path})
			continue
		}
		if len(exact) >= 2 {
			opts := make([]LocalCandidateOption, 0, len(exact))
			allowSet := make(map[string]bool, len(exact))
			for _, c := range exact {
				opts = append(opts, LocalCandidateOption{
					Path:      c.path,
					Remote:    c.fullName,
					MatchKind: LocalMatchExactDuplicate,
					Reason:    "origin 匹配同一仓库（存在多份副本）",
				})
				allowSet[strings.ToLower(c.path)] = true
			}
			approved[p.ID] = allowSet
			uncertain = append(uncertain, LocalUncertainMatch{
				ProjectID:  p.ID,
				Name:       p.Name,
				FullName:   p.FullName,
				Reason:     fmt.Sprintf("发现 %d 个指向同一远端的本地副本，请选择要绑定的目录", len(opts)),
				Candidates: opts,
			})
			continue
		}
		pendingForFuzzy = append(pendingForFuzzy, p)
	}

	// Pass 2: name-similar / fork-origin uncertain candidates for remaining unbound repos.
	for _, p := range pendingForFuzzy {
		projSlug := normalizeRepoSlug(p.Name)
		var opts []LocalCandidateOption
		allowSet := map[string]bool{}
		for _, c := range deduped {
			key := strings.ToLower(c.path)
			if boundPaths[key] || usedExactPaths[key] {
				continue
			}
			dirMatch := strings.EqualFold(c.dirName, p.Name) ||
				(len(projSlug) >= 3 && normalizeRepoSlug(c.dirName) == projSlug)
			remoteRepoMatch := c.fullName != "" && strings.EqualFold(remoteRepoName(c.fullName), p.Name)
			if !dirMatch && !remoteRepoMatch {
				continue
			}
			reason := "目录名一致，但未检测到 GitHub origin 远端"
			if c.fullName != "" {
				reason = fmt.Sprintf("目录或仓库名相似，但当前 origin 为 %s", c.fullName)
			} else if c.rawOrigin != "" {
				reason = "目录名一致，但 origin 非标准 GitHub 地址"
			}
			opts = append(opts, LocalCandidateOption{
				Path:      c.path,
				Remote:    c.fullName,
				MatchKind: LocalMatchNameSimilar,
				Reason:    reason,
			})
			allowSet[key] = true
		}
		if len(opts) > 0 {
			approved[p.ID] = allowSet
			uncertain = append(uncertain, LocalUncertainMatch{
				ProjectID:  p.ID,
				Name:       p.Name,
				FullName:   p.FullName,
				Reason:     "找到名称相似的本地 Git 仓库，但无法自动确认远端归属",
				Candidates: opts,
			})
		} else {
			unmatched = append(unmatched, LocalUnmatchedProject{
				ProjectID: p.ID,
				Name:      p.Name,
				FullName:  p.FullName,
			})
		}
	}

	if len(approved) > 0 {
		s.discoveredCandidates = approved
	} else {
		s.discoveredCandidates = nil
	}

	report.Matched = len(matches)
	report.Uncertain = uncertain
	report.Unmatched = unmatched
	if len(matches) == 0 {
		return report, nil
	}
	for i, existing := range next.Projects {
		if updated, ok := updates[existing]; ok {
			next.Projects[i] = updated
		}
	}
	if err := s.commitStateLocked(&next); err != nil {
		return LocalMatchReport{}, err
	}
	report.Matches = matches
	return report, nil
}

func scanLocalRepos(ctx context.Context, root string) (scanned, skipped int, candidates []localMatchCandidate) {
	return scanLocalRoots(ctx, []string{root}, localScanMaxDepth, localScanMaxDirs)
}

func scanLocalRoots(
	ctx context.Context,
	roots []string,
	maxDepth int,
	maxDirs int,
) (scanned, skipped int, candidates []localMatchCandidate) {
	type dirItem struct {
		path  string
		depth int
	}
	visited := make(map[string]bool, 64)
	queue := make([]dirItem, 0, len(roots))
	for _, r := range roots {
		clean := normalizeLocalPath(r)
		if clean == "" {
			continue
		}
		key := strings.ToLower(clean)
		if visited[key] {
			continue
		}
		visited[key] = true
		queue = append(queue, dirItem{path: clean, depth: 0})
	}
	for len(queue) > 0 {
		if ctx.Err() != nil {
			break
		}
		if scanned >= maxDirs {
			skipped += len(queue)
			break
		}
		item := queue[0]
		queue = queue[1:]
		scanned++
		entries, err := os.ReadDir(item.path)
		if err != nil {
			skipped++
			continue
		}
		isGitRepo := false
		if info, err := os.Stat(filepath.Join(item.path, ".git")); err == nil && info != nil {
			isGitRepo = true
			origin := localRepoOrigin(ctx, item.path)
			fullName, _ := normalizeGitHubRemote(origin)
			candidates = append(candidates, localMatchCandidate{
				path:      item.path,
				fullName:  fullName,
				rawOrigin: origin,
				dirName:   filepath.Base(item.path),
			})
		}
		// Once a nested Git repository root is found (depth > 0), avoid wasting
		// directory budget descending into its internal source folders.
		if item.depth >= maxDepth || (isGitRepo && item.depth > 0) {
			continue
		}
		for _, entry := range entries {
			if !entry.IsDir() {
				continue
			}
			if localScanSkipDirs[strings.ToLower(entry.Name())] {
				skipped++
				continue
			}
			child := normalizeLocalPath(filepath.Join(item.path, entry.Name()))
			key := strings.ToLower(child)
			if visited[key] {
				continue
			}
			visited[key] = true
			queue = append(queue, dirItem{path: child, depth: item.depth + 1})
		}
	}
	return scanned, skipped, candidates
}

func localRepoOrigin(ctx context.Context, dir string) string {
	gitPath := filepath.Join(dir, ".git")
	info, err := os.Stat(gitPath)
	if err != nil {
		return ""
	}
	if info.IsDir() {
		origin, _ := readGitConfigOrigin(filepath.Join(gitPath, "config"))
		return origin
	}
	// A worktree's .git file points elsewhere; ask git instead of guessing.
	return gitOrigin(ctx, dir)
}

func gitOrigin(ctx context.Context, dir string) string {
	return platformGitOrigin(ctx, dir)
}

func readGitConfigOrigin(path string) (string, bool) {
	f, err := os.Open(path)
	if err != nil {
		return "", false
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxGitConfigBytes+1))
	if err != nil || len(data) > maxGitConfigBytes {
		return "", false
	}
	section := ""
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") {
			continue
		}
		if strings.HasPrefix(line, "[") {
			section = gitConfigSection(line)
			continue
		}
		if section != "remote."+localRepoOriginLabel {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok || !strings.EqualFold(strings.TrimSpace(key), "url") {
			continue
		}
		if origin := gitConfigValue(value); origin != "" {
			return origin, true
		}
	}
	return "", false
}

func gitConfigSection(line string) string {
	end := strings.IndexByte(line, ']')
	if !strings.HasPrefix(line, "[") || end < 0 {
		return ""
	}
	fields := strings.Fields(strings.TrimSpace(line[1:end]))
	if len(fields) >= 2 && strings.EqualFold(fields[0], "remote") {
		return "remote." + strings.ToLower(strings.Trim(fields[1], `"'`))
	}
	return strings.ToLower(strings.Join(fields, "."))
}

func gitConfigValue(raw string) string {
	raw = strings.TrimSpace(raw)
	if strings.HasPrefix(raw, `"`) {
		if value, err := strconv.Unquote(raw); err == nil {
			return value
		}
		if end := strings.LastIndexByte(raw, '"'); end > 0 {
			if value, err := strconv.Unquote(raw[:end+1]); err == nil {
				return value
			}
		}
	}
	if i := strings.IndexAny(raw, "#;"); i > 0 && (raw[i-1] == ' ' || raw[i-1] == '\t') {
		raw = raw[:i]
	}
	return strings.TrimSpace(raw)
}

// normalizeGitHubRemote accepts the three remote formats GitHub itself
// prints. Credentials, ports, extra path segments, and non-GitHub hosts fail.
func normalizeGitHubRemote(raw string) (string, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", false
	}
	lower := strings.ToLower(raw)
	var remotePath string
	switch {
	case strings.HasPrefix(lower, "https://"):
		u, err := url.Parse(raw)
		if err != nil || u.User != nil || u.Port() != "" || !strings.EqualFold(u.Hostname(), "github.com") || u.RawQuery != "" || u.Fragment != "" {
			return "", false
		}
		remotePath = u.Path
	case strings.HasPrefix(lower, "ssh://"):
		u, err := url.Parse(raw)
		if err != nil || !strings.EqualFold(u.Hostname(), "github.com") || u.Port() != "" || u.RawQuery != "" || u.Fragment != "" {
			return "", false
		}
		if u.User != nil && (u.User.Username() != "git" || u.User.String() != "git") {
			return "", false
		}
		remotePath = u.Path
	case strings.HasPrefix(lower, "git@github.com:"):
		remotePath = raw[len("git@github.com:"):]
	default:
		return "", false
	}
	remotePath = strings.TrimPrefix(remotePath, "/")
	parts := strings.Split(remotePath, "/")
	if len(parts) != 2 {
		return "", false
	}
	owner, name := parts[0], parts[1]
	if len(name) > len(".git") && strings.EqualFold(name[len(name)-len(".git"):], ".git") {
		name = name[:len(name)-len(".git")]
	}
	if !validRepoSegment(owner) || !validRepoSegment(name) {
		return "", false
	}
	return owner + "/" + name, true
}

// InspectLocalRepos reads git status for every bound visible project. It never
// writes to the repositories and never fetches from a remote.
func (s *Service) InspectLocalRepos(ctx context.Context) ([]LocalRepoStatus, error) {
	s.mu.Lock()
	if s.isolatedPreview {
		s.mu.Unlock()
		return []LocalRepoStatus{}, nil
	}
	if s.state == nil {
		s.mu.Unlock()
		return nil, errors.New("工作区还没有加载完成")
	}
	projects := make([]*Project, 0, len(s.state.Projects))
	for _, p := range s.state.visibleProjects() {
		if p != nil && p.LocalPath != "" {
			projects = append(projects, p)
		}
	}
	run := s.statusFn
	s.mu.Unlock()
	if len(projects) == 0 {
		return []LocalRepoStatus{}, nil
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if run == nil {
		run = runGitStatus
	}
	results := make([]LocalRepoStatus, len(projects))
	now := time.Now()
	var wg sync.WaitGroup
	var mu sync.Mutex
	next := 0
	for range min(localInspectWorkers, len(projects)) {
		wg.Go(func() {
			for {
				mu.Lock()
				if ctx.Err() != nil || next >= len(projects) {
					mu.Unlock()
					return
				}
				i := next
				next++
				mu.Unlock()
				results[i] = inspectLocalRepo(ctx, projects[i], now, run)
			}
		})
	}
	wg.Wait()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return results, nil
}

func inspectLocalRepo(ctx context.Context, p *Project, now time.Time, run gitStatusRunner) LocalRepoStatus {
	dir := normalizeLocalPath(p.LocalPath)
	status := LocalRepoStatus{ProjectID: p.ID, Path: dir, CheckedAt: now}
	info, err := os.Stat(dir)
	if err != nil {
		status.Error = "本地目录不存在或无法访问"
		return status
	}
	if !info.IsDir() {
		status.Error = "本地路径不是目录"
		return status
	}
	status.Exists = true
	if gitInfo, err := os.Stat(filepath.Join(dir, ".git")); err != nil || gitInfo == nil {
		return status
	}
	status.IsGit = true
	ctx, cancel := context.WithTimeout(ctx, localStatusTimeout)
	defer cancel()
	output, err := run(ctx, dir)
	if err != nil {
		status.Error = "无法读取本地 Git 状态"
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded) {
			status.Error = "读取本地 Git 状态超时"
		}
		return status
	}
	parsePorcelainV2(&status, output)
	return status
}

func runGitStatus(ctx context.Context, dir string) (string, error) {
	return platformGitStatus(ctx, dir)
}

func parsePorcelainV2(status *LocalRepoStatus, output string) {
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimSuffix(line, "\r")
		switch {
		case strings.HasPrefix(line, "# branch.oid "):
			if oid := strings.TrimPrefix(line, "# branch.oid "); oid != "" && oid != "(initial)" {
				status.HeadSHA = oid
			}
		case strings.HasPrefix(line, "# branch.head "):
			head := strings.TrimPrefix(line, "# branch.head ")
			if head == "(detached)" {
				status.Detached = true
				status.Branch = ""
			} else if head != "" {
				status.Branch = head
			}
		case strings.HasPrefix(line, "# branch.upstream "):
			status.HasUpstream = strings.TrimSpace(strings.TrimPrefix(line, "# branch.upstream ")) != ""
		case strings.HasPrefix(line, "# branch.ab "):
			for _, field := range strings.Fields(strings.TrimPrefix(line, "# branch.ab ")) {
				if value, ok := strings.CutPrefix(field, "+"); ok {
					if ahead, err := strconv.Atoi(value); err == nil && ahead >= 0 {
						status.Ahead = ahead
					}
				}
				if value, ok := strings.CutPrefix(field, "-"); ok {
					if behind, err := strconv.Atoi(value); err == nil && behind >= 0 {
						status.Behind = behind
					}
				}
			}
		case strings.HasPrefix(line, "1 "), strings.HasPrefix(line, "2 "), strings.HasPrefix(line, "u "):
			fields := strings.Fields(line)
			if len(fields) < 2 || len(fields[1]) != 2 {
				continue
			}
			if fields[1][0] != '.' {
				status.Staged++
			}
			if fields[1][1] != '.' {
				status.Unstaged++
			}
		case strings.HasPrefix(line, "? "):
			status.Untracked++
		}
	}
	status.Dirty = status.Staged+status.Unstaged+status.Untracked > 0
}

// OpenLocalTarget launches one of a fixed set of local programs for the
// committed path of this project. The renderer cannot supply a path.
func (s *Service) OpenLocalTarget(projectID int64, target string) error {
	switch target {
	case "folder", "terminal", "editor":
	default:
		return errors.New("不支持的打开方式")
	}
	s.mu.Lock()
	if s.isolatedPreview {
		s.mu.Unlock()
		return errors.New("离线预览不支持打开本地目录")
	}
	if s.state == nil {
		s.mu.Unlock()
		return errors.New("工作区还没有加载完成")
	}
	p := s.findLocked(projectID)
	if p == nil {
		s.mu.Unlock()
		return errors.New("找不到这个项目")
	}
	// Unknown persisted values were already sanitized on load; normalize once
	// more so a hand-built state can never launch the wrong program.
	preferredEditor, preferredTerminal := s.state.Settings.normalizedLocalTools()
	localPath := normalizeLocalPath(p.LocalPath)
	s.mu.Unlock()
	if localPath == "" {
		return errors.New("此项目还没有绑定本地仓库")
	}
	info, err := os.Stat(localPath)
	if err != nil || !info.IsDir() {
		return errors.New("本地仓库目录不存在或无法访问")
	}
	if open := s.openLocalFn; open != nil {
		return open(target, localPath)
	}
	launch := s.launchLocalFn
	if launch == nil {
		launch = openLocalTarget
	}
	return launch(target, localPath, preferredEditor, preferredTerminal)
}
