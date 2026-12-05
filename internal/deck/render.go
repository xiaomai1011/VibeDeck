package deck

import (
	"bytes"
	"errors"
	"io"
	"net/url"
	"path"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/yuin/goldmark"
	mdast "github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/renderer"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
	xhtml "golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

const (
	maxReadmePreviewBytes = 256 * 1024
	maxReadmeHTMLBytes    = 2 * 1024 * 1024
	maxReadmeURLBytes     = 4096
	maxReadmeIDBytes      = 512
	maxReadmeTableCells   = 32 * 1024
	maxReadmeNestingDepth = 64

	readmeTooLargeNotice  = "README 超过 256 KiB，未生成预览。请在 GitHub 查看原文。"
	readmeSizeNotice      = "README 生成的预览超出大小限制。请在 GitHub 查看原文。"
	readmeStructureNotice = "README 嵌套层级过深，未生成预览。请在 GitHub 查看原文。"
	readmeErrorNotice     = "无法生成 README 预览。请在 GitHub 查看原文。"
)

var errReadmeHTMLLimit = errors.New("README preview HTML size limit exceeded")

// Keep raw HTML disabled. The sanitizer still treats the renderer's HTML as
// untrusted, including markup introduced by Markdown extensions.
var readmeMarkdown = goldmark.New(
	goldmark.WithExtensions(
		extension.Linkify, extension.Strikethrough, extension.TaskList, extension.Footnote, readmeTables{},
	),
	goldmark.WithParserOptions(parser.WithAutoHeadingID()),
)

type readmeTables struct{}

func (t readmeTables) Extend(m goldmark.Markdown) {
	m.Parser().AddOptions(
		parser.WithParagraphTransformers(util.Prioritized(t, 200)),
		parser.WithASTTransformers(util.Prioritized(extension.NewTableASTTransformer(), 0)),
	)
	m.Renderer().AddOptions(renderer.WithNodeRenderers(util.Prioritized(
		extension.NewTableHTMLRenderer(extension.WithTableCellAlignMethod(extension.TableCellAlignAttribute)), 500,
	)))
}

var readmeTableBudgetKey = parser.NewContextKey()

// readmeIDs generates GitHub-style heading slugs. Each parser context owns one
// instance, so concurrent previews share no mutable state. Footnote ids are
// produced by the renderer and only need to survive validReadmeID.
type readmeIDs struct {
	used map[string]bool
	next map[string]int
}

func newReadmeIDs() parser.IDs {
	return &readmeIDs{used: map[string]bool{}, next: map[string]int{}}
}

func (ids *readmeIDs) Generate(value []byte, kind mdast.NodeKind) []byte {
	id := readmeSlug(value, kind)
	if !ids.used[id] {
		ids.used[id] = true
		return []byte(id)
	}
	for suffix := ids.next[id] + 1; ; suffix++ {
		tail := "-" + strconv.Itoa(suffix)
		base := truncateReadmeID(id, maxReadmeIDBytes-len(tail))
		candidate := base + tail
		if !ids.used[candidate] {
			ids.used[candidate] = true
			ids.next[id] = suffix
			return []byte(candidate)
		}
	}
}

// Put records an explicitly authored heading id so generated slugs cannot
// reuse it, matching Goldmark's default ID behavior.
func (ids *readmeIDs) Put(value []byte) {
	ids.used[string(value)] = true
}

// readmeSlug follows GitHub's anchor rules: lowercase letters and digits are
// kept, whitespace becomes a hyphen, other punctuation and emoji disappear.
func readmeSlug(value []byte, kind mdast.NodeKind) string {
	value = bytes.TrimSpace(value)
	var slug strings.Builder
	slug.Grow(len(value))
	for len(value) > 0 {
		r, size := utf8.DecodeRune(value)
		if r == utf8.RuneError && size == 1 {
			value = value[1:]
			continue
		}
		value = value[size:]
		lower := unicode.ToLower(r)
		switch {
		case unicode.IsSpace(r):
			slug.WriteByte('-')
		case unicode.IsLetter(lower) || unicode.IsDigit(lower) || lower == '-' || lower == '_':
			slug.WriteRune(lower)
		}
	}
	if id := truncateReadmeID(slug.String(), maxReadmeIDBytes); id != "" {
		return id
	}
	if kind == mdast.KindHeading {
		return "heading"
	}
	return "id"
}

func truncateReadmeID(id string, limit int) string {
	if len(id) <= limit {
		return id
	}
	if limit <= 0 {
		return ""
	}
	for limit > 0 && !utf8.RuneStart(id[limit]) {
		limit--
	}
	return id[:limit]
}

type readmeTableBudget struct {
	remaining int64
	exceeded  bool
}

func (readmeTables) Transform(node *mdast.Paragraph, reader text.Reader, pc parser.Context) {
	budget, _ := pc.Get(readmeTableBudgetKey).(*readmeTableBudget)
	if budget == nil || budget.exceeded {
		return
	}
	// Goldmark pads each GFM table row to the delimiter width. Estimate an
	// upper bound before it allocates cells, including those missing in the input.
	lines := node.Lines()
	source := reader.Source()
	var maxCells int64
	for i := 1; i < lines.Len(); i++ {
		line := lines.At(i)
		columns := readmeTableColumns(line.Value(source))
		if columns > 0 {
			header := lines.At(i - 1)
			header = header.TrimLeftSpace(source)
			header = header.TrimRightSpace(source)
			content := bytes.TrimPrefix(header.Value(source), []byte{'|'})
			content = bytes.TrimSuffix(content, []byte{'|'})
			headerCells := max(columns, bytes.Count(content, []byte{'|'})+1)
			maxCells = max(maxCells, int64(columns)*int64(lines.Len()-i-1)+int64(headerCells))
		}
	}
	if maxCells > budget.remaining {
		budget.exceeded = true
		return
	}
	budget.remaining -= maxCells
	extension.NewTableParagraphTransformer().Transform(node, reader, pc)
}

func readmeTableColumns(line []byte) int {
	line = bytes.TrimSpace(line)
	columns, hasDash := 1, false
	for _, c := range line {
		switch {
		case c == '|':
			columns++
		case c == '-':
			hasDash = true
		case c == ':' || util.IsSpace(c):
		default:
			return 0
		}
	}
	if !hasDash {
		return 0
	}
	if line[0] == '|' {
		columns--
	}
	if line[len(line)-1] == '|' {
		columns--
	}
	return columns
}

// RenderReadme converts a repository README into preview HTML.
func RenderReadme(p *Project) string {
	html, _ := renderReadmePreview(p)
	return html
}

func renderReadmePreview(p *Project) (html string, notice string) {
	if p == nil {
		return "", ""
	}
	return renderRepositoryMarkdown(p.Readme, p, ".")
}

func renderRepositoryMarkdown(markdown string, p *Project, dir string) (html string, notice string) {
	if len(markdown) > maxReadmePreviewBytes {
		return "", readmeTooLargeNotice
	}
	if strings.TrimSpace(markdown) == "" {
		return "", ""
	}

	source := []byte(markdown)
	if readmeStructureExceedsLimit(source) {
		return "", readmeStructureNotice
	}
	context := parser.NewContext(parser.WithIDs(newReadmeIDs()))
	tables := &readmeTableBudget{remaining: maxReadmeTableCells}
	context.Set(readmeTableBudgetKey, tables)
	doc := readmeMarkdown.Parser().Parse(text.NewReader(source), parser.WithContext(context))
	if tables.exceeded {
		return "", readmeSizeNotice
	}
	rendered := readmeHTMLBuffer{limit: maxReadmeHTMLBytes}
	if err := readmeMarkdown.Renderer().Render(&rendered, source, doc); err != nil {
		return "", readmeFailureNotice(err)
	}
	return sanitizeReadmePreview(bytes.NewReader(rendered.buf.Bytes()), p, maxReadmeHTMLBytes, dir)
}

func readmeFailureNotice(err error) string {
	if errors.Is(err, errReadmeHTMLLimit) {
		return readmeSizeNotice
	}
	return readmeErrorNotice
}

// Goldmark's recursive block parser consumes quadratic time on a single line
// with tens of thousands of blockquote or list markers. Reject only structural
// extremes; ordinary nested README sections stay well below these bounds.
func readmeStructureExceedsLimit(source []byte) bool {
	for _, line := range bytes.Split(source, []byte{'\n'}) {
		indent := 0
		for indent < len(line) && (line[indent] == ' ' || line[indent] == '\t') {
			indent++
		}
		if indent > maxReadmeNestingDepth {
			return true
		}
		rest := line[indent:]
		depth := 0
		for len(rest) > 0 {
			marker := 0
			switch {
			case rest[0] == '>':
				marker = 1
			case len(rest) >= 2 && (rest[0] == '-' || rest[0] == '*' || rest[0] == '+') && (rest[1] == ' ' || rest[1] == '\t'):
				marker = 2
			case rest[0] >= '0' && rest[0] <= '9':
				i := 0
				for i < len(rest) && rest[i] >= '0' && rest[i] <= '9' {
					i++
				}
				if i < len(rest) && (rest[i] == '.' || rest[i] == ')') && i+1 < len(rest) && (rest[i+1] == ' ' || rest[i+1] == '\t') {
					marker = i + 2
				}
			}
			if marker == 0 {
				break
			}
			depth++
			if depth > maxReadmeNestingDepth {
				return true
			}
			rest = rest[marker:]
			for len(rest) > 0 && (rest[0] == ' ' || rest[0] == '\t') {
				rest = rest[1:]
			}
		}
	}
	return false
}

// sanitizeReadmePreview publishes HTML only after parsing, cleaning, and
// serialization all succeed. The reader and limit also let tests exercise
// failures at the boundary without changing the production renderer.
func sanitizeReadmePreview(rendered io.Reader, p *Project, limit int, directory ...string) (html string, notice string) {
	context := &xhtml.Node{Type: xhtml.ElementNode, DataAtom: atom.Div, Data: "div"}
	limited := &io.LimitedReader{R: rendered, N: maxReadmeHTMLBytes + 1}
	fragment, err := xhtml.ParseFragment(limited, context)
	if limited.N == 0 {
		return "", readmeSizeNotice
	}
	if err != nil {
		return "", readmeErrorNotice
	}

	root := &xhtml.Node{Type: xhtml.DocumentNode}
	for _, n := range fragment {
		root.AppendChild(n)
	}
	repo := readmeRepoPath(p)
	if len(directory) > 0 {
		repo.dir = directory[0]
	}
	cleaner := readmeCleaner{repo: repo, remainingURLs: limit}
	if err := cleaner.cleanChildren(root, false); err != nil {
		return "", readmeFailureNotice(err)
	}
	out := readmeHTMLBuffer{limit: limit}
	if err := xhtml.Render(&out, root); err != nil {
		return "", readmeFailureNotice(err)
	}
	return out.buf.String(), ""
}

type readmeHTMLBuffer struct {
	buf   bytes.Buffer
	limit int
}

func (b *readmeHTMLBuffer) Write(p []byte) (int, error) {
	if len(p) > b.limit-b.buf.Len() {
		return 0, errReadmeHTMLLimit
	}
	return b.buf.Write(p)
}

type readmeCleaner struct {
	repo          readmeRepository
	remainingURLs int
}

// The final preview consists solely of these passive HTML elements. Images and
// task inputs from Goldmark are converted to links or text and spans respectively.
var readmeElements = map[atom.Atom]bool{
	atom.A: true, atom.P: true, atom.H1: true, atom.H2: true, atom.H3: true,
	atom.H4: true, atom.H5: true, atom.H6: true,
	atom.Em: true, atom.Strong: true, atom.Del: true, atom.Blockquote: true,
	atom.Br: true, atom.Hr: true, atom.Pre: true, atom.Code: true,
	atom.Ul: true, atom.Ol: true, atom.Li: true,
	atom.Table: true, atom.Thead: true, atom.Tbody: true, atom.Tr: true, atom.Th: true, atom.Td: true,
	atom.Div: true, atom.Sup: true, atom.Span: true,
}

func (c *readmeCleaner) cleanChildren(parent *xhtml.Node, inAnchor bool) error {
	for n := parent.FirstChild; n != nil; {
		next := n.NextSibling
		switch {
		case n.Type == xhtml.TextNode:
			// The HTML serializer escapes text nodes.
		case n.Type != xhtml.ElementNode || n.Namespace != "":
			parent.RemoveChild(n)
		case n.DataAtom == atom.Img:
			if err := c.replaceImage(n, inAnchor); err != nil {
				return err
			}
		case n.DataAtom == atom.Input:
			if checkbox := readmeTaskCheckbox(n); checkbox != nil {
				parent.InsertBefore(checkbox, n)
			}
			parent.RemoveChild(n)
		case readmeElements[n.DataAtom]:
			if err := c.cleanElement(n, inAnchor); err != nil {
				return err
			}
			if err := c.cleanChildren(n, inAnchor || n.DataAtom == atom.A); err != nil {
				return err
			}
		default:
			parent.RemoveChild(n)
		}
		n = next
	}
	return nil
}

func (c *readmeCleaner) cleanElement(n *xhtml.Node, inAnchor bool) error {
	var href string
	badge := false
	if n.DataAtom == atom.A {
		if inAnchor {
			// Keep the text even if the input was repaired into nested anchors.
			n.DataAtom, n.Data = atom.Span, "span"
		} else if raw, ok := readmeAttr(n, "href"); ok {
			href = c.repo.resolveURL(raw, false)
			badge = href != "" && readmeAnchorIsBadgeOnly(n)
		}
	}
	attrs := n.Attr[:0]
	for _, a := range n.Attr {
		if readmeAttributeAllowed(n.DataAtom, a) {
			attrs = append(attrs, a)
		}
	}
	n.Attr = attrs
	return c.addLink(n, href, false, badge)
}

func readmeAnchorIsBadgeOnly(n *xhtml.Node) bool {
	hasImg := false
	var walk func(*xhtml.Node) bool
	walk = func(parent *xhtml.Node) bool {
		for child := parent.FirstChild; child != nil; child = child.NextSibling {
			switch {
			case child.Type == xhtml.TextNode:
				if strings.TrimSpace(child.Data) != "" {
					return false
				}
			case child.Type != xhtml.ElementNode || child.Namespace != "":
				// Removed during sanitization.
			case child.DataAtom == atom.Img:
				hasImg = true
			case child.DataAtom == atom.Input:
				if readmeTaskCheckbox(child) != nil {
					return false
				}
			case readmeElements[child.DataAtom]:
				if !walk(child) {
					return false
				}
			}
		}
		return true
	}
	return walk(n) && hasImg
}

func readmeAttributeAllowed(tag atom.Atom, a xhtml.Attribute) bool {
	if a.Namespace != "" {
		return false
	}
	switch a.Key {
	case "id":
		switch tag {
		case atom.H1, atom.H2, atom.H3, atom.H4, atom.H5, atom.H6, atom.Sup, atom.Li:
			return validReadmeID(a.Val)
		}
	case "title":
		return tag == atom.A
	case "class":
		switch tag {
		case atom.A:
			return a.Val == "footnote-ref" || a.Val == "footnote-backref"
		case atom.Div:
			return a.Val == "footnotes"
		case atom.Code:
			lang, ok := strings.CutPrefix(a.Val, "language-")
			return ok && len(lang) > 0 && len(lang) <= 80 && strings.IndexFunc(lang, func(r rune) bool {
				return !readmeASCIIAlphaNumeric(r) && !strings.ContainsRune("-_.+#", r)
			}) == -1
		}
	case "role":
		return (tag == atom.A && (a.Val == "doc-noteref" || a.Val == "doc-backlink")) ||
			(tag == atom.Div && a.Val == "doc-endnotes")
	case "start":
		_, err := strconv.ParseUint(a.Val, 10, 32)
		return tag == atom.Ol && err == nil
	case "align":
		return (tag == atom.Td || tag == atom.Th) && (a.Val == "left" || a.Val == "center" || a.Val == "right")
	}
	return false
}

func readmeASCIIAlphaNumeric(r rune) bool {
	return 'A' <= r && r <= 'Z' || 'a' <= r && r <= 'z' || '0' <= r && r <= '9'
}

func validReadmeID(id string) bool {
	if id == "" || len(id) > maxReadmeIDBytes || !utf8.ValidString(id) {
		return false
	}
	return strings.IndexFunc(id, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && !strings.ContainsRune("-_:", r)
	}) == -1
}

