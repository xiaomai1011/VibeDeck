package deck

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"time"
)

const syncHistoryLimit = 20

// Only anonymous listings can establish the same visibility across restart
// without persisting a credential fingerprint or assuming equivalent grants.
type publicRepoListProof struct {
	UserID       int64   `json:"userId"`
	IncludeForks bool    `json:"includeForks"`
	IDs          []int64 `json:"repoIds"`
}

func (p *publicRepoListProof) matches(userID int64, includeForks bool) bool {
	return p != nil && userID > 0 && p.UserID == userID && p.IncludeForks == includeForks
}

// authRepoListProof is the authenticated counterpart of publicRepoListProof.
// It stores only a salted digest of the credential, never the token itself, so
// a restart can still prove that the same credential saw this exact list.
type authRepoListProof struct {
	UserID           int64   `json:"userId"`
	CredentialDigest string  `json:"credentialDigest"`
	IncludeForks     bool    `json:"includeForks"`
	IncludeOrgRepos  bool    `json:"includeOrgRepos,omitempty"`
	IDs              []int64 `json:"repoIds"`
}

func (p *authRepoListProof) matches(userID int64, includeForks, includeOrgRepos bool, digest string) bool {
	return p != nil && userID > 0 && p.UserID == userID && p.IncludeForks == includeForks &&
		p.IncludeOrgRepos == includeOrgRepos && p.CredentialDigest != "" && p.CredentialDigest == digest
}

// credentialDigest salts the token with a non-secret workspace value so the
// persisted proof can identify one credential without ever storing it.
func credentialDigest(salt time.Time, token string) string {
	if token == "" {
		return ""
	}
	workspaceSalt := salt.UTC().Format(time.RFC3339Nano)
	if workspaceSalt == "" || salt.IsZero() {
		workspaceSalt = "vibedeck"
	}
	sum := sha256.Sum256([]byte(workspaceSalt + "\x00" + token))
	return hex.EncodeToString(sum[:])
}

func validCredentialDigest(digest string) bool {
	if len(digest) != 2*sha256.Size {
		return false
	}
	for _, c := range digest {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

func (s *appState) recordSyncRun(run SyncRun, diagnostic string) {
	start := max(0, len(s.SyncRuns)-syncHistoryLimit+1)
	s.SyncRuns = append(slices.Clone(s.SyncRuns[start:]), run)
	s.SyncStatus, s.SyncError = run.Coverage, diagnostic
	if run.Complete {
		s.SyncedAt = run.EndedAt
		s.CompleteSyncVerified = true
	}
}

func (s *appState) syncSummary() (string, *SyncRun, string) {
	var run *SyncRun
	status := s.SyncStatus
	if n := len(s.SyncRuns); n > 0 {
		last := s.SyncRuns[n-1]
		run, status = &last, last.Coverage
	}
	switch status {
	case syncComplete, syncPartial, syncFailed, syncCancelled, "seed", "":
	case "error":
		status = syncFailed
	default:
		// Earlier writers used "ok" for incomplete runs. Do not promote
		// their timestamp or outcome to a verified success.
		status = "legacy"
	}
	completeAt := ""
	if !s.SyncedAt.IsZero() {
		for _, record := range s.SyncRuns {
			if record.Coverage == syncComplete && record.Complete && record.EndedAt.Equal(s.SyncedAt) {
				completeAt = s.SyncedAt.Format(time.RFC3339Nano)
				break
			}
		}
		// The most recent failure can outlive the bounded history. The
		// canonical complete clock has independent provenance after a new run.
		if completeAt == "" && s.CompleteSyncVerified {
			completeAt = s.SyncedAt.Format(time.RFC3339Nano)
		}
	}
	return status, run, completeAt
}

func failedSyncReport(start time.Time, err error, usedToken bool) SyncReport {
	run := SyncRun{StartedAt: start, EndedAt: time.Now(), Coverage: syncFailed, ErrorCount: 1}
	message := err.Error()
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) || errors.Is(err, errSyncScopeChanged) {
		run.Coverage, run.ErrorCount = syncCancelled, 0
		if !errors.Is(err, errSyncScopeChanged) {
			message = "同步已取消，本轮结果未保存。"
		}
	}
	return SyncReport{Run: run, Message: message, UsedToken: usedToken}
}

func syncReportMessage(run SyncRun) string {
	switch run.Coverage {
	case syncFailed:
		return "仓库明细均未能验证，已保留本地内容。"
	case syncPartial:
		return fmt.Sprintf("部分同步成功，已验证 %d 项明细，%d 项未能验证。", run.VerifiedFields, run.FailedFields)
	default:
		return fmt.Sprintf("同步完成，新增 %d 个、更新 %d 个，已验证 %d 项明细。", run.Added, run.Updated, run.VerifiedFields)
	}
}

func (d repoDetail) verifiedFields() int {
	if d.redirected {
		return 0 // stable-ID metadata does not verify a detail representation
	}
	n := 0
	for _, meta := range [...]FetchMeta{d.readme.Meta, d.languages.Meta, d.history.Meta, d.releases.Meta} {
		if meta.hasRepresentation() || meta.action() == ActionClearConfirmed {
			n++
		}
	}
	return n
}

// A legal move is not a failed detail request. Its four representations are
// intentionally skipped because they belong to an old route; the metadata
// warning records that this round did not refresh content.
func (d repoDetail) failedFields() int {
	if d.redirected {
		return 0
	}
	return 4 - d.verifiedFields()
}

func projectRemoteChanged(before, after *Project) bool {
	left, right := workspaceProjectFrom(before), workspaceProjectFrom(after)
	if left.GitHub.Upstream != nil && right.GitHub.Upstream != nil {
		upstream := *right.GitHub.Upstream
		upstream.CheckedAt = left.GitHub.Upstream.CheckedAt
		right.GitHub.Upstream = &upstream
	}
	return !reflect.DeepEqual(left.GitHub, right.GitHub) || !reflect.DeepEqual(left.Content, right.Content)
}
