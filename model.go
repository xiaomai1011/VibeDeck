package main

import "time"

// Stage is the lifecycle stage of a project, chosen by hand.
type Stage string

// The stages a project can be in.
const (
	StageIdea        Stage = "idea"
	StagePrototype   Stage = "prototype"
	StageBuilding    Stage = "building"
	StageReleased    Stage = "released"
	StageMaintaining Stage = "maintaining"
	StagePaused      Stage = "paused"
)

// stageOrder is the order stages are shown in.
var stageOrder = []Stage{StageIdea, StagePrototype, StageBuilding, StageReleased, StageMaintaining, StagePaused}

// Valid reports whether s is a stage the app knows.
func (s Stage) Valid() bool {
	for _, stage := range stageOrder {
		if s == stage {
			return true
		}
	}
	return false
}

// Commit is one commit of a project, reduced to what the app shows.
type Commit struct {
	SHA     string    `json:"sha"`
	Message string    `json:"message"`
	Author  string    `json:"author"`
	Date    time.Time `json:"date"`
	URL     string    `json:"url"`
}

// Release is one published release.
type Release struct {
	Tag         string    `json:"tag"`
	Name        string    `json:"name"`
	PublishedAt time.Time `json:"publishedAt"`
	URL         string    `json:"url"`
}

// Project is everything the app knows about one repository: what GitHub
// returned, and the notes the user keeps about it.
type Project struct {
	ID            int64            `json:"id"`
	Name          string           `json:"name"`
	FullName      string           `json:"fullName"`
	Description   string           `json:"description"`
	URL           string           `json:"url"`
	Homepage      string           `json:"homepage"`
	Language      string           `json:"language"`
	Languages     map[string]int64 `json:"languages"`
	Topics        []string         `json:"topics"`
	Tags          []string         `json:"tags"`
	Stars         int              `json:"stars"`
	Forks         int              `json:"forks"`
	OpenIssues    int              `json:"openIssues"`
	SizeKB        int              `json:"sizeKB"`
	License       string           `json:"license"`
	DefaultBranch string           `json:"defaultBranch"`
	Private       bool             `json:"private"`
	Fork          bool             `json:"fork"`
	Archived      bool             `json:"archived"`
	CreatedAt     time.Time        `json:"createdAt"`
	UpdatedAt     time.Time        `json:"updatedAt"`
	PushedAt      time.Time        `json:"pushedAt"`
	Stage         Stage            `json:"stage"`
	Notes         string           `json:"notes"`
	NextStep      string           `json:"nextStep"`
	Pinned        bool             `json:"pinned"`
	Readme        string           `json:"readme"`
	Commits       []Commit         `json:"commits"`
	Releases      []Release        `json:"releases"`
	Activity      []int            `json:"activity"`
	Health        int              `json:"health"`
	HealthGrade   string           `json:"healthGrade"`
}

// HealthPart is one ingredient of a project's health score.
type HealthPart struct {
	Key    string `json:"key"`
	Label  string `json:"label"`
	Score  int    `json:"score"`
	Max    int    `json:"max"`
	Detail string `json:"detail"`
}

// ProjectCard is the compact shape the list and dashboard render. The full
// README stays behind GetProject so a list of many projects stays small.
type ProjectCard struct {
	ID            int64            `json:"id"`
	Name          string           `json:"name"`
	FullName      string           `json:"fullName"`
	Description   string           `json:"description"`
	URL           string           `json:"url"`
	Homepage      string           `json:"homepage"`
	Language      string           `json:"language"`
	Languages     map[string]int64 `json:"languages"`
	Topics        []string         `json:"topics"`
	Tags          []string         `json:"tags"`
	Stars         int              `json:"stars"`
	Forks         int              `json:"forks"`
	OpenIssues    int              `json:"openIssues"`
	SizeKB        int              `json:"sizeKB"`
	License       string           `json:"license"`
	DefaultBranch string           `json:"defaultBranch"`
	Private       bool             `json:"private"`
	Fork          bool             `json:"fork"`
	Archived      bool             `json:"archived"`
	CreatedAt     time.Time        `json:"createdAt"`
	UpdatedAt     time.Time        `json:"updatedAt"`
	PushedAt      time.Time        `json:"pushedAt"`
	Stage         Stage            `json:"stage"`
	Notes         string           `json:"notes"`
	NextStep      string           `json:"nextStep"`
	Pinned        bool             `json:"pinned"`
	HasReadme     bool             `json:"hasReadme"`
	Health        int              `json:"health"`
	HealthGrade   string           `json:"healthGrade"`
	Activity      []int            `json:"activity"`
	LatestCommit  *Commit          `json:"latestCommit"`
}

