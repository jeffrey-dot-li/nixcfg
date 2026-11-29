// node tests/tool-timing.mjs [managed-resources store path]
import assert from "node:assert/strict";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";

const root = process.argv[2] ? resolve(process.argv[2]) : dirname(dirname(fileURLToPath(import.meta.url)));
const mod = await import(pathToFileURL(join(root, "extensions", "tool-timing.ts")).href);
const { formatDuration, withFooter } = mod;

assert.equal(formatDuration(5_000), "5.0s");
assert.equal(formatDuration(7_240), "7.2s");
assert.equal(formatDuration(59_940), "59.9s");
assert.equal(formatDuration(134_000), "2m14s");
assert.equal(formatDuration(3_720_000), "1h02m");
assert.deepEqual(withFooter([{ type: "text", text: "hi\n" }], 7_200), [{ type: "text", text: "hi\n[7.2s]" }]);
assert.deepEqual(withFooter([{ type: "text", text: "hi" }], 7_200), [{ type: "text", text: "hi\n[7.2s]" }]);
assert.deepEqual(withFooter([{ type: "image", data: "x" }], 7_200).at(-1), { type: "text", text: "[7.2s]" });

// Event wiring, with a fake clock.
const handlers = new Map();
mod.default({ on: (name, fn) => handlers.set(name, fn) });
let now = 1_000_000;
const realNow = Date.now;
Date.now = () => now;
const call = async (id, ms, extra = {}) => {
  await handlers.get("tool_call")({ toolCallId: id, ...extra });
  now += ms;
  const result = await handlers.get("tool_result")({ toolCallId: id, content: [{ type: "text", text: "out" }], ...extra });
  await handlers.get("tool_execution_end")({ toolCallId: id });
  return result;
};
assert.equal(await call("fast", 4_999), undefined, "under 5s: untouched");
assert.deepEqual((await call("slow", 6_000)).content, [{ type: "text", text: "out\n[6.0s]" }], "slow call gets a footer");
assert.equal(await call("nested", 9_000, { parentToolCallId: "outer" }), undefined, "nested call: untouched");
await handlers.get("tool_call")({ toolCallId: "s" });
now += 8_000;
const structured = await handlers.get("tool_result")({ toolCallId: "s", content: [{ type: "text", text: "x" }], structuredContent: { a: 1 } });
assert.deepEqual(structured.structuredContent, { a: 1 }, "structured content kept");
assert.equal(await handlers.get("tool_result")({ toolCallId: "never-started", content: [] }), undefined, "unknown call: untouched");
Date.now = realNow;
console.log("PASS: duration format, footer placement, 5s threshold, nested and unknown calls untouched, structured content kept");
