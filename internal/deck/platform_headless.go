//go:build headless && !js

package deck

import (
	"context"
	"errors"
	"net/http"
	"os"
)

func broadcastUpdateState(UpdateState) {}

type disabledAppUpdater struct{}

func newPlatformUpdater() appUpdaterBackend       { return disabledAppUpdater{} }
func (disabledAppUpdater) CurrentVersion() string { return fallbackAppVersion }
func (disabledAppUpdater) CanCheck() bool         { return false }
func (disabledAppUpdater) CanSelfUpdate() bool    { return false }
func (disabledAppUpdater) DisabledReason() string {
	return "当前运行环境不支持检查或安装更新。"
}
func (u disabledAppUpdater) Check(context.Context, bool) (*appUpdateCandidate, error) {
	return nil, errors.New(u.DisabledReason())
}
func (u disabledAppUpdater) Relaunch(context.Context) error { return errors.New(u.DisabledReason()) }

func seedUserProfile(username string) UserProfile {
	return UserProfile{Login: username, Name: "VibeDeck 示例", Bio: "内置演示工作区。"}
}

func userDataPath() (string, error) {
	if dir := os.Getenv("VIBEDECK_DATA_DIR"); dir != "" {
		return dir, nil
	}
	return "", errors.ErrUnsupported
}

func githubTransport() http.RoundTripper               { return nil }
func allowStartupSync() bool                           { return false }
func allowExternalCredentials() bool                   { return true }
func loadTokenSecret() ([]byte, error)                 { return nil, errors.ErrUnsupported }
func writeTokenSecret([]byte) error                    { return errors.ErrUnsupported }
func deleteTokenSecret() error                         { return errors.ErrUnsupported }
func loadTokenSlot(string) ([]byte, error)             { return nil, errors.ErrUnsupported }
func saveTokenSlot(string, []byte) error               { return errors.ErrUnsupported }
func deleteTokenSlot(string) error                     { return errors.ErrUnsupported }
func broadcastSyncProgress(SyncProgress)               {}
func openExternalLink(string) error                    { return errors.ErrUnsupported }
func promptImportPath(context.Context) (string, error) { return "", errors.ErrUnsupported }
func promptExportPath(context.Context, string) (string, error) {
	return "", errors.ErrUnsupported
}
func promptDirectoryPath(context.Context, string) (string, error) {
	return "", errors.New("当前运行环境不支持本地目录选择")
}
