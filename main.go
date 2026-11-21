// VibeDeck is a local desk for GitHub projects: what each one is, how alive
// it is, and what to do next. Built with Go and MyGo; the interface is a
// TypeScript page in the system web view.
package main

import (
	"log"
	"os"
	"path/filepath"
	"runtime/debug"

	"github.com/egoist/mygo"
)

func main() {
	startupLog()
	log.Printf("start: cwd=%s", mustGetwd())
	defer func() {
		if recovered := recover(); recovered != nil {
			log.Printf("panic: %v\n%s", recovered, debug.Stack())
			panic(recovered)
		}
	}()

	// The name comes first: it decides the user data directory.
	mygo.App.SetName("VibeDeck")
	applyDataDirOverride()
	log.Printf("name set")

	service := &Service{}
	mygo.Bind(service)
	log.Printf("service bound")

	mygo.App.WhenReady(func() {
		log.Printf("ready")
		if err := service.Init(); err != nil {
			log.Printf("workspace init: %v", err)
		}
		log.Printf("init done")
		openWindow()
		log.Printf("window requested")
	})
	// Keep the app alive after the last window closes on macOS, and reopen
	// one when the dock icon is clicked.
	mygo.App.OnActivate(func(hasVisibleWindows bool) {
		if !hasVisibleWindows {
			openWindow()
		}
	})
	if err := mygo.App.Run(); err != nil {
		log.Printf("run error: %v", err)
		log.Fatal(err)
	}
	log.Printf("run returned nil")
}

func startupLog() {
	path := filepath.Join(os.TempDir(), "vibedeck-startup.log")
	file, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return
	}
	log.SetOutput(file)
	log.SetFlags(log.Ldate | log.Ltime | log.Lmicroseconds | log.Lshortfile)
	log.Printf("--- boot (pid %d, args %v) ---", os.Getpid(), os.Args)
}

// applyDataDirOverride keeps a development copy out of the user's real
// application data, and lets the app run where the OS user directory is not
// writable (containers, sandboxes, a USB stick).
func applyDataDirOverride() {
	dir := os.Getenv("VIBEDECK_DATA_DIR")
	if dir == "" {
		return
	}
	if abs, err := filepath.Abs(dir); err == nil {
		dir = abs
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		log.Printf("data dir override: %v", err)
		return
	}
	mygo.App.SetPath(mygo.PathUserData, dir)
	mygo.App.SetPath(mygo.PathCache, filepath.Join(dir, "cache"))
	mygo.App.SetPath(mygo.PathLogs, filepath.Join(dir, "logs"))
	if os.Getenv("WEBVIEW2_USER_DATA_FOLDER") == "" {
		// Keep the web view cache beside portable data instead of in the
		// user's LocalAppData. This also lets the app run in a sandbox where
		// only the project directory is writable.
		_ = os.Setenv("WEBVIEW2_USER_DATA_FOLDER", filepath.Join(dir, "webview2"))
	}
	log.Printf("data dir override: %s", dir)
}

func mustGetwd() string {
	dir, err := os.Getwd()
	if err != nil {
		return err.Error()
	}
	return dir
}

func openWindow() {
	mygo.NewWindow(mygo.WindowOptions{
		Title:           "VibeDeck",
		Width:           1320,
		Height:          860,
		MinWidth:        1040,
		MinHeight:       680,
		TitleBarStyle:   mygo.TitleBarHidden,
		TitleBarHeight:  40,
		BackgroundColor: "light-dark(#f3efe6, #0a0d0c)",
		StateKey:        "main",
		URL:             "/",
	})
}
