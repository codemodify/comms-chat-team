package mastodon

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	oauth2 "goframework.io/auth-oauth2"
	httpclient "goframework.io/networking-http-client"
)

// scopes are those the connector needs: reading the account's posts and
// mentions, and posting.
var scopes = []string{"read", "write"}

// Authorize gets an account's credentials through OAuth (auth-oauth2),
// for an admin at a browser on this machine: an app registered on the
// instance for this one authorization (Mastodon's own API, which takes
// the exact redirect), then the code grant with PKCE to a redirect on a
// port of this machine (RFC 8252), the token. show is given the address
// the admin opens. The credentials are the connector's: the access token,
// the app's client, and the token as auth-oauth2 keeps it.
func Authorize(ctx context.Context, instance string, show func(address string)) (map[string]string, error) {
	loopback, err := oauth2.NewLoopback("/authorized")
	if err != nil {
		return nil, err
	}
	defer loopback.Close()
	authorization, err := Begin(ctx, instance, loopback.RedirectURL)
	if err != nil {
		return nil, err
	}
	show(authorization.URL())
	query, err := loopback.Wait(ctx, authorization.flow)
	if err != nil {
		return nil, fmt.Errorf("bridge-mastodon: waiting for the browser: %w", err)
	}
	return authorization.Complete(ctx, query)
}

// Authorization is an authorization begun (Begin): the app registered for
// its redirect, the flow's state and PKCE verifier. Complete finishes it
// with the browser's return; it is good once.
type Authorization struct {
	instance     string
	clientID     string
	clientSecret string
	config       *oauth2.Config
	flow         *oauth2.Flow
}

// Begin begins authorizing an account of instance (https; a loopback
// address only for tests) for redirect, the loopback address the browser
// comes back to (on the server's machine for the command line, on the
// admin's for a client: the server keeps the Authorization, the client
// passes the browser's return on).
func Begin(ctx context.Context, instance, redirect string) (*Authorization, error) {
	instance = strings.TrimSuffix(firstOf(strings.TrimSpace(instance), "https://mastodon.social"), "/")
	if err := secureInstance(instance); err != nil {
		return nil, err
	}
	httpClient := httpclient.Client(httpclient.AttemptTimeout(20*time.Second), httpclient.Timeout(time.Minute))
	clientID, clientSecret, err := registerApp(ctx, httpClient, instance, redirect)
	if err != nil {
		return nil, err
	}
	config := &oauth2.Config{Server: authorizationServer(ctx, httpClient, instance), ClientID: clientID, ClientSecret: clientSecret,
		RedirectURL: redirect, Scopes: scopes, HTTP: httpClient}
	flow, err := config.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("bridge-mastodon: authorizing at %s: %w", instance, err)
	}
	return &Authorization{instance: instance, clientID: clientID, clientSecret: clientSecret, config: config, flow: flow}, nil
}

// URL is where the browser goes.
func (thisRef *Authorization) URL() string { return thisRef.flow.URL }

// State is the flow's state, which the browser's return carries.
func (thisRef *Authorization) State() string { return thisRef.flow.State }

// Complete takes the browser's return (the query it came back with) and
// gets the account's credentials.
func (thisRef *Authorization) Complete(ctx context.Context, query url.Values) (map[string]string, error) {
	if reason := query.Get("error"); reason != "" {
		return nil, fmt.Errorf("bridge-mastodon: the instance did not authorize the account: %s %s", reason, query.Get("error_description"))
	}
	token, err := thisRef.config.Complete(ctx, thisRef.flow, query)
	if err != nil {
		return nil, fmt.Errorf("bridge-mastodon: authorizing at %s: %w", thisRef.instance, err)
	}
	kept, err := json.Marshal(token)
	if err != nil {
		return nil, err
	}
	return map[string]string{"token": token.AccessToken, "clientId": thisRef.clientID, "clientSecret": thisRef.clientSecret, "oauth": string(kept)}, nil
}

