// Drives the web UI in headless Chromium over the DevTools protocol:
//   node web_cdp.mjs <url> <screenshot folder>
// Opens the page, waits for it to show the channels, sends a message with
// Enter, opens a thread from a message and replies, signs out at the end,
// and takes screenshots.
import { spawn } from "node:child_process";
import { mkdtempSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";

const [url, shots] = process.argv.slice(2);
const port = 9333;
const profile = mkdtempSync(join(shots, "profile-"));
const chrome = spawn("chromium", ["--headless=new", `--remote-debugging-port=${port}`, `--user-data-dir=${profile}`,
	"--no-first-run", "--no-default-browser-check", "--window-size=1400,860", "about:blank"], { stdio: "ignore" });
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));

let version;
for (let i = 0; i < 50 && !version; i++) {
	try { version = await (await fetch(`http://127.0.0.1:${port}/json/version`)).json(); } catch { await sleep(200); }
}
const targets = await (await fetch(`http://127.0.0.1:${port}/json/list`)).json();
const page = targets.find((t) => t.type === "page");
const ws = new WebSocket(page.webSocketDebuggerUrl);
await new Promise((r) => ws.addEventListener("open", r));
let id = 0;
const pending = new Map();
const consoleLines = [];
ws.addEventListener("message", (e) => {
	const m = JSON.parse(e.data);
	if (m.id && pending.has(m.id)) { pending.get(m.id)(m); pending.delete(m.id); }
	if (m.method === "Runtime.consoleAPICalled") consoleLines.push(m.params.args.map((a) => a.value ?? a.description).join(" "));
	if (m.method === "Runtime.exceptionThrown") consoleLines.push("EXCEPTION " + m.params.exceptionDetails.exception?.description);
	if (m.method === "Page.javascriptDialogOpening") ws.send(JSON.stringify({ id: 999999, method: "Page.handleJavaScriptDialog", params: { accept: true } }));
});
const send = (method, params = {}) => new Promise((r) => { const n = ++id; pending.set(n, r); ws.send(JSON.stringify({ id: n, method, params })); });
const evaluate = async (expression) => (await send("Runtime.evaluate", { expression, returnByValue: true, awaitPromise: true })).result?.result?.value;
const waitFor = async (what, expression, ms = 15000) => {
	const end = Date.now() + ms;
	while (Date.now() < end) { if (await evaluate(expression)) return true; await sleep(100); }
	console.log("TIMED OUT waiting for", what); return false;
};
const shot = async (name) => {
	const r = await send("Page.captureScreenshot", { format: "png" });
	writeFileSync(join(shots, name), Buffer.from(r.result.data, "base64"));
	console.log("screenshot", name);
};
const press = async (key, code, keyCode, text) => {
	await send("Input.dispatchKeyEvent", { type: "keyDown", key, code, windowsVirtualKeyCode: keyCode, text });
	await send("Input.dispatchKeyEvent", { type: "keyUp", key, code, windowsVirtualKeyCode: keyCode });
};

await send("Runtime.enable");
await send("Page.enable");
await send("Emulation.setDeviceMetricsOverride", { width: 1400, height: 860, deviceScaleFactor: 1, mobile: false });
await send("Page.navigate", { url: url + "&debug" }); // a launch link: ...?launch=…; Launch keeps the rest of the query
const shown = await waitFor("the channels and messages", `!!document.querySelector('.channel') && document.body.innerText.includes('hello from bob')`);
console.log("page shows channels and bob's message:", shown);
console.log("launch token gone from the address bar:", await evaluate(`!location.search.includes('launch=')`));
await shot("1-first.png");

// Send with Enter.
await evaluate(`document.getElementById('composer').focus()`);
await send("Input.insertText", { text: "hi from the browser" });
await press("Enter", "Enter", 13, "\r");
console.log("sent message shows:", await waitFor("the sent message", `[...document.querySelectorAll('.message:not(.pending) .text')].some(e => e.textContent.includes('hi from the browser'))`));

