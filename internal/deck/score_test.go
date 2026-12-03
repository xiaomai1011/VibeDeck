package deck

import (
	"strings"
	"testing"
	"time"
	"unicode/utf16"

	"golang.org/x/text/encoding/simplifiedchinese"
)

func fixedNow() time.Time {
	return time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC)
}

func TestDecodeTextUTF16LE(t *testing.T) {
	units := utf16.Encode([]rune("宿舍签到\r\n第二行"))
	raw := []byte{0xff, 0xfe}
	for _, unit := range units {
		raw = append(raw, byte(unit), byte(unit>>8))
	}
	got := decodeText(raw)
	want := "宿舍签到\n第二行"
	if got != want {
		t.Fatalf("decodeText utf16 = %q, want %q", got, want)
	}
}

func TestDecodeTextGBK(t *testing.T) {
	raw, err := simplifiedchinese.GBK.NewEncoder().Bytes([]byte("面向编程初学者"))
	if err != nil {
		t.Fatal(err)
	}
	if got := decodeText(raw); got != "面向编程初学者" {
		t.Fatalf("decodeText gbk = %q", got)
	}
}

func TestDecodeTextUTF8AndInvalid(t *testing.T) {
	if got := decodeText([]byte("\ufeffhello\r\nworld")); got != "hello\nworld" {
		t.Fatalf("decodeText bom = %q", got)
	}
	got := decodeText([]byte{0xff, 0x00, 0x81})
	if !strings.Contains(got, "�") {
		t.Fatalf("decodeText invalid should replace bad bytes, got %q", got)
	}
}

func TestPausedProjectHealthIsCapped(t *testing.T) {
	now := fixedNow()
	p := &Project{
		Name: "old-but-polished", Stage: StagePaused,
		PushedAt: now.AddDate(0, 0, -1), Stars: 100, Forks: 10,
		Description: "a complete description",
		Readme:      strings.Repeat("readme ", 100),
		License:     "MIT", Topics: []string{"go"}, Homepage: "https://example.com",
		Commits: []Commit{{Date: now.AddDate(0, 0, -1)}},
		Fields:  af1HealthFields(QualityConfirmed, QualityConfirmed, QualityConfirmed),
	}
	score, grade, parts := ScoreProject(p, now)
	if score != 55 || grade != "C" {
		t.Fatalf("paused score = %d/%s, want 55/C", score, grade)
	}
	if len(parts) != 4 {
		t.Fatalf("parts = %d, want 4", len(parts))
	}
}

func TestArchivedProjectHealthIsLower(t *testing.T) {
	now := fixedNow()
	p := &Project{
		Name: "archived", Stage: StagePaused, Archived: true,
		PushedAt: now, Stars: 100, Forks: 10,
		Description: "a complete description", Readme: strings.Repeat("x", 300),
		License: "MIT", Topics: []string{"go"}, Homepage: "https://example.com",
		Fields: af1HealthFields(QualityConfirmed, QualityConfirmed, QualityConfirmed),
	}
	score, letter, _ := ScoreProject(p, now)
	if score != 45 || letter != "D" {
		t.Fatalf("archived score = %d/%s, want 45/D", score, letter)
	}
}

func TestHealthExcludesUnknownWeightsButCountsConfirmedEmpty(t *testing.T) {
	now := fixedNow()
	for _, tc := range []struct {
		name                        string
		readme, commits             DataQuality
		score, docsMax, activityMax int
		docsDetail, activityDetail  string
	}{
		{"confirmed empty", QualityConfirmed, QualityConfirmed, 68, 25, 15, "2/5 项资料齐全", "最近 30 天 0 次提交"},
		{"unknown readme", QualityUnknown, QualityConfirmed, 73, 18, 15, "2/4 项资料齐全 · README：数据未知", "最近 30 天 0 次提交"},
		{"unknown commits", QualityConfirmed, QualityUnknown, 78, 25, 0, "2/5 项资料齐全", "数据未知"},
		{"both unknown", QualityUnknown, QualityUnknown, 85, 18, 0, "2/4 项资料齐全 · README：数据未知", "数据未知"},
		{"commits not applicable", QualityConfirmed, QualityNotApplicable, 78, 25, 0, "2/5 项资料齐全", "不适用"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := &Project{
				PushedAt: now, Stars: 5, Description: "a complete description", License: "MIT", Tags: []string{"Go"},
				Fields: &ProjectFieldStates{
					Repo: FieldState{Quality: QualityConfirmed}, Readme: FieldState{Quality: tc.readme},
					Commits: FieldState{Quality: tc.commits},
				},
			}
			if tc.readme == QualityUnknown {
				p.Readme = strings.Repeat("x", 200) // Untrusted content must not earn points.
			}
			if tc.commits == QualityConfirmed {
				p.Commits = []Commit{}
			}
			score, _, parts := ScoreProject(p, now)
			if score != tc.score {
				t.Fatalf("score = %d, want %d (parts: %+v)", score, tc.score, parts)
			}
			docs, activity := parts[2], parts[3]
			if docs.Key != "docs" || docs.Score != 11 || docs.Max != tc.docsMax || !strings.Contains(docs.Detail, tc.docsDetail) {
				t.Errorf("docs = %+v; want 11/%d with %q", docs, tc.docsMax, tc.docsDetail)
			}
			if activity.Key != "activity" || activity.Max != tc.activityMax || activity.Detail != tc.activityDetail {
				t.Errorf("activity = %+v; want max %d with %q", activity, tc.activityMax, tc.activityDetail)
			}
		})
	}
}

