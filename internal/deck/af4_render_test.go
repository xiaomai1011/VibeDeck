package deck

import (
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"
	"testing/iotest"
	"unicode/utf8"

	mdast "github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/text"
)

func TestAF4ReadmeRenderPassiveMarkup(t *testing.T) {
	p := &Project{
		FullName:      "example/demo",
		DefaultBranch: "main",
		Readme: "# Project notes\n\n" +
			"<p style=\"color: teal\" data-layout=\"compact\">Ordinary text</p>\n\n" +
			"<footer>Credits</footer>\n\n" +
			"![Project logo](docs/logo.png)\n\n" +
			"[Project guide](docs/guide.md)\n",
	}
	got := RenderReadme(p)
	for _, unwanted := range []string{"style=", "data-layout=", "<footer", "<img", " src="} {
		if strings.Contains(got, unwanted) {
			t.Errorf("unexpected HTML %q in rendered preview: %s", unwanted, got)
		}
	}
	for _, want := range []string{`<h1 id="project-notes">`, `data-readme-image="1"`, `https://raw.githubusercontent.com/example/demo/main/docs/logo.png`, `https://github.com/example/demo/blob/main/docs/guide.md`} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in rendered preview: %s", want, got)
		}
	}
}

func TestAF4ReadmePreservesMarkdown(t *testing.T) {
	p := &Project{
		FullName:      "example/demo",
		DefaultBranch: "main",
		Readme: "# Setup\n\n" +
			"[Back to setup](#setup)\n\n" +
			"**Build** *for* ~~Linux~~ and `run`.\n\n" +
			"```go\nfmt.Println(\"hello\")\n```\n\n" +
			"3. More steps\n4. Final step\n\n" +
			"- [x] Ready\n- [ ] Reviewed\n\n" +
			"| Feature | Status |\n| --- | :---: |\n| Build | Ready |\n\n" +
			"[![Build status](https://example.test/badge.svg)](https://example.test/build)\n\n" +
			"![Project & illustration](docs/figure.png)\n\n" +
			"See footnote.[^detail]\n\n[^detail]: Extra details.\n",
	}
	got, notice := renderReadmePreview(p)
	if notice != "" {
		t.Fatalf("unexpected preview notice: %s", notice)
	}
	for _, want := range []string{
		`<h1 id="setup">Setup</h1>`, `<a href="#setup">Back to setup</a>`,
		`<strong>Build</strong> <em>for</em> <del>Linux</del> and <code>run</code>`,
		`<pre><code class="language-go">`, `<ol start="3">`, `<ul>`,
		`aria-checked="true"`, `aria-checked="false"`, `aria-disabled="true"`,
		`<table>`, `<th align="center">Status</th>`, `<td align="center">Ready</td>`,
		`<a href="https://example.test/build" data-readme-badge="1" target="_blank" rel="noreferrer noopener">[Build status]</a>`,
		`<a href="https://raw.githubusercontent.com/example/demo/main/docs/figure.png" data-readme-image="1" target="_blank" rel="noreferrer noopener">[Project &amp; illustration]</a>`,
		`<sup id="fnref:1">`, `href="#fn:1"`, `<li id="fn:1">`, `href="#fnref:1"`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in rendered preview: %s", want, got)
		}
	}
	for _, unwanted := range []string{`<img`, `<input`, `style=`, `https://example.test/badge.svg`} {
		if strings.Contains(got, unwanted) {
			t.Errorf("unexpected HTML %q in rendered preview: %s", unwanted, got)
		}
	}
}

func TestAF4ReadmeUnicodeHeadingAnchors(t *testing.T) {
	p := &Project{
		FullName:      "example/demo",
		DefaultBranch: "main",
		Readme: "## 快速开始\n\n[跳到快速开始](#快速开始)\n\n" +
			"## 🚀 快速开始\n\n[快速开始](#-快速开始)\n\n" +
			"## 接入 GitHub\n\n[接入 GitHub](#接入-github)\n\n" +
			"[百分号编码](#%E5%BF%AB%E9%80%9F%E5%BC%80%E5%A7%8B)\n",
	}
	got, notice := renderReadmePreview(p)
	if notice != "" {
		t.Fatalf("unexpected preview notice: %s", notice)
	}
	for _, want := range []string{
		`<h2 id="快速开始">快速开始</h2>`,
		`<a href="#快速开始">跳到快速开始</a>`,
		`<h2 id="-快速开始">🚀 快速开始</h2>`,
		`<a href="#-快速开始">快速开始</a>`,
		`<h2 id="接入-github">接入 GitHub</h2>`,
		`<a href="#接入-github">接入 GitHub</a>`,
		`<a href="#快速开始">百分号编码</a>`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in rendered preview: %s", want, got)
		}
	}
}

