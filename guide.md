# comms-chat-team: first steps

Team chat for your team, on a server you run yourselves. Groups hold
channels, channels hold topics and threads, and you can send direct
messages, react, search, share files and get notified when someone
mentions you.

## starting it

- **In a window:** pick **Team chat** in your desktop's menu, or run
  `comms-chat-team-gui`.
- **In a terminal** (or over SSH): pick **Team chat (terminal)** in the
  menu, or run `comms-chat-team-tui`. `Alt+X` quits it.
- **In a browser:** run `comms-chat-team-wui &`, then
  `comms-chat-team-wui open`, which opens `http://127.0.0.1:7482/`.

Behind them runs `comms-chat-teamd`, the client daemon: it keeps the
connection to your team's server, a cache to read offline, your drafts,
and an outbox that sends when the server is back. The UIs start it when
it is not running.
To have it start at every login: `comms-chat-teamd install`
(`comms-chat-teamd uninstall` undoes it).

Your team's admin runs the server (`comms-chat-team-server`) and gives
you its address and an invite.

## first things to do

1. **Sign in.** The first start shows a sign-in screen: the server's
   address, then your handle and password. New to the team? Choose
   **I have an invite** and enter the invite's code, your handle and a
   new password.
2. **Open a channel.** Pick one in the sidebar, or press `Ctrl+K` and type
   part of its name. `Ctrl+Shift+J` browses the channels you have not
   joined; `Ctrl+J` joins the one open.
3. **Write a message.** Type in the composer at the bottom. **`Shift+Enter`
   sends**; `Enter` starts a new line. `Ctrl+U` attaches a file.
4. **Reply in a thread.** In the desktop window, click a message to open
   its thread beside the conversation. With the keyboard, select a
   message with `Up` and `Down` and press `Ctrl+R`.
5. **Send a direct message or search.** `Ctrl+O` starts a direct
   message; `Ctrl+F` searches every message you may read (try
   `from:@bob` or `in:#support`).

Your profile, password, two-step sign-in, devices, notifications and the
theme are in Settings (`Ctrl+,`, the gear in the window).

## where your data lives

Messages are kept on your team's server; this machine keeps a cache in
`~/.data/comms-chat-team/cache.db` and the settings in
`~/.config/comms-chat-team/comms-chat-teamd.json`.

## keys

The same keys in the window, the terminal and the browser (but see the
note under the table).

| Key | Does |
| --- | --- |
| `Shift+Enter` | send |
| `Enter` | a new line |
| `Ctrl+K` | switch to a channel or a person, filtered as you type |
| `Ctrl+F` | search |
| `Alt+Up` `Alt+Down` | the channel before, the channel after |
| `Alt+A` | the next channel with unread messages |
| `Up` `Down` (in the messages) | select a message |
| `Ctrl+R` | reply to the message selected, in its thread |
| `Ctrl+Shift+Y` | 👍 the message selected |
| `Ctrl+Shift+R` | react to it |
| `Ctrl+Shift+E` | edit it |
| `Ctrl+Shift+D` | delete it |
| `Ctrl+Shift+A` | approve an agent's message |
| `Ctrl+Shift+S` | save its files |
| `Escape` | step back: from a thread, a topic, search or Browse |
| `Ctrl+O` | a direct message |
| `Ctrl+N` | a new channel |
| `Ctrl+T` | a new topic |
| `Ctrl+J` | join the channel open |
| `Ctrl+Shift+J` | browse channels |
| `Ctrl+P` | in a bridged channel: public or internal note |
| `Ctrl+U` | attach a file |
| `Ctrl+I` | the channel's details (About) |
| `Ctrl+,` | Settings |
| `Alt+R` | retry a message not sent |
| `Escape` twice | discard a message the server refused |
| `Alt+X` | quit (the terminal UI) |

In the terminal, `Tab` moves between the rail, the channels, the
messages, the topics and the composer. A terminal without the kitty
keyboard protocol cannot send `Shift+Enter`, `Ctrl+Shift+` a letter,
`Ctrl+,` or `Ctrl+I`: there they are also on `Alt` (`Alt+Enter` sends,
`Alt+Shift+` the letter, `Alt+,`, `Alt+I`), and a line at the bottom says
so. A browser keeps `Ctrl+N` and `Ctrl+T` for itself: in the web page use
the **+ New channel** and **New topic** buttons.

## help

- Each program prints its options with `--help`, for example
  `comms-chat-teamd --help`.
- [`readme.md`](readme.md) explains signing in, admin, bridges and
  imports in full.
- The source: https://github.com/codemodify/comms-chat-team
