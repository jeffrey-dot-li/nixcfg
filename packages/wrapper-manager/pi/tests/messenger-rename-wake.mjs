// Regression test: a message sent to an agent after it was renamed (to follow
// its Pi session name) must reach it while it is idle, through the inbox watcher.
//
//   node tests/messenger-rename-wake.mjs <patched pi-messenger store path>
//
// It drives pi-messenger's store.ts the way the patched index.ts does, so a
// rename that leaves the watcher on the deleted old inbox fails here.
import assert from "node:assert/strict";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";

const pkg = process.argv[2];
if (!pkg) throw new Error("usage: node tests/messenger-rename-wake.mjs <pi-messenger path>");
const store = await import(path.join(pkg, "store.ts"));
const index = fs.readFileSync(path.join(pkg, "index.ts"), "utf8");

const base = fs.mkdtempSync(path.join(os.tmpdir(), "messenger-rename-"));
const dirs = { base, registry: path.join(base, "registry"), inbox: path.join(base, "inbox") };
fs.mkdirSync(dirs.registry, { recursive: true });
fs.mkdirSync(dirs.inbox, { recursive: true });

function makeState(agentName) {
  return {
    agentName, registered: true, watcher: null, watcherRetries: 0, watcherRetryTimer: null,
    watcherDebounceTimer: null, reservations: [], chatHistory: new Map(), unreadCounts: new Map(),
    seenSenders: new Map(), model: "test", cwd: base, gitBranch: undefined, spec: undefined,
    isHuman: true, session: { toolCalls: 0, tokens: 0, filesModified: [] },
    activity: { lastActivityAt: new Date().toISOString() }, statusMessage: undefined,
    sessionStartedAt: new Date().toISOString(),
  };
}
const ctx = { cwd: base, model: { id: "test" }, sessionManager: { getSessionId: () => "session-1" } };
const wait = (ms) => new Promise((resolve) => setTimeout(resolve, ms));

// The session_info_changed handler from the patched index.ts, as the code under test.
const handler = /pi\.on\("session_info_changed"[\s\S]*?\n {2}\}\);\n/.exec(index)?.[0];
assert.ok(handler, "patched index.ts has a session_info_changed handler");

async function renameThenReceive(label, rename) {
  const delivered = [];
  const receiver = makeState(`${label}-old`);
  store.startWatcher(receiver, dirs, (msg) => delivered.push(msg));
  const result = rename(receiver, `${label}-new`, (msg) => delivered.push(msg));
  assert.equal(result.success, true, `${label}: rename succeeded`);
  // Let the old inbox's removal event settle: its debounced scan reads the new
  // inbox once, which would hide a dead watcher if the message arrived within it.
  await wait(300);
  // A peer messages the new name while the receiver is idle: only the watcher can deliver it.
  store.sendMessageToAgent(makeState("Sender"), dirs, `${label}-new`, `hello ${label}`);
  await wait(500);
  store.stopWatcher(receiver);
  return delivered.map((msg) => msg.text);
}

// The patched handler's sequence around renameAgent: does it stop and restart the watcher?
const stopsWatcher = /stopWatcher\(state\)[\s\S]*renameAgent\(/.test(handler);
const restartsWatcher = /renameAgent\([\s\S]*startWatcher\(state, dirs, deliverMessage\)/.test(handler);
const patched = await renameThenReceive("patched", (state, newName, deliver) => {
  if (stopsWatcher) store.stopWatcher(state);
  const result = store.renameAgent(state, dirs, ctx, newName, deliver);
  if (restartsWatcher) {
    state.watcherRetries = 0;
    store.startWatcher(state, dirs, deliver);
  }
  return result;
});
assert.deepEqual(patched, ["hello patched"], "session-name rename keeps waking the agent");

// A message written in two steps (as a slow writer would) is delivered once complete, not dropped.
{
  const delivered = [];
  const receiver = makeState("partial");
  store.startWatcher(receiver, dirs, (msg) => delivered.push(msg));
  const json = JSON.stringify({ id: "m1", from: "Sender", to: "partial", text: "complete", timestamp: new Date().toISOString(), replyTo: null });
  const file = path.join(dirs.inbox, "partial", `${Date.now()}-slow.json`);
  const fd = fs.openSync(file, "w");
  fs.writeSync(fd, json.slice(0, 20));
  await wait(150); // past the watcher's 50 ms debounce
  fs.writeSync(fd, json.slice(20));
  fs.closeSync(fd);
  await wait(500);
  store.stopWatcher(receiver);
  assert.deepEqual(delivered.map((msg) => msg.text), ["complete"], "a half-written message is retried, not deleted");
}

fs.rmSync(base, { recursive: true, force: true });
console.log("messenger-rename-wake: ok");
