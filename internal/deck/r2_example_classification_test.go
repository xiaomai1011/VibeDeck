package deck

import (
	"reflect"
	"slices"
	"testing"
	"time"
)

func TestR2ExampleMatchNormalizesEmptyCollections(t *testing.T) {
	original := &Project{ID: 42, Name: "synthetic-example", Readme: "# Synthetic example\n"}
	local := *original
	local.Topics = []string{}
	local.Commits = []Commit{}
	local.Releases = []Release{}
	local.Languages = map[string]int64{}
	local.Activity = []int{}
	local.Tags = []string{}
	if !matchesBundledExample(&local, original) {
		t.Fatal("nil and empty collections changed synthetic-example provenance")
	}
	local.ID++
	if matchesBundledExample(&local, original) {
		t.Fatal("different repository IDs matched")
	}
}

func TestR2EditedSyntheticContentIsArchived(t *testing.T) {
	seed, err := stateFromSeed()
	if err != nil || len(seed.Projects) == 0 {
		t.Fatal("missing synthetic example")
	}
	original := seed.Projects[0]
	if archive := archiveEditedExamples(seed); len(archive) != 0 {
		t.Fatal("untouched synthetic example was archived")
	}
	for _, tc := range []struct {
		name string
		edit func(*Project)
	}{
		{"README", func(p *Project) { p.Readme += "\r\n\nExact local edit — preserve these bytes.\r\n" }},
		{"manual", func(p *Project) { p.Notes += "\nExact local note.\n" }},
		{"content collection", func(p *Project) { p.Activity = append(slices.Clone(p.Activity), 1) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			edited := *original
			tc.edit(&edited)
			state := &appState{Projects: []*Project{nil, &edited}}
			archive := archiveEditedExamples(state)
			if len(archive) != 1 || !reflect.DeepEqual(archive[0], &edited) {
				t.Fatal("edited synthetic example was not archived whole")
			}
		})
	}
}

func r2HistoricalFixture() *Project {
	at := time.Date(2022, 9, 8, 7, 6, 5, 0, time.UTC)
	return &Project{
		ID: 42, Name: "sample", FullName: "synthetic/sample", URL: "https://example.invalid/synthetic/sample",
		Description: "A fictional metadata record for migration tests", Language: "Go", DefaultBranch: "main",
		Private: true, Stars: 18, SizeKB: 256, CreatedAt: at, PushedAt: at.Add(time.Hour), Stage: StageBuilding,
		Readme: "# Synthetic historical example\n", Activity: []int{0, 1},
		Commits:   []Commit{{SHA: "synthetic-commit", Message: "Added a synthetic example", Date: at, Author: "Example"}},
		Languages: map[string]int64{"Go": 1024, "JavaScript": 768},
	}
}

func TestR2HistoricalFingerprintUsesRichNormalizedEvidence(t *testing.T) {
	original := r2HistoricalFixture()
	digest := historicalExampleFingerprint(original)
	if len(digest) != 64 {
		t.Fatal("expected a whole-record SHA-256 fingerprint")
	}
	variant := *original
	variant.Readme, variant.Notes, variant.NextStep, variant.Stage = "locally edited\r\n", "note", "next", StageIdea
	variant.Tags, variant.Pinned, variant.Activity = []string{"edited"}, true, []int{1}
	variant.Topics, variant.Releases = []string{}, []Release{}
	variant.Languages = map[string]int64{"JavaScript": 768, "Go": 1024}
	zone := time.FixedZone("fixture zone", 7*60*60)
	variant.CreatedAt = variant.CreatedAt.In(zone)
	variant.Commits = slices.Clone(variant.Commits)
	variant.Commits[0].Date = variant.Commits[0].Date.In(zone)
	if got := historicalExampleFingerprint(&variant); got != digest {
		t.Fatal("manual/README edits or an equivalent encoding changed the review fingerprint")
	}
	variant.Description += " (different fetched representation)"
	if got := historicalExampleFingerprint(&variant); got == digest {
		t.Fatal("matching IDs and names are not sufficient to identify a historical candidate")
	}
	variant.Description = original.Description
	variant.Commits[0].Message += " (different fetched content)"
	if got := historicalExampleFingerprint(&variant); got == digest {
		t.Fatal("different fetched history should not match")
	}
}

