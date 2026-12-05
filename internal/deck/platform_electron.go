//go:build js && wasm

package deck

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"syscall/js"
)

var desktopHost js.Value

// The offline preview keeps its empty synthetic profile; only the signed local
// desktop host opens a real workspace seeded with the bundled sample projects.
var smokeSeedJSON = []byte(`{"username":"windows-launch-test","projects":[]}`)

// isLiveDesktop is true only for the signed local Node.js host. Every other
// renderer (including the offline Electron smoke preview) stays isolated.
func isLiveDesktop() bool {
	if desktopHost.Type() != js.TypeObject {
		return false
	}
	live := desktopHost.Get("liveDesktop")
	smoke := desktopHost.Get("smoke")
	return live.Type() == js.TypeBoolean && live.Bool() &&
		smoke.Type() == js.TypeBoolean && !smoke.Bool()
}

func broadcastUpdateState(state UpdateState) {
	if !isLiveDesktop() {
		return
	}
	defer func() { _ = recover() }()
	if jsonBytes, err := json.Marshal(state); err == nil {
		desktopHost.Call("sendUpdateStatus", string(jsonBytes))
	}
}

type electronAppUpdater struct{}

func newPlatformUpdater() appUpdaterBackend       { return electronAppUpdater{} }
func (electronAppUpdater) CurrentVersion() string { return fallbackAppVersion }
func (electronAppUpdater) CanCheck() bool         { return isLiveDesktop() }
func (electronAppUpdater) CanSelfUpdate() bool    { return false }
func (electronAppUpdater) DisabledReason() string {
	return "此桌面版本仅支持检查更新，请从 Releases 下载新版。"
}
func (u electronAppUpdater) Check(ctx context.Context, includePrerelease bool) (*appUpdateCandidate, error) {
	return checkGitHubReleaseUpdate(ctx, desktopTransport{maxBytes: maxAppReleaseBody + 1}, u.CurrentVersion(), includePrerelease)
}
func (electronAppUpdater) Relaunch(context.Context) error {
	return errors.New("此桌面版本不支持重启应用更新。")
}

func seedUserProfile(username string) UserProfile {
	if isLiveDesktop() {
		return UserProfile{Login: username, Name: "VibeDeck 示例", Bio: "内置演示工作区。"}
	}
	return UserProfile{Login: username, Name: username}
}

