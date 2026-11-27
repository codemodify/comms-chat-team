"""comms-chat-team on Windows 11, run by goframework's tools/pretry.py
--steps w11 (its docstring says what `s` gives): a team server on the
loopback interface in a fresh home, its org made with init (ana's token
handed from init's output straight to setup, never printed or kept), ana's
client daemon set up with it, in the desktop session; the desktop UI opens
on the org within the screen; Ctrl+N makes #general; About (Ctrl+I)'s
Leave channel asks "Leave #general?" beside it with Cancel focused; Return
keeps her in the channel; asked again, Cancel's focus is shown (the
Tab-diff: Cancel's pixels change when Tab takes the focus to Leave, and
Leave's then) and Escape keeps her in; the terminal UI in Windows' default
terminal (Windows Terminal: its picture); her page in w11's Edge,
#general listed.

    python3 ~/go/src/goframework.io/tools/pretry.py comms-chat-team --steps w11
"""

import json
import time

SERVER = "ws://127.0.0.1:7480/clients"
PAGE = "http://127.0.0.1:7482/"


def chooser_shown(gui):
    """The file chooser's card: its Open and Cancel buttons (the composer's
    own "Attach a file (Ctrl+U)" button is always there, so not its title)."""
    return bool([n for n in gui.find("Open", "button") if n["box"][2] > 0] and [n for n in gui.find("Cancel", "button") if n["box"][2] > 0])


def token_in(output):
    for line in output.splitlines():
        if "(shown once): " in line:
            return line.split("(shown once): ", 1)[1].strip()
    raise AssertionError("no token in the output (withheld)")


def terminal(s, program, home, args=()):
    """A terminal UI started as a person starts it (Start-Process: a console
    program gets Windows' default terminal, Windows Terminal on Windows 11),
    in the desktop session; its pid and its terminal's window, once drawn."""
    argument = f" -ArgumentList '{' '.join(args)}'" if args else ""
    code, out = s.call("powershell.exe", ["-NoProfile", "-Command",
                                          f"(Start-Process -FilePath '{s.bins}\\{program}.exe'{argument} -PassThru).Id"], home=home)
    s.check(code == 0 and out.strip().isdigit(), f"{program} started", out[-300:])
    pid = int(out.strip())

    def window():
        hosts = [int(p) for p in s.ps("(Get-Process WindowsTerminal, conhost -ErrorAction SilentlyContinue).Id").split()]
        found = [w for w in s.windows(hosts) if w["frame"][2] > 200]
        return found[-1] if found else None
    w = s.wait("its terminal's window", window, timeout=30)
    time.sleep(3)  # its first screen drawn
    alive = s.ps(f"if (Get-Process -Id {pid} -ErrorAction SilentlyContinue) {{ 'alive' }}")
    s.check("alive" in alive, f"{program} runs in its terminal")
    s.note(f"{program}: in {w['caption']!r} at {w['frame']}")
    return {"pid": pid, **w}


