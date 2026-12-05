package deck

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	pathpkg "path"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf16"
	"unicode/utf8"

	"golang.org/x/text/encoding/simplifiedchinese"
)

const (
	githubAPI     = "https://api.github.com"
	githubJSON    = "application/vnd.github+json"
	githubRaw     = "application/vnd.github.raw"
	maxGitHubBody = 6 << 20
)

type githubClient struct {
	http    *http.Client
	token   string
	retry   *githubRetry // REST only; future Search uses a separate controller
	etags   *etagRound
	workers int
}

func newGitHubClient(token string) *githubClient {
	return &githubClient{
		http:  &http.Client{Timeout: 25 * time.Second, CheckRedirect: checkGitHubRedirect, Transport: githubTransport()},
		token: token,
	}
}

// General API redirects are not proof that a response belongs to the original
// repository. Raw README downloads are the one exception: restrict the target
// to GitHub's raw host and the same owner/repo and never send credentials there.
func checkGitHubRedirect(req *http.Request, via []*http.Request) error {
	if len(via) != 1 || via[0].Header.Get("Accept") != githubRaw || req.URL.Scheme != "https" || req.URL.Host != "raw.githubusercontent.com" || req.URL.User != nil {
		return http.ErrUseLastResponse
	}
	path := via[0].URL.Path
	prefix := strings.TrimSuffix(strings.TrimPrefix(path, "/repos"), "/readme") + "/"
	if !strings.HasPrefix(path, "/repos/") || !strings.HasSuffix(path, "/readme") || !strings.HasPrefix(strings.ToLower(req.URL.Path), strings.ToLower(prefix)) || pathpkg.Clean(req.URL.Path) != req.URL.Path || len(req.URL.Path) <= len(prefix) {
		return http.ErrUseLastResponse
	}
	req.Header.Del("Authorization")
	req.Header.Del("If-None-Match")
	return nil
}

type ghUser struct {
	ID                int64  `json:"id"`
	Login             string `json:"login"`
	Name              string `json:"name"`
	Bio               string `json:"bio"`
	AvatarURL         string `json:"avatar_url"`
	PublicRepos       int    `json:"public_repos"`
	TotalPrivateRepos *int   `json:"total_private_repos"`
	OwnedPrivateRepos *int   `json:"owned_private_repos"`
	hasRepoScope      bool   `json:"-"`
}

func (u ghUser) privateRepoCount() (int, bool) {
	if u.TotalPrivateRepos != nil && *u.TotalPrivateRepos >= 0 {
		return *u.TotalPrivateRepos, true
	}
	if u.OwnedPrivateRepos != nil && *u.OwnedPrivateRepos >= 0 {
		return *u.OwnedPrivateRepos, true
	}
	return 0, false
}

func hasRepoScope(oauthScopes string) bool {
	for scope := range strings.SplitSeq(oauthScopes, ",") {
		if strings.EqualFold(strings.TrimSpace(scope), "repo") {
			return true
		}
	}
	return false
}

type ghLicense struct {
	SPDXID string `json:"spdx_id"`
}

type ghRepo struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	FullName string `json:"full_name"`
	Owner    *struct {
		ID int64 `json:"id"`
	} `json:"owner,omitempty"`
	Description   string     `json:"description"`
	HTMLURL       string     `json:"html_url"`
	Homepage      string     `json:"homepage"`
	Language      string     `json:"language"`
	Topics        []string   `json:"topics"`
	Stars         int        `json:"stargazers_count"`
	Forks         int        `json:"forks_count"`
	OpenIssues    int        `json:"open_issues_count"`
	SizeKB        int        `json:"size"`
	License       *ghLicense `json:"license"`
	DefaultBranch string     `json:"default_branch"`
	Private       bool       `json:"private"`
	Fork          bool       `json:"fork"`
	Archived      bool       `json:"archived"`
	CreatedAt     time.Time  `json:"created_at"`
	UpdatedAt     time.Time  `json:"updated_at"`
	PushedAt      time.Time  `json:"pushed_at"`
}

