package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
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
	for _, refuse := range []bool{false, true} {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		answer, err := throughBrowser(ctx, func(redirect string) (chatapi.SignInWithStart, error) {
			if !strings.HasPrefix(redirect, "http://127.0.0.1:") {
				t.Errorf("the redirect %q", redirect)
			}
			address := provider.URL + "/?" + url.Values{"state": {"flow-state"}, "redirect_uri": {redirect}}.Encode()
			if refuse {
				address += "&refuse=1"
			}
			go func() {
				// A stray request first, of another flow: not taken.
				if response, err := http.Get(redirect + "?state=another&code=x"); err == nil {
					response.Body.Close()
				}
				if response, err := http.Get(address); err == nil {
					response.Body.Close()
				}
			}()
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
}
