package deck

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

const (
	legacyHealthComplete = "complete"
	legacyHealthPartial  = "partial"
	legacyHealthStale    = "stale"
	legacyHealthUnknown  = "unknown"

	legacyHealthMaxWeight = 100
	legacyHealthMinWeight = 50
)

type legacyHealthEvaluation struct {
	Score       int
	Grade       string
	Quality     string
	KnownWeight int
	Parts       []HealthPart
	verified    bool
}

// ScoreProject returns the legacy score, grade, and evidence breakdown. A
// missing grade means the aggregate does not have verified full coverage.
func ScoreProject(p *Project, now time.Time) (int, string, []HealthPart) {
	evaluation := evaluateLegacyHealth(p, now)
	return evaluation.Score, evaluation.Grade, evaluation.Parts
}

// evaluateLegacyHealth uses the original four weights. Only complete, current
// evidence earns a new grade. Low coverage leaves just the evidence breakdown.
func evaluateLegacyHealth(p *Project, now time.Time) legacyHealthEvaluation {
	fields := previousFields(p)
	repo, readme, commits := fields.Repo.Quality, fields.Readme.Quality, fields.Commits.Quality
	activity := activityHealthPart(p, commits, now)
	parts := []HealthPart{
		recencyHealthPart(p, repo, now),
		tractionHealthPart(p, repo),
		docsHealthPart(p, repo, readme),
		activity,
	}

	evaluation := legacyHealthEvaluation{Quality: legacyHealthUnknown, Parts: parts}
	points := 0
	for _, part := range parts {
		points += part.Score
		evaluation.KnownWeight += part.Max
	}
	if evaluation.KnownWeight < legacyHealthMinWeight {
		return evaluation
	}

	evaluation.Score = (points*legacyHealthMaxWeight + evaluation.KnownWeight/2) / evaluation.KnownWeight
	stale := repo == QualityStale || readme == QualityStale || (commits == QualityStale && activity.Max > 0)
	switch {
	case stale:
		evaluation.Quality = legacyHealthStale
		// A failed refresh may keep a previously verified full aggregate.
		// A matching legacy grade alone could have come from partial inputs.
		if evaluation.KnownWeight == legacyHealthMaxWeight && p.HealthVerified &&
			p.Health >= 0 && p.Health <= legacyHealthMaxWeight && p.HealthGrade == grade(p.Health) {
			evaluation.Score, evaluation.verified = p.Health, true
		}
	case evaluation.KnownWeight == legacyHealthMaxWeight:
		evaluation.Quality, evaluation.verified = legacyHealthComplete, true
	default:
		evaluation.Quality = legacyHealthPartial
	}
	if !evaluation.verified {
		// A perfect result requires verified evidence for the full score.
		evaluation.Score = min(evaluation.Score, legacyHealthMaxWeight-1)
	}
	if p.Archived {
		evaluation.Score = min(evaluation.Score, 45)
	} else if p.Stage == StagePaused {
		evaluation.Score = min(evaluation.Score, 55)
	}
	if evaluation.verified {
		evaluation.Grade = grade(evaluation.Score)
	}
	return evaluation
}

func recencyHealthPart(p *Project, quality DataQuality, now time.Time) HealthPart {
	part := HealthPart{Key: "recency", Label: "最近更新", Max: 40}
	if !healthFieldUsable(quality) {
		return fieldHealthPart(part, quality)
	}
	days, known := elapsedProjectDays(p.PushedAt, now)
	if !known {
		return fieldHealthPart(part, QualityUnknown)
	}
	switch {
	case days <= 7:
		part.Score = 40
	case days <= 30:
		part.Score = 34
	case days <= 90:
		part.Score = 26
	case days <= 180:
		part.Score = 16
	default:
		part.Score = 6
	}
	part.Detail = humanDays(days)
	return fieldHealthPart(part, quality)
}