// stripReadmeFragmentNoise drops the emoji presentation selector (U+FE0F)
// that GitHub heading anchors sometimes retain (e.g. #%EF%B8%8F-...) while
// heading slug generation strips it. Zero-width format characters such as
// U+200B remain rejected by validReadmeID.
func stripReadmeFragmentNoise(id string) string {
	return strings.Map(func(r rune) rune {
		if r == 0xFE0F {
			return -1
		}
		return r
	}, id)
}

func readmeAttr(n *xhtml.Node, key string) (string, bool) {
	for _, a := range n.Attr {
		if a.Namespace == "" && a.Key == key {
			return a.Val, true
		}
	}
	return "", false
}

func (c *readmeCleaner) addLink(n *xhtml.Node, href string, image, badge bool) error {
	if href == "" {
		return nil
	}
	// Rebasing can repeat a long branch name in thousands of short links. Cap
	// the newly allocated URL strings before accumulating them in the tree.
	if len(href) > c.remainingURLs {
		return errReadmeHTMLLimit
	}
	c.remainingURLs -= len(href)
	n.Attr = append(n.Attr, xhtml.Attribute{Key: "href", Val: href})
	if image {
		n.Attr = append(n.Attr, xhtml.Attribute{Key: "data-readme-image", Val: "1"})
	}
	if badge {
		n.Attr = append(n.Attr, xhtml.Attribute{Key: "data-readme-badge", Val: "1"})
	}
	if !strings.HasPrefix(href, "#") {
		n.Attr = append(n.Attr,
			xhtml.Attribute{Key: "target", Val: "_blank"},
			xhtml.Attribute{Key: "rel", Val: "noreferrer noopener"},
		)
	}
	return nil
}

