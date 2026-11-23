package main

import (
	"fmt"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

func classifyHTTP(status int, header http.Header, now time.Time) FetchMeta {
	m := FetchMeta{
		HTTPStatus: status, ETag: header.Get("ETag"), LastModified: header.Get("Last-Modified"),
		RequestID: header.Get("X-GitHub-Request-Id"), FetchedAt: now,
	}
	var hasRetryAfter bool
	m.RetryAfter, hasRetryAfter = parseRetryAfter(header.Get("Retry-After"), now)
	if unix, err := strconv.ParseInt(header.Get("X-RateLimit-Reset"), 10, 64); err == nil && unix > 0 {
		m.RateResetAt = time.Unix(unix, 0)
	}
	if loc, err := url.Parse(header.Get("Location")); err == nil {
		// Keep an internal, query-free diagnostic. Never echo it to users.
		m.Location = (&url.URL{Scheme: loc.Scheme, Host: loc.Host, Path: loc.Path}).String()
	}
	switch {
	case status == http.StatusOK:
		m.Status = FetchOK
	case status == http.StatusNotModified:
		m.Status, m.Message = FetchNotModified, "GitHub 返回 304，但本轮没有可验证的缓存。"
	case status == http.StatusUnauthorized:
		m.Status, m.Message = FetchUnauthorized, "GitHub Token 无效或已经过期，请在设置里重新填写。"
	case status == http.StatusTooManyRequests || status == http.StatusForbidden && (strings.TrimSpace(header.Get("X-RateLimit-Remaining")) == "0" || hasRetryAfter):
		m.Status, m.Message = FetchRateLimited, "GitHub API 频率受限，请稍后再试。"
		if hasRetryAfter && m.RetryAfter > 0 {
			m.Message = "GitHub API 频率受限，建议在 " + now.Add(m.RetryAfter).Local().Format("15:04") + " 后再试。"
		} else if m.RateResetAt.After(now) {
			m.Message = "GitHub API 频率受限，将在 " + m.RateResetAt.Local().Format("15:04") + " 重置。"
		}
	case status == http.StatusForbidden:
		m.Status, m.Message = FetchForbidden, "GitHub 拒绝了这次请求，请检查读取权限。"
	case status == http.StatusNotFound:
		m.Status, m.Message = FetchUnavailable, "找不到 GitHub 资源，或者当前凭据没有访问权限。"
	case status == 0 || status == http.StatusRequestTimeout || status >= 500 && status < 600:
		m.Status, m.Message = FetchTransientError, "GitHub 暂时无法连接或不可用，请稍后再试。"
	default:
		m.Status, m.Message = FetchUnavailable, fmt.Sprintf("无法确认 GitHub 数据（HTTP %d）。", status)
	}
	return m
}

func diagnosticRequestID(id string) bool {
	if len(id) > 96 || strings.Count(id, ":") < 2 {
		return false
	}
	for _, part := range strings.Split(id, ":") {
		if part == "" || len(part) > 16 || strings.ContainsFunc(part, func(c rune) bool {
			return !(c >= '0' && c <= '9' || c >= 'A' && c <= 'F' || c >= 'a' && c <= 'f')
		}) {
			return false
		}
	}
	return true
}

func parseRetryAfter(raw string, now time.Time) (time.Duration, bool) {
	raw = strings.TrimSpace(raw)
	if sec, err := strconv.ParseUint(raw, 10, 64); err == nil {
		if sec > uint64(math.MaxInt64/int64(time.Second)) {
			return 0, false
		}
		return time.Duration(sec) * time.Second, true
	}
	if date, err := http.ParseTime(raw); err == nil {
		return max(0, date.Sub(now)), true
	}
	return 0, false
}