// On GOOS=js filepath.Clean and filepath.Join use POSIX rules, so a Windows
// path from the desktop host keeps its backslashes. Normalize to forward
// slashes while preserving Windows UNC prefixes (//server/share) and bare
// drive roots (D:/), which POSIX filepath.Clean would otherwise corrupt.
func normalizeLocalPath(path string) string {
	if path == "" {
		return ""
	}
	slashed := strings.ReplaceAll(path, `\`, "/")
	if strings.HasPrefix(slashed, "//") {
		rest := strings.TrimLeft(slashed, "/")
		if rest == "" {
			return ""
		}
		cleaned := filepath.Clean("/" + rest)
		return "/" + cleaned
	}
	cleaned := filepath.Clean(slashed)
	if len(cleaned) == 2 && cleaned[1] == ':' && ((cleaned[0] >= 'A' && cleaned[0] <= 'Z') || (cleaned[0] >= 'a' && cleaned[0] <= 'z')) {
		return cleaned + "/"
	}
	return cleaned
}

func userDataPath() (string, error) {
	path := desktopHost.Get("workspace")
	if path.Type() != js.TypeString || path.String() == "" {
		return "", errors.New("Electron did not provide a workspace")
	}
	return path.String(), nil
}

func allowStartupSync() bool         { return isLiveDesktop() }
func allowExternalCredentials() bool { return isLiveDesktop() }

// canCloseToTray is true only for the live desktop host that reports a real
// tray. The offline Electron preview has no host tray, so it stays false and
// the settings UI keeps its current theme-only shape.
func canCloseToTray() bool {
	if !isLiveDesktop() {
		return false
	}
	supported := desktopHost.Get("supportsTray")
	return supported.Type() == js.TypeBoolean && supported.Bool()
}

// notifyDesktopCloseAction mirrors a committed preference to the signed host,
// which owns the actual tray menu. The callback is optional and best-effort: a
// missing, slow, or failing host must never fail the RPC that already saved.
func notifyDesktopCloseAction(action string) {
	if !isLiveDesktop() {
		return
	}
	callback := desktopHost.Get("setCloseAction")
	if callback.Type() != js.TypeFunction {
		return
	}
	go func() {
		defer func() { _ = recover() }()
		callback.Invoke(action)
	}()
}

func loadTokenSecret() ([]byte, error) {
	v, err := awaitDesktop("readToken")
	if err != nil || v.Type() != js.TypeString {
		return nil, err
	}
	return []byte(v.String()), nil
}

func writeTokenSecret(data []byte) error {
	_, err := awaitDesktop("saveToken", string(data))
	return err
}

func deleteTokenSecret() error {
	_, err := awaitDesktop("deleteToken")
	return err
}

func loadTokenSlot(key string) ([]byte, error) {
	if !isLiveDesktop() {
		return nil, errors.ErrUnsupported
	}
	v, err := awaitDesktop("readTokenSlot", key)
	if err != nil {
		return nil, err
	}
	if v.Type() != js.TypeString || v.String() == "" {
		return nil, nil
	}
	return []byte(v.String()), nil
}

func saveTokenSlot(key string, secret []byte) error {
	if !isLiveDesktop() {
		return errors.ErrUnsupported
	}
	_, err := awaitDesktop("saveTokenSlot", key, string(secret))
	return err
}

func deleteTokenSlot(key string) error {
	if !isLiveDesktop() {
		return errors.ErrUnsupported
	}
	_, err := awaitDesktop("deleteTokenSlot", key)
	return err
}

// platformGHCLIAvailable only inspects presence; it never reads a credential.
func platformGHCLIAvailable() bool {
	if !isLiveDesktop() || desktopHost.Get("hasGHCLI").Type() != js.TypeFunction {
		return false
	}
	v := desktopHost.Call("hasGHCLI")
	return v.Type() == js.TypeBoolean && v.Bool()
}

func platformReadGHCLIToken(context.Context) string {
	if !isLiveDesktop() || desktopHost.Get("readGHToken").Type() != js.TypeFunction {
		return ""
	}
	v, err := awaitDesktop("readGHToken")
	if err != nil || v.Type() != js.TypeString {
		return ""
	}
	return strings.TrimSpace(v.String())
}

func scanLocalAIRuleFiles(localPath string, firstOnly bool) []AIRuleFile {
	rules := []AIRuleFile{}
	if localPath == "" || !isLiveDesktop() || desktopHost.Get("readLocalAIRules").Type() != js.TypeFunction {
		return rules
	}
	v, err := awaitDesktop("readLocalAIRules", normalizeLocalPath(localPath), firstOnly)
	if err != nil || v.Type() != js.TypeString {
		return rules
	}
	if err := json.Unmarshal([]byte(v.String()), &rules); err != nil {
		return []AIRuleFile{}
	}
	return rules
}

func platformGitStatus(_ context.Context, dir string) (string, error) {
	if !isLiveDesktop() {
		return "", errors.ErrUnsupported
	}
	v, err := awaitDesktop("gitStatus", normalizeLocalPath(dir))
	if err != nil {
		return "", err
	}
	if v.Type() != js.TypeString {
		return "", errors.New("invalid desktop git status")
	}
	return v.String(), nil
}

func platformGitOrigin(ctx context.Context, dir string) string {
	if !isLiveDesktop() {
		return ""
	}
	ctx, cancel := context.WithTimeout(ctx, localOriginTimeout)
	defer cancel()
	if ctx.Err() != nil {
		return ""
	}
	v, err := awaitDesktop("gitOrigin", normalizeLocalPath(dir))
	if err != nil || v.Type() != js.TypeString {
		return ""
	}
	return strings.TrimSpace(v.String())
}

func broadcastSyncProgress(progress SyncProgress) {
	if data, err := json.Marshal(progress); err == nil {
		desktopHost.Call("sendProgress", string(data))
	}
}

func openExternalLink(url string) error {
	_, err := awaitDesktop("openExternal", url)
	return err
}

func promptImportPath(context.Context) (string, error) {
	if !isLiveDesktop() {
		return "", errors.New("离线预览不支持导入")
	}
	v, err := awaitDesktop("importPath")
	if err != nil {
		return "", err
	}
	if v.Type() != js.TypeString {
		return "", nil
	}
	return v.String(), nil
}

func promptExportPath(_ context.Context, name string) (string, error) {
	v, err := awaitDesktop("exportPath", name)
	if err != nil {
		return "", err
	}
	if v.Type() != js.TypeString {
		return "", errors.New("invalid desktop save path")
	}
	return v.String(), nil
}

func promptDirectoryPath(_ context.Context, title string) (string, error) {
	if !isLiveDesktop() {
		return "", errors.New("当前运行环境不支持本地目录选择")
	}
	v, err := awaitDesktop("pickDirectory", title)
	if err != nil {
		return "", err
	}
	if v.Type() != js.TypeString {
		return "", nil
	}
	return v.String(), nil
}

func platformDiscoverSearchRoots() []string {
	if !isLiveDesktop() {
		return nil
	}
	fn := desktopHost.Get("discoverRoots")
	if fn.Type() != js.TypeFunction {
		return nil
	}
	val := fn.Invoke()
	if val.Type() != js.TypeObject {
		return nil
	}
	n := val.Length()
	if n <= 0 {
		return nil
	}
	roots := make([]string, 0, n)
	for i := 0; i < n; i++ {
		item := val.Index(i)
		if item.Type() == js.TypeString && strings.TrimSpace(item.String()) != "" {
			roots = append(roots, normalizeLocalPath(item.String()))
		}
	}
	return roots
}

type desktopReply struct {
	value js.Value
	err   error
}

// Every desktop callback settles a Promise. Move the wait onto a goroutine
// (never block a JS callback) so Node and Electron can service the request.
func awaitDesktop(method string, args ...any) (js.Value, error) {
	if desktopHost.Get(method).Type() != js.TypeFunction {
		return js.Value{}, fmt.Errorf("desktop host does not provide %s", method)
	}
	done := make(chan desktopReply, 1)
	resolve := js.FuncOf(func(_ js.Value, args []js.Value) any {
		done <- desktopReply{value: args[0]}
		return nil
	})
	reject := js.FuncOf(func(_ js.Value, args []js.Value) any {
		var message string
		if len(args) != 0 && args[0].Type() == js.TypeObject {
			if v := args[0].Get("message"); v.Type() == js.TypeString {
				message = v.String()
			}
		}
		if message == "" {
			message = "desktop request failed"
		}
		done <- desktopReply{err: errors.New(message)}
		return nil
	})
	defer resolve.Release()
	defer reject.Release()
	desktopHost.Call(method, args...).Call("then", resolve, reject)
	result := <-done
	return result.value, result.err
}

type desktopTransport struct{ maxBytes int }

func githubTransport() http.RoundTripper { return desktopTransport{maxBytes: maxGitHubBody + 1} }

func (tr desktopTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.Method != http.MethodGet || req.Body != nil {
		return nil, errors.New("unsupported desktop HTTP request")
	}
	if err := req.Context().Err(); err != nil {
		return nil, err
	}
	headers, err := json.Marshal(req.Header)
	if err != nil {
		return nil, err
	}
	controller := js.Global().Get("AbortController").New()
	stop := context.AfterFunc(req.Context(), func() { controller.Call("abort") })
	defer stop()
	value, err := awaitDesktop("request", req.URL.String(), req.Method, string(headers), controller.Get("signal"), tr.maxBytes)
	if err != nil {
		return nil, err
	}
	status := value.Get("status").Int()
	if status < 100 || status > 599 {
		return nil, errors.New("invalid desktop HTTP status")
	}
	var responseHeaders http.Header
	if err := json.Unmarshal([]byte(value.Get("headers").String()), &responseHeaders); err != nil {
		return nil, fmt.Errorf("invalid desktop HTTP headers: %w", err)
	}
	// HTTP header lookups are case-insensitive; Go's Header map expects keys
	// canonicalized on insertion, unlike the JS fetch Headers iterator.
	canonical := make(http.Header, len(responseHeaders))
	for key, values := range responseHeaders {
		for _, v := range values {
			canonical.Add(key, v)
		}
	}
	data := value.Get("body")
	length := data.Get("byteLength").Int()
	if length < 0 || length > tr.maxBytes {
		return nil, errors.New("invalid desktop HTTP body size")
	}
	body := make([]byte, length)
	js.CopyBytesToGo(body, data)
	return &http.Response{
		Request: req, StatusCode: status, Status: fmt.Sprintf("%d %s", status, http.StatusText(status)),
		Header: canonical, Body: io.NopCloser(bytes.NewReader(body)), ContentLength: int64(length),
	}, nil
}