type ghCommit struct {
	SHA    string `json:"sha"`
	HTML   string `json:"html_url"`
	Commit struct {
		Message string `json:"message"`
		Author  struct {
			Name string    `json:"name"`
			Date time.Time `json:"date"`
		} `json:"author"`
	} `json:"commit"`
	Author *struct {
		Login string `json:"login"`
	} `json:"author"`
}

type ghRelease struct {
	Tag         string    `json:"tag_name"`
	Name        string    `json:"name"`
	HTML        string    `json:"html_url"`
	PublishedAt time.Time `json:"published_at"`
	Draft       bool      `json:"draft"`
}

func (c *githubClient) request(ctx context.Context, path, accept string) (FetchResult[[]byte], http.Header) {
	return c.requestWithETag(ctx, path, accept, "")
}

func (c *githubClient) requestWithETag(ctx context.Context, path, accept, etag string) (FetchResult[[]byte], http.Header) {
	attempt := func() (FetchResult[[]byte], http.Header, bool) { return c.requestAttempt(ctx, path, accept, etag) }
	if c.retry != nil {
		return c.retry.runWithLimit(ctx, githubRetryAttempts, attempt)
	}
	return c.requestOnce(ctx, path, accept, etag)
}

func (c *githubClient) requestOnce(ctx context.Context, path, accept, etag string) (FetchResult[[]byte], http.Header) {
	result, headers, _ := c.requestAttempt(ctx, path, accept, etag)
	return result, headers
}

func (c *githubClient) requestAttempt(ctx context.Context, path, accept, etag string) (FetchResult[[]byte], http.Header, bool) {
	if ctx.Err() != nil {
		return FetchResult[[]byte]{Meta: classifyHTTP(0, nil, time.Now())}, nil, false
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, githubAPI+path, nil)
	if err != nil {
		return FetchResult[[]byte]{Meta: classifyHTTP(0, nil, time.Now())}, nil, false
	}
	req.Header.Set("Accept", accept)
	req.Header.Set("X-GitHub-Api-Version", githubAPIVersion)
	req.Header.Set("User-Agent", "VibeDeck/1.0")
	if etag != "" {
		req.Header.Set("If-None-Match", etag)
	}
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return FetchResult[[]byte]{Meta: classifyHTTP(0, nil, time.Now())}, nil, false
	}
	defer resp.Body.Close()
	result := FetchResult[[]byte]{Meta: classifyHTTP(resp.StatusCode, resp.Header, time.Now())}
	result.Meta.Redirected = resp.Request != nil && resp.Request.Response != nil
	if c.token != "" && strings.Contains(strings.ToLower(result.Meta.RequestID), strings.ToLower(c.token)) {
		result.Meta.RequestID = ""
	}
	if result.Meta.Status != FetchOK {
		return result, resp.Header, false
	}

	var body []byte
	length := resp.ContentLength
	if resp.Uncompressed {
		length = -1 // A wire length cannot bound or verify the decoded body.
	}
	if length <= maxGitHubBody {
		body, err = io.ReadAll(io.LimitReader(resp.Body, maxGitHubBody+1))
	}
	if length > maxGitHubBody || len(body) > maxGitHubBody {
		result.Meta.Status, result.Meta.Message = FetchTransientError, "GitHub 响应超出大小限制。"
		return result, resp.Header, false
	}
	if err == nil && length > int64(len(body)) {
		err = io.ErrUnexpectedEOF
	}
	if err != nil {
		result.Meta.Status, result.Meta.Message = FetchTransientError, "GitHub 响应读取失败或不完整。"
		var opErr *net.OpError
		interrupted := errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, context.DeadlineExceeded) || errors.As(err, &opErr)
		return result, resp.Header, interrupted
	}
	result.Value = body
	return result, resp.Header, false
}

