package main

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/codemodify/comms-chat-team/chatapi"
	"github.com/codemodify/comms-chat-team/internal/bridges/mastodon"
	"github.com/codemodify/comms-chat-team/internal/core"
	"github.com/codemodify/comms-chat-team/internal/prompt"
	"goframework.io/cliflags"
	disk "goframework.io/vfs-source-disk"
)

// The admins' commands beside the clients' calls (the Admin page of the
// UIs): roles, deactivation, invites, the org's settings, groups, bridges
// edited, paused, retried, removed. Each runs as the org's owner on the
// server's machine (core.Owner: Local, so never asked to re-authenticate:
// whoever reaches the database here is its admin). A server running
// meanwhile sees each change within its bridges' poll (5 s).

// parseSettings reads key=value,key=value.
func parseSettings(text string) map[string]string {
	settings := map[string]string{}
	for _, pair := range strings.Split(text, ",") {
		if key, value, found := strings.Cut(strings.TrimSpace(pair), "="); found {
			settings[strings.TrimSpace(key)] = value
		}
	}
	return settings
}

// readCredentials reads a file of key=value lines ("" for none: an empty
// map), '#' starting a comment.
func readCredentials(file string) (map[string]string, error) {
	credentials := map[string]string{}
	if file == "" {
		return credentials, nil
	}
	data, err := disk.ReadFile(file)
	if err != nil {
		return nil, err
	}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if key, value, found := strings.Cut(line, "="); found && !strings.HasPrefix(line, "#") {
			credentials[strings.TrimSpace(key)] = strings.TrimSpace(value)
		}
	}
	return credentials, nil
}

// parseDuration reads a duration as time.ParseDuration does, with days
// ("7d") besides; "0" is none.
func parseDuration(text string) (time.Duration, error) {
	text = strings.TrimSpace(text)
	if days, found := strings.CutSuffix(text, "d"); found {
		n, err := strconv.Atoi(days)
		if err != nil || n < 0 || n > 36500 { // a hundred years: more would not fit a Duration
			return 0, fmt.Errorf("not a number of days (0 to 36500): %q", text)
		}
		return time.Duration(n) * 24 * time.Hour, nil
	}
	if text == "0" {
		return 0, nil
	}
	return time.ParseDuration(text)
}

// asOwner runs do as the org's owner, on the command line.
func asOwner(invocation *cliflags.Invocation, do func(context.Context, *core.Core, core.Actor) error) error {
	return withCore(invocation, func(ctx context.Context, c *core.Core) error {
		owner, err := c.Owner(ctx)
		if err != nil {
			return err
		}
		return do(ctx, c, owner)
	})
}

func setRole(invocation *cliflags.Invocation) error {
	flags := invocation.Flags.(*RoleFlags)
	return asOwner(invocation, func(ctx context.Context, c *core.Core, owner core.Actor) error {
		user, err := c.UserNamed(ctx, flags.Handle)
		if err != nil {
			return err
		}
		role := chatapi.Role(flags.Role)
		if user, err = c.UpdateUser(ctx, owner, chatapi.UserUpdate{ID: user.ID, Role: &role}); err != nil {
			return err
		}
		fmt.Printf("@%s is %s now\n", user.Handle, user.Role)
		return nil
	})
}

func deactivate(off bool) func(*cliflags.Invocation) error {
	return func(invocation *cliflags.Invocation) error {
		flags := invocation.Flags.(*HandleFlags)
		return asOwner(invocation, func(ctx context.Context, c *core.Core, owner core.Actor) error {
			user, err := c.UserNamed(ctx, flags.Handle)
			if err != nil {
				return err
			}
			if user, err = c.UpdateUser(ctx, owner, chatapi.UserUpdate{ID: user.ID, Deactivated: &off}); err != nil {
				return err
			}
			if off {
				fmt.Printf("@%s deactivated: every device of theirs signed out\n", user.Handle)
			} else {
				fmt.Printf("@%s reactivated: they sign in again (a password, an invite is not needed)\n", user.Handle)
			}
			return nil
		})
	}
}

func listUsers(invocation *cliflags.Invocation) error {
	return asOwner(invocation, func(ctx context.Context, c *core.Core, owner core.Actor) error {
		people, err := c.People(ctx, owner)
		if err != nil {
			return err
		}
		for _, person := range people {
			state := "active"
			if person.Deactivated {
				state = "deactivated"
			}
			fmt.Printf("@%s  %s  %s  %d devices  password %t  two-step %t\n", person.Handle, person.Role, state, person.Devices, person.Password, person.TwoStep)
		}
		return nil
	})
}

