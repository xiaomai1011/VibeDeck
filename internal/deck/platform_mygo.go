//go:build !js && !headless

package deck

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/egoist/mygo"
)

var syncProgressEvent = mygo.NewEvent[SyncProgress]("sync:progress")
var updateStatusEvent = mygo.NewEvent[UpdateState]("update:status")
var trayUnavailableEvent = mygo.NewEvent[string]("tray:unavailable")
var desktopSmoke bool // set only by the optional e2e build
var smokeGitHub http.RoundTripper = offlineDesktopTransport{}

func seedUserProfile(username string) UserProfile {
	return UserProfile{Login: username, Name: "VibeDeck 示例", Bio: "内置演示工作区。"}
}

func userDataPath() (string, error) { return mygo.App.Path(mygo.PathUserData) }

func githubTransport() http.RoundTripper {
	if desktopSmoke {
		return smokeGitHub
	}
	return nil
}

type offlineDesktopTransport struct{}

func (offlineDesktopTransport) RoundTrip(*http.Request) (*http.Response, error) {
	return nil, errors.New("stage A smoke build is offline")
}

func broadcastUpdateState(state UpdateState) { _ = updateStatusEvent.Broadcast(state) }

type mygoAppUpdater struct{}

func newPlatformUpdater() appUpdaterBackend { return mygoAppUpdater{} }

func (mygoAppUpdater) CurrentVersion() string {
	version := strings.TrimPrefix(strings.TrimSpace(mygo.App.Version()), "v")
	if version == "" {
		return fallbackAppVersion
	}
	return version
}

func (mygoAppUpdater) CanCheck() bool      { return !desktopSmoke }
func (mygoAppUpdater) CanSelfUpdate() bool { return !desktopSmoke && mygo.Updater.Enabled() }

func (mygoAppUpdater) DisabledReason() string {
	if desktopSmoke {
		return "离线测试构建不支持检查或安装更新。"
	}
	if mygo.IsDev() {
		return "开发模式仅支持检查版本，可前往 Releases 查看更新。"
	}
	return "当前安装不支持应用内更新，请从 Releases 下载新版。"
}

func (u mygoAppUpdater) Check(ctx context.Context, includePrerelease bool) (*appUpdateCandidate, error) {
	if !u.CanSelfUpdate() {
		return checkGitHubReleaseUpdate(ctx, githubTransport(), u.CurrentVersion(), includePrerelease)
	}
	mygo.Updater.SetPrereleases(includePrerelease)
	checkCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	up, err := mygo.Updater.Check(checkCtx)
	if err != nil {
		return nil, fmt.Errorf("无法检查签名更新：%w", err)
	}
	if up == nil {
		return nil, nil
	}
	version := strings.TrimPrefix(strings.TrimSpace(up.Version), "v")
	parts := versionParts(version)
	if parts == nil {
		return nil, errors.New("更新清单中的版本号无效。")
	}
	if (!includePrerelease && parts[4] != "") || compareVersions(version, u.CurrentVersion()) <= 0 {
		return nil, nil
	}
	return &appUpdateCandidate{
		Version: version, Notes: up.Notes, PublishedAt: up.Date,
		ReleaseURL: appReleaseTagURL("v" + version), Install: up.Install,
	}, nil
}

func (mygoAppUpdater) Relaunch(ctx context.Context) error { return approveAndRelaunch(ctx) }

func allowStartupSync() bool                        { return !desktopSmoke }
func allowExternalCredentials() bool                { return !desktopSmoke }
func loadTokenSecret() ([]byte, error)              { return mygo.Secrets.Get(tokenSecretKey) }
func writeTokenSecret(data []byte) error            { return mygo.Secrets.Set(tokenSecretKey, data) }
func deleteTokenSecret() error                      { return mygo.Secrets.Delete(tokenSecretKey) }
func loadTokenSlot(key string) ([]byte, error)      { return mygo.Secrets.Get(key) }
func saveTokenSlot(key string, secret []byte) error { return mygo.Secrets.Set(key, secret) }
func deleteTokenSlot(key string) error              { return mygo.Secrets.Delete(key) }
func broadcastSyncProgress(progress SyncProgress)   { syncProgressEvent.Broadcast(progress) }
func openExternalLink(url string) error             { return mygo.Shell.OpenExternal(url) }

func promptImportPath(ctx context.Context) (string, error) {
	files, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
		Parent: mygo.CallerWindow(ctx), Title: "选择 VibeDeck v2 导出",
		Filters: []mygo.FileFilter{{Name: "VibeDeck JSON", Extensions: []string{"json"}}},
	})
	if err != nil || len(files) != 1 {
		return "", err
	}
	return files[0], nil
}

func promptExportPath(ctx context.Context, name string) (string, error) {
	return mygo.Dialog.Save(mygo.SaveDialogOptions{
		Parent: mygo.CallerWindow(ctx), Title: "导出 VibeDeck 数据", DefaultPath: name,
	})
}

func promptDirectoryPath(ctx context.Context, title string) (string, error) {
	dirs, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
		Parent: mygo.CallerWindow(ctx), Title: title, Directory: true,
	})
	if err != nil || len(dirs) != 1 {
		return "", err
	}
	return dirs[0], nil
}