func requestJSON[T any](ctx context.Context, c *githubClient, path string, valid func(T) bool, scopes ...etagScope) (FetchResult[T], http.Header) {
	var scope etagScope
	if len(scopes) > 0 {
		scope = scopes[0]
	}
	parsed := func(b []byte) (*T, bool) {
		var v *T // A literal null must not overwrite stored data with zero values.
		if err := json.Unmarshal(b, &v); err != nil || v == nil || !valid(*v) {
			return nil, false
		}
		return v, true
	}
	body, headers := c.fetchRepresentation(ctx, path, githubJSON, scope, func(b []byte) bool { _, ok := parsed(b); return ok })
	result := FetchResult[T]{Meta: body.Meta}
	if body.Meta.hasRepresentation() {
		if value, ok := parsed(body.Value); ok {
			result.Value = *value
		} else {
			result.Meta.Status, result.Meta.Message = FetchTransientError, "GitHub 返回格式无效或数据不完整。"
			result.Meta.CacheVerified = false
		}
	}
	return result, headers
}

func (c *githubClient) fetchUserWithWarning(ctx context.Context, username string) (FetchResult[ghUser], string) {
	path := "/user"
	if c.token == "" {
		if username == "" {
			return FetchResult[ghUser]{Meta: FetchMeta{Status: FetchUnavailable, Message: "请先填写 GitHub 用户名，或者保存一个 Token。"}}, ""
		}
		path = "/users/" + url.PathEscape(username)
	}
	return requestUserWithWarning(ctx, c, path)
}

func requestUserWithWarning(ctx context.Context, c *githubClient, path string) (FetchResult[ghUser], string) {
	user, headers := requestJSON(ctx, c, path, func(user ghUser) bool {
		return validGitHubLogin(user.Login)
	})
	scopes := headers.Get("X-OAuth-Scopes")
	user.Value.hasRepoScope = hasRepoScope(scopes)
	return user, tokenPermissionWarning(c.token, scopes)
}

// probePrivateRepoCount performs a lightweight, non-fatal fallback query when
// /user omits total_private_repos (for example gh CLI OAuth tokens with repo
// scope but without read:user). Errors never fail TestConnection.
func (c *githubClient) probePrivateRepoCount(ctx context.Context) (count int, known bool, hasAccess bool) {
	if c.token == "" {
		return 0, false, false
	}
	type privateRepoProbe struct {
		ID      int64 `json:"id"`
		Private bool  `json:"private"`
	}
	const perPage = 100
	batch, headers := requestJSON(ctx, c, fmt.Sprintf("/user/repos?visibility=private&affiliation=owner&per_page=%d", perPage), func(repos []privateRepoProbe) bool {
		if len(repos) > perPage {
			return false
		}
		for _, repo := range repos {
			if repo.ID <= 0 {
				return false
			}
		}
		return true
	})
	if batch.Meta.Status != FetchOK {
		return 0, false, false
	}
	privCount := 0
	for _, repo := range batch.Value {
		if repo.Private {
			privCount++
		}
	}
	next, explicit, err := githubNextPage(headers, 1)
	if err != nil {
		return privCount, false, privCount > 0
	}
	if !next {
		if explicit || len(batch.Value) < perPage {
			return privCount, true, privCount > 0
		}
		return privCount, false, privCount > 0
	}
	return privCount, false, true
}

func validRepo(repo ghRepo) bool {
	if repo.ID <= 0 || repo.Name == "" {
		return false
	}
	owner, name, ok := strings.Cut(repo.FullName, "/")
	return ok && validRepoSegment(owner) && validRepoSegment(name) && strings.EqualFold(name, repo.Name)
}

func validRepoSegment(s string) bool {
	if s == "" || s == "." || s == ".." {
		return false
	}
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_' || r == '.') {
			return false
		}
	}
	return true
}

type repoList struct {
	login        string
	user         FetchResult[ghUser]
	tokenWarning string
	repos        []ghRepo // before the local fork filter
	meta         map[int64]FetchMeta
	overlap      bool // duplicate IDs indicate possible reordering during pagination
}

