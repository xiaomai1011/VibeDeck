package deck

import (
	"strings"
	"testing"
	"time"
)

func af1HealthFields(repo, readme, commits DataQuality) *ProjectFieldStates {
	return &ProjectFieldStates{
		Repo: FieldState{Quality: repo}, Readme: FieldState{Quality: readme}, Commits: FieldState{Quality: commits},
	}
}

func TestAF1HealthHidesGradeAndPerfectScoreOnIncompleteEvidence(t *testing.T) {
	now := fixedNow()
	p := &Project{
		PushedAt: now, Stars: 100, Description: "a complete description", License: "MIT",
		Topics: []string{"go"}, Homepage: "https://example.com", Readme: strings.Repeat("x", 200),
		Fields: af1HealthFields(QualityConfirmed, QualityUnknown, QualityUnknown),
	}
	score, letter, parts := ScoreProject(p, now)
	if score <= 0 || score >= 100 || letter != "" {
		t.Errorf("repo-only evaluation = %d/%q, want a partial score below 100 without a grade", score, letter)
	}
	if parts[0].Max != 40 || parts[1].Max != 20 || parts[2].Max != 18 || parts[3].Max != 0 {
		t.Errorf("repo-only part coverage = %+v, want 78 known points", parts)
	}

	p.Fields = af1HealthFields(QualityUnknown, QualityConfirmed, QualityUnknown)
	score, letter, parts = ScoreProject(p, now)
	if score != 0 || letter != "" || parts[2].Score != 7 || parts[2].Max != 7 {
		t.Errorf("README-only evaluation = %d/%q with docs %+v, want no aggregate and the known 7/7 part", score, letter, parts[2])
	}
}

func TestAF1HealthInvalidPushDoesNotEarnRecency(t *testing.T) {
	now := fixedNow()
	for _, tc := range []struct {
		name string
		push time.Time
	}{
		{name: "missing"},
		{name: "year one placeholder", push: time.Date(1, 1, 2, 0, 0, 0, 0, time.UTC)},
		{name: "unix epoch placeholder", push: time.Unix(0, 0).UTC()},
		{name: "future", push: now.AddDate(0, 0, 2)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := &Project{PushedAt: tc.push, Fields: af1HealthFields(QualityConfirmed, QualityConfirmed, QualityConfirmed)}
			_, letter, parts := ScoreProject(p, now)
			if letter != "" || parts[0].Score != 0 || parts[0].Max != 0 || parts[0].Detail != "数据未知" {
				t.Errorf("invalid push earned a grade or recency: %q, %+v", letter, parts[0])
			}
			stats := ComputeStats([]*Project{p}, now)
			if stats.Active30 != 0 || stats.Stale60 != 0 || stats.NeedsAttention != 0 {
				t.Errorf("invalid push counted as activity, inactivity or attention: %+v", stats)
			}
		})
	}
}

func TestAF1AttentionRequiresConfirmedEvidenceAndCountsOnce(t *testing.T) {
	now := fixedNow()
	for _, tc := range []struct {
		name                            string
		project                         *Project
		attention, active30, inactive60 int
	}{
		{
			name: "combined issue and PR count alone",
			project: &Project{PushedAt: now, OpenIssues: 3, Stars: 100, Forks: 5,
				Fields: af1HealthFields(QualityConfirmed, QualityConfirmed, QualityConfirmed)},
			active30: 1,
		},
		{
			name: "confirmed low Health at 45 days",
			project: &Project{PushedAt: now.AddDate(0, 0, -45),
				Fields: af1HealthFields(QualityConfirmed, QualityConfirmed, QualityConfirmed)},
			attention: 1,
		},
		{
			name: "both confirmed reasons still count once",
			project: &Project{PushedAt: now.AddDate(0, 0, -61),
				Fields: af1HealthFields(QualityConfirmed, QualityConfirmed, QualityConfirmed)},
			attention: 1, inactive60: 1,
		},
		{
			name: "confirmed inactivity with partial Health",
			project: &Project{PushedAt: now.AddDate(0, 0, -61),
				Fields: af1HealthFields(QualityConfirmed, QualityUnknown, QualityUnknown)},
			attention: 1, inactive60: 1,
		},
		{
			name: "paused project with both reasons",
			project: &Project{PushedAt: now.AddDate(0, 0, -61), Stage: StagePaused,
				Fields: af1HealthFields(QualityConfirmed, QualityConfirmed, QualityConfirmed)},
			inactive60: 1,
		},
		{
			name: "archived project with both reasons",
			project: &Project{PushedAt: now.AddDate(0, 0, -61), Archived: true,
				Fields: af1HealthFields(QualityConfirmed, QualityConfirmed, QualityConfirmed)},
			inactive60: 1,
		},
		{
			name: "stale repo with an old push",
			project: &Project{PushedAt: now.AddDate(0, 0, -61),
				Fields: af1HealthFields(QualityStale, QualityConfirmed, QualityConfirmed)},
		},
		{
			name:    "unknown repo with an unverified recent push",
			project: &Project{PushedAt: now, Fields: af1HealthFields(QualityUnknown, QualityUnknown, QualityUnknown)},
		},
		{
			name: "only partial Health at 45 days",
			project: &Project{PushedAt: now.AddDate(0, 0, -45),
				Fields: af1HealthFields(QualityConfirmed, QualityUnknown, QualityUnknown)},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			projects := []*Project{tc.project}
			computeHealth(projects, now)
			stats := ComputeStats(projects, now)
			if stats.NeedsAttention != tc.attention || stats.Active30 != tc.active30 || stats.Stale60 != tc.inactive60 {
				t.Errorf("attention = %d, active = %d, inactive = %d; want %d/%d/%d",
					stats.NeedsAttention, stats.Active30, stats.Stale60, tc.attention, tc.active30, tc.inactive60)
			}
		})
	}
}