func createInvite(invocation *cliflags.Invocation) error {
	flags := invocation.Flags.(*InviteFlags)
	expires, err := parseDuration(flags.Expires)
	if err != nil {
		return err
	}
	return asOwner(invocation, func(ctx context.Context, c *core.Core, owner core.Actor) error {
		created, err := c.CreateInvite(ctx, owner, chatapi.NewInvite{Role: chatapi.Role(flags.Role), Handle: flags.Handle, Name: flags.Name,
			Expires: expires, Uses: flags.Uses})
		if err != nil {
			return err
		}
		fmt.Printf("invite %s for %s, %d account(s), until %s\ncode (shown once): %s\n", created.Invite.ID, created.Invite.Role, created.Invite.Uses,
			created.Invite.Expires.Local().Format(time.DateTime), created.Code)
		fmt.Println("the person redeems it on a sign-in screen (\"I have an invite\"), or with comms-chat-teamd setup --server <address> --invite")
		return nil
	})
}

func listInvites(invocation *cliflags.Invocation) error {
	return asOwner(invocation, func(ctx context.Context, c *core.Core, owner core.Actor) error {
		invites, err := c.Invites(ctx, owner)
		if err != nil {
			return err
		}
		now := time.Now()
		for _, invite := range invites {
			state := "open"
			switch {
			case invite.Revoked:
				state = "revoked"
			case invite.Used >= invite.Uses:
				state = "spent"
			case !now.Before(invite.Expires):
				state = "expired"
			}
			fmt.Printf("%s  %s  %d/%d used  until %s  %s\n", invite.ID, invite.Role, invite.Used, invite.Uses, invite.Expires.Local().Format(time.DateTime), state)
		}
		return nil
	})
}

func revokeInvite(invocation *cliflags.Invocation) error {
	flags := invocation.Flags.(*InviteRevokeFlags)
	return asOwner(invocation, func(ctx context.Context, c *core.Core, owner core.Actor) error {
		if err := c.RevokeInvite(ctx, owner, flags.ID); err != nil {
			return err
		}
		fmt.Printf("invite %s revoked\n", flags.ID)
		return nil
	})
}

func orgSettings(invocation *cliflags.Invocation) error {
	flags := invocation.Flags.(*OrgFlags)
	var update chatapi.OrgUpdate
	if flags.Name != "" {
		update.Name = &flags.Name
	}
	for _, limit := range []struct {
		text string
		to   **time.Duration
	}{{flags.EditLimit, &update.EditLimit}, {flags.DeleteLimit, &update.DeleteLimit}} {
		if limit.text == "" {
			continue
		}
		duration, err := parseDuration(limit.text)
		if err != nil {
			return err
		}
		*limit.to = &duration
	}
	return withCore(invocation, func(ctx context.Context, c *core.Core) error {
		org, err := c.Org(ctx)
		if err != nil {
			return err
		}
		if update != (chatapi.OrgUpdate{}) {
			if org, err = c.ChangeOrg(ctx, update); err != nil {
				return err
			}
		}
		limit := func(d time.Duration) string {
			if d == 0 {
				return "none"
			}
			return d.String()
		}
		fmt.Printf("org %q; edit limit %s; delete limit %s; read receipts %s\n", org.Name, limit(org.EditLimit), limit(org.DeleteLimit),
			map[bool]string{true: "off", false: "on"}[org.NoReceipts])
		return nil
	})
}

func deleteGroup(invocation *cliflags.Invocation) error {
	flags := invocation.Flags.(*GroupFlags)
	return asOwner(invocation, func(ctx context.Context, c *core.Core, owner core.Actor) error {
		group, err := c.GroupNamed(ctx, flags.Name)
		if err != nil {
			return err
		}
		if err := c.DeleteGroup(ctx, owner, group.ID); err != nil {
			return err
		}
		fmt.Printf("group %q deleted; its channels are at the top level\n", group.Name)
		return nil
	})
}

func editBridge(invocation *cliflags.Invocation) error {
	flags := invocation.Flags.(*BridgeEditFlags)
	if flags.Public && flags.Internal {
		return fmt.Errorf("--public or --internal, not both")
	}
	if flags.Authorize && flags.Credentials != "" {
		return fmt.Errorf("--authorize or --credentials-file, not both")
	}
	var change core.BridgeChange
	if flags.Settings != "" {
		change.Settings = parseSettings(flags.Settings)
	}
	if flags.Credentials != "" {
		credentials, err := readCredentials(flags.Credentials)
		if err != nil {
			return err
		}
		change.Credentials = credentials
	}
	if flags.Public || flags.Internal {
		change.PublicDefault = &flags.Public
	}
	return asOwner(invocation, func(ctx context.Context, c *core.Core, owner core.Actor) error {
		account, err := c.BridgeByChannel(ctx, strings.TrimPrefix(flags.Channel, "#"))
		if err != nil {
			return err
		}
		change.ID = account.ID
		if flags.MoveTo != "" {
			channel, err := c.ChannelNamed(ctx, strings.TrimPrefix(flags.MoveTo, "#"))
			if err != nil {
				return err
			}
			change.ChannelID = &channel.ID
		}
		if flags.Authorize {
			if account.Connector != mastodon.Name {
				return fmt.Errorf("--authorize is for %s", mastodon.Name)
			}
			settings := account.Settings
			if change.Settings != nil {
				settings = change.Settings
			}
			authorizing, cancel := context.WithTimeout(ctx, 10*time.Minute)
			defer cancel()
			if change.Credentials, err = mastodon.Authorize(authorizing, settings["instance"], func(address string) {
				fmt.Printf("Open this address in a browser, on this machine, and allow the app there:\n  %s\n", address)
			}); err != nil {
				return err
			}
		}
		bridge, err := c.UpdateBridge(ctx, owner, change)
		if err != nil {
			return err
		}
		fmt.Printf("the bridge of #%s changed (%s); a running server starts it again within seconds\n", channelOf(ctx, c, bridge.ChannelID), bridge.Connector)
		return nil
	})
}

