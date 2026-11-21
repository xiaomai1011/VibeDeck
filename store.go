package main

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
)

//go:embed seed/repos.json
var seedJSON []byte

const dataVersion = 1

type appState struct {
	Version    int         `json:"version"`
	User       UserProfile `json:"user"`
	Projects   []*Project  `json:"projects"`
	Settings   Settings    `json:"settings"`
	SyncedAt   time.Time   `json:"syncedAt"`
	SyncStatus string      `json:"syncStatus"`
	SyncError  string      `json:"syncError"`
	CreatedAt  time.Time   `json:"createdAt"`
}

type seedFile struct {
	Username string     `json:"username"`
	SyncedAt time.Time  `json:"syncedAt"`
	Projects []*Project `json:"projects"`
}

func userDataPath() (string, error) {
	dir, err := mygo.App.Path(mygo.PathUserData)
	if err != nil {
		return "", err
	}
	return dir, nil
}

func statePath() (string, error) {
	dir, err := userDataPath()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "vibedeck.json"), nil
}

func stateFromSeed() (*appState, error) {
	var seed seedFile
	if err := json.Unmarshal(seedJSON, &seed); err != nil {
		return nil, fmt.Errorf("read built-in projects: %w", err)
	}
	now := time.Now()
	projects := seed.Projects
	computeHealth(projects, now)
	return &appState{
		Version: dataVersion,
		User: UserProfile{
			Login:        seed.Username,
			Name:         seed.Username,
			Bio:          "'El Psy Congroo",
			AvatarURL:    "https://avatars.githubusercontent.com/u/319940662?v=4",
			PublicRepos:  6,
			PrivateRepos: 2,
		},
		Projects:   projects,
		Settings:   Settings{Username: seed.Username, IncludeForks: true},
		SyncedAt:   seed.SyncedAt,
		SyncStatus: "seed",
		CreatedAt:  now,
	}, nil
}

func loadState(path string) (*appState, string, error) {
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		state, err := stateFromSeed()
		if err != nil {
			return nil, "", err
		}
		return state, "", saveState(path, state)
	}
	if err != nil {
		return nil, "", fmt.Errorf("read local data: %w", err)
	}
	var state appState
	if err := json.Unmarshal(data, &state); err != nil {
		backup := path + ".corrupt-" + time.Now().Format("20060102-150405")
		_ = os.WriteFile(backup, data, 0o600)
		state, seedErr := stateFromSeed()
		if seedErr != nil {
			return nil, "", fmt.Errorf("local data is damaged (%v) and the built-in copy failed: %w", err, seedErr)
		}
		state.SyncError = "本地数据无法读取，已载入内置项目；原文件备份在 " + filepath.Base(backup)
		return state, state.SyncError, saveState(path, state)
	}
	if state.Projects == nil {
		state.Projects = []*Project{}
	}
	if state.Settings.Username == "" {
		state.Settings.Username = state.User.Login
	}
	normalizeState(&state)
	computeHealth(state.Projects, time.Now())
	return &state, "", nil
}

func normalizeState(state *appState) {
	if state.Version == 0 {
		state.Version = dataVersion
	}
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
		if p.Languages == nil {
			p.Languages = map[string]int64{}
		}
		if p.Tags == nil {
			p.Tags = []string{}
		}
		if p.Topics == nil {
			p.Topics = []string{}
		}
		if p.Commits == nil {
			p.Commits = []Commit{}
		}
		if p.Releases == nil {
			p.Releases = []Release{}
		}
		if len(p.Commits) > 30 {
			p.Commits = p.Commits[:30]
		}
		p.Activity = normalizeWeeks(p.Activity)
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
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	state.Version = dataVersion
	data, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// projectCard projects what the list needs from a project.
func projectCard(p *Project) ProjectCard {
	card := ProjectCard{
		ID: p.ID, Name: p.Name, FullName: p.FullName, Description: p.Description,
		URL: p.URL, Homepage: p.Homepage, Language: p.Language,
		Languages: cloneIntMap(p.Languages), Topics: slices.Clone(p.Topics),
		Tags: slices.Clone(p.Tags), Stars: p.Stars, Forks: p.Forks,
		OpenIssues: p.OpenIssues, SizeKB: p.SizeKB, License: p.License,
		DefaultBranch: p.DefaultBranch, Private: p.Private, Fork: p.Fork,
		Archived: p.Archived, CreatedAt: p.CreatedAt, UpdatedAt: p.UpdatedAt,
		PushedAt: p.PushedAt, Stage: p.Stage, Notes: p.Notes, NextStep: p.NextStep,
		Pinned: p.Pinned, HasReadme: strings.TrimSpace(p.Readme) != "",
		Health: p.Health, HealthGrade: p.HealthGrade,
		Activity: slices.Clone(p.Activity),
	}
	if len(p.Commits) > 0 {
		c := p.Commits[0]
		card.LatestCommit = &c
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
