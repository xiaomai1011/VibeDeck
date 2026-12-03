//go:build e2e && !js

package deck

// The automation plugin lets a script drive the app over a local socket. It
// is compiled only into explicit end-to-end builds:
//
//	$env:GOFLAGS = "-tags=e2e";
//	$env:VIBEDECK_DATA_DIR = "D:\\path-to-disposable-smoke-workspace";
//	$env:MYGO_AUTOMATION = "tcp:127.0.0.1:9000";
//	go tool mygo build -debug
import (
	"io"
	"net/http"
	"strings"

	_ "github.com/egoist/mygo/plugins/automation"
)

func init() {
	desktopSmoke = true
	smokeGitHub = draftSmokeTransport{}
}

// Tests exercise the real sync and its renderer event without opening any socket.
type draftSmokeTransport struct{}

func (draftSmokeTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	if request.URL.Host != "api.github.com" || request.Header.Get("Authorization") != "" {
		return offlineDesktopTransport{}.RoundTrip(request)
	}
	var payload string
	switch request.URL.Path {
	case "/users/vibedeck-af5":
		payload = `{"id":81,"login":"vibedeck-af5"}`
	case "/users/vibedeck-af5/repos":
		payload = `[{"id":29,"name":"draft","full_name":"vibedeck-af5/draft","stargazers_count":5}]`
	case "/repos/vibedeck-af5/draft/readme":
		payload = "# Refreshed synthetic README"
	case "/repos/vibedeck-af5/draft/commits", "/repos/vibedeck-af5/draft/releases":
		payload = `[]`
	case "/repos/vibedeck-af5/draft/languages":
		payload = `{}`
	case "/repos/vibedeck-af5/draft/contents":
		// A complete root listing that already holds a README, so a D7
		// absence probe (if it ever fires here) keeps the conservative result
		// instead of confirming an absent README.
		payload = `[{"name":"README.md","type":"file"}]`
	default:
		return offlineDesktopTransport{}.RoundTrip(request)
	}
	return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(payload))}, nil
}