// channelOf names a channel by its ID, for messages.
func channelOf(ctx context.Context, c *core.Core, id string) string {
	owner, err := c.Owner(ctx)
	if err != nil {
		return id
	}
	view, err := c.Snapshot(ctx, owner)
	if err != nil {
		return id
	}
	for _, channel := range view.Channels {
		if channel.ID == id {
			return channel.Name
		}
	}
	return id
}

func bridgeAction(action string) func(*cliflags.Invocation) error {
	return func(invocation *cliflags.Invocation) error {
		flags := invocation.Flags.(*BridgeChannelFlags)
		name := strings.TrimPrefix(flags.Channel, "#")
		return asOwner(invocation, func(ctx context.Context, c *core.Core, owner core.Actor) error {
			account, err := c.BridgeByChannel(ctx, name)
			if err != nil {
				return err
			}
			switch action {
			case "remove":
				err = c.RemoveBridge(ctx, owner, account.ID)
			case "pause", "resume":
				_, err = c.PauseBridge(ctx, owner, account.ID, action == "pause")
			case "retry":
				_, err = c.RetryBridge(ctx, owner, account.ID)
			}
			if err != nil {
				return err
			}
			fmt.Printf("the bridge of #%s: %s\n", name, map[string]string{"remove": "removed; the channel keeps its history",
				"pause": "paused", "resume": "resumed", "retry": "its failed sends queued again, started again"}[action])
			return nil
		})
	}
}

func moveToTopic(invocation *cliflags.Invocation) error {
	flags := invocation.Flags.(*MoveFlags)
	return asOwner(invocation, func(ctx context.Context, c *core.Core, owner core.Actor) error {
		message, err := c.MessageAt(ctx, strings.TrimPrefix(flags.Channel, "#"), flags.Seq)
		if err != nil {
			return err
		}
		move := chatapi.TopicMove{ChannelID: message.ChannelID, MessageID: message.ID, Title: flags.Title}
		if flags.NewChannel != "" {
			move.NewChannel = &chatapi.NewChannel{Name: strings.TrimPrefix(flags.NewChannel, "#")}
		} else if flags.To != "" {
			target, err := c.ChannelNamed(ctx, strings.TrimPrefix(flags.To, "#"))
			if err != nil {
				return err
			}
			move.TargetID = target.ID
		}
		topic, err := c.MoveToTopic(ctx, owner, move)
		if err != nil {
			return err
		}
		fmt.Printf("moved to #%s › %s (%d messages)\n", channelOf(ctx, c, topic.ChannelID), topic.Title, topic.Replies)
		return nil
	})
}

// sure asks before a delete nothing brings back, unless yes.
func sure(yes bool, what string) error {
	if yes {
		return nil
	}
	answer, err := prompt.Line(fmt.Sprintf("Delete %s and everything in it, for good? Type yes: ", what))
	if err != nil {
		return err
	}
	if strings.TrimSpace(answer) != "yes" {
		return fmt.Errorf("not deleted")
	}
	return nil
}

func deleteChannel(invocation *cliflags.Invocation) error {
	flags := invocation.Flags.(*ChannelDeleteFlags)
	name := strings.TrimPrefix(flags.Name, "#")
	if err := sure(flags.Yes, "#"+name); err != nil {
		return err
	}
	return asOwner(invocation, func(ctx context.Context, c *core.Core, owner core.Actor) error {
		channel, err := c.ChannelNamed(ctx, name)
		if err != nil {
			return err
		}
		if err := c.DeleteChannel(ctx, owner, chatapi.ChannelDelete{ID: channel.ID}); err != nil {
			return err
		}
		fmt.Printf("#%s deleted, with its messages and files\n", name)
		return nil
	})
}

func deleteTopic(invocation *cliflags.Invocation) error {
	flags := invocation.Flags.(*TopicDeleteFlags)
	name := strings.TrimPrefix(flags.Channel, "#")
	if err := sure(flags.Yes, "#"+name+" › "+flags.Title); err != nil {
		return err
	}
	return asOwner(invocation, func(ctx context.Context, c *core.Core, owner core.Actor) error {
		topic, err := c.TopicNamed(ctx, name, flags.Title)
		if err != nil {
			return err
		}
		if err := c.DeleteTopic(ctx, owner, topic.ID); err != nil {
			return err
		}
		fmt.Printf("#%s › %s deleted, with its messages and files\n", name, topic.Title)
		return nil
	})
}