func TestAF4ReadmeDuplicateHeadingIDs(t *testing.T) {
	p := &Project{
		FullName:      "example/demo",
		DefaultBranch: "main",
		Readme: "## Setup\n\n[first](#setup)\n\n" +
			"## Setup\n\n[second](#setup-1)\n\n" +
			"## Setup\n\n[third](#setup-2)\n",
	}
	got, notice := renderReadmePreview(p)
	if notice != "" {
		t.Fatalf("unexpected preview notice: %s", notice)
	}
	for _, want := range []string{
		`<h2 id="setup">Setup</h2>`, `<a href="#setup">first</a>`,
		`<h2 id="setup-1">Setup</h2>`, `<a href="#setup-1">second</a>`,
		`<h2 id="setup-2">Setup</h2>`, `<a href="#setup-2">third</a>`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in rendered preview: %s", want, got)
		}
	}
}

func TestAF4ReadmeRejectsUnsafeUnicodeAnchors(t *testing.T) {
	repo := readmeRepoPath(&Project{FullName: "example/demo", DefaultBranch: "main"})
	for _, raw := range []string{
		"#two%20words", "#%00control", "#%22quoted%22", "#%2Fslash", "#%3Cscript%3E", "#%E2%80%8Bzero",
	} {
		if got := repo.resolveURL(raw, false); got != "" {
			t.Errorf("resolveURL(%q) = %q, want rejection", raw, got)
		}
	}

	p := &Project{
		FullName:      "example/demo",
		DefaultBranch: "main",
		Readme:        "[space](#two%20words)\n\n[control](#%00control)\n\n[quote](#%22quoted%22)\n",
	}
	got, notice := renderReadmePreview(p)
	if notice != "" {
		t.Fatalf("unexpected preview notice: %s", notice)
	}
	for _, want := range []string{"<a>space</a>", "<a>control</a>", "<a>quote</a>"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing unlinked text %q in rendered preview: %s", want, got)
		}
	}
	for _, unwanted := range []string{"#two%20words", "%00control", "%22quoted%22"} {
		if strings.Contains(got, unwanted) {
			t.Errorf("unsafe anchor %q survived in rendered preview: %s", unwanted, got)
		}
	}
}

func TestAF4ReadmeSlugByteLimit(t *testing.T) {
	heading := strings.Repeat("中", 200) // 600 bytes, longer than the 512-byte id limit.
	id := readmeSlug([]byte(heading), mdast.KindHeading)
	if len(id) == 0 || len(id) > maxReadmeIDBytes || !utf8.ValidString(id) {
		t.Fatalf("slug = %q (%d bytes), want non-empty valid UTF-8 of at most %d bytes", id, len(id), maxReadmeIDBytes)
	}
	ids := newReadmeIDs()
	first := string(ids.Generate([]byte(heading), mdast.KindHeading))
	second := string(ids.Generate([]byte(heading), mdast.KindHeading))
	if first == second {
		t.Fatalf("duplicate headings produced the same id %q", first)
	}
	for _, got := range []string{first, second} {
		if len(got) > maxReadmeIDBytes || !utf8.ValidString(got) || !validReadmeID(got) {
			t.Errorf("generated id %q (%d bytes) is not a valid README id", got, len(got))
		}
	}
}

func TestAF4ReadmeURLPolicy(t *testing.T) {
	p := &Project{FullName: "example/demo", DefaultBranch: "feature/release#1"}
	repo := readmeRepoPath(p)
	for _, test := range []struct {
		raw   string
		image bool
		want  string
	}{
		{raw: "https://example.test/guide", want: "https://example.test/guide"},
		{raw: "http://example.test/guide", want: "http://example.test/guide"},
		{raw: "#setup", want: "#setup"},
		{raw: "#fn%3A1", want: "#fn:1"},
		{raw: "#setup", image: true},
		{raw: "#two%20words"},
		{raw: "//example.test/guide"},
		{raw: "ftp://example.test/guide"},
		{raw: "mailto:docs@example.test"},
		{raw: "https://reader@example.test/guide"},
		{raw: "https://example.test:0/guide"},
		{raw: "https://example.test/two words"},
		{raw: "https://example.test/" + strings.Repeat("a", maxReadmeURLBytes)},
		{raw: "../docs/guide.md?edition=2#install", want: "https://github.com/example/demo/blob/feature/release%231/docs/guide.md?edition=2#install"},
		{raw: "/docs/draft/../A%20Guide.md", want: "https://github.com/example/demo/blob/feature/release%231/docs/A%20Guide.md"},
		{raw: "./docs/", want: "https://github.com/example/demo/tree/feature/release%231/docs/"},
		{raw: ".", want: "https://github.com/example/demo/tree/feature/release%231"},
		{raw: "./docs/figure.png", image: true, want: "https://raw.githubusercontent.com/example/demo/feature/release%231/docs/figure.png"},
	} {
		if got := repo.resolveURL(test.raw, test.image); got != test.want {
			t.Errorf("resolveURL(%q, image=%t) = %q, want %q", test.raw, test.image, got, test.want)
		}
	}
	for _, incomplete := range []*Project{
		{FullName: "example/demo", DefaultBranch: ""},
		{FullName: "example/demo", DefaultBranch: "release notes"},
		{FullName: "example/demo/extra", DefaultBranch: "main"},
	} {
		if got := readmeRepoPath(incomplete).resolveURL("docs/guide.md", false); got != "" {
			t.Errorf("relative link was rebased with invalid metadata: %q", got)
		}
	}
}

