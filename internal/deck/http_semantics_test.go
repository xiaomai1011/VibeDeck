package deck

import (
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestHTTPStatusActions(t *testing.T) {
	now := time.Date(2026, time.November, 23, 10, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name   string
		code   int
		header map[string]string
		status FetchStatus
		action DataAction
	}{
		{"transport", 0, nil, FetchTransientError, ActionKeep},
		{"200", 200, nil, FetchOK, ActionReplace},
		{"201", 201, nil, FetchUnavailable, ActionKeep},
		{"204", 204, nil, FetchUnavailable, ActionKeep},
		{"206-partial", 206, nil, FetchUnavailable, ActionKeep},
		{"301-unverified", 301, nil, FetchUnavailable, ActionKeep},
		{"302-unverified", 302, nil, FetchUnavailable, ActionKeep},
		{"304-bare", 304, nil, FetchNotModified, ActionKeep},
		{"400", 400, nil, FetchUnavailable, ActionKeep},
		{"401", 401, nil, FetchUnauthorized, ActionKeep},
		{"403-no-evidence", 403, nil, FetchForbidden, ActionKeep},
		{"403-reset-alone", 403, map[string]string{"X-RateLimit-Reset": "1900000000"}, FetchForbidden, ActionKeep},
		{"403-remaining", 403, map[string]string{"X-RateLimit-Remaining": "0"}, FetchRateLimited, ActionKeep},
		{"403-secondary-limit", 403, map[string]string{"X-RateLimit-Remaining": "55", "Retry-After": "12"}, FetchRateLimited, ActionKeep},
		{"403-retry-after-zero", 403, map[string]string{"Retry-After": "0"}, FetchRateLimited, ActionKeep},
		{"403-retry-after-date", 403, map[string]string{"Retry-After": now.Add(time.Minute).Format(http.TimeFormat)}, FetchRateLimited, ActionKeep},
		{"403-malformed-retry-after", 403, map[string]string{"Retry-After": "secret negative"}, FetchForbidden, ActionKeep},
		{"403-overflow-retry-after", 403, map[string]string{"Retry-After": "9223372036854775807"}, FetchForbidden, ActionKeep},
		{"404", 404, nil, FetchUnavailable, ActionKeep},
		{"408", 408, nil, FetchTransientError, ActionKeep},
		{"409-not-proved-empty", 409, nil, FetchUnavailable, ActionKeep},
		{"410", 410, nil, FetchUnavailable, ActionKeep},
		{"422", 422, nil, FetchUnavailable, ActionKeep},
		{"429-no-headers", 429, nil, FetchRateLimited, ActionKeep},
		{"500", 500, nil, FetchTransientError, ActionKeep},
		{"503", 503, nil, FetchTransientError, ActionKeep},
		{"unknown", 999, nil, FetchUnavailable, ActionKeep},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := make(http.Header)
			for k, v := range tc.header {
				h.Set(k, v)
			}
			got := classifyHTTP(tc.code, h, now)
			if got.HTTPStatus != tc.code || got.Status != tc.status || got.Status.DefaultAction() != tc.action || !got.FetchedAt.Equal(now) {
				t.Errorf("status/action mismatch: %+v action=%s", got, got.Status.DefaultAction())
			}
			if err := got.Err(); (err != nil) != (tc.action == ActionKeep) {
				t.Errorf("Err()=%v for %s", err, tc.action)
			}
		})
	}
}

func TestFetchStatusClosedSetAndActions(t *testing.T) {
	for _, tc := range []struct {
		status FetchStatus
		valid  bool
		action DataAction
	}{
		{FetchOK, true, ActionReplace}, {FetchNotModified, true, ActionKeep},
		{FetchAbsentConfirmed, true, ActionClearConfirmed}, {FetchEmptyConfirmed, true, ActionClearConfirmed},
		{FetchMoved, true, ActionMetadataOnly}, {FetchUnauthorized, true, ActionKeep},
		{FetchForbidden, true, ActionKeep}, {FetchRateLimited, true, ActionKeep},
		{FetchTransientError, true, ActionKeep}, {FetchUnavailable, true, ActionKeep},
		{"", false, ActionKeep}, {"unused", false, ActionKeep},
	} {
		if tc.status.Valid() != tc.valid || tc.status.DefaultAction() != tc.action || tc.status.IsAuthoritative() != (tc.action != ActionKeep) {
			t.Errorf("%q: validity/action/authority mismatch", tc.status)
		}
		if !tc.valid && (&FetchMeta{Status: tc.status}).Err().(*fetchError).Meta.Status != FetchUnavailable {
			t.Errorf("%q: unknown status did not normalize to unavailable", tc.status)
		}
	}
}

func TestHTTPMetadataAndSafeDiagnostic(t *testing.T) {
	now := time.Date(2026, time.November, 23, 10, 0, 0, 0, time.UTC)
	headers := http.Header{}
	for k, v := range map[string]string{
		"ETag": `"example"`, "Last-Modified": "synthetic", "Retry-After": now.Add(time.Minute).Format(http.TimeFormat),
		"X-RateLimit-Reset": "1900000000", "X-GitHub-Request-Id": "ABCD:0123:DEAD:5F1A",
		"Location": "https://user:password@example.invalid/repo?token=secret#fragment",
	} {
		headers.Set(k, v)
	}
	got := classifyHTTP(429, headers, now)
	if got.ETag != `"example"` || got.LastModified != "synthetic" || got.RetryAfter != time.Minute || got.RateResetAt.Unix() != 1900000000 || got.Location != "https://example.invalid/repo" || got.RequestID != "ABCD:0123:DEAD:5F1A" {
		t.Errorf("wrong meta: %+v", got)
	}
	if text := got.Err().Error(); !strings.Contains(text, got.RequestID) || strings.Contains(text, "example.invalid") || strings.Contains(text, "secret") {
		t.Errorf("wrong display diagnostic: %s", text)
	}
	headers.Set("X-GitHub-Request-Id", "Authorization: Bearer synthetic-token")
	if text := classifyHTTP(401, headers, now).Err().Error(); strings.Contains(text, "synthetic-token") {
		t.Errorf("leaked an invalid request ID: %s", text)
	}
}
