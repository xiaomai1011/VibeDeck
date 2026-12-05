package deck

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"strings"
	"time"
)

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

type AIRuleFile struct {
	Path       string `json:"path"`
	Name       string `json:"name"`
	Source     string `json:"source"`
	Content    string `json:"content"`
	RenderHTML string `json:"renderHTML"`
	Truncated  bool   `json:"truncated,omitempty"`
}

type ForkUpstream struct {
	ParentFullName string      `json:"parentFullName,omitempty"`
	ParentBranch   string      `json:"parentBranch,omitempty"`
	ParentURL      string      `json:"parentURL,omitempty"`
	AheadBy        int         `json:"aheadBy"`
	BehindBy       int         `json:"behindBy"`
	Status         string      `json:"status,omitempty"`
	CompareURL     string      `json:"compareURL,omitempty"`
	Quality        DataQuality `json:"quality,omitempty"`
	CheckedAt      time.Time   `json:"checkedAt,omitzero"`
}

type HealthPoint struct {
	Date  string `json:"date"`
	Score int    `json:"score"`
}

// Project is everything the app knows about one repository: what GitHub
// returned, and the notes the user keeps about it.
type Project struct {
	ID                int64               `json:"id"`
	Name              string              `json:"name"`
	FullName          string              `json:"fullName"`
	Description       string              `json:"description"`
	URL               string              `json:"url"`
	Homepage          string              `json:"homepage"`
	Language          string              `json:"language"`
	Languages         map[string]int64    `json:"languages"`
	Topics            []string            `json:"topics"`
	Tags              []string            `json:"tags"`
	Stars             int                 `json:"stars"`
	Forks             int                 `json:"forks"`
	OpenIssues        int                 `json:"openIssues"`
	SizeKB            int                 `json:"sizeKB"`
	License           string              `json:"license"`
	DefaultBranch     string              `json:"defaultBranch"`
	Private           bool                `json:"private"`
	Fork              bool                `json:"fork"`
	Upstream          *ForkUpstream       `json:"upstream,omitempty"`
	Archived          bool                `json:"archived"`
	CreatedAt         time.Time           `json:"createdAt"`
	UpdatedAt         time.Time           `json:"updatedAt"`
	PushedAt          time.Time           `json:"pushedAt"`
	Stage             Stage               `json:"stage"`
	Notes             string              `json:"notes"`
	NextStep          string              `json:"nextStep"`
	Pinned            bool                `json:"pinned"`
	Readme            string              `json:"readme"`
	Commits           []Commit            `json:"commits"`
	Releases          []Release           `json:"releases"`
	Activity          []int               `json:"activity"`
	Health            int                 `json:"health"`
	HealthGrade       string              `json:"healthGrade"`
	HealthVerified    bool                `json:"healthVerified,omitempty"`
	Fields            *ProjectFieldStates `json:"fields,omitempty"`
	Example           bool                `json:"example,omitempty"` // bundled or explicitly confirmed example
	HistoricalExample string              `json:"historicalExample,omitempty"`
	Focus             bool                `json:"focus,omitempty"`
	Blocked           bool                `json:"blocked,omitempty"`
	BlockerNote       string              `json:"blockerNote,omitempty"`
	LocalPath         string              `json:"localPath,omitempty"`
}

// remoteMissingMarker is written into the repo field state when a complete
// repository list no longer contains a project that was observed earlier.
const remoteMissingMarker = "MissingFromList"

// isRemoteMissing reports whether a complete GitHub list has already told us
// that this repository is gone from the account. The marker is persisted in the
// field state, so it also recognizes records written before this projection
// existed, without any migration.
func (p *Project) isRemoteMissing() bool {
	return p != nil && p.Fields != nil && p.Fields.Repo.FetchStatus == FetchUnavailable &&
		strings.Contains(p.Fields.Repo.Message, remoteMissingMarker)
}

// remoteNotice explains, in user-facing terms, why a missing repository is
// still part of the workspace.
func (p *Project) remoteNotice() string {
	if !p.isRemoteMissing() {
		return ""
	}
	return "GitHub 完整列表未返回该仓库，可能已在远端删除、转为私有或当前令牌无权限；本地笔记与绑定已保留。"
}

// manualRevision identifies the current manual metadata within this project.
func (p *Project) manualRevision() string {
	data := binary.AppendVarint(nil, p.ID)
	// Fixed flag positions and length-prefixed strings keep the encoding
	// unambiguous. Nil and empty tags both have a count of zero.
	var flags byte
	if p.Example {
		flags |= 1
	}
	if p.Pinned {
		flags |= 2
	}
	if p.Focus {
		flags |= 4
	}
	if p.Blocked {
		flags |= 8
	}
	data = append(data, flags)
	appendString := func(value string) {
		data = binary.AppendUvarint(data, uint64(len(value)))
		data = append(data, value...)
	}
	appendString(string(p.Stage))
	appendString(p.Notes)
	appendString(p.NextStep)
	appendString(p.BlockerNote)
	appendString(p.LocalPath)
	data = binary.AppendUvarint(data, uint64(len(p.Tags)))
	for _, tag := range p.Tags {
		appendString(tag)
	}
	digest := sha256.Sum256(data)
	return hex.EncodeToString(digest[:])
}