func TestAF1HealthRejectsInvalidCommitEvidence(t *testing.T) {
	now := fixedNow()
	for _, date := range []time.Time{{}, time.Unix(0, 0), now.AddDate(0, 0, 2)} {
		p := &Project{
			PushedAt: now, Commits: []Commit{{Date: now}, {Date: date}},
			Fields: af1HealthFields(QualityConfirmed, QualityConfirmed, QualityConfirmed),
		}
		evaluation := evaluateLegacyHealth(p, now)
		activity := evaluation.Parts[3]
		if evaluation.Quality != legacyHealthPartial || evaluation.KnownWeight != 85 || evaluation.Grade != "" ||
			activity.Score != 0 || activity.Max != 0 || activity.Detail != "数据未知" {
			t.Errorf("commit date %s produced %+v, want 85/100 coverage and unknown activity", date, evaluation)
		}
	}
}

func TestAF1HealthKeepsOnlyVerifiedStaleGrade(t *testing.T) {
	now := fixedNow()
	p := &Project{
		PushedAt: now, Health: 100, HealthGrade: "A",
		Fields: af1HealthFields(QualityConfirmed, QualityStale, QualityConfirmed),
	}
	evaluation := evaluateLegacyHealth(p, now)
	if evaluation.Quality != legacyHealthStale || evaluation.KnownWeight != 100 || evaluation.Score != 46 || evaluation.Grade != "" {
		t.Errorf("stale health without a verified grade = %+v, want a stale 46 estimate without a grade", evaluation)
	}
	computeHealth([]*Project{p}, now)
	if p.HealthVerified || p.HealthGrade != "" {
		t.Fatalf("staged cache certified stale Health = %d/%q, verified=%t", p.Health, p.HealthGrade, p.HealthVerified)
	}

	p.Fields.Readme.Quality = QualityConfirmed
	computeHealth([]*Project{p}, now)
	p.Fields.Readme.Quality = QualityStale
	evaluation = evaluateLegacyHealth(p, now.AddDate(0, 0, 45))
	if evaluation.Quality != legacyHealthStale || evaluation.KnownWeight != 100 || evaluation.Score != 46 || evaluation.Grade != "D" {
		t.Errorf("stale health with a verified prior = %+v, want stale 46/D", evaluation)
	}

	p.Fields.Commits.Quality = QualityUnknown
	evaluation = evaluateLegacyHealth(p, now.AddDate(0, 0, 45))
	if evaluation.Quality != legacyHealthStale || evaluation.KnownWeight != 85 || evaluation.Score != 35 || evaluation.Grade != "" {
		t.Errorf("stale health with incomplete coverage = %+v, want a stale 35 estimate without a grade", evaluation)
	}
}

func TestAF1StatsAverageAndMetricDenominatorsUseConfirmedEvidence(t *testing.T) {
	now := fixedNow()
	complete := &Project{PushedAt: now, Stars: 10, Forks: 2, OpenIssues: 3,
		Fields: af1HealthFields(QualityConfirmed, QualityConfirmed, QualityConfirmed)}
	low := &Project{PushedAt: now.AddDate(0, 0, -45), OpenIssues: 4, Homepage: "https://example.com",
		Fields: af1HealthFields(QualityConfirmed, QualityConfirmed, QualityConfirmed)}
	partial := &Project{PushedAt: now, Stars: 20, Forks: 1, OpenIssues: 2,
		Fields: af1HealthFields(QualityConfirmed, QualityUnknown, QualityUnknown)}
	stale := &Project{PushedAt: now, Stars: 100, Forks: 100, OpenIssues: 100, Health: 100, HealthGrade: "A", HealthVerified: true,
		Fields: af1HealthFields(QualityStale, QualityConfirmed, QualityConfirmed)}
	unknown := &Project{PushedAt: now, Stars: 100, Forks: 100, OpenIssues: 100, Health: 100, HealthGrade: "A",
		Fields: af1HealthFields(QualityUnknown, QualityUnknown, QualityUnknown)}
	legacy := &Project{ID: 42, PushedAt: now, Stars: 100, Forks: 100, OpenIssues: 100, Health: 100, HealthGrade: "A"}

	stats := ComputeStats([]*Project{complete, low, partial, stale, unknown, legacy}, now)
	if stats.Total != 6 || stats.HealthEvaluated != 2 || stats.AverageHealth != 49 {
		t.Errorf("stats Health = %+v, want rounded mean 49 from confirmed evaluations 62 and 35", stats)
	}
	if stats.RepoMetricsCount != 3 || stats.Stars != 30 || stats.TotalForks != 3 || stats.OpenIssues != 9 {
		t.Errorf("stats repo metrics = %+v, want 30 stars, 3 forks, 9 open issues/PRs over 3 repos", stats)
	}
	if stats.ActivityEvaluated != 3 || stats.Active30 != 2 || stats.NeedsAttention != 1 {
		t.Errorf("stats activity = %+v, want 2 active and 1 needing attention from 3 confirmed push dates", stats)
	}
	stats = ComputeStats([]*Project{partial, stale, unknown, legacy}, now)
	if stats.HealthEvaluated != 0 || stats.AverageHealth != 0 {
		t.Errorf("stats with no complete Health = %+v, want no evaluated average", stats)
	}
}