func TestHealthPreservesPriorScoreOnStaleFields(t *testing.T) {
	now := fixedNow()
	p := &Project{
		PushedAt: now, Stars: 5, Description: "a complete description", License: "MIT", Tags: []string{"Go"},
		Readme: strings.Repeat("x", 200), Commits: []Commit{{Date: now}},
		Fields: &ProjectFieldStates{
			Repo: FieldState{Quality: QualityConfirmed}, Readme: FieldState{Quality: QualityConfirmed},
			Commits: FieldState{Quality: QualityConfirmed},
		},
	}
	computeHealth([]*Project{p}, now)
	if p.Health != 81 || p.HealthGrade != "B" || !p.HealthVerified {
		t.Fatalf("fully confirmed health = %d/%s, verified=%t; want 81/B and verified", p.Health, p.HealthGrade, p.HealthVerified)
	}
	p.Fields.Readme.Quality = QualityStale
	p.Fields.Commits.Quality = QualityStale
	later := now.AddDate(0, 0, 45)
	score, letter, parts := ScoreProject(p, later)
	if score != 81 || letter != "B" || !strings.Contains(parts[3].Detail, "上次同步") {
		t.Fatalf("stale health = %d/%s; activity = %+v", score, letter, parts[3])
	}
	p.HealthGrade = "invalid"
	if score, letter, _ := ScoreProject(p, later); score != 61 || letter != "" {
		t.Fatalf("stale health with invalid prior = %d/%q, want a 61 estimate without a grade", score, letter)
	}
	p.HealthGrade = "B"
	p.Stage = StagePaused
	if score, letter, _ := ScoreProject(p, later); score != 55 || letter != "C" {
		t.Fatalf("paused stale health = %d/%s, want 55/C", score, letter)
	}
	p.Archived = true
	if score, letter, _ := ScoreProject(p, later); score != 45 || letter != "D" {
		t.Fatalf("archived stale health = %d/%s, want 45/D", score, letter)
	}
	p.Archived = false
	p.Stage = StageBuilding
	p.Fields.Readme.Quality = QualityConfirmed
	p.Fields.Commits.Quality = QualityConfirmed
	computeHealth([]*Project{p}, later)
	if p.Health != 61 || p.HealthGrade != "C" {
		t.Fatalf("revalidated health = %d/%s, want 61/C", p.Health, p.HealthGrade)
	}
}

func TestComputeHealthPreservesUnknownAndLegacyDefaults(t *testing.T) {
	now := fixedNow()
	confirmed, unknown := FieldState{Quality: QualityConfirmed}, FieldState{Quality: QualityUnknown}
	partial := &Project{
		PushedAt: now, Stars: 5, Description: "a complete description", License: "MIT", Tags: []string{"Go"},
		Fields: &ProjectFieldStates{
			Repo: confirmed, Readme: unknown, Commits: unknown, Releases: unknown, Languages: unknown,
		},
	}
	empty := &Project{PushedAt: now, Fields: &ProjectFieldStates{
		Repo: confirmed, Readme: confirmed, Commits: confirmed, Releases: confirmed, Languages: confirmed,
	}}
	legacy := &Project{}
	computeHealth([]*Project{partial, empty, legacy}, now)
	if partial.Commits != nil || partial.Releases != nil || partial.Languages != nil || partial.Activity != nil || partial.Topics == nil {
		t.Fatalf("unexpected defaults for partial project: %+v", partial)
	}
	if partial.Health != 85 {
		t.Fatalf("initial partial score = %d, want 85", partial.Health)
	}
	partial.Fields.Commits = confirmed
	computeHealth([]*Project{partial}, now)
	if partial.Health != 73 || partial.Commits == nil {
		t.Fatalf("score = %d and commits = %#v after confirmed-empty commits, want 73 and []", partial.Health, partial.Commits)
	}
	for _, p := range []*Project{legacy, empty} {
		if p.Commits == nil || p.Releases == nil || p.Languages == nil || len(p.Activity) != 12 || p.Tags == nil || p.Topics == nil {
			t.Errorf("missing known-empty defaults: %+v", p)
		}
	}
	if empty.Health != 46 || empty.HealthGrade != "D" || !empty.HealthVerified {
		t.Errorf("confirmed empty details = %d/%q, verified=%t, want 46/D and verified", empty.Health, empty.HealthGrade, empty.HealthVerified)
	}
	if legacy.Health != 0 || legacy.HealthGrade != "" || legacy.HealthVerified {
		t.Errorf("unknown legacy health = %d/%q, verified=%t, want no aggregate", legacy.Health, legacy.HealthGrade, legacy.HealthVerified)
	}
}

