package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/codemodify/comms-chat-team/chatapi"
	"github.com/codemodify/comms-chat-team/clientapi"
	"github.com/codemodify/comms-chat-team/internal/prompt"
	client "goframework.io/app-plugin/client"
	"goframework.io/app-spec/protocol"
	oauth2 "goframework.io/auth-oauth2"
	"goframework.io/cliflags"
)

type ProviderFlags struct {
	Provider string `flagName:"provider" flagRequired:"true" flagDescription:"The provider, as the server's settings name it (sign-in-methods lists them)"`
}

type LinkFlags struct {
	Provider  string `flagName:"provider" flagRequired:"true" flagDescription:"The provider, as the server's settings name it (sign-in-methods lists them)"`
	NoBrowser bool   `flagName:"no-browser" flagDescription:"Print the address to open, and open no browser (as over SSH)"`
}

type PasskeyFlags struct {
	ID string `flagName:"id" flagRequired:"true" flagDescription:"The passkey's ID, as sign-in-methods lists it"`
}

// browserTime is how long a provider's page may take in the browser.
const browserTime = 10 * time.Minute

// throughBrowser runs a provider's flow in the person's browser: a redirect
// to a port of this machine (RFC 8252, auth-oauth2's Loopback), the flow
// begun with it, its address printed, and opened in the default browser
// when open says so, and the browser's return.
func throughBrowser(ctx context.Context, open bool, begin func(redirect string) (chatapi.SignInWithStart, error)) (chatapi.SignInWithAnswer, error) {
	loopback, err := oauth2.NewLoopback("/signed-in")
	if err != nil {
		return chatapi.SignInWithAnswer{}, err
	}
	defer loopback.Close()
	start, err := begin(loopback.RedirectURL)
	if err != nil {
		return chatapi.SignInWithAnswer{}, brief(err)
	}
	opened := false
	if open {
		if err := openBrowser(start.URL); err == nil {
			opened = true
		}
	}
	if opened {
		fmt.Printf("Sign in in the browser just opened. If none opened, open this address in a browser on this machine:\n  %s\n", start.URL)
	} else {
		fmt.Printf("Open this address in a browser, on this machine, and sign in there:\n  %s\n", start.URL)
	}
	query, err := loopback.Wait(ctx, &oauth2.Flow{State: start.State})
	if err != nil {
		return chatapi.SignInWithAnswer{}, fmt.Errorf("waiting for the browser: %w", err)
	}
	if reason := query.Get("error"); reason != "" {
		return chatapi.SignInWithAnswer{}, fmt.Errorf("the provider did not sign you in: %s %s", reason, query.Get("error_description"))
	}
	return chatapi.SignInWithAnswer{State: start.State, Query: query}, nil
}

// signInWith signs in to the server through provider (and the
// authenticator app's code when the server wants one), and returns the new
// device's token.
func signInWith(server string, tls protocol.TLSFiles, provider, device string, open bool) (string, error) {
	if device == "" {
		device, _ = os.Hostname()
	}
	ctx, cancel := context.WithTimeout(context.Background(), browserTime+time.Minute)
	defer cancel()
	// No token: the server lets the connection sign in, and nothing else.
	connection, err := client.Connect(ctx, client.Options{Address: server, Name: Name, Version: Version, TLS: tls})
	if err != nil {
		return "", fmt.Errorf("reaching the server at %s: %w", server, err)
	}
	defer connection.Close()
	s := chatapi.NewServer(connection)
	answer, err := throughBrowser(ctx, open, func(redirect string) (chatapi.SignInWithStart, error) {
		return s.BeginSignInWith(ctx, chatapi.SignInWithBegin{Provider: provider, RedirectURL: redirect})
	})
	if err != nil {
		return "", err
	}
	signedIn, err := s.SignIn(ctx, chatapi.SignIn{Device: device, With: &answer})
	if errors.Is(err, chatapi.ErrCodeNeeded) {
		code, err := prompt.Line("Code from the authenticator app (or a recovery code): ")
		if err != nil {
			return "", err
		}
		// The provider's answer was taken: the state alone names it now.
		signedIn, err = s.SignIn(ctx, chatapi.SignIn{Device: device, Code: code, With: &chatapi.SignInWithAnswer{State: answer.State}})
		if err != nil {
			return "", brief(err)
		}
	} else if err != nil {
		return "", brief(err)
	}
	fmt.Printf("signed in as @%s through %s, this device as %q\n", signedIn.User.Handle, provider, device)
	return signedIn.Token, nil
}

