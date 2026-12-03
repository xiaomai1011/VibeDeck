//go:build !js

package main

import (
	"crypto/sha256"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

const workspaceLocatorName = "VibeDeck.workspace"

// resolveDataDir prefers an explicit flag, then the executable's workspace
// locator, then the development override and the legacy adjacent userdata.
// An empty result keeps the normal per-user MyGo directory.
func resolveDataDir(args []string, envDir, exe string) (string, error) {
	flags := flag.NewFlagSet("VibeDeck", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	pinned := flags.String("data-dir", "", "directory containing an existing VibeDeck workspace")
	if err := flags.Parse(args); err != nil {
		return "", err
	}
	if flags.NArg() != 0 {
		return "", fmt.Errorf("unexpected arguments: %v", flags.Args())
	}
	if *pinned != "" {
		dir, err := filepath.Abs(*pinned)
		if err != nil {
			return "", err
		}
		if err := checkWorkspaceFile(dir); err != nil {
			return "", fmt.Errorf("--data-dir: %w", err)
		}
		return dir, nil
	}
	// A blank explicit flag is also an error; never open a different workspace.
	if flags.NFlag() != 0 {
		return "", fmt.Errorf("--data-dir must not be empty")
	}
	if exe != "" {
		if dir, err := readWorkspaceLocator(filepath.Dir(exe)); dir != "" || err != nil {
			return dir, err
		}
	}
	if envDir != "" {
		return filepath.Abs(envDir)
	}
	if exe != "" {
		dir := filepath.Join(filepath.Dir(exe), "userdata")
		if checkWorkspaceFile(dir) == nil {
			return filepath.Abs(dir)
		}
	}
	return "", nil
}

// readWorkspaceLocator reads a single UTF-8 path. Relative paths are based on
// the executable, not the directory from which Explorer launched it.
func readWorkspaceLocator(base string) (string, error) {
	path := filepath.Join(base, workspaceLocatorName)
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("%s: %w", workspaceLocatorName, err)
	}
	const maxLocatorSize = 16 * 1024
	if !info.Mode().IsRegular() || info.Size() > maxLocatorSize {
		return "", fmt.Errorf("%s: expected a small regular file", workspaceLocatorName)
	}
	f, err := os.Open(path)
	if err != nil {
		return "", fmt.Errorf("%s: %w", workspaceLocatorName, err)
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxLocatorSize+1))
	if err != nil {
		return "", fmt.Errorf("%s: %w", workspaceLocatorName, err)
	}
	dir := strings.TrimSpace(strings.TrimPrefix(string(data), "\uFEFF"))
	if dir == "" || len(data) > maxLocatorSize || !utf8.Valid(data) || strings.ContainsAny(dir, "\r\n\x00") {
		return "", fmt.Errorf("%s: expected exactly one nonempty UTF-8 path", workspaceLocatorName)
	}
	if !filepath.IsAbs(dir) {
		if filepath.VolumeName(dir) != "" || os.IsPathSeparator(dir[0]) {
			return "", fmt.Errorf("%s: expected an absolute path or a path relative to the executable", workspaceLocatorName)
		}
		dir = filepath.Join(base, dir)
	}
	dir, err = filepath.Abs(dir)
	if err == nil {
		err = checkWorkspaceFile(dir)
	}
	if err != nil {
		return "", fmt.Errorf("%s: %w", workspaceLocatorName, err)
	}
	return dir, nil
}

func checkWorkspaceFile(dir string) error {
	path := filepath.Join(dir, "vibedeck.json")
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("%s is not a regular file", path)
	}
	return nil
}

func canonicalWorkspaceDir(dir, appName string) (string, error) {
	if dir == "" {
		base, err := os.UserConfigDir()
		if err != nil {
			return "", err
		}
		// Match MyGo's stable default userData location.
		dir = filepath.Join(base, appName)
	}
	absolute, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(absolute, 0o700); err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(absolute)
}

func workspaceInstanceName(appName, canonicalDir string) string {
	return fmt.Sprintf("%s workspace %x", appName, sha256.Sum256([]byte(workspaceInstanceIdentity(canonicalDir))))
}
