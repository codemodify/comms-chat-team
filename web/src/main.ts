// The web UI: the client daemon's state (clientapi) in a page. It talks to
// the client daemon only, over goframework.io's application protocol on a
// WebSocket beside the page, which comms-chat-team-wui passes on to the
// daemon with the daemon's token. The page holds no secret: the browser is
// let in by comms-chat-team-wui's session, which its launch link started.

import { connect, type Connection } from "app-client-typescript";
import {
	clientEvents, clientStates, newClient, Notify, type BotAdded, type Bridge, type BridgeTest, type Client, type ClientapiChannel, type Connector, type ConnectorField, type Device,
	type File, type ImportPreview, type Imported, type InviteCreated, type Message, type OutboxItem, type Outgoing, type Person, type Presence, type Reauth, type ReauthGrant, type Receipt,
	type SignInMethods, type State, type Topic, type Typing, type Update,
} from "./clientapi.ts";

const historyLimit = 200;

// --- the page's model

interface Model {
	state: State | null;
	channel: string; // the channel open
	topic: string; // its topic open; "" the whole channel
	threadOf: string; // a thread being started from this message
	newTopic: string; // a topic being started
	topics: Topic[];
	messages: Message[];
	receipts: Receipt[]; // how far the channel's other members read
	more: boolean;
	firstUnread: number; // the seq the "new" line goes above, in the channel opened
	marked: Map<string, number>;
	seen: Map<string, Message>; // messages read so far, by ID: a thread's root, shown above its replies
	public: Map<string, boolean>; // bridged channels' composer: public replies, switched with Ctrl+P
	pending: File[]; // files uploaded for the next message
	blobs: Map<string, string>; // files read, as object URLs
	presence: Map<string, string>; // who is there, by user: online, away, busy (offline when missing)
	typing: Typing[]; // who is typing
	admin: string; // Admin's section open in place of the chat; "" for the chat
}

const model: Model = { state: null, channel: "", topic: "", threadOf: "", newTopic: "", topics: [], messages: [], receipts: [], more: false, firstUnread: 0, marked: new Map(), seen: new Map(), public: new Map(), pending: [], blobs: new Map(),
	presence: new Map(), typing: [], admin: "" };
let client: Client;

// --- small helpers

type Child = Node | string | null | undefined | false;

function h<K extends keyof HTMLElementTagNameMap>(tag: K, attributes: Record<string, unknown> = {}, ...children: Child[]): HTMLElementTagNameMap[K] {
	const element = document.createElement(tag);
	for (const [key, value] of Object.entries(attributes)) {
		if (value === undefined || value === null || value === false) continue;
		if (key.startsWith("on") && typeof value === "function") {
			element.addEventListener(key.slice(2).toLowerCase(), value as EventListener);
		} else if (key === "class") {
			element.className = String(value);
		} else {
			element.setAttribute(key, value === true ? "" : String(value));
		}
	}
	for (const child of children) {
		if (child === null || child === undefined || child === false) continue;
		element.append(child);
	}
	return element;
}

const $ = (id: string) => document.getElementById(id)!;

function channels(): ClientapiChannel[] { return model.state?.channels ?? []; }
function current(): ClientapiChannel | undefined { return channels().find((c) => c.id === model.channel); }
function topicById(id: string): Topic | undefined { return model.topics.find((t) => t.id === id); }
function handleOf(id: string): string { return model.state?.users?.find((u) => u.id === id)?.handle ?? "someone"; }
function nameOf(id: string): string { const user = model.state?.users?.find((u) => u.id === id); return user?.name || user?.handle || "someone"; }
// directName is a direct conversation's name: its other people's names.
function directName(channel: ClientapiChannel): string {
	const me = model.state?.me.id;
	const names = (channel.members ?? []).filter((id) => id !== me).map(nameOf);
	return names.length ? names.join(", ") : nameOf(me ?? "") + " (you)";
}

function title(channel: ClientapiChannel): string {
	return channel.direct ? "@ " + directName(channel) : (channel.private ? "🔒 " : "# ") + channel.name + (channel.bridge ? " ⇄" : "");
}

// isPublic: the composer of a bridged channel sends to the platform; the
// channel's default until switched (Ctrl+P), never by itself.
function isPublic(channel: ClientapiChannel): boolean {
	return model.public.get(channel.id) ?? !!channel.bridgePublic;
}

function platformOf(channel: ClientapiChannel): string { return (channel.bridge ?? "").replace(/^bridge-/, ""); }

function togglePublic(): void {
	const channel = current();
	if (!channel?.bridge) return;
	model.public.set(channel.id, !isPublic(channel));
	drawHeader();
}

function whole(): boolean { return model.topic === "" && model.threadOf === "" && model.newTopic === ""; }

