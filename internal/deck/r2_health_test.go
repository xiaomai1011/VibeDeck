package deck

import (
	"strings"
	"testing"
	"time"
)

func r2ConfirmedFields() *ProjectFieldStates {
	return &ProjectFieldStates{
		Repo:      FieldState{Quality: QualityConfirmed},
		Readme:    FieldState{Quality: QualityConfirmed},
		Commits:   FieldState{Quality: QualityConfirmed},
		Releases:  FieldState{Quality: QualityConfirmed},
		Languages: FieldState{Quality: QualityConfirmed},
	}
}

func TestR2ComputeHealthPreservesVerifiedScoreWhenEvidenceUnknown(t *testing.T) {
	now := time.Date(2026, 11, 24, 12, 0, 0, 0, time.Local)
	p := &Project{
		ID: 1, PushedAt: now.Add(-2 * 24 * time.Hour), Health: 82, HealthGrade: "B", HealthVerified: true,
		Fields: &ProjectFieldStates{
			Repo:      FieldState{Quality: QualityConfirmed},
			Readme:    FieldState{Quality: QualityUnknown},
			Commits:   FieldState{Quality: QualityUnknown},
			Releases:  FieldState{Quality: QualityUnknown},
			Languages: FieldState{Quality: QualityUnknown},
		},
	}
	computeHealth([]*Project{p}, now)
	if p.Health != 82 || p.HealthGrade != "B" || !p.HealthVerified {
		t.Fatalf("unknown evidence erased verified health: score=%d grade=%q verified=%t", p.Health, p.HealthGrade, p.HealthVerified)
	}
}

func TestR2DocsHealthIgnoresManualTags(t *testing.T) {
	p := &Project{
		Description: "a project with a useful description",
		Readme:      strings.Repeat("README ", 40),
		License:     "MIT",
		Homepage:    "https://example.invalid",
		Tags:        []string{"manual", "local"},
		Fields:      r2ConfirmedFields(),
	}
	evaluation := evaluateLegacyHealth(p, time.Date(2026, 11, 24, 12, 0, 0, 0, time.Local))
	var docs *HealthPart
	for i := range evaluation.Parts {
		if evaluation.Parts[i].Key == "docs" {
			docs = &evaluation.Parts[i]
			break
		}
	}
	if docs == nil {
		t.Fatal("docs health part missing")
	}
	if docs.Score != 21 || docs.Max != 25 {
		t.Fatalf("manual tags changed docs health: score=%d max=%d detail=%q", docs.Score, docs.Max, docs.Detail)
	}
}

func TestR2ComputeHealthReplacesVerifiedScoreOnCompleteEvidence(t *testing.T) {
	now := time.Date(2026, 11, 24, 12, 0, 0, 0, time.Local)
	p := &Project{
		ID: 1, PushedAt: now.Add(-2 * 24 * time.Hour), Health: 10, HealthGrade: "E", HealthVerified: true,
		Fields: r2ConfirmedFields(),
	}
	computeHealth([]*Project{p}, now)
	if !p.HealthVerified || p.Health <= 10 {
		t.Fatalf("complete evidence did not replace stale cached score: score=%d grade=%q verified=%t", p.Health, p.HealthGrade, p.HealthVerified)
	}
}
