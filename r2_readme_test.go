package main

import (
	"strings"
	"testing"
	"time"
)

// R2-04 reproduces the independent review's maximum-size nesting cases. A
// README is still a local document, but one detail click must not monopolize
// the UI thread for seconds.
func TestR2ReadmePathologicalInputsStayBounded(t *testing.T) {
	cases := []struct {
		name   string
		readme string
		reject bool
	}{
		{"deep-blockquote", strings.Repeat("> ", 131070) + "deep", true},
		{"deep-list", strings.Repeat("  ", 131070) + "- deep", true},
		{"brackets", strings.Repeat("[", maxReadmePreviewBytes), false},
		{"emphasis", strings.Repeat("*a", maxReadmePreviewBytes/2), false},
		{"pipes", "a|b\n-|-\n" + strings.Repeat("x|y\n", 65000), false},
		{"backticks", strings.Repeat("`", maxReadmePreviewBytes), false},
		{"angles", strings.Repeat("<x", maxReadmePreviewBytes/2), false},
	}
	for _, tc := range cases {
		if len(tc.readme) > maxReadmePreviewBytes {
			tc.readme = tc.readme[:maxReadmePreviewBytes]
		}
		start := time.Now()
		out, notice := renderReadmePreview(&Project{FullName: "owner/repo", DefaultBranch: "main", Readme: tc.readme})
		elapsed := time.Since(start)
		t.Logf("case=%s bytes=%d elapsed=%s out=%d notice=%q", tc.name, len(tc.readme), elapsed, len(out), notice)
		if elapsed > 2*time.Second {
			t.Errorf("%s took %s, want at most 2s", tc.name, elapsed)
		}
		if tc.reject && notice == "" {
			t.Errorf("%s should be rejected before expensive parsing", tc.name)
		}
	}
}

func TestR2ReadmeOrdinaryNestingStillRenders(t *testing.T) {
	readme := strings.Repeat("> ", 8) + "quote\n\n" +
		"- item\n  - child\n    - grandchild\n\n" +
		"| a | b |\n|---|---|\n| 1 | 2 |\n\n" +
		"```go\nfmt.Println(\"ok\")\n```\n"
	html, notice := renderReadmePreview(&Project{FullName: "owner/repo", DefaultBranch: "main", Readme: readme})
	if notice != "" || !strings.Contains(html, "<blockquote>") || !strings.Contains(html, "<table>") || !strings.Contains(html, "<pre>") {
		t.Fatalf("ordinary nested Markdown was not preserved: notice=%q html=%q", notice, html)
	}
}