// bob reads it: a read receipt under it.
if (process.env.READ_CMD) {
	const { execSync } = await import("node:child_process");
	execSync(process.env.READ_CMD, { stdio: "ignore" });
	console.log("seen by bob:", await waitFor("the receipt", `document.querySelector('.seen')?.textContent.includes('Seen by Bob Smith')`));
	await shot("receipt");
}

// Markdown from bob, shown rendered; HTML in it shown as text.
if (process.env.MD_CMD) {
	const { execSync } = await import("node:child_process");
	execSync(process.env.MD_CMD, { stdio: "ignore" });
	console.log("markdown rendered:", await waitFor("the markdown", `[...document.querySelectorAll('.message .text.rich')].some(e => e.querySelector('strong')?.textContent === 'bold' && e.querySelector('code')?.textContent === 'go test' && e.querySelector('a[target=_blank]') && e.textContent.includes('<b>raw</b>'))`));
	await shot("markdown");
}

// A thread from bob's message: its hover tool.
await evaluate(`[...document.querySelectorAll('.message')].find(m => m.innerText.includes('hello from bob')).querySelector('.tools button[title="Reply in thread"]').click()`);
await waitFor("the new thread", `document.querySelector('.header h1').textContent.includes('new thread')`);
await evaluate(`document.getElementById('composer').focus()`);
await send("Input.insertText", { text: "a reply in the thread" });
await press("Enter", "Enter", 13, "\r");
console.log("thread opened:", await waitFor("the thread's topic", `document.querySelector('.header h1').textContent.includes('› hello from bob')`));
await shot("2-thread.png");
await press("Escape", "Escape", 27);
console.log("reply count under the root:", await waitFor("the reply count", `document.body.innerText.includes('1 reply')`));

// Ctrl+K switcher to #support, which asks for a topic.
await send("Input.dispatchKeyEvent", { type: "keyDown", key: "k", code: "KeyK", windowsVirtualKeyCode: 75, modifiers: 2 });
await send("Input.dispatchKeyEvent", { type: "keyUp", key: "k", code: "KeyK", windowsVirtualKeyCode: 75, modifiers: 2 });
await waitFor("the switcher", `!!document.querySelector('dialog[open] .switch-list')`);
await send("Input.insertText", { text: "supp" });
await press("Enter", "Enter", 13, "\r");
console.log("switched to #support:", await waitFor("#support", `document.querySelector('.header h1').textContent.includes('support')`));
await evaluate(`document.getElementById('composer').focus()`);
await send("Input.insertText", { text: "the invoice is wrong" });
await press("Enter", "Enter", 13, "\r");
await waitFor("the topic dialog", `!!document.querySelector('dialog[open] input')`);
await send("Input.insertText", { text: "Billing" });
await press("Enter", "Enter", 13, "\r");
console.log("topic Billing made and opened:", await waitFor("Billing", `document.querySelector('.header h1').textContent.includes('Billing') && document.body.innerText.includes('the invoice is wrong')`));
await shot("3-topic.png");

// Search: Ctrl+F, "lunch", Enter; the result marked, a click opens #random.
await send("Input.dispatchKeyEvent", { type: "keyDown", key: "f", code: "KeyF", windowsVirtualKeyCode: 70, modifiers: 2 });
await send("Input.dispatchKeyEvent", { type: "keyUp", key: "f", code: "KeyF", windowsVirtualKeyCode: 70, modifiers: 2 });
await waitFor("the search dialog", `!!document.querySelector('dialog.search[open] input')`);
await send("Input.insertText", { text: "lunch" });
await press("Enter", "Enter", 13, "\r");
console.log("search found, word marked:", await waitFor("a hit", `document.querySelector('.search-list mark')?.textContent.toLowerCase() === 'lunch'`));
await shot("4-search.png");
await evaluate(`document.querySelector('.search-list button').click()`);
console.log("result opened #random:", await waitFor("#random", `document.querySelector('.header h1').textContent.includes('random') && document.body.innerText.includes('anyone for lunch?')`));