def smoke(s):
    server_home, ana = s.home("server"), s.home("ana")
    ana_settings = rf"{ana.folder}\.config\comms-chat-team\comms-chat-teamd.json"
    server_settings = rf"{server_home.folder}\.config\comms-chat-team-server.json"
    server = ["--config", server_settings]
    gui = None

    def has_text(text):
        return any(text in t for t in gui.texts())

    with s.step("server: init makes the org and ana; it serves", critical=True):
        s.write_file(server_settings, json.dumps({"listen": [SERVER], "mcp": "off"}))
        s.write_file(ana_settings, json.dumps({"server": SERVER, "webClients": "ws://127.0.0.1:7481/clients",
                                               "wui": {"listen": "127.0.0.1:7482"}}, indent=2))
        token = token_in(s.run("comms-chat-team-server", server + ["init", "--org", "Acme", "--handle", "ana", "--name", "Ana"],
                               home=server_home))
        s.program("server", "comms-chat-team-server", server + ["serve"], home=server_home)
        s.wait_port(7480, timeout=30)
    with s.step("ana's client daemon: setup with her token, then serve", critical=True):
        s.run("comms-chat-teamd", ["--config", ana_settings, "setup", "--server", SERVER, "--token", token], home=ana)
        del token
        s.program("teamd", "comms-chat-teamd", ["--config", ana_settings, "serve"], home=ana)
        s.wait_port(7481, timeout=30)

    with s.step("GUI: ana's window opens on the org", critical=True, timeout=90):
        gui = s.gui("gui", "comms-chat-team-gui", ["--config", ana_settings], home=ana)
        s.wait("the org", lambda: has_text("Welcome to Acme"), timeout=30, seen=lambda: gui.texts()[:30])
        gui.dump("first")
    with s.step("GUI: its window fits the screen"):
        gui.shot("main")
    with s.step("GUI: Ctrl+N makes #general", critical=True, timeout=60):
        gui.key("n", mods=["ctrl"])
        s.wait("the channel name field focused", lambda: gui.find("Channel name") and "focused" in gui.find("Channel name")[0]["states"],
               timeout=10, seen=lambda: gui.find("Channel name"))
        gui.type("general")
        s.wait("the name typed", lambda: has_text("general"), timeout=5)
        gui.key("Return")
        s.wait("#general open", lambda: has_text("# general"), timeout=10, seen=lambda: gui.texts()[-25:])

    def question():
        """The question's Cancel and Leave, where drawn."""
        return ([n for n in gui.find("Cancel", "button") if n["box"][2] > 0],
                [n for n in gui.find("Leave", "button") if n["box"][2] > 0])

    def ask():
        """About's Leave channel; once "Leave #general?" shows with Cancel
        focused, the popover's window."""
        if not gui.find("Leave channel", "button"):
            gui.key("i", mods=["ctrl"])
        gui.act(s.wait("Leave channel", lambda: [n for n in gui.find("Leave channel", "button") if n["box"][2] > 0], timeout=10,
                       seen=lambda: gui.texts()[-30:])[0])
        s.wait("the question", lambda: gui.find("Leave #general?") and all(question()), timeout=10, seen=lambda: gui.texts()[-12:])
        popover = s.wait("the popover's window", lambda: [w for w in gui.windows() if w["id"] != gui.window()["id"]], timeout=10,
                         seen=lambda: [w["caption"] for w in gui.windows()])[0]
        # UI Automation's focused element is Cancel itself (goframework R365, Window.AccessibleFocus)
        s.wait("Cancel focused (UI Automation)", lambda: "focused" in question()[0][0]["states"], timeout=5,
               seen=lambda: (gui.focused(), [n["states"] for n in question()[0]]))
        focused = gui.focused()
        s.check(focused.get("name") == "Cancel", "UI Automation's focused element is not Cancel", focused)
        time.sleep(0.5)  # the frame drawn
        return popover

    def ring(default, other, w):
        """The Tab-diff of the question's focus ring, in the pixels: the
        screen grabbed, Tab, grabbed again; default's and other's pixels
        must both change (the ring drawn; UI Automation's focus is ask's)."""
        gui.focus(w)
        time.sleep(0.5)
        s.agent.ask({"op": "grab", "key": "before"})
        s.key("Tab")
        time.sleep(0.6)
        s.agent.ask({"op": "grab", "key": "after"})
        for key in ("before", "after"):
            s.agent.ask({"op": "save", "key": key, "path": rf"{s.win}\out\gui-ring-{key}.png", "box": w["frame"]})

        def changed(node):
            x, y, width, height = node["screen"]
            return s.agent.ask({"op": "changed", "a": "before", "b": "after", "box": [x - 2, y - 2, width + 4, height + 4]})["changed"]
        shown = {default["name"]: changed(default), other["name"]: changed(other)}
        s.note(f"gui: the question's focus, pixels changed {shown}")
        s.check(min(shown.values()) > 20, "Cancel showed its focus as the question opened, Leave when Tab took it", shown)

    def kept(how):
        s.wait("the question gone", lambda: not gui.find("Leave #general?"), timeout=10, seen=lambda: gui.texts()[-8:])
        time.sleep(1)
        s.check(gui.find("Leave channel", "button") and has_text("# general"), f"{how}: ana still in #general", gui.texts()[-30:])

    with s.step("GUI: About's Leave channel asks beside it, Cancel focused; Return keeps her in", timeout=90):
        w = ask()
        gui.shot("leave-asked", window="all")
        s.shot("gui-leave-asked-screen")
        gui.key("Return", window=w)
        kept("Return")
    with s.step("GUI: Leave channel again: Cancel shows its focus as the question opens (the Tab-diff: its pixels change when "
                "Tab takes the focus to Leave, and Leave's then); Escape keeps her in", timeout=90):
        w = ask()
        cancel, leave = question()
        ring(cancel[0], leave[0], w)
        gui.key("Escape", window=w)
        kept("Escape")

    with s.step("GUI: Ctrl+U's file chooser (Attach a file) opens on the window as its overlay, no window of its own (R370: none to frame)", timeout=60):
        windows = len(gui.windows())
        gui.key("u", mods=["ctrl"])
        s.wait("the chooser", lambda: chooser_shown(gui), timeout=10, seen=lambda: gui.texts()[-20:])
        s.check(len(gui.windows()) == windows, "the chooser opened a window of its own", [w["caption"] for w in gui.windows()])
        gui.shot("attach-chooser", window="all")
        gui.key("Escape")
        s.wait("closed", lambda: not chooser_shown(gui), timeout=10, seen=lambda: gui.texts()[-20:])

    with s.step("TUI: the terminal UI opens in Windows' terminal (Windows Terminal, the default)", timeout=90):
        tui = terminal(s, "comms-chat-team-tui", ana, ["--config", ana_settings])
        s.shot("tui-main", box=tui["frame"])

    with s.step("web: ana's page opens in Edge, #general listed", timeout=180):
        s.program("wui", "comms-chat-team-wui", ["--config", ana_settings], home=ana)
        s.wait_port(7482, timeout=30)
        dom = s.page(PAGE, "wui-main")
        s.check("general" in dom, "the page lists #general", dom[-600:])