func linkProvider(invocation *cliflags.Invocation) error {
	flags := invocation.Flags.(*LinkFlags)
	provider := flags.Provider
	c, done, err := connect(invocation)
	if err != nil {
		return err
	}
	defer done()
	ctx, cancel := context.WithTimeout(context.Background(), browserTime+time.Minute)
	defer cancel()
	// Linking is a new way in: the server wants proof it is the user.
	reauth, err := reauthenticate(ctx, c)
	if err != nil {
		return err
	}
	answer, err := throughBrowser(ctx, wantBrowser(flags.NoBrowser), func(redirect string) (chatapi.SignInWithStart, error) {
		return c.BeginSignInWith(ctx, chatapi.SignInWithBegin{Provider: provider, RedirectURL: redirect, Reauth: reauth})
	})
	if err != nil {
		return err
	}
	if err := c.LinkSignInWith(ctx, answer); err != nil {
		return brief(err)
	}
	fmt.Printf("linked: you may sign in through %s (setup --sign-in-with %q)\n", provider, provider)
	return nil
}

// reauthenticate asks the user's password, which the server wants before a
// change to how they sign in. A user who has none proves it with a
// passkey, which only a browser can use: not from here.
func reauthenticate(ctx context.Context, c clientapi.Client) (*chatapi.Reauth, error) {
	methods, err := c.SignInMethods(ctx)
	if err != nil {
		return nil, brief(err)
	}
	switch {
	case methods.Password:
		secret, err := prompt.Secret("Your password: ")
		if err != nil {
			return nil, err
		}
		return &chatapi.Reauth{Password: secret}, nil
	case len(methods.Passkeys) > 0:
		return nil, errors.New("you have no password: the server wants one of your passkeys first, which only a browser can use (not this command)")
	}
	return &chatapi.Reauth{}, nil
}

func unlinkProvider(invocation *cliflags.Invocation) error {
	provider := invocation.Flags.(*ProviderFlags).Provider
	c, done, err := connect(invocation)
	if err != nil {
		return err
	}
	defer done()
	if err := c.UnlinkSignInWith(context.Background(), provider); err != nil {
		return brief(err)
	}
	fmt.Printf("unlinked: %s signs you in no more\n", provider)
	return nil
}

func signInMethods(invocation *cliflags.Invocation) error {
	c, done, err := connect(invocation)
	if err != nil {
		return err
	}
	defer done()
	methods, err := c.SignInMethods(context.Background())
	if err != nil {
		return brief(err)
	}
	yes := map[bool]string{true: "on", false: "off"}
	fmt.Printf("password: %s\ntwo-step: %s\n", map[bool]string{true: "set", false: "none"}[methods.Password], yes[methods.TwoStep])
	linked := map[string]bool{}
	for _, account := range methods.Linked {
		linked[account.Provider] = true
	}
	if len(methods.Providers) > 0 {
		fmt.Println("providers (sign-in-with link --provider NAME):")
		for _, name := range methods.Providers {
			state := "not linked"
			if linked[name] {
				state = "linked"
			}
			fmt.Printf("  %s: %s\n", name, state)
		}
	}
	if !methods.PasskeysOn {
		fmt.Println("passkeys: the server sets none up")
		return nil
	}
	fmt.Printf("passkeys (added in the web UI, %s web): %d\n", Name, len(methods.Passkeys))
	for _, passkey := range methods.Passkeys {
		used := "never used"
		if !passkey.LastUsed.IsZero() {
			used = "used " + passkey.LastUsed.Local().Format("2006-01-02 15:04")
		}
		fmt.Printf("  %s  %s, added %s, %s\n", passkey.ID, strings.TrimSpace(passkey.Name), passkey.Added.Local().Format("2006-01-02"), used)
	}
	return nil
}

func removePasskey(invocation *cliflags.Invocation) error {
	id := invocation.Flags.(*PasskeyFlags).ID
	c, done, err := connect(invocation)
	if err != nil {
		return err
	}
	defer done()
	if err := c.RemovePasskey(context.Background(), id); err != nil {
		return brief(err)
	}
	fmt.Println("passkey removed")
	return nil
}