func (c *readmeCleaner) replaceImage(n *xhtml.Node, inAnchor bool) error {
	alt, _ := readmeAttr(n, "alt")
	label := strings.TrimSpace(alt)
	if label == "" {
		label = "图片"
	}
	text := &xhtml.Node{Type: xhtml.TextNode, Data: "[" + label + "]"}
	replacement := text
	if !inAnchor {
		raw, _ := readmeAttr(n, "src")
		if href := c.repo.resolveURL(raw, true); href != "" {
			replacement = &xhtml.Node{Type: xhtml.ElementNode, DataAtom: atom.A, Data: "a"}
			if err := c.addLink(replacement, href, true, false); err != nil {
				return err
			}
			replacement.AppendChild(text)
		}
	}
	n.Parent.InsertBefore(replacement, n)
	n.Parent.RemoveChild(n)
	return nil
}

func readmeTaskCheckbox(n *xhtml.Node) *xhtml.Node {
	kind, _ := readmeAttr(n, "type")
	_, disabled := readmeAttr(n, "disabled")
	if kind != "checkbox" || !disabled {
		return nil
	}
	_, checked := readmeAttr(n, "checked")
	label := "☐"
	if checked {
		label = "☑"
	}
	span := &xhtml.Node{Type: xhtml.ElementNode, DataAtom: atom.Span, Data: "span", Attr: []xhtml.Attribute{
		{Key: "class", Val: "readme-task-checkbox"},
		{Key: "role", Val: "checkbox"},
		{Key: "aria-checked", Val: strconv.FormatBool(checked)},
		{Key: "aria-disabled", Val: "true"},
	}}
	span.AppendChild(&xhtml.Node{Type: xhtml.TextNode, Data: label})
	return span
}

