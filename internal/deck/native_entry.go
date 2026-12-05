//go:build !js && !headless

package deck

import (
	"log"
	"os"
	"path/filepath"

	"github.com/egoist/mygo"
)

// Run is the native MyGo application: it owns the workspace singleton, binds
// Service for the web view, and runs the event loop until the app quits.
// The root main.go only calls this; mygo.Bind keeps the Service type name, so
// every RPC method stays Service.method on the wire.
func Run() {
	startupLog()
	defer func() {
		if recover() != nil {
			log.Fatal("启动失败：发生内部错误")
		}
	}()

	// Bind test automation outside the normal app's singleton and profile.
	name := "VibeDeck"
	if desktopSmoke {
		name = "VibeDeck Stage A Smoke"
	}
	mygo.App.SetName(name)
	if os.Getenv("MYGO_GENERATE") == "" {
		exe, _ := os.Executable()
		dir, err := resolveDataDir(os.Args[1:], os.Getenv("VIBEDECK_DATA_DIR"), exe)
		if err != nil || (desktopSmoke && dir == "") {
			log.Fatal("启动失败：请检查工作区参数和目录")
		}
		custom := dir != ""
		dir, err = canonicalWorkspaceDir(dir, name)
		if err != nil {
			log.Fatal("启动失败：无法使用工作区目录")
		}
		if !requestWorkspaceInstance(name, dir) {
			return
		}
		mygo.App.SetPath(mygo.PathUserData, dir)
		if custom {
			if err := applyDataDirOverride(dir); err != nil {
				log.Fatal("启动失败：无法使用工作区浏览器配置")
			}
		}
	}

	service := &Service{}
	mygo.Bind(service)

	var window *mygo.Window
	var focusWindow func()
	ready := false
	focusWindow = func() {
		if !ready {
			return
		}
		if window == nil {
			w := openWindow()
			window = w
			tryHide := installCloseToTray(w, service.closeToTrayEnabled.Load, focusWindow)
			installWindowExit(w, tryHide, focusWindow)
			w.OnClosed(func() {
				if window == w {
					window = nil
				}
			})
			return
		}
		if window.IsMinimized() {
			window.Restore()
		}
		window.Show()
		window.Focus()
	}
	mygo.App.OnSecondInstance(func(_ []string, _ string) { focusWindow() })
	mygo.App.WhenReady(func() {
		if err := service.Init(); err != nil {
			log.Print("无法加载工作区，详细信息显示在应用内")
		}
		ready = true
		focusWindow()
	})
	mygo.App.OnActivate(func(hasVisibleWindows bool) {
		if !hasVisibleWindows {
			focusWindow()
		}
	})
	closeWorkspace := func() {
		if err := service.closeWorkspace(); err != nil {
			log.Print("未能正常关闭工作区")
		}
	}
	mygo.App.OnQuit(closeWorkspace)
	runErr := mygo.App.Run()
	closeWorkspace()
	if runErr != nil {
		log.Fatal("桌面窗口运行失败")
	}
}

func startupLog() {
	name := "vibedeck-startup.log"
	if desktopSmoke {
		name = "vibedeck-a-smoke.log"
	}
	path := filepath.Join(os.TempDir(), name)
	file, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return
	}
	log.SetOutput(file)
	log.SetFlags(log.Ldate | log.Ltime | log.Lmicroseconds | log.Lshortfile)
	log.Printf("--- boot (pid %d) ---", os.Getpid())
}

func requestWorkspaceInstance(appName, canonicalDir string) bool {
	// MyGo v0.10.0 reads App.Name synchronously when deriving its socket
	// key. Restore the actual name before binding, startup or keychain use.
	// The workspace's OS file lock independently guards every mutation.
	mygo.App.SetName(workspaceInstanceName(appName, canonicalDir))
	defer mygo.App.SetName(appName)
	return mygo.App.RequestSingleInstanceLock()
}

func applyDataDirOverride(dir string) error {
	mygo.App.SetPath(mygo.PathCache, filepath.Join(dir, "cache"))
	mygo.App.SetPath(mygo.PathLogs, filepath.Join(dir, "logs"))
	if os.Getenv("WEBVIEW2_USER_DATA_FOLDER") == "" {
		// Keep the web view cache beside portable data instead of in the
		// user's LocalAppData. This also lets the app run in a sandbox where
		// only the project directory is writable.
		if err := os.Setenv("WEBVIEW2_USER_DATA_FOLDER", filepath.Join(dir, "webview2")); err != nil {
			return err
		}
	}
	return nil
}

func openWindow() *mygo.Window {
	return mygo.NewWindow(mygo.WindowOptions{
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
