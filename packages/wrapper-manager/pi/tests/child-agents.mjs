// Unit tests for extensions/child-agents (the parts that run outside Pi).
//   node --experimental-strip-types tests/child-agents.mjs
import assert from "node:assert/strict";
import fs from "node:fs";
import os from "node:os";
import { syncBuiltinESMExports } from "node:module";
import path from "node:path";

const here = path.dirname(new URL(import.meta.url).pathname);
const mailbox = await import(path.join(here, "../extensions/child-agents/mailbox.ts"));
const options = await import(path.join(here, "../extensions/child-agents/options.ts"));
const wait = (ms) => new Promise((resolve) => setTimeout(resolve, ms));
const root = fs.mkdtempSync(path.join(os.tmpdir(), "child-agents-"));

// Ids are path components: no traversal, no separators.
assert.throws(() => mailbox.parentDir(root, "../x"));
assert.throws(() => mailbox.childDir(root, "s1", "a/b"));
assert.equal(mailbox.childDir(root, "01a2-x", "ab12"), path.join(root, "01a2-x", "ab12"));

// post + drain: oldest first, each removed once handled, no temporary files left behind.
{
	const inbox = path.join(root, "order");
	for (const text of ["one", "two", "three"]) mailbox.post(inbox, { kind: "prompt", text });
	const seen = [];
	assert.equal(mailbox.drain(inbox, (message) => seen.push(message.text)), 3);
	assert.deepEqual(seen, ["one", "two", "three"]);
	assert.deepEqual(fs.readdirSync(inbox), []);
	assert.equal(mailbox.drain(path.join(root, "missing"), () => {}), 0);
}

// A temporary (half-written) file is never read; it only counts once renamed into place.
{
	const inbox = path.join(root, "partial");
	fs.mkdirSync(inbox, { recursive: true });
	fs.writeFileSync(path.join(inbox, "000-x.json.123.tmp"), '{"kind":"pro');
	const seen = [];
	mailbox.drain(inbox, (message) => seen.push(message));
	assert.deepEqual(seen, []);
}

// watchInbox delivers what is already there, then new messages on directory events.
{
	const inbox = path.join(root, "watch");
	mailbox.post(inbox, { kind: "prompt", text: "early" });
	const seen = [];
	const stop = mailbox.watchInbox(inbox, (message) => seen.push(message.text), 60_000);
	assert.deepEqual(seen, ["early"]);
	mailbox.post(inbox, { kind: "follow_up", text: "later" });
	await wait(300);
	stop();
	assert.deepEqual(seen, ["early", "later"]);
}

// Without directory events (fs.watch unavailable), the periodic rescan still delivers.
{
	const inbox = path.join(root, "rescan");
	const seen = [];
	const realWatch = fs.watch;
	fs.watch = () => {
		throw new Error("no watcher");
	};
	syncBuiltinESMExports();
	const stop = mailbox.watchInbox(inbox, (message) => seen.push(message.text), 200);
	fs.watch = realWatch;
	syncBuiltinESMExports();
	mailbox.post(inbox, { kind: "prompt", text: "rescanned" });
	await wait(100);
	assert.deepEqual(seen, [], "not delivered before a rescan");
	await wait(400);
	stop();
	assert.deepEqual(seen, ["rescanned"]);
}

// Process liveness: this process lives; a nonsense pid does not.
assert.equal(mailbox.isProcessAlive(process.pid), true);
assert.equal(mailbox.isProcessAlive(undefined), false);
assert.equal(mailbox.isProcessAlive(2 ** 22 + 12345), false);

// Child tool arguments: default exclusions, grants, removals, replacement.
{
	const excludes = (args) => args[args.indexOf("--exclude-tools") + 1].split(",");
	const defaults = options.childToolArgs(undefined);
	assert.equal(defaults[0], "--exclude-tools");
	assert.deepEqual(excludes(defaults).sort(), [...options.DEFAULT_EXCLUDED_TOOLS].sort());

	const granted = options.childToolArgs(["+mcp__*", "+mcp", "-bash"]);
	assert.ok(!excludes(granted).includes("mcp__*") && !excludes(granted).includes("mcp"));
	assert.ok(excludes(granted).includes("bash") && excludes(granted).includes("pi_messenger"));
	assert.ok(!granted.includes("--tools"));

	const replaced = options.childToolArgs(["read", "grep", "pi_messenger"]);
	assert.deepEqual(replaced.slice(0, 2), ["--tools", "read,grep,pi_messenger,reply_to_parent"], "reply_to_parent survives an explicit selection");
	assert.deepEqual(options.childToolArgs(["read", "reply_to_parent"]).slice(0, 2), ["--tools", "read,reply_to_parent"]);
	assert.ok(!excludes(replaced).includes("pi_messenger"), "a named tool is not also excluded");
}

// Names: safe for Rex tabs and session names, with a fallback.
assert.equal(options.childName("Auth review: login/flow", "ab12"), "Auth-review-loginflow");
assert.equal(options.childName("", "ab12"), "agent-ab12");
assert.equal(options.childName(undefined, "ab12"), "agent-ab12");
assert.equal(options.childName("x".repeat(60), "ab12").length, 40);

fs.rmSync(root, { recursive: true, force: true });
console.log("child-agents: ok");
