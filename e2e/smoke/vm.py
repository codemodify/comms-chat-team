"""comms-chat-team's smoke in the desktop VM, run by goframework's
tools/pretry.py (its docstring says what `s` gives): a team server on the
loopback interface, its org made with init and bob added with user add
and a password; ana's client daemon set up with her token (handed from
init's output straight to setup, never printed or kept in a log), bob's
with none, so that he signs in with his password in the terminal UI.
Each has a home and a client daemon of their own. ana uses the desktop
UI and her web page, bob his terminal UI and his web page; what one does
is checked where the other reads it. Every GUI picture checks the window
fits the screen and keeps its first size.

    python3 ~/go/src/goframework.io/tools/pretry.py comms-chat-team
"""

import json
import os
import subprocess
import time

SERVER = "ws://127.0.0.1:7480/clients"
ANA_PAGE, BOB_PAGE = "http://127.0.0.1:7482/", "http://127.0.0.1:7492/"
PASSWORD = "a smoke test's password"


def chooser_shown(gui):
    """The file chooser's card: its Open and Cancel buttons (the composer's
    own "Attach a file (Ctrl+U)" button is always there, so not its title)."""
    return bool([n for n in gui.find("Open", "button") if n["box"][2] > 0] and [n for n in gui.find("Cancel", "button") if n["box"][2] > 0])


def settings(home, web_clients, wui):
    """The client side's settings (comms-chat-teamd.json), which the daemon
    and the three UIs read: the server, the UIs' socket, the web UI's
    places. setup adds the token to it."""
    path = home.folder / ".config" / "comms-chat-team" / "comms-chat-teamd.json"
    path.parent.mkdir(parents=True, exist_ok=True)
    runtime = home.runtime or None
    listen = []
    if runtime:
        listen = ["unix://" + str(runtime / "comms-chat-team" / "client.sock")]
    data = {"server": SERVER, "webClients": web_clients, "wui": {"listen": wui}}
    if listen:
        data["listen"] = listen
    path.write_text(json.dumps(data, indent=2))
    path.chmod(0o600)
    return str(path)


def token_in(output):
    for line in output.splitlines():
        if "(shown once): " in line:
            return line.split("(shown once): ", 1)[1].strip()
    raise AssertionError("no token in the output (withheld)")


def has_text(gui, text):
    return any(text in t for t in gui.texts())


