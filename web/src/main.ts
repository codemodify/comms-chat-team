// The web UI: the client daemon's state (clientapi) in a page. It talks to
// the client daemon only, over goframework.io's application protocol on a
// WebSocket beside the page, which comms-chat-team-wui passes on to the
// daemon with the daemon's token. The page holds no secret: the browser is
// let in by comms-chat-team-wui's session, which its launch link started.
//
// The page follows the desktop UI the owner signed off on 2026-11-16
// (internal/gui), in its own look: a top bar (the org, the user's avatar
// with their status and account, Admin, Settings), the problem strip, a
// rail switching the sidebar between direct messages, channels and search,
// the conversation's place (the conversation, Browse channels, a search's
// results) and the details panel on the right (a thread, threads or
// topics, members, files, About) beside a divider that keeps its place.

import { connect, type Connection } from "app-client-typescript";
import {
	clientEvents, clientStates, newClient, Notify, type BotAdded, type Bridge, type BridgeTest, type ChannelFile, type Client, type ClientapiChannel, type Connector, type ConnectorField,
	type Device, type DirectoryEntry, type File, type ImportPreview, type Imported, type InviteCreated, type Message, type OutboxItem, type Outgoing, type Person, type Presence, type Reauth,
	type ReauthGrant, type Receipt, type SearchHit, type SignInMethods, type State, type Topic, type Typing, type Update, type User,
} from "./clientapi.ts";

const historyLimit = 200;

// --- the page's model

type View = "chat" | "explore" | "search"; // what the conversation's place shows
type Panel = "" | "thread" | "threads" | "members" | "files" | "about"; // the details panel; "" closed
type Pane = "direct" | "channels" | "search"; // the rail's

interface Model {
	state: State | null;
	channel: string; // the channel open (the conversation shows all of it; topics and threads open in the panel)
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
	view: View;
	panel: Panel;
	pane: Pane;
	ratio: number; // the conversation's share beside the details panel
	searches: string[]; // the recent searches, newest first
	threadOf: string; // the panel's thread: its first message
	threadTopic: string; // the panel's topic (or the thread's), once it exists
	threadMessages: Message[];
	newTopic: string; // a topic on its way: its title
	topicShow: number; // the topic list's Open, Resolved, All
	exploreShow: number; // Browse's All, Not joined, Joined, Archived
	directory: Map<string, DirectoryEntry>;
	searchQuery: string;
	searchHits: SearchHit[];
	searchNote: string;
	files: ChannelFile[];
	filesKey: string; // what the files were read for
	memberSelected: string;
	daemonLost: boolean;
}

// discard is a first Escape on refused messages (escapeDiscard): the
// channel it was in, "" for none, and its timer.
const discard: { channel: string; timer?: number } = { channel: "" };

const model: Model = {
	state: null, channel: "", topics: [], messages: [], receipts: [], more: false, firstUnread: 0, marked: new Map(), seen: new Map(), public: new Map(), pending: [], blobs: new Map(),
	presence: new Map(), typing: [], admin: "", view: "chat", panel: "", pane: "channels", ratio: 0.5, searches: [], threadOf: "", threadTopic: "", threadMessages: [], newTopic: "",
	topicShow: 0, exploreShow: 0, directory: new Map(), searchQuery: "", searchHits: [], searchNote: "", files: [], filesKey: "", memberSelected: "", daemonLost: false,
};
let client: Client;

// selected is the message selected in the conversation and in the thread
// panel (a click, or Up and Down with the keyboard in the messages): the
// GUI's Ctrl+R and Ctrl+Shift+Y/R/E/D/A/S act on it, its hover bar shows.
const selected = { main: "", thread: "" };

// --- what the page remembers of itself (the GUI's gui-state.json): the
// rail's pane, the panel's width, the recent searches. In this browser
// only, and the page works without it.

const kept = {
	get(key: string): string | null {
		try { return window.localStorage.getItem("comms-chat-team-wui." + key); } catch { return null; }
	},
	set(key: string, value: string): void {
		try { window.localStorage.setItem("comms-chat-team-wui." + key, value); } catch { /* not kept */ }
	},
};

// applyTheme sets the page's look: Light (the default) or Dark, picked in
// Settings › Appearance and kept in this browser (the owner, 2026-11-18:
// a page offers those two).
function applyTheme(theme: string | null): void {
	if (theme === "dark") document.documentElement.dataset.theme = "dark";
	else delete document.documentElement.dataset.theme;
}
applyTheme(kept.get("theme"));

function loadKept(): void {
	const pane = kept.get("pane");
	if (pane === "direct" || pane === "channels" || pane === "search") model.pane = pane;
	const ratio = Number(kept.get("ratio"));
	if (ratio > 0.15 && ratio < 0.85) model.ratio = ratio;
	try {
		const searches = JSON.parse(kept.get("searches") ?? "[]");
		if (Array.isArray(searches)) model.searches = searches.filter((s) => typeof s === "string").slice(0, 12);
	} catch { /* none */ }
}
loadKept();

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
function channelIn(id: string): ClientapiChannel | undefined { return channels().find((c) => c.id === id); }
function current(): ClientapiChannel | undefined { return channelIn(model.channel); }
function topicById(id: string | undefined): Topic | undefined { return id ? model.topics.find((t) => t.id === id) : undefined; }
function userOf(id: string): User | undefined { return model.state?.users?.find((u) => u.id === id); }
function handleOf(id: string): string { return userOf(id)?.handle ?? "someone"; }
function nameOf(id: string): string { const user = userOf(id); return user?.name || user?.handle || "someone"; }
function people(): User[] {
	const me = model.state?.me.id;
	return (model.state?.users ?? []).filter((u) => u.id !== me && !u.deactivated && u.role !== "contact")
		.sort((a, b) => (a.name || a.handle).toLowerCase().localeCompare((b.name || b.handle).toLowerCase()));
}
function others(channel: ClientapiChannel): string[] { return (channel.members ?? []).filter((id) => id !== model.state?.me.id); }
// directName is a direct conversation's name: its other people's names.
function directName(channel: ClientapiChannel): string {
	const names = others(channel).map(nameOf);
	return names.length ? names.join(", ") : nameOf(model.state?.me.id ?? "") + " (you)";
}
function channelTitle(channel: ClientapiChannel): string {
	return channel.direct ? directName(channel) : (channel.private ? "🔒 " : "# ") + channel.name;
}
function plural(n: number, one: string, many: string): string { return n === 1 ? one : many; }
function capital(text: string): string { return text ? text[0].toUpperCase() + text.slice(1) : text; }
function excerptOf(text: string): string {
	const words = text.split(/\s+/).filter(Boolean).join(" ");
	return words.length > 80 ? words.slice(0, 79) + "…" : words;
}

// platformName is a connector's platform, as people call it.
function platformName(connector: string | undefined): string {
	const name = (connector ?? "").replace(/^bridge-/, "");
	return ({ mastodon: "Mastodon", bluesky: "Bluesky", feed: "a web feed" } as Record<string, string>)[name] ?? name;
}

// isPublic: the composer of a bridged channel sends to the platform; the
// channel's default until switched (Ctrl+P), never by itself.
function isPublic(channel: ClientapiChannel): boolean {
	return model.public.get(channel.id) ?? !!channel.bridgePublic;
}

function togglePublic(): void {
	const channel = current();
	if (!channel?.bridge) { toast("Only a bridged channel sends to another platform."); return; }
	model.public.set(channel.id, !isPublic(channel));
	drawComposer();
}