func TestR2HistoricalReviewDoesNotInferExampleProvenance(t *testing.T) {
	fixture := r2HistoricalFixture()
	digest := historicalExampleFingerprint(fixture)
	matcher := func(p *Project) bool { return historicalExampleFingerprint(p) == digest }
	for _, tc := range []struct {
		name   string
		update func(*appState, *Project)
		want   string
	}{
		{"exact match", func(*appState, *Project) {}, historicalExamplePending},
		{"README and manual edits", func(_ *appState, p *Project) { p.Readme, p.Notes, p.Pinned = "edited\r\n", "private note", true }, historicalExamplePending},
		{"same identity but different project", func(_ *appState, p *Project) { p.Description += " (different)" }, ""},
		{"weak legacy success flag", func(s *appState, p *Project) {
			s.SyncStatus, s.SyncedAt = "ok", p.CreatedAt
			p.Fields = &ProjectFieldStates{Repo: FieldState{Quality: QualityStale}}
		}, historicalExamplePending},
		{"stable account binding", func(s *appState, _ *Project) { s.AccountID = 901 }, ""},
		{"verified complete sync", func(s *appState, _ *Project) { s.CompleteSyncVerified = true }, ""},
		{"previously verified repo", func(_ *appState, p *Project) {
			p.Fields = &ProjectFieldStates{Repo: FieldState{Quality: QualityStale, LastVerifiedAt: p.CreatedAt}}
		}, ""},
		{"explicitly kept", func(_ *appState, p *Project) { p.HistoricalExample = historicalExampleKept }, historicalExampleKept},
	} {
		t.Run(tc.name, func(t *testing.T) {
			local := *fixture
			state := &appState{ExamplesClassified: true, Projects: []*Project{nil, &local}}
			tc.update(state, &local)
			if !classifyLocalExamplesWithMatcher(state, matcher) || state.ExampleReviewVersion != exampleReviewVersion {
				t.Fatal("prior classification boolean prevented the revision upgrade")
			}
			if local.HistoricalExample != tc.want || local.Example {
				t.Fatal("candidate classification did not respect provenance or review evidence")
			}
			if classifyLocalExamplesWithMatcher(state, func(*Project) bool {
				t.Fatal("review was rerun at the current revision")
				return true
			}) {
				t.Fatal("current review revision was reported as changed")
			}
		})
	}
}

func TestR2PendingAndConfirmedExampleVisibilityAndArchive(t *testing.T) {
	pending, confirmed, kept := r2HistoricalFixture(), r2HistoricalFixture(), r2HistoricalFixture()
	pending.ID, confirmed.ID, kept.ID = 42, 43, 44
	pending.HistoricalExample, confirmed.HistoricalExample, kept.HistoricalExample = historicalExamplePending, historicalExampleConfirmed, historicalExampleKept
	confirmed.Example = true
	confirmed.Readme, confirmed.Notes, confirmed.NextStep = "\r\nLocal source text\r\n", "Local note\n", "Follow up"
	archived := &Project{ID: 45, Example: true}
	state := &appState{Projects: []*Project{nil, pending}, ExampleArchive: []*Project{archived}}
	if !hasPendingHistoricalExamples(state) || state.exampleMode() || len(state.visibleProjects()) != 0 {
		t.Fatal("pending record must be available to review but absent from ordinary views")
	}
	state.Projects = append(state.Projects, confirmed)
	if !state.exampleMode() || !slices.Equal(state.visibleProjects(), []*Project{confirmed}) {
		t.Fatal("explicitly confirmed example not visible in example-only view")
	}
	state.Projects = append(state.Projects, kept)
	if state.exampleMode() || !slices.Equal(state.visibleProjects(), []*Project{kept}) {
		t.Fatal("pending or confirmed example joined the real-project view")
	}
	archive := archiveEditedExamples(state)
	if !reflect.DeepEqual(archive, []*Project{archived, confirmed}) || len(state.ExampleArchive) != 1 {
		t.Fatal("confirmed historical project not archived whole, or pending/kept data was archived")
	}
}
