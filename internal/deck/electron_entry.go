//go:build js && wasm

package deck

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"syscall/js"
)

// RunElectronWASM is the WASM desktop host entrypoint. The root
// main_electron.go only calls this.
func RunElectronWASM() {
	desktopHost = js.Global().Get("vibedeckDesktop")
	live := isLiveDesktop()
	if live {
		seedJSON = embeddedSeedJSON
	} else {
		seedJSON = smokeSeedJSON
	}
	// Only the signed local desktop host may load a real workspace. The offline
	// Electron preview keeps the synthetic read-only profile.
	service := &Service{isolatedPreview: !live}
	if err := service.Init(); err != nil {
		if !live {
			panic(fmt.Errorf("initialize isolated VibeDeck workspace: %w", err))
		}
		// A corrupt workspace is reported and recovered in the UI by
		// GetSnapshot and RestoreLastGood, so keep running.
		log.Print("无法加载工作区，详细信息显示在应用内")
	}
	call := js.FuncOf(func(_ js.Value, args []js.Value) any {
		method, payload := args[0].String(), args[1].String()
		executor := js.FuncOf(func(_ js.Value, promise []js.Value) any {
			resolve, reject := promise[0], promise[1]
			go func() {
				result, err := service.invokeDesktop(method, payload)
				if err == nil {
					var data []byte
					data, err = json.Marshal(result)
					if err == nil {
						resolve.Invoke(string(data))
						return
					}
				}
				reject.Invoke(js.Global().Get("Error").New(err.Error()))
			}()
			return nil
		})
		defer executor.Release()
		return js.Global().Get("Promise").New(executor)
	})
	defer call.Release()
	js.Global().Set("vibedeckCall", call)
	desktopHost.Call("ready")
	select {}
}

func argsAs[T any](args []json.RawMessage, i int) (T, error) {
	var value T
	if i >= len(args) {
		return value, errors.New("missing desktop argument")
	}
	err := json.Unmarshal(args[i], &value)
	return value, err
}

func (s *Service) invokeDesktop(method, payload string) (any, error) {
	var args []json.RawMessage
	if err := json.Unmarshal([]byte(payload), &args); err != nil {
		return nil, errors.New("invalid desktop arguments")
	}
	ctx := context.Background()
	switch method {
	case "Service.Init":
		return nil, s.Init()
	case "Service.RestoreLastGood":
		return nil, s.RestoreLastGood()
	case "Service.GetSnapshot":
		return s.GetSnapshot()
	case "Service.GetProject":
		id, err := argsAs[int64](args, 0)
		if err != nil {
			return nil, err
		}
		return s.GetProject(id)
	case "Service.ResolveHistoricalExample":
		id, err := argsAs[int64](args, 0)
		if err != nil {
			return nil, err
		}
		keep, err := argsAs[bool](args, 1)
		if err != nil {
			return nil, err
		}
		return nil, s.ResolveHistoricalExample(id, keep)
	case "Service.RemoveProject":
		projectID, err := argsAs[int64](args, 0)
		if err != nil {
			return nil, err
		}
		return s.RemoveProject(projectID)
	case "Service.RemoveMissingProjects":
		return s.RemoveMissingProjects()
	case "Service.SaveProjectMeta":
		in, err := argsAs[ProjectMetaInput](args, 0)
		if err != nil {
			return nil, err
		}
		return s.SaveProjectMeta(in)
	case "Service.SaveSettings":
		in, err := argsAs[SettingsInput](args, 0)
		if err != nil {
			return nil, err
		}
		return s.SaveSettings(in)
	case "Service.TestConnection":
		username, err := argsAs[string](args, 0)
		if err != nil {
			return nil, err
		}
		token, err := argsAs[string](args, 1)
		if err != nil {
			return nil, err
		}
		if len(args) >= 3 {
			opts, err := argsAs[TestConnectionOptions](args, 2)
			if err != nil {
				return nil, err
			}
			return s.TestConnectionWithOptions(username, token, opts), nil
		}
		return s.TestConnection(username, token), nil
	case "Service.TestConnectionWithOptions":
		username, err := argsAs[string](args, 0)
		if err != nil {
			return nil, err
		}
		token, err := argsAs[string](args, 1)
		if err != nil {
			return nil, err
		}
		opts, err := argsAs[TestConnectionOptions](args, 2)
		if err != nil {
			return nil, err
		}
		return s.TestConnectionWithOptions(username, token, opts), nil
	case "Service.SyncNow":
		return s.SyncNow(ctx)
	case "Service.OpenExternal":
		url, err := argsAs[string](args, 0)
		if err != nil {
			return nil, err
		}
		return nil, s.OpenExternal(url)
	case "Service.ExportData":
		return s.ExportData(ctx)
	case "Service.InspectLocalRepos":
		statuses, err := s.InspectLocalRepos(ctx)
		if err != nil {
			return nil, err
		}
		if statuses == nil {
			statuses = []LocalRepoStatus{}
		}
		return statuses, nil
	}
	// The offline Electron preview only exposes the read-mostly methods above.
	if s.isolatedPreview {
		return nil, errors.New("unsupported desktop method")
	}
	return s.invokeLiveDesktop(ctx, method, args)
}

