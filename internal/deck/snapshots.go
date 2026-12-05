package deck

import (
	"cmp"
	"slices"
	"time"
)

const (
	maxHealthSnapshotDays = 90
	maxHealthTrendDays    = 14
)

type startupSyncKey struct{}

type healthSnapshotKey struct {
	projectID int64
	date      string
}

func recordHealthSnapshots(existing []HealthSnapshot, projects []*Project, now time.Time, trigger string) []HealthSnapshot {
	now = now.UTC()
	date := now.Format(time.DateOnly)
	byDay := make(map[healthSnapshotKey]HealthSnapshot, len(existing))
	for _, point := range existing {
		byDay[healthSnapshotKey{point.ProjectID, point.Date}] = point
	}
	for _, p := range projects {
		if p == nil || p.ID <= 0 || isDisplayExample(p) || p.HistoricalExample == historicalExamplePending ||
			evaluateLegacyHealth(p, now).Quality != legacyHealthComplete {
			continue
		}
		byDay[healthSnapshotKey{p.ID, date}] = HealthSnapshot{
			ProjectID: p.ID, Date: date, CapturedAt: now, Trigger: trigger,
			Health: snapshotHealth{Score: p.Health, Grade: p.HealthGrade, Quality: legacyHealthComplete, Known: true,
				KnownWeight: legacyHealthMaxWeight, MaxWeight: legacyHealthMaxWeight, ComputedAt: now},
			Reach: snapshotReach{
				Stars:      snapshotMetricInt{Value: p.Stars, Known: true},
				Forks:      snapshotMetricInt{Value: p.Forks, Known: true},
				OpenIssues: snapshotMetricInt{Value: p.OpenIssues, Known: true},
			},
			Momentum: snapshotMomentum{Commits30: snapshotMetricInt{Value: recentCommitCount(p, now), Known: true}},
		}
	}
	ordered := make([]HealthSnapshot, 0, len(byDay))
	for _, point := range byDay {
		ordered = append(ordered, point)
	}
	slices.SortFunc(ordered, func(a, b HealthSnapshot) int {
		if dates := cmp.Compare(a.Date, b.Date); dates != 0 {
			return dates
		}
		return cmp.Compare(a.ProjectID, b.ProjectID)
	})
	// Keep the latest samples first when either retention limit is reached.
	counts := make(map[int64]int)
	kept := len(ordered)
	for i := len(ordered) - 1; i >= 0 && len(ordered)-kept < maxWorkspaceSnapshots; i-- {
		point := ordered[i]
		if counts[point.ProjectID] < maxHealthSnapshotDays {
			counts[point.ProjectID]++
			kept--
			ordered[kept] = point
		}
	}
	clear(ordered[:kept])
	return ordered[kept:]
}

func (card *ProjectCard) setHealthTrend(trend []HealthPoint) {
	card.HealthTrend = trend
	if len(trend) >= 2 {
		card.HealthDelta = trend[len(trend)-1].Score - trend[len(trend)-2].Score
		card.HealthDeltaKnown = true
	}
}

// Only complete scores are comparable. Older workspace records can contain
// partial or stale scores, and imported snapshots need not be in date order.
func healthTrends(snapshots []HealthSnapshot, projectID int64) map[int64][]HealthPoint {
	trends := make(map[int64][]HealthPoint)
	for _, snapshot := range snapshots {
		if snapshot.Health.Quality != legacyHealthComplete || projectID != 0 && snapshot.ProjectID != projectID {
			continue
		}
		trend := trends[snapshot.ProjectID]
		point := HealthPoint{Date: snapshot.Date, Score: snapshot.Health.Score}
		i, _ := slices.BinarySearchFunc(trend, point, func(a, b HealthPoint) int { return cmp.Compare(a.Date, b.Date) })
		if len(trend) == maxHealthTrendDays {
			if i == 0 {
				continue
			}
			copy(trend[:i-1], trend[1:i])
			trend[i-1] = point
		} else {
			trend = slices.Insert(trend, i, point)
		}
		trends[snapshot.ProjectID] = trend
	}
	return trends
}