// channelSlug is a channel's name as typed made one: lower case, words
// joined by dashes ("Customer Feedback" -> "customer-feedback").
function channelSlug(typed: string): string {
	let out = "", dash = false;
	for (const r of typed.trim().replace(/^#/, "").toLowerCase()) {
		if (/[\p{L}\p{N}_]/u.test(r)) {
			if (dash && out) out += "-";
			dash = false;
			out += r;
		} else {
			dash = true;
		}
	}
	return out;
}

// topicTitleFrom proposes a topic's title from a message: its first line,
// its Markdown marks left out, short.
function topicTitleFrom(text: string): string {
	let line = text.trim().split("\n")[0];
	line = line.replace(/\*\*|__|`|~~|> /g, "").replace(/^[ #*_-]+|[ #*_-]+$/g, "");
	const runes = [...line];
	return runes.length > 60 ? runes.slice(0, 59).join("").trim() + "…" : line;
}

function clockTime(at: string): string { return new Date(at).toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" }); }

// ago says when, roughly: "just now", "5 minutes ago", "2 hours ago", a date.
function ago(at: string | undefined): string {
	if (!at || at.startsWith("0001-")) return "never";
	const d = Date.now() - Date.parse(at);
	if (d < 60_000) return "just now";
	if (d < 3_600_000) { const n = Math.floor(d / 60_000); return `${n} ${plural(n, "minute", "minutes")} ago`; }
	if (d < 86_400_000) { const n = Math.floor(d / 3_600_000); return `${n} ${plural(n, "hour", "hours")} ago`; }
	return new Date(at).toLocaleDateString();
}

// timeWords is when, for a list: the time today, the day this week, a date else.
function timeWords(at: string): string {
	const when = new Date(at), now = new Date();
	if (when.toDateString() === now.toDateString()) return clockTime(at);
	if (now.getTime() - when.getTime() < 6 * 86_400_000) return when.toLocaleDateString([], { weekday: "short" }) + " " + clockTime(at);
	return when.toLocaleDateString([], { month: "short", day: "numeric" });
}

const avatarColors = ["#e01e5a", "#2eb67d", "#ecb22e", "#36c5f0", "#4a154b", "#1264a3", "#e8912d", "#5b9a68"];
function avatarColor(id: string): string {
	let sum = 0;
	for (const c of id) sum = (sum * 31 + c.charCodeAt(0)) >>> 0;
	return avatarColors[sum % avatarColors.length];
}
function initials(name: string): string {
	const words = name.split(/\s+/).filter(Boolean);
	return ((words[0]?.[0] ?? "?") + (words.length > 1 ? words[words.length - 1][0] : "")).toUpperCase();
}
function avatar(userId: string, size = "", withPresence = false): HTMLElement {
	return h("span", { class: "face" + (size ? " " + size : ""), style: `background:${avatarColor(userId)}`, "aria-hidden": "true" }, initials(nameOf(userId)),
		withPresence ? h("span", { class: "presence " + (model.presence.get(userId) ?? "offline") }) : null);
}

function reason(error: unknown): string {
	const text = error instanceof Error ? error.message : String(error);
	const at = text.lastIndexOf("chatapi: ");
	if (text.includes("clientapi: the server is not reachable")) return "the server is not reachable now";
	return at >= 0 ? text.slice(at + "chatapi: ".length) : text;
}

function toast(text: string, good = false): void {
	let shelf = document.getElementById("toasts");
	if (!shelf) { shelf = h("div", { id: "toasts", class: "toasts", "aria-live": "polite" }); document.body.append(shelf); }
	const note = h("div", { class: "toast" + (good ? " good" : "") }, text);
	shelf.append(note);
	setTimeout(() => note.remove(), 4000);
}
const told = (text: string) => toast(text, true);

// background runs a change, and says how it went.
async function background(change: () => Promise<unknown>, failed: string, succeeded = ""): Promise<boolean> {
	try {
		await change();
		if (succeeded) told(succeeded);
		return true;
	} catch (error) {
		toast(failed + ": " + reason(error));
		return false;
	}
}

const pause = (ms: number) => new Promise<void>((resolve) => setTimeout(resolve, ms));

// --- reading

let reloading: Promise<void> | null = null;
let again = false;

// reload reads the state, the conversation open and the panel's thread,
// and draws them; asked while it runs, it runs once more after.
async function reload(): Promise<void> {
	if (reloading) { again = true; return reloading; }
	reloading = (async () => {
		do {
			again = false;
			const state = await client.State();
			model.daemonLost = false;
			if (!state.known && model.state?.known) {
				// Signed out, or another user signed in: nothing of the one before stays.
				model.channel = ""; model.messages = []; model.topics = []; model.receipts = []; model.panel = ""; model.view = "chat";
				closeThread();
				model.seen.clear(); model.marked.clear();
			}
			model.state = state;
			if (model.channel && !(state.channels ?? []).some((c) => c.id === model.channel)) {
				// Gone (deleted, or left while private): #general instead.
				model.channel = "";
				closeThread();
				if (model.panel === "thread") model.panel = "";
			}
			if (!model.channel) { model.channel = generalOr(state); loadDraft(); }
			const channel = model.channel, threadTopic = model.threadTopic;
			let topics: Topic[] = [], messages: Message[] = [], receipts: Receipt[] = [], thread: Message[] = [], more = false;
			const open = current();
			if (open && (open.member || !open.private)) {
				topics = (await client.Topics({ channelId: channel })) ?? [];
				if (open.topics !== "required") {
					const page = await client.History({ channelId: channel, limit: historyLimit });
					messages = page.messages ?? [];
					more = page.more;
				}
				if (threadTopic) thread = (await client.History({ channelId: channel, topicId: threadTopic, limit: historyLimit }).catch(() => ({ messages: [] }))).messages ?? [];
				receipts = (await client.Receipts(channel).catch(() => [])) ?? [];
			}
			if (channel === model.channel) {
				// the older messages scrolled up to stay
				const first = messages[0]?.seq;
				const older = first === undefined ? [] : model.messages.filter((m) => m.channelId === channel && m.seq < first);
				model.topics = topics; model.messages = [...older, ...messages]; model.more = older.length ? model.more : more; model.receipts = receipts;
				if (threadTopic && threadTopic === model.threadTopic) model.threadMessages = thread;
			}
			for (const m of [...messages, ...thread]) model.seen.set(m.id, m);
			for (const t of model.topics) {
				if (model.threadOf && !model.threadTopic && t.rootId === model.threadOf) {
					// The thread now exists: its replies once read.
					model.threadTopic = t.id; again = true;
				}
				if (model.newTopic && !t.rootId && t.title.toLowerCase() === model.newTopic.toLowerCase()) {
					// The topic now exists: the panel shows it, its messages once read.
					model.threadOf = ""; model.threadTopic = t.id; model.newTopic = ""; again = true;
				}
			}
			draw();
			markRead();
		} while (again);
	})().finally(() => { reloading = null; });
	return reloading;
}

// until reads the state again until ready holds (ten seconds at most),
// then runs then: a channel or topic just made, joined or moved reaches the
// client daemon by the server's event, a moment after the call returned.
async function until(ready: () => boolean, then: () => void): Promise<void> {
	const deadline = Date.now() + 10_000;
	for (;;) {
		await reload().catch(() => undefined);
		if (ready() || Date.now() > deadline) break;
		await pause(60);
	}
	then();
}
const known = (id: string, member: boolean) => () => { const c = channelIn(id); return !!c && (!member || c.member); };

// generalOr is #general, where the page goes first and when the channel
// open is deleted, else the first channel of the sidebar.
function generalOr(state: State): string {
	const general = (state.channels ?? []).find((c) => c.name === "general" && !c.direct && c.member);
	if (general) return general.id;
	const member = (state.channels ?? []).filter((c) => c.member)
		.sort((a, b) => (a.direct ? 1 : 0) - (b.direct ? 1 : 0) || (a.groupId ? 1 : 0) - (b.groupId ? 1 : 0) || a.name.localeCompare(b.name));
	return member[0]?.id ?? "";
}

// take is told each update, in order: the page redraws after a burst of
// them, and tells a notification as it comes (not one kept while away).
function take(update: Update): void {
	if (update.kind === Notify && update.notify && Date.now() - Date.parse(update.at) < 60_000) {
		notify(update.notify.title, update.notify.body, update.notify.message);
	}
	schedule();
}

// notify shows a browser notification, once the person allowed them; a
// click on it opens the conversation.
function notify(title: string, body: string, message: Message): void {
	if (!("Notification" in window) || Notification.permission !== "granted") return;
	const shown = message.channelId === model.channel && model.view === "chat" && (!message.topicId || !topicById(message.topicId)?.rootId)
		|| (!!model.threadTopic && message.topicId === model.threadTopic);
	if (document.hasFocus() && shown) return; // on the screen
	const note = new Notification(title, { body, tag: message.channelId });
	note.onclick = () => { window.focus(); openMessage(message); note.close(); };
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
	const channel = model.channel, before = model.messages[0].seq;
	const page = await client.History({ channelId: channel, beforeSeq: before, limit: historyLimit });
	if (channel !== model.channel || model.messages[0]?.seq !== before) return;
	const list = $("messages");
	const fromBottom = list.scrollHeight - list.scrollTop;
	model.messages = [...(page.messages ?? []), ...model.messages];
	for (const m of page.messages ?? []) model.seen.set(m.id, m);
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
	if (!channel || !channel.member || channel.unread === 0 || model.view !== "chat" || !atBottom() || document.visibilityState !== "visible") return;
	if ((model.marked.get(channel.id) ?? 0) >= channel.lastSeq) return;
	model.marked.set(channel.id, channel.lastSeq);
	void client.MarkRead({ channelId: channel.id, seq: channel.lastSeq });
}

// --- opening conversations

// openChannel shows a channel's conversation (its topic list when it keeps
// every message in a topic).
function openChannel(id: string): void {
	if (id === model.channel && model.view === "chat") return;
	saveDraft();
	if (id !== model.channel) {
		const target = channelIn(id);
		model.firstUnread = target && target.unread > 0 ? target.lastSeq - target.unread + 1 : 0;
		model.topics = []; model.messages = []; model.pending = [];
		selected.main = "";
		closeThread();
		if (model.panel === "thread") model.panel = "";
		model.memberSelected = "";
	}
	model.view = "chat"; model.channel = id; model.newTopic = "";
	draw();
	drawPending();
	loadDraft();
	scrollToBottom();
	focusComposer();
	void reload();
}

// openTopic shows a topic (or a thread) of the channel open in the details
// panel, to the right of the conversation.
function openTopic(id: string): void {
	const t = topicById(id);
	if (!t) return;
	model.view = "chat";
	model.threadOf = t.rootId ?? ""; model.threadTopic = id; model.threadMessages = []; model.newTopic = "";
	selected.thread = "";
	showPanel("thread");
	focusThreadComposer();
	void reload();
}

// openThread opens a message's thread: its topic for a named topic's
// message, else its thread, in the details panel.
function openThread(messageId: string): void {
	const m = model.seen.get(messageId);
	if (!m) return;
	const t = topicById(m.topicId);
	if (t && !t.rootId) { openTopic(t.id); return; }
	openThreadPanel(messageId);
}

function openThreadPanel(rootId: string): void {
	model.threadOf = rootId; model.threadTopic = model.topics.find((t) => t.rootId === rootId)?.id ?? ""; model.threadMessages = []; model.newTopic = "";
	selected.thread = "";
	showPanel("thread");
	focusThreadComposer();
	void reload();
}

function closeThread(): void { model.threadOf = ""; model.threadTopic = ""; model.threadMessages = []; }

// openMessage opens the conversation a message is in: its channel, and its
// topic or thread in the panel.
function openMessage(m: Message): void {
	openChannel(m.channelId);
	if (m.topicId) void until(() => model.channel === m.channelId && !!topicById(m.topicId), () => { if (topicById(m.topicId)) openTopic(m.topicId!); });
}

// showPanel opens the details panel on p, or closes it for "".
function showPanel(p: Panel): void {
	model.panel = p;
	if (p !== "thread") closeThread();
	if (p === "members") model.memberSelected = "";
	draw();
}

// togglePanel opens the details panel on p, or closes it when it shows p.
function togglePanel(p: Panel): void {
	if (!current()) return;
	if (model.panel === p) { showPanel(""); focusComposer(); return; }
	showPanel(p);
}

function showView(v: View): void {
	model.view = v;
	draw();
}

// back takes one step back, as Escape does: a popover, the details panel,
// search results or Browse.
function back(): boolean {
	if (closePopover()) return true;
	if (model.panel) { showPanel(""); focusComposer(); return true; }
	if (model.view !== "chat") {
		if (model.view === "search") { const field = document.getElementById("search-field") as HTMLInputElement | null; if (field) field.value = ""; }
		showView("chat");
		focusComposer();
		return true;
	}
	return false;
}

// step opens the next or previous conversation of the sidebar, or the next
// with unread messages.
function step(direction: number, unreadOnly: boolean): void {
	const list = sidebarRows().filter((c) => c.member || c.id === model.channel);
	if (!list.length) return;
	const at = list.findIndex((c) => c.id === model.channel);
	for (let i = 1; i <= list.length; i++) {
		const next = list[(((at + direction * i) % list.length) + list.length) % list.length];
		if (!unreadOnly || next.unread > 0) return openChannel(next.id);
	}
}

// --- drafts

function draftText(): string { return (document.getElementById("composer") as HTMLTextAreaElement | null)?.value ?? ""; }

function saveDraft(): void {
	if (!model.channel || !document.getElementById("composer")) return;
	const text = draftText();
	const saved = model.state?.drafts?.find((d) => d.channelId === model.channel && !d.topicId)?.text ?? "";
	if (text !== saved) void client.SetDraft({ channelId: model.channel, text, saved: new Date().toISOString() });
}

function loadDraft(): void {
	const composer = document.getElementById("composer") as HTMLTextAreaElement | null;
	if (!composer) return;
	composer.value = model.state?.drafts?.find((d) => d.channelId === model.channel && !d.topicId)?.text ?? "";
	fitComposer(composer);
}

// --- sending

function topicListShown(): boolean { return current()?.topics === "required"; }

async function send(): Promise<void> {
	const composer = document.getElementById("composer") as HTMLTextAreaElement | null;
	const channel = current();
	if (!composer || !channel) return;
	const text = composer.value;
	if (!text.trim() && !model.pending.length) return;
	if (!channel.member) { toast(`Join #${channel.name} first (Ctrl+J).`); return; }
	const out: Outgoing = { channelId: channel.id, text, files: model.pending.map((f) => f.id) };
	if (channel.bridge) out.public = isPublic(channel);
	if (topicListShown()) {
		const field = $("topic-field") as HTMLInputElement;
		const title = field.value.trim();
		if (!title) { toast("Give the topic a title first."); field.focus(); return; }
		out.topicTitle = title;
		closeThread();
		model.newTopic = title;
		const existing = model.topics.find((t) => !t.rootId && t.title.toLowerCase() === title.toLowerCase());
		if (existing) { out.topicTitle = undefined; out.topicId = existing.id; model.threadTopic = existing.id; model.newTopic = ""; }
		field.value = "";
		model.panel = "thread"; // the topic opens on the right
	}
	composer.value = "";
	fitComposer(composer);
	model.pending = [];
	drawPending();
	draw();
	scrollToBottom();
	try {
		await client.Send(out);
		void client.SetDraft({ channelId: channel.id, text: "", saved: new Date().toISOString() });
	} catch (error) {
		toast("Not sent: " + reason(error));
	}
	void reload();
}

// sendThread sends the panel's reply: into its topic, its thread, or the
// topic on its way.
async function sendThread(): Promise<void> {
	const composer = document.getElementById("thread-composer") as HTMLTextAreaElement | null;
	const channel = current();
	if (!composer || !channel || !composer.value.trim() || (!model.threadOf && !model.threadTopic && !model.newTopic)) return;
	const out: Outgoing = { channelId: channel.id, text: composer.value };
	if (model.threadTopic) out.topicId = model.threadTopic;
	else if (model.threadOf) out.threadOf = model.threadOf;
	else out.topicTitle = model.newTopic;
	if (channel.bridge) out.public = isPublic(channel);
	composer.value = "";
	fitComposer(composer);
	try { await client.Send(out); } catch (error) { toast("Not sent: " + reason(error)); }
	void reload();
}

// outbox retries or discards messages the server refused: those named, or
// every one of the channel open (Alt+R; Escape twice, escapeDiscard).
function outbox(retry: boolean, ...ids: string[]): void {
	if (!ids.length) ids = (model.state?.outbox ?? []).filter((o) => o.state === "failed" && o.message.channelId === model.channel).map((o) => o.clientMsgId);
	for (const id of ids) void (retry ? client.Retry(id) : client.Discard(id)).catch((error) => toast((retry ? "Not sent again: " : "Not dropped: ") + reason(error)));
}

// --- drawing

function draw(): void {
	const root = $("root");
	const state = model.state;
	if (!state) return;
	if (state.connection.state === "offline" || state.connection.state === "signed-out") {
		closePopover();
		drawSignIn(state);
		return;
	}
	if (model.admin) {
		if (state.known && !isAdmin()) closeAdmin();
		else { drawAdmin(false); return; }
	}
	if (!root.querySelector(".app")) buildShell();
	drawTop();
	drawProblem();
	drawRail();
	drawSidebar();
	drawPlace();
	drawPanel();
	drawLayout();
	drawTitle();
}

// buildShell makes the page's frame once: what is drawn later fills it.
function buildShell(): void {
	const railButton = (pane: Pane, glyph: string, label: string) =>
		h("button", { class: "rail-button", id: "rail-" + pane, "data-pane": pane, title: label, "aria-label": label, onclick: () => showPane(pane) },
			h("span", { class: "glyph", "aria-hidden": "true" }, glyph), h("span", { class: "badge", hidden: true }));
	const searchField = h("input", { type: "search", id: "search-field", placeholder: "Search", "aria-label": "Search", autocomplete: "off",
		onkeydown: (e: KeyboardEvent) => { if (e.key === "Enter") { e.preventDefault(); runSearch((e.target as HTMLInputElement).value); } } });
	$("root").replaceChildren(h("div", { class: "app" },
		h("header", { class: "topbar", id: "topbar" },
			h("div", { class: "org", id: "org" }),
			h("div", { class: "grow" }),
			h("button", { class: "me", id: "account", onclick: (e: Event) => accountPopover(e.currentTarget as HTMLElement) }),
			h("button", { class: "top-button", id: "admin", hidden: true, title: "Admin: people, invites, groups, channels, bridges, imports, agents, the server", onclick: () => openAdmin("people") },
				h("span", { "aria-hidden": "true" }, "🛡"), " Admin"),
			h("button", { class: "top-button", id: "settings", title: "Settings (Ctrl+,)", "aria-label": "Settings (Ctrl+,)", onclick: () => openSettings("") }, h("span", { "aria-hidden": "true" }, "⚙"))),
		h("div", { class: "problem", id: "problem", role: "status", hidden: true }),
		h("div", { class: "body" },
			h("nav", { class: "rail", id: "rail", "aria-label": "Panes" }, railButton("direct", "@", "Direct messages"), railButton("channels", "#", "Channels"), railButton("search", "⌕", "Search (Ctrl+F)")),
			h("nav", { class: "side", id: "side" },
				h("div", { class: "pane", id: "pane-direct", "aria-label": "Direct messages" }, h("div", { id: "directs" })),
				h("div", { class: "pane", id: "pane-channels", "aria-label": "Channels" }, h("div", { id: "channels" })),
				h("div", { class: "pane search-pane", id: "pane-search", "aria-label": "Search" }, searchField,
					h("p", { class: "help" }, "Words, and from:@handle, in:#channel, topic:title, before:2026-11-03, after:2026-11-01."),
					h("div", { class: "section-title" }, "RECENT"),
					h("div", { class: "recent", id: "recent-searches", "aria-label": "Recent searches" }))),
			h("div", { class: "work", id: "work" },
				h("div", { class: "place", id: "place" }, buildChat(), buildExplore(), buildResults()),
				h("div", { class: "divider", id: "divider", role: "separator", "aria-orientation": "vertical", "aria-label": "The details panel's width", tabindex: 0, hidden: true }),
				buildPanel()))));
	wireDivider();
	loadDraft();
}

// drawTitle names the page after the org, its mentions counted.
function drawTitle(): void {
	const state = model.state!;
	const mentions = channels().reduce((sum, ch) => sum + (ch.member ? ch.mentions : 0), 0);
	document.title = (mentions ? `(${mentions}) ` : "") + (state.known ? state.org.name + " · " : "") + "comms-chat-team";
}

// --- the top bar: the org, the user's avatar, Admin, Settings

function quietWords(): string {
	const dnd = model.state?.prefs?.doNotDisturb;
	if (!dnd?.on) return "";
	if (!dnd.until) return "do not disturb";
	const until = new Date(dnd.until);
	if (until.getTime() <= Date.now()) return "";
	return "do not disturb until " + until.toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" });
}

function presenceWords(state: string | undefined): string {
	return state === "online" ? "online" : state === "away" ? "away" : state === "busy" ? "do not disturb" : "offline";
}

function myStatus(): string {
	const quiet = quietWords();
	if (quiet) return capital(quiet);
	return capital(presenceWords(model.presence.get(model.state?.me.id ?? "") ?? "online"));
}

function drawTop(): void {
	const state = model.state!;
	const org = state.known && state.org.name ? state.org.name : "comms-chat-team";
	$("org").textContent = org;
	const field = document.getElementById("search-field") as HTMLInputElement | null;
	if (field) field.placeholder = "Search " + org;
	const me = $("account");
	me.hidden = !state.known;
	if (state.known) {
		const busy = !!quietWords();
		const face = avatar(state.me.id);
		face.append(h("span", { class: "presence " + (busy ? "busy" : model.presence.get(state.me.id) ?? "online") }));
		me.replaceChildren(face);
		const words = (state.me.name || state.me.handle) + " · " + myStatus();
		me.title = words + ": your status and account";
		me.setAttribute("aria-label", "Your status and account: " + words);
	}
	$("admin").hidden = !(state.known && isAdmin());
	$("settings").hidden = !state.known;
}

// accountPopover is the user's status and account, under their avatar: who
// they are; notifications paused for how long, or until when with Turn it
// off; Account and security; Sign out.
function accountPopover(anchor: HTMLElement): void {
	const me = model.state?.me;
	if (!me) return;
	if (closePopover()) return;
	const set = async (on: boolean, minutes: number, said: string) => {
		closePopover();
		await background(() => client.SetDoNotDisturb(on ? { on, until: minutes ? new Date(Date.now() + minutes * 60_000).toISOString() : undefined } : { on: false }), "Not changed", said);
	};
	const quiet = quietWords();
	const lengths: [number, string][] = [[30, "30 min"], [60, "1 hour"], [480, "8 hours"], [0, "Until I turn it off"]];
	const dnd = quiet
		? [h("p", { class: "muted" }, capital(quiet) + ": no notifications; others see you busy."),
			h("div", { class: "row" }, h("button", { class: "action primary", id: "dnd-off", onclick: () => void set(false, 0, "Notifications are back.") }, "Turn it off"))]
		: [h("p", { class: "muted" }, "Pause notifications on every device of yours:"),
			h("div", { class: "row wrap" }, ...lengths.map(([minutes, words]) => h("button", { class: "action", "data-dnd": String(minutes), onclick: () => void set(true, minutes, "Do not disturb: no notifications.") }, words)))];
	popover(anchor, [
		h("div", { class: "who" }, h("strong", {}, me.name || me.handle), h("div", { class: "muted" }, `@${me.handle} · ${capital(me.role) || "Member"}`)),
		h("hr"),
		h("div", { class: "title" }, "Do not disturb"), ...dnd,
		h("hr"),
		h("div", { class: "column" },
			h("button", { class: "action", id: "me-security", onclick: () => { closePopover(); openSettings("security"); } }, "Account and security…"),
			h("button", { class: "action", id: "me-signout", onclick: () => { closePopover(); void signOutDevice(); } }, "Sign out of this device…")),
	], "me-popover", "me-popover");
}

// --- the problem strip: what is wrong now, in a sentence, the worst first

function problem(): string {
	const state = model.state!;
	const c = state.connection;
	const waiting = (state.outbox ?? []).filter((o) => o.state === "pending").length;
	const server = (c.server ?? "").replace(/^wss?:\/\//, "").replace(/\/clients$/, "");
	if (model.daemonLost) return "Reconnecting to comms-chat-teamd…";
	if (c.state === "connecting" && waiting > 0) return `Offline. ${waiting} ${plural(waiting, "message", "messages")} will send when ${server} is back.`;
	if (c.state === "connecting") return "Can't reach " + server + " · trying again" + (c.error ? ` (${c.error})` : "");
	if (c.state === "syncing" && Date.now() - Date.parse(c.since) > 2000) return "Catching up…";
	return "";
}

let syncingTimer = 0;
function drawProblem(): void {
	const strip = document.getElementById("problem");
	if (!strip || !model.state) return;
	const text = problem();
	if (model.state.connection.state === "syncing" && !text && !syncingTimer) {
		syncingTimer = window.setTimeout(() => { syncingTimer = 0; drawProblem(); }, 2100); // said if it lasts
	}
	strip.hidden = text === "";
	strip.textContent = text;
}

// --- the rail: direct messages, channels, search

function showPane(pane: Pane): void {
	model.pane = pane;
	kept.set("pane", pane);
	drawRail();
}

// focusSearch shows the search pane and puts the keyboard in its field (Ctrl+F).
function focusSearch(): void {
	showPane("search");
	const field = document.getElementById("search-field") as HTMLInputElement | null;
	field?.focus();
	field?.select();
}

function drawRail(): void {
	if (!document.getElementById("rail")) return;
	let direct = 0, mentions = 0, unread = 0;
	for (const c of channels()) {
		if (!c.member) continue;
		if (c.direct) direct += c.unread;
		else { mentions += c.mentions; if (c.unread > 0) unread++; }
	}
	const label: Record<Pane, string> = {
		direct: direct ? `Direct messages (${direct} unread)` : "Direct messages",
		channels: mentions || unread ? `Channels (${mentions} mentions, ${unread} with unread)` : "Channels",
		search: "Search (Ctrl+F)",
	};
	const count: Record<Pane, number> = { direct, channels: mentions, search: 0 };
	for (const pane of ["direct", "channels", "search"] as Pane[]) {
		const button = $("rail-" + pane);
		button.classList.toggle("active", model.pane === pane);
		button.setAttribute("aria-pressed", String(model.pane === pane));
		button.title = label[pane];
		button.setAttribute("aria-label", label[pane]);
		const badge = button.querySelector(".badge") as HTMLElement;
		badge.hidden = count[pane] === 0;
		badge.textContent = String(count[pane]);
		$("pane-" + pane).hidden = model.pane !== pane;
	}
	drawRecent();
}

// --- the sidebar: the channels at the top level, each group's, the direct
// conversations; a channel not joined only while it is open (Browse finds
// the others)

function levelOf(channelId: string): string { return model.state?.prefs?.notify?.[channelId] ?? ""; }

function inSidebar(c: ClientapiChannel): boolean { return c.member || c.id === model.channel; }

function sidebarRows(): ClientapiChannel[] {
	const byName = (a: ClientapiChannel, b: ClientapiChannel) => a.name.toLowerCase().localeCompare(b.name.toLowerCase());
	const shown = channels().filter(inSidebar);
	const out = shown.filter((c) => !c.groupId && !c.direct).sort(byName);
	for (const group of [...(model.state?.groups ?? [])].sort((a, b) => a.name.toLowerCase().localeCompare(b.name.toLowerCase()))) {
		out.push(...shown.filter((c) => !c.direct && c.groupId === group.id).sort(byName));
	}
	out.push(...shown.filter((c) => c.direct).sort((a, b) => directName(a).localeCompare(directName(b))));
	return out;
}

function sectionHead(title: string, ...buttons: Child[]): HTMLElement {
	return h("div", { class: "section" }, h("span", { class: "section-title" }, title.toUpperCase()), h("span", { class: "section-buttons" }, ...buttons));
}

function sideRow(channel: ClientapiChannel): HTMLElement {
	const muted = levelOf(channel.id) === "none";
	const unread = channel.member && channel.unread > 0 && !muted;
	const classes = ["channel", channel.member && "member", unread && "unread", channel.id === model.channel && model.view === "chat" && "active", muted && "muted", !channel.member && "not-joined"];
	const peers = others(channel);
	const mark = channel.direct
		? h("span", { class: "mark" }, avatar(peers[0] ?? model.state?.me.id ?? "", "small", peers.length === 1))
		: h("span", { class: "mark glyph", "aria-hidden": "true" }, channel.private ? "🔒" : "#");
	const name = channel.direct ? directName(channel) : channel.name + (channel.bridge ? "  ⇄" : "");
	let words = (channel.direct ? directName(channel) : (channel.private ? "🔒 " : "# ") + channel.name);
	if (channel.direct && peers.length === 1) words += ", " + presenceWords(model.presence.get(peers[0]));
	if (channel.bridge) words += ", bridged to " + platformName(channel.bridge);
	if (!channel.member) words += ", not joined";
	else if (channel.mentions > 0) words += `, @${channel.mentions}`;
	else if (channel.unread > 0) words += `, ${channel.unread} unread`;
	if (muted) words += ", muted";
	const label = channel.direct ? directName(channel) : "#" + channel.name;
	const bell = channel.member ? h("button", { class: "bell", title: muted ? "Unmute " + label : "Mute " + label + ": no notifications, dimmed in the list",
		"aria-label": muted ? "Unmute " + label : "Mute " + label, onclick: () => void background(() => client.SetNotify({ channelId: channel.id, level: muted ? "" : "none" }), "Not changed") }, muted ? "🔕" : "🔔") : null;
	return h("div", { class: "side-row", "data-channel-id": channel.id },
		h("button", { class: classes.filter(Boolean).join(" "), onclick: () => openChannel(channel.id), title: channel.purpose ?? "", "aria-label": words, "aria-current": channel.id === model.channel ? "page" : false },
			mark, h("span", { class: "name" }, name),
			channel.mentions > 0 && channel.member ? h("span", { class: "badge mention" }, "@" + channel.mentions)
				: unread && levelOf(channel.id) === "all" ? h("span", { class: "badge" }, String(channel.unread)) : null),
		bell);
}

function drawSidebar(): void {
	const state = model.state!;
	const byName = (a: ClientapiChannel, b: ClientapiChannel) => a.name.toLowerCase().localeCompare(b.name.toLowerCase());
	const shown = channels().filter(inSidebar);
	const list: Node[] = [sectionHead("Channels",
		h("button", { class: "plus", id: "new-channel", title: "New channel", "aria-label": "New channel", onclick: () => newChannel("") }, "+"),
		h("button", { class: "plus", id: "browse", title: "Browse channels (Ctrl+Shift+J)", "aria-label": "Browse channels (Ctrl+Shift+J)", onclick: openExplore }, "🧭"))];
	for (const c of shown.filter((c) => !c.groupId && !c.direct).sort(byName)) list.push(sideRow(c));
	for (const group of [...(state.groups ?? [])].sort((a, b) => a.name.toLowerCase().localeCompare(b.name.toLowerCase()))) {
		list.push(sectionHead(group.name, h("button", { class: "plus", "data-group": group.id, title: "New channel in " + group.name, "aria-label": "New channel in " + group.name, onclick: () => newChannel(group.id) }, "+")));
		for (const c of shown.filter((c) => !c.direct && c.groupId === group.id).sort(byName)) list.push(sideRow(c));
	}
	$("channels").replaceChildren(...list);
	const direct = shown.filter((c) => c.direct).sort((a, b) => directName(a).localeCompare(directName(b)));
	$("directs").replaceChildren(sectionHead("Direct messages",
		h("button", { class: "plus", id: "new-direct", title: "New direct message (Ctrl+O)", "aria-label": "New direct message (Ctrl+O)", onclick: newDirect }, "+")),
		...direct.map(sideRow), ...(direct.length ? [] : [h("p", { class: "hint" }, "Start a conversation with +")]));
}

// --- the conversation's place

function drawPlace(): void {
	$("chat").hidden = model.view !== "chat";
	$("explore").hidden = model.view !== "explore";
	$("results").hidden = model.view !== "search";
	if (model.view === "chat") drawConversation();
	if (model.view === "explore") drawExplore();
	if (model.view === "search") drawResults();
}

function buildChat(): HTMLElement {
	const topicField = h("input", { type: "text", id: "topic-field", placeholder: "Topic: what is it about?", "aria-label": "Topic", hidden: true,
		onkeydown: (e: KeyboardEvent) => { if (e.key === "Enter") { e.preventDefault(); focusComposer(); } } });
	const publicBar = h("div", { class: "public-bar", id: "public-bar", role: "group", "aria-label": "Send as (Ctrl+P)", hidden: true },
		h("button", { "data-public": "0", onclick: () => { const c = current(); if (c) { model.public.set(c.id, false); drawComposer(); } } }, "Internal note"),
		h("button", { "data-public": "1", onclick: () => { const c = current(); if (c) { model.public.set(c.id, true); drawComposer(); } } }, "Public"));
	const emoji: HTMLElement = h("button", { class: "tool", id: "composer-emoji", title: "Insert an emoji", "aria-label": "Insert an emoji", onclick: () => emojiPicker(emoji, insertEmoji) }, "☺");
	return h("section", { class: "chat", id: "chat" },
		h("div", { class: "header", id: "header" }),
		h("div", { class: "messages", id: "messages", tabindex: "0", "aria-label": "Messages", onscroll: onScroll, onclick: onMessagesClick, onkeydown: onMessagesKey }),
		h("div", { class: "topic-list", id: "topic-list", hidden: true }),
		h("div", { class: "typing", id: "typing", "aria-live": "polite" }),
		h("div", { class: "composer", id: "composing", ondragover: (e: DragEvent) => e.preventDefault(), ondrop: onDrop },
			topicField,
			h("div", { class: "pending", id: "pending" }),
			h("div", { class: "write" },
				h("input", { type: "file", id: "attach", multiple: true, hidden: true, onchange: (e: Event) => { const input = e.target as HTMLInputElement; void uploadAll(input.files); input.value = ""; } }),
				h("button", { class: "tool clip", title: "Attach a file (Ctrl+U), or drop it here", "aria-label": "Attach a file (Ctrl+U)", onclick: attachFile }, "📎"),
				publicBar,
				h("textarea", { id: "composer", rows: 1, "aria-label": "Message", onkeydown: onComposerKey, oninput: (e: Event) => { fitComposer(e.target as HTMLTextAreaElement); typed((e.target as HTMLTextAreaElement).value); } }),
				emoji,
				h("button", { class: "tool send", id: "send", title: "Send (Shift+Enter)", "aria-label": "Send (Shift+Enter)", onclick: () => void send() }, "➤")),
			h("div", { class: "public-line", id: "public-line", hidden: true })), // no key hints under it: the window has none (the owner, 2026-11-18)
		h("div", { class: "bar", id: "preview", hidden: true }, h("span", { class: "grow", id: "preview-text" }),
			h("button", { class: "action primary", id: "join", title: "Join (Ctrl+J)", onclick: () => void join() }, "Join channel")),
		h("div", { class: "bar", id: "archived", hidden: true }, h("span", { class: "grow muted" }, "Archived · read-only"),
			h("button", { class: "action", id: "unarchive", onclick: () => void setArchived(false) }, "Unarchive")));
}

function drawConversation(): void {
	drawHeader();
	const list = topicListShown();
	$("messages").hidden = list;
	$("topic-list").hidden = !list;
	if (list) drawTopicList(); else drawMessages();
	drawTyping();
	drawComposer();
}

function drawHeader(): void {
	const channel = current();
	const header = $("header");
	const state = model.state!;
	let title = "", purpose = "";
	if (!channel && state.known) { title = "Welcome to " + state.org.name; purpose = "Create a channel with + in the sidebar, or browse the channels with explore."; }
	else if (!channel) title = "Waiting for the server…";
	else if (channel.direct) {
		title = directName(channel);
		const peers = others(channel);
		purpose = peers.length === 1 ? "@" + handleOf(peers[0]) + " · " + presenceWords(model.presence.get(peers[0])) : `${(channel.members ?? []).length} people`;
	} else {
		title = channelTitle(channel);
		purpose = (channel.bridge ? "⇄ " + platformName(channel.bridge) + "   " : "") + (channel.purpose ?? "");
	}
	const buttons: Child[] = [];
	if (channel) {
		if (topicListShown() && channel.member) buttons.push(h("button", { class: "action", id: "new-topic", title: "Start a topic", onclick: newTopic }, "+ New topic"));
		const members = (channel.members ?? []).length;
		const required = channel.topics === "required";
		const threads = model.topics.filter((t) => t.rootId || required);
		const unread = threads.filter(topicUnread).length;
		const what = required ? "Topics" : "Threads";
		const headButton = (id: string, panel: Panel, label: string, glyph: string, badge: string, hidden = false) =>
			h("button", { class: "head-button" + (model.panel === panel ? " active" : ""), id, title: label, "aria-label": label, "aria-pressed": String(model.panel === panel), hidden, onclick: () => togglePanel(panel) },
				h("span", { "aria-hidden": "true" }, glyph), badge ? h("span", { class: "count" }, badge) : null);
		buttons.push(
			headButton("header-members", "members", `Members (${members})`, "👥", members ? String(members) : ""),
			headButton("header-threads", "threads", `${what} (${threads.length})`, "🧵", unread ? String(unread) : "", !!channel.direct || topicListShown()),
			headButton("header-files", "files", "Files", "📎", ""),
			headButton("header-about", "about", channel.direct ? "About this conversation (Ctrl+I)" : "About this channel (Ctrl+I)", "ⓘ", ""));
	}
	header.replaceChildren(h("h1", {}, title), h("span", { class: "purpose", title: purpose }, purpose), h("span", { class: "actions" }, ...buttons));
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

function hasThread(messageId: string): boolean { return model.topics.some((t) => t.rootId === messageId); }

function drawMessages(): void {
	const list = $("messages");
	const follow = atBottom();
	const channel = current();
	if (!channel) { list.replaceChildren(); return; }
	if (!channel.member && channel.private) { list.replaceChildren(h("div", { class: "empty" }, "This channel is private.")); return; }
	const threads = new Map(model.topics.filter((t) => t.rootId).map((t) => [t.rootId!, t]));
	const rows: Node[] = [];
	if (model.more) rows.push(h("div", { class: "empty" }, "Older messages are read as they come into sight…"));
	let previous: Message | undefined;
	let newLineDrawn = false;
	model.messages.forEach((message, i) => {
		let tag = "";
		if (message.topicId) {
			const topic = topicById(message.topicId);
			if (topic?.rootId) return; // a reply in a thread: under its first message's count
			if (topic) tag = topic.title;
		}
		const thread = threads.get(message.id);
		if (message.deleted && !thread) return; // a deleted message leaves nothing behind
		if (!newLineDrawn && model.firstUnread > 0 && message.seq >= model.firstUnread) {
			rows.push(h("div", { class: "newline" }, h("span", {}, "new")));
			newLineDrawn = true;
			previous = undefined;
		}
		const grouped = !!previous && previous.authorId === message.authorId && !tag && !previous.deleted
			&& new Date(message.created).getTime() - new Date(previous.created).getTime() < 5 * 60_000;
		const row = messageRow(message, { grouped, tag, thread, inThread: false });
		rows.push(row);
		if (i === model.messages.length - 1) {
			const who = seenBy(message);
			if (who.length) rows.push(h("div", { class: "seen" }, "✓ Seen by " + who.map(nameOf).join(", ")));
		}
		previous = message;
	});
	rows.push(...outboxRows(channel, (o) => !o.threadOf && !o.topicId && !o.topicTitle));
	if (!rows.length) {
		rows.push(h("div", { class: "empty" }, channel.direct ? `This is the start of your conversation with ${directName(channel)}.`
			: `This is the start of #${channel.name}.` + (channel.purpose ? " " + channel.purpose : "")));
	}
	keepingEditor(() => list.replaceChildren(...rows));
	if (follow) scrollToBottom();
}

// keepingEditor runs a redraw that moves the editor of a message edited in
// place, the keyboard kept in it.
function keepingEditor(run: () => void): void {
	const area = editing?.box.querySelector("textarea");
	const had = !!area && document.activeElement === area;
	run();
	if (had && area?.isConnected) area.focus();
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

// --- a topics channel's topic list: each topic's title, its messages and
// when it was last active, a ✓ once resolved, bold while unread; Open,
// Resolved or All; New topic in the header. A topic opens on the right.

function topicsOf(show: number, threads: boolean): Topic[] {
	return model.topics.filter((t) => !!t.rootId === threads && !(show === 0 && t.resolved) && !(show === 1 && !t.resolved))
		.sort((a, b) => Date.parse(b.lastActive) - Date.parse(a.lastActive));
}

function drawTopicList(): void {
	const shown = topicsOf(model.topicShow, false);
	const bar = h("div", { class: "segmented", id: "topic-show", role: "group", "aria-label": "Show topics" },
		...["Open", "Resolved", "All"].map((words, i) => h("button", { "data-show": String(i), "aria-pressed": String(model.topicShow === i), class: model.topicShow === i ? "active" : "",
			onclick: () => { model.topicShow = i; drawTopicList(); } }, words)));
	const empty = ["No open topics. Start one with New topic.", "No resolved topics yet.", "No topics yet. Start one with New topic."][model.topicShow];
	const rows = shown.map((t) => {
		const unread = topicUnread(t);
		const open = model.panel === "thread" && model.threadTopic === t.id;
		return h("button", { class: "topic-row" + (unread ? " unread" : "") + (t.resolved ? " resolved" : "") + (open ? " active" : ""), "data-topic": t.id, onclick: () => openTopic(t.id) },
			h("span", { class: "title" }, t.resolved ? h("span", { class: "check" }, "✓ ") : null, t.title),
			unread ? h("span", { class: "badge mention" }, "new") : null,
			h("span", { class: "line" }, `${t.replies} ${plural(t.replies, "message", "messages")} · active ${ago(t.lastActive)} · started by ${nameOf(t.createdBy)}`));
	});
	$("topic-list").replaceChildren(bar, ...(rows.length ? rows : [h("p", { class: "empty" }, empty)]));
}

// newTopic starts a topic: the topic field's title, then its first message.
function newTopic(): void {
	const c = current();
	if (!c || !c.member || c.direct) return;
	model.view = "chat";
	const field = document.getElementById("topic-field") as HTMLInputElement | null;
	if (field) { field.hidden = false; field.value = ""; field.focus(); }
}

// --- the composer

function drawComposer(): void {
	const channel = current();
	const joined = !!channel && channel.member && !channel.archived;
	$("composing").hidden = !joined;
	$("preview").hidden = !(channel && !channel.member && !channel.private);
	$("archived").hidden = !(channel && channel.member && channel.archived);
	if (!channel) return;
	if (!channel.member) {
		const n = (channel.members ?? []).length;
		$("preview-text").textContent = "You're previewing #" + channel.name + (n ? ` · ${n} ${plural(n, "member", "members")}` : "");
	}
	const wantsTopic = topicListShown();
	const field = $("topic-field") as HTMLInputElement;
	if (field.hidden === wantsTopic) { field.hidden = !wantsTopic; if (!wantsTopic) field.value = ""; }
	const composer = $("composer") as HTMLTextAreaElement;
	let placeholder = channel.direct ? "Message " + directName(channel) : "Message #" + channel.name;
	if (wantsTopic) placeholder = "The topic's first message";
	const bridged = !!channel.bridge;
	const bar = $("public-bar"), line = $("public-line");
	bar.hidden = !bridged; line.hidden = !bridged;
	const box = $("composing");
	box.classList.toggle("public", bridged && isPublic(channel));
	if (bridged) {
		const platform = platformName(channel.bridge);
		const publicMode = isPublic(channel);
		const [internal, outward] = Array.from(bar.querySelectorAll("button"));
		outward.textContent = "Public on " + platform;
		internal.classList.toggle("active", !publicMode); internal.setAttribute("aria-pressed", String(!publicMode));
		outward.classList.toggle("active", publicMode); outward.setAttribute("aria-pressed", String(publicMode));
		line.classList.toggle("warning", publicMode);
		line.textContent = publicMode ? "Replying publicly on " + platform + ": everyone there sees it." : "Internal note: the team sees it, " + platform + " does not.";
		placeholder = publicMode ? "Public reply on " + platform : "Internal note";
	}
	composer.placeholder = placeholder;
}

function fitComposer(composer: HTMLTextAreaElement): void {
	composer.style.height = "auto";
	composer.style.height = Math.min(composer.scrollHeight, window.innerHeight * 0.4) + "px";
}

function focusComposer(): void {
	const composer = document.getElementById("composer") as HTMLTextAreaElement | null;
	if (composer && !composer.closest("[hidden]")) composer.focus();
}

function focusThreadComposer(): void { setTimeout(() => (document.getElementById("thread-composer") as HTMLTextAreaElement | null)?.focus(), 0); }

// The composer's keys (the owner's GUI decision): Shift+Enter sends, Enter
// starts a line; Up in an empty composer edits the user's last message.
function onComposerKey(event: KeyboardEvent): void {
	const composer = event.target as HTMLTextAreaElement;
	if (event.key === "ArrowUp" && !event.altKey && !event.ctrlKey && composer.value === "" && editLast()) { event.preventDefault(); return; }
	if (event.key === "Enter" && event.shiftKey && !event.ctrlKey && !event.altKey && !event.isComposing) {
		event.preventDefault();
		void send();
	}
}

function insertEmoji(emoji: string): void {
	const composer = $("composer") as HTMLTextAreaElement;
	const at = composer.selectionStart ?? composer.value.length, end = composer.selectionEnd ?? at;
	composer.value = composer.value.slice(0, at) + emoji + composer.value.slice(end);
	composer.focus();
	composer.selectionStart = composer.selectionEnd = at + emoji.length;
	fitComposer(composer);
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

// drawTyping says who is typing in the conversation open.
function drawTyping(): void {
	const line = document.getElementById("typing");
	if (!line) return;
	const who: string[] = [];
	for (const t of model.typing) {
		if (t.channelId !== model.channel) continue;
		const name = nameOf(t.userId ?? "");
		if (!who.includes(name)) who.push(name);
	}
	line.textContent = who.length === 0 ? "" : who.length === 1 ? `${who[0]} is typing…` : who.length === 2 ? `${who[0]} and ${who[1]} are typing…`
		: who.length === 3 ? `${who[0]}, ${who[1]} and ${who[2]} are typing…` : `${who.length} people are typing…`;
}

// typed tells the daemon the user is typing, every 3 seconds at most
// (half of chatapi.TypingFor).
let lastTyping = 0;
function typed(text: string, topicId = ""): void {
	const channel = current();
	if (!text || !channel?.member || Date.now() - lastTyping < 3000) return;
	lastTyping = Date.now();
	void client.Typing({ channelId: channel.id, topicId: topicId || undefined }).catch(() => undefined);
}

async function join(): Promise<void> {
	const channel = current();
	if (!channel || channel.member) return;
	if (await background(() => client.JoinChannel(channel.id), "Not joined", `You joined #${channel.name}.`)) void reload();
}

async function setArchived(archived: boolean): Promise<void> {
	const c = current();
	if (!c || c.direct) return;
	await background(() => client.UpdateChannel({ id: c.id, archived }), "Not changed", archived ? `#${c.name} is archived: read-only.` : `#${c.name} is back.`);
}

// --- a message: its row, its hover bar, its thread's line

interface RowOptions { grouped: boolean; tag: string; thread: Topic | undefined; inThread: boolean; root?: boolean }

// editing is the message edited in place, its editor kept across redraws.
let editing: { id: string; box: HTMLElement } | null = null;

// richText is a message's Markdown as the client daemon rendered it (safe:
// no raw HTML, no unsafe links), its links opening a tab of their own;
// "(edited)" shows the earlier texts.
function messageText(message: Message): HTMLElement {
	const edited = message.edited ? h("button", { class: "edited", title: "Edited: click for the earlier texts", onclick: (e: Event) => editHistory(message.id, e.currentTarget as HTMLElement) }, " (edited)") : null;
	if (!message.html) return h("div", { class: "text" }, message.text, edited);
	const box = h("div", { class: "text rich" });
	box.innerHTML = message.html;
	for (const a of box.querySelectorAll("a")) { a.target = "_blank"; a.rel = "noopener noreferrer"; }
	if (edited) {
		const last = box.lastElementChild;
		(last?.tagName === "P" ? last : box).append(edited);
	}
	return box;
}

function messageRow(message: Message, options: RowOptions): HTMLElement {
	const me = model.state?.me.id ?? "";
	const deleted = !!message.deleted;
	const gutter = options.grouped
		? h("div", { class: "time-gutter" }, clockTime(message.created))
		: h("div", { class: "avatar-cell" }, avatar(message.authorId, "large"));
	const mentionsMe = (message.mentions ?? []).includes(me);
	let body: Node;
	if (deleted) body = h("div", { class: "text" }, "Deleted; its thread stays.");
	else if (editing?.id === message.id) body = editing.box;
	else body = messageText(message);
	const thread = options.thread;
	const chosen = (options.inThread ? selected.thread : selected.main) === message.id;
	return h("div", { class: "message" + (deleted ? " deleted" : "") + (options.root ? " root" : "") + (mentionsMe ? " mention" : "") + (chosen ? " selected" : ""), "data-id": message.id,
		"aria-selected": String(chosen) },
		gutter,
		h("div", { class: "content" },
			options.grouped ? null : h("div", { class: "byline" }, h("span", { class: "who" }, nameOf(message.authorId)), h("span", { class: "when" }, "@" + handleOf(message.authorId) + " · " + clockTime(message.created)),
				options.tag ? h("span", { class: "tag" }, "‹" + options.tag + "›") : null,
				message.public ? (message.externalUrl
					? h("a", { class: "public-badge", href: message.externalUrl, target: "_blank", rel: "noopener" }, "⇄ public")
					: h("span", { class: "public-badge" }, "⇄ public")) : null),
			body,
			!deleted && message.awaitingApproval ? h("div", { class: "note warning" }, "⧗ Awaiting approval · ",
				h("button", { "data-action": "approve", title: "Send the agent's message publicly", onclick: (e: Event) => void approve(message, e.currentTarget as HTMLElement) }, "Approve")) : null,
			!deleted && (message.files ?? []).length ? h("div", { class: "files" }, ...(message.files ?? []).map(fileView)) : null,
			!deleted && (message.reactions ?? []).length ? h("div", { class: "reactions" }, ...(message.reactions ?? []).map((r) => {
				const users = r.users ?? [];
				const mine = users.includes(me);
				const who = [...users.filter((u) => u !== me).map(nameOf), ...(mine ? ["you"] : [])].join(", ") + " reacted with " + r.emoji + (mine ? " · click to take yours back" : " · click to add yours");
				return h("button", { class: "chip" + (mine ? " mine" : ""), title: who, onclick: () => void react(message, r.emoji) }, `${r.emoji} ${users.length}`);
			})) : null,
			thread ? threadNote(message.id, thread) : null),
		deleted || editing?.id === message.id ? null : tools(message, options.inThread));
}

// threadNote is a thread's line under its first message: "3 replies · last
// 5 minutes ago · new".
function threadNote(rootId: string, t: Topic): HTMLElement {
	return h("div", { class: "note thread-note" },
		h("button", { "data-action": "thread", title: "Open the thread", onclick: () => openThreadPanel(rootId) }, `${t.replies} ${plural(t.replies, "reply", "replies")}`),
		t.lastActive && !t.lastActive.startsWith("0001-") ? h("span", { class: "muted" }, " · last " + ago(t.lastActive)) : null,
		topicUnread(t) ? h("span", { class: "new" }, " · new") : null);
}

// quickReactions are the hover bar's reactions (the owner, 2026-11-15).
const quickReactions: [string, string][] = [["👍", "thumbs up"], ["👀", "eyes"], ["✅", "check mark"], ["🔥", "fire"]];

// tools is a message's hover bar: only what applies to it. The thread
// panel's has no reply and no move.
function tools(m: Message, inThread: boolean): HTMLElement | null {
	const me = model.state?.me;
	const c = current();
	if (!me || !c) return null;
	const member = c.member && !c.archived;
	const button = (action: string, title: string, glyph: string, run: (anchor: HTMLElement) => void, extra: Record<string, unknown> = {}) =>
		h("button", { "data-action": action, title, "aria-label": extra["aria-label"] ?? title, ...extra, onclick: (e: Event) => { e.stopPropagation(); run(e.currentTarget as HTMLElement); } }, glyph);
	const out: Node[] = [];
	if (member) {
		for (const [emoji, name] of quickReactions) out.push(button("react", "React with " + emoji, emoji, () => void react(m, emoji), { "data-emoji": emoji, "aria-label": "React with " + name, class: "quick" }));
		out.push(button("more", "More reactions…", "☺+", (anchor) => emojiPicker(anchor, (emoji) => void react(m, emoji))));
	}
	const t = topicById(m.topicId);
	if (!inThread && (!m.topicId || t?.rootId === m.id) && c.topics !== "required") out.push(button("reply", "Reply in thread", "↳", () => openThread(m.id)));
	if (m.authorId === me.id && member) out.push(button("edit", "Edit", "✎", () => editMessage(m.id)));
	if (member && !inThread && c.topics !== "required" && !c.direct && !m.topicId) out.push(button("move", "Move to topic…: the message and its thread", "⇢", () => moveToTopic(m.id)));
	if ((m.authorId === me.id || isAdmin()) && member) out.push(button("delete", "Delete", "🗑", (anchor) => void confirmDelete(m, anchor)));
	if ((m.files ?? []).length) out.push(button("save", "Save its files", "⤓", () => { for (const f of m.files ?? []) void saveFile(f); }));
	if (m.awaitingApproval && member) out.push(button("approve", "Approve: send it publicly", "✓", (anchor) => void approve(m, anchor)));
	return out.length ? h("div", { class: "tools", role: "toolbar", "aria-label": "Message actions" }, ...out) : null;
}

// onMessagesClick opens a message's thread on the right: a click on the
// message, not on a link, a button, a chip or the hover bar.
function onMessagesClick(event: MouseEvent): void {
	const target = event.target as HTMLElement;
	if (target.closest("a, button, input, textarea, img, .tools, .chip") || (window.getSelection()?.toString() ?? "") !== "") return;
	const row = target.closest(".message[data-id]") as HTMLElement | null;
	const id = row?.dataset.id;
	if (!id) return;
	const inThread = (event.currentTarget as HTMLElement).id === "thread-messages";
	select(id, inThread);
	if (inThread) return;
	const m = model.seen.get(id);
	if (m && (!m.deleted || hasThread(id))) openThread(id);
}

// select marks a message selected in its list, its hover bar shown.
function select(id: string, inThread: boolean): void {
	if (inThread) selected.thread = id; else selected.main = id;
	const list = document.getElementById(inThread ? "thread-messages" : "messages");
	if (!list) return;
	for (const row of list.querySelectorAll(".message[data-id]")) {
		const on = (row as HTMLElement).dataset.id === id;
		row.classList.toggle("selected", on);
		row.setAttribute("aria-selected", String(on));
		if (on) (row as HTMLElement).scrollIntoView({ block: "nearest" });
	}
}

// onMessagesKey: Up and Down select a message (from the newest), Enter
// opens its thread, as the GUI's messages do with the keyboard.
function onMessagesKey(event: KeyboardEvent): void {
	if (event.target !== event.currentTarget || event.ctrlKey || event.altKey || event.metaKey || event.shiftKey) return;
	const list = event.currentTarget as HTMLElement;
	const inThread = list.id === "thread-messages";
	const ids = [...list.querySelectorAll(".message[data-id]")].map((row) => (row as HTMLElement).dataset.id!);
	if (!ids.length) return;
	const at = ids.indexOf(inThread ? selected.thread : selected.main);
	if (event.key === "ArrowUp") select(ids[at < 0 ? ids.length - 1 : Math.max(at - 1, 0)], inThread);
	else if (event.key === "ArrowDown") select(ids[at < 0 ? ids.length - 1 : Math.min(at + 1, ids.length - 1)], inThread);
	else if (event.key === "Enter" && at >= 0 && !inThread) {
		const m = model.seen.get(ids[at]);
		if (m && (!m.deleted || hasThread(ids[at]))) openThread(ids[at]);
	} else return;
	event.preventDefault();
}

// act is a key's action on the message selected: the thread panel's when
// one is selected there, else the conversation's (the GUI's act).
function act(action: string): void {
	const inThread = model.panel === "thread" && selected.thread !== "";
	const id = inThread ? selected.thread : selected.main;
	const m = model.seen.get(id);
	const row = document.querySelector(`#${inThread ? "thread-messages" : "messages"} .message[data-id="${CSS.escape(id)}"]`) as HTMLElement | null;
	if (!id || !m || !row) { toast("Select a message first: click it, or Up and Down in the messages."); return; }
	const c = current();
	const member = !!c && c.member && !c.archived;
	const me = model.state?.me;
	switch (action) {
		case "thumbsup": if (member) void react(m, "👍"); break;
		case "react": if (member) emojiPicker(row, (emoji) => void react(m, emoji)); break;
		case "edit": if (member && m.authorId === me?.id) editMessage(id); else toast("Only your own messages can be edited."); break;
		case "delete": if (member && (m.authorId === me?.id || isAdmin())) void confirmDelete(m, row); else toast("Only your own messages can be deleted."); break;
		case "approve": if (member && m.awaitingApproval) void approve(m, row); break;
		case "save": for (const f of m.files ?? []) void saveFile(f); break;
		case "reply": if (!inThread) openThread(id); break;
	}
}

// react adds an emoji to a message, or takes the user's away.
async function react(message: Message, emoji: string): Promise<void> {
	const mine = (message.reactions ?? []).some((r) => r.emoji === emoji && (r.users ?? []).includes(model.state?.me.id ?? ""));
	noteRecentEmoji(emoji);
	try { await client.React({ messageId: message.id, emoji, remove: mine }); } catch (error) { toast("No reaction: " + reason(error)); }
}

// approve sends an agent's message awaiting approval to the platform, once asked.
async function approve(message: Message, anchor: HTMLElement): Promise<void> {
	const where = current()?.bridge ? platformName(current()!.bridge) : "the platform";
	if (!await confirmAt(anchor, `Send publicly to ${where}?`, `“${excerptOf(message.text)}”: an agent wrote it; everyone there sees it.`, "Approve")) return;
	try { await client.Approve(message.id); } catch (error) { toast("Not approved: " + reason(error)); }
}

async function confirmDelete(message: Message, anchor: HTMLElement): Promise<void> {
	const me = model.state!.me;
	if (message.authorId !== me.id && !isAdmin()) { toast("Only your own messages can be deleted."); return; }
	if (!await confirmAt(anchor, "Delete for everyone?", `“${excerptOf(message.text)}” goes, its reactions too.`, "Delete")) return;
	try { await client.Delete(message.id); } catch (error) { toast("Not deleted: " + reason(error)); }
}

// editMessage edits a message of the user's in place: an editor over it,
// Shift+Enter saves, Escape leaves it as it was.
function editMessage(id: string): void {
	const m = model.seen.get(id);
	if (!m) return;
	if (m.authorId !== model.state?.me.id) { toast("Only your own messages can be edited."); return; }
	const area = h("textarea", { class: "edit-text", "aria-label": "Edit message", rows: 3 });
	area.value = m.text;
	const done = () => { editing = null; draw(); };
	const save = async () => {
		const text = area.value.trim();
		done();
		if (!text || text === m.text) return;
		try { await client.Edit({ id, text }); } catch (error) { toast("Not edited: " + reason(error)); }
	};
	area.addEventListener("keydown", (e) => {
		if (e.key === "Enter" && e.shiftKey) { e.preventDefault(); void save(); }
		else if (e.key === "Escape") { e.preventDefault(); e.stopPropagation(); done(); focusComposer(); }
	});
	editing = { id, box: h("div", { class: "editor" }, area, h("div", { class: "row" }, h("span", { class: "grow muted" }, "Shift+Enter saves · Escape cancels"),
		h("button", { class: "action", onclick: () => { done(); focusComposer(); } }, "Cancel"), h("button", { class: "action primary", onclick: () => void save() }, "Save"))) };
	draw();
	area.focus();
	area.selectionStart = area.selectionEnd = area.value.length;
}

// editLast edits the user's last message in the conversation open (Up in
// an empty composer).
function editLast(): boolean {
	const me = model.state?.me.id;
	for (let i = model.messages.length - 1; i >= 0; i--) {
		const m = model.messages[i];
		if (m.topicId && topicById(m.topicId)?.rootId) continue;
		if (m.authorId === me && !m.deleted) { editMessage(m.id); return true; }
	}
	return false;
}

// editHistory shows a message's earlier texts, newest first.
async function editHistory(id: string, anchor: HTMLElement): Promise<void> {
	try {
		const revisions = (await client.EditHistory(id)) ?? [];
		const rows = [...revisions].reverse().map((r) => h("div", { class: "revision" },
			h("div", { class: "muted small" }, "Until " + new Date(r.replaced).toLocaleString([], { month: "short", day: "numeric", hour: "2-digit", minute: "2-digit" })), h("div", { class: "text" }, r.text)));
		popover(anchor, [h("div", { class: "title" }, "Earlier texts"), ...(rows.length ? rows : [h("p", {}, "No earlier text kept.")])], "history");
	} catch (error) { toast("Edit history: " + reason(error)); }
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
	} catch (error) { toast("Not saved: " + reason(error)); }
}

function fileView(file: File): HTMLElement {
	if (file.contentType.startsWith("image/") && file.size < 8_000_000) {
		const image = h("img", { class: "preview", alt: file.name, title: file.name + " — click to save", onclick: () => void saveFile(file) });
		void blobURL(file).then((url) => { image.src = url; }).catch(() => image.replaceWith(fileChip(file)));
		return image;
	}
	return fileChip(file);
}

function fileChip(file: File): HTMLElement {
	return h("button", { class: "file", title: "Save", onclick: () => void saveFile(file) }, `📎 ${file.name}`, h("span", { class: "size" }, sizeText(file.size)));
}

function attachFile(): void {
	const c = current();
	if (!c || !c.member) return;
	($("attach") as HTMLInputElement).click();
}

async function uploadAll(files: FileList | null | undefined): Promise<void> {
	const channel = current();
	if (!channel || !files) return;
	if (!channel.member) { toast(`Join #${channel.name} first (Ctrl+J).`); return; }
	for (const f of Array.from(files)) {
		try {
			const kept = await client.Upload({ channelId: channel.id, name: f.name, contentType: f.type || undefined }, f.stream() as ReadableStream<Uint8Array>);
			if (channel.id !== model.channel) return;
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
	area.replaceChildren(...model.pending.map((f, i) => h("span", { class: "file", title: "Sent with the message; × takes it off" }, `📎 ${f.name}`, h("span", { class: "size" }, sizeText(f.size)),
		h("button", { class: "remove", title: "Leave out", "aria-label": "Leave out " + f.name, onclick: () => { model.pending.splice(i, 1); drawPending(); } }, "×"))));
}

// outboxRows are the user's messages on their way, or refused (Retry,
// Discard; Alt+R, Escape twice for all of the channel's).
function outboxRows(channel: ClientapiChannel, inView: (o: Outgoing) => boolean): HTMLElement[] {
	const me = model.state!.me;
	return (model.state?.outbox ?? []).filter((o) => o.message.channelId === channel.id && inView(o.message) && o.state !== "sent" && o.state !== "discarded").map((out: OutboxItem) => {
		const failed = out.state === "failed";
		return h("div", { class: "message pending", "data-outbox": out.clientMsgId },
			h("div", { class: "avatar-cell" }, avatar(me.id, "large")),
			h("div", { class: "content" }, h("div", { class: "byline" }, h("span", { class: "who" }, me.name || me.handle), h("span", { class: "when" }, "@" + me.handle)),
				h("div", { class: "text" }, out.message.text),
				failed
					? h("div", { class: "note bad" }, "Not sent: " + (out.error ?? "") + " · ",
						h("button", { "data-action": "retry", title: "Send it again (Alt+R)", onclick: () => outbox(true, out.clientMsgId) }, "Retry"), " · ",
						h("button", { "data-action": "discard", title: "Drop it (Escape twice)", onclick: () => outbox(false, out.clientMsgId) }, "Discard"),
						discard.channel === channel.id ? h("span", { class: "discard-hint" }, " · Press Escape again to discard") : "")
					: h("div", { class: "note muted" }, "sending…")));
	});
}

// --- the details panel: a message's thread with its own composer, the
// channel's threads (or topics), its members, its files, About. Its ×,
// Escape or the same header button closes it.

let aboutKey = "";

function buildPanel(): HTMLElement {
	const threadComposer = h("textarea", { id: "thread-composer", rows: 1, "aria-label": "Reply", placeholder: "Reply…",
		onkeydown: (e: KeyboardEvent) => { if (e.key === "Enter" && e.shiftKey && !e.ctrlKey && !e.altKey && !e.isComposing) { e.preventDefault(); void sendThread(); } },
		oninput: (e: Event) => { fitComposer(e.target as HTMLTextAreaElement); typed((e.target as HTMLTextAreaElement).value, model.threadTopic); } });
	const memberFind = h("input", { type: "search", id: "member-find", placeholder: "Find a member", "aria-label": "Find a member", oninput: () => drawMembers() });
	return h("aside", { class: "panel", id: "panel", hidden: true, "aria-label": "Details" },
		h("div", { class: "panel-head" },
			h("h2", { id: "panel-title" }), h("span", { class: "sub", id: "panel-sub" }),
			h("button", { class: "flat", id: "panel-rename", title: "Rename the topic", "aria-label": "Rename the topic", hidden: true, onclick: renameTopic }, "✎"),
			h("button", { class: "flat", id: "panel-resolve", title: "Resolve the topic", "aria-label": "Resolve the topic", hidden: true, onclick: () => void toggleResolved() }, "✓"),
			h("button", { class: "flat", id: "panel-delete", title: "Delete the topic…", "aria-label": "Delete the topic…", hidden: true, onclick: () => void deleteTopic() }, "🗑"),
			h("button", { class: "flat", id: "panel-close", title: "Close (Escape)", "aria-label": "Close (Escape)", onclick: () => { showPanel(""); focusComposer(); } }, "×")),
		h("div", { class: "panel-page thread-page", id: "page-thread", "data-page": "thread" },
			h("div", { class: "messages thread", id: "thread-messages", tabindex: "0", "aria-label": "The thread's messages", onclick: onMessagesClick, onkeydown: onMessagesKey }),
			h("div", { class: "composer thread-reply", id: "thread-reply" },
				h("div", { class: "write" }, threadComposer,
					h("button", { class: "tool send", title: "Send the reply (Shift+Enter)", "aria-label": "Send the reply (Shift+Enter)", onclick: () => void sendThread() }, "➤")))),
		h("div", { class: "panel-page", id: "page-threads", "data-page": "threads" }, h("div", { class: "rows", id: "threads-list" })),
		h("div", { class: "panel-page", id: "page-members", "data-page": "members" },
			h("div", { class: "panel-tools" }, memberFind,
				h("div", { class: "row" },
					h("button", { class: "action", id: "member-add", onclick: addMembers }, "+ Add people…"),
					h("button", { class: "action", id: "member-remove", title: "Take the member selected out of the channel", onclick: (e: Event) => void removeSelectedMember(e.currentTarget as HTMLElement) }, "Remove from channel"))),
			h("div", { class: "rows", id: "members-list", role: "listbox", "aria-label": "Members" })),
		h("div", { class: "panel-page", id: "page-files", "data-page": "files" },
			h("p", { class: "muted pad" }, "Newest first. A click saves one."), h("div", { class: "rows", id: "files-list" })),
		h("div", { class: "panel-page about", id: "page-about", "data-page": "about" }));
}

function threadTitle(): string {
	const t = topicById(model.threadTopic);
	if (t && !t.rootId) return t.title;
	if (model.newTopic && !model.threadTopic) return model.newTopic;
	return "Thread";
}

// drawPanel fills the details panel for what it shows.
function drawPanel(): void {
	const panel = document.getElementById("panel");
	if (!panel) return;
	const c = current();
	if (model.panel && (!c || model.view !== "chat")) model.panel = "";
	panel.hidden = !model.panel;
	if (!model.panel || !c) return;
	for (const page of panel.querySelectorAll<HTMLElement>(".panel-page")) page.hidden = page.dataset.page !== model.panel;
	const where = c.direct ? directName(c) : "# " + c.name;
	const set = (title: string, sub: string) => { $("panel-title").textContent = title; $("panel-sub").textContent = sub; };
	const t = topicById(model.threadTopic);
	const me = model.state!.me;
	$("panel-rename").hidden = !(model.panel === "thread" && t && !t.rootId && c.member);
	$("panel-resolve").hidden = !(model.panel === "thread" && t && c.member);
	$("panel-delete").hidden = !(model.panel === "thread" && t && !t.rootId && c.member && !c.bridge && (isAdmin() || t.createdBy === me.id || c.createdBy === me.id));
	const resolveWords = t?.resolved ? "Reopen the topic" : "Resolve the topic";
	$("panel-resolve").title = resolveWords; $("panel-resolve").setAttribute("aria-label", resolveWords);
	switch (model.panel) {
	case "thread": set(threadTitle(), where); drawThread(c); break;
	case "threads": set(c.topics === "required" ? "Topics" : "Threads", where); drawThreads(c); break;
	case "members": set(`Members · ${(c.members ?? []).length}`, ""); drawMembers(); break;
	case "files": set("Files", where); drawFiles(c); break;
	case "about": set("About", ""); drawAbout(c); break;
	}
}

function drawThread(c: ClientapiChannel): void {
	const list = $("thread-messages");
	const follow = list.scrollHeight - list.scrollTop - list.clientHeight < 40;
	const rows: Node[] = [];
	const root = model.seen.get(model.threadOf);
	if (root) rows.push(messageRow(root, { grouped: false, tag: "", thread: undefined, inThread: true, root: true }));
	let previous: Message | undefined;
	for (const m of model.threadMessages) {
		if (m.id === model.threadOf || m.deleted) continue;
		const grouped = !!previous && previous.authorId === m.authorId && Date.parse(m.created) - Date.parse(previous.created) < 5 * 60_000;
		rows.push(messageRow(m, { grouped, tag: "", thread: undefined, inThread: true }));
		previous = m;
	}
	const title = threadTitle();
	rows.push(...outboxRows(c, (o) => (!!model.threadOf && o.threadOf === model.threadOf) || (!!o.topicId && o.topicId === model.threadTopic)
		|| (!!o.topicTitle && o.topicTitle.toLowerCase() === title.toLowerCase())));
	keepingEditor(() => list.replaceChildren(...rows));
	if (follow) list.scrollTop = list.scrollHeight;
	$("thread-reply").hidden = !(c.member && !c.archived);
	const composer = $("thread-composer") as HTMLTextAreaElement;
	const topic = topicById(model.threadTopic);
	composer.placeholder = (topic && !topic.rootId) || model.newTopic ? "Reply in " + title : "Reply…";
}

function drawThreads(c: ClientapiChannel): void {
	const required = c.topics === "required";
	const shown = topicsOf(2, !required);
	const rows = shown.map((t) => {
		const root = t.rootId ? model.seen.get(t.rootId) : undefined;
		return h("button", { class: "panel-row" + (topicUnread(t) ? " unread" : ""), "data-topic": t.id, onclick: () => t.rootId ? openThreadPanel(t.rootId) : openTopic(t.id) },
			h("span", { class: "title" }, root ? excerptOf(root.text) : t.title),
			h("span", { class: "line" }, (t.resolved ? "✓ " : "") + `${t.replies} ${plural(t.replies, "reply", "replies")} · last ${ago(t.lastActive)}`));
	});
	$("threads-list").replaceChildren(...(rows.length ? rows : [h("p", { class: "muted pad" }, "Replies to a message show here: “Reply in thread” on its bar.")]));
}

function roleWords(role: string): string {
	return ({ owner: "Owner", admin: "Admin", guest: "Guest", bot: "Bot" } as Record<string, string>)[role] ?? "";
}

// personRow is a person in a list: avatar with presence, name, @handle, a
// role's badge.
function personRow(u: User, attributes: Record<string, unknown> = {}): HTMLElement {
	const state = model.presence.get(u.id) ?? "offline";
	const role = roleWords(u.role);
	return h("button", { class: "person", "data-user-id": u.id, ...attributes },
		avatar(u.id, "", true),
		h("span", { class: "words" }, h("span", { class: "title" }, (u.name || u.handle) + (u.id === model.state?.me.id ? " (you)" : "")), h("span", { class: "line" }, "@" + u.handle + " · " + presenceWords(state))),
		role ? h("span", { class: "role" }, role) : null);
}

function drawMembers(): void {
	const c = current();
	const list = document.getElementById("members-list");
	if (!c || !list) return;
	const query = ($("member-find") as HTMLInputElement).value.trim().replace(/^@/, "").toLowerCase();
	const order: Record<string, number> = { online: 0, busy: 1, away: 2 };
	const rank = (u: User) => order[model.presence.get(u.id) ?? ""] ?? 3;
	const rows = (c.members ?? []).map(userOf).filter((u): u is User => !!u && (!query || ((u.name || "") + " " + u.handle).toLowerCase().includes(query)))
		.sort((a, b) => rank(a) - rank(b) || (a.name || a.handle).toLowerCase().localeCompare((b.name || b.handle).toLowerCase()));
	const me = model.state!.me;
	$("member-remove").hidden = !!c.direct || !(isAdmin() || c.createdBy === me.id);
	$("member-add").hidden = !!c.direct || !c.member;
	list.replaceChildren(...rows.map((u) => personRow(u, {
		role: "option", "aria-selected": String(model.memberSelected === u.id), class: "person" + (model.memberSelected === u.id ? " selected" : ""),
		// as the GUI's list: a click selects the member (for Remove from
		// channel) and opens the direct conversation with them
		onclick: () => { model.memberSelected = u.id; drawMembers(); if (u.id !== me.id) void openDirect([u.id]); },
	})));
}

// addMembers asks whom to add to the channel open: their handles, the
// people of the org shown as typed.
function addMembers(): void {
	const c = current();
	if (!c || c.direct || !c.member) return;
	pickPeople(`Add people to #${c.name}`, "Add", (u) => !(c.members ?? []).includes(u.id), (ids) =>
		void background(() => client.AddMembers({ channelId: c.id, userIds: ids }), "Not added", `Added ${ids.length} to #${c.name}.`));
}

// removeSelectedMember takes the member selected out of the channel open,
// once asked.
async function removeSelectedMember(anchor: HTMLElement): Promise<void> {
	const c = current();
	const u = userOf(model.memberSelected);
	if (!c || !u || !(c.members ?? []).includes(u.id)) { toast("Select a member first."); return; }
	const name = u.name || u.handle;
	if (!await confirmAt(anchor, `Remove ${name} from #${c.name}?`, "They can be added again.", "Remove")) return;
	await background(() => client.RemoveMembers({ channelId: c.id, userIds: [u.id] }), "Not removed", `${name} is out of #${c.name}.`);
}

function drawFiles(c: ClientapiChannel): void {
	const key = c.id + ":" + c.lastSeq;
	const list = $("files-list");
	const show = () => {
		const rows = model.files.map((f) => h("button", { class: "panel-row file-row", "data-file": f.file.id, title: "Save", onclick: () => void saveFile(f.file) },
			h("span", { class: "tile", "aria-hidden": "true" }, f.file.contentType.startsWith("image/") ? "🖼" : "📄"),
			h("span", { class: "words" }, h("span", { class: "title" }, f.file.name),
				h("span", { class: "line" }, `${sizeText(f.file.size)} · ${nameOf(f.authorId)} · ${timeWords(model.seen.get(f.messageId)?.created ?? f.file.created)}`))));
		list.replaceChildren(...(rows.length ? rows : [h("p", { class: "muted pad" }, "No files yet.")]));
	};
	if (key === model.filesKey) { show(); return; }
	model.filesKey = key;
	void client.ChannelFiles({ channelId: c.id, limit: 200 }).then((page) => {
		if (c.id !== model.channel) return;
		model.files = page.files ?? [];
		show();
	}, () => {
		// the files of the messages read, when the server's listing cannot be had
		model.files = [];
		for (const m of [...model.messages].reverse()) {
			if (m.deleted) continue;
			for (const f of m.files ?? []) model.files.push({ file: f, messageId: m.id, topicId: m.topicId, seq: m.seq, authorId: m.authorId });
		}
		show();
	});
}

// drawAbout fills About for the channel open: its name and purpose (edited
// in place), how the user hears of it, its first members, More (group,
// conversations, read receipts, bridge), Leave, Archive and Delete.
function drawAbout(c: ClientapiChannel): void {
	const level = levelOf(c.id);
	const me = model.state!.me;
	const key = JSON.stringify([c.id, c.name, c.purpose, c.groupId, c.topics, c.archived, c.noReceipts, c.member, c.bridge, level, c.members,
		(c.members ?? []).map((id) => model.presence.get(id)), model.state?.groups?.map((g) => g.name), me.role]);
	const page = $("page-about");
	if (key === aboutKey && page.childElementCount) return;
	aboutKey = key;
	const editable = c.member && !c.direct && (isAdmin() || c.createdBy === me.id || !c.private);
	const section = (title: string) => h("div", { class: "section-title" }, title.toUpperCase());
	const parts: Node[] = [];
	if (!c.direct) {
		const name = h("h3", { class: "grow" }, "# " + c.name);
		const purpose = h("p", { class: "grow muted" }, c.purpose || "No purpose yet.");
		parts.push(h("div", { class: "about-head" },
			h("div", { class: "row" }, name, editable ? h("button", { class: "flat", id: "about-rename", title: "Rename the channel", "aria-label": "Rename the channel",
				onclick: () => editInPlace(name, "Channel name", c.name, (typed) => void background(() => client.UpdateChannel({ id: c.id, name: channelSlug(typed) }), "Not renamed")) }, "✎") : null),
			h("div", { class: "row top" }, purpose, editable ? h("button", { class: "flat", id: "about-purpose", title: "Edit the purpose", "aria-label": "Edit the purpose",
				onclick: () => editInPlace(purpose, "Purpose", c.purpose ?? "", (typed) => void background(() => client.UpdateChannel({ id: c.id, purpose: typed }), "Not saved"), true) }, "✎") : null)),
			h("hr"));
	}
	if (c.member) {
		const levels: [string, string, string][] = [["", "Default", "Default: direct messages and mentions."], ["all", "All", "Every message notifies."],
			["mentions", "Mentions", "Only mentions of you notify."], ["none", "Mute", "Muted: nothing notifies, dimmed in the list."]];
		const at = Math.max(0, levels.findIndex(([value]) => value === level));
		parts.push(h("div", { class: "about-part" }, section("Notifications"),
			h("div", { class: "segmented", id: "about-levels", role: "group", "aria-label": "Notifications" }, ...levels.map(([value, words], i) => h("button", {
				"data-level": value || "default", class: i === at ? "active" : "", "aria-pressed": String(i === at),
				onclick: () => void background(() => client.SetNotify({ channelId: c.id, level: value }), "Not changed") }, words))),
			h("p", { class: "muted small" }, levels[at][2])));
	}
	const members = [...(c.members ?? [])].sort((a, b) => nameOf(a).toLowerCase().localeCompare(nameOf(b).toLowerCase()));
	parts.push(h("div", { class: "about-part" }, section(`Members · ${members.length}`),
		...members.slice(0, 5).map(userOf).filter((u): u is User => !!u).map((u) => personRow(u, { tabindex: -1, class: "person static" })),
		h("div", { class: "row" }, h("button", { class: "action", id: "about-see-all", onclick: () => showPanel("members") }, "See all"))));
	if (!c.direct && c.member) {
		const groups = model.state?.groups ?? [];
		const group = h("select", { id: "about-group", "aria-label": "Group", onchange: (e: Event) =>
			void background(() => client.UpdateChannel({ id: c.id, groupId: (e.target as HTMLSelectElement).value }), "Not moved") },
		h("option", { value: "" }, "No group"), ...groups.map((g) => h("option", { value: g.id, selected: g.id === c.groupId }, g.name)));
		const mode = h("div", { class: "segmented", id: "about-mode", role: "group", "aria-label": "Conversations" },
			...[["optional", "Threads"], ["required", "Topics"]].map(([value, words]) => h("button", { "data-mode": value, class: c.topics === value ? "active" : "", "aria-pressed": String(c.topics === value),
				onclick: () => { if (c.topics !== value) void background(() => client.UpdateChannel({ id: c.id, topics: value }), "Not changed"); } }, words)));
		const more = h("details", { class: "more", id: "about-more" }, h("summary", {}, "More"),
			h("label", {}, "Group", group),
			h("div", { class: "about-part" }, h("div", {}, "Conversations"), mode,
				h("p", { class: "muted small" }, "Threads: messages flow, any can start a thread. Topics: every message in a named topic, like a ticket.")),
			isAdmin() ? h("label", { class: "switch" }, h("input", { type: "checkbox", id: "about-receipts", checked: !c.noReceipts,
				onchange: (e: Event) => void background(() => client.UpdateChannel({ id: c.id, noReceipts: !(e.target as HTMLInputElement).checked }), "Not changed") }), " Read receipts in this channel") : null,
			c.bridge ? h("p", { class: "muted" }, `Bridged to ${platformName(c.bridge)}. Replies are internal notes unless sent publicly (Ctrl+P). Bridges are set up in Admin › Bridges.`) : null);
		parts.push(more);
		const foot: Node[] = [
			h("button", { class: "action", id: "about-leave", onclick: async (e: Event) => {
				if (!await confirmAt(e.currentTarget as HTMLElement, `Leave #${c.name}?`, "You can join again from Browse channels.", "Leave")) return;
				showPanel("");
				await background(() => client.LeaveChannel(c.id), "Not left", `You left #${c.name}.`);
			} }, "Leave channel")];
		if (!c.archived) foot.push(h("button", { class: "action", id: "about-archive", onclick: async (e: Event) => {
			if (await confirmAt(e.currentTarget as HTMLElement, `Archive #${c.name}?`, "It is kept with its history, read-only; it can be unarchived.", "Archive")) void setArchived(true);
		} }, "Archive channel"));
		if ((isAdmin() || c.createdBy === me.id) && c.name !== "general") {
			// #general stays (the server refuses it); a bridged channel goes once its bridge does
			foot.push(c.bridge ? h("p", { class: "muted", id: "about-bridged" }, "A bridged channel is deleted once its bridge is removed (Admin › Bridges).")
				: h("button", { class: "action danger", id: "about-delete", title: `Delete #${c.name} and everything in it, for everyone`, onclick: () => deleteChannelAsked(c) }, "Delete channel…"));
		}
		parts.push(h("hr"), h("div", { class: "column foot" }, ...foot));
	}
	const open = (page.querySelector("#about-more") as HTMLDetailsElement | null)?.open;
	page.replaceChildren(...parts);
	if (open) (page.querySelector("#about-more") as HTMLDetailsElement | null)?.setAttribute("open", "");
}

// deleteChannelAsked deletes a channel and everything in it, for everyone,
// once its name is typed back and the password asked again (the server's
// DeleteChannel wants a grant, as Admin's changes); then #general.
function deleteChannelAsked(c: ClientapiChannel): void {
	const id = c.id, name = c.name;
	const files = model.filesKey.startsWith(id + ":") ? model.files.length : 0;
	const typed = h("input", { type: "text", id: "delete-name", placeholder: name, "aria-label": "Type the channel's name to confirm", autocomplete: "off" });
	const matches = () => typed.value.trim().replace(/^#/, "") === name;
	const remove = async () => {
		if (!matches()) return;
		box.close();
		await sensitive(async (reauth) => {
			await client.DeleteChannel({ id, reauth });
			showPanel("");
			model.channel = "";
			void until(() => !channelIn(id), () => { const general = model.state ? generalOr(model.state) : ""; if (general) openChannel(general); });
		}, "Not deleted", `#${name} is deleted.`);
	};
	typed.addEventListener("keydown", (e) => { if (e.key === "Enter") { e.preventDefault(); void remove(); } });
	const box = dialog(`Delete #${name}?`, [h("p", { class: "danger" }, `Every message, topic, thread, reaction and file of #${name} goes from the server for everyone. It can't be undone; Archive keeps it read-only instead.`
		+ (files ? ` (${files} files at least.)` : "")),
	h("label", {}, `Type “${name}” to confirm`, typed)], [{ label: "Cancel", run: () => box.close() }, { label: `Delete #${name}`, primary: true, run: () => void remove() }]);
	box.classList.add("settings", "danger", "delete-channel");
	const primary = box.querySelector(".buttons .primary") as HTMLButtonElement;
	primary.disabled = true;
	typed.addEventListener("input", () => { primary.disabled = !matches(); });
	typed.focus();
}

// --- the topic open in the panel: rename, resolve or reopen, delete

function renameTopic(): void {
	const t = topicById(model.threadTopic);
	if (!t) return;
	editInPlace($("panel-title"), "Topic", t.title, (title) => void background(() => client.UpdateTopic({ id: t.id, title }), "Not renamed"));
}

async function toggleResolved(): Promise<void> {
	const t = topicById(model.threadTopic);
	if (!t) return;
	await background(() => client.UpdateTopic({ id: t.id, resolved: !t.resolved }), "Not changed", t.resolved ? "Reopened." : "Resolved.");
}

async function deleteTopic(): Promise<void> {
	const t = topicById(model.threadTopic);
	if (!t) return;
	const n = t.replies;
	if (!await confirmAt($("panel-delete"), `Delete “${t.title}”?`, `Its ${n} ${plural(n, "message", "messages")} and their files go from the server for everyone; it can't be undone.`, "Delete")) return;
	await background(async () => { await client.DeleteTopic(t.id); showPanel(""); }, "Not deleted", `“${t.title}” is deleted.`);
}

// --- the divider between the conversation and the panel: dragged, or
// Left and Right on it; its place kept

function drawLayout(): void {
	const work = document.getElementById("work");
	if (!work) return;
	const open = !!model.panel && model.view === "chat";
	work.classList.toggle("with-panel", open);
	work.style.setProperty("--a", `${model.ratio}fr`);
	work.style.setProperty("--b", `${1 - model.ratio}fr`);
	const divider = $("divider");
	divider.hidden = !open;
	divider.setAttribute("aria-valuenow", String(Math.round(model.ratio * 100)));
}

function setRatio(ratio: number): void {
	model.ratio = Math.min(0.85, Math.max(0.15, ratio));
	drawLayout();
}

function wireDivider(): void {
	const divider = $("divider");
	divider.setAttribute("aria-valuemin", "15");
	divider.setAttribute("aria-valuemax", "85");
	divider.addEventListener("pointerdown", (e) => {
		e.preventDefault();
		divider.setPointerCapture(e.pointerId);
		divider.classList.add("dragging");
	});
	divider.addEventListener("pointermove", (e) => {
		if (!divider.hasPointerCapture(e.pointerId)) return;
		const box = $("work").getBoundingClientRect();
		setRatio((e.clientX - box.left) / box.width);
	});
	const end = (e: PointerEvent) => {
		if (!divider.hasPointerCapture(e.pointerId)) return;
		divider.releasePointerCapture(e.pointerId);
		divider.classList.remove("dragging");
		kept.set("ratio", String(model.ratio));
	};
	divider.addEventListener("pointerup", end);
	divider.addEventListener("pointercancel", end);
	divider.addEventListener("dblclick", () => { setRatio(0.5); kept.set("ratio", "0.5"); });
	divider.addEventListener("keydown", (e) => {
		if (e.key !== "ArrowLeft" && e.key !== "ArrowRight") return;
		e.preventDefault();
		setRatio(model.ratio + (e.key === "ArrowLeft" ? -0.02 : 0.02));
		kept.set("ratio", String(model.ratio));
	});
}

// --- popovers: content beside what was pressed; Escape or a press outside
// takes it down

let pop: HTMLElement | null = null;
let popAnchor: Element | null = null; // a press on it closes the popover by its own click
let popClosed: (() => void) | null = null;

function popover(anchor: Element, content: Node[], kind = "", id = ""): HTMLElement {
	closePopover();
	const r = anchor.getBoundingClientRect();
	const box = h("div", { class: "popover" + (kind ? " " + kind : ""), id: id || undefined, role: "dialog" }, ...content);
	(anchor.closest("dialog[open]") ?? document.body).append(box); // over a modal dialog, inside it
	const w = box.offsetWidth, height = box.offsetHeight;
	const left = Math.min(Math.max(8, r.left), window.innerWidth - w - 8);
	let top = r.bottom + 6;
	if (top + height > window.innerHeight - 8) top = Math.max(8, r.top - height - 6);
	box.style.left = left + "px";
	box.style.top = top + "px";
	pop = box;
	popAnchor = anchor;
	setTimeout(() => document.addEventListener("mousedown", outside), 0);
	(box.querySelector<HTMLElement>("input, textarea") ?? box.querySelector<HTMLElement>(".primary") ?? box.querySelector<HTMLElement>("button"))?.focus();
	return box;
}

function outside(event: MouseEvent): void {
	if (pop && !pop.contains(event.target as Node) && !popAnchor?.contains(event.target as Node)) closePopover();
}

function closePopover(): boolean {
	if (!pop) return false;
	pop.remove();
	pop = null;
	popAnchor = null;
	document.removeEventListener("mousedown", outside);
	const closed = popClosed;
	popClosed = null;
	closed?.();
	return true;
}

// confirmAt is a question beside anchor, with Cancel and the action. Every
// one asks before something is lost or can't be taken back, so Cancel is
// the default (R211, the owner 2026-11-20): the focus on it as it opens,
// and Enter there does nothing; the action keeps its accent (the owner's
// answer, 2026-11-20).
function confirmAt(anchor: Element, question: string, detail: string, action: string): Promise<boolean> {
	return new Promise((resolve) => {
		let answered = false;
		const answer = (yes: boolean) => { if (answered) return; answered = true; resolve(yes); };
		popover(anchor, [h("div", { class: "title" }, question), h("p", { class: "muted" }, detail),
			h("div", { class: "buttons" }, h("button", { class: "action", "data-default": "", onclick: () => { answer(false); closePopover(); } }, "Cancel"),
				h("button", { class: "action primary", onclick: () => { answer(true); closePopover(); } }, action))], "confirm");
		pop?.querySelector<HTMLElement>("button[data-default]")?.focus(); // Cancel, not the accented action popover() would pick
		popClosed = () => answer(false);
	});
}

// editInPlace is a field over anchor holding text: Enter keeps what is
// typed (when it changed), Escape leaves it.
function editInPlace(anchor: Element, name: string, text: string, then: (typed: string) => void, allowEmpty = false): void {
	const field = h("input", { type: "text", class: "in-place", value: text, "aria-label": name, placeholder: name });
	field.addEventListener("keydown", (e) => {
		if (e.key === "Enter") {
			e.preventDefault();
			const typed = field.value.trim();
			closePopover();
			if (typed !== text && (typed !== "" || allowEmpty)) then(typed);
		} else if (e.key === "Escape") { e.preventDefault(); e.stopPropagation(); closePopover(); }
	});
	popover(anchor, [field, h("div", { class: "muted small" }, "Enter keeps it · Escape cancels")], "in-place-box");
	field.select();
}

// --- the emoji picker: goframework's emoji (desktop-ui-widgets/emoji, the
// desktop UI's picker's table), served by comms-chat-team-wui at
// /emoji.json and read the first time a picker opens: the recently used
// first (the quick reactions until the user has their own), then Unicode's
// groups under their names; found by name as typed.

type EmojiGroup = { name: string; emoji: [string, string][] };
let emojiGroups: Promise<EmojiGroup[]> | null = null;
let recentEmoji: string[] = [];

function emojiTable(): Promise<EmojiGroup[]> {
	if (!emojiGroups) {
		emojiGroups = fetch("emoji.json").then((r) => (r.ok ? r.json() as Promise<EmojiGroup[]> : [])).catch(() => []);
		void emojiGroups.then((groups) => { if (!groups.length) emojiGroups = null; }); // asked again next time
	}
	return emojiGroups;
}

function noteRecentEmoji(emoji: string): void {
	recentEmoji = [emoji, ...recentEmoji.filter((e) => e !== emoji)].slice(0, 24);
}

function emojiPicker(anchor: Element, then: (emoji: string) => void): void {
	const filter = h("input", { type: "search", class: "emoji-filter", placeholder: "Find an emoji", "aria-label": "Find an emoji", autocomplete: "off" });
	const grid = h("div", { class: "emoji-grid", role: "listbox", "aria-label": "Emoji" });
	let groups: EmojiGroup[] = [];
	let shown: [string, string][] = [];
	const pick = (emoji: string) => { closePopover(); noteRecentEmoji(emoji); then(emoji); };
	const nameOf = (emoji: string): string => {
		for (const g of groups) for (const [e, name] of g.emoji) if (e === emoji || e.replace(/\uFE0F/g, "") === emoji.replace(/\uFE0F/g, "")) return name;
		return "";
	};
	const fill = () => {
		const words = filter.value.trim().toLowerCase().split(/\s+/).filter(Boolean);
		const button = ([emoji, name]: [string, string]) => h("button", { class: "emoji", role: "option", title: name || emoji, "aria-label": name || emoji, onclick: () => pick(emoji) }, emoji);
		const recent: [string, string][] = (recentEmoji.length ? recentEmoji : quickReactions.map(([e]) => e)).map((e) => [e, nameOf(e)]);
		if (words.length) {
			shown = [];
			for (const g of groups) for (const each of g.emoji) if (words.every((w) => each[1].toLowerCase().includes(w))) shown.push(each);
			grid.replaceChildren(...shown.slice(0, 400).map(button), ...(shown.length ? [] : [h("p", { class: "muted small" }, groups.length ? "No emoji by that name." : "Reading the emoji…")]));
			return;
		}
		shown = [...recent];
		const nodes: Node[] = [h("div", { class: "emoji-group" }, "Recently used"), ...recent.map(button)];
		for (const g of groups) {
			nodes.push(h("div", { class: "emoji-group" }, g.name), ...g.emoji.map(button));
			shown.push(...g.emoji);
		}
		grid.replaceChildren(...nodes);
	};
	filter.addEventListener("input", fill);
	filter.addEventListener("keydown", (e) => {
		if (e.key === "Enter") { e.preventDefault(); if (shown[0]) pick(shown[0][0]); }
		else if (e.key === "Escape") { e.preventDefault(); e.stopPropagation(); closePopover(); }
	});
	fill();
	popover(anchor, [filter, grid], "emoji-picker", "emoji-picker");
	filter.focus();
	void emojiTable().then((table) => { groups = table; if (grid.isConnected) fill(); });
}

// --- Move to topic: a message outside any topic (with its thread) into a
// topic of a channel that keeps every message in one, or of a new channel

function moveToTopic(id: string): void {
	const m = model.seen.get(id);
	const c = current();
	if (!m || !c) return;
	const targets = channels().filter((x) => x.member && !x.direct && !x.archived && x.topics === "required").sort((a, b) => a.name.localeCompare(b.name));
	const target = h("select", { id: "move-target", "aria-label": "Move to" }, ...targets.map((x) => h("option", { value: x.id }, "#" + x.name)), h("option", { value: "" }, "A new channel…"));
	const newName = h("input", { type: "text", id: "move-new-channel", placeholder: "the new channel's name", "aria-label": "New channel", hidden: targets.length > 0 });
	target.addEventListener("change", () => { newName.hidden = target.value !== ""; if (!newName.hidden) newName.focus(); });
	const title = h("input", { type: "text", id: "move-title", value: topicTitleFrom(m.text), placeholder: "the topic's title", "aria-label": "Topic title" });
	const replies = model.topics.find((t) => t.rootId === id)?.replies ?? 0;
	const what = replies > 0 ? `The message and its ${replies} ${plural(replies, "reply", "replies")} move` : "The message moves";
	const move = () => {
		const topic = title.value.trim();
		if (!topic) { title.focus(); return; }
		let channelId = target.value, name = "";
		if (!channelId && !(name = channelSlug(newName.value))) { newName.focus(); return; }
		box.close();
		void runMove(id, channelId, name, topic);
	};
	title.addEventListener("keydown", (e) => { if (e.key === "Enter") { e.preventDefault(); move(); } });
	newName.addEventListener("keydown", (e) => { if (e.key === "Enter") { e.preventDefault(); title.focus(); } });
	const box = dialog("Move to a topic", [h("label", {}, "To the channel", target, newName), h("label", {}, "As the topic", title),
		h("p", { class: "muted" }, `${what} out of #${c.name} into a topic of the channel chosen, which keeps every message in a topic.`)],
	[{ label: "Cancel", run: () => box.close() }, { label: "Move", primary: true, run: move }]);
	box.classList.add("settings", "move");
	title.focus();
	title.select();
}

// runMove moves a message (and its thread) into a topic of channelId, or
// of a new channel named name (topics required), titled title; the topic
// opens on the right in its channel once moved.
async function runMove(messageId: string, channelId: string, name: string, title: string): Promise<void> {
	const c = current();
	if (!c) return;
	try {
		const topic = await client.MoveToTopic({ channelId: c.id, messageId, targetId: channelId || undefined, newChannel: channelId ? undefined : { name, topics: "required" }, title });
		await until(known(topic.channelId, true), () => {
			openChannel(topic.channelId);
			void until(() => !!topicById(topic.id), () => {
				openTopic(topic.id);
				told(`Moved to #${channelIn(topic.channelId)?.name ?? name} › ${topic.title}.`);
			});
		});
	} catch (error) { toast("Not moved: " + reason(error)); }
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

// handlesToIDs finds people by their handles ("@bob", "bob"), saying the
// handles no one has.
function handlesToIDs(typed: string): { ids: string[]; unknown: string[] } {
	const ids: string[] = [], unknown: string[] = [];
	for (const word of typed.split(/[\s,]+/).filter(Boolean)) {
		const handle = word.replace(/^@/, "").toLowerCase();
		const user = model.state?.users?.find((u) => u.handle.toLowerCase() === handle);
		if (!user) unknown.push("@" + handle);
		else if (!ids.includes(user.id)) ids.push(user.id);
	}
	return { ids, unknown };
}

// peopleField is a field of handles with the org's people suggested as
// typed (the browser's own list).
function peopleField(id: string, keep: ((u: User) => boolean) | null): { field: HTMLInputElement; list: HTMLDataListElement } {
	const list = h("datalist", { id: id + "-people" }, ...people().filter((u) => !keep || keep(u)).map((u) => h("option", { value: "@" + u.handle }, (u.name || u.handle) + " · " + presenceWords(model.presence.get(u.id)))));
	const field = h("input", { type: "text", id, placeholder: "@handle, @handle", "aria-label": "People", list: list.id, autocomplete: "off" });
	return { field, list };
}

// newChannel asks for a channel: its name (made a slug as typed, an
// existing one said), what it is for, who can find it, how conversations
// work, its group (the section whose + was pressed), people to add.
function newChannel(groupId: string): void {
	if (!model.state?.known) return;
	const name = h("input", { type: "text", id: "new-channel-name", placeholder: "e.g. #customer-feedback", "aria-label": "Channel name", autocomplete: "off" });
	const slug = h("div", { class: "muted small", id: "new-channel-slug" });
	const exists = h("div", { class: "warning small", id: "new-channel-exists", hidden: true });
	name.addEventListener("input", () => {
		const s = channelSlug(name.value);
		slug.textContent = s ? "#" + s : "";
		exists.textContent = `#${s} exists: Browse channels opens it.`;
		exists.hidden = !s || !channels().some((c) => !c.direct && c.name === s);
	});
	const purpose = h("input", { type: "text", id: "new-channel-purpose", placeholder: "What it's for (optional)", "aria-label": "Purpose" });
	const whoLines = ["Public: anyone in the org can browse and join it.", "Private: only the people added see it."];
	const whoLine = h("div", { class: "muted small" }, whoLines[0]);
	let isPrivate = false;
	const who = h("div", { class: "segmented", id: "new-channel-who", role: "group", "aria-label": "Who can find it" },
		...["Public", "Private"].map((words, i) => h("button", { type: "button", "data-private": String(i === 1), class: i === 0 ? "active" : "", "aria-pressed": String(i === 0), onclick: () => {
			isPrivate = i === 1;
			for (const b of who.querySelectorAll("button")) { const on = b.dataset.private === String(isPrivate); b.classList.toggle("active", on); b.setAttribute("aria-pressed", String(on)); }
			whoLine.textContent = whoLines[i];
		} }, words)));
	const mode = h("div", { class: "choices", id: "new-channel-mode", role: "radiogroup", "aria-label": "How conversations work" },
		...[["optional", "Threads", "Messages flow; any message can start a thread."], ["required", "Topics", "Every message belongs to a named topic, like a ticket."]].map(([value, title, line], i) =>
			h("label", { class: "choice" }, h("input", { type: "radio", name: "new-channel-mode", value, checked: i === 0 }), h("strong", {}, title), h("span", { class: "muted small" }, line))));
	const group = h("select", { id: "new-channel-group", "aria-label": "Group" }, h("option", { value: "" }, "No group"),
		...(model.state.groups ?? []).map((g) => h("option", { value: g.id, selected: g.id === groupId }, g.name)));
	const { field: peopleInput, list } = peopleField("new-channel-people", null);
	const create = async () => {
		const channelName = channelSlug(name.value);
		if (!channelName) { name.focus(); return; }
		const { ids, unknown } = handlesToIDs(peopleInput.value);
		if (unknown.length) { toast("No one is " + unknown.join(", ")); return; }
		box.close();
		let madeId = "";
		try {
			const made = await client.CreateChannel({ name: channelName, purpose: purpose.value.trim() || undefined, private: isPrivate,
				topics: (mode.querySelector("input:checked") as HTMLInputElement | null)?.value ?? "optional", groupId: group.value || undefined });
			madeId = made.id;
			if (ids.length) await client.AddMembers({ channelId: made.id, userIds: ids });
		} catch (error) {
			toast("Not made: " + reason(error));
			if (!madeId) return;
		}
		void until(known(madeId, true), () => openChannel(madeId));
	};
	name.addEventListener("keydown", (e) => { if (e.key === "Enter") { e.preventDefault(); void create(); } });
	const box = dialog("New channel", [
		h("label", {}, "Name", name, slug, exists),
		h("label", {}, "What it's for", purpose),
		h("div", { class: "field" }, h("div", {}, "Who can find it"), who, whoLine),
		h("div", { class: "field" }, h("div", {}, "How conversations work"), mode),
		h("label", {}, "Group", group),
		h("label", {}, "Add people (optional)", peopleInput, list),
	], [{ label: "Cancel", run: () => box.close() }, { label: "Create", primary: true, run: () => void create() }]);
	box.classList.add("settings", "new-channel");
	name.focus();
}

// pickPeople asks for people: a field of handles, and the org's people
// (those keep says, all when null) under it, filtered as typed; a click on
// one adds them. then is given their IDs.
function pickPeople(title: string, action: string, keep: ((u: User) => boolean) | null, then: (ids: string[]) => void): void {
	const { field, list } = peopleField("people-field", keep);
	const shown = h("div", { class: "rows people-list", id: "people-list", "aria-label": "People of the org" });
	const fill = () => {
		const words = field.value.split(/[\s,]+/);
		const typed = (words[words.length - 1] ?? "").replace(/^@/, "").toLowerCase();
		const chosen = new Set(words.slice(0, -1).map((w) => w.replace(/^@/, "").toLowerCase()));
		shown.replaceChildren(...people().filter((u) => (!keep || keep(u)) && !chosen.has(u.handle.toLowerCase()) && (!typed || ((u.name || "") + " " + u.handle).toLowerCase().includes(typed)))
			.map((u) => personRow(u, { onclick: () => {
				const kept = field.value.split(/[\s,]+/).slice(0, -1).filter(Boolean);
				field.value = [...kept, "@" + u.handle].join(", ") + ", ";
				field.focus();
				fill();
			} })));
	};
	const start = () => {
		const { ids, unknown } = handlesToIDs(field.value);
		if (unknown.length) { toast("No one is " + unknown.join(", ")); return; }
		if (!ids.length) return;
		box.close();
		then(ids);
	};
	field.addEventListener("input", fill);
	field.addEventListener("keydown", (e) => { if (e.key === "Enter") { e.preventDefault(); start(); } });
	const box = dialog(title, [field, list, h("p", { class: "muted small" }, "Type a name or handle; Return opens."), shown],
		[{ label: "Cancel", run: () => box.close() }, { label: action, primary: true, run: start }]);
	box.classList.add("settings", "people");
	fill();
	field.focus();
}

// newDirect opens New message: the people to write to; Open goes to the
// conversation with them, made when it is new.
function newDirect(): void {
	if (!model.state?.known) return;
	pickPeople("New message", "Open", null, (ids) => void openDirect(ids));
}

async function openDirect(ids: string[]): Promise<void> {
	try {
		const channel = await client.OpenDirect(ids);
		await until(known(channel.id, false), () => openChannel(channel.id));
	} catch (error) { toast("Not opened: " + reason(error)); }
}

// --- Browse channels, in the conversation's place: found by name or
// purpose; All, Not joined, Joined, Archived; Join or Open on each

function buildExplore(): HTMLElement {
	const find = h("input", { type: "search", id: "explore-find", placeholder: "Find a channel by its name or purpose", "aria-label": "Find a channel", autocomplete: "off",
		oninput: () => drawExplore(),
		onkeydown: (e: KeyboardEvent) => {
			const rows = document.querySelectorAll<HTMLElement>("#explore-list .explore-row");
			if (e.key === "Enter") { e.preventDefault(); rows[exploreSelected]?.click(); }
			else if (e.key === "ArrowDown" || e.key === "ArrowUp") {
				e.preventDefault();
				exploreSelected = Math.min(Math.max(exploreSelected + (e.key === "ArrowDown" ? 1 : -1), 0), rows.length - 1);
				drawExplore();
				document.querySelector("#explore-list .explore-row.selected")?.scrollIntoView({ block: "nearest" });
			}
		} });
	return h("section", { class: "view explore", id: "explore", hidden: true },
		h("div", { class: "view-head" }, h("h1", {}, "Browse channels"),
			h("button", { class: "flat", title: "Back to the conversation (Escape)", "aria-label": "Back to the conversation (Escape)", onclick: () => back() }, "×")),
		h("div", { class: "view-tools" }, find,
			h("div", { class: "segmented", id: "explore-show", role: "group", "aria-label": "Show" },
				...["All", "Not joined", "Joined", "Archived"].map((words, i) => h("button", { "data-show": String(i), onclick: () => { model.exploreShow = i; drawExplore(); } }, words))),
			h("p", { class: "muted", id: "explore-none", hidden: true })),
		h("div", { class: "rows explore-list", id: "explore-list" }));
}

function openExplore(): void {
	if (!model.state?.known) return;
	saveDraft();
	closePopover();
	model.panel = "";
	closeThread();
	model.view = "explore";
	exploreSelected = 0;
	($("explore-find") as HTMLInputElement).value = "";
	draw();
	$("explore-find").focus();
	void client.Directory({ archived: true, limit: 1000 }).then((entries) => {
		model.directory = new Map((entries ?? []).map((e) => [e.channel.id, e]));
		if (model.view === "explore") drawExplore();
	}, () => undefined);
}

let exploreSelected = 0; // Browse's row selected

function drawExplore(): void {
	const query = ($("explore-find") as HTMLInputElement).value.trim().replace(/^#/, "").toLowerCase();
	const show = model.exploreShow;
	for (const b of $("explore-show").querySelectorAll<HTMLElement>("button")) { const on = b.dataset.show === String(show); b.classList.toggle("active", on); b.setAttribute("aria-pressed", String(on)); }
	const rows = channels().filter((c) => !c.direct && !(c.private && !c.member))
		.filter((c) => !(show === 0 && c.archived || show === 1 && (c.member || c.archived) || show === 2 && (!c.member || c.archived) || show === 3 && !c.archived))
		.filter((c) => !query || (c.name + " " + (c.purpose ?? "")).toLowerCase().includes(query))
		.sort((a, b) => a.name.toLowerCase().localeCompare(b.name.toLowerCase()));
	const none = $("explore-none");
	none.hidden = rows.length > 0;
	none.textContent = query ? `No channels match “${query}”. New channel (+ in the sidebar) makes #${channelSlug(query)}.` : "No channels here.";
	exploreSelected = Math.min(Math.max(exploreSelected, 0), rows.length - 1);
	// as the GUI's: one Join (or Open) button, on the row under the pointer,
	// else on the one selected (Up and Down in the find field; index.html)
	$("explore-list").replaceChildren(...rows.map((c, i) => {
		const entry = model.directory.get(c.id);
		const n = entry?.members ?? (c.members ?? []).length;
		const group = model.state?.groups?.find((g) => g.id === c.groupId)?.name;
		const line = [c.purpose, n > 0 && `${n} ${plural(n, "member", "members")}`, entry?.lastActive && "active " + ago(entry.lastActive), group, c.topics === "required" && "topics", c.bridge && "⇄ " + platformName(c.bridge)].filter(Boolean).join(" · ");
		return h("div", { class: "explore-row" + (i === exploreSelected ? " selected" : ""), "data-explore": c.name, onclick: (e: Event) => { if (!(e.target as HTMLElement).closest("button")) { openChannel(c.id); } } },
			h("span", { class: "words" }, h("span", { class: "title" }, channelTitle(c)), h("span", { class: "line" }, line)),
			c.member ? h("span", { class: "joined" }, "Joined ✓") : null,
			h("button", { class: "action" + (c.member ? "" : " primary") + " explore-join", title: (c.member ? "Open #" : "Join #") + c.name, onclick: () => c.member ? openChannel(c.id) : void joinFromExplore(c) }, c.member ? "Open" : "Join"));
	}));
}

async function joinFromExplore(c: ClientapiChannel): Promise<void> {
	try {
		await client.JoinChannel(c.id);
		await until(known(c.id, true), () => { openChannel(c.id); told(`You joined #${c.name}.`); });
	} catch (error) { toast("Not joined: " + reason(error)); }
}

// --- search: the search pane's field (Ctrl+F); Return shows the results in
// the conversation's place, newest first; a click opens the message where
// it is; Escape, or ×, goes back. The last 12 searches are kept.

function buildResults(): HTMLElement {
	return h("section", { class: "view results", id: "results", hidden: true },
		h("div", { class: "view-head" }, h("h1", { id: "results-title" }, "Search"),
			h("button", { class: "flat", title: "Back to the conversation (Escape)", "aria-label": "Back to the conversation (Escape)", onclick: () => back() }, "×")),
		h("div", { class: "view-tools" }, h("p", { class: "muted", id: "results-note", role: "status" }),
			h("p", { class: "muted small" }, "Words, and from:@handle, in:#channel, topic:title, before:2026-11-03, after:2026-11-01.")),
		h("div", { class: "rows search-list", id: "results-list", "aria-label": "Messages found" }));
}

function noteSearch(query: string): void {
	model.searches = [query, ...model.searches.filter((q) => q !== query)].slice(0, 12);
	kept.set("searches", JSON.stringify(model.searches));
	drawRecent();
}

function drawRecent(): void {
	const list = document.getElementById("recent-searches");
	if (!list) return;
	list.replaceChildren(...model.searches.map((q) => h("button", { class: "recent-search", onclick: () => { ($("search-field") as HTMLInputElement).value = q; runSearch(q); } }, q)));
}

async function runSearch(typed: string): Promise<void> {
	const query = typed.trim();
	if (!query || !model.state?.known) return;
	saveDraft();
	noteSearch(query);
	model.searchQuery = query;
	model.searchHits = [];
	model.searchNote = "Searching…";
	model.panel = "";
	closeThread();
	model.view = "search";
	draw();
	try {
		const results = await client.Search({ query, limit: 100 });
		if (query !== model.searchQuery) return;
		model.searchHits = results.hits ?? [];
		model.searchNote = !model.searchHits.length ? `Nothing found for “${query}”.` : results.more ? `The newest ${model.searchHits.length} found; other words find the rest.` : `${model.searchHits.length} found.`;
	} catch (error) {
		if (query !== model.searchQuery) return;
		model.searchNote = "Not searched: " + reason(error);
	}
	if (model.view === "search") drawResults();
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

function hitWhere(hit: SearchHit): string {
	const c = channelIn(hit.message.channelId);
	let where = c?.direct ? directName(c) : "#" + (c?.name ?? "");
	const t = hit.message.channelId === model.channel ? topicById(hit.message.topicId) : undefined;
	if (t) where += " › " + t.title;
	return where;
}

function drawResults(): void {
	$("results-title").textContent = model.searchQuery ? `Results for “${model.searchQuery}”` : "Search";
	$("results-note").textContent = model.searchNote;
	$("results-list").replaceChildren(...model.searchHits.map((hit) => h("button", { class: "hit", "data-message": hit.message.id,
		onclick: () => { ($("search-field") as HTMLInputElement).value = ""; openMessage(hit.message); } },
	h("span", { class: "where" }, hitWhere(hit) + " · " + nameOf(hit.message.authorId) + " · " + timeWords(hit.message.created)),
	h("span", { class: "snippet" }, ...snippetNodes(hit.snippet)))));
}

// --- Ctrl+K: every conversation and every person, found as typed; a
// person opens the direct conversation with them

function switcher(): void {
	interface Item { title: string; detail: string; count: string; run: () => void }
	const items: Item[] = [];
	const direct = new Set<string>();
	for (const c of sidebarRows()) {
		const count = c.mentions > 0 ? `@${c.mentions}` : c.unread > 0 ? String(c.unread) : "";
		if (c.direct) {
			const peers = others(c);
			if (peers.length === 1) direct.add(peers[0]);
			items.push({ title: directName(c), detail: "Direct message", count, run: () => openChannel(c.id) });
		} else items.push({ title: channelTitle(c), detail: c.purpose ?? "", count, run: () => openChannel(c.id) });
	}
	for (const u of people()) {
		if (!direct.has(u.id)) items.push({ title: u.name || u.handle, detail: "@" + u.handle + " · new direct message", count: "", run: () => void openDirect([u.id]) });
	}
	const filter = h("input", { type: "text", id: "switcher-find", placeholder: "Jump to a channel or a person", "aria-label": "Jump to a channel or a person", autocomplete: "off" });
	const list = h("div", { class: "switch-list", role: "listbox" });
	let shown: Item[] = [];
	let chosen = 0;
	const fill = () => {
		const typed = filter.value.replace(/^[#@]/, "").toLowerCase();
		shown = items.filter((i) => (i.title + " " + i.detail).toLowerCase().includes(typed)).slice(0, 12);
		chosen = Math.min(chosen, Math.max(shown.length - 1, 0));
		list.replaceChildren(...shown.map((item, i) => h("button", { class: i === chosen ? "chosen" : "", role: "option", "aria-selected": String(i === chosen), onclick: () => go(i) },
			h("span", { class: "title" }, item.title), h("span", { class: "detail" }, item.detail), item.count ? h("span", { class: "badge" }, item.count) : null)));
	};
	const go = (index: number) => { const target = shown[index]; box.close(); target?.run(); };
	filter.addEventListener("input", () => { chosen = 0; fill(); });
	filter.addEventListener("keydown", (e) => {
		if (e.key === "ArrowDown") { chosen = Math.min(chosen + 1, shown.length - 1); fill(); e.preventDefault(); }
		if (e.key === "ArrowUp") { chosen = Math.max(chosen - 1, 0); fill(); e.preventDefault(); }
		if (e.key === "Enter") { e.preventDefault(); go(chosen); }
	});
	const box = dialog("Switch to", [filter, list], []);
	box.classList.add("switcher");
	fill();
	filter.focus();
}

// --- the page's keys: the desktop UI's, every one a browser lets a page
// have (the owner, 2026-11-18); Ctrl+N and Ctrl+T a tab never gets: the
// buttons (+ New channel, New topic) do those. Ctrl+R and
// Ctrl+Shift+Y/R/E/D/A/S act on the message selected. Escape steps back.

const messageKeys: Record<string, string> = { y: "thumbsup", r: "react", e: "edit", d: "delete", a: "approve", s: "save" };

document.addEventListener("keydown", (event) => {
	if (ended || document.querySelector("dialog[open]")) return;
	if (model.admin) { if (event.key === "Escape") { event.preventDefault(); closeAdmin(); } return; }
	if (!document.querySelector(".app") || !model.state?.known) return;
	const ctrl = event.ctrlKey || event.metaKey;
	const key = event.key.toLowerCase();
	let done = true;
	if (ctrl && !event.shiftKey && !event.altKey && key === "k") switcher();
	else if (ctrl && !event.shiftKey && key === "f") focusSearch();
	else if (ctrl && !event.shiftKey && key === "o") newDirect();
	else if (ctrl && !event.shiftKey && key === "p") togglePublic();
	else if (ctrl && !event.shiftKey && key === ",") openSettings("");
	else if (ctrl && !event.shiftKey && key === "i") togglePanel("about");
	else if (ctrl && event.shiftKey && key === "j") openExplore();
	else if (ctrl && !event.shiftKey && key === "j") void join();
	else if (ctrl && !event.shiftKey && key === "u") attachFile();
	else if (ctrl && !event.shiftKey && !event.altKey && key === "r") act("reply");
	else if (ctrl && event.shiftKey && !event.altKey && key in messageKeys) act(messageKeys[key]);
	else if (event.altKey && !ctrl && key === "r") outbox(true);
	else if (event.altKey && event.key === "ArrowDown") step(1, false);
	else if (event.altKey && event.key === "ArrowUp") step(-1, false);
	else if (event.altKey && !ctrl && key === "a") step(1, true);
	else if (event.key === "Escape" && !event.shiftKey && !ctrl && !event.altKey) done = back() ? (disarmDiscard(), true) : escapeDiscard();
	else done = false;
	if (done) event.preventDefault();
});

// Escape twice discards (the owner, 2026-11-18: the desktop UI's Discard
// moved from Alt+X to Escape twice): with nothing to step back from and
// messages the server refused in the channel open, the first Escape only
// says "Press Escape again to discard" on them; a second Escape as the
// very next key, within three seconds and in the same channel, discards
// them. Any other key, or a press, takes the first back (discard, beside
// model, holds the first).

function escapeDiscard(): boolean {
	const refused = (model.state?.outbox ?? []).some((o) => o.state === "failed" && o.message.channelId === model.channel);
	if (!refused) { disarmDiscard(); return false; }
	if (discard.channel && discard.channel === model.channel) { disarmDiscard(); outbox(false); return true; }
	disarmDiscard();
	discard.channel = model.channel;
	discard.timer = window.setTimeout(disarmDiscard, 3000);
	drawDiscardHint();
	return true;
}

function disarmDiscard(): void {
	if (!discard.channel) return;
	discard.channel = "";
	window.clearTimeout(discard.timer);
	drawDiscardHint();
}

// drawDiscardHint shows or takes away the hint on the refused messages shown.
function drawDiscardHint(): void {
	for (const note of document.querySelectorAll(".message.pending .note.bad")) {
		const hint = note.querySelector(".discard-hint");
		if (discard.channel && !hint) {
			note.append(h("span", { class: "discard-hint" }, " · Press Escape again to discard"));
			note.scrollIntoView({ block: "nearest" }); // seen before the second Escape
		}
		else if (!discard.channel && hint) hint.remove();
	}
}

const modifierKeys = new Set(["Shift", "Control", "Alt", "Meta", "AltGraph", "CapsLock"]);
document.addEventListener("keydown", (event) => { if (discard.channel && event.key !== "Escape" && !modifierKeys.has(event.key)) disarmDiscard(); }, true);
document.addEventListener("pointerdown", () => disarmDiscard(), true);
document.addEventListener("visibilitychange", () => { if (!ended) markRead(); });

// presenceChanged draws again what shows who is there.
function presenceChanged(): void {
	if (model.admin || !document.querySelector(".app")) return;
	drawTop();
	drawSidebar();
	if (model.view === "chat") drawHeader();
	if (model.panel === "members" || model.panel === "about") drawPanel();
}

// --- Settings: Profile, Sign-in and security, Devices, Notifications,
// Privacy, Appearance, About; Sign out at the foot

const settingsSections: [string, string][] = [["profile", "Profile"], ["security", "Sign-in and security"], ["devices", "Devices"], ["notifications", "Notifications"],
	["privacy", "Privacy"], ["appearance", "Appearance"], ["about", "About"]];
let settingsBox: HTMLDialogElement | null = null;
let settingsSection = "profile";

function openSettings(section: string): void {
	if (!model.state?.known) return;
	closePopover();
	settingsSection = settingsSections.some(([key]) => key === section) ? section : "profile";
	settingsBox?.close();
	const nav = h("nav", { class: "settings-nav", id: "settings-nav", "aria-label": "Settings" },
		...settingsSections.map(([key, title]) => h("button", { "data-settings": key, onclick: () => { settingsSection = key; fillSettings(); } }, title)),
		h("div", { class: "grow" }),
		h("button", { class: "action", id: "settings-signout", title: "Sign out of this device", onclick: () => void signOutDevice() }, "Sign out…"));
	const page = h("section", { class: "settings-page", id: "settings-page", "aria-live": "polite" });
	const box = dialog("Settings", [h("div", { class: "settings-body" }, nav, page)], [{ label: "Close", primary: true, run: () => box.close() }]);
	box.classList.add("settings-window");
	box.id = "settings-dialog";
	box.addEventListener("close", () => { if (settingsBox === box) settingsBox = null; });
	settingsBox = box;
	fillSettings();
	(nav.querySelector(`[data-settings=${settingsSection}]`) as HTMLElement | null)?.focus();
}

function refreshSettings(): void { if (settingsBox) fillSettings(); }

function settingRow(name: string, line: string, ...controls: Child[]): HTMLElement {
	return h("div", { class: "setting" }, h("div", { class: "grow" }, h("div", { class: "title" }, name), line ? h("div", { class: "muted small" }, line) : null), ...controls);
}

function fillSettings(): void {
	if (!settingsBox) return;
	for (const b of settingsBox.querySelectorAll<HTMLElement>("[data-settings]")) {
		const on = b.dataset.settings === settingsSection;
		b.classList.toggle("active", on);
		b.setAttribute("aria-current", on ? "page" : "false");
	}
	const page = settingsBox.querySelector("#settings-page") as HTMLElement;
	page.dataset.section = settingsSection;
	const title = settingsSections.find(([key]) => key === settingsSection)?.[1] ?? "";
	page.replaceChildren(h("h2", {}, title));
	const fill: Record<string, (into: HTMLElement) => void | Promise<void>> = { profile: profilePage, security: securityPage, devices: devicesPage,
		notifications: notificationsPage, privacy: privacyPage, appearance: appearancePage, about: aboutAppPage };
	const section = settingsSection;
	void Promise.resolve(fill[section](page)).catch((error) => { if (section === settingsSection) page.append(h("p", { class: "muted" }, "Not read: " + reason(error))); });
}

function profilePage(page: HTMLElement): void {
	const me = model.state!.me;
	const name = h("input", { type: "text", id: "profile-name", value: me.name, "aria-label": "Your name", placeholder: "your name" });
	const save = () => {
		const typed = name.value.trim();
		if (!typed || typed === me.name) return;
		void background(() => client.UpdateProfile({ name: typed }), "Name not changed", "Name changed.");
	};
	name.addEventListener("keydown", (e) => { if (e.key === "Enter") { e.preventDefault(); save(); } });
	page.append(h("div", { class: "row" }, avatar(me.id, "huge")),
		h("label", {}, "Name, as others see it", h("div", { class: "row" }, name, h("button", { class: "action", id: "profile-save", onclick: save }, "Save"))),
		settingRow("@" + me.handle, "Your handle: people mention you with it. Set when you were added."),
		settingRow(capital(me.role) || "Member", `Your role in ${model.state!.org.name}.`));
}

async function securityPage(page: HTMLElement): Promise<void> {
	const loading = h("p", { class: "muted" }, "Reading how you sign in…");
	page.append(loading);
	const methods: SignInMethods = await client.SignInMethods();
	loading.remove();
	const then = (run: () => Promise<unknown>) => async () => { await run(); refreshSettings(); };
	const button = (label: string, run: () => Promise<unknown>, id = "") => h("button", { class: "action", id: id || undefined, onclick: then(run) }, label);
	page.append(settingRow("Password", methods.password ? "Set. Eight characters at least." : "No password: you sign in another way.",
		button(methods.password ? "Change…" : "Set…", () => changePassword(methods), "password-change"),
		methods.password && (methods.passkeys ?? []).length >= 2 ? button("Remove…", () => removePassword(), "password-remove") : null));
	const twoStepSwitch = h("input", { type: "checkbox", id: "two-step", checked: !!methods.twoStep, "aria-label": "Two-step sign-in",
		onchange: (e: Event) => { (e.target as HTMLInputElement).checked = !!methods.twoStep; void then(() => twoStep(methods))(); } });
	page.append(settingRow("Two-step sign-in", methods.twoStep ? "On: signing in asks a code from your authenticator app, or a recovery code."
		: "Off: a code from an authenticator app makes a stolen password useless.", h("label", { class: "switch" }, twoStepSwitch)));
	const linked = new Set((methods.linked ?? []).map((a) => a.provider));
	for (const provider of methods.providers ?? []) {
		page.append(linked.has(provider)
			? settingRow(provider, "Linked: it signs you in.", button("Unlink", () => background(() => client.UnlinkSignInWith(provider), "Not unlinked", `${provider} signs you in no more.`)))
			: settingRow(provider, "Not linked.", button("Link…", () => linkProvider(provider))));
	}
	if (methods.passkeysOn) {
		for (const passkey of methods.passkeys ?? []) {
			page.append(settingRow("Passkey: " + passkey.name.trim(), `Added ${new Date(passkey.added).toLocaleDateString()} · used ${ago(passkey.lastUsed)}`,
				h("button", { class: "action", onclick: async (e: Event) => {
					// asked first (the owner, 2026-11-20)
					if (!await confirmAt(e.currentTarget as HTMLElement, `Remove the passkey “${passkey.name.trim()}”?`, "It signs you in no more.", "Remove")) return;
					await background(() => client.RemovePasskey(passkey.id), "Not removed", "Passkey removed.");
					refreshSettings();
				} }, "Remove")));
		}
		page.append(settingRow("Add a passkey", "This device's lock, or a security key, signs you in. Holding two, you may remove your password.",
			button("Add a passkey…", () => addPasskey(), "add-passkey")));
	}
}

async function devicesPage(page: HTMLElement): Promise<void> {
	const loading = h("p", { class: "muted" }, "Reading your devices…");
	page.append(loading);
	const list: Device[] = (await client.Devices()) ?? [];
	loading.remove();
	for (const device of list) {
		page.append(settingRow(device.name + (device.current ? " · this device" : ""), `Signed in ${new Date(device.created).toLocaleDateString()} · seen ${ago(device.lastSeen)}`,
			h("button", { class: "action", "data-device": device.id, onclick: async (e: Event) => {
				if (device.current) { void signOutDevice(); return; }
				if (!await confirmAt(e.currentTarget as HTMLElement, `Sign ${device.name} out?`, "It needs to sign in again.", "Sign out")) return;
				await background(() => client.RevokeDevice(device.id), "Not signed out", "That device is signed out.");
				refreshSettings();
			} }, "Sign out")));
	}
}

function notificationsPage(page: HTMLElement): void {
	const quiet = quietWords();
	const set = async (on: boolean, minutes: number, said: string) => {
		await background(() => client.SetDoNotDisturb(on ? { on, until: minutes ? new Date(Date.now() + minutes * 60_000).toISOString() : undefined } : { on: false }), "Not changed", said);
		setTimeout(refreshSettings, 300);
	};
	const lengths: [number, string][] = [[30, "30 min"], [60, "1 hour"], [480, "8 hours"], [0, "Until I turn it off"]];
	page.append(settingRow("Do not disturb", quiet ? capital(quiet) + ": no notifications on any device of yours; others see you busy."
		: "Off: you hear of mentions and direct messages, and every channel set to."),
	h("div", { class: "row wrap", id: "settings-dnd" }, ...lengths.map(([minutes, words]) => h("button", { class: "action", "data-dnd": String(minutes), onclick: () => void set(true, minutes, "Do not disturb: no notifications.") }, words)),
		quiet ? h("button", { class: "action primary", id: "settings-dnd-off", onclick: () => void set(false, 0, "Notifications are back.") }, "Turn it off") : null));
	// The owner, 2026-11-18: the page asks the browser with a button of its
	// own, there while the browser has not been asked (a page may ask only
	// then; once answered, the browser's own settings change it).
	if ("Notification" in window && Notification.permission === "default") {
		page.append(h("div", { class: "row wrap" }, h("button", { class: "action", id: "allow-notifications",
			onclick: () => void Notification.requestPermission().then(refreshSettings, refreshSettings) }, "Let this browser show notifications")));
	}
	const levels: [string, string][] = [["", "Default"], ["all", "All"], ["mentions", "Mentions"], ["none", "Mute"]];
	const notify = model.state?.prefs?.notify ?? {};
	const set2 = Object.keys(notify).filter((id) => notify[id] && channelIn(id)).sort((a, b) => (channelIn(a)!.name).localeCompare(channelIn(b)!.name));
	if (!set2.length) page.append(h("p", { class: "muted" }, "Every channel notifies as by default: direct messages and mentions. A channel's own level is set in its About (ⓘ)."));
	for (const id of set2) {
		const c = channelIn(id)!;
		const at = Math.max(0, levels.findIndex(([value]) => value === notify[id]));
		const name = c.direct ? directName(c) : "# " + c.name;
		page.append(settingRow(name, "", h("div", { class: "segmented", role: "group", "aria-label": "Notifications of " + name, "data-channel-id": id },
			...levels.map(([value, words], i) => h("button", { class: i === at ? "active" : "", "aria-pressed": String(i === at), "data-level": value || "default",
				onclick: async () => { await background(() => client.SetNotify({ channelId: id, level: value }), "Not changed"); setTimeout(refreshSettings, 300); } }, words)))));
	}
}

function privacyPage(page: HTMLElement): void {
	const receipts = h("input", { type: "checkbox", id: "receipts-switch", checked: !model.state?.me.noReceipts, "aria-label": "Read receipts",
		onchange: (e: Event) => void background(() => client.SendReceipts((e.target as HTMLInputElement).checked), "Not switched") });
	page.append(settingRow("Read receipts", "Send and see read receipts: people see how far you read, you see how far they read. Off, you send none and see none.",
		h("label", { class: "switch" }, receipts)));
}

function appearancePage(page: HTMLElement): void {
	const now = kept.get("theme") === "dark" ? "dark" : "light";
	const choice = (value: string, words: string) => h("label", { class: "choice" },
		h("input", { type: "radio", name: "theme", id: "theme-" + value, value, checked: now === value,
			onchange: () => { kept.set("theme", value); applyTheme(value); } }), " " + words);
	page.append(settingRow("Theme", "How this page looks, in this browser.", h("span", { class: "choices" }, choice("light", "Light"), choice("dark", "Dark"))));
}

function aboutAppPage(page: HTMLElement): void {
	const c = model.state!.connection;
	const state = ({ online: "online", syncing: "catching up", connecting: "connecting", offline: "no server set up", "signed-out": "signed out" } as Record<string, string>)[c.state] ?? c.state;
	page.append(settingRow("comms-chat-team-wui", "The web UI: it talks to comms-chat-teamd, the client daemon on this machine, which talks to the team server."),
		settingRow("Server", c.server + " · " + state),
		settingRow(model.state!.org.name, "The org on this server."));
}

// signOutDevice signs this device out of the team server, once asked.
async function signOutDevice(): Promise<void> {
	const yes = await new Promise<boolean>((resolve) => {
		let answered = false;
		const answer = (value: boolean) => { if (!answered) { answered = true; resolve(value); } box.close(); };
		const box = dialog("Sign this device out?", [h("p", { class: "muted" }, "Its token is revoked and what it keeps of the org is emptied; you sign in again here to come back.")],
			[{ label: "Cancel", run: () => answer(false) }, { label: "Sign out", primary: true, run: () => answer(true) }]);
		box.classList.add("signout");
		box.querySelector<HTMLElement>(".buttons button:first-child")?.focus(); // Cancel, the default (R211); Sign out keeps its accent
		box.addEventListener("close", () => { if (!answered) { answered = true; resolve(false); } });
	});
	if (!yes) return;
	settingsBox?.close();
	await background(() => client.SignOut(), "Not signed out", "Signed out.");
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

// --- the account

// codeNeeded reports a sign-in that wants the authenticator app's code.
function codeNeeded(error: unknown): boolean {
	const remote = error as { is?: (code: string) => boolean };
	return (typeof remote?.is === "function" && remote.is("chat.code-needed")) || reason(error).includes("authenticator app is needed");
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
			h("button", { class: "action", onclick: async (e: Event) => {
				// asked first (the owner, 2026-11-20), as one's own devices are
				if (!await confirmAt(e.currentTarget as HTMLElement, `Sign ${d.name} out?`, "It needs to sign in again.", "Sign out")) return;
				box.close();
				await plain(() => client.RevokeUserDevice({ userId: p.id, deviceId: d.id }), "Not signed out", "That device is signed out.");
			} }, "Sign out"))) : [h("p", { class: "muted" }, "No device signed in.")]),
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
	const deactivate: HTMLElement = small(p.deactivated ? "Reactivate" : "Deactivate…", async () => {
		const off = !p.deactivated;
		if (off && !await confirmAt(deactivate, `Deactivate @${p.handle}?`, "Every device of theirs is signed out at once, and they cannot sign in until reactivated.", "Deactivate")) return;
		box.close();
		const change = (reauth?: string) => client.UpdateUser({ id: p.id, deactivated: off, reauth });
		if (off && (p.role === "admin" || p.role === "owner") ? await sensitive(change, "Not changed") : await plain(() => change(), "Not changed")) redrawAdmin();
	});
	if (p.id !== model.state?.me.id) actions.push(deactivate);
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
		const remove: HTMLElement = small("Delete", async () => {
			if (await confirmAt(remove, `Delete ${g.name}?`, "Its channels move to the top level; nothing else changes.", "Delete") && await plain(() => client.DeleteGroup(g.id), "Not deleted", g.name + " is deleted.")) setTimeout(redrawAdmin, 300);
		});
		return adminRow(g.name, `${n} ${n === 1 ? "channel" : "channels"}${g.description ? " · " + g.description : ""}`,
			small("Rename", async () => { const name = await ask("Rename " + g.name, "name", g.name); if (name && await plain(() => client.UpdateGroup({ id: g.id, name }), "Not renamed", "Renamed.")) setTimeout(redrawAdmin, 300); }),
			remove);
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
	if (editing) buttons.push({ label: "Remove…", run: async () => {
		const anchor = [...box.querySelectorAll(".buttons button")].find((b) => b.textContent === "Remove…") ?? box;
		if (!await confirmAt(anchor, "Remove the bridge?", "The channel stays with its history; nothing more comes from or goes to the platform; the messages waiting to go are dropped.", "Remove")) return;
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
	for (const dialog of document.querySelectorAll("dialog, .popover")) dialog.remove();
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
			onStatus: (status) => {
					if (status.phase === "waiting" || status.phase === "closed") {
						void checkSession();
						if (model.state && !model.daemonLost) { model.daemonLost = true; drawProblem(); }
					}
				},
			events: clientEvents({ server: take, resynced: take, connection: take, outbox: take, draft: take, notify: take }),
			states: clientStates({
				presence: (list) => { model.presence = new Map((list ?? []).map((p: Presence) => [p.userId, p.state])); if (model.state && !ended) presenceChanged(); },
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