def click_node(gui, name, exact=True, role=None):
    """A click in the middle of the object named name, where the window draws it."""
    found = gui.find(name, role, exact)
    if not found:
        raise AssertionError(f"no {name!r} in the window")
    x, y, w, h = found[0]["box"]
    gui.click(x + w // 2, y + h // 2)


def composer(s, gui):
    """The composer focused, as it is after a dialog: else a click on it."""
    found = s.wait("the composer", lambda: gui.find("Message"), timeout=8)
    if "focused" not in found[0]["states"]:
        click_node(gui, "Message")
        s.wait("the composer focused", lambda: "focused" in gui.find("Message")[0]["states"], timeout=5,
               seen=lambda: gui.find("Message"))


def typed(s, gui, text, shows=None):
    """Types text, and waits until the window shows it (the field's value, or
    what shows says): the text comes by the input method, and a key pressed
    straight after can reach the window before it."""
    gui.type(text)
    s.wait(f"{text!r} in the window", lambda: has_text(gui, shows or text), timeout=5)


def send(gui):
    """Shift+Enter sends from the desktop UI's composer; Enter is a new line (the owner, 2026-11-15)."""
    gui.key("Return", mods=["shift"])


def shoot(s, gui, name, **options):
    """gui.shot, but a window larger than the screen fails only the step
    that checks the first window ("the first window fits the screen"):
    after it the same fault is a note, so each later step fails for what
    it does."""
    try:
        gui.shot(name, **options)
    except AssertionError as error:
        if "larger than the" not in str(error):
            raise
        s.note(f"{name}: {error}")


def tui_click(tui, text=None, row=None, column=None, until=None, s=None):
    """A click on the terminal UI: on the middle of the first text on its
    screen, or on the cell at row and column. The rows are the view's
    text's (counted while the status bar is the last of them), the columns
    its widest row's (the topics' pane's border reaches the last column), a
    cell whole pixels of the view's box; an emoji takes two."""
    import unicodedata
    views = [n for n in tui.tree() if n.get("text") and "\n" in n["text"]]
    view = max(views, key=lambda n: len(n["text"]))
    lines = view["text"].split("\n")
    width = lambda t: sum(2 if unicodedata.east_asian_width(c) in "WF" else 0 if unicodedata.combining(c) or c == "\ufe0f" else 1 for c in t)
    if text is not None:
        row = next(i for i, line in enumerate(lines) if text in line)
        column = width(lines[row][:lines[row].index(text)]) + width(text) // 2
    x, y, w, h = view["box"]
    columns = max(width(line) for line in lines)
    # the view's text leaves out blank rows at its foot: the rows are
    # counted while the status bar ("● online") is the last of them
    if "● online" in lines[-1]:
        tui.rows = len(lines)
    rows = max(getattr(tui, "rows", 0), len(lines))
    # the terminal draws whole pixels a cell and leaves what is over at the
    # right and the foot (seen: 1336x645 for 133 columns and 30 rows of
    # 10x21 pixels)
    cw, ch = w // columns, h // rows
    tui.click(int(x + column * cw + cw // 2), int(y + row * ch + ch // 2))
    if until is not None:
        s.wait(f"the click on {text or (row, column)!r} taken", until, timeout=5,
               seen=lambda: f"view {x},{y} {w}x{h}, {columns} columns, {rows} rows, cell {row},{column} of {cw}x{ch} pixels")


def page_message(page, text):
    return f"[...document.querySelectorAll('.message')].find(m => m.innerText.includes({json.dumps(text)}))"


def page_open(page, name):
    page.wait(f"{name!r} in the list", f"[...document.querySelectorAll('.channel')].some(b => b.textContent.includes({json.dumps(name)}))")
    page.eval(f"[...document.querySelectorAll('.channel')].find(b => b.textContent.includes({json.dumps(name)})).click(); true")
    page.wait(f"{name!r} open", f"document.querySelector('.header h1')?.textContent.includes({json.dumps(name)})")


def page_write(page, text, field="composer"):
    """Types text in the page's composer (or the field named) and sends it
    with Shift+Enter, as the desktop UI does (Enter makes a new line)."""
    page.eval(f"document.getElementById({json.dumps(field)}).focus(); true")
    page.send("Input.insertText", {"text": text})
    page.key("Enter", modifiers=8)


def page_shown(element):
    """A page element (a JS expression) is in the page and shown."""
    return f"(() => {{ const e = {element}; return !!e && !e.hidden && e.offsetParent !== null; }})()"


def smoke(s):
    server_home, ana, bob = s.home("server", runtime=True), s.home("ana"), s.home("bob", runtime=True)
    gui = tui = ana_page = bob_page = None
    # ana's runtime is the session's, which the desktop UI is given whatever
    # its home says: her daemon's socket and token are there
    ana_settings = settings(ana, "ws://127.0.0.1:7481/clients", "127.0.0.1:7482")
    bob_settings = settings(bob, "ws://127.0.0.1:7491/clients", "127.0.0.1:7492")
    server_settings = server_home.folder / ".config" / "comms-chat-team-server.json"
    server_settings.parent.mkdir(parents=True, exist_ok=True)
    server_settings.write_text(json.dumps({"listen": [SERVER], "mcp": "off"}))
    server = ["--config", str(server_settings)]

    with s.step("server: init makes the org and ana, user add bob, user password his; it serves", critical=True):
        ana_token = token_in(s.run("comms-chat-team-server", server + ["init", "--org", "Acme", "--handle", "ana", "--name", "Ana"], home=server_home))
        token_in(s.run("comms-chat-team-server", server + ["user", "add", "--handle", "bob", "--name", "Bob"], home=server_home))
        s.run("comms-chat-team-server", server + ["user", "password", "--handle", "bob"], home=server_home, stdin=PASSWORD + "\n")
        # ana's too: deleting a channel asks it again
        s.run("comms-chat-team-server", server + ["user", "password", "--handle", "ana"], home=server_home, stdin=PASSWORD + "\n")
        s.program("server", "comms-chat-team-server", server + ["serve"], home=server_home)
        s.wait_port(7480)
    with s.step("ana's client daemon: setup with her token, then serve", critical=True):
        s.run("comms-chat-teamd", ["--config", ana_settings, "setup", "--server", SERVER, "--token", ana_token], home=ana)
        del ana_token
        s.program("teamd-ana", "comms-chat-teamd", ["--config", ana_settings, "serve"], home=ana)
        s.wait_port(7481)
    with s.step("bob's client daemon serves, signed out", critical=True):
        s.program("teamd-bob", "comms-chat-teamd", ["--config", bob_settings, "serve"], home=bob)
        s.wait_port(7491)

    with s.step("GUI: ana's window opens on the org, no menu bar, no status bar, no problem strip", critical=True):
        gui = s.gui("gui-ana", "comms-chat-team-gui", ["--config", ana_settings], home=ana)
        s.wait("the org", lambda: has_text(gui, "Welcome to Acme") and gui.find("Your status and account", exact=False), timeout=20,
               seen=lambda: gui.texts()[:30])
        gui.dump("main")
        s.check(not gui.find("Problem"), "a problem strip at the start", [n["name"] for n in gui.find("Problem")])
        s.check(not [n for n in gui.tree() if n["role"] in ("menu bar", "status bar")], "a menu bar or status bar", "")
        s.check(gui.find("Settings (Ctrl+,)") and gui.find("Admin", exact=False), "the gear and Admin in the title bar", gui.texts()[:20])
        s.check(not gui.find("Search"), "a search field before the rail's Search is chosen", [n["role"] for n in gui.find("Search")])
        s.check(gui.find("Direct messages", "button", exact=False) and gui.find("Channels", "button", exact=False) and gui.find("Search (Ctrl+F)"),
                "the rail's three buttons", gui.texts()[:20])
    with s.step("GUI: the first window fits the screen"):
        gui.shot("main")
    with s.step("GUI: Ctrl+N makes #general"):
        gui.key("n", mods=["ctrl"])
        s.wait("the channel name field focused", lambda: gui.find("Channel name") and "focused" in gui.find("Channel name")[0]["states"], timeout=8,
               seen=lambda: gui.find("Channel name"))
        typed(s, gui, "general", "#general")
        gui.key("Return")
        s.wait("#general open", lambda: has_text(gui, "# general"), timeout=10, seen=lambda: gui.texts()[-25:])
        shoot(s, gui, "general")

    with s.step("TUI: bob's terminal opens on the sign-in screen", critical=True):
        tui = s.terminal("tui-bob", ["comms-chat-team-tui", "--config", bob_settings], home=bob)
        s.wait("the sign-in screen", lambda: "Sign in to comms-chat-team" in tui.screen_text(), timeout=15, seen=lambda: tui.screen_text()[:400])
        tui.shot("sign-in-default-size")
    with s.step("TUI: the terminal made as large as the screen, as one does for three panes", critical=True):
        default = tui.first
        tui.resize(1340, 700)  # pretry's (R239): moved to 0,0, its settled size its first from here on
        s.check(tui.first[0] > default[0], "the terminal not larger", f"{default} then {tui.first}")
    with s.step("TUI: bob signs in with his handle and password", critical=True):
        tui.type("bob")
        tui.key("Return")
        tui.type(PASSWORD)
        tui.key("Return")
        s.wait("the org online", lambda: "● online" in tui.screen_text() and "#general" in tui.screen_text(), timeout=15,
               seen=lambda: tui.screen_text()[-600:])
        tui.shot("main")
        views = [n for n in tui.tree() if n.get("text") and "\n" in n["text"]]
        tui.rows = len(max(views, key=lambda n: len(n["text"]))["text"].split("\n"))  # the status bar the last row (tui_click)
    with s.step("TUI: the GUI's keys reach it (Ctrl+K, Ctrl+, Ctrl+I, Ctrl+Shift+J open what they open in the GUI)"):
        missing = []
        for keys, mods, shows in ((["k"], ["ctrl"], "Switch to"), (["comma"], ["ctrl"], "Do not disturb"), (["i"], ["ctrl"], "Files…"),
                                  (["j"], ["ctrl", "shift"], "Browse channels")):
            tui.key(*keys, mods=mods)
            try:
                s.wait(f"{'+'.join(mods + keys)}'s dialog", lambda: shows in tui.screen_text(), timeout=4)
            except AssertionError:
                missing.append("+".join(mods + keys))
            tui.key("Escape")
            s.wait("closed", lambda: not any(w in tui.screen_text() for w in ("Switch to", "Do not disturb", "Files…", "Browse channels")), timeout=4)
        s.check(not missing, "keys that opened nothing", missing)
    with s.step("TUI: bob joins #general (Ctrl+J)"):
        s.wait("not joined", lambda: "You are not in #general" in tui.screen_text(), timeout=10, seen=lambda: tui.screen_text()[-600:])
        tui.key("j", mods=["ctrl"])
        try:
            s.wait("joined", lambda: "You are not in #general" not in tui.screen_text(), timeout=6)
        except AssertionError:
            tui.shot("join-refused")
            # joined by the command line, so the steps after this one test what they do
            s.run("comms-chat-teamd", ["--config", bob_settings, "join", "--channel", "general"], home=bob)
            s.wait("joined from the command line", lambda: "You are not in #general" not in tui.screen_text(), timeout=10)
            raise AssertionError("Ctrl+J did not join #general (joined with comms-chat-teamd join for the steps after)")

    with s.step("GUI: ana writes in #general (Shift+Enter sends), bob's terminal reads it"):
        composer(s, gui)
        typed(s, gui, "hello from ana")
        send(gui)
        s.wait("in bob's terminal", lambda: "hello from ana" in tui.screen_text(), timeout=10, seen=lambda: tui.screen_text()[-600:])
    with s.step("TUI: bob answers, ana's window shows it (a screen reader reads it)"):
        tui.type("hi ana, bob here")
        tui.key("Return", mods=["shift"])  # the GUI's Shift+Enter sends
        s.wait("in ana's window", lambda: has_text(gui, "hi ana, bob here"), timeout=10)
        shoot(s, gui, "answered")
        tui.shot("general")
    with s.step("GUI: ana starts a topic (Ctrl+T: the composer asks its title), its first message opens it in the right panel; bob's terminal lists it"):
        gui.key("t", mods=["ctrl"])
        s.wait("the topic field", lambda: gui.find("Topic") and "focused" in gui.find("Topic")[0]["states"], timeout=8,
               seen=lambda: gui.find("Topic"))
        typed(s, gui, "Release")
        gui.key("Return")  # on to the message
        s.wait("the composer focused", lambda: "focused" in gui.find("Message")[0]["states"], timeout=5)
        typed(s, gui, "the release notes are in")
        send(gui)
        s.wait("the topic open on the right, #general still in the middle", lambda: gui.find("Resolve the topic") and gui.find("Release", exact=True)
               and gui.find("# general", "heading"), timeout=10, seen=lambda: gui.texts()[:40])
        s.wait("in bob's terminal", lambda: "Release" in tui.screen_text(), timeout=10)
        shoot(s, gui, "topic")
        gui.key("Escape")
        s.wait("the panel closed", lambda: not gui.find("Resolve the topic"), timeout=8)

    with s.step("web: bob's page opens, sign-in off, on #general"):
        s.program("wui-bob", "comms-chat-team-wui", ["--config", bob_settings], home=bob)
        s.wait_port(7492)
        bob_page = s.browser().open(BOB_PAGE, 1200, 760, name="wui-bob")
        page_open(bob_page, "general")
        bob_page.wait("ana's message", "document.body.innerText.includes('hello from ana')", timeout=15)
        bob_page.shot("main")
    with s.step("web: bob replies in a thread on ana's message; ana's window counts the reply"):
        bob_page.eval(page_message(bob_page, "hello from ana") + ".querySelector('.tools button[title=\"Reply in thread\"]').click(); true")
        bob_page.wait("the thread in the panel on the right", page_shown("document.getElementById('panel')") + " && document.getElementById('panel-title').textContent === 'Thread'")
        page_write(bob_page, "a reply in the thread", field="thread-composer")
        bob_page.wait("the reply in the thread", "document.getElementById('thread-messages').innerText.includes('a reply in the thread')")
        bob_page.shot("thread")
        bob_page.key("Escape")
        bob_page.wait("the panel closed", "!" + page_shown("document.getElementById('panel')"))
        s.wait("the count under the message in ana's window", lambda: has_text(gui, "1 reply"), timeout=10, seen=lambda: gui.texts()[:40])
    with s.step("web: bob reacts 👍 to ana's message; ana's window shows it"):
        bob_page.wait("ana's message", page_message(bob_page, "hello from ana") + " !== undefined")
        bob_page.eval(page_message(bob_page, "hello from ana") + ".querySelector('.tools button[title=\"React with 👍\"]').click(); true")
        bob_page.wait("the chip", "document.querySelector('.chip.mine')?.textContent === '👍 1'")
        s.wait("the reaction in ana's window", lambda: has_text(gui, "👍"), timeout=10, seen=lambda: gui.texts()[:40])
        shoot(s, gui, "reacted")

    with s.step("GUI: a click on ana's message opens its thread on the right, half the width; dragging the divider resizes it"):
        s.wait("ana's message", lambda: gui.find("hello from ana", "list item", exact=False), timeout=8)
        found = gui.find("hello from ana", "list item", exact=False)[0]
        x, y, w, h = found["box"]
        gui.click(x + 120, y + 12)
        s.wait("the thread on the right", lambda: gui.find("Thread", exact=True) and gui.find("Reply"), timeout=8, seen=lambda: gui.texts()[:40])
        width = gui.size()[0]
        title_x = gui.find("Thread", exact=True)[0]["box"][0]
        sidebar_end = min(n["box"][0] for n in gui.find("Divider") if n["box"][0] > 100)  # the sidebar's divider (the caption has one at the edge)
        s.check(abs(title_x - (sidebar_end + width) / 2) < 60, "the panel at half the conversation's width", (title_x, sidebar_end, width))
        shoot(s, gui, "thread-half")
        dividers = sorted(gui.find("Divider"), key=lambda n: n["box"][0])
        dx, dy, dw, dh = dividers[-1]["box"]
        cx, cy = gui.window()["client"][:2]
        pointer = s.pointer()
        pointer.move(cx + dx + dw // 2, cy + dy + dh // 2)
        time.sleep(0.2)
        pointer.button(True, "left")
        for step in range(1, 7):
            pointer.move(cx + dx + dw // 2 - 25 * step, cy + dy + dh // 2)
            time.sleep(0.05)
        pointer.button(False, "left")
        s.wait("wider", lambda: gui.find("Thread", exact=True)[0]["box"][0] < title_x - 60, timeout=5,
               seen=lambda: gui.find("Thread", exact=True)[0]["box"])
        shoot(s, gui, "thread-resized")
        gui.key("Escape")
        s.wait("closed", lambda: not gui.find("Reply"), timeout=8)
    with s.step("GUI: ana edits her last message (Up in the empty composer); bob's page shows it edited"):
        composer(s, gui)
        typed(s, gui, "a message to edit")
        send(gui)
        bob_page.wait("the message", "document.body.innerText.includes('a message to edit')")
        composer(s, gui)
        gui.key("Up")
        s.wait("the editor over the message", lambda: gui.find("Edit message"), timeout=8)
        shoot(s, gui, "editing")
        gui.key("a", mods=["ctrl"])
        typed(s, gui, "a message, edited")
        send(gui)
        bob_page.wait("the edit", page_message(bob_page, "a message, edited") + "?.innerText.includes('(edited)') === true")
    with s.step("web: ana's page opens, sign-in off; she deletes the edited message; bob's page and her window show it gone"):
        s.program("wui-ana", "comms-chat-team-wui", ["--config", ana_settings], home=ana)
        s.wait_port(7482)
        ana_page = s.browser().open(ANA_PAGE, 1200, 760, name="wui-ana")
        page_open(ana_page, "general")
        ana_page.wait("the message", page_message(ana_page, "a message, edited") + " !== undefined", timeout=15)
        ana_page.shot("main")
        ana_page.eval(page_message(ana_page, "a message, edited") + ".querySelector('.tools button[title=\"Delete\"]').click(); true")
        ana_page.wait("asked beside it, the focus on Cancel (R211), the action accented", "document.querySelector('.popover.confirm') !== null && "
                      "document.activeElement?.textContent === 'Cancel' && document.activeElement.closest('.popover.confirm') !== null && "
                      "document.querySelector('.popover.confirm .buttons button:last-child').classList.contains('primary')")
        ana_page.eval("document.querySelector('.popover.confirm .buttons button:last-child').click(); true")
        bob_page.wait("gone, no tombstone (the desktop UI's rule)", "!document.body.innerText.includes('a message, edited') && !document.body.innerText.includes('(deleted)')")
        s.wait("gone from ana's window, no placeholder", lambda: not has_text(gui, "a message, edited") and not has_text(gui, "This message was deleted"),
               timeout=10, seen=lambda: gui.texts()[:40])
    with s.step("web: ana attaches a file in #general; bob's terminal shows it"):
        note = ana.folder / "notes.txt"
        note.write_text("meeting notes\n")
        ana_page.send("DOM.enable")
        root = ana_page.send("DOM.getDocument", {})["root"]["nodeId"]
        node = ana_page.send("DOM.querySelector", {"nodeId": root, "selector": "#attach"})["nodeId"]
        ana_page.send("DOM.setFileInputFiles", {"nodeId": node, "files": [str(note)]})
        ana_page.wait("the pending file", "document.querySelector('#pending .file')?.textContent.includes('notes.txt')", timeout=10)
        page_write(ana_page, "the notes")
        s.wait("in bob's terminal", lambda: "📎 notes.txt" in tui.screen_text(), timeout=10, seen=lambda: tui.screen_text()[-600:])
        ana_page.shot("file")
        tui.shot("file")

    with s.step("GUI: ana opens a direct message to bob (Ctrl+O); bob's terminal is told"):
        gui.key("o", mods=["ctrl"])
        s.wait("the people field", lambda: gui.find("People"), timeout=8)
        typed(s, gui, "@bob")
        gui.key("Return")  # a token
        shoot(s, gui, "new-message")
        gui.key("Return")  # nothing pending: Open
        s.wait("the conversation", lambda: gui.find("Bob", "heading", exact=False), timeout=10, seen=lambda: gui.texts()[:30])
        composer(s, gui)
        typed(s, gui, "are you around?")
        send(gui)
        s.wait("bob told", lambda: "are you around?" in tui.screen_text() and "@1" in tui.screen_text(), timeout=10,  # the rail's count
               seen=lambda: tui.screen_text()[-600:])
        shoot(s, gui, "direct")
        tui.shot("direct")
    with s.step("GUI: Search (Ctrl+F, the rail's search pane) shows the topic's message in the conversation's place; Escape goes back"):
        gui.key("f", mods=["ctrl"])
        s.wait("the search field focused", lambda: gui.find("Search") and "focused" in gui.find("Search")[0]["states"], timeout=8,
               seen=lambda: gui.find("Search"))
        typed(s, gui, "release")
        gui.key("Return")
        s.wait("one found", lambda: has_text(gui, "1 found."), timeout=10, seen=lambda: gui.texts()[:40])
        gui.dump("search")
        shoot(s, gui, "search")
        gui.key("Escape")
        s.wait("back in the conversation", lambda: not has_text(gui, "1 found."), timeout=8, seen=lambda: gui.texts()[:30])
        gui.press("Channels", "button", exact=False)  # the rail back on the channels
    with s.step("TUI: Alt+Down opens the direct conversation, Alt+Up goes back to #general"):
        tui.key("Down", mods=["alt"])
        s.wait("the direct conversation", lambda: "Message ana" in tui.screen_text(), timeout=6, seen=lambda: tui.screen_text()[-400:])
        tui.key("Up", mods=["alt"])
        s.wait("#general", lambda: "Message #general" in tui.screen_text(), timeout=6, seen=lambda: tui.screen_text()[-400:])
    with s.step("TUI: bob mentions ana in #general while she reads her direct conversation: her window marks it, her page counts it"):
        s.wait("ana in the direct conversation", lambda: gui.find("Bob", "heading", exact=False), timeout=8, seen=lambda: gui.texts()[:20])
        page_open(ana_page, "Bob")
        tui.type("@ana the build is green")
        tui.key("Return", mods=["shift"])
        s.wait("the mention in ana's list", lambda: has_text(gui, "# general, @1"), timeout=10,
               seen=lambda: [n["name"] for n in gui.tree() if n["role"] == "list item"][:8])
        ana_page.wait("the page's title counts it", "document.title.startsWith('(1)')", timeout=10)
        ana_page.wait("the page's mention badge", "[...document.querySelectorAll('.channel')].some(b => b.textContent.includes('general') && b.querySelector('.badge.mention')?.textContent === '@1')")
        shoot(s, gui, "mentioned")
        ana_page.shot("mentioned")
    with s.step("GUI: ana's avatar in the title bar › Until I turn it off (do not disturb); bob's terminal sees ana busy"):
        gui.press("Your status and account", exact=False)
        s.wait("the lengths", lambda: gui.find("Until I turn it off"), timeout=8, seen=lambda: gui.texts()[:30])
        gui.dump("dnd")
        shoot(s, gui, "dnd")
        gui.press("Until I turn it off")
        s.wait("ana's card", lambda: gui.find("Do not disturb", exact=False) and any("Do not disturb" in n["name"] for n in gui.find("Your status and account", exact=False)),
               timeout=10, seen=lambda: [n["name"] for n in gui.find("Your status and account", exact=False)])
        tui_click(tui, row=0, column=2)  # the rail's direct messages, where ana's presence shows
        s.wait("ana busy in bob's terminal", lambda: "DIRECT MESSAGES" in tui.screen_text() and "⊘" in tui.screen_text(), timeout=10, seen=lambda: tui.screen_text()[-600:])
        tui.shot("ana-busy")
        tui_click(tui, row=1, column=2)  # the channels again
        s.wait("the channels", lambda: "CHANNELS" in tui.screen_text(), timeout=8)
    with s.step("GUI: the details panel: Ctrl+I opens About, the header's members button its members; Escape closes it"):
        gui.press("general", "list item", exact=False)
        s.wait("#general", lambda: gui.find("# general", "heading"), timeout=8)
        gui.key("i", mods=["ctrl"])
        s.wait("About", lambda: gui.find("About", exact=True) and gui.find("Notifications"), timeout=8, seen=lambda: gui.texts()[:40])
        s.check(not gui.find("Delete channel…"), "Delete channel offered on #general (the server refuses it)", "")
        shoot(s, gui, "about")
        gui.press("Members", exact=False, role="button")
        s.wait("the members", lambda: gui.find("Find a member"), timeout=8, seen=lambda: gui.texts()[:40])
        shoot(s, gui, "members")
        gui.key("Escape")
        s.wait("closed", lambda: not gui.find("Find a member"), timeout=8)
    with s.step("GUI: Browse channels (explore, Ctrl+Shift+J) lists #general joined; Escape goes back"):
        gui.key("j", mods=["ctrl", "shift"])
        s.wait("Browse", lambda: gui.find("Browse channels", "heading") and gui.find("Find a channel"), timeout=8, seen=lambda: gui.texts()[:40])
        shoot(s, gui, "browse")
        gui.key("Escape")
        s.wait("back", lambda: not gui.find("Browse channels", "heading"), timeout=8)
    with s.step("GUI: Ctrl+K finds the direct conversation and opens it"):
        gui.key("k", mods=["ctrl"])
        s.wait("the palette", lambda: gui.find("Commands", exact=False) or gui.find("Jump to a channel or a person", exact=False), timeout=8,
               seen=lambda: gui.texts()[:30])
        gui.type("bob")
        s.wait("Bob found", lambda: has_text(gui, "Bob"), timeout=5)
        shoot(s, gui, "palette")
        gui.key("Return")
        s.wait("the direct conversation", lambda: gui.find("Bob", "heading", exact=False), timeout=8, seen=lambda: gui.texts()[:20])
    with s.step("GUI: the rail: Direct messages, Search with the recent searches, Channels; no direct message in the channels pane"):
        gui.press("Direct messages", "button", exact=False)
        s.wait("the direct messages alone", lambda: gui.find("Bob, ", "list item", exact=False) and not gui.find("# general", "list item", exact=False),
               timeout=8, seen=lambda: [n["name"] for n in gui.tree() if n["role"] == "list item"][:12])
        shoot(s, gui, "rail-direct")
        gui.press("Search (Ctrl+F)")
        s.wait("the search pane, release among the recent", lambda: gui.find("Search") and gui.find("release", "list item"), timeout=8,
               seen=lambda: [n["name"] for n in gui.tree() if n["role"] == "list item"][:12])
        shoot(s, gui, "rail-search")
        gui.press("Channels", "button", exact=False)
        s.wait("the channels alone", lambda: gui.find("# general", "list item", exact=False) and not gui.find("Bob, ", "list item", exact=False),
               timeout=8, seen=lambda: [n["name"] for n in gui.tree() if n["role"] == "list item"][:12])
    with s.step("GUI: Admin (the title bar's shield) is a full page with Back to chat"):
        gui.press("Admin", exact=False, role="button")
        s.wait("Admin", lambda: gui.find("Back to chat") and gui.find("Roles", exact=False), timeout=8, seen=lambda: gui.texts()[:30])
        shoot(s, gui, "admin")
        gui.key("Escape")
        s.wait("back to chat", lambda: not gui.find("Back to chat"), timeout=8)
    with s.step("GUI: Move to topic… turns ana's message and bob's thread into a topic of a new channel, open on the right"):
        gui.press("general", "list item", exact=False)
        s.wait("#general", lambda: gui.find("# general", "heading"), timeout=8)
        s.wait("ana's message read", lambda: gui.find("hello from ana", "list item", exact=False), timeout=8, seen=lambda: gui.texts()[:30])
        click_node(gui, "hello from ana", exact=False, role="list item")
        s.wait("the hover bar", lambda: gui.find("Move to topic", exact=False), timeout=8, seen=lambda: gui.texts()[:40])
        gui.press("Move to topic", exact=False)
        s.wait("the dialog, the title proposed", lambda: gui.find("Topic title") and gui.find("New channel"), timeout=8, seen=lambda: gui.texts()[-20:])
        click_node(gui, "New channel")
        typed(s, gui, "release-notes")
        shoot(s, gui, "move")
        gui.key("Return")
        s.wait("moved: #release-notes, the topic on the right with bob's reply",
               lambda: gui.find("# release-notes", "heading") and gui.find("hello from ana", exact=True) and has_text(gui, "a reply in the thread"),
               timeout=10, seen=lambda: gui.texts()[:40])
        shoot(s, gui, "moved")
    with s.step("GUI: the topic deleted from its panel (asked beside it), then #release-notes from its About (its name typed back, the password asked again)"):
        gui.press("Delete the topic…")
        s.wait("asked", lambda: gui.find("Delete", "button", exact=True), timeout=8, seen=lambda: gui.texts()[-15:])
        # R211: Cancel is the default, the focus on it as the question opens;
        # R346: its focus ring drawn (the picture shows it)
        s.wait("the focus on Cancel", lambda: any("focused" in n["states"] for n in gui.find("Cancel", "button", exact=True)), timeout=5,
               seen=lambda: [(n["name"], n["states"]) for n in gui.find("Cancel", "button", exact=True) + gui.find("Delete", "button", exact=True)])
        s.check(not any("focused" in n["states"] for n in gui.find("Delete", "button", exact=True)), "the focus on Delete as the question opens", "")
        shoot(s, gui, "delete-topic")
        # the popover may hang past the window (a popup of its own): the whole screen, for Cancel's ring (R346)
        s.session.shot().write_png(s.out / "gui-ana-delete-topic-screen.png")
        gui.press("Delete", "button", exact=True)
        s.wait("the topic gone", lambda: not gui.find("Delete the topic…") and not gui.find("hello from ana", exact=True), timeout=10,
               seen=lambda: gui.texts()[:30])
        gui.key("i", mods=["ctrl"])
        gui.press("Delete channel…")
        s.wait("the name asked", lambda: gui.find("Type the channel's name to confirm"), timeout=8)
        click_node(gui, "Type the channel's name to confirm")
        typed(s, gui, "release-notes")
        shoot(s, gui, "delete-channel")
        gui.key("Return")
        s.wait("the password asked", lambda: gui.find("Your password"), timeout=8, seen=lambda: gui.texts()[-15:])
        gui.type(PASSWORD)
        # a secret field shows its mask: one bullet a character, all of them come
        s.wait("the password typed", lambda: len((gui.find("Your password") or [{}])[0].get("text") or "") >= len(PASSWORD), timeout=5,
               seen=lambda: gui.find("Your password"))
        gui.key("Return")
        s.wait("#release-notes gone, #general open", lambda: not gui.find("# release-notes", "list item", exact=False) and gui.find("# general", "heading"),
               timeout=10, seen=lambda: gui.texts()[:30])
    with s.step("GUI: Settings (the gear) › Appearance lists the themes, Breeze light chosen and in view, within the screen"):
        gui.press("Settings (Ctrl+,)")
        s.wait("Settings", lambda: gui.find("Sign-in and security", exact=False), timeout=8, seen=lambda: gui.texts()[:30])
        shoot(s, gui, "settings")
        gui.press("Appearance", "list item", exact=False)
        s.wait("the themes, Breeze light (Plasma 6) the one chosen",
               lambda: any(n["role"] == "table row" and n["name"].startswith("Breeze (Plasma 6),") and "selected" in n["states"] for n in gui.tree()),
               timeout=10, seen=lambda: [n["name"] for n in gui.tree() if "selected" in n["states"]])
        gui.dump("appearance")

        def chosen_in_view():
            # R253: the chosen row inside the table's box, not scrolled out of sight
            tree = gui.tree()
            rows = [n for n in tree if n["role"] == "table row" and "selected" in n["states"]]
            tables = [n for n in tree if n["role"] == "table" and n["box"][3] > 0]
            if not rows or not tables:
                return False
            r = rows[0]["box"]
            return any(t["box"][1] <= r[1] and r[1] + r[3] <= t["box"][1] + t["box"][3] and r[3] > 0 for t in tables)
        s.wait("Breeze (the row chosen) in view (R253)", chosen_in_view, timeout=5,
               seen=lambda: [(n["role"], n["box"]) for n in gui.tree() if n["role"] == "table" or (n["role"] == "table row" and "selected" in n["states"])])
        shoot(s, gui, "appearance", window="all")
        gui.key("Escape")

    with s.step("GUI: Ctrl+U's file chooser (Attach a file) opens on the window as its overlay, no window of its own at this size (R370: none to frame)"):
        composer(s, gui)
        windows = len(gui.windows())
        gui.key("u", mods=["ctrl"])
        s.wait("the chooser", lambda: chooser_shown(gui), timeout=8, seen=lambda: gui.texts()[-20:])
        s.check(len(gui.windows()) == windows, "the chooser opened a window of its own", [w.get("name") for w in gui.windows()])
        shoot(s, gui, "attach-chooser", window="all")
        gui.key("Escape")
        s.wait("closed", lambda: not chooser_shown(gui), timeout=8, seen=lambda: gui.texts()[-20:])

    # The web UI as the desktop UI the owner signed off (2026-11-16): the
    # rail, the right panel, Settings, the avatar's popover; Move to topic,
    # a topic and a channel deleted from the page.
    with s.step("web: bob's page has the desktop UI's rail: Search (its results, the recent searches), Direct messages, Channels"):
        bob_page.wait("the page fills the window (the panes to its foot)", "Math.abs(document.querySelector('.body').getBoundingClientRect().bottom - innerHeight) < 2")
        bob_page.click("#rail-search")
        bob_page.wait("the search pane", page_shown("document.getElementById('search-field')"))
        bob_page.eval("document.getElementById('search-field').focus(); true")
        bob_page.send("Input.insertText", {"text": "bob here"})
        bob_page.key("Enter")
        bob_page.wait("results in the conversation's place", "document.querySelectorAll('#results-list .hit').length > 0", timeout=10)
        bob_page.wait("kept among the recent searches", "[...document.querySelectorAll('#recent-searches .recent-search')].some(b => b.textContent.includes('bob here'))")
        bob_page.shot("search")
        bob_page.key("Escape")
        bob_page.wait("back to the conversation", "!" + page_shown("document.getElementById('results')"))
        bob_page.click("#rail-direct")
        bob_page.wait("the direct messages", page_shown("document.querySelector('#directs .channel')"))
        bob_page.click("#rail-channels")
        bob_page.wait("the channels, no direct message among them", page_shown("document.querySelector('#channels .channel')") +
                      " && !document.querySelector('#channels').innerText.includes('ana')")
        page_open(bob_page, "general")
    with s.step("web: bob's header opens About and Members in the right panel; Settings (Ctrl+,) has the seven sections; the avatar's popover has do not disturb"):
        bob_page.click("#header-about")
        bob_page.wait("About on the right", page_shown("document.getElementById('page-about')") + " && document.getElementById('panel-title').textContent === 'About'")
        bob_page.shot("about")
        bob_page.click("#header-members")
        bob_page.wait("the members", "document.querySelectorAll('#page-members .person').length >= 2")
        bob_page.key("Escape")
        bob_page.wait("the panel closed", "!" + page_shown("document.getElementById('panel')"))
        bob_page.key(",", modifiers=2, code="Comma")
        bob_page.wait("Settings", "document.querySelectorAll('#settings-dialog[open] #settings-nav button[data-settings]').length === 7")
        bob_page.eval("document.querySelector('#settings-dialog').close(); true")  # no shot with a modal open (desk's Chromium hangs)
        bob_page.click("#composer-emoji")
        bob_page.wait("the emoji picker with goframework's table (its groups, Recently used first)",
                      "[...document.querySelectorAll('#emoji-picker .emoji-group')].map(g => g.textContent).join('|').startsWith('Recently used|Smileys & Emotion')", timeout=10)
        bob_page.key("Escape")
        bob_page.wait("the picker closed", "document.getElementById('emoji-picker') === null")
        bob_page.click("#account")
        bob_page.wait("the popover", "document.querySelectorAll('#me-popover [data-dnd]').length === 4 && document.getElementById('me-security') !== null")
        bob_page.shot("me")
        bob_page.key("Escape")
        bob_page.wait("closed", "document.getElementById('me-popover') === null")
    with s.step("web: bob's page selects a message with Up/Down (its hover bar shown), Ctrl+Shift+Y reacts 👍 to it and takes it back; Browse has one Join/Open; Settings › Appearance Dark, then Light; Notifications' Let this browser show notifications"):
        page_open(bob_page, "general")
        bob_page.eval("document.getElementById('messages').focus(); true")
        bob_page.key("ArrowUp")
        bob_page.wait("the newest selected, its bar shown", "(() => { const m = document.querySelector('#messages .message.selected'); return !!m && getComputedStyle(m.querySelector('.tools')).display !== 'none'; })()")
        selected = "document.querySelector('#messages .message.selected')"
        bob_page.key("Y", modifiers=10, code="KeyY")
        bob_page.wait("👍 on it", f"[...{selected}.querySelectorAll('.chip')].some(c => c.textContent.startsWith('👍'))", timeout=10)
        bob_page.key("Y", modifiers=10, code="KeyY")
        bob_page.wait("taken back", f"![...{selected}.querySelectorAll('.chip')].some(c => c.textContent.startsWith('👍'))", timeout=10)
        bob_page.key("J", modifiers=10, code="KeyJ")
        bob_page.wait("Browse, one row selected, one Join/Open shown", "document.querySelector('#explore-list .explore-row.selected') !== null && "
                      "[...document.querySelectorAll('#explore-list .explore-join')].filter(b => getComputedStyle(b).display !== 'none').length === 1")
        bob_page.key("Escape")
        bob_page.key(",", modifiers=2, code="Comma")
        bob_page.wait("Settings", "document.querySelector('#settings-dialog[open]') !== null")
        bob_page.eval("document.querySelector('[data-settings=notifications]').click(); true")
        bob_page.wait("Notifications, no browser row; the button there while the browser has not been asked (the owner, 2026-11-18)",
                      "document.querySelector('#settings-dnd') !== null && !document.body.innerText.includes(\"This browser's notifications\") && "
                      "(document.querySelector('#allow-notifications')?.textContent === 'Let this browser show notifications') === ('Notification' in window && Notification.permission === 'default')")
        bob_page.eval("document.querySelector('[data-settings=appearance]').click(); true")
        bob_page.wait("Light, the default", "document.querySelector('#settings-dialog[open] #theme-light')?.checked === true && !document.documentElement.dataset.theme")
        bob_page.eval("document.querySelector('#settings-dialog[open] #theme-dark').click(); true")
        bob_page.wait("Dark", "document.documentElement.dataset.theme === 'dark'")
        bob_page.eval("document.querySelector('#settings-dialog').close(); true")
        bob_page.key(",", modifiers=2, code="Comma")
        bob_page.wait("Settings", "document.querySelector('#settings-dialog[open]') !== null")
        bob_page.eval("document.querySelector('[data-settings=appearance]').click(); true")
        # (a closed dialog stays in the page: the open one's radios)
        bob_page.wait("Dark kept", "document.querySelector('#settings-dialog[open] #theme-dark')?.checked === true")
        bob_page.eval("document.querySelector('#settings-dialog[open] #theme-light').click(); document.querySelector('#settings-dialog[open]').close(); true")
        bob_page.wait("Light again", "!document.documentElement.dataset.theme")
    with s.step("web: ana's page moves her message into a topic of a new channel (Move to topic…), deletes the topic from the panel, then the channel from About (its name typed back, the password asked)"):
        page_open(ana_page, "general")
        page_write(ana_page, "moving this from the page")
        ana_page.wait("the message", page_message(ana_page, "moving this from the page") + " !== undefined", timeout=10)
        ana_page.eval(page_message(ana_page, "moving this from the page") + ".querySelector('.tools [data-action=move]').click(); true")
        ana_page.wait("the dialog, the title proposed", "document.querySelector('dialog[open].move') !== null && document.getElementById('move-title').value === 'moving this from the page'")
        ana_page.eval("(() => { const t = document.getElementById('move-target'); t.value = t.options[t.options.length - 1].value; t.dispatchEvent(new Event('change')); "
                      "document.getElementById('move-new-channel').value = 'page-topics'; return true; })()")
        ana_page.eval("[...document.querySelectorAll('dialog[open].move button')].find(b => b.textContent === 'Move').click(); true")
        ana_page.wait("#page-topics, the topic on the right", "document.querySelector('.header h1')?.textContent.includes('page-topics') && "
                      "document.getElementById('panel-title')?.textContent.includes('moving this from the page')", timeout=15)
        s.wait("in bob's terminal: gone from #general", lambda: "moving this from the page" not in tui.screen_text(), timeout=10, seen=lambda: tui.screen_text()[-600:])
        ana_page.shot("moved")
        ana_page.click("#panel-delete")
        ana_page.wait("asked beside it, the focus on Cancel (R211), the action accented", "document.querySelector('.popover.confirm') !== null && "
                      "document.activeElement?.textContent === 'Cancel' && document.activeElement.closest('.popover.confirm') !== null && "
                      "document.querySelector('.popover.confirm .buttons button:last-child').classList.contains('primary')")
        ana_page.eval("document.querySelector('.popover.confirm .buttons button:last-child').click(); true")
        ana_page.wait("the topic gone", "!document.body.innerText.includes('moving this from the page')", timeout=10)
        ana_page.click("#header-about")
        ana_page.wait("Delete channel… in About", "document.getElementById('about-delete') !== null")
        ana_page.click("#about-delete")
        ana_page.wait("the name asked", "document.querySelector('dialog[open].delete-channel #delete-name') !== null")
        ana_page.eval("(() => { const f = document.getElementById('delete-name'); f.value = 'page-topics'; f.dispatchEvent(new Event('input')); "
                      "document.querySelector('dialog[open].delete-channel button.primary').click(); return true; })()")
        ana_page.wait("the password asked, or the grant still held", "document.querySelector('dialog[open] input[type=password]') !== null || "
                      "![...document.querySelectorAll('.channel')].some(b => b.textContent.includes('page-topics'))")
        ana_page.eval("(() => { const p = document.querySelector('dialog[open] input[type=password]'); if (p) { p.value = " + json.dumps(PASSWORD) +
                      "; document.querySelector('dialog[open] .buttons button.primary').click(); } return true; })()")
        ana_page.wait("#page-topics gone, #general open", "![...document.querySelectorAll('.channel')].some(b => b.textContent.includes('page-topics')) && "
                      "document.querySelector('.header h1')?.textContent.includes('general')", timeout=15)

    # Admin in the web UI (ana's page) and the terminal UI (bob, made an
    # admin): an invite made and redeemed on a new person's sign-in screen, a
    # feed bridge added, edited and removed against a loopback feed, channels
    # deleted with their names typed back and the password asked again.
    # Codes are read from the page or the screen, never logged or shot.
    feeds_folder = server_home.folder / "feeds"
    feeds_folder.mkdir(parents=True, exist_ok=True)
    for name, title, link in (("a.xml", "First feed", "http://example.invalid/a1"), ("b.xml", "Second feed", "http://example.invalid/b1")):
        (feeds_folder / name).write_text(f'<?xml version="1.0"?><rss version="2.0"><channel><title>{title}</title><link>http://example.invalid/</link>'
                                         f'<item><title>{title} entry</title><link>{link}</link><guid>{link}</guid><description>Read it.</description></item></channel></rss>')
    feeds = subprocess.Popen(["python3", "-m", "http.server", "7510", "--bind", "127.0.0.1"], cwd=str(feeds_folder),
                             stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
    code = ""

    def history(channel):
        try:
            return s.run("comms-chat-teamd", ["--config", ana_settings, "history", "--channel", channel], home=ana)
        except AssertionError:
            return ""  # not known to her daemon yet

    with s.step("web: ana's Admin page (the sidebar's Admin) opens on People; Invites makes a code, shown once"):
        ana_page.eval("document.getElementById('admin').click(); true")
        ana_page.wait("Admin on People", "document.querySelector('.admin-nav') !== null && document.querySelector('.admin-page h1')?.textContent === 'People'"
                      " && document.querySelector('[data-handle=bob]') !== null", timeout=10)
        ana_page.shot("admin-people")
        ana_page.eval("document.querySelector('[data-section=invites]').click(); true")
        ana_page.wait("Invites", "document.getElementById('invite-create') !== null")
        ana_page.eval("document.getElementById('invite-create').click(); true")
        ana_page.wait("the code shown", "document.getElementById('shown-once')?.value.startsWith('cct-inv-')", timeout=10)
        code = ana_page.eval("document.getElementById('shown-once').value")
        ana_page.eval("document.querySelector('dialog[open] .buttons button.primary').click(); true")
        ana_page.wait("listed", "document.querySelector('.admin-page').innerText.includes('0/1 used')", timeout=10)
        ana_page.shot("admin-invites")
    with s.step("web: eve's page, signed out: I have an invite… makes her account and signs her in"):
        eve = s.home("eve", runtime=True)
        eve_settings = settings(eve, "ws://127.0.0.1:7501/clients", "127.0.0.1:7502")
        s.program("teamd-eve", "comms-chat-teamd", ["--config", eve_settings, "serve"], home=eve)
        s.wait_port(7501)
        s.program("wui-eve", "comms-chat-team-wui", ["--config", eve_settings], home=eve)
        s.wait_port(7502)
        eve_page = s.browser().open("http://127.0.0.1:7502/", 1200, 760, name="wui-eve")
        eve_page.wait("the sign-in screen", "document.getElementById('signin-invite') !== null", timeout=15)
        eve_page.shot("sign-in")
        eve_page.eval("document.getElementById('signin-invite').click(); true")
        eve_page.wait("the invite's form", "document.getElementById('invite-code') !== null")
        values = {"invite-code": code, "invite-handle": "eve", "invite-name": "Eve", "invite-password": "eve's own password", "invite-again": "eve's own password"}
        eve_page.eval("(() => { const v = " + json.dumps(values) + "; for (const [id, value] of Object.entries(v)) document.getElementById(id).value = value; "
                      "document.querySelector('dialog[open] .buttons button.primary').click(); return true; })()")
        del values
        eve_page.wait("eve signed in, the org", "document.getElementById('org')?.textContent.includes('Acme') && (document.getElementById('account')?.title ?? '').toLowerCase().includes('eve')", timeout=20)
        eve_page.shot("invited")
        eve_page.check_errors("eve's page")
    with s.step("web: ana's Admin › Bridges adds a feed bridge to a new channel (the feed connector's own form), edits it to another feed, removes it"):
        ana_page.eval("document.querySelector('[data-section=bridges]').click(); true")
        ana_page.wait("Bridges", "document.getElementById('bridge-new') !== null", timeout=10)
        ana_page.eval("document.getElementById('bridge-new').click(); true")
        ana_page.wait("the editor", "document.getElementById('bridge-platform') !== null")
        ana_page.eval("(() => { const p = document.getElementById('bridge-platform'); p.value = 'bridge-feed'; p.dispatchEvent(new Event('change')); return true; })()")
        ana_page.wait("the feed's form", "document.querySelector('[data-key=url]') !== null")
        # no picture while a modal dialog is open: desk's Chromium does not answer Page.captureScreenshot then
        ana_page.eval("(() => { document.querySelector('[data-key=url]').value = 'http://127.0.0.1:7510/a.xml'; document.getElementById('bridge-channel').value = '';"
                      " document.getElementById('bridge-new-channel').value = 'feeds-web';"
                      " [...document.querySelectorAll('dialog[open] .buttons button')].find(b => b.textContent === 'Save').click(); return true; })()")
        ana_page.wait("the card", "document.querySelector('[data-bridge=\"feeds-web\"]') !== null", timeout=15)
        s.wait("the first feed's entry in #feeds-web", lambda: "example.invalid/a1" in history("feeds-web"), timeout=30)
        ana_page.eval("document.querySelector('[data-section=bridges]').click(); true")
        ana_page.wait("working", "document.querySelector('[data-bridge=\"feeds-web\"] .state')?.textContent.includes('Working')", timeout=15)
        ana_page.shot("bridges")
        ana_page.eval("[...document.querySelectorAll('[data-bridge=\"feeds-web\"] button')].find(b => b.textContent === 'Edit…').click(); true")
        ana_page.wait("the editor", "document.querySelector('[data-key=url]')?.value.endsWith('/a.xml')")
        ana_page.eval("(() => { document.querySelector('[data-key=url]').value = 'http://127.0.0.1:7510/b.xml';"
                      " [...document.querySelectorAll('dialog[open] .buttons button')].find(b => b.textContent === 'Save').click(); return true; })()")
        s.wait("the second feed's entry in #feeds-web", lambda: "example.invalid/b1" in history("feeds-web"), timeout=30)
        ana_page.eval("[...document.querySelectorAll('[data-bridge=\"feeds-web\"] button')].find(b => b.textContent === 'Edit…').click(); true")
        ana_page.wait("the editor", "document.querySelector('dialog[open].bridge-editor') !== null")
        ana_page.eval("[...document.querySelectorAll('dialog[open] .buttons button')].find(b => b.textContent === 'Remove…').click(); true")
        ana_page.wait("Remove the bridge? asked beside it, the focus on Cancel (R211)", "document.querySelector('.popover.confirm')?.innerText.includes('Remove the bridge?') === true && "
                      "document.activeElement?.textContent === 'Cancel' && document.activeElement.closest('.popover.confirm') !== null")
        ana_page.eval("document.querySelector('.popover.confirm .buttons button:last-child').click(); true")
        ana_page.wait("no bridge", "document.querySelector('[data-bridge]') === null && document.querySelector('.admin-page').innerText.includes('No bridges yet.')", timeout=15)
    with s.step("web: ana's Admin › Channels deletes #feeds-web, its name typed back, her password asked; Back to chat"):
        ana_page.eval("document.querySelector('[data-section=channels]').click(); true")
        ana_page.wait("Channels", "document.querySelector('[data-channel=\"feeds-web\"]') !== null && document.querySelector('[data-channel=general]') === null", timeout=10)
        ana_page.eval("document.querySelector('[data-channel=\"feeds-web\"]').click(); true")
        ana_page.wait("the name asked", "document.getElementById('delete-name') !== null")
        ana_page.eval("document.getElementById('delete-name').value = 'feeds-web'; document.querySelector('dialog[open] .buttons button.primary').click(); true")
        ana_page.wait("the password asked, or the grant still held (her page's delete of #page-topics a moment ago)",
                      "document.querySelector('dialog[open] input[type=password]') !== null || document.querySelector('[data-channel=\"feeds-web\"]') === null")
        ana_page.eval("(() => { const p = document.querySelector('dialog[open] input[type=password]'); if (p) { p.value = " + json.dumps(PASSWORD) + "; document.querySelector('dialog[open] .buttons button.primary').click(); } return true; })()")
        ana_page.wait("#feeds-web gone", "document.querySelector('[data-channel=\"feeds-web\"]') === null && document.querySelector('.admin-row') !== null", timeout=15)
        ana_page.eval("document.getElementById('admin-back').click(); true")
        ana_page.wait("back to chat", "document.querySelector('.app') !== null && ![...document.querySelectorAll('.channel')].some(b => b.textContent.includes('feeds-web'))", timeout=10)
    feeds.terminate()
    def tui_page(tabs, shows):
        """One of Admin's pages in the TUI's Settings (Ctrl+,), by keys: Tab
        from Name… (Password…, Two-step…, Devices…, Do not disturb…, Sign
        out…, then People… Invites… Roles… Groups… Channels…), Enter."""
        tui.key("comma", mods=["ctrl"])
        s.wait("Settings, Admin's pages in it", lambda: "People…" in tui.screen_text() and "Server…" in tui.screen_text(), timeout=8,
               seen=lambda: tui.screen_text()[-400:])
        for _ in range(tabs):
            tui.key("Tab")
        tui.key("Return")
        s.wait(f"the page ({shows})", lambda: shows in tui.screen_text(), timeout=8, seen=lambda: tui.screen_text()[-600:])

    with s.step("TUI: bob, made an admin: Settings (Ctrl+,) shows Admin's pages; Invites… makes a code (Enter, Enter)"):
        s.run("comms-chat-team-server", server + ["user", "role", "--handle", "bob", "--role", "admin"], home=server_home)
        s.run("comms-chat-teamd", ["--config", bob_settings, "create-channel", "--name", "archive-me"], home=bob)  # deleted below
        time.sleep(2)  # the role reaches bob's daemon and terminal (UserUpdated)
        tui.key("comma", mods=["ctrl"])
        s.wait("Settings with Admin", lambda: "People…" in tui.screen_text(), timeout=8, seen=lambda: tui.screen_text()[-400:])
        tui.shot("settings-admin")
        tui.key("Escape")
        tui_page(7, "Create invite…")
        tui.key("Return")
        s.wait("the form", lambda: "Create an invite" in tui.screen_text(), timeout=8)
        tui.key("Return")
        s.wait("a code shown", lambda: "cct-inv-" in tui.screen_text(), timeout=8)
        tui.key("Escape")
        s.wait("closed", lambda: "cct-inv-" not in tui.screen_text(), timeout=8)
    with s.step("TUI: bob's Settings › Channels… deletes #archive-me (its first row), its name typed back, his password asked"):
        tui_page(10, "#archive-me ·")
        s.wait("Delete…", lambda: "Delete…" in tui.screen_text(), timeout=8)
        tui.key("Return")
        s.wait("the name asked", lambda: "Delete #archive-me?" in tui.screen_text(), timeout=8)
        tui.type("archive-me")
        tui.key("Return")
        s.wait("the password asked", lambda: "Confirm it's you" in tui.screen_text(), timeout=8)
        tui.type(PASSWORD)
        time.sleep(0.5)
        tui.key("Return")
        s.wait("#archive-me gone", lambda: "#archive-me ·" not in tui.screen_text() and "#general ·" in tui.screen_text(), timeout=10,
               seen=lambda: tui.screen_text()[-600:])
        tui.shot("admin-channels")
        tui.key("Escape")

    # The terminal UI as the desktop UI the owner signed off (2026-11-16),
    # with the GUI's keys (2026-11-18): About (Ctrl+I) holds About's pieces,
    # the files, deleting a topic and a channel; the message selected is
    # moved from its hover bar. The Tab counts are TestChannelDialogByKeys's
    # (internal/tui).
    def tui_tabs(n):
        for _ in range(n):
            tui.key("Tab")
        tui.key("Return")

    with s.step("TUI: Ctrl+I holds the desktop UI's About (Group, Conversations, Members…, Files…); Files… lists the notes ana attached"):
        tui.key("k", mods=["ctrl"])
        s.wait("the switcher", lambda: "Switch to" in tui.screen_text(), timeout=8)
        tui.type("general")
        tui.key("Return")
        s.wait("#general", lambda: "Message #general" in tui.screen_text(), timeout=8, seen=lambda: tui.screen_text()[-400:])
        tui.key("i", mods=["ctrl"])
        s.wait("the channel dialog", lambda: all(w in tui.screen_text() for w in ("Members…", "Files…", "Conversations", "Group")), timeout=8,
               seen=lambda: tui.screen_text()[-800:])
        tui.shot("channel")
        tui_tabs(9)
        s.wait("the files", lambda: "Newest first." in tui.screen_text() and "notes.txt" in tui.screen_text(), timeout=8, seen=lambda: tui.screen_text()[-800:])
        tui.shot("files")
        tui.key("Escape")
        s.wait("closed", lambda: "Newest first." not in tui.screen_text(), timeout=8)
    with s.step("TUI: the rail as the GUI's: Ctrl+F's search pane (results in the conversation's place, RECENT kept), the direct messages, the channels; Settings › Appearance Light or Dark"):
        tui.key("f", mods=["ctrl"])
        s.wait("the search pane", lambda: "RECENT" in tui.screen_text() and "from:@handle" in tui.screen_text(), timeout=8, seen=lambda: tui.screen_text()[:800])
        tui.type("release")
        tui.key("Return")
        s.wait("the results", lambda: "Results for “release”" in tui.screen_text() and "found" in tui.screen_text(), timeout=10, seen=lambda: tui.screen_text()[:800])
        tui.shot("search")
        tui.key("Escape")
        s.wait("the conversation back", lambda: "Results for" not in tui.screen_text() and "Message #general" in tui.screen_text(), timeout=8)
        tui_click(tui, row=0, column=2)  # the rail's @
        s.wait("the direct messages", lambda: "DIRECT MESSAGES" in tui.screen_text() and "@ana" in tui.screen_text(), timeout=8, seen=lambda: tui.screen_text()[:800])
        tui.shot("rail-direct")
        tui_click(tui, row=1, column=2)  # the rail's #
        s.wait("the channels", lambda: "CHANNELS" in tui.screen_text() and "#general" in tui.screen_text(), timeout=8, seen=lambda: tui.screen_text()[:800])
        tui.key("comma", mods=["ctrl"])
        s.wait("Settings › Appearance", lambda: all(w in tui.screen_text() for w in ("Appearance", "Light", "Dark")), timeout=8, seen=lambda: tui.screen_text()[-800:])
        # the look in the settings folder's theme file, apart from the state (2026-11-26)
        kept = lambda: "".join(open(os.path.join(d, "comms-chat-team-tui-theme.json")).read()
                               for d, _, files in os.walk(bob.folder) if "comms-chat-team-tui-theme.json" in files)  # under .config (glob skips dot folders)
        tui_click(tui, "Dark", until=lambda: '"theme": "dark"' in kept(), s=s)
        tui.shot("dark")
        tui_click(tui, "Light", until=lambda: '"theme": "light"' in kept(), s=s)
        tui.key("Escape")
        s.wait("closed", lambda: "Appearance" not in tui.screen_text(), timeout=8)
    with s.step("TUI: Move to topic… (the hover bar of the message selected) moves bob's message into #tui-topics; Delete topic…, then Delete channel… (its name typed back) from About (Ctrl+I)"):
        s.run("comms-chat-teamd", ["--config", bob_settings, "create-channel", "--name", "tui-topics", "--topics", "required"], home=bob)
        tui_click(tui, "Message #general")  # the composer
        tui.type("moving this from the terminal")
        tui.key("Return", mods=["shift"])
        s.wait("sent", lambda: "moving this from the terminal" in tui.screen_text(), timeout=8)
        s.wait("#tui-topics known", lambda: "#tui-topics" in tui.screen_text(), timeout=10, seen=lambda: tui.screen_text()[:600])
        tui.key("Tab", mods=["shift"])
        tui.key("Up")
        s.wait("the hover bar under the message selected", lambda: "Move to topic…" in tui.screen_text(), timeout=8, seen=lambda: tui.screen_text()[-800:])
        tui.shot("hover-bar")
        tui_click(tui, "Move to topic…", until=lambda: "Move to a topic" in tui.screen_text(), s=s)
        s.wait("the move's dialog, #tui-topics chosen", lambda: "Move to a topic" in tui.screen_text() and "(•) #tui-topics" in tui.screen_text(), timeout=8,
               seen=lambda: tui.screen_text()[-800:])
        tui.shot("move")
        tui.key("Tab")
        tui.key("Tab")
        tui.key("Return")
        s.wait("moved, the topic open", lambda: "Reply in the topic moving this from the terminal" in tui.screen_text(), timeout=10,
               seen=lambda: tui.screen_text()[-800:])
        tui.key("i", mods=["ctrl"])
        s.wait("Delete topic…", lambda: "Delete topic…" in tui.screen_text(), timeout=8, seen=lambda: tui.screen_text()[-800:])
        tui_tabs(14)
        s.wait("asked", lambda: "Delete “moving this from the terminal”?" in tui.screen_text(), timeout=8, seen=lambda: tui.screen_text()[-800:])
        # R211: Cancel is the default; Return as the question opens deletes nothing
        tui.key("Return")
        s.wait("Return answered Cancel: the question gone, the topic kept", lambda: "Delete “moving this from the terminal”?" not in tui.screen_text(), timeout=8,
               seen=lambda: tui.screen_text()[-800:])
        time.sleep(1)
        s.check("Reply in the topic moving this from the terminal" in tui.screen_text(), "the topic gone on a Return as the question opened", tui.screen_text()[-800:])
        tui.key("i", mods=["ctrl"])
        s.wait("Delete topic…", lambda: "Delete topic…" in tui.screen_text(), timeout=8, seen=lambda: tui.screen_text()[-800:])
        tui_tabs(14)
        s.wait("asked again", lambda: "Delete “moving this from the terminal”?" in tui.screen_text(), timeout=8, seen=lambda: tui.screen_text()[-800:])
        tui.key("Tab")
        tui.key("Return")
        s.wait("the topic gone", lambda: "Message #tui-topics" in tui.screen_text() and "moving this from the terminal" not in tui.screen_text(), timeout=10,
               seen=lambda: tui.screen_text()[-800:])
        tui.key("i", mods=["ctrl"])
        s.wait("Delete channel…", lambda: "Delete channel…" in tui.screen_text(), timeout=8, seen=lambda: tui.screen_text()[-800:])
        tui_tabs(11)
        s.wait("the name asked", lambda: "Delete #tui-topics?" in tui.screen_text(), timeout=8, seen=lambda: tui.screen_text()[-800:])
        tui.type("tui-topics")
        tui.key("Return")
        s.wait("the password asked, or the grant still held", lambda: "Confirm it's you" in tui.screen_text() or "#tui-topics" not in tui.screen_text(), timeout=8)
        if "Confirm it's you" in tui.screen_text():
            tui.type(PASSWORD)
            time.sleep(0.5)
            tui.key("Return")
        s.wait("#tui-topics gone, #general open", lambda: "#tui-topics" not in tui.screen_text() and "Message #general" in tui.screen_text(), timeout=10,
               seen=lambda: tui.screen_text()[-800:])
        tui.shot("deleted")

    # Discard moved from Alt+X to Escape twice (the owner, 2026-11-18): a
    # message over the server's 10000 characters is refused, and says so
    def flat(text):
        """text without spaces, line ends and box drawing: a terminal's note
        read across the lines it wraps over."""
        return "".join(c for c in text if not c.isspace() and not "\u2500" <= c <= "\u257f")

    def refused_in_tui():
        return flat("✗ not sent:") in flat(tui.screen_text())

    with s.step("web and TUI: a message the server refuses (bob's, over 10000 characters) says Not sent; in bob's page Escape once says Press Escape again to discard and keeps it, Escape again discards it"):
        tui.key("k", mods=["ctrl"])
        s.wait("the switcher", lambda: "Switch to" in tui.screen_text(), timeout=8)
        tui.type("general")
        tui.key("Return")
        s.wait("#general", lambda: "Message #general" in tui.screen_text(), timeout=8, seen=lambda: tui.screen_text()[-400:])
        page_open(bob_page, "general")
        s.run("comms-chat-teamd", ["--config", bob_settings, "send", "--channel", "general", "--text", "x" * 10001], home=bob)
        bob_page.wait("Not sent in the page", "document.querySelector('#messages .message.pending .note.bad')?.textContent.includes('Not sent: ') === true", timeout=15)
        s.wait("not sent in bob's terminal", refused_in_tui, timeout=15, seen=lambda: tui.screen_text()[-600:])
        bob_page.eval("document.getElementById('composer').focus(); true")
        bob_page.key("Escape")
        bob_page.wait("the hint, the message kept", "document.querySelector('#messages .message.pending .discard-hint')?.textContent.includes('Press Escape again to discard') === true")
        bob_page.shot("discard-hint")
        bob_page.key("Escape")
        bob_page.wait("discarded", "document.querySelector('#messages .message.pending') === null", timeout=10)
        s.wait("gone from bob's terminal too", lambda: not refused_in_tui(), timeout=10, seen=lambda: tui.screen_text()[-600:])
    with s.step("TUI: another refused message; Escape once says Press Escape again to discard and keeps it, Escape again discards it"):
        s.run("comms-chat-teamd", ["--config", bob_settings, "send", "--channel", "general", "--text", "y" * 10001], home=bob)
        s.wait("not sent", lambda: refused_in_tui() and flat("Escape twice discards") in flat(tui.screen_text()), timeout=15, seen=lambda: tui.screen_text()[-600:])
        tui_click(tui, "Message #general")  # the composer
        tui.key("Escape")
        s.wait("the hint", lambda: flat("Press Escape again to discard") in flat(tui.screen_text()), timeout=5, seen=lambda: tui.screen_text()[-600:])
        s.check(refused_in_tui(), "the first Escape discarded", "")
        tui.shot("discard-hint")
        tui.key("Escape")
        time.sleep(0.5)
        if flat("Press Escape again to discard") in flat(tui.screen_text()):  # the shot outlasted the three seconds: armed again
            tui.key("Escape")
        s.wait("discarded", lambda: not refused_in_tui(), timeout=10, seen=lambda: tui.screen_text()[-600:])
        bob_page.wait("gone from the page too", "document.querySelector('#messages .message.pending') === null", timeout=10)
        tui.shot("discarded")
    with s.step("TUI: Ctrl+C and Ctrl+L are no keys (the GUI's keys only); Alt+X quits bob's terminal UI (the owner, 2026-11-18)"):
        tui.key("c", mods=["ctrl"])
        tui.key("l", mods=["ctrl"])
        time.sleep(1)
        s.check(tui.alive() and bool(tui.windows()), "Ctrl+C or Ctrl+L ended the terminal UI")
        tui.key("x", mods=["alt"])
        s.wait("ended", lambda: not tui.alive() or not tui.windows(), timeout=10)
    with s.step("GUI: a message the server refuses (ana's page, over 10000 characters) says Not sent in ana's window; Escape once says Press Escape again to discard and keeps it, Escape again discards it"):
        for _ in range(3):  # nothing refused yet: Escape only steps back
            gui.key("Escape")
        gui.key("k", mods=["ctrl"])
        s.wait("the palette", lambda: gui.find("Jump to a channel or a person", exact=False), timeout=8, seen=lambda: gui.texts()[:30])
        gui.type("general")
        time.sleep(0.5)  # the text comes by the input method
        gui.key("Return")
        s.wait("#general", lambda: gui.find("# general", "heading"), timeout=10, seen=lambda: gui.texts()[:40])
        page_open(ana_page, "general")
        page_write(ana_page, "z" * 10001)
        s.wait("Not sent in ana's window", lambda: has_text(gui, "Not sent: "), timeout=15, seen=lambda: gui.texts()[-40:])
        composer(s, gui)
        gui.key("Escape")
        s.wait("the hint", lambda: has_text(gui, "Press Escape again to discard"), timeout=5, seen=lambda: gui.texts()[-40:])
        s.check(has_text(gui, "Not sent: "), "the first Escape discarded", "")
        shoot(s, gui, "discard-hint")
        gui.key("Escape")
        time.sleep(0.5)
        if has_text(gui, "Press Escape again to discard"):  # the shot outlasted the three seconds: armed again
            gui.key("Escape")
        s.wait("discarded", lambda: not has_text(gui, "Not sent: "), timeout=10, seen=lambda: gui.texts()[-40:])
        ana_page.wait("gone from ana's page too", "document.querySelector('#messages .message.pending') === null", timeout=10)
        shoot(s, gui, "discarded")
    with s.step("GUI: closing the window ends it, the daemon serves on"):
        s.session.msg(f"[pid={gui.pid}] kill")
        s.wait("the GUI ended", lambda: not gui.alive(), timeout=10)
        ana_page.wait("the page still has #general", "[...document.querySelectorAll('.channel')].some(b => b.textContent.includes('general'))")
    with s.step("web: no console error or uncaught exception in either page all along"):
        bob_page.check_errors("bob's page")
        ana_page.check_errors("ana's page")
