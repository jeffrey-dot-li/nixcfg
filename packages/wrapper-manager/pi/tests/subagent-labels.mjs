// node tests/subagent-labels.mjs [managed-resources store path]
import assert from "node:assert/strict";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";

const root = process.argv[2] ? resolve(process.argv[2]) : dirname(dirname(fileURLToPath(import.meta.url)));
const mod = await import(pathToFileURL(join(root, "extensions", "subagent-labels.ts")).href);
const { missingLabel } = mod;

assert.match(missingLabel({ agent: "worker", task: "x" }), /a "label" next to its agent and task/, "single launch without label");
assert.match(missingLabel({ agent: "worker", task: "x", label: "  " }), /a "label" next to its agent and task/, "blank label");
assert.equal(missingLabel({ agent: "worker", task: "x", label: "fix login retry" }), undefined, "named single launch");
assert.equal(missingLabel({ agent: "worker", task: "x", label: "fix", async: true, options: { machine: "local" } }), undefined, "other options are fine");
const parallel = (...labels) => ({ workflow: "parallel", args: { tasks: labels.map((label) => ({ agent: "reviewer", task: "t", ...(label === undefined ? {} : { label }) })) } });
assert.equal(missingLabel(parallel("review auth", "review db")), undefined, "named parallel tasks");
assert.match(missingLabel(parallel("review auth", undefined, "")), /items 1, 2 \(0-based\)/, "lists every unnamed item");
assert.match(missingLabel(parallel(undefined)), /item 0 \(0-based\)/, "singular wording");
assert.match(missingLabel({ args: { agent: "worker", task: "x" } }), /a "label" next to its agent and task/, "launch nested in args");
assert.equal(missingLabel({ args: { agent: "worker", task: "x", label: "named" } }), undefined, "named launch nested in args");
assert.match(missingLabel({ args: { workflow: "parallel", args: { tasks: [{ agent: "a", task: "t" }] } } }), /item 0/, "parallel nested in args");
assert.equal(missingLabel({ args: { action: "status" } }), undefined, "management call nested in args");
for (const [what, input] of [
  ["management call", { action: "status", id: "r1" }],
  ["workflow script", { workflow: true }],
  ["script path", { workflow: "./flows/a.js" }],
  ["named workflow", { workflow: "review", args: { task: "Review the change" } }],
  ["not an object", null],
]) assert.equal(missingLabel(input), undefined, what);

const handlers = new Map();
mod.default({ on: (name, fn) => handlers.set(name, fn) });
const call = handlers.get("tool_call");
assert.deepEqual(Object.keys(await call({ toolName: "subagent", input: { agent: "w", task: "x" } })), ["block", "reason"], "blocks unnamed launch");
assert.equal(await call({ toolName: "subagent", input: { agent: "w", task: "x", label: "named" } }), undefined, "allows named launch");
assert.equal(await call({ toolName: "bash", input: { command: "ls" } }), undefined, "other tools untouched");
console.log("PASS: unnamed single and parallel launches refused with the missing items named; named launches, management calls, scripts and other tools untouched");