func (c *githubClient) listRepos(ctx context.Context, username string, includeOrgRepos bool) (repoList, error) {
	const perPage, pageLimit = 100, 10
	out := repoList{login: username, meta: make(map[int64]FetchMeta)}
	var endpoint string
	if c.token != "" {
		affiliation := "owner"
		if includeOrgRepos {
			affiliation += ",collaborator,organization_member"
		}
		endpoint = "/user/repos?affiliation=" + affiliation + "&sort=pushed"
	} else {
		endpoint = "/users/" + url.PathEscape(username) + "/repos?type=owner&sort=pushed"
	}
	seen := make(map[int64]string)
	for page := 1; page <= pageLimit; page++ {
		if err := context.Cause(ctx); err != nil {
			return repoList{}, err
		}
		path := fmt.Sprintf("%s&per_page=%d&page=%d", endpoint, perPage, page)
		batch, headers := requestJSON(ctx, c, path, func(repos []ghRepo) bool {
			if len(repos) > perPage {
				return false
			}
			for _, repo := range repos {
				if !validRepo(repo) {
					return false
				}
			}
			return true
		}, etagScope{endpoint: "list"})
		if err := batch.Meta.Err(); err != nil {
			return repoList{}, err
		}
		for _, repo := range batch.Value {
			if prev, exists := seen[repo.ID]; exists {
				if prev != repo.FullName {
					return repoList{}, fmt.Errorf("GitHub 仓库清单在分页过程中发生变化，原有项目已保留。")
				}
				out.overlap = true
				continue
			}
			seen[repo.ID] = repo.FullName
			out.meta[repo.ID] = batch.Meta
			out.repos = append(out.repos, repo)
		}
		next, explicit, err := githubNextPage(headers, page)
		if err != nil {
			return repoList{}, err
		}
		if !next && (explicit || len(batch.Value) < perPage) {
			return out, nil
		}
	}
	return repoList{}, fmt.Errorf("GitHub 仓库列表结果截断（上限为 %d 页、%d 个仓库），原有项目已保留。", pageLimit, perPage*pageLimit)
}

// Inspect GitHub's Link relations, but construct page URLs ourselves rather
// than sending credentials to a server-provided URL. Malformed links fail closed.
func githubNextPage(headers http.Header, current int) (next, explicit bool, err error) {
	invalid := fmt.Errorf("GitHub 分页信息不完整，原有项目已保留。")
	for _, line := range headers.Values("Link") {
		for {
			line = strings.TrimSpace(line)
			end := strings.IndexByte(line, '>')
			if end <= 1 || line[0] != '<' {
				return false, false, invalid
			}
			target, err := url.Parse(line[1:end])
			if err != nil {
				return false, false, invalid
			}
			params, rest, more := strings.Cut(line[end+1:], ",")
			param, ok := strings.CutPrefix(strings.TrimSpace(params), ";")
			name, rel, valid := strings.Cut(strings.TrimSpace(param), "=")
			if !ok || !valid || !strings.EqualFold(strings.TrimSpace(name), "rel") {
				return false, false, invalid
			}
			rel = strings.TrimSpace(rel)
			query, err := url.ParseQuery(target.RawQuery)
			if err != nil || len(query["page"]) > 1 {
				return false, false, invalid
			}
			page, err := strconv.Atoi(query.Get("page"))
			if !query.Has("page") && (rel == `"first"` || rel == "first" || rel == `"prev"` || rel == "prev") {
				page, err = 1, nil // The API may omit the default page number.
			}
			if err != nil || page < 1 {
				return false, false, invalid
			}
			switch rel {
			case `"next"`, "next":
				if page != current+1 {
					return false, false, invalid
				}
				next = true
			case `"last"`, "last":
				if page < current {
					return false, false, invalid
				}
				next = next || page > current
			case `"first"`, "first", `"prev"`, "prev":
				if page >= current {
					return false, false, invalid
				}
			default:
				return false, false, invalid
			}
			explicit = true
			if !more {
				break
			}
			line = rest
		}
	}
	return next, explicit, nil
}

type commitHistory struct {
	commits  []Commit
	activity []int
}

type ghForkParent struct {
	FullName      string `json:"full_name"`
	DefaultBranch string `json:"default_branch"`
	HTMLURL       string `json:"html_url"`
}

type ghForkMetadata struct {
	ID       int64        `json:"id"`
	FullName string       `json:"full_name"`
	Parent   ghForkParent `json:"parent"`
}

type ghForkComparison struct {
	AheadBy  *int   `json:"ahead_by"`
	BehindBy *int   `json:"behind_by"`
	Status   string `json:"status"`
	HTMLURL  string `json:"html_url"`
}

