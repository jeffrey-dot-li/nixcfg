// Regression test for pi-background-task-unique-temp.patch.
//
// Two writes of one task's meta.json in the same millisecond (terminate()'s
// markNotified and the completion notifier's) used the same temp file name and
// the second failed with EEXIST; from the notifier's timer that was an
// unhandled rejection, which ended Pi. Freeze the clock and write concurrently.
//
// Usage: node tests/background-task-temp.mjs <pi-background-task store path>
import assert from "node:assert/strict";
import { mkdtempSync, readdirSync, readFileSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { join, resolve } from "node:path";
import { pathToFileURL } from "node:url";

const pkg = process.argv[2];
if (!pkg) throw new Error("usage: node tests/background-task-temp.mjs <pi-background-task path>");
const { TaskStore } = await import(pathToFileURL(resolve(pkg, "dist/persistence.js")).href);

const temp = mkdtempSync(join(tmpdir(), "pi-bg-temp-test-"));
const realNow = Date.now;
try {
	const store = Object.create(TaskStore.prototype);
	const file = join(temp, "task", "meta.json");
	Date.now = () => 1_796_592_028_041; // every write in "the same millisecond"
	await Promise.all(Array.from({ length: 20 }, (_, index) => store.writeJson(file, { index })));
	Date.now = realNow;

	const written = JSON.parse(readFileSync(file, "utf8"));
	assert.ok(Number.isInteger(written.index), "one complete write won");
	assert.deepEqual(readdirSync(join(temp, "task")), ["meta.json"], "no temp files left behind");
	console.log("background-task-temp: ok");
} finally {
	Date.now = realNow;
	rmSync(temp, { recursive: true, force: true });
}
