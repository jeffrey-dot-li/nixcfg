// Test for pi-background-task-branch-list.patch: a session lists only the tasks its
// branch refers to (plus its own), not every task of every earlier Pi in the project.
//
// Builds a project with 200 dead instances x 20 finished tasks, then checks that
// list("session") returns exactly the branch's tasks, quickly; that an old record
// without branch metadata is shown only when the branch names it; and that
// list("all") (/bg-tasks all) still sees the whole history.
//
// Usage: node tests/background-task-list.mjs <pi-background-task store path>
import assert from "node:assert/strict";
import { createHash } from "node:crypto";
import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join, resolve } from "node:path";
import { pathToFileURL } from "node:url";

const pkg = process.argv[2];
if (!pkg) throw new Error("usage: node tests/background-task-list.mjs <pi-background-task path>");

const state = mkdtempSync(join(tmpdir(), "pi-bg-list-test-"));
process.env.PI_BACKGROUND_TASK_STATE_DIR = state;
const { TaskRegistry } = await import(pathToFileURL(resolve(pkg, "dist/registry.js")).href);

const cwd = join(state, "project");
mkdirSync(cwd);
const projectId = createHash("sha256").update(resolve(cwd)).digest("hex").slice(0, 24);
const instancesRoot = join(state, "projects", projectId, "instances");
const sessionId = "session-under-test";
let counter = 0;

function writeTask(instanceId, { legacy = false } = {}) {
	const taskId = `bg_${(counter++).toString(16).padStart(32, "0")}`;
	const dir = join(instancesRoot, instanceId, taskId);
	mkdirSync(dir, { recursive: true });
	const createdAt = new Date(Date.UTC(2026, 10, 1) + counter * 1000).toISOString();
	writeFileSync(join(dir, "meta.json"), JSON.stringify({
		schemaVersion: 1,
		taskId,
		ownerInstanceId: instanceId,
		// Records from before branch metadata carry the session id instead.
		...(legacy ? { piSessionId: sessionId } : { visibilityScope: "session-tree" }),
		sessionName: `pi-${taskId}`,
		socketName: `pi-bg-${instanceId}`,
		name: `task ${counter}`,
		command: "true",
		cwd,
		status: "running",
		createdAt,
		startedAt: createdAt,
	}));
	writeFileSync(join(dir, "result.json"), JSON.stringify({ schemaVersion: 1, taskId, status: "succeeded", exitCode: 0, signal: null, startedAt: createdAt, endedAt: createdAt }));
	return taskId;
}

try {
	const all = [];
	for (let instance = 0; instance < 200; instance++) {
		for (let task = 0; task < 20; task++) all.push(writeTask(`run_dead_${instance}`));
	}
	const legacyNamed = writeTask("run_dead_legacy", { legacy: true });
	const legacyUnnamed = writeTask("run_dead_legacy", { legacy: true });
	const own = "run_current";
	const ownTask = writeTask(own);
	const branch = new Set([all[5], all[1999], all[3999], legacyNamed, ownTask]);

	const registry = new TaskRegistry(cwd, own, "/nonexistent/runner.js", sessionId, () => branch);
	const started = performance.now();
	const listed = await registry.list("session");
	const elapsed = performance.now() - started;

	assert.deepEqual(new Set(listed.map((task) => task.taskId)), branch, "exactly the tasks the branch refers to");
	assert.ok(!listed.some((task) => task.taskId === legacyUnnamed), "an old record the branch does not name is skipped");
	assert.ok(elapsed < 1000, `list("session") took ${elapsed.toFixed(0)} ms for a 4,003-task project`);
	assert.equal((await registry.get(all[1999])).status, "succeeded", "get() still finds a task in another instance");
	assert.equal((await registry.list("all")).length, all.length + 3, "list(\"all\") still sees the whole history");
	console.log(`background-task-list: ok (list("session") ${elapsed.toFixed(0)} ms)`);
} finally {
	rmSync(state, { recursive: true, force: true });
}