func (comparison ghForkComparison) valid() bool {
	if comparison.AheadBy == nil || comparison.BehindBy == nil || *comparison.AheadBy < 0 || *comparison.BehindBy < 0 {
		return false
	}
	ahead, behind := *comparison.AheadBy, *comparison.BehindBy
	switch comparison.Status {
	case "identical":
		return ahead == 0 && behind == 0
	case "ahead":
		return ahead > 0 && behind == 0
	case "behind":
		return ahead == 0 && behind > 0
	case "diverged":
		return ahead > 0 && behind > 0
	}
	return false
}

type repoDetail struct {
	upstream   *ForkUpstream
	readme     FetchResult[string]
	languages  FetchResult[map[string]int64]
	history    FetchResult[commitHistory]
	releases   FetchResult[[]Release]
	moved      FetchResult[ghRepo]
	redirected bool // detail results may refer to different refs; do not apply them
}

// The Contents API returns at most 1000 entries and silently truncates larger
// directories. A strict absence proof must never treat a capped listing as
// complete.
const maxContentsEntries = 1000

type ghContentEntry struct {
	Name string `json:"name"`
	Type string `json:"type"`
}

// probeReadmeAbsent upgrades an ambiguous /readme 404 only when the repository
// is proven readable and every checked root listing is a complete, valid JSON
// array with no possible README. Any doubt keeps the original conservative
// 404 so old content and the project-detail notice survive.
func (c *githubClient) probeReadmeAbsent(ctx context.Context, abortUnauthorized context.CancelCauseFunc, repo ghRepo, detail *repoDetail, now time.Time) {
	if detail == nil || detail.readme.Meta.HTTPStatus != http.StatusNotFound || repo.DefaultBranch == "" {
		return
	}
	if !detail.history.Meta.hasRepresentation() && !detail.languages.Meta.hasRepresentation() {
		return
	}
	base := "/repos/" + repo.FullName + "/contents"
	ref := url.QueryEscape(repo.DefaultBranch)
	pending := []string{""}
	checked := 0
	for len(pending) > 0 {
		if ctx.Err() != nil {
			return
		}
		dir := pending[0]
		pending = pending[1:]
		checked++
		if checked > 3 { // root plus .github and docs only
			return
		}
		path := base
		if dir != "" {
			path += "/" + url.PathEscape(dir)
		}
		entries, ok := c.fetchContentsEntries(ctx, path+"?ref="+ref, abortUnauthorized)
		if !ok {
			return
		}
		candidate, subdirs := readmeCandidates(entries)
		if candidate {
			return
		}
		pending = append(pending, subdirs...)
	}
	if ctx.Err() != nil {
		return
	}
	detail.readme = FetchResult[string]{Meta: FetchMeta{
		Status: FetchAbsentConfirmed, HTTPStatus: http.StatusOK, FetchedAt: now,
	}}
}

// fetchContentsEntries accepts only a complete, well-formed top-level array.
// Unknown entry types stay valid: a name that could be a README must still
// keep the conservative result.
func (c *githubClient) fetchContentsEntries(ctx context.Context, path string, abortUnauthorized context.CancelCauseFunc) ([]ghContentEntry, bool) {
	result, _ := c.request(ctx, path, githubJSON)
	if result.Meta.Status == FetchUnauthorized && abortUnauthorized != nil {
		abortUnauthorized(result.Meta.Err())
		return nil, false
	}
	if result.Meta.Status != FetchOK {
		return nil, false
	}
	var entries []ghContentEntry
	if err := json.Unmarshal(result.Value, &entries); err != nil || entries == nil || len(entries) >= maxContentsEntries {
		return nil, false
	}
	for _, entry := range entries {
		if entry.Name == "" || !utf8.ValidString(entry.Name) {
			return nil, false
		}
	}
	return entries, true
}

func readmeCandidates(entries []ghContentEntry) (candidate bool, subdirs []string) {
	for _, entry := range entries {
		lower := strings.ToLower(entry.Name)
		if lower == "readme" || strings.HasPrefix(lower, "readme.") {
			return true, nil
		}
		if entry.Type == "dir" && (lower == ".github" || lower == "docs") {
			subdirs = append(subdirs, entry.Name)
		}
	}
	return false, subdirs
}