function clockTime(at: string): string { return new Date(at).toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" }); }

const avatarColors = ["#e01e5a", "#2eb67d", "#ecb22e", "#36c5f0", "#4a154b", "#1264a3", "#e8912d", "#5b9a68"];
function avatarColor(id: string): string {
	let sum = 0;
	for (const c of id) sum = (sum * 31 + c.charCodeAt(0)) >>> 0;
	return avatarColors[sum % avatarColors.length];
}

function reason(error: unknown): string {
	const text = error instanceof Error ? error.message : String(error);
	const at = text.lastIndexOf("chatapi: ");
	if (text.includes("clientapi: the server is not reachable")) return "the server is not reachable now";
	return at >= 0 ? text.slice(at + "chatapi: ".length) : text;
}

function toast(text: string): void {
	const note = h("div", { style: "position:fixed;right:20px;bottom:20px;background:#333;color:#fff;padding:10px 14px;border-radius:8px;z-index:9" }, text);
	document.body.append(note);
	setTimeout(() => note.remove(), 4000);
}

// --- reading

let reloading: Promise<void> | null = null;
let again = false;

// reload reads the state and the conversation open, and draws them; asked
// while it runs, it runs once more after.
async function reload(): Promise<void> {
	if (reloading) { again = true; return reloading; }
	reloading = (async () => {
		do {
			again = false;
			const state = await client.State();
			model.state = state;
			if (model.channel && !(state.channels ?? []).some((c) => c.id === model.channel)) {
				// Gone (deleted, or left while private): the first one instead.
				model.channel = ""; model.topic = ""; model.threadOf = ""; model.newTopic = "";
			}
			if (!model.channel) model.channel = firstChannel(state);
			const channel = model.channel, topic = model.topic;
			let topics: Topic[] = [], messages: Message[] = [], receipts: Receipt[] = [], more = false;
			const open = current();
			if (open && (open.member || !open.private)) {
				topics = (await client.Topics({ channelId: channel })) ?? [];
				const page = await client.History({ channelId: channel, topicId: topic || undefined, limit: historyLimit });
				messages = page.messages ?? [];
				more = page.more;
				receipts = (await client.Receipts(channel).catch(() => [])) ?? [];
				for (const m of messages) model.seen.set(m.id, m);
			}
			if (channel === model.channel && topic === model.topic) {
				model.topics = topics; model.messages = messages; model.more = more; model.receipts = receipts;
			}
			// A thread or a topic being started: open it once it exists.
			for (const t of model.topics) {
				if ((model.threadOf && t.rootId === model.threadOf) || (model.newTopic && !t.rootId && t.title.toLowerCase() === model.newTopic.toLowerCase())) {
					// The topic now exists: show it, its messages once read (those held are the channel's).
					model.topic = t.id; model.threadOf = ""; model.newTopic = ""; model.messages = []; again = true;
				}
			}
			draw();
			markRead();
		} while (again);
	})().finally(() => { reloading = null; });
	return reloading;
}

function firstChannel(state: State): string {
	// The first the user is in, in the sidebar's order: the top level before the groups.
	const member = (state.channels ?? []).filter((c) => c.member)
		.sort((a, b) => (a.groupId ? 1 : 0) - (b.groupId ? 1 : 0) || a.name.localeCompare(b.name));
	return member[0]?.id ?? state.channels?.[0]?.id ?? "";
}

// take is told each update, in order: the page redraws after a burst of
// them, and tells a notification as it comes (not one kept while away).
function take(update: Update): void {
	if (update.kind === Notify && update.notify && Date.now() - Date.parse(update.at) < 60_000) {
		notify(update.notify.title, update.notify.body, update.notify.message.channelId, update.notify.message.topicId ?? "");
	}
	schedule();
}

// notify shows a browser notification, once the person allowed them; a
// click on it opens the conversation.
function notify(title: string, body: string, channel: string, topic: string): void {
	if (!("Notification" in window) || Notification.permission !== "granted") return;
	if (document.hasFocus() && channel === model.channel && (!model.topic || model.topic === topic)) return; // on the screen
	const note = new Notification(title, { body, tag: channel });
	note.onclick = () => { window.focus(); open(channel, topic); note.close(); };
}

let scheduled = 0;
function schedule(): void {
	if (scheduled) return;
	scheduled = window.setTimeout(() => {
		scheduled = 0;
		// Before the connection is had, start draws it; while it is lost,
		// the next one's reload does.
		if (client !== undefined && !ended) reload().catch(() => {});
	}, 30);
}

async function loadOlder(): Promise<void> {
	if (!model.more || !model.messages.length) return;
	const channel = model.channel, topic = model.topic, before = model.messages[0].seq;
	const page = await client.History({ channelId: channel, topicId: topic || undefined, beforeSeq: before, limit: historyLimit });
	if (channel !== model.channel || topic !== model.topic || model.messages[0]?.seq !== before) return;
	const list = $("messages");
	const fromBottom = list.scrollHeight - list.scrollTop;
	model.messages = [...(page.messages ?? []), ...model.messages];
	model.more = page.more;
	drawMessages();
	list.scrollTop = list.scrollHeight - fromBottom;
}

function atBottom(): boolean {
	const list = document.getElementById("messages");
	return !list || list.scrollHeight - list.scrollTop - list.clientHeight < 40;
}

function markRead(): void {
	const channel = current();
	if (!channel || !channel.member || channel.unread === 0 || !atBottom() || document.visibilityState !== "visible") return;
	if ((model.marked.get(channel.id) ?? 0) >= channel.lastSeq) return;
	model.marked.set(channel.id, channel.lastSeq);
	void client.MarkRead({ channelId: channel.id, seq: channel.lastSeq });
}

// --- opening conversations

function open(channel: string, topic = "", threadOf = "", newTopic = ""): void {
	if (channel === model.channel && topic === model.topic && threadOf === model.threadOf && newTopic === model.newTopic) return;
	saveDraft();
	if (channel !== model.channel) {
		const target = channels().find((c) => c.id === channel);
		model.firstUnread = target && target.unread > 0 ? target.lastSeq - target.unread + 1 : 0;
		model.topics = [];
	}
	model.channel = channel; model.topic = topic; model.threadOf = threadOf; model.newTopic = newTopic;
	if (!threadOf) model.messages = [];
	draw();
	loadDraft();
	focusComposer();
	void reload();
}

function openThread(message: Message): void {
	if (message.topicId) return open(model.channel, message.topicId);
	const thread = model.topics.find((t) => t.rootId === message.id);
	if (thread) return open(model.channel, thread.id);
	open(model.channel, "", message.id);
}

function step(direction: number, unreadOnly: boolean): void {
	const list = sidebarOrder();
	const at = list.findIndex((c) => c.id === model.channel);
	for (let i = 1; i <= list.length; i++) {
		const next = list[(((at + direction * i) % list.length) + list.length) % list.length];
		if (!unreadOnly || next.unread > 0) return open(next.id);
	}
}

// --- drafts

function draftText(): string { return ($("composer") as HTMLTextAreaElement | null)?.value ?? ""; }

function saveDraft(): void {
	if (!model.channel || model.threadOf || model.newTopic) return;
	const text = draftText();
	const saved = model.state?.drafts?.find((d) => d.channelId === model.channel && (d.topicId ?? "") === model.topic)?.text ?? "";
	if (text !== saved) void client.SetDraft({ channelId: model.channel, topicId: model.topic || undefined, text, saved: new Date().toISOString() });
}

function loadDraft(): void {
	const composer = document.getElementById("composer") as HTMLTextAreaElement | null;
	if (!composer) return;
	const draft = model.threadOf || model.newTopic ? undefined : model.state?.drafts?.find((d) => d.channelId === model.channel && (d.topicId ?? "") === model.topic);
	composer.value = draft?.text ?? "";
	fitComposer(composer);
}

// --- sending

async function send(text: string): Promise<void> {
	const channel = current();
	if (!channel || (!text.trim() && !model.pending.length)) return;
	if (!channel.member) { toast(`Join #${channel.name} first.`); return; }
	const out: Outgoing = { channelId: channel.id, text, files: model.pending.map((f) => f.id) };
	if (channel.bridge) out.public = isPublic(channel);
	if (model.topic) out.topicId = model.topic;
	else if (model.threadOf) out.threadOf = model.threadOf;
	else if (model.newTopic) out.topicTitle = model.newTopic;
	else if (channel.topics === "required") {
		const title = await ask("Topic", "The topic this message starts");
		if (!title) return;
		model.newTopic = title;
		out.topicTitle = title;
	}
	const composer = $("composer") as HTMLTextAreaElement;
	composer.value = "";
	fitComposer(composer);
	model.pending = [];
	drawPending();
	try {
		await client.Send(out);
		void client.SetDraft({ channelId: channel.id, topicId: model.topic || undefined, text: "", saved: new Date().toISOString() });
	} catch (error) {
		toast("Not sent: " + reason(error));
	}
	scrollToBottom();
	void reload();
}

// --- drawing

function draw(): void {
	const root = $("root");
	const state = model.state;
	if (!state) return;
	if (state.connection.state === "offline" || state.connection.state === "signed-out") {
		drawSignIn(state);
		return;
	}
	if (model.admin) {
		if (state.known && state.me.role !== "owner" && state.me.role !== "admin") closeAdmin();
		else { drawAdmin(false); return; }
	}
	if (!state.known && model.channel) {
		// Signed out, or another user signed in: nothing of the one before stays.
		model.channel = ""; model.topic = ""; model.threadOf = ""; model.newTopic = ""; model.messages = []; model.topics = []; model.receipts = [];
		model.seen.clear(); model.marked.clear();
	}
	if (!root.querySelector(".app")) {
		root.replaceChildren(h("div", { class: "app" },
			h("nav", { class: "side" }, h("div", { class: "org", id: "org" }),
				h("input", { class: "find", type: "search", placeholder: "Search (Ctrl+F)", onkeydown: (e: KeyboardEvent) => {
					if (e.key === "Enter") { const field = e.target as HTMLInputElement; search(field.value); field.value = ""; }
				} }),
				h("div", { class: "channels", id: "channels" }),
				h("button", { class: "add", onclick: () => void newChannel() }, "+ New channel"),
				h("div", { class: "status", id: "status" })),
			h("main", { class: "main" }, h("div", { class: "header", id: "header" }),
				h("div", { class: "messages", id: "messages", onscroll: onScroll }),
				h("div", { class: "composer", ondragover: (e: DragEvent) => e.preventDefault(), ondrop: onDrop },
					h("div", { class: "typing", id: "typing", "aria-live": "polite" }),
					h("div", { class: "pending", id: "pending" }),
					h("textarea", { id: "composer", rows: 1, onkeydown: onComposerKey, oninput: (e: Event) => { fitComposer(e.target as HTMLTextAreaElement); typed((e.target as HTMLTextAreaElement).value); } }),
					h("input", { type: "file", id: "attach", multiple: true, hidden: true, onchange: (e: Event) => { const input = e.target as HTMLInputElement; void uploadAll(input.files); input.value = ""; } }),
					h("button", { class: "clip", title: "Attach files (or drop them here)", onclick: () => ($("attach") as HTMLInputElement).click() }, "📎"),
					h("div", { class: "hint" }, "Enter sends · Shift+Enter starts a line · Ctrl+K switches · Ctrl+F searches · Alt+↑↓ channels · Esc leaves a thread"))),
			h("aside", { class: "panel", id: "panel" })));
		loadDraft();
	}
	drawSidebar();
	drawHeader();
	drawMessages();
	drawPanel();
	drawTyping();
	drawStatus();
}

function sidebarOrder(): ClientapiChannel[] {
	const byName = (a: ClientapiChannel, b: ClientapiChannel) => a.name.localeCompare(b.name);
	const top = channels().filter((c) => !c.groupId && !c.direct).sort(byName);
	const grouped: ClientapiChannel[] = [];
	for (const group of [...(model.state?.groups ?? [])].sort((a, b) => a.name.localeCompare(b.name))) {
		grouped.push(...channels().filter((c) => c.groupId === group.id).sort(byName));
	}
	const direct = channels().filter((c) => c.direct).sort((a, b) => directName(a).localeCompare(directName(b)));
	return [...top, ...grouped, ...direct];
}

function channelButton(channel: ClientapiChannel, indent: boolean): HTMLElement {
	const muted = levelOf(channel.id) === "none";
	const classes = ["channel", indent && "indent", channel.member && "member", channel.unread > 0 && channel.member && !muted && "unread", channel.id === model.channel && "active", muted && "muted"];
	const others = (channel.members ?? []).filter((id) => id !== model.state?.me.id);
	const dot = channel.direct && others.length === 1 ? presenceDot(others[0]) : null;
	return h("button", { class: classes.filter(Boolean).join(" "), onclick: () => open(channel.id), title: channel.purpose ?? "" },
		dot, h("span", { class: "name" }, title(channel) + (muted ? " (muted)" : "")),
		channel.mentions > 0 && channel.member ? h("span", { class: "badge mention" }, "@" + channel.mentions)
			: channel.unread > 0 && channel.member && !muted ? h("span", { class: "badge" }, String(channel.unread)) : null);
}

function drawSidebar(): void {
	const state = model.state!;
	$("org").replaceChildren(state.known ? state.org.name : "comms-chat-team",
		h("span", { class: "me" }, h("span", { class: "dot " + state.connection.state }), state.known ? "@" + state.me.handle : state.connection.state,
			state.known ? h("button", { class: "receipts", title: "Read receipts: who saw what. Click to switch.", onclick: () => void toggleReceipts() },
				state.me.noReceipts ? "receipts off" : "receipts on") : null,
			state.known ? h("button", { class: "receipts", title: "Add a passkey: sign in with this device's lock, or a security key", onclick: () => void addPasskey() },
				"+ passkey") : null,
			state.known ? h("button", { class: "receipts", id: "account", title: "Your profile, how you sign in, your devices, do not disturb", onclick: () => void account() },
				"Account") : null,
			state.known && (state.me.role === "owner" || state.me.role === "admin") ? h("button", { class: "receipts", id: "admin", title: "People, invites, channels, bridges, the org", onclick: () => openAdmin("people") },
				"Admin") : null));
	const list: Child[] = [h("div", { class: "section" }, "Channels")];
	for (const channel of channels().filter((c) => !c.groupId && !c.direct).sort((a, b) => a.name.localeCompare(b.name))) list.push(channelButton(channel, false));
	for (const group of [...(state.groups ?? [])].sort((a, b) => a.name.localeCompare(b.name))) {
		list.push(h("div", { class: "section" }, "▾ " + group.name));
		for (const channel of channels().filter((c) => c.groupId === group.id).sort((a, b) => a.name.localeCompare(b.name))) list.push(channelButton(channel, true));
	}
	list.push(h("div", { class: "section" }, "Direct messages", h("button", { class: "plus", title: "New direct message (Ctrl+O)", onclick: () => void newDirect() }, "+")));
	for (const channel of channels().filter((c) => c.direct).sort((a, b) => directName(a).localeCompare(directName(b)))) list.push(channelButton(channel, false));
	$("channels").replaceChildren(...list.filter((c): c is Node => c instanceof Node));
}

function drawHeader(): void {
	const channel = current();
	const header = $("header");
	if (!channel) { header.replaceChildren(h("h1", {}, model.state?.known ? "No channel yet" : "Waiting for the server…")); return; }
	let heading = title(channel);
	const topic = topicById(model.topic);
	if (topic) heading += " › " + topic.title + (topic.resolved ? " ✔" : "");
	else if (model.threadOf) heading += " › new thread";
	else if (model.newTopic) heading += " › " + model.newTopic + " (new)";
	const bridged = !!channel.bridge, publicMode = bridged && isPublic(channel);
	header.replaceChildren(h("h1", {}, heading), h("span", { class: "purpose" }, channel.purpose ?? ""),
		h("span", { class: "actions" },
			bridged ? h("button", { class: "mode" + (publicMode ? " public" : ""), onclick: togglePublic, title: "Ctrl+P" },
				publicMode ? `⇄ Public replies on ${platformOf(channel)}` : "Internal notes") : null,
			!channel.member && !channel.private ? h("button", { onclick: () => void join() }, "Join") : null,
			h("button", { id: "channel-settings", title: "Name, purpose, notifications, members", onclick: () => channelSettings() }, "Settings"),
			topic ? h("button", { onclick: () => void client.UpdateTopic({ id: topic.id, resolved: !topic.resolved }) }, topic.resolved ? "Reopen" : "Resolve") : null,
			!whole() ? h("button", { onclick: () => open(model.channel) }, "Back to #" + channel.name) : null));
	const composer = $("composer") as HTMLTextAreaElement;
	composer.closest(".composer")?.classList.toggle("public", publicMode);
	composer.closest(".composer")?.setAttribute("data-mode", bridged ? (publicMode ? `Public on ${platformOf(channel)}: everyone there sees this` : "Internal note: the team only") : "");
	composer.placeholder = topic ? `Reply in ${topic.rootId ? "the thread" : "the topic"} ${topic.title}`
		: model.threadOf ? "Reply in a new thread" : model.newTopic ? `First message of ${model.newTopic}`
			: channel.direct ? `Message ${directName(channel)}`
				: channel.topics === "required" ? `Message #${channel.name} (asks for a topic)` : `Message #${channel.name}`;
}

function drawMessages(): void {
	const list = $("messages");
	const follow = atBottom();
	const channel = current();
	if (!channel) { list.replaceChildren(h("div", { class: "empty" }, "Make a channel to start: + New channel.")); return; }
	if (!channel.member && channel.private) { list.replaceChildren(h("div", { class: "empty" }, "This channel is private.")); return; }
	const threads = new Map(model.topics.filter((t) => t.rootId).map((t) => [t.rootId!, t]));
	const rows: Node[] = [];
	if (model.more && whole()) rows.push(h("div", { class: "empty" }, "Older messages load as you scroll up."));
	const thread = topicById(model.topic);
	const root = thread?.rootId ? model.seen.get(thread.rootId) : undefined;
	if (root) rows.push(messageRow(root, false, "", undefined, true));
	let previous: Message | undefined;
	let newLineDrawn = false;
	for (const message of model.messages) {
		let tag = "";
		if (whole() && message.topicId) {
			const topic = topicById(message.topicId);
			if (topic?.rootId) continue; // a thread's reply: under its root, as a count
			if (topic) tag = topic.title;
		}
		if (model.threadOf && message.id !== model.threadOf) continue;
		if (whole() && !newLineDrawn && model.firstUnread > 0 && message.seq >= model.firstUnread) {
			rows.push(h("div", { class: "newline" }, h("span", {}, "new")));
			newLineDrawn = true;
			previous = undefined;
		}
		const grouped = previous && previous.authorId === message.authorId && !tag
			&& new Date(message.created).getTime() - new Date(previous.created).getTime() < 5 * 60_000;
		rows.push(messageRow(message, !!grouped, tag, whole() ? threads.get(message.id) : undefined));
		previous = message;
	}
	// Who saw the newest message.
	const last = model.messages[model.messages.length - 1];
	if (last && previous === last) {
		const who = seenBy(last);
		if (who.length) rows.push(h("div", { class: "seen" }, "✓ Seen by " + who.map(nameOf).join(", ")));
	}
	for (const out of model.state?.outbox ?? []) {
		if (out.message.channelId === channel.id && inView(out)) rows.push(outboxRow(out));
	}
	if (!rows.length) rows.push(h("div", { class: "empty" }, channel.member ? "No messages yet." : `You are not in #${channel.name}: Join to post.`));
	list.replaceChildren(...rows);
	if (follow) scrollToBottom();
}

// topicUnread reports whether a topic has messages after the user's read
// pointers: its channel's and its own (clientapi's State.Unread).
function topicUnread(topic: Topic): boolean {
	const state = model.state;
	if (!state?.channels?.find((c) => c.id === topic.channelId)?.member) return false;
	let read = 0;
	for (const r of state.reads ?? []) {
		if (r.channelId === topic.channelId && (!r.topicId || r.topicId === topic.id)) read = Math.max(read, r.lastReadSeq);
	}
	return topic.lastSeq > read;
}

// seenBy returns who, besides its author and the user, read as far as a
// message, as the receipts tell.
function seenBy(message: Message): string[] {
	const who: string[] = [];
	for (const r of model.receipts) {
		const seen = r.channelId === message.channelId && r.seq >= message.seq && (!r.topicId || r.topicId === message.topicId);
		if (seen && r.userId !== message.authorId && r.userId !== model.state?.me.id && !who.includes(r.userId)) who.push(r.userId);
	}
	return who;
}

// toggleReceipts switches the user's read receipts: off, they send none and are shown none.
async function toggleReceipts(): Promise<void> {
	const send = !!model.state?.me.noReceipts;
	try {
		await client.SendReceipts(send);
		toast(send ? "Read receipts on: people see what you read, you see what they read." : "Read receipts off: you send none, and see none.");
	} catch (error) { toast("Not switched: " + reason(error)); }
}

// proveItIsYou is what the server wants before a change to how the user
// signs in: their password, or, when they have none, one of their passkeys
// (a check over their own); undefined when they cancelled.
async function proveItIsYou(why: string): Promise<Reauth | undefined> {
	const methods = await client.SignInMethods();
	if (methods.password) {
		const password = await askSecret(why, "Your password");
		return password === "" ? undefined : { password };
	}
	if ((methods.passkeys ?? []).length === 0) return {};
	const check = await client.BeginPasskeyCheck();
	const options = PublicKeyCredential.parseRequestOptionsFromJSON(JSON.parse(check.options));
	const credential = await navigator.credentials.get({ publicKey: options });
	if (!(credential instanceof PublicKeyCredential)) throw new Error("no passkey answered");
	return { passkey: { ceremony: check.ceremony, response: JSON.stringify(credential.toJSON()) } };
}

// addPasskey registers a passkey for the user (WebAuthn, in this browser),
// once they proved it is them: the server's options, the browser's
// credential, back to the server. The server checks the page's origin is
// one its settings name.
async function addPasskey(): Promise<void> {
	if (!window.PublicKeyCredential || !PublicKeyCredential.parseCreationOptionsFromJSON) {
		toast("This browser has no passkeys (WebAuthn's JSON methods).");
		return;
	}
	try {
		const reauth = await proveItIsYou("Add a passkey");
		if (!reauth) return;
		const start = await client.BeginPasskey(reauth);
		const options = PublicKeyCredential.parseCreationOptionsFromJSON(JSON.parse(start.options));
		const credential = await navigator.credentials.create({ publicKey: options });
		if (!(credential instanceof PublicKeyCredential)) throw new Error("no passkey made");
		const name = prompt("A name for this passkey:", "passkey") ?? "passkey";
		const added = await client.FinishPasskey({ ceremony: start.ceremony, response: JSON.stringify(credential.toJSON()), name });
		toast(`Passkey "${added.name}" added.`);
	} catch (error) { toast("No passkey added: " + reason(error)); }
}

// richText is a message's Markdown as the client daemon rendered it (safe:
// no raw HTML, no unsafe links), its links opening a tab of their own.
function richText(message: Message): HTMLElement {
	const box = h("div", { class: "text rich" });
	box.innerHTML = message.html ?? "";
	for (const a of box.querySelectorAll("a")) { a.target = "_blank"; a.rel = "noopener noreferrer"; }
	if (message.edited) {
		const last = box.lastElementChild;
		(last?.tagName === "P" ? last : box).append(h("span", { class: "edited" }, " (edited)"));
	}
	return box;
}

function messageRow(message: Message, grouped: boolean, tag: string, thread: Topic | undefined, root = false): HTMLElement {
	const text = message.deleted ? "(deleted)" : message.text + (message.edited ? " (edited)" : "");
	const gutter = grouped
		? h("div", { class: "time-gutter" }, clockTime(message.created))
		: h("div", { class: "avatar", style: `background:${avatarColor(message.authorId)}` }, nameOf(message.authorId).slice(0, 1).toUpperCase());
	const mentionsMe = (message.mentions ?? []).includes(model.state?.me.id ?? "");
	return h("div", { class: "message" + (message.deleted ? " deleted" : "") + (root ? " root" : "") + (mentionsMe ? " mention" : ""), "data-id": message.id },
		gutter,
		h("div", {},
			grouped ? null : h("div", {}, h("span", { class: "who" }, nameOf(message.authorId)), h("span", { class: "when" }, "@" + handleOf(message.authorId) + " · " + clockTime(message.created)),
				tag ? h("span", { class: "tag" }, "‹" + tag + "›") : null,
				message.public ? (message.externalUrl
					? h("a", { class: "public-badge", href: message.externalUrl, target: "_blank", rel: "noopener" }, "⇄ public")
					: h("span", { class: "public-badge" }, "⇄ public")) : null,
				message.awaitingApproval ? h("button", { class: "public-badge awaiting", title: "Send the agent's message to the platform", onclick: () => void approve(message) }, "⧗ awaiting approval · Approve") : null),
			message.html && !message.deleted ? richText(message) : text ? h("div", { class: "text" }, text) : null,
			(message.files ?? []).length ? h("div", { class: "files" }, ...(message.files ?? []).map(fileView)) : null,
			(message.reactions ?? []).length ? h("div", { class: "reactions" }, ...(message.reactions ?? []).map((r) => {
				const users = r.users ?? [];
				const mine = users.includes(model.state?.me.id ?? "");
				return h("button", { class: "chip" + (mine ? " mine" : ""), title: users.map(nameOf).join(", "), onclick: () => void react(message, r.emoji) }, `${r.emoji} ${users.length}`);
			})) : null,
			thread ? h("div", { class: "note" }, h("button", { onclick: () => open(model.channel, thread.id) }, `↳ ${thread.replies} ${thread.replies === 1 ? "reply" : "replies"}`)) : null),
		!message.deleted ? h("div", { class: "tools" },
			h("button", { onclick: () => void react(message, "👍"), title: "React with 👍" }, "👍"),
			h("button", { onclick: () => void reactWith(message), title: "React" }, "☺+"),
			whole() ? h("button", { onclick: () => openThread(message), title: "Reply in thread" }, "↳ Reply") : null,
			message.authorId === model.state?.me.id ? h("button", { onclick: () => void edit(message), title: "Edit" }, "Edit") : null,
			message.authorId === model.state?.me.id || model.state?.me.role === "owner" || model.state?.me.role === "admin"
				? h("button", { onclick: () => void remove(message), title: "Delete" }, "Delete") : null) : null);
}

// react adds an emoji to a message, or takes the user's away.
async function react(message: Message, emoji: string): Promise<void> {
	const mine = (message.reactions ?? []).some((r) => r.emoji === emoji && (r.users ?? []).includes(model.state?.me.id ?? ""));
	try { await client.React({ messageId: message.id, emoji, remove: mine }); } catch (error) { toast("No reaction: " + reason(error)); }
}

// approve sends an agent's message awaiting approval to the platform.
async function approve(message: Message): Promise<void> {
	if (!confirm(`Send the agent's message to the platform, public?\n\n${message.text.slice(0, 200)}`)) return;
	try { await client.Approve(message.id); } catch (error) { toast("Not approved: " + reason(error)); }
}

async function reactWith(message: Message): Promise<void> {
	const emoji = await ask("React", "an emoji: 👍 🎉 ✅ 👀 ❤️ or :name:");
	if (emoji) await react(message, emoji);
}

async function edit(message: Message): Promise<void> {
	const text = await ask("Edit message", "the message", message.text);
	if (!text || text === message.text) return;
	try { await client.Edit({ id: message.id, text }); } catch (error) { toast("Not edited: " + reason(error)); }
}

async function remove(message: Message): Promise<void> {
	if (!confirm(`Delete the message for everyone?\n\n${message.text.slice(0, 200)}`)) return;
	try { await client.Delete(message.id); } catch (error) { toast("Not deleted: " + reason(error)); }
}

// editLast edits the user's last message on the screen.
function editLast(): boolean {
	const me = model.state?.me.id;
	for (let i = model.messages.length - 1; i >= 0; i--) {
		const m = model.messages[i];
		if (whole() && m.topicId && topicById(m.topicId)?.rootId) continue;
		if (m.authorId === me && !m.deleted) { void edit(m); return true; }
	}
	return false;
}

// --- files

function sizeText(n: number): string {
	if (n < 1000) return `${n} B`;
	const units = ["kB", "MB", "GB"];
	let value = n, unit = -1;
	while (value >= 1000 && unit < units.length - 1) { value /= 1000; unit++; }
	return `${value.toFixed(value < 10 ? 1 : 0)} ${units[unit]}`;
}

// blobURL reads a file through the client daemon, once, as an object URL.
async function blobURL(file: File): Promise<string> {
	const known = model.blobs.get(file.id);
	if (known) return known;
	const stream = await client.Download(file.id);
	const bytes = await stream.readAll();
	const url = URL.createObjectURL(new Blob([bytes as BlobPart], { type: file.contentType }));
	model.blobs.set(file.id, url);
	return url;
}

async function saveFile(file: File): Promise<void> {
	try {
		const link = h("a", { href: await blobURL(file), download: file.name });
		document.body.append(link);
		link.click();
		link.remove();
	} catch (error) { toast("Not downloaded: " + reason(error)); }
}

function fileView(file: File): HTMLElement {
	if (file.contentType.startsWith("image/") && file.size < 8_000_000) {
		const image = h("img", { class: "preview", alt: file.name, title: file.name + " — click to download", onclick: () => void saveFile(file) });
		void blobURL(file).then((url) => { image.src = url; }).catch(() => image.replaceWith(fileChip(file)));
		return image;
	}
	return fileChip(file);
}

function fileChip(file: File): HTMLElement {
	return h("button", { class: "file", title: "Download", onclick: () => void saveFile(file) }, `📎 ${file.name}`, h("span", { class: "size" }, sizeText(file.size)));
}

async function uploadAll(files: FileList | null | undefined): Promise<void> {
	const channel = current();
	if (!channel || !files) return;
	if (!channel.member) { toast(`Join #${channel.name} first.`); return; }
	for (const f of Array.from(files)) {
		try {
			const kept = await client.Upload({ channelId: channel.id, name: f.name, contentType: f.type || undefined }, f.stream() as ReadableStream<Uint8Array>);
			model.pending.push(kept);
			drawPending();
		} catch (error) { toast(`${f.name} not attached: ${reason(error)}`); }
	}
	focusComposer();
}

function onDrop(event: DragEvent): void {
	event.preventDefault();
	void uploadAll(event.dataTransfer?.files);
}

function drawPending(): void {
	const area = document.getElementById("pending");
	if (!area) return;
	area.replaceChildren(...model.pending.map((f, i) => h("span", { class: "file" }, `📎 ${f.name}`, h("span", { class: "size" }, sizeText(f.size)),
		h("button", { class: "remove", title: "Leave out", onclick: () => { model.pending.splice(i, 1); drawPending(); } }, "×"))));
}

function outboxRow(out: OutboxItem): HTMLElement {
	const me = model.state!.me;
	const failed = out.state === "failed";
	return h("div", { class: "message pending" },
		h("div", { class: "avatar", style: `background:${avatarColor(me.id)};opacity:.5` }, (me.name || me.handle).slice(0, 1).toUpperCase()),
		h("div", {}, h("div", {}, h("span", { class: "who" }, me.name || me.handle)),
			h("div", { class: "text" }, out.message.text),
			failed
				? h("div", { class: "note bad" }, "✗ Not sent: " + (out.error ?? ""),
					h("button", { onclick: () => void client.Retry(out.clientMsgId) }, "Retry"),
					h("button", { onclick: () => void client.Discard(out.clientMsgId) }, "Discard"))
				: h("div", { class: "note" }, "… sending")));
}

function inView(out: OutboxItem): boolean {
	const m = out.message;
	if (model.topic) {
		const topic = topicById(model.topic);
		return m.topicId === model.topic || !!topic && ((!!topic.rootId && m.threadOf === topic.rootId) || (m.topicTitle ?? "").toLowerCase() === topic.title.toLowerCase());
	}
	if (model.threadOf) return m.threadOf === model.threadOf;
	if (model.newTopic) return (m.topicTitle ?? "").toLowerCase() === model.newTopic.toLowerCase();
	return !m.threadOf;
}

function drawPanel(): void {
	const channel = current();
	const panel = $("panel");
	if (!channel) { panel.replaceChildren(); return; }
	const label = channel.topics === "required" ? "Topics" : "Threads";
	const rows: Node[] = [h("button", { class: "topic" + (whole() ? " active" : ""), onclick: () => open(channel.id) }, h("span", { class: "title" }, channel.direct ? "All messages" : "All of #" + channel.name))];
	for (const topic of model.topics) {
		const unread = topicUnread(topic);
		const mark = unread ? "● " : topic.resolved ? "✔ " : topic.rootId ? "↳ " : "• ";
		rows.push(h("button", { class: "topic" + (topic.id === model.topic ? " active" : "") + (unread ? " unread" : ""), onclick: () => open(channel.id, topic.id) },
			h("span", { class: "title" }, mark + topic.title), h("span", { class: "count" }, String(topic.replies))));
	}
	panel.replaceChildren(h("h2", {}, label, channel.member ? h("button", { class: "small", onclick: () => void newTopic() }, "+ Topic") : null),
		h("div", { class: "topics" }, ...rows));
}

function drawStatus(): void {
	const state = model.state!;
	const c = state.connection;
	const words: Record<string, string> = { online: "online", syncing: "catching up", offline: "offline: no server set up", connecting: "connecting", "signed-out": "signed out" };
	let text = words[c.state] ?? c.state;
	if (c.state === "connecting" && c.error) text += ` (${c.error})`;
	if (c.state === "online") {
		const mine = model.presence.get(state.me.id);
		if (mine && mine !== "online") text += ` (${presenceWords(mine)})`;
		const quiet = quietWords();
		if (quiet) text += " · " + quiet;
	}
	const outbox = state.outbox ?? [];
	const failed = outbox.filter((o) => o.state === "failed").length, pending = outbox.length - failed;
	if (pending) text += ` · ${pending} sending`;
	if (failed) text += ` · ${failed} not sent`;
	const askNotify = "Notification" in window && Notification.permission === "default"
		? h("button", { class: "allow", onclick: () => void Notification.requestPermission().then(() => drawStatus()) }, "Allow notifications") : null;
	$("status").replaceChildren(h("span", { class: "dot " + c.state }), text, ...(askNotify ? [askNotify] : []));
	const mentions = channels().reduce((sum, ch) => sum + (ch.member ? ch.mentions : 0), 0);
	document.title = (mentions ? `(${mentions}) ` : "") + (state.known ? state.org.name + " · " : "") + "comms-chat-team";
}

function scrollToBottom(): void {
	const list = document.getElementById("messages");
	if (list) list.scrollTop = list.scrollHeight;
}

function onScroll(): void {
	const list = $("messages");
	if (list.scrollTop < 60) void loadOlder();
	if (atBottom()) markRead();
}

function fitComposer(composer: HTMLTextAreaElement): void {
	composer.style.height = "auto";
	composer.style.height = composer.scrollHeight + "px";
}

function focusComposer(): void { (document.getElementById("composer") as HTMLTextAreaElement | null)?.focus(); }

function onComposerKey(event: KeyboardEvent): void {
	const composer = event.target as HTMLTextAreaElement;
	if (event.key === "ArrowUp" && composer.value === "" && editLast()) { event.preventDefault(); return; }
	if (event.key === "Enter" && !event.shiftKey && !event.altKey && !event.isComposing) {
		event.preventDefault();
		void send((event.target as HTMLTextAreaElement).value);
	}
}

// --- dialogs

function dialog(title: string, body: Node[], buttons: { label: string; primary?: boolean; run: () => void }[]): HTMLDialogElement {
	const element = h("dialog", {}, h("h3", {}, title), ...body,
		h("div", { class: "buttons" }, ...buttons.map((b) => h("button", { class: b.primary ? "primary" : "", onclick: b.run }, b.label))));
	element.addEventListener("close", () => { element.remove(); focusComposer(); });
	document.body.append(element);
	element.showModal();
	return element;
}

function ask(title: string, placeholder: string, value = ""): Promise<string> {
	return new Promise((resolve) => {
		const input = h("input", { type: "text", placeholder, value });
		let answered = false;
		const done = (value: string) => { if (!answered) { answered = true; resolve(value.trim()); } box.close(); };
		input.addEventListener("keydown", (e) => { if (e.key === "Enter") { e.preventDefault(); done(input.value); } });
		const box = dialog(title, [input], [{ label: "Cancel", run: () => done("") }, { label: "Start", primary: true, run: () => done(input.value) }]);
		box.addEventListener("close", () => { if (!answered) { answered = true; resolve(""); } });
		input.focus();
	});
}

// askSecret asks for a password, as typed (not trimmed); "" when cancelled.
function askSecret(title: string, placeholder: string): Promise<string> {
	return new Promise((resolve) => {
		const input = h("input", { type: "password", placeholder, autocomplete: "current-password" });
		let answered = false;
		const done = (value: string) => { if (!answered) { answered = true; resolve(value); } box.close(); };
		input.addEventListener("keydown", (e) => { if (e.key === "Enter") { e.preventDefault(); done(input.value); } });
		const box = dialog(title, [input], [{ label: "Cancel", run: () => done("") }, { label: "Continue", primary: true, run: () => done(input.value) }]);
		box.addEventListener("close", () => { if (!answered) { answered = true; resolve(""); } });
		input.focus();
	});
}

async function newTopic(): Promise<void> {
	const title = await ask("New topic", "Title");
	if (!title) return;
	const existing = model.topics.find((t) => !t.rootId && t.title.toLowerCase() === title.toLowerCase());
	if (existing) open(model.channel, existing.id); else open(model.channel, "", "", title);
}

function newChannel(): void {
	const name = h("input", { type: "text", placeholder: "name" });
	const isPrivate = h("input", { type: "checkbox" });
	const required = h("input", { type: "checkbox" });
	const create = async () => {
		const value = name.value.trim().replace(/^#/, "");
		if (!value) return;
		box.close();
		try {
			const made = await client.CreateChannel({ name: value, private: isPrivate.checked, topics: required.checked ? "required" : "optional", groupId: current()?.groupId || undefined });
			await reload();
			open(made.id);
		} catch (error) { toast("Not made: " + reason(error)); }
	};
	name.addEventListener("keydown", (e) => { if (e.key === "Enter") void create(); });
	const box = dialog("New channel", [name, h("label", {}, isPrivate, " Private: members only"), h("label", {}, required, " Every message in a topic")],
		[{ label: "Cancel", run: () => box.close() }, { label: "Create", primary: true, run: () => void create() }]);
	name.focus();
}

function newDirect(): void {
	const people = h("input", { type: "text", placeholder: "@handle, @handle", list: "handles" });
	const handles = h("datalist", { id: "handles" }, ...(model.state?.users ?? []).filter((u) => u.id !== model.state?.me.id).map((u) => h("option", { value: "@" + u.handle }, u.name)));
	const start = async () => {
		const ids: string[] = [], unknown: string[] = [];
		for (const word of people.value.split(/[\s,]+/).filter(Boolean)) {
			const user = model.state?.users?.find((u) => u.handle.toLowerCase() === word.replace(/^@/, "").toLowerCase());
			if (user) ids.push(user.id); else unknown.push(word);
		}
		if (unknown.length) { toast("No one is " + unknown.join(", ")); return; }
		if (!ids.length) return;
		box.close();
		try {
			const channel = await client.OpenDirect(ids);
			await reload();
			open(channel.id);
		} catch (error) { toast("Not opened: " + reason(error)); }
	};
	people.addEventListener("keydown", (e) => { if (e.key === "Enter") { e.preventDefault(); void start(); } });
	const box = dialog("New direct message", [people, handles], [{ label: "Cancel", run: () => box.close() }, { label: "Open", primary: true, run: () => void start() }]);
	people.focus();
}

function switcher(): void {
	const filter = h("input", { type: "text", placeholder: "Jump to a channel" });
	const list = h("div", { class: "switch-list" });
	let shown: ClientapiChannel[] = [];
	let chosen = 0;
	const fill = () => {
		const typed = filter.value.replace(/^#/, "").toLowerCase();
		shown = sidebarOrder().filter((c) => (c.direct ? directName(c) : c.name).toLowerCase().includes(typed.replace(/^@/, "")));
		chosen = Math.min(chosen, Math.max(shown.length - 1, 0));
		list.replaceChildren(...shown.map((c, i) => h("button", { class: i === chosen ? "chosen" : "", onclick: () => go(i) },
			title(c) + (c.unread > 0 ? `  (${c.unread})` : ""))));
	};
	const go = (index: number) => { const target = shown[index]; box.close(); if (target) open(target.id); };
	filter.addEventListener("input", () => { chosen = 0; fill(); });
	filter.addEventListener("keydown", (e) => {
		if (e.key === "ArrowDown") { chosen = Math.min(chosen + 1, shown.length - 1); fill(); e.preventDefault(); }
		if (e.key === "ArrowUp") { chosen = Math.max(chosen - 1, 0); fill(); e.preventDefault(); }
		if (e.key === "Enter") { e.preventDefault(); go(chosen); }
	});
	const box = dialog("Switch to", [filter, list], []);
	fill();
	filter.focus();
}

// snippetNodes draws a search hit's snippet, its words found marked.
function snippetNodes(snippet: string): Node[] {
	const nodes: Node[] = [];
	snippet.replace(/\n/g, " ").split("\x02").forEach((part, i) => {
		const end = part.indexOf("\x03");
		if (i === 0 || end < 0) { nodes.push(document.createTextNode(part)); return; }
		nodes.push(h("mark", {}, part.slice(0, end)), document.createTextNode(part.slice(end + 1)));
	});
	return nodes;
}

function search(initial = ""): void {
	const query = h("input", { type: "text", placeholder: "words, from:@handle, in:#channel, before:2026-11-03", value: initial });
	const note = h("div", { class: "search-note" }, "Enter searches.");
	const list = h("div", { class: "search-list" });
	const run = async () => {
		note.textContent = "Searching…";
		try {
			const results = await client.Search({ query: query.value, limit: 100 });
			const hits = results.hits ?? [];
			note.textContent = hits.length === 0 ? "Nothing found." : results.more ? `The newest ${hits.length} found; more with other words.` : `${hits.length} found.`;
			list.replaceChildren(...hits.map((hit) => h("button", {
				onclick: () => { box.close(); open(hit.message.channelId, hit.message.topicId ?? ""); },
			}, h("span", { class: "where" }, "#" + (channels().find((c) => c.id === hit.message.channelId)?.name ?? "") + " · " + nameOf(hit.message.authorId) + " · " + clockTime(hit.message.created)),
				h("span", { class: "snippet" }, ...snippetNodes(hit.snippet)))));
		} catch (error) { note.textContent = reason(error); }
	};
	query.addEventListener("keydown", (e) => { if (e.key === "Enter") { e.preventDefault(); void run(); } });
	const box = dialog("Search", [query, note, list], []);
	box.classList.add("search");
	query.focus();
	if (initial) void run();
}

async function join(): Promise<void> {
	const channel = current();
	if (!channel) return;
	try { await client.JoinChannel(channel.id); await reload(); } catch (error) { toast("Not joined: " + reason(error)); }
}

document.addEventListener("keydown", (event) => {
	if (ended || document.querySelector("dialog[open]")) return;
	if (model.admin) { if (event.key === "Escape") { event.preventDefault(); closeAdmin(); } return; }
	if ((event.ctrlKey || event.metaKey) && event.key.toLowerCase() === "k") { event.preventDefault(); switcher(); }
	else if ((event.ctrlKey || event.metaKey) && event.key.toLowerCase() === "f") { event.preventDefault(); search(); }
	else if ((event.ctrlKey || event.metaKey) && event.key.toLowerCase() === "o") { event.preventDefault(); newDirect(); }
	else if ((event.ctrlKey || event.metaKey) && event.key.toLowerCase() === "p") { event.preventDefault(); togglePublic(); }
	else if (event.altKey && event.key === "ArrowDown") { event.preventDefault(); step(1, false); }
	else if (event.altKey && event.key === "ArrowUp") { event.preventDefault(); step(-1, false); }
	else if (event.altKey && event.key.toLowerCase() === "a") { event.preventDefault(); step(1, true); }
	else if (event.key === "Escape" && !whole()) { event.preventDefault(); open(model.channel); }
});
document.addEventListener("visibilitychange", () => { if (!ended) markRead(); });

// --- presence, typing and notification levels

function presenceWords(state: string | undefined): string {
	return state === "online" ? "online" : state === "away" ? "away" : state === "busy" ? "do not disturb" : "offline";
}

// presenceDot is how a user is there: a dot, its words for screen readers.
function presenceDot(userId: string): HTMLElement {
	const state = model.presence.get(userId) ?? "offline";
	return h("span", { class: "presence " + state, title: presenceWords(state), role: "img", "aria-label": presenceWords(state) });
}

function levelOf(channelId: string): string { return model.state?.prefs?.notify?.[channelId] ?? ""; }

// quietWords says how do-not-disturb stands: "" when off.
function quietWords(): string {
	const dnd = model.state?.prefs?.doNotDisturb;
	if (!dnd?.on) return "";
	if (!dnd.until) return "do not disturb";
	const until = new Date(dnd.until);
	if (until.getTime() <= Date.now()) return "";
	return "do not disturb until " + until.toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" });
}

// drawTyping says who is typing in the conversation open.
function drawTyping(): void {
	const line = document.getElementById("typing");
	if (!line) return;
	const who: string[] = [];
	for (const t of model.typing) {
		if (t.channelId !== model.channel || (model.topic && t.topicId !== model.topic)) continue;
		const name = "@" + handleOf(t.userId ?? "");
		if (!who.includes(name)) who.push(name);
	}
	line.textContent = who.length === 0 ? "" : who.length === 1 ? `${who[0]} is typing…` : who.length === 2 ? `${who[0]} and ${who[1]} are typing…`
		: who.length === 3 ? `${who[0]}, ${who[1]} and ${who[2]} are typing…` : `${who.length} people are typing…`;
}

// typed tells the daemon the user is typing, every 3 seconds at most
// (half of chatapi.TypingFor).
let lastTyping = 0;
function typed(text: string): void {
	const channel = current();
	if (!text || !channel?.member || Date.now() - lastTyping < 3000) return;
	lastTyping = Date.now();
	void client.Typing({ channelId: channel.id, topicId: model.topic || undefined }).catch(() => undefined);
}

const levels: [string, string][] = [["", "Default: mentions and direct messages"], ["all", "Every message"], ["mentions", "Mentions only"], ["none", "Nothing (muted)"]];

// channelSettings opens the channel open's settings: name, purpose,
// notifications, archived, members (added by handle), leaving or joining.
function channelSettings(): void {
	const channel = current();
	if (!channel) return;
	const body: Node[] = [];
	const name = h("input", { type: "text", value: channel.name, "aria-label": "Name" });
	const purpose = h("input", { type: "text", value: channel.purpose ?? "", placeholder: "what the channel is for", "aria-label": "Purpose" });
	if (!channel.direct) body.push(h("label", {}, "Name", name), h("label", {}, "Purpose", purpose));
	const level = levelOf(channel.id);
	const radios = levels.map(([value, words]) => h("input", { type: "radio", name: "notify", value, checked: value === level }));
	body.push(h("fieldset", { class: "levels" }, h("legend", {}, "Notifications"), ...radios.map((radio, i) => h("label", {}, radio, " " + levels[i][1]))));
	const archived = h("input", { type: "checkbox", checked: !!channel.archived });
	if (!channel.direct) body.push(h("label", {}, archived, " Archived: kept, read-only"));
	const members = (channel.members ?? []).map((id) => h("span", { class: "member" }, presenceDot(id), "@" + handleOf(id)));
	body.push(h("div", { class: "members" }, `Members (${members.length}): `, ...members));
	const add = h("input", { type: "text", placeholder: "Add: @handle, @handle", "aria-label": "Add members", list: "add-handles" });
	const addHandles = h("datalist", { id: "add-handles" }, ...(model.state?.users ?? []).filter((u) => !(channel.members ?? []).includes(u.id)).map((u) => h("option", { value: "@" + u.handle }, u.name)));
	if (channel.member && !channel.direct) body.push(add, addHandles);
	const save = async () => {
		box.close();
		try {
			const update: { id: string; name?: string; purpose?: string; archived?: boolean } = { id: channel.id };
			const typedName = name.value.trim().replace(/^#/, ""), typedPurpose = purpose.value.trim();
			if (!channel.direct && typedName && typedName !== channel.name) update.name = typedName;
			if (!channel.direct && typedPurpose !== (channel.purpose ?? "")) update.purpose = typedPurpose;
			if (!channel.direct && archived.checked !== !!channel.archived) update.archived = archived.checked;
			if (Object.keys(update).length > 1) await client.UpdateChannel(update);
			const chosen = radios.find((r) => r.checked)?.value ?? "";
			if (chosen !== level) await client.SetNotify({ channelId: channel.id, level: chosen });
			const ids: string[] = [], unknown: string[] = [];
			for (const word of add.value.split(/[\s,]+/).filter(Boolean)) {
				const user = model.state?.users?.find((u) => u.handle.toLowerCase() === word.replace(/^@/, "").toLowerCase());
				if (user) ids.push(user.id); else unknown.push(word);
			}
			if (unknown.length) toast("No one is " + unknown.join(", "));
			if (ids.length) await client.AddMembers({ channelId: channel.id, userIds: ids });
		} catch (error) { toast("Not saved: " + reason(error)); }
	};
	const buttons: { label: string; primary?: boolean; run: () => void }[] = [];
	if (channel.member && !channel.direct) {
		buttons.push({ label: "Leave", run: () => { box.close(); void client.LeaveChannel(channel.id).then(() => toast(`You left #${channel.name}.`), (error) => toast("Not left: " + reason(error))); } });
	}
	if (!channel.member && !channel.private) buttons.push({ label: "Join", run: () => { box.close(); void join(); } });
	buttons.push({ label: "Cancel", run: () => box.close() }, { label: "Save", primary: true, run: () => void save() });
	const box = dialog(channel.direct ? directName(channel) : "#" + channel.name, body, buttons);
	box.classList.add("settings");
	(channel.direct ? radios[0] : name).focus();
}

// --- the account

// codeNeeded reports a sign-in that wants the authenticator app's code.
function codeNeeded(error: unknown): boolean {
	const remote = error as { is?: (code: string) => boolean };
	return (typeof remote?.is === "function" && remote.is("chat.code-needed")) || reason(error).includes("authenticator app is needed");
}

// account opens the account dialog: name, how the user signs in, devices,
// do not disturb, signing this device out.
async function account(): Promise<void> {
	let methods: SignInMethods;
	try { methods = await client.SignInMethods(); } catch (error) { toast("Account: " + reason(error)); return; }
	const me = model.state!.me;
	const name = h("input", { type: "text", value: me.name, "aria-label": "Your name" });
	const linked = new Set((methods.linked ?? []).map((a) => a.provider));
	const then = (run: () => unknown) => () => { box.close(); void run(); };
	const button = (label: string, run: () => unknown) => h("button", { class: "action", onclick: then(run) }, label);
	const lines: Node[] = [
		h("label", {}, "Your name, as others see it", name),
		h("p", {}, `@${me.handle} · `, presenceDot(me.id), " " + presenceWords(model.presence.get(me.id))),
		h("h4", {}, "Signing in"),
		h("p", {}, `Password: ${methods.password ? "set" : "none"} · two-step sign-in: ${methods.twoStep ? "on" : "off"}`),
		h("div", { class: "row" }, button(methods.password ? "Change password…" : "Set a password…", () => changePassword(methods)),
			methods.password && (methods.passkeys ?? []).length >= 2 ? button("Remove password…", () => removePassword()) : null,
			button(methods.twoStep ? "Turn two-step off…" : "Turn two-step on…", () => twoStep(methods))),
	];
	if ((methods.providers ?? []).length) {
		lines.push(h("h4", {}, "Providers"), ...(methods.providers ?? []).map((provider) => h("div", { class: "row" }, h("span", { class: "grow" }, provider + (linked.has(provider) ? " (linked)" : "")),
			linked.has(provider) ? button("Unlink", () => client.UnlinkSignInWith(provider).then(() => toast(`${provider} signs you in no more.`), (error) => toast("Not unlinked: " + reason(error))))
				: button("Link…", () => linkProvider(provider)))));
	}
	if (methods.passkeysOn) {
		lines.push(h("h4", {}, "Passkeys"), ...(methods.passkeys ?? []).map((passkey) => h("div", { class: "row" },
			h("span", { class: "grow" }, `${passkey.name} · added ${new Date(passkey.added).toLocaleDateString()} · ${passkey.lastUsed ? "used " + new Date(passkey.lastUsed).toLocaleDateString() : "never used"}`),
			button("Remove", () => client.RemovePasskey(passkey.id).then(() => toast("Passkey removed."), (error) => toast("Not removed: " + reason(error)))))),
		h("div", { class: "row" }, button("Add a passkey…", () => addPasskey())));
	}
	lines.push(h("h4", {}, "This device and others"),
		h("div", { class: "row" }, button("Devices…", () => devices()), button("Do not disturb…", () => doNotDisturb()), button("Sign this device out…", () => signOutDevice())));
	const saveName = async () => {
		box.close();
		const typed = name.value.trim();
		if (typed === me.name) return;
		try { await client.UpdateProfile({ name: typed }); toast("Name changed."); } catch (error) { toast("Name not changed: " + reason(error)); }
	};
	name.addEventListener("keydown", (e) => { if (e.key === "Enter") { e.preventDefault(); void saveName(); } });
	const box = dialog("Account", lines, [{ label: "Close", run: () => box.close() }, { label: "Save name", primary: true, run: () => void saveName() }]);
	box.classList.add("settings");
	name.focus();
}

// askSecrets asks for passwords, as typed; undefined when cancelled.
function askSecrets(title: string, placeholders: string[], autocomplete: string[]): Promise<string[] | undefined> {
	return new Promise((resolve) => {
		const inputs = placeholders.map((placeholder, i) => h("input", { type: "password", placeholder, "aria-label": placeholder, autocomplete: autocomplete[i] }));
		let answered = false;
		const done = (ok: boolean) => { if (!answered) { answered = true; resolve(ok ? inputs.map((i) => i.value) : undefined); } box.close(); };
		inputs.forEach((input, i) => input.addEventListener("keydown", (e) => {
			if (e.key !== "Enter") return;
			e.preventDefault();
			if (i + 1 < inputs.length) inputs[i + 1].focus(); else done(true);
		}));
		const box = dialog(title, inputs, [{ label: "Cancel", run: () => done(false) }, { label: "Continue", primary: true, run: () => done(true) }]);
		box.addEventListener("close", () => { if (!answered) { answered = true; resolve(undefined); } });
		inputs[0].focus();
	});
}

async function changePassword(methods: SignInMethods): Promise<void> {
	try {
		const fields = methods.password ? ["Current password", "New password", "New password again"] : ["New password", "New password again"];
		const auto = methods.password ? ["current-password", "new-password", "new-password"] : ["new-password", "new-password"];
		const secrets = await askSecrets(methods.password ? "Change password" : "Set a password", fields, auto);
		if (!secrets) return;
		const fresh = secrets[secrets.length - 2];
		if (fresh !== secrets[secrets.length - 1]) { toast("Password not set: the two new ones differ."); return; }
		if (methods.password) {
			await client.SetPassword({ current: secrets[0], new: fresh });
		} else {
			// No password: one of the user's passkeys proves it is them.
			const reauth = await proveItIsYou("Set a password");
			if (!reauth) return;
			await client.SetPassword({ new: fresh, passkey: reauth.passkey });
		}
		toast("Password set.");
	} catch (error) { toast("Password not set: " + reason(error)); }
}

async function removePassword(): Promise<void> {
	const secrets = await askSecrets("Remove your password (you then sign in with your passkeys)", ["Your password"], ["current-password"]);
	if (!secrets) return;
	try { await client.RemovePassword(secrets[0]); toast("Password removed: sign in with a passkey from now on."); } catch (error) { toast("Password kept: " + reason(error)); }
}

async function twoStep(methods: SignInMethods): Promise<void> {
	try {
		if (methods.twoStep) {
			if (!methods.password) { toast("Turning two-step sign-in off needs a password: set one first."); return; }
			const secrets = await askSecrets("Turn two-step sign-in off", ["Your password"], ["current-password"]);
			if (!secrets) return;
			await client.StopTwoStep(secrets[0]);
			toast("Two-step sign-in is off.");
			return;
		}
		const key = await client.StartTwoStep();
		const code = h("input", { type: "text", inputmode: "numeric", autocomplete: "one-time-code", placeholder: "the code the app shows", "aria-label": "Code" });
		const confirm = async () => {
			box.close();
			try {
				const recovery = await client.ConfirmTwoStep(code.value.trim());
				const shown = dialog("Recovery codes", [h("p", {}, "Two-step sign-in is on. Recovery codes, each good once in place of a code. They are shown only now: keep them somewhere safe."),
					h("pre", { class: "codes" }, (recovery ?? []).join("\n"))], [{ label: "I kept them", primary: true, run: () => shown.close() }]);
			} catch (error) { toast("Two-step sign-in stays off: " + reason(error)); }
		};
		code.addEventListener("keydown", (e) => { if (e.key === "Enter") { e.preventDefault(); void confirm(); } });
		const box = dialog("Turn two-step sign-in on", [
			h("p", {}, "Scan the code with an authenticator app, or type in the key."),
			...(key.qr ? [h("img", { src: key.qr, alt: "The key as a QR code", class: "qr" })] : []),
			h("pre", { class: "codes" }, key.secret), h("p", {}, h("a", { href: key.uri }, "Open in an authenticator app on this device")), code,
		], [{ label: "Cancel", run: () => box.close() }, { label: "Turn on", primary: true, run: () => void confirm() }]);
		code.focus();
	} catch (error) { toast("Two-step sign-in: " + reason(error)); }
}

// throughProvider runs a provider's page in a tab of its own, the browser
// coming back to the client daemon's port: a sign-in, or linking.
async function throughProvider(begin: () => Promise<{ url: string }>, code: () => Promise<string>): Promise<void> {
	const tab = window.open("about:blank", "_blank");
	const start = await begin().catch((error) => { tab?.close(); throw error; });
	if (tab) tab.location.href = start.url; else window.open(start.url, "_blank", "noopener");
	try {
		await client.FinishProvider("");
	} catch (error) {
		if (!codeNeeded(error)) throw error;
		const typed = await code();
		if (!typed) throw new Error("no code given");
		await client.FinishProvider(typed);
	}
}

async function askCode(): Promise<string> {
	const answer = await ask("Two-step sign-in", "The code your authenticator app shows, or a recovery code");
	return answer;
}

async function linkProvider(provider: string): Promise<void> {
	try {
		const reauth = await proveItIsYou(`Link ${provider}`);
		if (!reauth) return;
		toast(`Sign in at ${provider} in the tab just opened.`);
		await throughProvider(() => client.StartProvider({ provider, link: true, reauth }), askCode);
		toast(`Linked: ${provider} signs you in.`);
	} catch (error) { toast("Not linked: " + reason(error)); }
}

async function devices(): Promise<void> {
	try {
		const list = (await client.Devices()) ?? [];
		const rows = list.map((device) => h("div", { class: "row" },
			h("span", { class: "grow" }, `${device.name}${device.current ? " (this device)" : ""} · signed in ${new Date(device.created).toLocaleDateString()} · ${device.lastSeen ? "seen " + new Date(device.lastSeen).toLocaleString() : "never seen"}`),
			h("button", { class: "action", onclick: () => {
				box.close();
				if (device.current) { void signOutDevice(); return; }
				void client.RevokeDevice(device.id).then(() => toast("That device is signed out."), (error) => toast("Not signed out: " + reason(error)));
			} }, "Sign out")));
		const box = dialog("Devices signed in", rows, [{ label: "Close", primary: true, run: () => box.close() }]);
		box.classList.add("settings");
	} catch (error) { toast("Devices: " + reason(error)); }
}

function doNotDisturb(): void {
	const lengths: [number, string][] = [[30, "For 30 minutes"], [60, "For an hour"], [480, "For 8 hours"], [0, "Until I turn it off"]];
	const set = async (on: boolean, minutes: number) => {
		box.close();
		try {
			await client.SetDoNotDisturb(on ? { on, until: minutes ? new Date(Date.now() + minutes * 60_000).toISOString() : undefined } : { on: false });
			toast(on ? "Do not disturb: no notifications." : "Notifications are back.");
		} catch (error) { toast("Not changed: " + reason(error)); }
	};
	const box = dialog("Do not disturb", [h("p", {}, "No notifications while it lasts, on every device of yours; others see you as busy."),
		h("div", { class: "column" }, ...lengths.map(([minutes, words]) => h("button", { class: "action", onclick: () => void set(true, minutes) }, words)),
			h("button", { class: "action", onclick: () => void set(false, 0) }, "Off"))], [{ label: "Cancel", run: () => box.close() }]);
}

async function signOutDevice(): Promise<void> {
	if (!confirm("Sign this device out of the team server? Its token is revoked and what it keeps of the org is emptied; you sign in again here to come back.")) return;
	try { await client.SignOut(); } catch (error) { toast("Not signed out: " + reason(error)); }
}

// --- the sign-in screen
//
// While the client daemon is signed out (or has no server set up), the
// page shows a sign-in form in place of the chat: the server's address,
// a handle and password, the authenticator app's code when the server
// asks, the providers the server offers (their page in a tab of its own),
// a passkey (this browser's), and an admin's token.

let signInAsked = "";
let signInBusy = false;

function drawSignIn(state: State): void {
	const root = $("root");
	document.title = "Sign in · comms-chat-team";
	let form = root.querySelector<HTMLFormElement>("form.signin");
	if (!form) {
		const server = h("input", { type: "url", id: "signin-server", placeholder: "wss://chat.example.com/clients", autocomplete: "url", value: state.connection.server ?? "" });
		const handle = h("input", { type: "text", id: "signin-handle", placeholder: "your handle", autocomplete: "username" });
		const password = h("input", { type: "password", id: "signin-password", placeholder: "password", autocomplete: "current-password" });
		const code = h("input", { type: "text", id: "signin-code", inputmode: "numeric", autocomplete: "one-time-code", placeholder: "123456, or a recovery code" });
		const codeLabel = h("label", { id: "signin-code-row", hidden: true }, "Code", code);
		form = h("form", { class: "signin", onsubmit: (e: Event) => { e.preventDefault(); void signInWithPassword(); } },
			h("h1", {}, "Sign in to comms-chat-team"),
			h("p", {}, "The client daemon is not signed in to a team server. Sign in with your handle and password, through a provider your server offers, with a passkey, with an invite's code (your account made), or with a token your server's admin gave you."),
			h("label", {}, "Server", server), h("label", {}, "Handle", handle), h("label", {}, "Password", password), codeLabel,
			h("div", { class: "row" }, h("button", { type: "submit", class: "primary" }, "Sign in"),
				h("button", { type: "button", onclick: () => void signInWithToken() }, "Use a token…"),
				h("button", { type: "button", id: "signin-invite", onclick: () => void signInWithInvite() }, "I have an invite…")),
			h("div", { class: "row", id: "signin-other" }),
			h("p", { class: "message", id: "signin-message", role: "status" }));
		server.addEventListener("change", () => void askSignInOptions());
		root.replaceChildren(h("div", { class: "gate" }, form));
		(server.value ? handle : server).focus();
	}
	if (state.connection.state === "signed-out" && state.connection.error && !$("signin-message").textContent) say(state.connection.error);
	void askSignInOptions();
}

function signInServer(): string { return ($("signin-server") as HTMLInputElement).value.trim(); }
function say(text: string): void { const message = document.getElementById("signin-message"); if (message) message.textContent = text; }

async function askSignInOptions(): Promise<void> {
	const server = signInServer();
	if (!server || server === signInAsked) return;
	signInAsked = server;
	try {
		const options = await client.SignInOptions(server);
		if (server !== signInServer()) return;
		const other = $("signin-other");
		const buttons: Node[] = (options.providers ?? []).map((provider) => h("button", { type: "button", onclick: () => void signInWithProvider(provider) }, "Sign in with " + provider));
		if (options.passkeys && window.PublicKeyCredential) buttons.push(h("button", { type: "button", id: "signin-passkey", onclick: () => void signInWithPasskey() }, "Sign in with a passkey"));
		other.replaceChildren(...buttons);
	} catch (error) {
		signInAsked = "";
		say("The server does not answer: " + reason(error));
	}
}

// signingIn runs a sign-in, saying what happens; the code is asked when
// the server wants it.
async function signingIn(run: () => Promise<unknown>): Promise<void> {
	if (signInBusy) return;
	signInBusy = true;
	say("Signing in…");
	try {
		await run();
		say("Signed in.");
		($("signin-password") as HTMLInputElement).value = "";
		schedule();
	} catch (error) {
		if (codeNeeded(error)) {
			$("signin-code-row").hidden = false;
			($("signin-code") as HTMLInputElement).focus();
			say("Two-step sign-in is on: type the code your authenticator app shows (or a recovery code), then Sign in.");
		} else {
			say("Not signed in: " + reason(error));
		}
	} finally {
		signInBusy = false;
	}
}

async function signInWithPassword(): Promise<void> {
	const server = signInServer(), handle = ($("signin-handle") as HTMLInputElement).value.trim();
	const password = ($("signin-password") as HTMLInputElement).value, code = ($("signin-code") as HTMLInputElement).value.trim();
	if (!server || !handle || !password) { say("Give the server, your handle and your password."); return; }
	await signingIn(() => client.SignIn({ server, handle, password, code: code || undefined }));
}

async function signInWithProvider(provider: string): Promise<void> {
	const server = signInServer();
	await signingIn(() => throughProvider(() => client.StartProvider({ server, provider }), askCode));
}

async function signInWithPasskey(): Promise<void> {
	const server = signInServer();
	if (!PublicKeyCredential.parseRequestOptionsFromJSON) { say("This browser has no passkeys (WebAuthn's JSON methods)."); return; }
	await signingIn(async () => {
		const start = await client.BeginPasskeySignIn(server);
		const options = PublicKeyCredential.parseRequestOptionsFromJSON(JSON.parse(start.options));
		const credential = await navigator.credentials.get({ publicKey: options });
		if (!(credential instanceof PublicKeyCredential)) throw new Error("no passkey answered");
		await client.SignIn({ server, passkey: { ceremony: start.ceremony, response: JSON.stringify(credential.toJSON()) } });
	});
}

async function signInWithToken(): Promise<void> {
	const server = signInServer();
	if (!server) { say("Give the server first."); return; }
	const token = await ask("Sign in with a token", "cct_… (from the server's admin)");
	if (!token) return;
	await signingIn(() => client.SignIn({ server, token }));
}

// signInWithInvite makes the person's account from an invite's code (the
// handle and name they pick, a password twice) and signs it in.
async function signInWithInvite(): Promise<void> {
	const server = signInServer();
	if (!server) { say("Give the server first."); return; }
	const code = h("input", { type: "text", id: "invite-code", placeholder: "cct-inv-… (from an admin)", autocomplete: "off" });
	const handle = h("input", { type: "text", id: "invite-handle", placeholder: "your handle (unless the invite gives one)", autocomplete: "username" });
	const name = h("input", { type: "text", id: "invite-name", placeholder: "your name", autocomplete: "name" });
	const password = h("input", { type: "password", id: "invite-password", placeholder: "a password, 8 characters at least", autocomplete: "new-password" });
	const again = h("input", { type: "password", id: "invite-again", placeholder: "the password again", autocomplete: "new-password" });
	const make = () => {
		if (password.value !== again.value) { toast("The two passwords were not the same."); return; }
		const input = { server, invite: code.value.trim(), handle: handle.value.trim().replace(/^@/, "") || undefined, name: name.value.trim() || undefined, password: password.value };
		box.close();
		void signingIn(() => client.SignIn(input));
	};
	const fields = [code, handle, name, password, again];
	fields.forEach((input, i) => input.addEventListener("keydown", (e) => {
		if (e.key !== "Enter") return;
		e.preventDefault();
		if (i + 1 < fields.length) fields[i + 1].focus(); else make();
	}));
	const box = dialog("I have an invite", [h("label", {}, "Invite code", code), h("label", {}, "Handle", handle), h("label", {}, "Name", name),
		h("label", {}, "Password", password), h("label", {}, "Password again", again)],
		[{ label: "Cancel", run: () => box.close() }, { label: "Make my account", primary: true, run: make }]);
	box.classList.add("settings", "invite");
	code.focus();
}

// --- Admin
//
// Admin (the owner, 2026-11-16: the web UI and the TUI get the GUI's admin
// features): a page in place of the chat, from the sidebar's Admin (admins
// and owners only), its sections on the left as the GUI's Admin page has
// them, Back to chat (Escape) at their top. Each section is the client
// daemon's admin calls; the sensitive changes ask the password again, the
// grant kept for its five minutes.

const adminSections: [string, string][] = [["people", "People"], ["invites", "Invites"], ["roles", "Roles"], ["groups", "Groups"], ["channels", "Channels"],
	["bridges", "Bridges"], ["imports", "Imports"], ["agents", "Agents"], ["server", "Server"]];
let grant: ReauthGrant | null = null;
let adminDrawn = "";

const isAdmin = () => model.state?.me.role === "owner" || model.state?.me.role === "admin";
const roleName = (role: string) => role ? role[0].toUpperCase() + role.slice(1) : "Member";
const minute = 60e9; // a Duration's nanoseconds

function openAdmin(section: string): void {
	if (!isAdmin()) return;
	model.admin = section;
	adminDrawn = "";
	drawAdmin(true);
}

function closeAdmin(): void {
	if (!model.admin) return;
	model.admin = "";
	adminDrawn = "";
	$("root").replaceChildren();
	draw();
	focusComposer();
}

// drawAdmin draws Admin's page: again (fresh) when the section changed or
// asked, else only its list of sections' marks.
function drawAdmin(fresh: boolean): void {
	const root = $("root");
	document.title = "Admin · " + (model.state?.org.name ?? "comms-chat-team");
	if (!fresh && adminDrawn === model.admin && root.querySelector(".admin")) return;
	adminDrawn = model.admin;
	const content = h("section", { class: "admin-page", id: "admin-page", "aria-live": "polite" });
	root.replaceChildren(h("div", { class: "admin" },
		h("nav", { class: "admin-nav", "aria-label": "Admin" },
			h("button", { class: "back", id: "admin-back", onclick: closeAdmin, title: "Escape" }, "← Back to chat"),
			...adminSections.filter(([key]) => key !== "imports" || model.state?.me.role === "owner").map(([key, title]) =>
				h("button", { class: "admin-section" + (key === model.admin ? " active" : ""), "data-section": key, onclick: () => openAdmin(key) }, title))),
		content));
	const title = adminSections.find(([key]) => key === model.admin)?.[1] ?? "";
	content.append(h("h1", {}, title));
	const fill: Record<string, (into: HTMLElement) => Promise<void> | void> = { people: adminPeople, invites: adminInvites, roles: adminRoles, groups: adminGroups,
		channels: adminChannels, bridges: adminBridges, imports: adminImports, agents: adminAgents, server: adminServer };
	void Promise.resolve(fill[model.admin]?.(content)).catch((error) => content.append(h("p", { class: "muted" }, "Not read: " + reason(error))));
}

// redrawAdmin draws the section open again, once its change is in.
function redrawAdmin(): void { if (model.admin) drawAdmin(true); }

const isReauth = (error: unknown) => {
	const remote = error as { is?: (code: string) => boolean };
	return (typeof remote?.is === "function" && remote.is("chat.reauth")) || reason(error).includes("prove it is you again");
};

// sensitive runs a change that asks the password again: the grant kept
// while it holds, else asked first; again when the server wants it.
async function sensitive(change: (reauth: string) => Promise<unknown>, failed: string, done = ""): Promise<boolean> {
	if (!grant || new Date(grant.expires).getTime() - Date.now() < 15000) {
		const password = await askSecret("Confirm it's you: your password (it holds for five minutes)", "Your password");
		if (!password) return false;
		try { grant = await client.Reauthenticate({ password }); } catch (error) { toast("Not confirmed: " + reason(error)); return false; }
	}
	try {
		await change(grant.token);
		if (done) toast(done);
		return true;
	} catch (error) {
		if (isReauth(error)) { grant = null; return sensitive(change, failed, done); }
		toast(failed + ": " + reason(error));
		return false;
	}
}

// plain runs a change needing no confirmation (asked when the server wants
// one after all).
async function plain(change: () => Promise<unknown>, failed: string, done = ""): Promise<boolean> {
	try {
		await change();
		if (done) toast(done);
		return true;
	} catch (error) {
		if (isReauth(error)) return sensitive(() => change(), failed, done);
		toast(failed + ": " + reason(error));
		return false;
	}
}

// shownOnce shows a secret (an invite's code, a token) shown only now, and
// a line (the agent's claude mcp add).
function shownOnce(title: string, what: string, secret: string, extra = ""): void {
	const value = h("input", { type: "text", class: "secret", id: "shown-once", value: secret, readonly: true });
	const body: Node[] = [h("p", {}, what), value];
	if (extra) body.push(h("pre", { class: "codes", id: "shown-extra" }, extra));
	const box = dialog(title, body, [
		{ label: "Copy", run: () => { void navigator.clipboard?.writeText(secret).then(() => toast("Copied."), () => value.select()); } },
		{ label: "Done", primary: true, run: () => box.close() }]);
	box.classList.add("settings");
	value.select();
}

function rowsOf(into: HTMLElement, rows: Node[], empty: string): void {
	into.append(rows.length ? h("div", { class: "admin-rows" }, ...rows) : h("p", { class: "muted" }, empty));
}

function adminRow(title: string, line: string, ...buttons: Child[]): HTMLElement {
	return h("div", { class: "admin-row" }, h("div", { class: "grow" }, h("div", { class: "title" }, title), h("div", { class: "muted" }, line)), ...buttons);
}

const small = (label: string, run: () => unknown, attributes: Record<string, unknown> = {}) => h("button", { class: "action", onclick: () => void run(), ...attributes }, label);

function personStatus(p: Person): string {
	if (p.deactivated) return "deactivated";
	if (!p.lastSeen) return "never seen";
	return "seen " + new Date(p.lastSeen).toLocaleString();
}

// --- People

async function adminPeople(into: HTMLElement): Promise<void> {
	into.append(h("div", { class: "row" }, small("Invite people…", () => openAdmin("invites"))));
	const people = (await client.People()) ?? [];
	rowsOf(into, people.map((p) => adminRow(`${p.name} · @${p.handle}`, `${roleName(p.role)} · ${personStatus(p)} · ${p.devices} ${p.devices === 1 ? "device" : "devices"}`,
		small("Manage…", () => managePerson(p), { "data-handle": p.handle }))), "No one yet.");
}

async function managePerson(p: Person): Promise<void> {
	let devices: Device[] = [];
	try { devices = (await client.UserDevices(p.id)) ?? []; } catch (error) { toast("Devices: " + reason(error)); }
	const roles = ["owner", "admin", "member", "guest", "bot"];
	const role = h("select", { id: "person-role", "aria-label": "Role" }, ...roles.map((r) => h("option", { value: r, selected: r === p.role }, roleName(r))));
	const body: Node[] = [
		h("p", {}, `@${p.handle} · ${personStatus(p)} · password ${p.password ? "set" : "none"} · two-step ${p.twoStep ? "on" : "off"}`),
		h("label", {}, "Role ", role),
		h("h4", {}, "Devices"),
		...(devices.length ? devices.map((d) => h("div", { class: "row" }, h("span", { class: "grow" }, `${d.name} · signed in ${new Date(d.created).toLocaleDateString()}`),
			small("Sign out", async () => { box.close(); await plain(() => client.RevokeUserDevice({ userId: p.id, deviceId: d.id }), "Not signed out", "That device is signed out."); }))) : [h("p", { class: "muted" }, "No device signed in.")]),
	];
	const actions: Node[] = [];
	if (p.role === "bot") actions.push(small("Issue a token…", () => { box.close(); void issueToken(p); }));
	else actions.push(small("Set a password…", async () => {
		box.close();
		const secrets = await askSecrets("A password for @" + p.handle, ["New password", "Again"], ["new-password", "new-password"]);
		if (!secrets) return;
		if (secrets[0] !== secrets[1]) { toast("The two were not the same."); return; }
		await sensitive((reauth) => client.SetUserPassword({ userId: p.id, new: secrets[0], reauth }), "Password not set", `@${p.handle}'s password is set.`);
	}));
	if (p.id !== model.state?.me.id) actions.push(small(p.deactivated ? "Reactivate" : "Deactivate…", async () => {
		box.close();
		const off = !p.deactivated;
		if (off && !confirm(`Deactivate @${p.handle}? Every device of theirs is signed out at once, and they cannot sign in until reactivated.`)) return;
		const change = (reauth?: string) => client.UpdateUser({ id: p.id, deactivated: off, reauth });
		if (off && (p.role === "admin" || p.role === "owner") ? await sensitive(change, "Not changed") : await plain(() => change(), "Not changed")) redrawAdmin();
	}));
	body.push(h("div", { class: "row" }, ...actions));
	const saveRole = async () => {
		const chosen = role.value;
		box.close();
		if (chosen === p.role) return;
		const change = (reauth?: string) => client.UpdateUser({ id: p.id, role: chosen, reauth });
		const sensitiveRole = ["admin", "owner"].includes(chosen) || ["admin", "owner"].includes(p.role);
		if (sensitiveRole ? await sensitive(change, "Role not changed", `@${p.handle} is ${roleName(chosen)} now.`) : await plain(() => change(), "Role not changed", `@${p.handle} is ${roleName(chosen)} now.`)) redrawAdmin();
	};
	const box = dialog(p.name || "@" + p.handle, body, [{ label: "Close", run: () => box.close() }, { label: "Save role", primary: true, run: () => void saveRole() }]);
	box.classList.add("settings", "person");
	role.focus();
}

// --- Invites

async function adminInvites(into: HTMLElement): Promise<void> {
	const role = h("select", { id: "invite-role", "aria-label": "Role" }, h("option", { value: "member" }, "Member"), h("option", { value: "guest" }, "Guest"), h("option", { value: "admin" }, "Admin"));
	const length = h("select", { id: "invite-length", "aria-label": "Good for" }, h("option", { value: "1" }, "1 day"), h("option", { value: "7", selected: true }, "7 days"), h("option", { value: "30" }, "30 days"));
	const uses = h("input", { type: "number", id: "invite-uses", min: 1, value: 1, "aria-label": "Uses" });
	const handle = h("input", { type: "text", id: "invite-for", placeholder: "their handle (optional, one use)", "aria-label": "Handle" });
	const create = async () => {
		const input = { role: role.value, expires: Number(length.value) * 24 * 60 * minute, uses: Number(uses.value) || 1, handle: handle.value.trim().replace(/^@/, "") || undefined };
		let made: InviteCreated | undefined;
		const change = async (reauth?: string) => { made = await client.CreateInvite({ ...input, reauth }); };
		if (input.role === "admin" ? await sensitive(change, "No invite made") : await plain(() => change(), "No invite made")) {
			shownOnce("Invite code", `Give this code to the person (${roleName(made!.invite.role)}, ${made!.invite.uses} use(s), until ${new Date(made!.invite.expires).toLocaleString()}). It is shown only now; they redeem it on the sign-in screen with I have an invite….`, made!.code);
			redrawAdmin();
		}
	};
	into.append(h("p", { class: "muted" }, "People come in by invite: a code, shown once, that makes their account on the sign-in screen. Tokens stay for bots (Agents)."),
		h("div", { class: "admin-form" }, h("label", {}, "Role ", role), h("label", {}, "Good for ", length), h("label", {}, "Uses ", uses), h("label", {}, "Handle ", handle),
			h("button", { class: "primary", id: "invite-create", onclick: () => void create() }, "Create invite")));
	const invites = (await client.Invites()) ?? [];
	const now = Date.now();
	rowsOf(into, invites.map((i) => {
		const until = new Date(i.expires).getTime();
		const state = i.revoked ? "revoked" : i.used >= i.uses ? "spent" : until <= now ? "expired" : `${i.used}/${i.uses} used, until ${new Date(i.expires).toLocaleString()}`;
		const open = !i.revoked && i.used < i.uses && until > now;
		return adminRow(roleName(i.role) + (i.handle ? " · @" + i.handle : ""), state,
			open ? small("Revoke", async () => { if (await plain(() => client.RevokeInvite(i.id), "Not revoked", "The invite is revoked.")) redrawAdmin(); }) : null);
	}), "No invites yet.");
}

// --- Roles

function adminRoles(into: HTMLElement): void {
	const count = new Map<string, number>();
	for (const u of model.state?.users ?? []) count.set(u.role, (count.get(u.role) ?? 0) + 1);
	const roles: [string, string][] = [["owner", "Everything an admin does; makes or unmakes owners; imports."], ["admin", "Manages people, invites, channels, groups, bridges and the org; deletes any message."],
		["member", "Joins public channels, makes channels and direct messages."], ["guest", "Sees only the channels they are added to, and their people."],
		["bot", "An agent: signs in with a token, over MCP or the API."], ["contact", "A bridged platform's person: never signs in."]];
	into.append(h("p", { class: "muted" }, "The roles are fixed; People changes who holds which."));
	rowsOf(into, roles.map(([r, does]) => adminRow(`${roleName(r)} (${count.get(r) ?? 0})`, does)), "");
}

// --- Groups

function adminGroups(into: HTMLElement): void {
	into.append(h("div", { class: "row" }, small("New group…", async () => {
		const name = await ask("New group", "name");
		if (name && await plain(() => client.CreateGroup({ name }), "No group made", name + " is made.")) setTimeout(redrawAdmin, 300);
	})));
	const groups = model.state?.groups ?? [];
	rowsOf(into, groups.map((g) => {
		const n = channels().filter((c) => c.groupId === g.id).length;
		return adminRow(g.name, `${n} ${n === 1 ? "channel" : "channels"}${g.description ? " · " + g.description : ""}`,
			small("Rename", async () => { const name = await ask("Rename " + g.name, "name", g.name); if (name && await plain(() => client.UpdateGroup({ id: g.id, name }), "Not renamed", "Renamed.")) setTimeout(redrawAdmin, 300); }),
			small("Delete", async () => { if (confirm(`Delete ${g.name}? Its channels move to the top level.`) && await plain(() => client.DeleteGroup(g.id), "Not deleted", g.name + " is deleted.")) setTimeout(redrawAdmin, 300); }));
	}), "No groups yet. A group gathers channels under its name in everyone's sidebar.");
}

// --- Channels

async function adminChannels(into: HTMLElement): Promise<void> {
	into.append(h("p", { class: "muted" }, "Every channel, private and archived ones too. A channel's own settings are in its Settings."));
	const entries = (await client.Directory({ all: true, archived: true, limit: 1000 })) ?? [];
	rowsOf(into, entries.map((e) => {
		const bits = [`${e.members} ${e.members === 1 ? "member" : "members"}`, e.channel.private && "private", e.channel.archived && "archived", e.channel.bridge && "bridged"].filter(Boolean);
		const deletable = e.channel.name.toLowerCase() !== "general" && !e.channel.bridge;
		return adminRow("#" + e.channel.name, bits.join(" · "), deletable ? small("Delete…", () => deleteChannel(e.channel.id, e.channel.name), { "data-channel": e.channel.name }) : null);
	}), "No channels yet.");
}

// deleteChannel deletes a channel for everyone, once its name is typed back
// and the password asked again.
function deleteChannel(id: string, name: string): void {
	const typed = h("input", { type: "text", id: "delete-name", placeholder: name, "aria-label": "Type the channel's name to confirm" });
	const remove = async () => {
		if (typed.value.trim().replace(/^#/, "") !== name) { toast(`Type the channel's name, ${name}, to delete it.`); return; }
		box.close();
		if (await sensitive((reauth) => client.DeleteChannel({ id, reauth }), "Not deleted", `#${name} is deleted.`)) redrawAdmin();
	};
	typed.addEventListener("keydown", (e) => { if (e.key === "Enter") { e.preventDefault(); void remove(); } });
	const box = dialog(`Delete #${name}?`, [h("p", { class: "danger" }, `Every message, topic, thread, reaction and file of #${name} goes from the server for everyone. It can't be undone; archiving keeps it read-only instead.`),
		h("label", {}, "Type its name to confirm", typed)], [{ label: "Cancel", run: () => box.close() }, { label: `Delete #${name}`, primary: true, run: () => void remove() }]);
	box.classList.add("settings", "danger");
	typed.focus();
}

// --- Bridges

function bridgeState(b: Bridge): string {
	if (b.state === "paused") return "⏸ Paused";
	if (b.state === "failing") return "● Failing: " + (b.lastError ?? "");
	if (b.state === "retrying") return "● Retrying: " + (b.lastError ?? "");
	return "● Working" + (b.lastRead ? " · read " + new Date(b.lastRead).toLocaleTimeString() : "");
}

async function adminBridges(into: HTMLElement): Promise<void> {
	const [bridges, connectors, entries] = await Promise.all([client.Bridges(), client.Connectors(), client.Directory({ all: true, archived: true, limit: 1000 })]);
	const names = new Map((entries ?? []).map((e) => [e.channel.id, e.channel.name]));
	into.append(h("p", { class: "muted" }, "A bridged channel follows an account on another platform: its posts are topics here, a public reply goes back there."),
		h("div", { class: "row" }, small("New bridge…", () => bridgeEditor(connectors ?? [], null, names), { id: "bridge-new" })));
	rowsOf(into, (bridges ?? []).map((b) => {
		const card = h("div", { class: "bridge-card state-" + b.state, "data-bridge": names.get(b.channelId) ?? b.channelId },
			h("div", { class: "title" }, `#${names.get(b.channelId) ?? b.channelId} ⇄ ${b.connector.replace(/^bridge-/, "")}`, h("span", { class: "state" }, bridgeState(b))),
			h("div", { class: "muted" }, `${b.publicDefault ? "replies public by default" : "internal notes by default"} · ${b.queued ?? 0} waiting · ${b.failed ?? 0} failed`),
			h("div", { class: "row" },
				small("Edit…", () => bridgeEditor(connectors ?? [], b, names)),
				small(b.state === "paused" ? "Resume" : "Pause", async () => { if (await plain(() => client.PauseBridge({ id: b.id, paused: b.state !== "paused" }), "Not changed")) redrawAdmin(); }),
				small("Retry", async () => { if (await plain(() => client.RetryBridge(b.id), "Not retried", "Started again.")) redrawAdmin(); }),
				small("Test", () => testBridge({ id: b.id }))));
		return card;
	}), "No bridges yet. Bridge a channel to Mastodon, Bluesky or a web feed.");
}

async function testBridge(test: BridgeTest): Promise<void> {
	toast("Testing…");
	try {
		const tested = await client.TestBridge(test);
		toast(`Working: ${tested.platform}, ${tested.events} ${tested.events === 1 ? "event" : "events"} read.`);
	} catch (error) { toast("Not working: " + reason(error)); }
}

// bridgeEditor adds a bridge (editing null) or edits one: the platform
// (fixed once saved), its form (credentials write-only: blank keeps
// them), the channel, replies public or internal by default.
function bridgeEditor(connectors: Connector[], editing: Bridge | null, names: Map<string, string>): void {
	if (!editing && !connectors.length) { toast("This server found no connectors (bridge-* programs beside it)."); return; }
	const platform = h("select", { id: "bridge-platform", "aria-label": "Platform", disabled: !!editing },
		...(editing ? [{ name: editing.connector, platform: editing.connector } as Connector] : connectors).map((c) => h("option", { value: c.name }, c.platform || c.name)));
	const form = h("div", { class: "bridge-form" });
	const channelSelect = h("select", { id: "bridge-channel", "aria-label": "Channel" }, h("option", { value: "" }, "A new channel…"),
		...channels().filter((c) => !c.direct && (!c.bridge || c.id === editing?.channelId)).map((c) => h("option", { value: c.id, selected: c.id === editing?.channelId }, "#" + c.name)));
	if (editing && !channels().some((c) => c.id === editing.channelId)) channelSelect.append(h("option", { value: editing.channelId, selected: true }, "#" + (names.get(editing.channelId) ?? editing.channelId)));
	const newName = h("input", { type: "text", id: "bridge-new-channel", placeholder: "the new channel's name", "aria-label": "New channel's name" });
	const publicDefault = h("select", { id: "bridge-default", "aria-label": "Replies by default" }, h("option", { value: "" }, "Internal notes (support)"), h("option", { value: "1", selected: !!editing?.publicDefault }, "Public (marketing)"));
	let ref = "";
	const connector = () => connectors.find((c) => c.name === platform.value) ?? { name: platform.value, fields: [] } as Connector;
	let inputs: { field: ConnectorField; input: HTMLInputElement }[] = [];
	const drawForm = () => {
		const c = connector();
		const fields = c.fields?.length ? c.fields : [{ key: "", label: "Settings (k=v,k=v)", kind: "text" } as ConnectorField];
		inputs = fields.map((field) => {
			const kept = field.credential && editing?.credentials?.includes(field.key);
			const input = h("input", { type: field.kind === "secret" ? "password" : field.kind === "number" ? "number" : "text", "data-key": field.key || "settings",
				placeholder: kept ? "set · type to replace" : field.help ?? "", autocomplete: "off",
				value: field.credential ? "" : field.key ? (editing?.settings?.[field.key] ?? (editing ? "" : field.default ?? "")) : Object.entries(editing?.settings ?? {}).map(([k, v]) => `${k}=${v}`).join(",") });
			return { field, input };
		});
		form.replaceChildren(...(c.help ? [h("p", { class: "muted" }, c.help)] : []),
			...inputs.map(({ field, input }) => h("label", { class: field.advanced ? "advanced" : "" }, field.label + (field.required ? " *" : "") + (field.credential ? " (secret)" : ""), input)));
		authorize.hidden = !c.oauth;
	};
	const collect = () => {
		const settings: Record<string, string> = {}, credentials: Record<string, string> = {};
		let missing = "";
		for (const { field, input } of inputs) {
			const value = input.value.trim();
			if (!field.key) { for (const pair of value.split(",")) { const at = pair.indexOf("="); if (at > 0) settings[pair.slice(0, at).trim()] = pair.slice(at + 1); } continue; }
			if (field.credential) { if (value) credentials[field.key] = value; else if (field.required && !editing?.credentials?.includes(field.key)) missing = field.label; continue; }
			if (value) settings[field.key] = value; else if (field.required) missing = field.label;
		}
		return { settings, credentials: Object.keys(credentials).length ? credentials : undefined, missing };
	};
	const authorize = h("button", { class: "action", id: "bridge-authorize", hidden: true, onclick: () => void (async () => {
		const { settings } = collect();
		await sensitive(async (reauth) => {
			const start = await client.StartBridgeAuthorize({ connector: platform.value, settings, reauth });
			window.open(start.url, "_blank", "noopener");
			toast("Allow the app in the page that opened; then Save.");
			ref = (await client.FinishBridgeAuthorize()).ref;
		}, "Not authorized", "Authorized: Save keeps it.");
	})() }, "Authorize in the browser…");
	platform.addEventListener("change", drawForm);
	const save = async () => {
		const { settings, credentials, missing } = collect();
		if (missing && !ref) { toast(missing + " is needed."); return; }
		const pick = channelSelect.value, name = newName.value.trim().replace(/^#/, "");
		if (!pick && !name) { toast("Pick a channel, or name the new one."); return; }
		box.close();
		let channelId = pick;
		const change = async (reauth?: string) => {
			if (!channelId) channelId = (await client.CreateChannel({ name })).id;
			if (!editing) return client.AddBridge({ channelId, connector: platform.value, settings, credentials, credentialsRef: ref || undefined, publicDefault: publicDefault.value === "1", reauth });
			return client.UpdateBridge({ id: editing.id, settings, credentials, credentialsRef: ref || undefined, publicDefault: publicDefault.value === "1", reauth,
				channelId: channelId !== editing.channelId ? channelId : undefined });
		};
		const needs = !!credentials || !!ref || (!!editing && (editing.credentials ?? []).length > 0);
		if (needs ? await sensitive(change, "Not saved", "The bridge is saved.") : await plain(() => change(), "Not saved", "The bridge is saved.")) redrawAdmin();
	};
	const test = () => {
		const { settings, credentials } = collect();
		void testBridge(editing ? { id: editing.id, settings, credentials, credentialsRef: ref || undefined, reauth: grant?.token } : { connector: platform.value, settings, credentials, credentialsRef: ref || undefined });
	};
	const buttons: { label: string; primary?: boolean; run: () => void }[] = [{ label: "Cancel", run: () => box.close() }, { label: "Test", run: test }];
	if (editing) buttons.push({ label: "Remove…", run: () => {
		if (!confirm("Remove the bridge? The channel stays with its history; nothing more comes from or goes to the platform; the messages waiting to go are dropped.")) return;
		box.close();
		void plain(() => client.RemoveBridge(editing.id), "Not removed", "The bridge is removed.").then((ok) => { if (ok) redrawAdmin(); });
	} });
	buttons.push({ label: "Save", primary: true, run: () => void save() });
	const box = dialog(editing ? `Bridge of #${names.get(editing.channelId) ?? ""}` : "New bridge", [h("label", {}, "Platform", platform), form, authorize,
		h("label", {}, "Channel", channelSelect), h("label", {}, "New channel", newName), h("label", {}, "Replies by default", publicDefault)], buttons);
	box.classList.add("settings", "bridge-editor");
	drawForm();
	(inputs[0]?.input ?? platform).focus();
}

// --- Imports

function adminImports(into: HTMLElement): void {
	if (model.state?.me.role !== "owner") { into.append(h("p", { class: "muted" }, "Imports are the owners': they bring people, channels and messages in at once.")); return; }
	const kind = h("select", { id: "import-kind", "aria-label": "From" }, h("option", { value: "slack" }, "Slack (its export's zip)"), h("option", { value: "mattermost" }, "Mattermost (mmctl's zip, or its .jsonl)"),
		h("option", { value: "zulip" }, "Zulip (its export's .tar.gz)"));
	const file = h("input", { type: "file", id: "import-file", "aria-label": "The export" });
	const upload = async () => {
		const chosen = file.files?.[0];
		if (!chosen) { toast("Choose the export's file."); return; }
		let preview: ImportPreview | undefined;
		if (!await sensitive(async (reauth) => { preview = await client.Import({ kind: kind.value, name: chosen.name, reauth }, chosen.stream() as ReadableStream<Uint8Array>); }, "Not uploaded")) return;
		const p = preview!;
		if (!confirm(`Import ${p.name}? It holds ${p.users} people (${p.newUsers} new), ${p.channels} channels (${p.newChannels} new) and ${p.messages} messages. Running it again imports nothing twice.`)) return;
		let imported: Imported | undefined;
		if (await sensitive(async (reauth) => { imported = await client.RunImport({ id: p.id, reauth }); }, "Not imported")) {
			toast(`Imported: ${imported!.users} people, ${imported!.channels} channels, ${imported!.messages} messages.`);
		}
	};
	into.append(h("p", { class: "muted" }, "Bring an export in: its people (matched by handle; invite the new ones after), channels and messages. The file is uploaded to the server; a preview comes first."),
		h("div", { class: "admin-form" }, h("label", {}, "From ", kind), h("label", {}, "The export ", file), h("button", { class: "primary", onclick: () => void upload() }, "Upload")));
}

// --- Agents

async function adminAgents(into: HTMLElement): Promise<void> {
	into.append(h("p", { class: "muted" }, "Agents are bots: they sign in with a token over MCP or the API, and post as themselves."),
		h("div", { class: "row" }, small("New agent…", newAgent, { id: "agent-new" })));
	const bots = ((await client.People()) ?? []).filter((p) => p.role === "bot");
	rowsOf(into, bots.map((p) => adminRow(`${p.name} · @${p.handle}`, `${p.devices} ${p.devices === 1 ? "token" : "tokens"} · ${personStatus(p)}`,
		small("Issue a token…", () => issueToken(p)), small("Tokens…", () => managePerson(p)))), "No agents yet.");
}

function newAgent(): void {
	const handle = h("input", { type: "text", id: "agent-handle", placeholder: "handle", "aria-label": "Handle" });
	const name = h("input", { type: "text", id: "agent-name", placeholder: "name", "aria-label": "Name" });
	const create = async () => {
		const input = { handle: handle.value.trim().replace(/^@/, ""), name: name.value.trim() || undefined, device: "agent" };
		if (!input.handle) { toast("An agent needs a handle."); return; }
		box.close();
		let added: BotAdded | undefined;
		if (await sensitive(async (reauth) => { added = await client.AddBot({ ...input, reauth }); }, "No agent made")) { await showToken(added!.user.handle, added!.token); redrawAdmin(); }
	};
	name.addEventListener("keydown", (e) => { if (e.key === "Enter") { e.preventDefault(); void create(); } });
	const box = dialog("New agent", [h("label", {}, "Handle", handle), h("label", {}, "Name", name)], [{ label: "Cancel", run: () => box.close() }, { label: "Create", primary: true, run: () => void create() }]);
	box.classList.add("settings");
	handle.focus();
}

async function issueToken(p: Person): Promise<void> {
	let token = "";
	if (await sensitive(async (reauth) => { token = await client.IssueToken({ userId: p.id, device: "agent", reauth }); }, "No token issued")) await showToken(p.handle, token);
}

// showToken shows an agent's token once, with the line that adds it to
// Claude Code when the server serves MCP.
async function showToken(handle: string, token: string): Promise<void> {
	let line = "";
	try {
		const info = await client.ServerInfo();
		if (info.mcp && info.mcp !== "off") line = `claude mcp add --transport http chat ${info.mcp} --header "Authorization: Bearer ${token}"`;
	} catch { /* no line then */ }
	shownOnce("Token for @" + handle, "The agent signs in with this token. It is shown only now.", token, line);
}

// --- Server

async function adminServer(into: HTMLElement): Promise<void> {
	const info = await client.ServerInfo();
	const org = model.state!.org;
	const name = h("input", { type: "text", id: "org-name", value: org.name, "aria-label": "Org name" });
	const edit = h("input", { type: "number", id: "org-edit", min: 0, value: Math.round((org.editLimit ?? 0) / minute), "aria-label": "Edits allowed for, minutes" });
	const remove = h("input", { type: "number", id: "org-delete", min: 0, value: Math.round((org.deleteLimit ?? 0) / minute), "aria-label": "Deletes allowed for, minutes" });
	const save = async () => {
		const update = { name: name.value.trim(), editLimit: Number(edit.value) * minute, deleteLimit: Number(remove.value) * minute };
		await plain(() => client.UpdateOrg(update), "Not saved", "Saved.");
	};
	const facts: [string, string][] = [["Version", info.version], ["Largest file", `${info.maxFileMiB} MiB`], ["Events kept for", `${Math.round(info.keepEvents / 3600e9)} hours`],
		["Sign-in providers", (info.providers ?? []).join(", ") || "none"], ["Passkeys", info.passkeys ? "on " + (info.passkeysId ?? "") : "off"],
		["MCP (agents)", info.mcp || "off"], ["Connectors", (info.connectors ?? []).join(", ") || "none"]];
	into.append(h("div", { class: "admin-form" }, h("label", {}, "Org name ", name), h("label", {}, "Edits allowed for, minutes (0: always) ", edit),
		h("label", {}, "Deletes allowed for, minutes (0: always) ", remove), h("button", { class: "primary", id: "org-save", onclick: () => void save() }, "Save")),
		h("h4", {}, "Set in the server's settings file"), h("dl", { class: "facts" }, ...facts.flatMap(([k, v]) => [h("dt", {}, k), h("dd", {}, v)])));
}

// --- the session
//
// The page is let in by comms-chat-team-wui's session (no Sign out, the
// owner 2026-11-14): it ends when comms-chat-team-wui restarts (the cookie
// is unknown to it then) or when it expires (idle or lifetime). Each
// time the WebSocket is lost the page asks for itself again: a 401 or 403
// (or a redirect, to a sign-in) means the session ended, and the page
// stops reconnecting and says how to open a new one; anything else means
// the daemon or the connection is down, and the page reconnects as before.
// The session is comms-chat-team-wui's own sign-in (the launch link), off
// by default (GET /sign-in says): then there is no session, and nothing
// ends the page. The team server's sign-in is another matter.

let ended = false;
let signIn = false;
const stopConnecting = new AbortController();
let live: Connection | undefined;
let probing = false;

async function sessionGone(): Promise<boolean> {
	try {
		const answer = await fetch("/", { cache: "no-store", redirect: "manual" });
		return answer.status === 401 || answer.status === 403 || answer.type === "opaqueredirect";
	} catch {
		return false; // comms-chat-team-wui itself is away: not known to have ended
	}
}

async function checkSession(): Promise<void> {
	if (ended || probing || !signIn) return;
	probing = true;
	try {
		if (await sessionGone()) sessionEnded();
	} finally {
		probing = false;
	}
}

function sessionEnded(): void {
	if (ended || !signIn) return;
	ended = true;
	stopConnecting.abort();
	void live?.close().catch(() => {});
	clearTimeout(scheduled);
	for (const dialog of document.querySelectorAll("dialog")) dialog.remove();
	const root = $("root");
	root.replaceChildren();
	root.hidden = true;
	$("session-ended").hidden = false;
	document.title = "Session ended · comms-chat-team";
}

// askSignIn asks comms-chat-team-wui whether its sign-in is on, so that the
// page's end is noticed only then; a 401 is a session already over.
async function askSignIn(): Promise<void> {
	try {
		const answer = await fetch("/sign-in", { cache: "no-store", redirect: "manual", credentials: "same-origin" });
		if (answer.status === 401 || answer.type === "opaqueredirect") {
			signIn = true;
			sessionEnded();
			return;
		}
		if (!answer.ok) return;
		signIn = ((await answer.json()) as { on: boolean }).on === true;
	} catch {
		// comms-chat-team-wui itself is away: sign-in taken as off
	}
}
void askSignIn();

// --- starting

function gate(...children: Child[]): void {
	$("root").replaceChildren(h("div", { class: "gate" }, h("div", {}, ...children)));
}

async function start(): Promise<void> {
	// the web token of older versions, in a link's fragment or kept for the
	// tab: no longer used
	sessionStorage.removeItem("comms-chat-team.token");
	if (location.hash.includes("token=")) history.replaceState(null, "", location.pathname + location.search);
	gate(h("p", {}, "Connecting to the client daemon…"));
	// The client daemon's WebSocket for the page: beside it, same origin.
	const clients = (location.protocol === "https:" ? "wss://" : "ws://") + location.host + "/clients";
	let connection: Connection;
	try {
		// The updates, from where the page was across reconnections; the state
		// read first, and again when they were kept no longer.
		connection = await connect({
			url: clients, name: "web", version: "0.1.0", reconnect: true, signal: stopConnecting.signal,
			onStatus: (status) => { if (status.phase === "waiting" || status.phase === "closed") void checkSession(); },
			events: clientEvents({ server: take, resynced: take, connection: take, outbox: take, draft: take, notify: take }),
			states: clientStates({
				presence: (list) => { model.presence = new Map((list ?? []).map((p: Presence) => [p.userId, p.state])); if (model.state && !ended) { drawSidebar(); drawStatus(); } },
				typing: (list) => { model.typing = list ?? []; if (model.state && !ended) drawTyping(); },
			}),
			onReload: async (connection) => {
				const state = await newClient(connection).State();
				schedule();
				return { log: "", id: state.lastUpdateId };
			},
		});
	} catch (error) {
		if (ended) return;
		gate(h("h2", {}, "Not connected"), h("p", {}, reason(error)), h("p", {}, "Is ", h("code", {}, "comms-chat-teamd serve"), " running?"));
		return;
	}
	live = connection;
	if (ended) { void connection.close().catch(() => {}); return; }
	client = newClient(connection);
	// For diagnosing a page: ?debug puts the model and the client in reach
	// of the browser's console.
	if (new URLSearchParams(location.search).has("debug")) Object.assign(window, { chat: { model, client } });
	schedule();
}

void start();