func tractionHealthPart(p *Project, quality DataQuality) HealthPart {
	traction := 4
	switch {
	case p.Stars >= 50:
		traction = 20
	case p.Stars >= 10:
		traction = 18
	case p.Stars >= 5:
		traction = 15
	case p.Stars >= 1:
		traction = 10
	}
	traction = min(20, traction+min(2, p.Forks)*2)
	return fieldHealthPart(HealthPart{
		Key: "traction", Label: "社区反馈", Score: traction, Max: 20,
		Detail: fmt.Sprintf("%d stars · %d forks", p.Stars, p.Forks),
	}, quality)
}

func activityHealthPart(p *Project, quality DataQuality, now time.Time) HealthPart {
	part := HealthPart{Key: "activity", Label: "近月提交", Max: 15}
	if !healthFieldUsable(quality) {
		return fieldHealthPart(part, quality)
	}
	if quality == QualityStale && len(p.Commits) == 0 && hasActivity(p.Activity) {
		// A legacy weekly histogram cannot confirm the rolling 30-day count.
		return fieldHealthPart(part, QualityUnknown)
	}
	recentCommits := 0
	cutoff := now.AddDate(0, 0, -30)
	for _, c := range p.Commits {
		if !validProjectTimestamp(c.Date, now) {
			return fieldHealthPart(part, QualityUnknown)
		}
		if c.Date.After(cutoff) {
			recentCommits++
		}
	}
	part.Score = 2
	switch {
	case recentCommits >= 8:
		part.Score = 15
	case recentCommits >= 4:
		part.Score = 12
	case recentCommits >= 1:
		part.Score = 8
	}
	part.Detail = fmt.Sprintf("最近 30 天 %d 次提交", recentCommits)
	return fieldHealthPart(part, quality)
}

func healthFieldUsable(quality DataQuality) bool {
	return quality == QualityConfirmed || quality == QualityStale
}

func healthFieldNote(quality DataQuality) string {
	switch quality {
	case QualityConfirmed:
		return ""
	case QualityStale:
		return "上次同步的数据"
	case QualityNotApplicable:
		return "不适用"
	default:
		return "数据未知"
	}
}

func fieldHealthPart(part HealthPart, quality DataQuality) HealthPart {
	if !healthFieldUsable(quality) {
		part.Score, part.Max, part.Detail = 0, 0, healthFieldNote(quality)
	} else if note := healthFieldNote(quality); note != "" {
		part.Detail += " · " + note
	}
	return part
}

func docsHealthPart(p *Project, repo, readme DataQuality) HealthPart {
	part := HealthPart{Key: "docs", Label: "资料完整"}
	repoUsable := healthFieldUsable(repo)
	complete, known := 0, 0
	for _, check := range [...]struct {
		weight      int
		usable, met bool
	}{
		{7, repoUsable, len(p.Description) >= 8},
		{7, healthFieldUsable(readme), len(p.Readme) >= 200},
		{4, repoUsable, p.License != ""},
		{4, repoUsable, len(p.Topics) > 0},
		{3, repoUsable, p.Homepage != ""},
	} {
		if !check.usable {
			continue
		}
		known++
		part.Max += check.weight
		if check.met {
			complete++
			part.Score += check.weight
		}
	}
	if known > 0 {
		part.Detail = fmt.Sprintf("%d/%d 项资料齐全", complete, known)
	}
	for _, field := range [...]struct {
		name    string
		quality DataQuality
	}{{"仓库资料", repo}, {"README", readme}} {
		if note := healthFieldNote(field.quality); note != "" {
			if part.Detail != "" {
				part.Detail += " · "
			}
			part.Detail += field.name + "：" + note
		}
	}
	return part
}

func grade(score int) string {
	switch {
	case score >= 85:
		return "A"
	case score >= 70:
		return "B"
	case score >= 55:
		return "C"
	case score >= 40:
		return "D"
	default:
		return "E"
	}
}

func validProjectTimestamp(t, now time.Time) bool {
	// Ignore zero and epoch placeholders as well as dates beyond the clock.
	return t.After(time.Unix(0, 0)) && !t.After(now)
}

func elapsedProjectDays(t, now time.Time) (int, bool) {
	if !validProjectTimestamp(t, now) {
		return 0, false
	}
	return int(now.Sub(t) / (24 * time.Hour)), true
}

