package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/codemodify/comms-chat-team/chatapi"
)

// throughBrowser waits on this machine for the provider's answer, the
// browser sent back to it, and takes only its own flow's.
func TestThroughBrowser(t *testing.T) {
	// The provider's page: it sends the browser back with a code, or with
	// an error when the person refused.
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		back := url.Values{"state": {query.Get("state")}}
		if query.Get("refuse") != "" {
			back.Set("error", "access_denied")
		} else {
			back.Set("code", "a-code")
		}
		http.Redirect(w, r, query.Get("redirect_uri")+"?"+back.Encode(), http.StatusFound)
	}))
	defer provider.Close()
	// No test opens a browser: the opener is the test's, which browses
	// as a browser would.
	opened := []string{}
	defer func(was func(string) error) { openBrowser = was }(openBrowser)
	openBrowser = func(address string) error {
		opened = append(opened, address)
		parsed, err := url.Parse(address)
		if err != nil {
			return err
		}
		redirect := parsed.Query().Get("redirect_uri")
		go func() {
			// A stray request first, of another flow: not taken.
			if response, err := http.Get(redirect + "?state=another&code=x"); err == nil {
				response.Body.Close()
			}
			if response, err := http.Get(address); err == nil {
				response.Body.Close()
			}
		}()
		return nil
	}
	for _, refuse := range []bool{false, true} {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		answer, err := throughBrowser(ctx, true, func(redirect string) (chatapi.SignInWithStart, error) {
			if !strings.HasPrefix(redirect, "http://127.0.0.1:") {
				t.Errorf("the redirect %q", redirect)
			}
			address := provider.URL + "/?" + url.Values{"state": {"flow-state"}, "redirect_uri": {redirect}}.Encode()
			if refuse {
				address += "&refuse=1"
			}
			return chatapi.SignInWithStart{URL: address, State: "flow-state"}, nil
		})
		cancel()
		if refuse {
			if err == nil || !strings.Contains(err.Error(), "access_denied") {
				t.Fatalf("refused: %+v, %v", answer, err)
			}
			continue
		}
		if err != nil || answer.State != "flow-state" || url.Values(answer.Query).Get("code") != "a-code" {
			t.Fatalf("the answer: %+v, %v", answer, err)
		}
	}
	if len(opened) != 2 || !strings.HasPrefix(opened[0], provider.URL) {
		t.Fatalf("opened %q", opened)
	}

	// Told not to open one, it opens none: the person opens the address
	// printed (here, the test does).
	opened = nil
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	answer, err := throughBrowser(ctx, false, func(redirect string) (chatapi.SignInWithStart, error) {
		address := provider.URL + "/?" + url.Values{"state": {"flow-state"}, "redirect_uri": {redirect}}.Encode()
		go func() {
			if response, err := http.Get(address); err == nil {
				response.Body.Close()
			}
		}()
		return chatapi.SignInWithStart{URL: address, State: "flow-state"}, nil
	})
	if err != nil || answer.State != "flow-state" || len(opened) != 0 {
		t.Fatalf("not opened: %+v, %v, opened %q", answer, err, opened)
	}
}

// A browser opens by itself only when the person did not say no and there
// is a desktop to open it on.
func TestBrowserWanted(t *testing.T) {
	env := func(pairs ...string) func(string) string {
		return func(name string) string {
			for i := 0; i+1 < len(pairs); i += 2 {
				if pairs[i] == name {
					return pairs[i+1]
				}
			}
			return ""
		}
	}
	desktop := env("DISPLAY", ":0", "WAYLAND_DISPLAY", "wayland-0")
	if runtime.GOOS == "darwin" || runtime.GOOS == "windows" {
		desktop = env()
	}
	if !browserWanted(false, desktop) {
		t.Fatal("a desktop session: no browser")
	}
	if browserWanted(true, desktop) {
		t.Fatal("--no-browser: a browser")
	}
	if browserWanted(false, func(name string) string {
		if name == NoBrowser {
			return "1"
		}
		return desktop(name)
	}) {
		t.Fatal(NoBrowser + ": a browser")
	}
	headless := env()
	if runtime.GOOS == "darwin" || runtime.GOOS == "windows" {
		headless = env("SSH_CONNECTION", "client 22 server 22")
	}
	if browserWanted(false, headless) {
		t.Fatal("no display, or over SSH: a browser")
	}
	if openInBrowser("-a file") == nil || openInBrowser("file:///etc/passwd") == nil {
		t.Fatal("not a web address taken")
	}
}
