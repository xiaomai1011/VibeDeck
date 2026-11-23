package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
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
	http  *http.Client
	token string
}

func newGitHubClient(token string) *githubClient {
	return &githubClient{
		http:  &http.Client{Timeout: 25 * time.Second, CheckRedirect: checkGitHubRedirect},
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
	return nil
}

type ghUser struct {
	Login             string `json:"login"`
	Name              string `json:"name"`
	Bio               string `json:"bio"`
	AvatarURL         string `json:"avatar_url"`
	PublicRepos       int    `json:"public_repos"`
	TotalPrivateRepos int    `json:"total_private_repos"`
}

type ghLicense struct {
	SPDXID string `json:"spdx_id"`
}

type ghRepo struct {
	ID            int64      `json:"id"`
	Name          string     `json:"name"`
	FullName      string     `json:"full_name"`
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
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, githubAPI+path, nil)
	if err != nil {
		return FetchResult[[]byte]{Meta: classifyHTTP(0, nil, time.Now())}, nil
	}
	req.Header.Set("Accept", accept)
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	req.Header.Set("User-Agent", "VibeDeck/1.0")
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return FetchResult[[]byte]{Meta: classifyHTTP(0, nil, time.Now())}, nil
	}
	defer resp.Body.Close()
	result := FetchResult[[]byte]{Meta: classifyHTTP(resp.StatusCode, resp.Header, time.Now())}
	if c.token != "" && strings.Contains(strings.ToLower(result.Meta.RequestID), strings.ToLower(c.token)) {
		result.Meta.RequestID = ""
	}
	if result.Meta.Status == FetchOK {
		body, err := io.ReadAll(io.LimitReader(resp.Body, maxGitHubBody+1))
		if err != nil || len(body) > maxGitHubBody {
			result.Meta.Status, result.Meta.Message = FetchTransientError, "GitHub 响应不完整或超出大小限制。"
		} else {
			result.Value = body
		}
	}
	return result, resp.Header
}

func requestJSON[T any](ctx context.Context, c *githubClient, path string, valid func(T) bool) (FetchResult[T], http.Header) {
	body, headers := c.request(ctx, path, githubJSON)
	result := FetchResult[T]{Meta: body.Meta}
	if body.Meta.Status == FetchOK {
		var value *T // A literal null must not overwrite stored data with zero values.
		if err := json.Unmarshal(body.Value, &value); err != nil || value == nil || !valid(*value) {
			result.Meta.Status, result.Meta.Message = FetchTransientError, "GitHub 返回格式无效或数据不完整。"
		} else {
			result.Value = *value
		}
	}
	return result, headers
}

func (c *githubClient) fetchUser(ctx context.Context, username string) FetchResult[ghUser] {
	path := "/user"
	if c.token == "" {
		if username == "" {
			return FetchResult[ghUser]{Meta: FetchMeta{Status: FetchUnavailable, Message: "请先填写 GitHub 用户名，或者保存一个 Token。"}}
		}
		path = "/users/" + url.PathEscape(username)
	}
	user, _ := requestJSON(ctx, c, path, func(user ghUser) bool {
		return user.Login != "" && (c.token != "" || strings.EqualFold(user.Login, username))
	})
	return user
}

func (c *githubClient) getUser(ctx context.Context, username string) (ghUser, error) {
	user := c.fetchUser(ctx, username)
	return user.Value, user.Meta.Err()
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
	login   string
	user    FetchResult[ghUser]
	repos   []ghRepo // before the local fork filter
	overlap bool     // duplicate IDs indicate possible reordering during pagination
}

func (c *githubClient) listRepos(ctx context.Context, username string) (repoList, error) {
	const perPage, pageLimit = 100, 10
	out := repoList{login: username}
	var endpoint string
	if c.token != "" {
		out.user = c.fetchUser(ctx, username)
		if err := out.user.Meta.Err(); err != nil {
			return repoList{}, err
		}
		out.login = out.user.Value.Login
		if username != "" && !strings.EqualFold(out.login, username) {
			return repoList{}, fmt.Errorf("这个 Token 不属于设置中的 GitHub 用户。请换一个 Token，或修改用户名。")
		}
		endpoint = "/user/repos?affiliation=owner&sort=pushed"
	} else {
		if username == "" {
			return repoList{}, fmt.Errorf("请先在设置里填写 GitHub 用户名。")
		}
		endpoint = "/users/" + url.PathEscape(username) + "/repos?type=owner&sort=pushed"
	}
	seen := make(map[int64]string)
	for page := 1; page <= pageLimit; page++ {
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
		})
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
	return repoList{}, fmt.Errorf("GitHub 仓库列表结果截断（达到 %d 页上限），原有项目已保留。", pageLimit)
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