// A README is previewed as if it lived at the root of its repository. The
// repository and branch are validated separately from relative README paths.
type readmeRepository struct {
	name   string
	branch string
	dir    string
}

func readmeRepoPath(p *Project) readmeRepository {
	if p == nil || len(p.FullName) > 512 {
		return readmeRepository{}
	}
	owner, repo, ok := strings.Cut(p.FullName, "/")
	if !ok || !validRepoSegment(owner) || !validRepoSegment(repo) || !validReadmeBranch(p.DefaultBranch) {
		return readmeRepository{}
	}
	return readmeRepository{name: p.FullName, branch: p.DefaultBranch}
}

func validReadmeBranch(branch string) bool {
	if len(branch) == 0 || len(branch) > 1024 || !utf8.ValidString(branch) || branch == "@" ||
		strings.HasSuffix(branch, ".") || strings.Contains(branch, "..") || strings.Contains(branch, "@{") ||
		strings.IndexFunc(branch, func(r rune) bool {
			return unicode.IsControl(r) || unicode.IsSpace(r) || strings.ContainsRune("~^:?*[\\", r)
		}) >= 0 {
		return false
	}
	for part := range strings.SplitSeq(branch, "/") {
		if part == "" || strings.HasPrefix(part, ".") || strings.HasSuffix(part, ".lock") {
			return false
		}
	}
	return true
}