// invokeLiveDesktop dispatches the methods only the signed local desktop host
// may call. They stay unreachable for the isolated preview.
func (s *Service) invokeLiveDesktop(ctx context.Context, method string, args []json.RawMessage) (any, error) {
	switch method {
	case "Service.EnableExitGuard":
		// The browser window mode has no native window to guard; the trusted
		// editor still expects an armed guard answer.
		return true, nil
	case "Service.ResolveExit":
		request, err := argsAs[int64](args, 0)
		if err != nil {
			return nil, err
		}
		allow, err := argsAs[bool](args, 1)
		if err != nil {
			return nil, err
		}
		_, _ = request, allow
		return true, nil
	case "Service.PreviewImport":
		return s.PreviewImport(ctx)
	case "Service.ConfirmImport":
		id, err := argsAs[string](args, 0)
		if err != nil {
			return nil, err
		}
		replace, err := argsAs[bool](args, 1)
		if err != nil {
			return nil, err
		}
		return nil, s.ConfirmImport(ctx, id, replace)
	case "Service.PickLocalRepo":
		projectID, err := argsAs[int64](args, 0)
		if err != nil {
			return nil, err
		}
		return s.PickLocalRepo(ctx, projectID)
	case "Service.ClearLocalRepo":
		projectID, err := argsAs[int64](args, 0)
		if err != nil {
			return nil, err
		}
		return s.ClearLocalRepo(projectID)
	case "Service.AutoMatchLocalRepos":
		return s.AutoMatchLocalRepos(ctx)
	case "Service.DiscoverLocalRepos":
		return s.DiscoverLocalRepos(ctx)
	case "Service.BindLocalCandidate":
		projectID, err := argsAs[int64](args, 0)
		if err != nil {
			return nil, err
		}
		candidatePath, err := argsAs[string](args, 1)
		if err != nil {
			return nil, err
		}
		return s.BindLocalCandidate(projectID, candidatePath)
	case "Service.OpenLocalTarget":
		projectID, err := argsAs[int64](args, 0)
		if err != nil {
			return nil, err
		}
		target, err := argsAs[string](args, 1)
		if err != nil {
			return nil, err
		}
		return nil, s.OpenLocalTarget(projectID, target)
	case "Service.SetLocalTools":
		editor, err := argsAs[string](args, 0)
		if err != nil {
			return nil, err
		}
		terminal, err := argsAs[string](args, 1)
		if err != nil {
			return nil, err
		}
		return s.SetLocalTools(editor, terminal)
	case "Service.SetCloseToTray":
		enabled, err := argsAs[bool](args, 0)
		if err != nil {
			return nil, err
		}
		return nil, s.SetCloseToTray(enabled)
	case "Service.SetCloseAction":
		action, err := argsAs[string](args, 0)
		if err != nil {
			return nil, err
		}
		return s.SetCloseAction(action)
	case "Service.GetUpdateState":
		return s.GetUpdateState(), nil
	case "Service.SetUpdatePreferences":
		autoCheck, err := argsAs[bool](args, 0)
		if err != nil {
			return nil, err
		}
		includePrerelease, err := argsAs[bool](args, 1)
		if err != nil {
			return nil, err
		}
		return s.SetUpdatePreferences(autoCheck, includePrerelease)
	case "Service.CheckForUpdate":
		return s.CheckForUpdate(ctx)
	case "Service.DownloadAndInstallUpdate":
		return s.DownloadAndInstallUpdate(ctx)
	case "Service.RelaunchForUpdate":
		return nil, s.RelaunchForUpdate(ctx)
	default:
		return nil, errors.New("unsupported desktop method")
	}
}