type repoDetail struct {
	readme     FetchResult[string]
	languages  FetchResult[map[string]int64]
	history    FetchResult[commitHistory]
	releases   FetchResult[[]Release]
	moved      FetchResult[ghRepo]
	redirected bool // detail results may refer to different refs; do not apply them
}

func (d repoDetail) warnings(id int64) []string {
	var warnings []string
	for _, field := range []struct {
		name string
		meta FetchMeta
	}{
		{"README", d.readme.Meta}, {"languages", d.languages.Meta}, {"commits", d.history.Meta}, {"releases", d.releases.Meta},
	} {
		if err := field.meta.Err(); err != nil {
			warnings = append(warnings, fmt.Sprintf("仓库 #%d %s (%s)：%s", id, field.name, field.meta.Status, err))
		}
	}
	if d.redirected {
		message := "仓库发生重定向，已保留旧内容。"
		if err := d.moved.Meta.Err(); err != nil {
			message = "未确认仓库重定向，已保留旧内容：" + err.Error()
		}
		warnings = append(warnings, fmt.Sprintf("仓库 #%d metadata：%s", id, message))
	}
	return warnings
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
	readme, _ := c.request(ctx, base+"/readme", githubRaw)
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
	})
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
	})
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
	})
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
	if !proceed(releases.Meta) || redirect.HTTPStatus == 0 {
		return detail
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
	if len(raw) >= 2 && raw[0] == 0xff && raw[1] == 0xfe {
		units := make([]uint16, 0, (len(raw)-2)/2)
		for i := 2; i+1 < len(raw); i += 2 {
			units = append(units, uint16(raw[i])|uint16(raw[i+1])<<8)
		}
		return strings.ReplaceAll(string(utf16.Decode(units)), "\r\n", "\n")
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

// weeklyActivity counts commits into the last 12 weeks, oldest first. The
// final bucket is the current, still unfinished week.
func weeklyActivity(commits []Commit, now time.Time) []int {
	start := startOfWeek(now)
	counts := make([]int, 12)
	for _, c := range commits {
		if c.Date.IsZero() || c.Date.After(now.Add(24*time.Hour)) {
			continue
		}
		week := startOfWeek(c.Date)
		diff := int(start.Sub(week).Hours() / (24 * 7))
		if diff < 0 || diff > 11 {
			continue
		}
		counts[11-diff]++
	}
	return counts
}

func startOfWeek(t time.Time) time.Time {
	t = t.UTC()
	day := (int(t.Weekday()) + 6) % 7
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC).AddDate(0, 0, -day)
}

// sync fetches the complete repository list before starting the detail workers.
func (c *githubClient) sync(ctx context.Context, username string, includeForks bool, progress func(done, total int, message string)) (repoList, map[int64]repoDetail, error) {
	list, err := c.listRepos(ctx, username)
	if err != nil {
		return repoList{}, nil, err
	}
	if c.token == "" {
		list.user = c.fetchUser(ctx, list.login)
		if list.user.Meta.Status == FetchUnauthorized {
			return repoList{}, nil, list.user.Meta.Err()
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
	var progressMu sync.Mutex
	done := 0
	sem := make(chan struct{}, 4)
	var wg sync.WaitGroup
	now := time.Now()
	for i, repo := range filtered {
		wg.Add(1)
		go func() {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
			case <-ctx.Done():
				return
			}
			defer func() { <-sem }()
			if ctx.Err() != nil {
				return
			}
			details[i] = c.fetchDetail(ctx, abort, repo, now)
			progressMu.Lock()
			defer progressMu.Unlock()
			if ctx.Err() == nil {
				done++
				progress(done, total, repo.Name)
			}
		}()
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