// recencyDays reports only confirmed push evidence for workspace statistics.
func recencyDays(p *Project, now time.Time) (int, bool) {
	if previousFields(p).Repo.Quality != QualityConfirmed {
		return 0, false
	}
	return elapsedProjectDays(p.PushedAt, now)
}

// recentCommitCount counts the last 30 days only when commit evidence is
// usable and every timestamp is valid; partial or future-dated data is
// treated as unknown rather than zero.
func recentCommitCount(p *Project, now time.Time) int {
	if !healthFieldUsable(previousFields(p).Commits.Quality) {
		return 0
	}
	cutoff := now.AddDate(0, 0, -30)
	count := 0
	for _, commit := range p.Commits {
		if !validProjectTimestamp(commit.Date, now) {
			return 0
		}
		if commit.Date.After(cutoff) {
			count++
		}
	}
	return count
}

// maintenanceStatus describes momentum independently of stars and archived
// lifecycle state. A confirmed recent push or current commit activity is the
// strongest signal; otherwise the last push date distinguishes steady work
// from a drifting project.
func maintenanceStatus(p *Project, now time.Time) MaintenanceStatus {
	switch {
	case p.Archived:
		return MaintenanceArchived
	case p.Blocked:
		return MaintenanceBlocked
	case p.Stage == StagePaused:
		return MaintenancePaused
	}
	commits30 := recentCommitCount(p, now)
	if days, confirmed := recencyDays(p, now); confirmed {
		switch {
		case days <= 30 || commits30 > 0:
			return MaintenanceActive
		case days <= 90:
			return MaintenanceSteady
		default:
			return MaintenanceDrifting
		}
	}
	if commits30 > 0 {
		return MaintenanceActive
	}
	return MaintenanceUnknown
}

const inactiveDaysThreshold = 60

func needsAttention(p *Project, evaluation legacyHealthEvaluation, now time.Time) bool {
	if p.Archived || p.Stage == StagePaused {
		return false
	}
	if evaluation.Quality == legacyHealthComplete && evaluation.Score < 60 {
		return true
	}
	// GitHub's open_issues_count also includes pull requests. It cannot
	// establish that a repository needs attention on its own.
	days, confirmed := recencyDays(p, now)
	return confirmed && days > inactiveDaysThreshold
}

func humanDays(days int) string {
	switch {
	case days == 0:
		return "今天有更新"
	case days == 1:
		return "昨天有更新"
	case days < 7:
		return fmt.Sprintf("%d 天前更新", days)
	case days < 30:
		return fmt.Sprintf("%d 周前更新", days/7)
	case days < 365:
		return fmt.Sprintf("%d 个月前更新", days/30)
	default:
		return "一年以上未更新"
	}
}

// computeHealth fills the cached score on projects in the staged state.
func computeHealth(projects []*Project, now time.Time) {
	for _, p := range projects {
		previousVerified := p.HealthVerified && p.Health >= 0 && p.Health <= legacyHealthMaxWeight && p.HealthGrade == grade(p.Health)
		if p.Tags == nil {
			p.Tags = []string{}
		}
		if p.Topics == nil {
			p.Topics = []string{}
		}
		// Keep the legacy defaults, but never turn unknown detail into a
		// known-empty collection on a project with explicit field evidence.
		if p.Fields == nil || p.Fields.Languages.Quality == QualityConfirmed {
			if p.Languages == nil {
				p.Languages = map[string]int64{}
			}
		}
		if p.Fields == nil || p.Fields.Commits.Quality == QualityConfirmed {
			if p.Commits == nil {
				p.Commits = []Commit{}
			}
			if p.Activity == nil {
				p.Activity = make([]int, 12)
			}
		}
		if p.Fields == nil || p.Fields.Releases.Quality == QualityConfirmed {
			if p.Releases == nil {
				p.Releases = []Release{}
			}
		}
		evaluation := evaluateLegacyHealth(p, now)
		// Unknown or partial evidence must not erase a previously verified
		// score. Keep it until a later complete evaluation replaces it.
		if evaluation.verified || !previousVerified {
			p.Health, p.HealthGrade, p.HealthVerified = evaluation.Score, evaluation.Grade, evaluation.verified
		}
	}
}

