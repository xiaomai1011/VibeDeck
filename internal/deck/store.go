package deck

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

const dataVersion = 2

type appState struct {
	Version                 int                  `json:"version"`
	User                    UserProfile          `json:"user"`
	Projects                []*Project           `json:"projects"`
	Settings                Settings             `json:"settings"`
	SyncedAt                time.Time            `json:"syncedAt"`
	SyncStatus              string               `json:"syncStatus"`
	SyncError               string               `json:"syncError"`
	CreatedAt               time.Time            `json:"createdAt"`
	WeeklyPlans             []WeeklyPlan         `json:"weeklyPlans"`
	Inbox                   []InboxItem          `json:"inbox"`
	Snapshots               []HealthSnapshot     `json:"snapshots"`
	SyncRuns                []SyncRun            `json:"syncRuns"`
	ExampleArchive          []*Project           `json:"exampleArchive,omitempty"`
	ExamplesClassified      bool                 `json:"examplesClassified,omitempty"`
	ExampleReviewVersion    int                  `json:"exampleReviewVersion,omitempty"`
	CompleteSyncVerified    bool                 `json:"completeSyncVerified,omitempty"`
	PublicListProof         *publicRepoListProof `json:"publicListProof,omitempty"`
	AuthListProof           *authRepoListProof   `json:"authListProof,omitempty"`
	AccountID               int64                `json:"accountID,omitempty"`
	LegacyLoginFromSettings bool                 `json:"legacyLoginFromSettings,omitempty"`
	ImportedIdentityPending bool                 `json:"importedIdentityPending,omitempty"`
	CredentialSelection     string               `json:"credentialSelection,omitempty"`
}

type seedFile struct {
	Username string     `json:"username"`
	SyncedAt time.Time  `json:"syncedAt"`
	Projects []*Project `json:"projects"`
}

func stateFromSeed() (*appState, error) {
	var seed seedFile
	if err := json.Unmarshal(seedJSON, &seed); err != nil {
		return nil, fmt.Errorf("read built-in projects: %w", err)
	}
	now := time.Now()
	projects := seed.Projects
	computeHealth(projects, now)
	profile := seedUserProfile(seed.Username)
	for _, p := range projects {
		p.Example = true
		if p.Private {
			profile.PrivateRepos++
		} else {
			profile.PublicRepos++
		}
	}
	return &appState{
		Version:              dataVersion,
		ExamplesClassified:   true,
		ExampleReviewVersion: exampleReviewVersion,
		User:                 profile,
		Projects:             projects,
		Settings:             Settings{IncludeForks: true},
		SyncedAt:             seed.SyncedAt,
		SyncStatus:           "seed",
		CreatedAt:            now,
	}, nil
}

func normalizeState(state *appState) {
	if state.Version == 0 {
		state.Version = dataVersion
	}
	sanitizeLocalTools(&state.Settings)
	sanitizeCloseAction(&state.Settings)
	if state.User.Login == "" {
		state.User.Login = state.Settings.Username
	}
	for _, p := range state.Projects {
		if p == nil {
			continue
		}
		if !p.Stage.Valid() {
			p.Stage = StageBuilding
		}
		if p.Languages == nil && (p.Fields == nil || p.Fields.Languages.Quality == QualityConfirmed) {
			p.Languages = map[string]int64{}
		}
		if p.Tags == nil {
			p.Tags = []string{}
		}
		if p.Topics == nil {
			p.Topics = []string{}
		}
		if p.Commits == nil && (p.Fields == nil || p.Fields.Commits.Quality == QualityConfirmed) {
			p.Commits = []Commit{}
		}
		if p.Releases == nil && (p.Fields == nil || p.Fields.Releases.Quality == QualityConfirmed) {
			p.Releases = []Release{}
		}
		if len(p.Commits) > 30 {
			p.Commits = p.Commits[:30]
		}
		if p.Activity != nil || p.Fields == nil || p.Fields.Commits.Quality == QualityConfirmed {
			p.Activity = normalizeWeeks(p.Activity)
		}
		p.keepUnknownCollections()
	}
}

func normalizeWeeks(in []int) []int {
	out := make([]int, 12)
	if len(in) >= 12 {
		copy(out, in[len(in)-12:])
	} else {
		copy(out[12-len(in):], in)
	}
	return out
}

func saveState(path string, state *appState) error {
	_, err := saveStateChecked(path, state, nil, nil, workspaceSaveOps{})
	return err
}

// Per-save operations let tests inject an I/O failure without sharing process state.
type workspaceSaveOps struct {
	statStage   func(*os.File) (os.FileInfo, error)
	writeStage  func(*os.File, []byte) error
	beforeCheck func(string) error
	backup      func() error
	rename      func(string, string) error
}

const (
	workspaceStageSuffix = ".tmp"
	workspaceStageNonce  = 16
)

func workspaceStagePrefix(path string) string {
	return "." + filepath.Base(path) + ".stage-"
}

