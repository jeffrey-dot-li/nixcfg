// node tests/rex-subagent-tabs.mjs [managed-resources store path]
import assert from "node:assert/strict";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";

const root = process.argv[2] ? resolve(process.argv[2]) : dirname(dirname(fileURLToPath(import.meta.url)));
const { addRexPlacement } = await import(pathToFileURL(join(root, "extensions", "rex-subagent-tabs.ts")).href);
const rex = { REX_BLOCK: "block:1" };
const run = (input, env = rex) => { const changed = addRexPlacement(input, env); return { changed, input }; };

assert.deepEqual(run({ agent: "worker", task: "x" }).input.options, { machine: "local" }, "single child in Rex");
assert.deepEqual(run({ agent: "worker", task: "x", options: { model: "m" } }).input.options, { model: "m", machine: "local" }, "keeps other options");
assert.deepEqual(run({ workflow: "parallel", args: { tasks: [] } }).input.options, { machine: "local" }, "built-in parallel");
assert.deepEqual(run({ action: "resume", id: "r1", message: "again" }).input.options, { machine: "local" }, "a resume in Rex reopens in a tab");
assert.equal(addRexPlacement({ action: "resume", id: "r1", message: "m", options: { machine: "gpu" } }, rex), false, "a resume naming a machine keeps it");
assert.equal(addRexPlacement({ action: "resume", id: "r1", message: "m" }, {}), false, "outside Rex a resume runs in the background");
const nested = { args: { agent: "worker", task: "x", label: "l" } };
assert.equal(addRexPlacement(nested, rex), true, "launch nested in args");
assert.deepEqual(nested.args.options, { machine: "local" }, "placement goes inside the nested request");
assert.equal(nested.options, undefined, "nothing added at the top level of a nested call");
assert.equal(addRexPlacement({ args: { action: "status" } }, rex), false, "management call nested in args");
for (const [what, input, env] of [
  ["outside Rex", { agent: "worker", task: "x" }, {}],
  ["explicit machine", { agent: "worker", task: "x", options: { machine: "gpu" } }, rex],
  ["management call", { action: "status", id: "r1" }, rex],
  ["scripted workflow", { workflow: true }, rex],
  ["workflow script path", { workflow: "./flows/a.js" }, rex],
  ["external CLI agent", { agent: "claude-code", task: "x" }, rex],
  ["pi is itself a Rex child", { agent: "worker", task: "x" }, { ...rex, PI_SUBAGENTS_HERDR_BRIDGE: "1" }],
  ["background runner child", { agent: "worker", task: "x" }, { ...rex, PI_SUBAGENT_CHILD: "1" }],
  ["opted out", { agent: "worker", task: "x" }, { ...rex, PI_REX_SUBAGENT_TABS: "0" }],
]) {
  const before = JSON.stringify(input);
  assert.equal(addRexPlacement(input, env), false, what);
  assert.equal(JSON.stringify(input), before, `${what}: input unchanged`);
}
console.log("PASS: machine local added in Rex for single and built-in workflow launches; skipped outside Rex, with an explicit machine, for management calls, scripts, external agents, subagents and opt-out");