func TestHealthDoesNotScoreUnknownRepositoryFields(t *testing.T) {
	p := &Project{PushedAt: fixedNow(), Stars: 100, Description: "unverified", Fields: &ProjectFieldStates{}}
	score, letter, parts := ScoreProject(p, fixedNow())
	if score != 0 || letter != "" {
		t.Errorf("all unknown health = %d/%q, want no aggregate", score, letter)
	}
	for _, part := range parts {
		if part.Score != 0 || part.Max != 0 || !strings.Contains(part.Detail, "数据未知") {
			t.Errorf("all unknown part = %+v, want unknown 0/0", part)
		}
	}
}

func TestComputeStatsCountsPrimaryLanguages(t *testing.T) {
	now := fixedNow()
	projects := []*Project{
		{Language: "Go", Languages: map[string]int64{"Go": 900, "Shell": 100}, PushedAt: now, Stage: StageBuilding},
		{Language: "Go", Languages: map[string]int64{"Go": 500}, PushedAt: now, Stage: StageMaintaining},
		{Language: "Python", Languages: map[string]int64{"Python": 400}, PushedAt: now, Stage: StageIdea},
		{Language: "", Languages: map[string]int64{"C++": 300000}, PushedAt: now, Stage: StagePaused},
	}
	stats := ComputeStats(projects, now)
	if stats.Total != 4 {
		t.Fatalf("total = %d", stats.Total)
	}
	byName := map[string]LanguageStat{}
	for _, item := range stats.Languages {
		byName[item.Name] = item
	}
	if got := byName["Go"]; got.Count != 2 || got.Percent != 50 {
		t.Fatalf("Go stat = %+v", got)
	}
	if got := byName["Python"]; got.Count != 1 || got.Percent != 25 {
		t.Fatalf("Python stat = %+v", got)
	}
	if got := byName["未标注"]; got.Count != 1 || got.Percent != 25 {
		t.Fatalf("unlabeled stat = %+v", got)
	}
	if _, ok := byName["C++"]; ok {
		t.Fatal("secondary language leaked into the primary-language map")
	}
	if stats.Languages[0].Name != "Go" {
		t.Fatalf("languages not sorted by count: %+v", stats.Languages)
	}
}

func TestWeeklyActivityBuckets(t *testing.T) {
	now := fixedNow()
	commits := []Commit{
		{Date: now},
		{Date: now.AddDate(0, 0, -7)},
		{Date: now.AddDate(0, 0, -11*7)},
		{Date: now.AddDate(0, 0, -40*7)},
		{Date: now.AddDate(0, 0, 2)},
	}
	got := weeklyActivity(commits, now)
	if len(got) != 12 {
		t.Fatalf("len = %d", len(got))
	}
	if got[11] != 1 || got[10] != 1 || got[0] != 1 {
		t.Fatalf("weekly activity = %v", got)
	}
}

func TestNormalizeWeeks(t *testing.T) {
	short := normalizeWeeks([]int{1, 2})
	if len(short) != 12 || short[10] != 1 || short[11] != 2 {
		t.Fatalf("short = %v", short)
	}
	long := make([]int, 15)
	for i := range long {
		long[i] = i
	}
	got := normalizeWeeks(long)
	if got[0] != 3 || got[11] != 14 {
		t.Fatalf("long = %v", got)
	}
}

func TestCleanTags(t *testing.T) {
	got := cleanTags([]string{" #Go ", "go", "", "MyGo", strings.Repeat("长", 21), "AI"})
	if len(got) != 3 || got[0] != "Go" || got[1] != "MyGo" || got[2] != "AI" {
		t.Fatalf("cleanTags = %#v", got)
	}
	tags := make([]string, 20)
	for i := range tags {
		tags[i] = "tag" + string(rune('a'+i))
	}
	if len(cleanTags(tags)) != 12 {
		t.Fatal("cleanTags should cap at 12 tags")
	}
}
