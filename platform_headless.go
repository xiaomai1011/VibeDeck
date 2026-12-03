//go:build headless && !js

package main

import (
	"context"
	_ "embed"
	"errors"
	"net/http"
	"os"
)

//go:embed seed/repos.json
var seedJSON []byte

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
