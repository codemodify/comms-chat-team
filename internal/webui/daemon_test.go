package webui

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// While the client daemon starts, or could not, the page's address says
// so (a step refreshed; a failure with its reason, escaped, and Retry,
// which POST /daemon/retry asks for from the page's own origin); once it
// runs, the page as before; the page's files are served all along
// (goframework R115).
func TestTheDaemonsState(t *testing.T) {
	status, failed, retried := "Starting comms-chat-teamd…", false, 0
	handler, err := New(Config{
		SignIn: true,
		Daemon: "ws://127.0.0.1:1/clients", Page: Files, Log: func(string, ...any) {}, Listen: "127.0.0.1:7482",
		DaemonState: func() (string, bool) { return status, failed },
		Retry:       func() { retried++ },
	})
	if err != nil {
		t.Fatal(err)
	}
	session := signInTo(t, handler, "127.0.0.1:7482")
	do := func(method, path, origin string) *httptest.ResponseRecorder {
		request := httptest.NewRequest(method, "http://127.0.0.1:7482"+path, nil)
		if origin != "" {
			request.Header.Set("Origin", origin)
		}
		request.AddCookie(session)
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, request)
		return recorder
	}
	got := do(http.MethodGet, "/", "")
	if got.Code != http.StatusServiceUnavailable || !strings.Contains(got.Body.String(), "Starting comms-chat-teamd…") || !strings.Contains(got.Body.String(), "http-equiv=refresh") {
		t.Fatalf("starting: %d %q", got.Code, got.Body.String())
	}
	if got := do(http.MethodGet, "/app.js", ""); got.Code != http.StatusOK {
		t.Fatalf("app.js while starting: %d", got.Code)
	}
	status, failed = "comms-chat-teamd not found next to this program or on PATH <b>", true
	got = do(http.MethodGet, "/", "")
	body := got.Body.String()
	if got.Code != http.StatusServiceUnavailable || !strings.Contains(body, "not found next to this program or on PATH &lt;b&gt;") || !strings.Contains(body, "action=/daemon/retry") || strings.Contains(body, "<script") {
		t.Fatalf("failed: %d %q", got.Code, body)
	}
	if got := do(http.MethodPost, "/daemon/retry", "http://evil.example"); got.Code != http.StatusForbidden || retried != 0 {
		t.Fatalf("retry from another origin: %d, %d retries", got.Code, retried)
	}
	if got := do(http.MethodPost, "/daemon/retry", "http://127.0.0.1:7482"); got.Code != http.StatusSeeOther || retried != 1 {
		t.Fatalf("retry: %d, %d retries", got.Code, retried)
	}
	status, failed = "", false
	if got := do(http.MethodGet, "/", ""); got.Code != http.StatusOK || !strings.Contains(got.Body.String(), "app.js") {
		t.Fatalf("running: %d", got.Code)
	}
}
