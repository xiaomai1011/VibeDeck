package deck

import (
	"net/http"
	"slices"
	"time"
)

// mergeProject preserves user fields and applies each GitHub representation independently.
func mergeProject(repo ghRepo, repoMeta FetchMeta, detail repoDetail, old *Project, now time.Time) *Project {
	fields := previousFields(old)
	moved := detail.moved.Meta.Status == FetchMoved
	unverifiedMove := detail.redirected && !moved
	if moved {
		repo, repoMeta = detail.moved.Value, detail.moved.Meta
	} else if unverifiedMove {
		if old == nil {
			// The list has the only known metadata for this newly seen ID.
			fields.Repo = fields.Repo.observe(repoMeta, now)
		}
		repoMeta = detail.moved.Meta
	}
	fields.Repo = fields.Repo.observe(repoMeta, now)
	if detail.redirected {
		// Discard representations read from a route that moved mid-round.
		readmeMeta := detail.readme.Meta
		meta := FetchMeta{Status: FetchUnavailable, Message: "仓库发生重定向，已保留旧内容。"}
		detail = repoDetail{readme: FetchResult[string]{Meta: meta}, languages: FetchResult[map[string]int64]{Meta: meta}, history: FetchResult[commitHistory]{Meta: meta}, releases: FetchResult[[]Release]{Meta: meta}}
		if unverifiedMove && readmeMeta.HTTPStatus == http.StatusNotFound {
			detail.readme.Meta = readmeMeta
		}
	}
	fields.Readme = fields.Readme.observe(detail.readme.Meta, now)
	fields.Languages = fields.Languages.observe(detail.languages.Meta, now)
	fields.Commits = fields.Commits.observe(detail.history.Meta, now)
	fields.Releases = fields.Releases.observe(detail.releases.Meta, now)
	if unverifiedMove && old != nil {
		kept := *old
		kept.Fields = &fields
		kept.Upstream = mergedForkUpstream(kept.Fork, kept.Upstream, nil)
		kept.keepUnknownCollections()
		return &kept
	}
	license := ""
	if repo.License != nil {
		license = repo.License.SPDXID
	}
	if license == "NOASSERTION" {
		license = ""
	}
	branch := repo.DefaultBranch
	if branch == "" {
		branch = "main"
	}
	topics := slices.Clone(repo.Topics)
	if topics == nil {
		topics = []string{}
	}
	isNew := old == nil
	if isNew {
		old = &Project{}
	}
	history := applyDetail(commitHistory{commits: old.Commits, activity: old.Activity}, detail.history)
	if detail.history.Meta.action() == ActionClearConfirmed {
		history = commitHistory{[]Commit{}, make([]int, 12)}
	}
	languages := applyDetail(old.Languages, detail.languages)
	if detail.languages.Meta.action() == ActionClearConfirmed {
		languages = map[string]int64{}
	}
	releases := applyDetail(old.Releases, detail.releases)
	if detail.releases.Meta.action() == ActionClearConfirmed {
		releases = []Release{}
	}
	primaryLanguage := repo.Language
	if primaryLanguage == "" && detail.languages.Meta.action() != ActionReplace && detail.languages.Meta.action() != ActionClearConfirmed {
		// A missing primary language alone should not put a project in the
		// dashboard's unlabeled bucket when its language fetch also failed.
		primaryLanguage = old.Language
	}
	p := &Project{
		ID: repo.ID, Name: repo.Name, FullName: repo.FullName,
		Description: repo.Description, URL: repo.HTMLURL, Homepage: repo.Homepage,
		Language: primaryLanguage, Languages: languages, Topics: topics,
		Stars: repo.Stars, Forks: repo.Forks, OpenIssues: repo.OpenIssues,
		SizeKB: repo.SizeKB, License: license, DefaultBranch: branch,
		Private: repo.Private, Fork: repo.Fork, Archived: repo.Archived,
		Upstream:  mergedForkUpstream(repo.Fork, old.Upstream, detail.upstream),
		CreatedAt: repo.CreatedAt, UpdatedAt: repo.UpdatedAt, PushedAt: repo.PushedAt,
		Readme: applyDetail(old.Readme, detail.readme), Commits: history.commits, Activity: history.activity,
		Releases: releases,
		Stage:    old.Stage, Tags: slices.Clone(old.Tags), Notes: old.Notes, NextStep: old.NextStep, Pinned: old.Pinned,
		Focus: old.Focus, Blocked: old.Blocked, BlockerNote: old.BlockerNote, LocalPath: old.LocalPath,
		Health: old.Health, HealthGrade: old.HealthGrade, HealthVerified: old.HealthVerified, Fields: &fields,
	}
	p.keepUnknownCollections()
	if isNew {
		p.Stage, p.Tags = inferStage(p), autoTags(p)
	}
	return p
}

func mergedForkUpstream(fork bool, old, fetched *ForkUpstream) *ForkUpstream {
	if !fork {
		return nil
	}
	if fetched != nil || old == nil {
		return fetched
	}
	stale := *old
	stale.Quality = QualityStale
	return &stale
}

func applyDetail[T any](old T, fetched FetchResult[T]) T {
	switch fetched.Meta.action() {
	case ActionReplace:
		return fetched.Value
	case ActionClearConfirmed:
		var zero T
		return zero
	default:
		return old
	}
}

func inferStage(p *Project) Stage {
	switch {
	case p.Archived:
		return StagePaused
	case len(p.Releases) > 0:
		return StageReleased
	case p.Fork:
		return StageMaintaining
	case !p.PushedAt.IsZero() && time.Since(p.PushedAt) < 30*24*time.Hour:
		return StageBuilding
	default:
		return StageIdea
	}
}

func autoTags(p *Project) []string {
	tags := make([]string, 0, 3)
	if p.Language != "" {
		tags = append(tags, p.Language)
	}
	if p.Fork {
		tags = append(tags, "Fork")
	}
	if p.Private {
		tags = append(tags, "私有")
	}
	if p.Archived {
		tags = append(tags, "已归档")
	}
	return tags
}
