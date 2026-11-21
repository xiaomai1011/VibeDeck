package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf16"
	"unicode/utf8"

	"golang.org/x/text/encoding/simplifiedchinese"
)

const githubAPI = "https://api.github.com"

type githubClient struct {
	http  *http.Client
	token string
}

func newGitHubClient(token string) *githubClient {
	return &githubClient{
		http:  &http.Client{Timeout: 25 * time.Second},
		token: token,
	}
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

type httpStatusError struct {
	Status  int
	Message string
	Reset   time.Time
}

func (e *httpStatusError) Error() string {
	switch {
	case e.Status == 401:
		return "GitHub Token 无效或已经过期，请在设置里重新填写。"
	case e.Status == 403 || e.Status == 429:
		if !e.Reset.IsZero() {
			return "GitHub API 频率受限，将在 " + e.Reset.Local().Format("15:04") + " 重置。"
		}
		return "GitHub 拒绝了这次请求（权限不足或频率受限）。"
	case e.Status == 404:
		return "找不到这个仓库，或者当前 Token 没有访问权限。"
	case e.Status >= 500:
		return "GitHub 暂时不可用，请稍后再试。"
	default:
		return fmt.Sprintf("GitHub 返回 %d：%s", e.Status, e.Message)
	}
}

func (c *githubClient) request(ctx context.Context, path, accept string) ([]byte, http.Header, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, githubAPI+path, nil)
	if err != nil {
		return nil, nil, err
	}
	if accept == "" {
		accept = "application/vnd.github+json"
	}
	req.Header.Set("Accept", accept)
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	req.Header.Set("User-Agent", "VibeDeck/1.0")
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, nil, fmt.Errorf("无法连接 GitHub：%w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 6<<20))
	if err != nil {
		return nil, resp.Header, fmt.Errorf("读取 GitHub 响应失败：%w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		var payload struct {
			Message string `json:"message"`
		}
		_ = json.Unmarshal(body, &payload)
		apiErr := &httpStatusError{Status: resp.StatusCode, Message: payload.Message}
		if resp.StatusCode == 403 || resp.StatusCode == 429 {
			if reset := resp.Header.Get("X-RateLimit-Reset"); reset != "" {
				if sec, err := strconv.ParseInt(reset, 10, 64); err == nil {
					apiErr.Reset = time.Unix(sec, 0)
				}
			}
		}
		return nil, resp.Header, apiErr
	}
	return body, resp.Header, nil
}

func (c *githubClient) getJSON(ctx context.Context, path string, out any) error {
	body, _, err := c.request(ctx, path, "")
	if err != nil {
		return err
	}
	if err := json.Unmarshal(body, out); err != nil {
		return fmt.Errorf("解析 GitHub 响应失败：%w", err)
	}
	return nil
}

func (c *githubClient) getUser(ctx context.Context, username string) (ghUser, error) {
	var user ghUser
	path := "/user"
	if c.token == "" {
		if username == "" {
			return user, fmt.Errorf("请先填写 GitHub 用户名，或者保存一个 Token。")
		}
		path = "/users/" + url.PathEscape(username)
	}
	if err := c.getJSON(ctx, path, &user); err != nil {
		return user, err
	}
	return user, nil
}

func (c *githubClient) listRepos(ctx context.Context, username string) (string, []ghRepo, error) {
	var all []ghRepo
	login := username
	if c.token != "" {
		user, err := c.getUser(ctx, username)
		if err != nil {
			return "", nil, err
		}
		if username != "" && !strings.EqualFold(user.Login, username) {
			return "", nil, fmt.Errorf("这个 Token 属于 %s，不是 %s。请换一个 Token，或修改用户名。", user.Login, username)
		}
		login = user.Login
		for page := 1; page <= 10; page++ {
			var batch []ghRepo
			path := fmt.Sprintf("/user/repos?affiliation=owner&sort=pushed&per_page=100&page=%d", page)
			if err := c.getJSON(ctx, path, &batch); err != nil {
				return "", nil, err
			}
			all = append(all, batch...)
			if len(batch) < 100 {
				break
			}
		}
	} else {
		if username == "" {
			return "", nil, fmt.Errorf("请先在设置里填写 GitHub 用户名。")
		}
		for page := 1; page <= 10; page++ {
			var batch []ghRepo
			path := fmt.Sprintf("/users/%s/repos?type=owner&sort=pushed&per_page=100&page=%d", url.PathEscape(username), page)
			if err := c.getJSON(ctx, path, &batch); err != nil {
				return "", nil, err
			}
			all = append(all, batch...)
			if len(batch) < 100 {
				break
			}
		}
	}
	seen := map[int64]bool{}
	unique := all[:0]
	for _, repo := range all {
		if repo.ID == 0 || seen[repo.ID] {
			continue
		}
		seen[repo.ID] = true
		unique = append(unique, repo)
	}
	return login, unique, nil
}

type repoDetail struct {
	readme    string
	languages map[string]int64
	commits   []Commit
	releases  []Release
	activity  []int
	warnings  []string
}

// fetchDetail reads the four extra pieces of a repository. A missing README,
// language map or release list is normal and not a warning.
func (c *githubClient) fetchDetail(ctx context.Context, repo ghRepo, now time.Time) repoDetail {
	detail := repoDetail{languages: map[string]int64{}, activity: make([]int, 12)}
	full := repo.FullName
	if full == "" {
		full = repo.Name
	}

	body, _, err := c.request(ctx, "/repos/"+full+"/readme", "application/vnd.github.raw")
	if err == nil {
		detail.readme = decodeText(body)
	} else if !isNotFound(err) {
		detail.warnings = append(detail.warnings, full+" 的 README 读取失败："+err.Error())
	}

	if err := c.getJSON(ctx, "/repos/"+full+"/languages", &detail.languages); err != nil && !isNotFound(err) {
		detail.warnings = append(detail.warnings, full+" 的语言统计读取失败："+err.Error())
	}
	if detail.languages == nil {
		detail.languages = map[string]int64{}
	}

	var commits []ghCommit
	if err := c.getJSON(ctx, "/repos/"+full+"/commits?per_page=100", &commits); err != nil && !isNotFound(err) {
		detail.warnings = append(detail.warnings, full+" 的提交记录读取失败："+err.Error())
	}
	for _, item := range commits {
		author := item.Commit.Author.Name
		if item.Author != nil && item.Author.Login != "" {
			author = item.Author.Login
		}
		message := strings.TrimSpace(strings.SplitN(item.Commit.Message, "\n", 2)[0])
		detail.commits = append(detail.commits, Commit{
			SHA: item.SHA, Message: message, Author: author,
			Date: item.Commit.Author.Date, URL: item.HTML,
		})
	}
	detail.activity = weeklyActivity(detail.commits, now)
	if len(detail.commits) > 30 {
		detail.commits = detail.commits[:30]
	}

	var releases []ghRelease
	if err := c.getJSON(ctx, "/repos/"+full+"/releases?per_page=5", &releases); err != nil && !isNotFound(err) {
		detail.warnings = append(detail.warnings, full+" 的 Releases 读取失败："+err.Error())
	}
	for _, item := range releases {
		if item.Draft {
			continue
		}
		name := item.Name
		if name == "" {
			name = item.Tag
		}
		detail.releases = append(detail.releases, Release{
			Tag: item.Tag, Name: name, PublishedAt: item.PublishedAt, URL: item.HTML,
		})
	}
	return detail
}

func isNotFound(err error) bool {
	status, ok := err.(*httpStatusError)
	return ok && status.Status == 404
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

// sync fetches the repositories and their details with a small worker pool,
// reporting progress as each repository lands.
func (c *githubClient) sync(ctx context.Context, username string, includeForks bool, progress func(done, total int, message string)) (string, []ghRepo, map[int64]repoDetail, []string, error) {
	login, repos, err := c.listRepos(ctx, username)
	if err != nil {
		return "", nil, nil, nil, err
	}
	filtered := make([]ghRepo, 0, len(repos))
	for _, repo := range repos {
		if repo.Fork && !includeForks {
			continue
		}
		filtered = append(filtered, repo)
	}
	total := len(filtered)
	progress(0, total, fmt.Sprintf("找到 %d 个仓库，开始读取明细…", total))

	details := make([]repoDetail, total)
	var done atomic.Int64
	var mu sync.Mutex
	var warnings []string
	sem := make(chan struct{}, 4)
	var wg sync.WaitGroup
	for i, repo := range filtered {
		i, repo := i, repo
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			details[i] = c.fetchDetail(ctx, repo, time.Now())
			mu.Lock()
			warnings = append(warnings, details[i].warnings...)
			mu.Unlock()
			n := int(done.Add(1))
			progress(n, total, repo.Name)
		}()
	}
	wg.Wait()
	if ctx.Err() != nil {
		return "", nil, nil, warnings, ctx.Err()
	}
	result := make(map[int64]repoDetail, total)
	for i, repo := range filtered {
		result[repo.ID] = details[i]
	}
	return login, filtered, result, warnings, nil
}
