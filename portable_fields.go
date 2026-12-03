package main

import (
	"errors"
	"net/url"
	"strconv"
	"strings"
	"unicode"
)

// parseWebURL restricts external navigation to absolute web addresses. A URL
// cannot supply credentials or contain characters interpreted differently by
// Go, the browser, and the desktop shell.
func parseWebURL(raw string) (*url.URL, bool) {
	if len(raw) == 0 || len(raw) > 4096 || strings.ContainsRune(raw, '\\') || strings.IndexFunc(raw, func(r rune) bool {
		return unicode.IsControl(r) || unicode.IsSpace(r)
	}) >= 0 {
		return nil, false
	}
	u, err := url.Parse(raw)
	if err != nil || u.Opaque != "" || u.User != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Hostname() == "" {
		return nil, false
	}
	if port := u.Port(); port != "" || strings.HasSuffix(u.Host, ":") {
		n, err := strconv.ParseUint(port, 10, 16)
		if err != nil || n == 0 {
			return nil, false
		}
	}
	return u, true
}

func validOptionalWebURL(raw string) bool {
	if raw == "" {
		return true
	}
	_, ok := parseWebURL(raw)
	return ok
}

func validatePortableWorkspaceFields(s *appState) error {
	if !validOptionalWebURL(s.User.AvatarURL) || !workspaceTextFits(s.Settings.Username, 100) ||
		!workspaceTextFits(s.User.Login, 100) || !workspaceTextFits(s.User.Name, 256) || !workspaceTextFits(s.User.Bio, 4096) {
		return errors.New("导入的账号资料超出范围或链接无效")
	}
	for _, projects := range [][]*Project{s.Projects, s.ExampleArchive} {
		for _, p := range projects {
			if err := validatePortableProject(p); err != nil {
				return err
			}
		}
	}
	for _, item := range s.Inbox {
		if !validOptionalWebURL(item.URL) {
			return errors.New("导入的记录链接无效")
		}
	}
	return nil
}

func validatePortableProject(p *Project) error {
	if !workspaceTextFits(p.Name, 256) || !workspaceTextFits(p.FullName, 512) || !workspaceTextFits(p.Description, 4096) ||
		!workspaceTextFits(p.Language, 128) || !workspaceTextFits(p.License, 128) || !workspaceTextFits(p.DefaultBranch, 1024) ||
		!validOptionalWebURL(p.URL) || !validOptionalWebURL(p.Homepage) {
		return errors.New("导入的项目资料超出范围或链接无效")
	}
	for _, topic := range p.Topics {
		if !workspaceTextFits(topic, 128) {
			return errors.New("导入的项目主题超出范围")
		}
	}
	for name := range p.Languages {
		if !workspaceTextFits(name, 128) {
			return errors.New("导入的项目语言超出范围")
		}
	}
	for _, commit := range p.Commits {
		if !workspaceTextFits(commit.SHA, 128) || !workspaceTextFits(commit.Message, 256*1024) ||
			!workspaceTextFits(commit.Author, 256) || !validOptionalWebURL(commit.URL) {
			return errors.New("导入的提交记录超出范围或链接无效")
		}
	}
	for _, release := range p.Releases {
		if !workspaceTextFits(release.Tag, 1024) || !workspaceTextFits(release.Name, 1024) || !validOptionalWebURL(release.URL) {
			return errors.New("导入的发行记录超出范围或链接无效")
		}
	}
	return nil
}
