package deck

import (
	"encoding/json"
	"maps"
	"reflect"
	"slices"
)

const (
	exampleReviewVersion       = 1
	historicalExamplePending   = "pending"
	historicalExampleConfirmed = "confirmed"
	historicalExampleKept      = "kept"
)

// classifyLocalExamples runs on local workspace loads, not portable imports.
// A historical fingerprint is only a review hint: the old seed was derived
// from actual repositories, so even a byte-exact match cannot establish origin.
func classifyLocalExamples(state *appState) bool {
	return classifyLocalExamplesWithMatcher(state, matchesHistoricalExample)
}

func classifyLocalExamplesWithMatcher(state *appState, historicalMatch func(*Project) bool) bool {
	if state == nil {
		return false
	}
	reviewNeeded := state.ExampleReviewVersion < exampleReviewVersion
	if state.ExamplesClassified && !reviewNeeded {
		return false
	}
	state.ExamplesClassified = true
	if reviewNeeded {
		state.ExampleReviewVersion = exampleReviewVersion
	}

	seed := bundledExamples()
	// SyncStatus, SyncedAt and stale field values alone do not prove origin:
	// older seed workspaces and incomplete syncs could all have those fields.
	historicalEligible := reviewNeeded && state.AccountID == 0 && !state.CompleteSyncVerified
	for _, p := range state.Projects {
		if p == nil || p.Example || p.HistoricalExample != "" {
			continue // preserve explicit provenance and review decisions
		}
		if matchesBundledExample(p, seed[p.ID]) {
			p.Example = true // the current bundle is wholly synthetic
		} else if historicalEligible && !hasVerifiedRepoEvidence(p) && historicalMatch(p) {
			p.HistoricalExample = historicalExamplePending
		}
	}
	return true // at least one classification marker advanced
}

func hasVerifiedRepoEvidence(p *Project) bool {
	if p.Fields == nil {
		return false
	}
	repo := p.Fields.Repo
	return (repo.Quality == QualityConfirmed || repo.Quality == QualityStale) &&
		(!repo.LastVerifiedAt.IsZero() || !repo.LastSuccessAt.IsZero())
}

func bundledExamples() map[int64]*Project {
	var seed seedFile
	if err := json.Unmarshal(seedJSON, &seed); err != nil {
		return nil
	}
	byID := make(map[int64]*Project, len(seed.Projects))
	for _, p := range seed.Projects {
		byID[p.ID] = p
	}
	return byID
}

func matchesBundledExample(p, reference *Project) bool {
	if p == nil || reference == nil || p.ID != reference.ID {
		return false
	}
	left, right := workspaceProjectFrom(p), workspaceProjectFrom(reference)
	return reflect.DeepEqual(canonicalExampleGitHub(left.GitHub), canonicalExampleGitHub(right.GitHub)) &&
		left.Content.Readme == right.Content.Readme &&
		slices.Equal(left.Content.Commits, right.Content.Commits) &&
		slices.Equal(left.Content.Releases, right.Content.Releases) &&
		maps.Equal(left.Content.Languages, right.Content.Languages) &&
		slices.Equal(left.Content.Activity, right.Content.Activity)
}

func canonicalExampleGitHub(repo workspaceGitHub) workspaceGitHub {
	if len(repo.Topics) == 0 {
		repo.Topics = nil
	}
	repo.CreatedAt, repo.UpdatedAt, repo.PushedAt = repo.CreatedAt.UTC(), repo.UpdatedAt.UTC(), repo.PushedAt.UTC()
	return repo
}

func hasPendingHistoricalExamples(state *appState) bool {
	return slices.ContainsFunc(state.Projects, func(p *Project) bool {
		return p != nil && p.HistoricalExample == historicalExamplePending
	})
}

func isDisplayExample(p *Project) bool {
	return p.Example || p.HistoricalExample == historicalExampleConfirmed
}

func (s *appState) exampleMode() bool {
	hasExample := false
	for _, p := range s.Projects {
		if p == nil || p.HistoricalExample == historicalExamplePending {
			continue
		}
		if !isDisplayExample(p) {
			return false
		}
		hasExample = true
	}
	return hasExample
}

func (s *appState) visibleProjects() []*Project {
	showExamples := s.exampleMode()
	var out []*Project
	for i, p := range s.Projects {
		if p == nil || p.HistoricalExample == historicalExamplePending || (!showExamples && isDisplayExample(p)) {
			if out == nil {
				out = make([]*Project, i, len(s.Projects))
				copy(out, s.Projects[:i])
			}
		} else if out != nil {
			out = append(out, p)
		}
	}
	if out != nil {
		return out
	}
	return s.Projects
}

func archiveEditedExamples(state *appState) []*Project {
	archive := slices.Clone(state.ExampleArchive)
	seed := bundledExamples()
	for _, p := range state.Projects {
		if p == nil || p.HistoricalExample == historicalExamplePending || !isDisplayExample(p) {
			continue
		}
		if p.HistoricalExample == historicalExampleConfirmed {
			archive = append(archive, p)
			continue
		}
		original := seed[p.ID]
		if matchesBundledExample(p, original) && p.Stage == original.Stage && slices.Equal(p.Tags, original.Tags) &&
			p.Notes == original.Notes && p.NextStep == original.NextStep && p.Pinned == original.Pinned &&
			p.Focus == original.Focus && p.Blocked == original.Blocked && p.BlockerNote == original.BlockerNote {
			continue
		}
		archive = append(archive, p)
	}
	return archive
}