// MaintenanceStatus describes a project's current maintenance activity.
type MaintenanceStatus string

const (
	MaintenanceActive   MaintenanceStatus = "active"
	MaintenanceSteady   MaintenanceStatus = "steady"
	MaintenanceDrifting MaintenanceStatus = "drifting"
	MaintenanceBlocked  MaintenanceStatus = "blocked"
	MaintenancePaused   MaintenanceStatus = "paused"
	MaintenanceArchived MaintenanceStatus = "archived"
	MaintenanceUnknown  MaintenanceStatus = "unknown"
)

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
	ID                    int64            `json:"id"`
	Name                  string           `json:"name"`
	FullName              string           `json:"fullName"`
	Description           string           `json:"description"`
	URL                   string           `json:"url"`
	Homepage              string           `json:"homepage"`
	Language              string           `json:"language"`
	Languages             map[string]int64 `json:"languages"`
	Topics                []string         `json:"topics"`
	Tags                  []string         `json:"tags"`
	Stars                 int              `json:"stars"`
	Forks                 int              `json:"forks"`
	OpenIssues            int              `json:"openIssues"`
	SizeKB                int              `json:"sizeKB"`
	License               string           `json:"license"`
	DefaultBranch         string           `json:"defaultBranch"`
	Private               bool             `json:"private"`
	Fork                  bool             `json:"fork"`
	Upstream              *ForkUpstream    `json:"upstream,omitempty"`
	Archived              bool             `json:"archived"`
	CreatedAt             time.Time        `json:"createdAt"`
	UpdatedAt             time.Time        `json:"updatedAt"`
	PushedAt              time.Time        `json:"pushedAt"`
	Stage                 Stage            `json:"stage"`
	Notes                 string           `json:"notes"`
	NextStep              string           `json:"nextStep"`
	Pinned                bool             `json:"pinned"`
	ManualRevision        string           `json:"manualRevision"`
	HasReadme             bool             `json:"hasReadme"`
	HasAIRules            bool             `json:"hasAIRules"`
	Health                int              `json:"health"`
	HealthTrend           []HealthPoint    `json:"healthTrend,omitempty"`
	HealthDelta           int              `json:"healthDelta,omitempty"`
	HealthDeltaKnown      bool             `json:"healthDeltaKnown,omitempty"`
	HealthGrade           string           `json:"healthGrade"`
	HealthQuality         string           `json:"healthQuality"`
	HealthKnownWeight     int              `json:"healthKnownWeight"`
	RepoQuality           DataQuality      `json:"repoQuality"`
	CommitsQuality        DataQuality      `json:"commitsQuality"`
	RemoteMissing         bool             `json:"remoteMissing,omitempty"`
	RemoteNotice          string           `json:"remoteNotice,omitempty"`
	NeedsAttention        bool             `json:"needsAttention"`
	Activity              []int            `json:"activity"`
	LatestCommit          *Commit          `json:"latestCommit"`
	Focus                 bool             `json:"focus"`
	Blocked               bool             `json:"blocked"`
	BlockerNote           string           `json:"blockerNote"`
	LocalPath             string           `json:"localPath"`
	ReadmeQuality         DataQuality      `json:"readmeQuality"`
	ReadmeAbsentConfirmed bool             `json:"readmeAbsentConfirmed"`
	ReleasesQuality       DataQuality      `json:"releasesQuality"`
	Commits30             int              `json:"commits30"`
	LatestRelease         *Release         `json:"latestRelease"`

	MaintenanceStatus MaintenanceStatus `json:"maintenanceStatus"`
}