// A mention from bob in #random, while #random is not open.
if (process.env.MENTION_CMD) {
	await evaluate(`[...document.querySelectorAll('.channel')].find(b => b.textContent.includes('general')).click()`);
	const { execSync } = await import("node:child_process");
	execSync(process.env.MENTION_CMD, { stdio: "ignore" });
	console.log("@1 badge on #random:", await waitFor("the mention badge", `[...document.querySelectorAll('.channel')].some(b => b.textContent.includes('random') && b.querySelector('.badge.mention')?.textContent === '@1')`));
	console.log("title counts it:", await waitFor("the title", `document.title.startsWith('(1)')`));
	await shot("5-mention-badge.png");
	await evaluate(`[...document.querySelectorAll('.channel')].find(b => b.textContent.includes('random')).click()`);
	console.log("the mention marked:", await waitFor("the marked row", `!!document.querySelector('.message.mention')`));
	await shot("6-mention.png");
}

// A direct message: Ctrl+O, @bob, Enter; ana writes, bob answers.
if (process.env.DM_CMD) {
	await send("Input.dispatchKeyEvent", { type: "keyDown", key: "o", code: "KeyO", windowsVirtualKeyCode: 79, modifiers: 2 });
	await send("Input.dispatchKeyEvent", { type: "keyUp", key: "o", code: "KeyO", windowsVirtualKeyCode: 79, modifiers: 2 });
	await waitFor("the direct message dialog", `!!document.querySelector('dialog[open] input[list=handles]')`);
	await send("Input.insertText", { text: "@bob" });
	await press("Enter", "Enter", 13, "\r");
	console.log("the conversation opened:", await waitFor("@ Bob Smith", `document.querySelector('.header h1').textContent === '@ Bob Smith'`));
	await evaluate(`document.getElementById('composer').focus()`);
	await send("Input.insertText", { text: "are you around?" });
	await press("Enter", "Enter", 13, "\r");
	await waitFor("ana's message", `document.body.innerText.includes('are you around?')`);
	const { execSync } = await import("node:child_process");
	execSync(process.env.DM_CMD, { stdio: "ignore" });
	console.log("bob's answer in it:", await waitFor("bob's answer", `document.body.innerText.includes("yes, what's up?")`));
	console.log("in the Direct messages section:", await evaluate(`[...document.querySelectorAll('.channel')].some(b => b.textContent.includes('@ Bob Smith'))`));
	await shot("7-direct.png");
}

// A reaction, an edit (Up in the empty composer), a delete, in #general.
await evaluate(`[...document.querySelectorAll('.channel')].find(b => b.textContent.includes('general')).click()`);
await waitFor("#general", `document.querySelector('.header h1').textContent.includes('general') && document.body.innerText.includes('hello from bob')`);
await evaluate(`[...document.querySelectorAll('.message')].find(m => m.innerText.includes('hello from bob')).querySelector('.tools button[title="React with 👍"]').click()`);
console.log("👍 chip, mine:", await waitFor("the chip", `document.querySelector('.chip.mine')?.textContent === '👍 1'`));
await evaluate(`document.getElementById('composer').focus()`);
await press("ArrowUp", "ArrowUp", 38);
await waitFor("the edit dialog", `!!document.querySelector('dialog[open] input')`);
await evaluate(`document.querySelector('dialog[open] input').select()`);
await send("Input.insertText", { text: "hi from the browser, edited" });
await press("Enter", "Enter", 13, "\r");
console.log("edited:", await waitFor("the edit", `document.body.innerText.includes('hi from the browser, edited (edited)')`));
await shot("8-react-edit.png");
await evaluate(`[...document.querySelectorAll('.message')].find(m => m.innerText.includes('hi from the browser, edited')).querySelector('.tools button[title="Delete"]').click()`);
console.log("deleted:", await waitFor("the tombstone", `document.body.innerText.includes('(deleted)')`));