func (c *githubClient) fetchForkUpstream(ctx context.Context, repo ghRepo, now time.Time) *ForkUpstream {
	owner, name, ok := strings.Cut(repo.FullName, "/")
	if !ok || !validRepoSegment(owner) || !validRepoSegment(name) {
		return nil
	}
	base := "/repos/" + url.PathEscape(owner) + "/" + url.PathEscape(name)
	metadata, _ := requestJSON(ctx, c, base, func(m ghForkMetadata) bool {
		parentOwner, parentName, ok := strings.Cut(m.Parent.FullName, "/")
		return ok && validRepoSegment(parentOwner) && validRepoSegment(parentName) && validReadmeBranch(m.Parent.DefaultBranch) &&
			(m.ID == 0 || m.ID == repo.ID) && (m.FullName == "" || strings.EqualFold(m.FullName, repo.FullName))
	}, etagScope{endpoint: "fork-parent", repoID: repo.ID})
	if !metadata.Meta.hasRepresentation() || !validReadmeBranch(repo.DefaultBranch) {
		return nil
	}
	parent := metadata.Value.Parent
	parentOwner, _, _ := strings.Cut(parent.FullName, "/")
	compare := url.PathEscape(parentOwner) + ":" + url.PathEscape(parent.DefaultBranch) + "..." + url.PathEscape(repo.DefaultBranch)
	result, _ := requestJSON(ctx, c, base+"/compare/"+compare, ghForkComparison.valid,
		etagScope{endpoint: "fork-compare", repoID: repo.ID, branch: parent.FullName})
	if !result.Meta.hasRepresentation() {
		return nil
	}
	parentURL := gitHubWebURL(parent.HTMLURL)
	if parentURL == "" {
		parentURL = "https://github.com/" + parent.FullName
	}
	compareURL := gitHubWebURL(result.Value.HTMLURL)
	if compareURL == "" {
		compareURL = "https://github.com/" + repo.FullName + "/compare/" + compare
	}
	return &ForkUpstream{
		ParentFullName: parent.FullName, ParentBranch: parent.DefaultBranch, ParentURL: parentURL,
		AheadBy: *result.Value.AheadBy, BehindBy: *result.Value.BehindBy, Status: result.Value.Status,
		CompareURL: compareURL, Quality: QualityConfirmed, CheckedAt: now.UTC(),
	}
}

func gitHubWebURL(raw string) string {
	if u, ok := parseWebURL(raw); ok && u.Scheme == "https" && strings.EqualFold(u.Host, "github.com") {
		return u.String()
	}
	return ""
}