// ProjectDetail is a project with everything the detail page shows.
type ProjectDetail struct {
	Project             ProjectCard  `json:"project"`
	ReadmeHTML          string       `json:"readmeHTML"`
	ReadmeNotice        string       `json:"readmeNotice,omitempty"`
	ReadmePreviewNotice string       `json:"readmePreviewNotice,omitempty"`
	AIRules             []AIRuleFile `json:"aiRules,omitempty"`
	RemoteNotice        string       `json:"remoteNotice,omitempty"`
	Commits             []Commit     `json:"commits"`
	Releases            []Release    `json:"releases"`
	HealthParts         []HealthPart `json:"healthParts"`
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
	Total             int            `json:"total"`
	Public            int            `json:"public"`
	Private           int            `json:"private"`
	Forks             int            `json:"forks"`
	Pinned            int            `json:"pinned"`
	Stars             int            `json:"stars"`
	TotalForks        int            `json:"totalForks"`
	OpenIssues        int            `json:"openIssues"`
	Active30          int            `json:"active30"`
	Stale60           int            `json:"stale60"`
	NeedsAttention    int            `json:"needsAttention"`
	HealthEvaluated   int            `json:"healthEvaluated"`
	AverageHealth     int            `json:"averageHealth"`
	RepoMetricsCount  int            `json:"repoMetricsCount"`
	ActivityEvaluated int            `json:"activityEvaluated"`
	Languages         []LanguageStat `json:"languages"`
	Stages            []StageStat    `json:"stages"`
	Tags              []TagStat      `json:"tags"`
	Focused           int            `json:"focused"`
	Blocked           int            `json:"blocked"`
	LocalBound        int            `json:"localBound"`
	RemoteMissing     int            `json:"remoteMissing,omitempty"`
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

// Settings are the user's sync and desktop preferences, saved with the projects.
type Settings struct {
	Username            string `json:"username"`
	IncludeForks        bool   `json:"includeForks"`
	SyncOnStart         bool   `json:"syncOnStart"`
	AllowExternalToken  bool   `json:"allowExternalToken,omitempty"`
	SyncIntervalMinutes int    `json:"syncIntervalMinutes,omitempty"`
	IncludeOrgRepos     bool   `json:"includeOrgRepos,omitempty"`
	CloseToTray         bool   `json:"closeToTray,omitempty"`
	// CloseAction is this machine's window-close preference: ask, tray, or
	// exit. Older workspaces only have CloseToTray, which stays authoritative
	// when CloseAction is empty or unknown.
	CloseAction string `json:"closeAction,omitempty"`
	// This machine's local desktop tools. They never travel with an export or
	// an import, and an empty value means "choose automatically".
	PreferredEditor   string `json:"preferredEditor,omitempty"`
	PreferredTerminal string `json:"preferredTerminal,omitempty"`
	// Missing preferences enable startup checks and select stable releases.
	DisableAutoUpdateCheck  bool `json:"disableAutoUpdateCheck,omitempty"`
	UpdateIncludePrerelease bool `json:"updateIncludePrerelease,omitempty"`
}

// SettingsView is the settings plus what the app knows about the token,
// without ever sending the token itself to the frontend.
type SettingsView struct {
	Username                string `json:"username"`
	IncludeForks            bool   `json:"includeForks"`
	SyncOnStart             bool   `json:"syncOnStart"`
	SyncIntervalMinutes     int    `json:"syncIntervalMinutes"`
	IncludeOrgRepos         bool   `json:"includeOrgRepos"`
	CloseToTray             bool   `json:"closeToTray"`
	CloseAction             string `json:"closeAction"`
	CanCloseToTray          bool   `json:"canCloseToTray"`
	PreferredEditor         string `json:"preferredEditor"`
	PreferredTerminal       string `json:"preferredTerminal"`
	AutoCheckUpdates        bool   `json:"autoCheckUpdates"`
	UpdateIncludePrerelease bool   `json:"updateIncludePrerelease"`
	TokenSaved              bool   `json:"tokenSaved"`
	TokenHint               string `json:"tokenHint"`
	TokenSource             string `json:"tokenSource"`
	TokenExternal           bool   `json:"tokenExternal"`
	TokenWarning            string `json:"tokenWarning"`
	TokenValid              bool   `json:"tokenValid"`
	TokenInvalid            bool   `json:"tokenInvalid"`
	TokenConsentSource      string `json:"tokenConsentSource"`
	AllowExternalToken      bool   `json:"allowExternalToken"`
	CanConfigureToken       bool   `json:"canConfigureToken"`
	AccountLogin            string `json:"accountLogin"`
	AccountState            string `json:"accountState"`
}

// ExampleReview identifies a local project requiring an explicit provenance decision.
type ExampleReview struct {
	ID       int64  `json:"id"`
	FullName string `json:"fullName"`
}

// Snapshot is everything the workspace page needs in one call.
type Snapshot struct {
	User             UserProfile     `json:"user"`
	Projects         []ProjectCard   `json:"projects"`
	Stats            Stats           `json:"stats"`
	Settings         SettingsView    `json:"settings"`
	LastSync         string          `json:"lastSync"` // last verified complete run
	LastSyncRun      *SyncRun        `json:"lastSyncRun,omitempty"`
	ExampleMode      bool            `json:"exampleMode"`
	ArchivedExamples int             `json:"archivedExamples"`
	ExampleReviews   []ExampleReview `json:"exampleReviews"`
	LastSyncStatus   string          `json:"lastSyncStatus"`
	LastSyncError    string          `json:"lastSyncError"`
	DataPath         string          `json:"dataPath"`
	AppVersion       string          `json:"appVersion"`
	SyncRunning      bool            `json:"syncRunning"`
	ReadOnlyReason   string          `json:"readOnlyReason"`
	CanImport        bool            `json:"canImport"`
	CanManageLocal   bool            `json:"canManageLocal"`
}

// ProjectMetaInput is the part of a project the user edits.
type ProjectMetaInput struct {
	ID          int64    `json:"id"`
	Stage       Stage    `json:"stage"`
	Tags        []string `json:"tags"`
	Notes       string   `json:"notes"`
	NextStep    string   `json:"nextStep"`
	Pinned      bool     `json:"pinned"`
	IfUnchanged string   `json:"ifUnchanged,omitempty"`
	Focus       *bool    `json:"focus,omitempty"`
	Blocked     *bool    `json:"blocked,omitempty"`
	BlockerNote *string  `json:"blockerNote,omitempty"`
}

// SettingsInput saves the sync preferences and, when given, a token.
type SettingsInput struct {
	Username            string `json:"username"`
	IncludeForks        bool   `json:"includeForks"`
	SyncOnStart         bool   `json:"syncOnStart"`
	Token               string `json:"token"`
	ClearToken          bool   `json:"clearToken"`
	AllowExternalToken  *bool  `json:"allowExternalToken,omitempty"`
	ConfirmLegacyOwner  bool   `json:"confirmLegacyOwner,omitempty"`
	SyncIntervalMinutes *int   `json:"syncIntervalMinutes,omitempty"`
	IncludeOrgRepos     *bool  `json:"includeOrgRepos,omitempty"`
}

// TestConnectionOptions lets a connection test evaluate unsaved form options
// without mutating persisted workspace state or credentials.
type TestConnectionOptions struct {
	AllowExternalToken *bool `json:"allowExternalToken,omitempty"`
	ConfirmLegacyOwner bool  `json:"confirmLegacyOwner,omitempty"`
}

// ConnectionInfo is what a GitHub connection test found.
type ConnectionInfo struct {
	Login             string `json:"login"`
	Name              string `json:"name"`
	Bio               string `json:"bio"`
	AvatarURL         string `json:"avatarURL"`
	PublicRepos       int    `json:"publicRepos"`
	PrivateRepos      int    `json:"privateRepos"`
	PrivateReposKnown bool   `json:"privateReposKnown,omitempty"`
	HasPrivateAccess  bool   `json:"hasPrivateAccess,omitempty"`
	HasToken          bool   `json:"hasToken"`
	TokenSource       string `json:"tokenSource"`
	TokenExternal     bool   `json:"tokenExternal"`
	TokenWarning      string `json:"tokenWarning"`
	TokenValid        bool   `json:"tokenValid"`
	Message           string `json:"message"`
}

// SyncProgress is broadcast while a sync runs and when it ends.
type SyncProgress struct {
	Status     string      `json:"status"`
	Done       int         `json:"done"`
	Total      int         `json:"total"`
	Message    string      `json:"message"`
	At         time.Time   `json:"at"`
	Report     *SyncReport `json:"report,omitempty"`
	Background bool        `json:"background,omitempty"`
}

// SyncRun records one attempt. The field counts describe detail endpoints;
// a valid 304 contributes to verification, never to a content change.
type SyncRun struct {
	StartedAt      time.Time `json:"startedAt"`
	EndedAt        time.Time `json:"endedAt"`
	Listed         int       `json:"listed"`
	Read           int       `json:"read"`
	ErrorCount     int       `json:"errorCount"`
	Coverage       string    `json:"coverage"`
	Complete       bool      `json:"complete"`
	VerifiedFields int       `json:"verifiedFields,omitempty"`
	FailedFields   int       `json:"failedFields,omitempty"`
	Added          int       `json:"added,omitempty"`
	Updated        int       `json:"updated,omitempty"`
}

const (
	syncComplete  = "complete"
	syncPartial   = "partial"
	syncFailed    = "failed"
	syncCancelled = "cancelled"
)

// SyncReport says what one sync verified and actually changed.
type SyncReport struct {
	Run            SyncRun       `json:"run"`
	Message        string        `json:"message"`
	Added          int           `json:"added"`
	Updated        int           `json:"updated"`
	Removed        int           `json:"removed"`
	Warnings       []string      `json:"warnings"`
	WarningDetails []SyncWarning `json:"warningDetails,omitempty"`
	SyncedAt       time.Time     `json:"syncedAt"` // set only when this attempt completes
	UsedToken      bool          `json:"usedToken"`
}