// A file: the attach button's input given a PNG; sent; previewed from the
// client daemon's bytes.
if (process.env.IMAGE) {
	await evaluate(`[...document.querySelectorAll('.channel')].find(b => b.textContent.includes('general')).click()`);
	await waitFor("#general", `document.querySelector('.header h1').textContent.includes('general')`);
	await send("DOM.enable");
	const doc = (await send("DOM.getDocument", {})).result.root.nodeId;
	const input = (await send("DOM.querySelector", { nodeId: doc, selector: "#attach" })).result.nodeId;
	await send("DOM.setFileInputFiles", { nodeId: input, files: [process.env.IMAGE] });
	console.log("attached:", await waitFor("the pending chip", `document.querySelector('#pending .file')?.textContent.includes('.png')`));
	await evaluate(`document.getElementById('composer').focus()`);
	await send("Input.insertText", { text: "the new design" });
	await press("Enter", "Enter", 13, "\r");
	console.log("previewed:", await waitFor("the image", `[...document.querySelectorAll('img.preview')].some(i => i.complete && i.naturalWidth > 100)`));
	await shot("10-file.png");
}

// A bridged channel: internal notes by default; Ctrl+P makes replies public.
if (process.env.PLATFORM) {
	await waitFor("#social", `[...document.querySelectorAll('.channel')].some(b => b.textContent.includes('social ⇄'))`);
	await evaluate(`[...document.querySelectorAll('.channel')].find(b => b.textContent.includes('social')).click()`);
	console.log("internal by default:", await waitFor("the mode", `document.querySelector('.header .mode')?.textContent === 'Internal notes' && document.body.innerText.includes('Does it import from v1?')`));
	await evaluate(`[...document.querySelectorAll('.topic')].find(t => t.textContent.includes('v2 is out')).click()`);
	await waitFor("the post's topic", `document.querySelector('.header h1').textContent.includes('v2 is out')`);
	await evaluate(`document.getElementById('composer').focus()`);
	await send("Input.dispatchKeyEvent", { type: "keyDown", key: "p", code: "KeyP", windowsVirtualKeyCode: 80, modifiers: 2 });
	await send("Input.dispatchKeyEvent", { type: "keyUp", key: "p", code: "KeyP", windowsVirtualKeyCode: 80, modifiers: 2 });
	console.log("Ctrl+P: public:", await waitFor("public mode", `document.querySelector('.composer').classList.contains('public')`));
	await send("Input.insertText", { text: "Yes, it does." });
	await press("Enter", "Enter", 13, "\r");
	const { readFileSync, existsSync } = await import("node:fs");
	const outbox = process.env.PLATFORM + "/outbox.jsonl";
	const end = Date.now() + 15000;
	let sent = "";
	while (Date.now() < end) { if (existsSync(outbox)) { sent = readFileSync(outbox, "utf8"); if (sent.includes("Yes, it does.")) break; } await sleep(100); }
	console.log("on the platform:", sent.trim());
	console.log("marked public:", await waitFor("the badge", `[...document.querySelectorAll('.message')].some(m => m.innerText.includes('Yes, it does.') && m.querySelector('.public-badge'))`));
	await shot("9-bridged.png");
}

// The session's end (the page has no Sign out since 2026-11-14; the
// server's POST /logout ends it as idle or lifetime would): the page says
// the session ended and how to open a new one, with no "connecting" left,
// and is refused afterwards.
console.log("no Sign out on the page:", await evaluate(`document.getElementById('sign-out') === null`));
await evaluate(`fetch("/logout", { method: "POST", credentials: "same-origin", redirect: "manual", cache: "no-store" }).then(() => true)`);
const ended = await waitFor("the session ended", `(() => { const e = document.getElementById('session-ended'); return !!e && e.offsetParent !== null && e.textContent.includes('comms-chat-team-wui open'); })()`, 10000);
console.log("the session ended: the page says so:", ended);
console.log("no connecting left:", await evaluate(`!/connecting/i.test(document.body.innerText)`));
console.log("the page refused after it:", await evaluate(`fetch("/", { cache: "no-store", redirect: "manual" }).then((r) => r.status === 401)`));
await shot("10-session-ended.png");

console.log("console:", consoleLines.length ? consoleLines : "(nothing)");
ws.close();
chrome.kill();