func TestAF4ReadmeSanitizerAllowlist(t *testing.T) {
	p := &Project{FullName: "example/demo", DefaultBranch: "main"}
	rendered := strings.NewReader(`<p class="plain" style="color: teal" data-note="editor">Notes</p>` +
		`<footer>Credits</footer><abbr>Hint</abbr>` +
		`<a href="https://example.test/guide" title=" Guide " data-readme-image="1">Guide</a>` +
		`<a href="ftp://example.test/manual">Manual</a>`)
	got, notice := sanitizeReadmePreview(rendered, p, maxReadmeHTMLBytes)
	want := `<p>Notes</p><a title=" Guide " href="https://example.test/guide" target="_blank" rel="noreferrer noopener">Guide</a><a>Manual</a>`
	if got != want || notice != "" {
		t.Fatalf("allowlist output = %q, notice = %q", got, notice)
	}
}

func TestAF4ReadmePreviewByteLimit(t *testing.T) {
	for _, readme := range []string{
		strings.Repeat("x", maxReadmePreviewBytes+1),
		strings.Repeat("中", maxReadmePreviewBytes/3+1),
		strings.Repeat(" ", maxReadmePreviewBytes+1),
	} {
		if got, notice := renderReadmePreview(&Project{Readme: readme}); got != "" || notice != readmeTooLargeNotice {
			t.Fatalf("oversized %d-byte README produced %d bytes of HTML and notice %q", len(readme), len(got), notice)
		}
	}
	if got, notice := renderReadmePreview(&Project{Readme: strings.Repeat("x", maxReadmePreviewBytes)}); got == "" || notice != "" {
		t.Fatalf("README at byte limit produced %d bytes of HTML and notice %q", len(got), notice)
	}
}

func TestAF4ReadmeSanitizerFailsClosed(t *testing.T) {
	p := &Project{FullName: "example/demo", DefaultBranch: "main"}
	t.Run("reader error", func(t *testing.T) {
		input := io.MultiReader(strings.NewReader("<p>Some visible text</p>"), iotest.ErrReader(errors.New("synthetic reader failure")))
		if got, notice := sanitizeReadmePreview(input, p, maxReadmeHTMLBytes); got != "" || notice != readmeErrorNotice {
			t.Fatalf("parse error produced HTML %q and notice %q", got, notice)
		}
	})
	t.Run("serialization limit", func(t *testing.T) {
		input := strings.NewReader("<p>One paragraph.</p><p>Another paragraph.</p>")
		if got, notice := sanitizeReadmePreview(input, p, 24); got != "" || notice != readmeSizeNotice {
			t.Fatalf("serialization limit produced HTML %q and notice %q", got, notice)
		}
	})
}

func TestAF4ReadmeTableCellBudget(t *testing.T) {
	// A two-column table with a missing cell in its data row still occupies
	// four cells. A deliberately small budget tests that accounting directly.
	source := []byte("| Feature | Status |\n| --- | --- |\n| Preview |\n")
	for _, test := range []struct {
		limit    int64
		exceeded bool
	}{{3, true}, {4, false}} {
		context := parser.NewContext()
		budget := &readmeTableBudget{remaining: test.limit}
		context.Set(readmeTableBudgetKey, budget)
		readmeMarkdown.Parser().Parse(text.NewReader(source), parser.WithContext(context))
		if budget.exceeded != test.exceeded {
			t.Errorf("table limit %d: exceeded = %t, want %t", test.limit, budget.exceeded, test.exceeded)
		}
	}
}

// BenchmarkAF4ReadmePreview uses ordinary, deterministic Markdown and exact byte
// sizes so the same benchmark can measure older RenderReadme implementations.
func BenchmarkAF4ReadmePreview(b *testing.B) {
	const section = `## Project Notes

This paragraph documents a release with **emphasis**, inline ` + "`code`" + `, and a [guide](docs/guide.md).

- Install the package.
- [x] Read the first chapter.

| Feature | Status |
|---------|:------:|
| Preview | Ready  |

` + "```go\nfmt.Println(\"hello\")\n```" + `

[![Build](https://example.test/ci/badge.png)](https://example.test/ci)

`
	for _, kib := range []int{100, 200, 400, 800} {
		b.Run(fmt.Sprintf("%dKiB", kib), func(b *testing.B) {
			size := kib * 1024
			p := &Project{
				FullName:      "example/demo",
				DefaultBranch: "main",
				Readme:        strings.Repeat(section, size/len(section)) + strings.Repeat("x", size%len(section)),
			}
			b.ReportAllocs()
			b.SetBytes(int64(size))
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				_ = RenderReadme(p)
			}
		})
	}
}