func (c *githubClient) fetchDetail(ctx context.Context, abortUnauthorized context.CancelCauseFunc, repo ghRepo, now time.Time) repoDetail {
	var detail repoDetail
	base := "/repos/" + repo.FullName
	var redirect FetchMeta
	proceed := func(meta FetchMeta) bool {
		if meta.Status == FetchUnauthorized {
			abortUnauthorized(meta.Err())
		}
		if (meta.HTTPStatus == http.StatusMovedPermanently || meta.HTTPStatus == http.StatusFound) && redirect.HTTPStatus == 0 {
			redirect = meta
		}
		return ctx.Err() == nil
	}
	scope := func(endpoint string) etagScope {
		return etagScope{endpoint: endpoint, repoID: repo.ID, branch: repo.DefaultBranch}
	}
	readme, _ := c.fetchRepresentation(ctx, base+"/readme", githubRaw, scope("readme"), func([]byte) bool { return true })
	detail.readme = mapFetch(readme, decodeText)
	if !proceed(readme.Meta) {
		return detail
	}
	languages, _ := requestJSON(ctx, c, base+"/languages", func(m map[string]*int64) bool {
		for lang, size := range m {
			if lang == "" || size == nil || *size < 0 {
				return false
			}
		}
		return true
	}, scope("languages"))
	detail.languages = mapFetch(languages, func(m map[string]*int64) map[string]int64 {
		out := make(map[string]int64, len(m))
		for lang, size := range m {
			out[lang] = *size
		}
		return out
	})
	if !proceed(languages.Meta) {
		return detail
	}
	commits, _ := requestJSON(ctx, c, base+"/commits?per_page=100", func(items []ghCommit) bool {
		for _, item := range items {
			if item.SHA == "" {
				return false
			}
		}
		return true
	}, scope("commits"))
	detail.history = mapFetch(commits, func(items []ghCommit) commitHistory {
		out := make([]Commit, 0, len(items))
		for _, item := range items {
			author := item.Commit.Author.Name
			if item.Author != nil && item.Author.Login != "" {
				author = item.Author.Login
			}
			message := strings.TrimSpace(strings.SplitN(item.Commit.Message, "\n", 2)[0])
			out = append(out, Commit{SHA: item.SHA, Message: message, Author: author, Date: item.Commit.Author.Date, URL: item.HTML})
		}
		activity := weeklyActivity(out, now)
		return commitHistory{commits: out[:min(len(out), 30)], activity: activity}
	})
	if !proceed(commits.Meta) {
		return detail
	}
	releases, _ := requestJSON(ctx, c, base+"/releases?per_page=5", func(items []ghRelease) bool {
		for _, item := range items {
			if !item.Draft && item.Tag == "" {
				return false
			}
		}
		return true
	}, scope("releases"))
	detail.releases = mapFetch(releases, func(items []ghRelease) []Release {
		out := make([]Release, 0, len(items))
		for _, item := range items {
			if item.Draft {
				continue
			}
			name := item.Name
			if name == "" {
				name = item.Tag
			}
			out = append(out, Release{Tag: item.Tag, Name: name, PublishedAt: item.PublishedAt, URL: item.HTML})
		}
		return out
	})
	if !proceed(releases.Meta) {
		return detail
	}
	if redirect.HTTPStatus == 0 {
		c.probeReadmeAbsent(ctx, abortUnauthorized, repo, &detail, now)
		if repo.Fork && ctx.Err() == nil {
			detail.upstream = c.fetchForkUpstream(ctx, repo, now)
		}
		return detail
	}

	if c.etags != nil {
		c.etags.dropRepo(repo.ID)
	}
	// Never follow the unverified redirect. Use GitHub's stable ID resource
	// and require a final 200 with the same ID before updating metadata only.
	metadata, _ := requestJSON(ctx, c, fmt.Sprintf("/repositories/%d", repo.ID), validRepo)
	if !proceed(metadata.Meta) {
		return detail
	}
	if metadata.Meta.Status == FetchOK {
		if metadata.Value.ID == repo.ID {
			metadata.Meta.Status = FetchMoved
			metadata.Meta.Location = redirect.Location
		} else {
			metadata.Meta.Status, metadata.Meta.Message = FetchUnavailable, "GitHub 返回的仓库 ID 与原记录不一致。"
		}
	}
	detail.moved, detail.redirected = metadata, true
	return detail
}

// decodeText turns a README's bytes into UTF-8. GitHub serves a README as it
// was committed, so older Chinese projects are often GBK, and files saved
// from Windows tools sometimes carry a UTF-16 BOM. Markdown cannot read
// either, and mojibake would bury the content the desk exists to show.
func decodeText(raw []byte) string {
	if len(raw) >= 2 {
		switch {
		case raw[0] == 0xff && raw[1] == 0xfe:
			return decodeUTF16Text(raw[2:], false)
		case raw[0] == 0xfe && raw[1] == 0xff:
			return decodeUTF16Text(raw[2:], true)
		}
	}
	raw = bytes.TrimPrefix(raw, []byte{0xef, 0xbb, 0xbf})
	if utf8.Valid(raw) {
		return strings.ReplaceAll(string(raw), "\r\n", "\n")
	}
	if decoded, err := simplifiedchinese.GBK.NewDecoder().Bytes(raw); err == nil && utf8.Valid(decoded) {
		return strings.ReplaceAll(string(decoded), "\r\n", "\n")
	}
	return strings.ReplaceAll(strings.ToValidUTF8(string(raw), "�"), "\r\n", "\n")
}