// ProjectDetail is a project with everything the detail page shows.
type ProjectDetail struct {
	Project     ProjectCard  `json:"project"`
	ReadmeHTML  string       `json:"readmeHTML"`
	Commits     []Commit     `json:"commits"`
	Releases    []Release    `json:"releases"`
	HealthParts []HealthPart `json:"healthParts"`
}

// LanguageStat is one language's share of all repository bytes.
type LanguageStat struct {
	Name    string  `json:"name"`
	Bytes   int64   `json:"bytes"`
	Count   int     `json:"count"`
	Percent float64 `json:"percent"`
}

// StageStat counts projects in one stage.
type StageStat struct {
	Stage Stage `json:"stage"`
	Count int   `json:"count"`
}

// TagStat counts how often a tag is used.
type TagStat struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

// Stats summarizes the whole workspace.
type Stats struct {
	Total          int            `json:"total"`
	Public         int            `json:"public"`
	Private        int            `json:"private"`
	Forks          int            `json:"forks"`
	Pinned         int            `json:"pinned"`
	Stars          int            `json:"stars"`
	TotalForks     int            `json:"totalForks"`
	OpenIssues     int            `json:"openIssues"`
	Active30       int            `json:"active30"`
	Stale60        int            `json:"stale60"`
	NeedsAttention int            `json:"needsAttention"`
	Languages      []LanguageStat `json:"languages"`
	Stages         []StageStat    `json:"stages"`
	Tags           []TagStat      `json:"tags"`
}

// UserProfile is the GitHub account the workspace belongs to.
type UserProfile struct {
	Login        string `json:"login"`
	Name         string `json:"name"`
	Bio          string `json:"bio"`
	AvatarURL    string `json:"avatarURL"`
	PublicRepos  int    `json:"publicRepos"`
	PrivateRepos int    `json:"privateRepos"`
}

// Settings are the user's sync preferences, saved with the projects.
type Settings struct {
	Username     string `json:"username"`
	IncludeForks bool   `json:"includeForks"`
	SyncOnStart  bool   `json:"syncOnStart"`
}

// SettingsView is the settings plus what the app knows about the token,
// without ever sending the token itself to the frontend.
type SettingsView struct {
	Username     string `json:"username"`
	IncludeForks bool   `json:"includeForks"`
	SyncOnStart  bool   `json:"syncOnStart"`
	TokenSaved   bool   `json:"tokenSaved"`
	TokenHint    string `json:"tokenHint"`
	TokenSource  string `json:"tokenSource"`
}

// Snapshot is everything the workspace page needs in one call.
type Snapshot struct {
	User           UserProfile   `json:"user"`
	Projects       []ProjectCard `json:"projects"`
	Stats          Stats         `json:"stats"`
	Settings       SettingsView  `json:"settings"`
	LastSync       string        `json:"lastSync"`
	LastSyncStatus string        `json:"lastSyncStatus"`
	LastSyncError  string        `json:"lastSyncError"`
	DataPath       string        `json:"dataPath"`
	AppVersion     string        `json:"appVersion"`
	SyncRunning    bool          `json:"syncRunning"`
}

// ProjectMetaInput is the part of a project the user edits.
type ProjectMetaInput struct {
	ID       int64    `json:"id"`
	Stage    Stage    `json:"stage"`
	Tags     []string `json:"tags"`
	Notes    string   `json:"notes"`
	NextStep string   `json:"nextStep"`
	Pinned   bool     `json:"pinned"`
}

// SettingsInput saves the sync preferences and, when given, a token.
type SettingsInput struct {
	Username     string `json:"username"`
	IncludeForks bool   `json:"includeForks"`
	SyncOnStart  bool   `json:"syncOnStart"`
	Token        string `json:"token"`
	ClearToken   bool   `json:"clearToken"`
}

// ConnectionInfo is what a GitHub connection test found.
type ConnectionInfo struct {
	Login        string `json:"login"`
	Name         string `json:"name"`
	Bio          string `json:"bio"`
	AvatarURL    string `json:"avatarURL"`
	PublicRepos  int    `json:"publicRepos"`
	PrivateRepos int    `json:"privateRepos"`
	HasToken     bool   `json:"hasToken"`
	TokenSource  string `json:"tokenSource"`
	Message      string `json:"message"`
}

// SyncProgress is broadcast while a sync runs and when it ends.
type SyncProgress struct {
	Status  string    `json:"status"`
	Done    int       `json:"done"`
	Total   int       `json:"total"`
	Message string    `json:"message"`
	At      time.Time `json:"at"`
}

// SyncReport says what one sync changed.
type SyncReport struct {
	Added     int       `json:"added"`
	Updated   int       `json:"updated"`
	Removed   int       `json:"removed"`
	Warnings  []string  `json:"warnings"`
	SyncedAt  time.Time `json:"syncedAt"`
	UsedToken bool      `json:"usedToken"`
}
