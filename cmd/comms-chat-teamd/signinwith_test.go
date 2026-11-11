package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/codemodify/comms-chat-team/chatapi"
	open "goframework.io/system-open"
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

// A browser opens by itself only when the person did not say no and
// system-open says one could show anything; only web addresses go to it.
func TestBrowserWanted(t *testing.T) {
	defer func(was func() bool) { openPossible = was }(openPossible)
	possible := true
	openPossible = func() bool { return possible }
	none := func(string) string { return "" }
	if !browserWanted(false, none) {
		t.Fatal("a desktop session: no browser")
	}
	if browserWanted(true, none) {
		t.Fatal("--no-browser: a browser")
	}
	if browserWanted(false, func(name string) string {
		if name == NoBrowser {
			return "1"
		}
		return ""
	}) {
		t.Fatal(NoBrowser + ": a browser")
	}
	possible = false
	if browserWanted(false, none) {
		t.Fatal("no display, or over SSH: a browser")
	}
	t.Setenv(open.Env, "off") // were an address let through, nothing opens
	for _, address := range []string{"-a file", "file:///etc/passwd", "mailto:someone@example.org"} {
		if err := openBrowser(address); !errors.Is(err, open.ErrRefused) {
			t.Fatalf("%q: %v", address, err)
		}
	}
	if err := openBrowser("https://example.org/"); err != nil {
		t.Fatal(err)
	}
}
