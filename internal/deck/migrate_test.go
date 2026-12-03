package deck

import (
	"bytes"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestDecodeLegacyWorkspaceKeepsDataAndEvidence(t *testing.T) {
	fixture := []byte(`{
		"version":1,
		"user":{"login":"fixture","name":"Synthetic"},
		"settings":{"username":"fixture","includeForks":true,"syncOnStart":true},
		"syncedAt":"2026-11-24T03:00:00Z","syncStatus":"ok","syncError":"diagnostic",
		"createdAt":"2026-11-01T03:00:00Z",
		"projects":[{
			"id":42,"name":"demo","fullName":"fixture/demo","description":"sample", "url":"https://github.com/fixture/demo",
			"language":"Go","topics":[],"stars":5,"forks":2,"openIssues":3,"sizeKB":4,"private":true,
			"stage":"paused","tags":[" #As Entered ","mixed Case"],"notes":"  notes\n","nextStep":" next ","pinned":true,
			"readme":"# Stored README", "languages":{}, "releases":[], "activity":[0,1,0],
			"commits":[{"sha":"abc","message":" message ","author":"Example","date":"2026-11-21T03:00:00Z","url":"https://github.com/fixture/demo/commit/abc"}],
			"health":51,"healthGrade":"D",
			"fields":{
				"readme":{"quality":"stale","applicable":true,"fetchStatus":"forbidden","httpStatus":403,
					"lastAttemptAt":"2026-11-24T01:00:00Z","lastSuccessAt":"2026-11-22T01:00:00Z",
					"lastVerifiedAt":"2026-11-23T01:00:00Z","message":"retained copy","requestID":"ABCD:1234"},
				"releases":{"quality":"confirmed","applicable":true,"fetchStatus":"ok","httpStatus":200,
					"lastAttemptAt":"2026-11-22T01:00:00Z","lastVerifiedAt":"2026-11-22T01:00:00Z"},
				"languages":{"quality":"confirmed","applicable":true}
			}
		},{"id":43,"name":"older","topics":null,"commits":null,"releases":null,"languages":null,"tags":null}],
		"weeklyPlans":[{"weekStart":"2026-11-23","projectIds":[42],"goals":["Preserve this plan"],"review":"Review"}],
		"inbox":[{"id":"local:1:42:fixture","projectId":42,"state":"open","sources":["fixture"],"reasonText":"Keep me"}],
		"snapshots":[{"projectId":42,"date":"2026-11-20","health":{"score":82,"known":true,"grade":"B"},"trigger":"manual"}],
		"syncRuns":[{"StartedAt":"2026-11-24T01:00:00Z","EndedAt":"2026-11-24T01:01:00Z","Listed":2,"Read":1,"ErrorCount":1,"Coverage":"partial"}]
	}`)
	var original struct {
		Projects []*Project `json:"projects"`
	}
	if err := json.Unmarshal(fixture, &original); err != nil {
		t.Fatal(err)
	}
	state, source, err := decodeWorkspace(fixture)
	if err != nil || source != 1 || state.Version != 2 || len(state.Projects) != 2 {
		t.Fatalf("decode=%+v source=%d err=%v", state, source, err)
	}
	if state.User.Name != "Synthetic" || !state.Settings.IncludeForks || !state.Settings.SyncOnStart || state.SyncError != "diagnostic" {
		t.Fatalf("lost workspace metadata: %+v", state)
	}
	for i, before := range original.Projects {
		after := *state.Projects[i]
		after.Fields = before.Fields
		if i == 1 {
			after.Stage = "" // The only defaulted legacy project value.
		}
		if !reflect.DeepEqual(before, &after) {
			t.Fatalf("project %d changed: before=%+v after=%+v", i, before, &after)
		}
	}
	p, older := state.Projects[0], state.Projects[1]
	if p.Fields.Readme != original.Projects[0].Fields.Readme || p.Fields.Releases != original.Projects[0].Fields.Releases {
		t.Fatal("valid A3 evidence changed")
	}
	if p.Fields.Repo.Quality != QualityStale || p.Fields.Commits.Quality != QualityStale || p.Fields.Languages.Quality != QualityUnknown ||
		older.Stage != StageBuilding || older.Fields.Commits.Quality != QualityUnknown || older.Fields.Readme.Quality != QualityUnknown {
		t.Fatalf("unexpected legacy quality or stage: %+v, %+v", p, older)
	}
	if len(state.WeeklyPlans) != 1 || state.WeeklyPlans[0].Review != "Review" || state.WeeklyPlans[0].Goals[0] != "Preserve this plan" ||
		len(state.Inbox) != 1 || state.Inbox[0].Sources[0] != "fixture" || state.Inbox[0].ReasonText != "Keep me" ||
		len(state.Snapshots) != 1 || state.Snapshots[0].Health.Score != 82 || state.Snapshots[0].Health.Quality != "stale" ||
		len(state.SyncRuns) != 1 || state.SyncRuns[0].Coverage != "partial" || state.SyncRuns[0].Read != 1 {
		t.Fatalf("lost optional records or created a new trend point: %+v", state)
	}
	assertWorkspaceRoundTrip(t, state)
}

func TestDecodeUnversionedWorkspaceWithoutInformationLoss(t *testing.T) {
	commits := make([]Commit, 41)
	for i := range commits {
		commits[i] = Commit{SHA: "test-commit", Message: "kept"}
	}
	legacy := &Project{
		ID: 9, Name: "flat fixture", Stage: StageReleased, Commits: commits,
		Releases: []Release{}, Activity: []int{1, 0}, Topics: []string{}, Languages: nil,
	}
	data, err := json.Marshal(struct {
		Projects []*Project `json:"projects"`
	}{Projects: []*Project{legacy}})
	if err != nil {
		t.Fatal(err)
	}
	state, source, err := decodeWorkspace(data)
	if err != nil || source != 0 || state.Version != 2 {
		t.Fatalf("decode=%+v version=%d err=%v", state, source, err)
	}
	p := *state.Projects[0]
	if p.Fields.Commits.Quality != QualityStale || p.Fields.Releases.Quality != QualityUnknown || !p.Fields.Releases.LastVerifiedAt.IsZero() {
		t.Fatalf("legacy values became confirmed: %+v", p.Fields)
	}
	p.Fields = nil
	if !reflect.DeepEqual(legacy, &p) {
		t.Fatal("migration truncated, filled, or altered legacy project")
	}
	if state.WeeklyPlans == nil || state.Inbox == nil || state.Snapshots == nil || state.SyncRuns == nil || len(state.Snapshots) != 0 {
		t.Fatal("missing optional collections did not become empty arrays")
	}
	assertWorkspaceRoundTrip(t, state)
}

func TestWorkspaceV2CodecNestedAndPreservesEmptyCollections(t *testing.T) {
	at := time.Date(2026, time.November, 23, 1, 2, 3, 4, time.UTC)
	state := &appState{
		Version: 2, CreatedAt: at, SyncedAt: at,
		Projects: []*Project{
			{
				ID: 1, Name: "example", FullName: "test/example", URL: "fixture", Homepage: "home", Language: "Go",
				Description: "description", Stars: 1, Forks: 2, OpenIssues: 3, SizeKB: 4, License: "MIT", DefaultBranch: "dev",
				Private: true, Fork: true, Archived: true, CreatedAt: at, UpdatedAt: at, PushedAt: at, Topics: []string{},
				Stage: StagePaused, Notes: " preserved\n", NextStep: "next", Pinned: true, Tags: []string{},
				Readme: "stored markdown", Commits: []Commit{}, Releases: nil, Languages: map[string]int64{}, Activity: nil,
				Health: 40, HealthGrade: "D",
				Fields: &ProjectFieldStates{
					Repo: FieldState{Quality: QualityConfirmed, LastVerifiedAt: at}, Readme: FieldState{Quality: QualityStale},
					Commits: FieldState{Quality: QualityConfirmed, LastVerifiedAt: at}, Releases: FieldState{Quality: QualityUnknown},
					Languages: FieldState{Quality: QualityConfirmed, LastVerifiedAt: at},
				},
			},
			{ID: 2, Stage: StageBuilding, Commits: nil, Releases: []Release{}, Activity: []int{}},
		},
		WeeklyPlans: []WeeklyPlan{}, Snapshots: []HealthSnapshot{}, SyncRuns: []SyncRun{},
	}
	data := assertWorkspaceRoundTrip(t, state)
	var disk struct {
		Projects []map[string]json.RawMessage `json:"projects"`
	}
	if err := json.Unmarshal(data, &disk); err != nil {
		t.Fatal(err)
	}
	p := disk.Projects[0]
	if len(p) != 5 || p["id"] == nil || p["github"] == nil || p["content"] == nil || p["manual"] == nil || p["sync"] == nil {
		t.Fatalf("project is not the expected nested shape: %s", data)
	}
	var sync map[string]json.RawMessage
	if err := json.Unmarshal(p["sync"], &sync); err != nil || sync["legacyHealth"] == nil || sync["health"] != nil {
		t.Fatalf("old score was not stored solely as a legacy display value: %s", p["sync"])
	}
	empty, err := encodeWorkspaceV2(&appState{Version: 2})
	if err != nil {
		t.Fatal(err)
	}
	decoded, _, err := decodeWorkspace(empty)
	if err != nil || decoded.Projects == nil || len(decoded.Projects) != 0 {
		t.Fatalf("nil input did not encode an explicit empty array: %v", err)
	}
	assertWorkspaceRoundTrip(t, &appState{Version: 2, Projects: []*Project{}})
}

func assertWorkspaceRoundTrip(t *testing.T, state *appState) []byte {
	t.Helper()
	data, err := encodeWorkspaceV2(state)
	if err != nil {
		t.Fatal(err)
	}
	again, source, err := decodeWorkspace(data)
	if err != nil || source != 2 || !reflect.DeepEqual(state, again) {
		t.Fatalf("v2 round-trip failed: source=%d err=%v\noriginal=%+v\ndecoded=%+v\njson=%s", source, err, state, again, data)
	}
	reencoded, err := encodeWorkspaceV2(again)
	if err != nil || !bytes.Equal(data, reencoded) {
		t.Fatalf("second encoding changed the canonical representation: %v", err)
	}
	return data
}

func TestWorkspaceCodecRejectsCorruptOrMixedData(t *testing.T) {
	const v2 = `{"id":1,"github":{},"content":{},"manual":{"stage":"idea"},"sync":{}}`
	for name, input := range map[string]string{
		"null root":              `null`,
		"scalar root":            `1`,
		"array root":             `[]`,
		"empty object":           `{}`,
		"no project key":         `{"version":2,"settings":{}}`,
		"negative version":       `{"version":-1,"projects":[]}`,
		"null version":           `{"version":null,"projects":[]}`,
		"duplicate version":      `{"version":2,"version":2,"projects":[]}`,
		"legacy ambiguous null":  `{"version":1,"projects":null}`,
		"v2 ambiguous null":      `{"version":2,"projects":null}`,
		"legacy casing conflict": `{"version":1,"Projects":[],"projects":[]}`,
		"trailing object":        `{"version":2,"projects":[]} {}`,
		"flat v2":                `{"version":2,"projects":[{"id":1,"stage":"idea"}]}`,
		"nested v1":              `{"version":1,"projects":[` + v2 + `]}`,
		"no legacy project ID":   `{"version":1,"projects":[{"name":"fixture"}]}`,
		"legacy invalid stage":   `{"version":1,"projects":[{"id":1,"stage":"invalid"}]}`,
		"null legacy record":     `{"version":1,"projects":[null]}`,
		"mixed v2":               `{"version":2,"projects":[` + strings.Replace(v2, `"sync":{}`, `"sync":{},"notes":"not nested"`, 1) + `]}`,
		"null v2 group":          `{"version":2,"projects":[` + strings.Replace(v2, `"content":{}`, `"content":null`, 1) + `]}`,
		"missing v2 group":       `{"version":2,"projects":[` + strings.Replace(v2, `,"sync":{}`, ``, 1) + `]}`,
		"missing v2 stage":       `{"version":2,"projects":[` + strings.Replace(v2, `{"stage":"idea"}`, `{}`, 1) + `]}`,
		"null nested value":      `{"version":2,"projects":[` + strings.Replace(v2, `"stage":"idea"`, `"stage":"idea","notes":null`, 1) + `]}`,
		"null content record":    `{"version":2,"projects":[` + strings.Replace(v2, `"content":{}`, `"content":{"commits":[null]}`, 1) + `]}`,
		"invalid activity":       `{"version":2,"projects":[` + strings.Replace(v2, `"content":{}`, `"content":{"activity":[-1]}`, 1) + `]}`,
		"duplicate commit key":   `{"version":2,"projects":[` + strings.Replace(v2, `"content":{}`, `"content":{"commits":[{"sha":"a","sha":"b"}]}`, 1) + `]}`,
		"negative ID":            `{"version":2,"projects":[` + strings.Replace(v2, `"id":1`, `"id":-1`, 1) + `]}`,
		"duplicate project ID":   `{"version":2,"projects":[` + v2 + `,` + v2 + `]}`,
		"duplicate week":         `{"version":2,"projects":[],"weeklyPlans":[{"weekStart":"2026-11-23"},{"weekStart":"2026-11-23"}]}`,
		"non-Monday week":        `{"version":2,"projects":[],"weeklyPlans":[{"weekStart":"2026-11-24"}]}`,
		"duplicate inbox id":     `{"version":2,"projects":[],"inbox":[{"id":"item"},{"id":"item"}]}`,
		"duplicate snapshot":     `{"version":2,"projects":[],"snapshots":[{"date":"2026-11-23","projectId":1},{"date":"2026-11-23","projectId":1}]}`,
		"unsupported credential": `{"version":2,"projects":[],"settings":{"token":"not-a-real-token"}}`,
	} {
		t.Run(name, func(t *testing.T) {
			if state, _, err := decodeWorkspace([]byte(input)); state != nil || err == nil || errors.Is(err, errNewerWorkspace) {
				t.Fatalf("expected malformed-workspace error, got state=%+v err=%v", state, err)
			}
		})
	}
}

func TestWorkspaceCodecRejectsNewerAndOversizedState(t *testing.T) {
	state, source, err := decodeWorkspace([]byte(`{"version":3,"envelopeFromFuture":true}`))
	if state != nil || source != 3 || !errors.Is(err, errNewerWorkspace) {
		t.Fatalf("newer decode: state=%v source=%d err=%v", state, source, err)
	}
	if _, err := encodeWorkspaceV2(&appState{Version: 3}); !errors.Is(err, errNewerWorkspace) {
		t.Fatalf("newer encode: %v", err)
	}
	if _, _, err := decodeWorkspace(make([]byte, maxWorkspaceBytes+1)); err == nil || !strings.Contains(err.Error(), "过大") {
		t.Fatalf("oversized decode: %v", err)
	}
	tooMany := `{"version":1,"projects":[` + strings.Repeat(`{"id":1},`, maxWorkspaceRecords) + `{"id":2}]}`
	if _, _, err := decodeWorkspace([]byte(tooMany)); err == nil || !strings.Contains(err.Error(), "记录数量过多") {
		t.Fatalf("excessive record count: %v", err)
	}
	for _, state := range []*appState{
		nil,
		{Projects: []*Project{{ID: 1, Stage: StagePaused, Activity: make([]int, maxWorkspaceRecords+1)}}},
		{Projects: []*Project{{ID: 1, Stage: StagePaused, Notes: strings.Repeat("长", 5001)}}},
		{Projects: []*Project{{ID: 1, Stage: StagePaused, Tags: []string{strings.Repeat("长", 21)}}}},
		{Projects: []*Project{{ID: 1, Stage: StagePaused, Activity: []int{-1}}}},
	} {
		if data, err := encodeWorkspaceV2(state); data != nil || err == nil {
			t.Fatalf("invalid state encoded: %v", err)
		}
	}
}