// ComputeStats summarizes the workspace for the dashboard.
func ComputeStats(projects []*Project, now time.Time) Stats {
	stats := Stats{
		Total:     len(projects),
		Languages: []LanguageStat{},
		Stages:    []StageStat{},
		Tags:      []TagStat{},
	}
	langBytes := map[string]int64{}
	langCount := map[string]int{}
	stageCount := map[Stage]int{}
	tagCount := map[string]int{}
	tagLabel := map[string]string{}
	totalHealth := 0
	for _, p := range projects {
		if p.Private {
			stats.Private++
		} else {
			stats.Public++
		}
		if p.Fork {
			stats.Forks++
		}
		if p.Pinned {
			stats.Pinned++
		}
		if p.Focus {
			stats.Focused++
		}
		if p.Blocked {
			stats.Blocked++
		}
		if p.LocalPath != "" {
			stats.LocalBound++
		}
		if p.isRemoteMissing() {
			stats.RemoteMissing++
		}
		if previousFields(p).Repo.Quality == QualityConfirmed {
			stats.RepoMetricsCount++
			stats.Stars += p.Stars
			stats.TotalForks += p.Forks
			stats.OpenIssues += p.OpenIssues
		}

		if days, confirmed := recencyDays(p, now); confirmed {
			stats.ActivityEvaluated++
			if days <= 30 {
				stats.Active30++
			}
			if days > inactiveDaysThreshold {
				stats.Stale60++
			}
		}
		evaluation := evaluateLegacyHealth(p, now)
		if evaluation.Quality == legacyHealthComplete {
			stats.HealthEvaluated++
			totalHealth += evaluation.Score
		}
		if needsAttention(p, evaluation, now) {
			stats.NeedsAttention++
		}

		// The language map is a byte breakdown, which makes a large fork look
		// like the main technology of the whole desk (a 296 MB vendor dump
		// can drown out four small Go tools). The dashboard instead counts
		// each project's primary language, so "what am I actually building?"
		// stays legible. Byte totals are still kept for the detail view.
		name := p.Language
		if name == "" {
			name = "未标注"
		}
		langCount[name]++
		if p.Language != "" {
			langBytes[name] += p.Languages[p.Language]
		}
		stageCount[p.Stage]++
		for _, tag := range p.Tags {
			key := strings.ToLower(tag)
			tagCount[key]++
			if _, ok := tagLabel[key]; !ok {
				tagLabel[key] = tag
			}
		}
	}

	if stats.HealthEvaluated > 0 {
		stats.AverageHealth = (totalHealth + stats.HealthEvaluated/2) / stats.HealthEvaluated
	}
	for name, count := range langCount {
		percent := float64(count) / float64(max(1, len(projects))) * 100
		stats.Languages = append(stats.Languages, LanguageStat{
			Name: name, Bytes: langBytes[name], Count: count, Percent: percent,
		})
	}
	sort.Slice(stats.Languages, func(i, j int) bool {
		if stats.Languages[i].Count == stats.Languages[j].Count {
			return stats.Languages[i].Bytes > stats.Languages[j].Bytes
		}
		return stats.Languages[i].Count > stats.Languages[j].Count
	})

	for _, stage := range stageOrder {
		stats.Stages = append(stats.Stages, StageStat{Stage: stage, Count: stageCount[stage]})
	}
	for key, count := range tagCount {
		stats.Tags = append(stats.Tags, TagStat{Name: tagLabel[key], Count: count})
	}
	sort.Slice(stats.Tags, func(i, j int) bool {
		if stats.Tags[i].Count == stats.Tags[j].Count {
			return stats.Tags[i].Name < stats.Tags[j].Name
		}
		return stats.Tags[i].Count > stats.Tags[j].Count
	})
	if len(stats.Tags) > 12 {
		stats.Tags = stats.Tags[:12]
	}
	return stats
}
