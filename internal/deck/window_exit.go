//go:build !js && !headless

package deck

import (
	"context"
	"errors"
	"strings"

	"github.com/egoist/mygo"
)

var exitRequestedEvent = mygo.NewEvent[int]("desktop:exit-requested")

// All fields are UI-thread-owned. Once armed, no normal path destroys the
// window until the caller of the current request has acknowledged it.
var activeWindowExit *windowExit

type windowExit struct {
	window                  *mygo.Window
	next, pending           int
	armed, approved, ending bool
}

func installWindowExit(w *mygo.Window, tryHide func() bool, activate func()) {
	g := &windowExit{window: w}
	activeWindowExit = g
	request := func() {
		if g.pending != 0 {
			return
		}
		g.next++
		g.pending = g.next
		if !w.IsVisible() || w.IsMinimized() {
			activate() // formal exit must be able to show its decision
		}
		if err := exitRequestedEvent.Emit(w, g.pending); err != nil {
			g.pending = 0 // stay open; another close can retry
		}
	}
	stopQuit := mygo.App.OnBeforeQuit(func(event *mygo.QuitEvent) {
		if event.SessionEnding {
			g.ending = true // the OS has already decided; MyGo cannot cancel
			return
		}
		if g.approved || !g.armed {
			g.approved = true // final App.Quit also walks Window.OnClose
			return
		}
		event.PreventDefault()
		request()
	})
	stopCancelled := mygo.App.OnQuitCanceled(func() { g.approved = false })
	w.OnClose(func(event *mygo.CloseEvent) {
		if g.approved || g.ending {
			return
		}
		if g.pending == 0 && tryHide() {
			event.PreventDefault() // same WebView, same draft
			return
		}
		if g.armed {
			event.PreventDefault()
			request()
		}
	})
	// The desktop has one SPA document. Hash routing already shares the draft
	// guard; block unsanctioned full-page navigation once editing is enabled.
	page := w.Page()
	page.OnWillNavigate(func(event *mygo.NavigateEvent) {
		if !g.armed {
			return
		}
		current := page.URL()
		document, _, _ := strings.Cut(current, "#")
		destination, _, fragment := strings.Cut(event.URL, "#")
		if current == event.URL || !fragment || destination != document {
			event.PreventDefault()
		}
	})
	w.OnClosed(func() {
		stopQuit()
		stopCancelled()
		if activeWindowExit == g {
			activeWindowExit = nil
		}
	})
}

// EnableExitGuard is called after the trusted editor subscribes and before it
// accepts edits. Other callers cannot arm or resolve the main window's request.
func (s *Service) EnableExitGuard(ctx context.Context) bool {
	caller := mygo.CallerWindow(ctx)
	var enabled bool
	mygo.RunOnMain(func() {
		if g := activeWindowExit; g != nil && g.window == caller {
			g.armed, enabled = true, true
		}
	})
	return enabled
}

func approveAndRelaunch(ctx context.Context) error {
	caller := mygo.CallerWindow(ctx)
	var err error
	mygo.RunOnMain(func() {
		if err = ctx.Err(); err != nil {
			return
		}
		if g := activeWindowExit; g != nil {
			if caller != nil && g.window != caller {
				err = errors.New("只有主窗口可以重启应用更新。")
				return
			}
			g.approved, g.pending = true, 0
		}
		mygo.App.Relaunch()
	})
	return err
}

// ResolveExit consumes the exact outstanding request, never another window's
// or a duplicate response. App.Quit returns through the same guarded hooks.
func (s *Service) ResolveExit(ctx context.Context, request int, allow bool) bool {
	caller := mygo.CallerWindow(ctx)
	var matched bool
	mygo.RunOnMain(func() {
		g := activeWindowExit
		if g == nil || g.window != caller || request <= 0 || request != g.pending {
			return
		}
		matched, g.pending = true, 0
		if allow {
			g.approved = true
			mygo.App.Quit()
		}
	})
	return matched
}
