package main

import (
	"fmt"
	"sort"
	"time"
)

// ScoreProject computes a 0–100 health score and the parts it is made of.
// The score rewards recent work, a little traction, a complete repository
// page, and commits in the last month. It is deliberately simple and
// explainable: every point the user sees has a reason.
func ScoreProject(p *Project, now time.Time) (int, string, []HealthPart) {
	days := daysSince(p.PushedAt, now)

	recency := 0
	switch {
	case days <= 7:
		recency = 40
	case days <= 30:
		recency = 34
	case days <= 90:
		recency = 26
	case days <= 180:
		recency = 16
	default:
		recency = 6
	}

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
	traction = min(20, traction+min(4, p.Forks*2))

	docs := 0
	if len(p.Description) >= 8 {
		docs += 7
	}
	if len(p.Readme) >= 200 {
		docs += 7
	}
	if p.License != "" {
		docs += 4
	}
	if len(p.Topics) > 0 || len(p.Tags) > 0 {
		docs += 4
	}
	if p.Homepage != "" {
		docs += 3
	}

	recentCommits := 0
	cutoff := now.AddDate(0, 0, -30)
	for _, c := range p.Commits {
		if c.Date.After(cutoff) {
			recentCommits++
		}
	}
	activity := 2
	switch {
	case recentCommits >= 8:
		activity = 15
	case recentCommits >= 4:
		activity = 12
	case recentCommits >= 1:
		activity = 8
	}

	score := recency + traction + docs + activity
	if p.Archived {
		score = min(score, 45)
	} else if p.Stage == StagePaused {
		// A paused project may still have a great README and old stars, but it
		// should not outrank work the user is actively moving forward.
		score = min(score, 55)
	}

	parts := []HealthPart{
		{Key: "recency", Label: "最近更新", Score: recency, Max: 40, Detail: humanDays(days)},
		{Key: "traction", Label: "社区反馈", Score: traction, Max: 20, Detail: fmt.Sprintf("%d stars · %d forks", p.Stars, p.Forks)},
		{Key: "docs", Label: "资料完整", Score: docs, Max: 25, Detail: docsDetail(p)},
		{Key: "activity", Label: "近月提交", Score: activity, Max: 15, Detail: fmt.Sprintf("最近 30 天 %d 次提交", recentCommits)},
	}
	return score, grade(score), parts
}

func docsDetail(p *Project) string {
	n := 0
	for _, ok := range []bool{len(p.Description) >= 8, len(p.Readme) >= 200, p.License != "", len(p.Topics) > 0 || len(p.Tags) > 0, p.Homepage != ""} {
		if ok {
			n++
		}
	}
	return fmt.Sprintf("%d/5 项资料齐全", n)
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

func daysSince(t, now time.Time) int {
	if t.IsZero() {
		return 9999
	}
	d := now.Sub(t).Hours() / 24
	if d < 0 {
		return 0
	}
	return int(d)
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

// computeHealth fills the score on every project.
func computeHealth(projects []*Project, now time.Time) {
	for _, p := range projects {
		if p.Languages == nil {
			p.Languages = map[string]int64{}
		}
		if p.Tags == nil {
			p.Tags = []string{}
		}
		if p.Topics == nil {
			p.Topics = []string{}
		}
		if p.Commits == nil {
			p.Commits = []Commit{}
		}
		if p.Releases == nil {
			p.Releases = []Release{}
		}
		if p.Activity == nil {
			p.Activity = make([]int, 12)
		}
		p.Health, p.HealthGrade, _ = ScoreProject(p, now)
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
		stats.Stars += p.Stars
		stats.TotalForks += p.Forks
		stats.OpenIssues += p.OpenIssues

		days := daysSince(p.PushedAt, now)
		if days <= 30 {
			stats.Active30++
		}
		if days > 60 {
			stats.Stale60++
		}
		if p.OpenIssues > 0 || days > 60 || p.Health < 60 {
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
			tagCount[tag]++
		}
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
	for name, count := range tagCount {
		stats.Tags = append(stats.Tags, TagStat{Name: name, Count: count})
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
