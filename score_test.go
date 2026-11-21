package main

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
	}
	score, grade, parts := ScoreProject(p, now)
	if score > 55 || grade != "C" {
		t.Fatalf("paused score = %d/%s, want <=55/C", score, grade)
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
	}
	score, _, _ := ScoreProject(p, now)
	if score > 45 {
		t.Fatalf("archived score = %d, want <=45", score)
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