func decodeUTF16Text(raw []byte, bigEndian bool) string {
	units := make([]uint16, 0, len(raw)/2)
	for i := 0; i+1 < len(raw); i += 2 {
		if bigEndian {
			units = append(units, uint16(raw[i])<<8|uint16(raw[i+1]))
		} else {
			units = append(units, uint16(raw[i])|uint16(raw[i+1])<<8)
		}
	}
	return strings.ReplaceAll(string(utf16.Decode(units)), "\r\n", "\n")
}

// weeklyActivity counts commits into the last 12 weeks, oldest first. Weeks
// start on Monday in now's location, matching the local rhythm chart. The
// final bucket is the current, still unfinished week.
func weeklyActivity(commits []Commit, now time.Time) []int {
	start := startOfWeek(now)
	loc := start.Location()
	counts := make([]int, 12)
	for _, c := range commits {
		if c.Date.IsZero() || c.Date.After(now.Add(24*time.Hour)) {
			continue
		}
		week := startOfWeek(c.Date.In(loc))
		diff := weeksBetween(week, start)
		if diff < 0 || diff > 11 {
			continue
		}
		counts[11-diff]++
	}
	return counts
}

func startOfWeek(t time.Time) time.Time {
	day := (int(t.Weekday()) + 6) % 7
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, t.Location()).AddDate(0, 0, -day)
}

// weeksBetween compares calendar dates in UTC so a DST week of 167 or 169
// hours still counts as exactly one week rather than truncating to zero.
func weeksBetween(earlier, later time.Time) int {
	from := time.Date(earlier.Year(), earlier.Month(), earlier.Day(), 0, 0, 0, 0, time.UTC)
	to := time.Date(later.Year(), later.Month(), later.Day(), 0, 0, 0, 0, time.UTC)
	return int(to.Sub(from) / (7 * 24 * time.Hour))
}

// sync fetches the complete repository list before starting the detail workers.
func (c *githubClient) sync(ctx context.Context, username string, includeForks, includeOrgRepos bool, scope workspaceIdentity, progress func(done, total int, message string)) (repoList, map[int64]repoDetail, error) {
	user, warning, err := c.identify(ctx, username, scope, false)
	if err != nil {
		return repoList{}, nil, err
	}
	expandedScope := c.token != "" && includeOrgRepos
	list, err := c.listRepos(ctx, user.Value.Login, expandedScope)
	if err != nil {
		return repoList{}, nil, err
	}
	list.user, list.tokenWarning = user, warning
	for _, repo := range list.repos {
		if !repoMatchesListIdentity(repo, user.Value, expandedScope) {
			return repoList{}, nil, errGitHubIdentityMismatch
		}
	}
	ctx, abort := context.WithCancelCause(ctx)
	defer abort(nil)
	filtered := make([]ghRepo, 0, len(list.repos))
	for _, repo := range list.repos {
		if includeForks || !repo.Fork {
			filtered = append(filtered, repo)
		}
	}
	total := len(filtered)
	progress(0, total, fmt.Sprintf("找到 %d 个仓库，开始读取明细…", total))
	details := make([]repoDetail, total)
	var mu sync.Mutex // serializes index assignment and progress events, not network I/O
	next, done := 0, 0
	workers := c.workers
	if workers <= 0 {
		workers = 4
	}
	var wg sync.WaitGroup
	now := time.Now()
	for range min(total, workers, 16) {
		wg.Go(func() {
			for {
				mu.Lock()
				if ctx.Err() != nil || next == total {
					mu.Unlock()
					return
				}
				i := next
				next++
				mu.Unlock()
				repo := filtered[i]
				if ctx.Err() != nil {
					return
				}
				details[i] = c.fetchDetail(ctx, abort, repo, now)
				mu.Lock()
				if ctx.Err() == nil {
					done++
					progress(done, total, repo.Name)
				}
				mu.Unlock()
			}
		})
	}
	wg.Wait()
	if err := context.Cause(ctx); err != nil {
		return repoList{}, nil, err
	}
	result := make(map[int64]repoDetail, total)
	for i, repo := range filtered {
		result[repo.ID] = details[i]
	}
	return list, result, nil
}
