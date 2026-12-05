package deck

import (
	"context"
	"errors"
	"strconv"
	"strings"
)

var (
	errGitHubIdentityMissing  = errors.New("GitHub 未返回可确认的账号身份。此工作区未合并远程数据。")
	errGitHubIdentityMismatch = errors.New("GitHub 账号与此工作区绑定的账号不同。请重新授权原账号，或使用独立的数据目录。")
	errGitHubLoginMismatch    = errors.New("GitHub 验证的用户名与输入不一致。请检查用户名或重新授权。")
	errLegacyIdentityUnknown  = errors.New("旧工作区的账号归属无法确认。可以继续浏览或导出原件；请使用独立的数据目录连接 GitHub。")
	errLegacyIdentityConfirm  = errors.New("请在设置中确认旧项目属于此 GitHub 账号，然后保存设置。")
	errLegacyUsernameChange   = errors.New("旧工作区尚未绑定。请先恢复原归属用户名并确认身份；不同账号请使用独立的数据目录。")
	errHistoricalReview       = errors.New("请先在设置中核对来源待确认的旧项目，再连接或同步 GitHub。")
)

type workspaceIdentity struct {
	id    int64
	login string
	state string
}

func repoMatchesListIdentity(repo ghRepo, user ghUser, expandedScope bool) bool {
	owner, _, _ := strings.Cut(repo.FullName, "/")
	loginMatches := strings.EqualFold(owner, user.Login)
	if repo.Owner == nil {
		return loginMatches || expandedScope
	}
	idMatches := repo.Owner.ID == user.ID
	if expandedScope {
		// Other owners are expected, but the authenticated account's ID
		// and login must still agree whenever either identifies the owner.
		return loginMatches == idMatches
	}
	return loginMatches && idMatches
}

func validGitHubLogin(login string) bool {
	return len(login) <= 100 && validRepoSegment(login)
}

func (s *appState) githubIdentity() workspaceIdentity {
	if hasPendingHistoricalExamples(s) {
		return workspaceIdentity{state: "historical-review"}
	}
	if s.AccountID > 0 {
		state := "bound"
		if s.ImportedIdentityPending {
			state = "import-pending"
		}
		return workspaceIdentity{id: s.AccountID, login: s.User.Login, state: state}
	}
	if !s.hasLegacyGitHubData() {
		return workspaceIdentity{state: "unbound"}
	}
	unknown := workspaceIdentity{state: "legacy-unknown"}
	login := s.User.Login
	if !validGitHubLogin(login) {
		return unknown
	}
	found := false
	for _, p := range s.Projects {
		if p == nil || p.Example {
			continue
		}
		owner, repo, ok := strings.Cut(p.FullName, "/")
		if !ok || !validRepoSegment(repo) || !strings.EqualFold(owner, login) {
			return unknown
		}
		found = true
	}
	if !found {
		return unknown
	}
	if s.LegacyLoginFromSettings && s.Settings.Username != "" && !strings.EqualFold(s.Settings.Username, login) {
		return unknown
	}
	if s.Settings.Username != "" && !strings.EqualFold(s.Settings.Username, login) {
		return workspaceIdentity{login: login, state: "legacy-recoverable"}
	}
	return workspaceIdentity{login: login, state: "legacy-confirmable"}
}

// A legacy username copied from settings is a hint, not a verified login.
// Never manufacture a target from the synthetic seed display profile.
func recoverLegacyIdentityFields(state *appState) {
	login, target := state.User.Login, state.Settings.Username
	if state.AccountID > 0 || state.SyncStatus == "seed" && !state.hasLegacyGitHubData() {
		return
	}
	if login == "" && validGitHubLogin(target) {
		state.User.Login = target
		state.LegacyLoginFromSettings = true
	}
	if target == "" && validGitHubLogin(login) {
		state.Settings.Username = login
	}
}

func (scope workspaceIdentity) canConfirm() bool {
	return scope.state == "legacy-confirmable" || scope.state == "legacy-recoverable" || scope.state == "import-pending"
}

func (scope workspaceIdentity) checkLegacyTarget(target string) error {
	if scope.state != "legacy-confirmable" && scope.state != "legacy-recoverable" {
		return nil
	}
	if target == "" || !strings.EqualFold(target, scope.login) {
		return errLegacyUsernameChange
	}
	return nil
}

func (s *appState) hasLegacyGitHubData() bool {
	for _, p := range s.Projects {
		if p != nil && !p.Example {
			return true
		}
	}
	// An old empty workspace can still contain data tied to an unknown account.
	return s.CompleteSyncVerified || (!s.exampleMode() && !s.SyncedAt.IsZero() && s.SyncStatus != "seed") ||
		len(s.WeeklyPlans) != 0 || len(s.Inbox) != 0 || len(s.Snapshots) != 0
}

func (scope workspaceIdentity) check(user ghUser, username string, confirmLegacy bool) error {
	if scope.state == "historical-review" {
		return errHistoricalReview
	}
	if err := scope.checkLegacyTarget(username); err != nil {
		return err
	}
	if user.ID <= 0 || !validGitHubLogin(user.Login) {
		return errGitHubIdentityMissing
	}
	if scope.id > 0 && user.ID != scope.id {
		return errGitHubIdentityMismatch
	}
	if username != "" && !strings.EqualFold(user.Login, username) &&
		(scope.id == 0 || !strings.EqualFold(username, scope.login)) {
		return errGitHubLoginMismatch
	}
	switch scope.state {
	case "legacy-unknown":
		return errLegacyIdentityUnknown
	case "import-pending":
		if !confirmLegacy {
			return errLegacyIdentityConfirm
		}
	case "legacy-confirmable", "legacy-recoverable":
		if !strings.EqualFold(scope.login, user.Login) {
			return errLegacyIdentityUnknown
		}
		if !confirmLegacy {
			return errLegacyIdentityConfirm
		}
	}
	return nil
}

func (c *githubClient) identify(ctx context.Context, username string, scope workspaceIdentity, confirmLegacy bool) (FetchResult[ghUser], string, error) {
	if scope.state == "historical-review" {
		return FetchResult[ghUser]{}, "", errHistoricalReview
	}
	if err := scope.checkLegacyTarget(username); err != nil {
		return FetchResult[ghUser]{}, "", err
	}
	fetched, warning := c.fetchUserWithWarning(ctx, username)
	if cause := context.Cause(ctx); cause != nil {
		return fetched, warning, cause
	}
	// An anonymous lookup of a previously verified login may encounter a
	// renamed or reassigned username. Only the already-bound ID can recover it.
	if c.token == "" && scope.id > 0 && strings.EqualFold(username, scope.login) &&
		(fetched.Meta.HTTPStatus == 404 || fetched.Meta.hasRepresentation() && fetched.Value.ID != scope.id) {
		fetched, _ = requestJSON(ctx, c, "/user/"+strconv.FormatInt(scope.id, 10), func(user ghUser) bool {
			return validGitHubLogin(user.Login)
		})
	}
	if err := fetched.Meta.Err(); err != nil {
		return fetched, warning, err
	}
	return fetched, warning, scope.check(fetched.Value, username, confirmLegacy)
}
