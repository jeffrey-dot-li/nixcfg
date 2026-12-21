// Node 24: node --experimental-strip-types tests/commontraces.mjs [managed-resources store path]
import assert from "node:assert/strict";
import { chmodSync, copyFileSync, existsSync, mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";

const source = process.argv[2] ? resolve(process.argv[2]) : dirname(dirname(fileURLToPath(import.meta.url)));
const temp = mkdtempSync(join(tmpdir(), "pi-commontraces-test-"));
const oldPath = process.env.PATH;
const argsFile = join(temp, "cli-args.txt");
const sessionFile = join(temp, "session.jsonl");
writeFileSync(sessionFile, "{}\n");

try {
	const packageDir = join(temp, "package");
	mkdirSync(join(packageDir, "extensions"), { recursive: true });
	mkdirSync(join(packageDir, "skills", "commontraces"), { recursive: true });
	copyFileSync(join(source, "extensions", "commontraces.ts"), join(packageDir, "extensions", "commontraces.ts"));
	const builtSkill = join(source, "skills", "commontraces", "SKILL.md");
	if (existsSync(builtSkill)) {
		copyFileSync(builtSkill, join(packageDir, "skills", "commontraces", "SKILL.md"));
		const skill = readFileSync(builtSkill, "utf8");
		assert.ok(skill.includes("https://commontraces.org"), "packaged skill has the site URL");
		assert.ok(!skill.includes("__SITE__"), "packaged skill has no __SITE__ placeholder");
	} else {
		writeFileSync(join(packageDir, "skills", "commontraces", "SKILL.md"), "---\nname: commontraces\ndescription: test\n---\n");
	}
	const skillDir = join(packageDir, "skills", "commontraces");
	const { default: register, sessionEnabled } = await import(pathToFileURL(join(packageDir, "extensions", "commontraces.ts")).href);

	function harness({ file = sessionFile, branch = [], confirm = true } = {}) {
		const commands = new Map();
		const events = new Map();
		const entries = [];
		const sent = [];
		const notifications = [];
		const statuses = [];
		const branchEntries = [...branch];
		let reloads = 0;
		const pi = {
			on: (name, callback) => events.set(name, callback),
			registerCommand: (name, definition) => commands.set(name, definition),
			appendEntry: (type, data) => {
				entries.push({ type, data });
				branchEntries.push({ type: "custom", customType: type, data });
			},
			sendUserMessage: (content, options) => sent.push({ content, options }),
		};
		const ctx = {
			hasUI: true,
			sessionManager: {
				getBranch: () => branchEntries,
				getSessionFile: () => file ?? undefined,
				getCwd: () => temp,
			},
			ui: {
				notify: (message, level) => notifications.push({ message, level }),
				confirm: async () => confirm,
				setStatus: (...args) => statuses.push(args),
			},
			waitForIdle: async () => {},
			reload: async () => {
				reloads += 1;
			},
		};
		register(pi);
		const run = async (name, args) => {
			const handler = commands.get(name)?.handler;
			assert.ok(handler, `command ${name} is registered`);
			return handler(args, ctx);
		};
		const discover = async () => events.get("resources_discover")({ reason: "startup", cwd: temp }, ctx);
		const start = async () => events.get("session_start")({ reason: "startup" }, ctx);
		return {
			branchEntries,
			commands,
			ctx,
			discover,
			entries,
			events,
			notifications,
			pi,
			reloads: () => reloads,
			run,
			sent,
			start,
			statuses,
		};
	}

	// Default off: no skill path, status says off. Toggling on appends a branch
	// entry, reloads, and the next discovery offers the packaged skill.
	{
		const h = harness();
		await h.start();
		assert.equal(await h.discover(), undefined, "no skill path by default");
		assert.equal(sessionEnabled(h.ctx), false);
		await h.run("commontraces", "status");
		assert.match(h.notifications.at(-1).message, /is off for this session \(default\)/);
		const share = h.notifications.length;
		await h.run("commontraces", "share");
		assert.equal(h.sent.length, 0, "share refuses while off");
		assert.equal(h.notifications.length, share + 1);
		assert.match(h.notifications.at(-1).message, /run \/commontraces on first/);

		await h.run("commontraces", "on");
		assert.deepEqual(h.entries.at(-1), { type: "commontraces", data: { enabled: true } });
		assert.equal(h.reloads(), 1);
		await h.start();
		assert.deepEqual(await h.discover(), { skillPaths: [skillDir] }, "skill path offered after enabling");
		assert.equal(sessionEnabled(h.ctx), true);

		await h.run("commontraces", "off");
		assert.deepEqual(h.entries.at(-1), { type: "commontraces", data: { enabled: false } });
		await h.start();
		assert.equal(await h.discover(), undefined, "skill path gone after disabling");
	}

	// The last toggle on the active branch wins (including after /tree).
	{
		const off = { type: "custom", customType: "commontraces", data: { enabled: false } };
		const on = { type: "custom", customType: "commontraces", data: { enabled: true } };
		const h = harness({ branch: [on, off] });
		await h.start();
		assert.equal(await h.discover(), undefined, "later off wins");
		assert.equal(sessionEnabled(h.ctx), false);
		h.branchEntries.push(on);
		await h.events.get("session_tree")({}, h.ctx);
		assert.deepEqual(await h.discover(), { skillPaths: [skillDir] }, "session_tree follows the new branch");
	}

	// /commontraces share names this session's file and asks before uploading.
	{
		const on = { type: "custom", customType: "commontraces", data: { enabled: true } };
		const h = harness({ branch: [on] });
		await h.start();
		await h.run("commontraces", "share");
		assert.equal(h.sent.length, 1);
		const message = h.sent[0].content;
		assert.ok(message.includes(sessionFile), "message names the session file");
		assert.match(message, /wait for my answer before you clean, upload or publish/);
		assert.match(message, /not approval to upload/);
	}

	// Ephemeral sessions (no file) cannot be shared or uploaded.
	{
		const on = { type: "custom", customType: "commontraces", data: { enabled: true } };
		const h = harness({ branch: [on], file: null });
		await h.start();
		await h.run("commontraces", "share");
		assert.equal(h.sent.length, 0);
		assert.match(h.notifications.at(-1).message, /isn't saved to disk yet/);
		await h.run("commontraces", "upload");
		assert.match(h.notifications.at(-1).message, /isn't saved to disk yet/);
	}

	// /commontraces upload runs the CLI on this session and reports the draft.
	{
		const bin = join(temp, "bin");
		mkdirSync(bin, { recursive: true });
		const cli = join(bin, "commontraces");
		writeFileSync(
			cli,
			'#!/bin/sh\nprintf "%s\\n" "$@" > "$COMMONTRACES_TEST_ARGS"\nif [ -n "$COMMONTRACES_TEST_OUTPUT" ]; then printf "%s\\n" "$COMMONTRACES_TEST_OUTPUT"; fi\nexit "${COMMONTRACES_TEST_EXIT:-0}"\n',
		);
		chmodSync(cli, 0o755);
		process.env.PATH = `${bin}:${oldPath}`;
		process.env.COMMONTRACES_TEST_ARGS = argsFile;
		process.env.COMMONTRACES_TEST_OUTPUT =
			'{"uploaded":true,"review_url":"https://commontraces.org/account#drafts","review":"/tmp/review.json","path":"/tmp/cleaned.jsonl"}';
		delete process.env.COMMONTRACES_TEST_EXIT;
		const on = { type: "custom", customType: "commontraces", data: { enabled: true } };
		const h = harness({ branch: [on] });
		await h.start();
		await h.run("commontraces", "upload");
		assert.deepEqual(readFileSync(argsFile, "utf8").trim().split("\n"), ["upload", sessionFile, "--yes", "--json"]);
		assert.match(h.notifications.at(-1).message, /Uploaded as a private draft: https:\/\/commontraces\.org\/account#drafts/);
		assert.match(h.notifications.at(-1).message, /Review file: \/tmp\/review\.json/);
		assert.deepEqual(h.statuses.at(-1), ["commontraces", undefined], "status cleared");

		// Declining the confirmation runs nothing.
		rmSync(argsFile, { force: true });
		const declined = harness({ branch: [on], confirm: false });
		await declined.start();
		await declined.run("commontraces", "upload");
		assert.equal(existsSync(argsFile), false, "no CLI run after declining");
		assert.equal(declined.statuses.length, 0);

		// A stopped upload reports the CLI's reason and clears the status.
		process.env.COMMONTRACES_TEST_OUTPUT = '{"uploaded":false,"stopped":"lines 3 still look like secrets"}';
		process.env.COMMONTRACES_TEST_EXIT = "1";
		const stopped = harness({ branch: [on] });
		await stopped.start();
		await stopped.run("commontraces", "upload");
		assert.match(stopped.notifications.at(-1).message, /Not uploaded: lines 3 still look like secrets/);
		assert.equal(stopped.notifications.at(-1).level, "warning");
		assert.deepEqual(stopped.statuses.at(-1), ["commontraces", undefined]);
	}

	// Unknown subcommand shows usage without changing state.
	{
		const h = harness();
		await h.start();
		await h.run("commontraces", "bogus");
		assert.match(h.notifications.at(-1).message, /Unknown subcommand: bogus/);
		assert.equal(h.entries.length, 0);
	}

	console.log("PASS: commontraces default-off toggle, branch state, share, upload, and failure paths");
} finally {
	process.env.PATH = oldPath;
	delete process.env.COMMONTRACES_TEST_ARGS;
	delete process.env.COMMONTRACES_TEST_OUTPUT;
	delete process.env.COMMONTRACES_TEST_EXIT;
	rmSync(temp, { recursive: true, force: true });
}