func (repo readmeRepository) resolveURL(raw string, image bool) string {
	if len(raw) == 0 || len(raw) > maxReadmeURLBytes {
		return ""
	}
	if encoded, ok := strings.CutPrefix(raw, "#"); ok {
		id, err := url.PathUnescape(encoded)
		if !image && err == nil {
			cleaned := stripReadmeFragmentNoise(id)
			if validReadmeID(cleaned) {
				return "#" + cleaned
			}
		}
		return ""
	}
	if u, ok := parseWebURL(raw); ok {
		if href := u.String(); len(href) <= maxReadmeURLBytes {
			return href
		}
		return ""
	}
	if repo.name == "" || strings.HasPrefix(raw, "//") || strings.ContainsRune(raw, '\\') ||
		strings.IndexFunc(raw, func(r rune) bool { return unicode.IsControl(r) || unicode.IsSpace(r) }) >= 0 {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil || u.IsAbs() || u.Host != "" || u.Path == "" {
		return ""
	}

	var parts []string
	if repo.dir != "" && repo.dir != "." && !strings.HasPrefix(u.Path, "/") {
		parts = strings.Split(repo.dir, "/")
	}
	for escaped := range strings.SplitSeq(u.EscapedPath(), "/") {
		part, err := url.PathUnescape(escaped)
		if err != nil || !utf8.ValidString(part) || strings.ContainsAny(part, "/\\") || strings.IndexFunc(part, unicode.IsControl) >= 0 {
			return ""
		}
		switch part {
		case "", ".":
		case "..":
			// Resolve parent paths only inside the repository, never in GitHub's
			// outer owner/repository path or the branch prefix.
			if len(parts) > 0 {
				parts = parts[:len(parts)-1]
			}
		default:
			parts = append(parts, part)
		}
	}
	if image && len(parts) == 0 {
		return ""
	}

	trailingSlash := strings.HasSuffix(u.Path, "/")
	view := "blob"
	if len(parts) == 0 || trailingSlash || path.Base(u.Path) == "." || path.Base(u.Path) == ".." {
		view = "tree"
	}
	host, prefix := "github.com", "/"+repo.name+"/"+view+"/"+repo.branch
	if image {
		host, prefix = "raw.githubusercontent.com", "/"+repo.name+"/"+repo.branch
	}
	u.Scheme, u.Host, u.RawPath = "https", host, ""
	u.Path = prefix
	if len(parts) > 0 {
		u.Path += "/" + strings.Join(parts, "/")
	}
	if trailingSlash {
		u.Path += "/"
	}
	href := u.String()
	if _, ok := parseWebURL(href); ok {
		return href
	}
	return ""
}