// secureInstance refuses an instance that is not https (but on this
// machine, for tests): its token would cross the network in the clear.
func secureInstance(instance string) error {
	parsed, err := url.Parse(instance)
	if err != nil || parsed.Host == "" {
		return fmt.Errorf("bridge-mastodon: not an instance's address: %q", instance)
	}
	if parsed.Scheme == "https" {
		return nil
	}
	if ip := net.ParseIP(parsed.Hostname()); parsed.Scheme == "http" && ((ip != nil && ip.IsLoopback()) || parsed.Hostname() == "localhost") {
		return nil
	}
	return fmt.Errorf("bridge-mastodon: the instance's address must be https: %q", instance)
}

// registerApp registers an app on the instance for redirect (POST
// /api/v1/apps), returning its client.
func registerApp(ctx context.Context, httpClient *http.Client, instance, redirect string) (string, string, error) {
	form := url.Values{"client_name": {"comms-chat-team"}, "redirect_uris": {redirect}, "scopes": {strings.Join(scopes, " ")}}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, instance+"/api/v1/apps", strings.NewReader(form.Encode()))
	if err != nil {
		return "", "", err
	}
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	data, _, err := httpclient.Do(httpClient, request, 1<<20)
	if err != nil {
		return "", "", fmt.Errorf("bridge-mastodon: registering the app at %s: %w", instance, err)
	}
	var app struct {
		ClientID     string `json:"client_id"`
		ClientSecret string `json:"client_secret"`
	}
	if err := json.Unmarshal(data, &app); err != nil || app.ClientID == "" || app.ClientSecret == "" {
		return "", "", fmt.Errorf("bridge-mastodon: registering the app at %s: no client in the answer", instance)
	}
	return app.ClientID, app.ClientSecret, nil
}

// authorizationServer is the instance as an authorization server: its metadata (RFC
// 8414, which Mastodon serves since 4.3), else Mastodon's endpoints as its
// documentation names them.
func authorizationServer(ctx context.Context, httpClient *http.Client, instance string) *oauth2.Server {
	if found, err := oauth2.Discover(ctx, httpClient, instance); err == nil {
		return found
	}
	return endpoints(instance)
}

// endpoints are Mastodon's OAuth endpoints, written by hand.
func endpoints(instance string) *oauth2.Server {
	return &oauth2.Server{AuthorizationEndpoint: instance + "/oauth/authorize", TokenEndpoint: instance + "/oauth/token",
		RevocationEndpoint: instance + "/oauth/revoke"}
}

// tokens hands out the account's access token: the one its credentials
// hold, or, authorized through OAuth, auth-oauth2's Source, which renews
// it when it has a refresh token. A renewed token lives as long as the
// connector: the bridge contract carries no credentials back to the
// server yet (Mastodon's tokens do not expire unless revoked).
type tokens struct {
	fixed  string
	source *oauth2.Source
}

func newTokens(instance string, credentials map[string]string, httpClient *http.Client) (tokens, error) {
	if credentials["oauth"] == "" {
		return tokens{fixed: credentials["token"]}, nil
	}
	var token oauth2.Token
	if err := json.Unmarshal([]byte(credentials["oauth"]), &token); err != nil {
		return tokens{}, fmt.Errorf("bridge-mastodon: the account's OAuth token: %w", err)
	}
	config := &oauth2.Config{Server: endpoints(instance), ClientID: credentials["clientId"], ClientSecret: credentials["clientSecret"],
		Scopes: scopes, HTTP: httpClient}
	return tokens{source: config.Source(&token, nil)}, nil
}

// token is the access token to send now.
func (thisRef tokens) token(ctx context.Context) (string, error) {
	if thisRef.source == nil {
		return thisRef.fixed, nil
	}
	token, err := thisRef.source.Token(ctx)
	if errors.Is(err, oauth2.ErrReauthorize) {
		return "", fmt.Errorf("bridge-mastodon: the account's authorization is gone: authorize it again (comms-chat-team-server bridge authorize): %w", err)
	}
	if err != nil {
		return "", err
	}
	return token.AccessToken, nil
}

// refused marks an access token the instance refused (401): the next call
// renews it, when it can be.
func (thisRef tokens) refused(accessToken string) {
	if thisRef.source != nil {
		thisRef.source.Invalidate(accessToken)
	}
}
