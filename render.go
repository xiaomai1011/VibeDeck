package main

import (
	"bytes"
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/renderer/html"
	xhtml "golang.org/x/net/html"
)

var markdown = goldmark.New(
	goldmark.WithExtensions(extension.GFM, extension.Footnote),
	goldmark.WithParserOptions(parser.WithAutoHeadingID()),
	goldmark.WithRendererOptions(html.WithUnsafe()),
)

// RenderReadme turns a repository README into HTML that the detail page can
// show. Relative links and images are rebased to GitHub, because the app
// serves the README from memory, not from the repository.
func RenderReadme(p *Project) string {
	if strings.TrimSpace(p.Readme) == "" {
		return ""
	}
	var buf bytes.Buffer
	if err := markdown.Convert([]byte(p.Readme), &buf); err != nil {
		return ""
	}
	doc, err := xhtml.Parse(strings.NewReader(buf.String()))
	if err != nil {
		return buf.String()
	}
	var body *xhtml.Node
	var find func(*xhtml.Node)
	find = func(n *xhtml.Node) {
		if body != nil {
			return
		}
		if n.Type == xhtml.ElementNode && n.Data == "body" {
			body = n
			return
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			find(c)
		}
	}
	find(doc)
	if body == nil {
		return buf.String()
	}

	cleaner := &readmeCleaner{fullName: p.FullName, branch: p.DefaultBranch}
	cleaner.walk(body)

	var out bytes.Buffer
	for c := body.FirstChild; c != nil; c = c.NextSibling {
		if err := xhtml.Render(&out, c); err != nil {
			return buf.String()
		}
	}
	return out.String()
}

type readmeCleaner struct {
	fullName string
	branch   string
}

var droppedElements = map[string]bool{
	"script": true, "iframe": true, "object": true, "embed": true,
	"form": true, "button": true, "select": true, "textarea": true,
	"style": true, "link": true, "meta": true, "base": true,
}

func (c *readmeCleaner) walk(n *xhtml.Node) {
	for child := n.FirstChild; child != nil; {
		next := child.NextSibling
		if child.Type == xhtml.ElementNode {
			if droppedElements[child.Data] {
				n.RemoveChild(child)
				child = next
				continue
			}
			c.cleanElement(child)
		}
		c.walk(child)
		child = next
	}
}

func (c *readmeCleaner) cleanElement(n *xhtml.Node) {
	attrs := n.Attr[:0]
	for _, a := range n.Attr {
		key := strings.ToLower(a.Key)
		if strings.HasPrefix(key, "on") {
			continue
		}
		if key == "style" && (strings.Contains(strings.ToLower(a.Val), "expression") || strings.Contains(strings.ToLower(a.Val), "javascript:")) {
			continue
		}
		attrs = append(attrs, a)
	}
	n.Attr = attrs

	switch n.Data {
	case "a":
		href := attr(n, "href")
		if href == "" {
			return
		}
		if strings.HasPrefix(href, "#") {
			return
		}
		n.Attr = setAttr(n.Attr, "href", c.rebase(href, false))
		n.Attr = setAttr(n.Attr, "target", "_blank")
		n.Attr = setAttr(n.Attr, "rel", "noreferrer noopener")
	case "img":
		src := attr(n, "src")
		if src == "" {
			return
		}
		n.Attr = setAttr(n.Attr, "src", c.rebase(src, true))
		n.Attr = setAttr(n.Attr, "loading", "lazy")
		n.Attr = setAttr(n.Attr, "decoding", "async")
	case "input":
		n.Attr = setAttr(n.Attr, "disabled", "")
	}
}

func (c *readmeCleaner) rebase(raw string, image bool) string {
	raw = strings.TrimSpace(raw)
	lower := strings.ToLower(raw)
	switch {
	case raw == "":
		return raw
	case strings.HasPrefix(raw, "#"):
		return raw
	case strings.HasPrefix(raw, "//"):
		return "https:" + raw
	case strings.HasPrefix(lower, "http://"), strings.HasPrefix(lower, "https://"), strings.HasPrefix(lower, "mailto:"), strings.HasPrefix(lower, "data:"):
		return raw
	}
	path := strings.TrimPrefix(raw, "./")
	path = strings.TrimPrefix(path, "/")
	host := "https://github.com/" + c.fullName + "/blob/" + c.branch + "/"
	if image {
		host = "https://raw.githubusercontent.com/" + c.fullName + "/" + c.branch + "/"
	}
	return host + path
}

func attr(n *xhtml.Node, name string) string {
	for _, a := range n.Attr {
		if strings.EqualFold(a.Key, name) {
			return a.Val
		}
	}
	return ""
}

func setAttr(attrs []xhtml.Attribute, name, value string) []xhtml.Attribute {
	for i := range attrs {
		if strings.EqualFold(attrs[i].Key, name) {
			attrs[i].Key = name
			attrs[i].Val = value
			return attrs
		}
	}
	return append(attrs, xhtml.Attribute{Key: name, Val: value})
}
