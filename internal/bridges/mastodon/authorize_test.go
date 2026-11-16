package mastodon

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/codemodify/comms-chat-team/bridgeapi"
)

// oauthServer is a fake instance's OAuth side: Mastodon's app
// registration, its metadata (RFC 8414), the code grant with PKCE and a
// refresh. Its first access token is near its expiry, so a Source renews
// it at once, to "secret", the API's token.
type oauthServer struct {
	lock      sync.Mutex
	redirects []string // the redirects registered
	codes     map[string]string
	refreshes int
}

func newOAuthServer(t *testing.T, api *server) (*oauthServer, *httptest.Server) {
	o := &oauthServer{codes: map[string]string{}}
	mux := http.NewServeMux()
	var h *httptest.Server
	mux.HandleFunc("POST /api/v1/apps", func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		o.lock.Lock()
		o.redirects = append(o.redirects, r.Form.Get("redirect_uris"))
		o.lock.Unlock()
		json.NewEncoder(w).Encode(map[string]string{"client_id": "app-1", "client_secret": "app-secret"})
	})
	mux.HandleFunc("GET /.well-known/oauth-authorization-server", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"issuer": h.URL, "authorization_endpoint": h.URL + "/oauth/authorize",
			"token_endpoint": h.URL + "/oauth/token", "revocation_endpoint": h.URL + "/oauth/revoke",
			"code_challenge_methods_supported": []string{"S256"}, "response_types_supported": []string{"code"},
			"token_endpoint_auth_methods_supported": []string{"client_secret_basic", "client_secret_post"}})
	})
	mux.HandleFunc("GET /oauth/authorize", func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		o.lock.Lock()
		registered := len(o.redirects) > 0 && o.redirects[len(o.redirects)-1] == query.Get("redirect_uri")
		o.codes["code-1"] = query.Get("code_challenge")
		o.lock.Unlock()
		if !registered || query.Get("client_id") != "app-1" || query.Get("code_challenge_method") != "S256" || query.Get("scope") != "read write" {
			http.Error(w, "not this app's request", http.StatusBadRequest)
			return
		}
		http.Redirect(w, r, query.Get("redirect_uri")+"?"+url.Values{"code": {"code-1"}, "state": {query.Get("state")}}.Encode(), http.StatusFound)
	})
	mux.HandleFunc("POST /oauth/token", func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		id, secret, _ := r.BasicAuth()
		if id == "" {
			id, secret = r.Form.Get("client_id"), r.Form.Get("client_secret")
		}
		w.Header().Set("Content-Type", "application/json")
		o.lock.Lock()
		defer o.lock.Unlock()
		switch {
		case id != "app-1" || secret != "app-secret":
			w.WriteHeader(http.StatusUnauthorized)
			w.Write([]byte(`{"error":"invalid_client"}`))
		case r.Form.Get("grant_type") == "authorization_code" && o.codes[r.Form.Get("code")] != "" && r.Form.Get("code_verifier") != "":
			delete(o.codes, r.Form.Get("code"))
			json.NewEncoder(w).Encode(map[string]any{"access_token": "first", "token_type": "Bearer", "scope": "read write",
				"expires_in": 1, "refresh_token": "refresh-1"})
		case r.Form.Get("grant_type") == "refresh_token" && r.Form.Get("refresh_token") == "refresh-1":
			o.refreshes++
			json.NewEncoder(w).Encode(map[string]any{"access_token": "secret", "token_type": "Bearer", "scope": "read write",
				"expires_in": 3600, "refresh_token": "refresh-1"})
		default:
			w.WriteHeader(http.StatusBadRequest)
			w.Write([]byte(`{"error":"invalid_grant"}`))
		}
	})
	mux.HandleFunc("/", api.serve)
	h = httptest.NewServer(mux)
	t.Cleanup(h.Close)
	return o, h
}

func TestAuthorize(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	api := &server{statuses: map[string]status{}, keys: map[string]string{}, next: 900}
	o, h := newOAuthServer(t, api)

	// The admin's browser: it follows the instance's pages back to the
	// redirect on this machine.
	credentials, err := Authorize(ctx, h.URL, func(address string) {
		go func() {
			response, err := http.Get(address)
			if err != nil {
				t.Errorf("the browser: %v", err)
				return
			}
			response.Body.Close()
		}()
	})
	if err != nil {
		t.Fatal(err)
	}
	if credentials["token"] != "first" || credentials["clientId"] != "app-1" || credentials["oauth"] == "" {
		t.Fatalf("the credentials: %v", credentials)
	}
	if len(o.redirects) != 1 || !strings.HasPrefix(o.redirects[0], "http://127.0.0.1:") {
		t.Fatalf("the app's redirects: %q", o.redirects)
	}

	// The connector opened with them renews the token near its expiry
	// (auth-oauth2's Source), then calls the API with it.
	opened, err := open(ctx, bridgeapi.Open{Settings: map[string]string{"instance": h.URL}, Credentials: credentials})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := opened.Next(ctx, bridgeapi.NextRequest{}); err != nil {
		t.Fatal(err)
	}
	o.lock.Lock()
	refreshes := o.refreshes
	o.lock.Unlock()
	if refreshes != 1 {
		t.Fatalf("%d refreshes, not one", refreshes)
	}
}

func TestAuthorizeRefusesHTTP(t *testing.T) {
	if _, err := Authorize(context.Background(), "http://social.example", func(string) {}); err == nil {
		t.Fatal("an http instance taken")
	}
}

// TestBeginAndComplete: an authorization in two halves, as a client's
// runs it: the server begins it for a redirect on the client's machine,
// the browser comes back there, and the query it brought finishes it on
// the server. A return of another flow, or a refusal, finishes nothing.
func TestBeginAndComplete(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	api := &server{statuses: map[string]status{}, keys: map[string]string{}, next: 900}
	o, h := newOAuthServer(t, api)
	const redirect = "http://127.0.0.1:9/authorized" // the client's, never reached here
	authorization, err := Begin(ctx, h.URL, redirect)
	if err != nil {
		t.Fatal(err)
	}
	if len(o.redirects) != 1 || o.redirects[0] != redirect || !strings.Contains(authorization.URL(), "state="+authorization.State()) {
		t.Fatalf("registered %q; the address %s", o.redirects, authorization.URL())
	}
	// The browser: to the instance, which sends it back to the redirect.
	browser := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	response, err := browser.Get(authorization.URL())
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	back, err := url.Parse(response.Header.Get("Location"))
	if err != nil || !strings.HasPrefix(back.String(), redirect) {
		t.Fatalf("sent back to %q: %v", response.Header.Get("Location"), err)
	}
	if _, err := authorization.Complete(ctx, url.Values{"error": {"access_denied"}}); err == nil {
		t.Fatal("a refusal finished it")
	}
	if _, err := authorization.Complete(ctx, url.Values{"code": back.Query()["code"], "state": {"another flow's"}}); err == nil {
		t.Fatal("another flow's return finished it")
	}
	credentials, err := authorization.Complete(ctx, back.Query())
	if err != nil {
		t.Fatal(err)
	}
	if credentials["token"] != "first" || credentials["clientSecret"] != "app-secret" || credentials["oauth"] == "" {
		t.Fatalf("the credentials: %d keys", len(credentials))
	}
	if _, err := Begin(ctx, "http://social.example", redirect); err == nil {
		t.Fatal("an http instance taken")
	}
}
