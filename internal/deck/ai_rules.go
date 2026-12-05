package deck

import (
	"path"
	"strings"
)

const (
	maxAIRuleBytes         = 128 * 1024
	maxAIRulesPerDirectory = 5
)

var rootAIRulePaths = [...]string{
	"CLAUDE.md", "AGENTS.md", ".cursorrules", ".windsurfrules", ".github/copilot-instructions.md", "GEMINI.md",
}

var aiRuleDirectories = [...]string{".cursor/rules", ".agents/rules"}

func isAIRuleName(name string) bool {
	if strings.ContainsAny(name, "/\\:") {
		return false
	}
	ext := path.Ext(name)
	return ext == ".md" || ext == ".mdc"
}

func readLocalAIRuleFiles(localPath string) []AIRuleFile {
	return scanLocalAIRuleFiles(localPath, false)
}

func renderAIRuleFiles(p *Project, rules []AIRuleFile) {
	if len(rules) == 0 {
		return
	}
	base := &Project{DefaultBranch: p.DefaultBranch}
	if u, ok := parseWebURL(p.URL); ok && strings.EqualFold(u.Host, "github.com") {
		base.FullName = strings.Trim(u.Path, "/")
	}
	for i := range rules {
		rule := &rules[i]
		rule.RenderHTML, _ = renderRepositoryMarkdown(rule.Content, base, path.Dir(rule.Path))
	}
}
