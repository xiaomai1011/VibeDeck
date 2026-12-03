//go:build !js && !headless

package main

import (
	"context"
	_ "embed"
	"errors"
	"net/http"

	"github.com/egoist/mygo"
)

//go:embed seed/repos.json
var seedJSON []byte

var syncProgressEvent = mygo.NewEvent[SyncProgress]("sync:progress")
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