func isWorkspaceStage(path, name string) bool {
	nonce, ok := strings.CutPrefix(name, workspaceStagePrefix(path))
	if !ok {
		return false
	}
	nonce, ok = strings.CutSuffix(nonce, workspaceStageSuffix)
	if !ok || len(nonce) != 2*workspaceStageNonce {
		return false
	}
	for _, c := range nonce {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

func saveStateChecked(path string, state *appState, check, finalCheck func() error, ops workspaceSaveOps) (workspaceStamp, error) {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return workspaceStamp{}, err
	}
	data, err := encodeWorkspaceV2(state)
	if err != nil {
		return workspaceStamp{}, err
	}
	var nonce [workspaceStageNonce]byte
	rand.Read(nonce[:])
	tmp := filepath.Join(dir, fmt.Sprintf("%s%x%s", workspaceStagePrefix(path), nonce, workspaceStageSuffix))
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return workspaceStamp{}, err
	}
	var info os.FileInfo
	closed, replaced := false, false
	defer func() {
		if !closed {
			_ = f.Close()
		}
		// If Stat failed, only the lock holder's orphan collection can safely
		// clean the unique path later. Path identity is required here.
		if !replaced && info != nil {
			if current, err := workspacePathInfo(tmp); err == nil && os.SameFile(info, current) {
				_ = os.Remove(tmp)
			}
		}
	}()
	if ops.statStage != nil {
		info, err = ops.statStage(f)
	} else {
		info, err = f.Stat()
	}
	if err != nil {
		return workspaceStamp{}, err
	}
	if ops.writeStage != nil {
		err = ops.writeStage(f, data)
		if closeErr := f.Close(); err == nil {
			err = closeErr
		}
	} else {
		err = writeSynced(f, data)
	}
	closed = true
	if err != nil {
		return workspaceStamp{}, err
	}
	readback, written, err := readWorkspaceFile(tmp)
	if err != nil || written.info == nil || !os.SameFile(info, written.info) || sha256.Sum256(data) != written.hash {
		return workspaceStamp{}, ErrDataChanged
	}
	verified, version, err := decodeWorkspace(readback)
	if err != nil || version != dataVersion || len(verified.Projects) != len(state.Projects) {
		return workspaceStamp{}, fmt.Errorf("临时工作区未通过读回校验：%v", err)
	}
	if ops.beforeCheck != nil {
		if err := ops.beforeCheck(tmp); err != nil {
			return workspaceStamp{}, err
		}
	}
	if check != nil {
		if err := check(); err != nil {
			return workspaceStamp{}, err
		}
	}
	// Preserve the current known-good bytes immediately before replacement.
	// The final destination check below still runs after this potentially slow
	// copy, so a concurrent change during backup is caught before rename.
	if ops.backup != nil {
		if err := ops.backup(); err != nil {
			return workspaceStamp{}, err
		}
	}
	// The full destination read can take time. Recheck both files before
	// handing off to the native rename, which cannot compare an expected ID.
	current, err := workspacePathInfo(tmp)
	if err != nil || !sameMetadata(written.info, current) {
		return workspaceStamp{}, ErrDataChanged
	}
	rename := os.Rename
	if ops.rename != nil {
		rename = ops.rename
	}
	if finalCheck != nil {
		if err := finalCheck(); err != nil {
			return workspaceStamp{}, err
		}
	}
	if err := rename(tmp, path); err != nil {
		return workspaceStamp{}, err
	}
	replaced = true
	_ = syncStoreDirectory(dir)
	state.Version = dataVersion
	return written, nil
}

// projectCard projects what the list needs from a project.
func projectCard(p *Project, now time.Time) ProjectCard {
	evaluation := evaluateLegacyHealth(p, now)
	fields := previousFields(p)
	card := ProjectCard{
		ID: p.ID, Name: p.Name, FullName: p.FullName, Description: p.Description,
		URL: p.URL, Homepage: p.Homepage, Language: p.Language,
		Languages: cloneIntMap(p.Languages), Topics: slices.Clone(p.Topics),
		Tags: slices.Clone(p.Tags), Stars: p.Stars, Forks: p.Forks,
		OpenIssues: p.OpenIssues, SizeKB: p.SizeKB, License: p.License,
		DefaultBranch: p.DefaultBranch, Private: p.Private, Fork: p.Fork,
		Archived: p.Archived, CreatedAt: p.CreatedAt, UpdatedAt: p.UpdatedAt,
		PushedAt: p.PushedAt, Stage: p.Stage, Notes: p.Notes, NextStep: p.NextStep,
		Pinned: p.Pinned, ManualRevision: p.manualRevision(), HasReadme: strings.TrimSpace(p.Readme) != "",
		Health: evaluation.Score, HealthGrade: evaluation.Grade, HealthQuality: evaluation.Quality,
		HealthKnownWeight: evaluation.KnownWeight, RepoQuality: fields.Repo.Quality, CommitsQuality: fields.Commits.Quality,
		RemoteMissing: p.isRemoteMissing(), RemoteNotice: p.remoteNotice(),
		NeedsAttention: needsAttention(p, evaluation, now), Activity: normalizeWeeks(p.Activity),
		Focus: p.Focus, Blocked: p.Blocked, BlockerNote: p.BlockerNote, LocalPath: p.LocalPath,
		ReadmeQuality:         fields.Readme.Quality,
		ReadmeAbsentConfirmed: fields.Readme.Quality == QualityConfirmed && fields.Readme.FetchStatus == FetchAbsentConfirmed,
		ReleasesQuality:       fields.Releases.Quality,
		Commits30:             recentCommitCount(p, now),
		MaintenanceStatus:     maintenanceStatus(p, now),
	}
	if p.Fork && p.Upstream != nil {
		upstream := *p.Upstream
		card.Upstream = &upstream
	}
	if len(p.Commits) > 0 {
		c := p.Commits[0]
		card.LatestCommit = &c
	}
	if len(p.Releases) > 0 {
		release := p.Releases[0]
		card.LatestRelease = &release
	}
	return card
}

func cloneIntMap(in map[string]int64) map[string]int64 {
	out := make(map[string]int64, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}
