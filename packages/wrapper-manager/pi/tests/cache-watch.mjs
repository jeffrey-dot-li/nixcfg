// node --experimental-strip-types tests/cache-watch.mjs
import assert from "node:assert/strict";
import { mkdtempSync, readFileSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join } from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";

const root = dirname(dirname(fileURLToPath(import.meta.url)));
const temp = mkdtempSync(join(tmpdir(), "pi-cache-watch-test-"));
process.env.PI_CACHE_WATCH_LOG = join(temp, "breaks.jsonl");
const mod = await import(pathToFileURL(join(root, "extensions", "cache-watch.ts")).href);
const { shape, compare } = mod;

try {
  // --- Comparison rules (OpenAI Responses shape) ---
  const tool = (name, description = `${name} tool`) => ({ type: "function", name, description, parameters: {} });
  const base = {
    model: "gpt-6-luna", stream: true, max_output_tokens: 1000, prompt_cache_key: "s1",
    tools: [tool("read"), tool("bash")],
    input: [{ role: "developer", content: "You are pi." }, { role: "user", content: "hi" }],
  };
  const extend = (payload, ...items) => ({ ...payload, input: [...payload.input, ...items] });
  const s0 = shape(base);
  assert.equal(compare(s0, shape(extend(base, { type: "function_call", name: "read" }))), undefined, "appended items keep the prefix");
  assert.equal(compare(s0, shape({ ...base, max_output_tokens: 5, stream: false })), undefined, "volatile fields ignored");

  const added = compare(s0, shape({ ...extend(base), tools: [...base.tools, tool("zebra_fact")] }));
  assert.deepEqual(added.causes, ["tools changed (+zebra_fact)"]);
  assert.equal(added.lostFraction, 1, "a tools change invalidates everything");
  const removed = compare(s0, shape({ ...base, tools: [base.tools[0]] }));
  assert.deepEqual(removed.causes, ["tools changed (-bash)"]);
  const described = compare(s0, shape({ ...base, tools: [tool("read", "new text"), tool("bash")] }));
  assert.deepEqual(described.causes, ["tools changed (~read)"]);
  assert.deepEqual(compare(s0, shape({ ...base, tools: [...base.tools].reverse() })).causes, ["tools reordered"]);

  const system = compare(s0, shape({ ...base, input: [{ role: "developer", content: "You are pi!" }, base.input[1]] }));
  assert.deepEqual(system.causes, ["first message rewritten (system prompt)"]);
  assert.equal(system.divergedAt, 0);
  const rewritten = compare(s0, shape({ ...base, input: [base.input[0], { role: "user", content: "edited" }] }));
  assert.deepEqual(rewritten.causes, ["message 2 of 2 rewritten"]);
  assert.ok(rewritten.lostFraction > 0 && rewritten.lostFraction < 1);
  assert.deepEqual(compare(s0, shape({ ...base, model: "gpt-6-sol" })).causes, ["model changed"]);
  assert.equal(shape({ ...base, previous_response_id: "resp_1" }), undefined, "continuation requests are not compared");

  // Anthropic: cache_control markers move to the newest message every request.
  const anth = (messages) => ({
    model: "claude", system: [{ type: "text", text: "You are pi.", cache_control: { type: "ephemeral" } }],
    tools: [{ name: "read", input_schema: {}, cache_control: { type: "ephemeral" } }], messages,
  });
  const m1 = { role: "user", content: [{ type: "text", text: "hi", cache_control: { type: "ephemeral" } }] };
  const m1plain = { role: "user", content: [{ type: "text", text: "hi" }] };
  const m2 = { role: "assistant", content: [{ type: "text", text: "hello", cache_control: { type: "ephemeral" } }] };
  assert.equal(compare(shape(anth([m1])), shape(anth([m1plain, m2]))), undefined, "moved cache_control is not a break");
  assert.deepEqual(compare(shape(anth([m1])), shape({ ...anth([m1]), system: "other" })).causes, ["system prompt changed"]);

  // --- The extension over a session ---
  const handlers = new Map();
  mod.default({ on: (name, fn) => handlers.set(name, fn) });
  const notes = [];
  const ctx = { ui: { notify: (text, level) => notes.push({ text, level }) }, model: { provider: "p", id: "m" }, cwd: temp, sessionManager: { getSessionId: () => "sess" } };
  const send = async (payload, usage, stopReason = "stop") => {
    handlers.get("before_provider_request")({ payload }, ctx);
    if (usage) await handlers.get("message_end")({ message: { role: "assistant", stopReason, usage } }, ctx);
  };
  const usage = (input, cacheRead, cacheWrite) => ({ input, cacheRead, cacheWrite, output: 10 });
  await handlers.get("session_start")({}, ctx);
  let p = base;
  await send(p, usage(2, 0, 10_000));
  p = extend(p, { type: "function_call", name: "read" }, { type: "function_call_output", output: "x" });
  await send(p, usage(2, 10_000, 100));
  assert.equal(notes.length, 0, "a normal turn is quiet");

  p = { ...extend(p, { type: "function_call", name: "web_enable" }), tools: [...p.tools, tool("web_search")] };
  await send(p, usage(2, 0, 10_200));
  assert.equal(notes.length, 1);
  assert.match(notes[0].text, /^Prompt cache break: tools changed \(\+web_search\); read 0 of ~10k cached tokens$/);
  assert.equal(notes[0].level, "warning");

  // A side request (judge) has no assistant message in the session: ignored.
  handlers.get("before_provider_request")({ payload: { model: "judge", input: [{ role: "system", content: "Judge." }] } }, ctx);
  p = extend(p, { type: "message", role: "assistant" });
  await send(p, usage(2, 10_200, 50));
  assert.equal(notes.length, 1, "side requests do not count");

  // Errors do not move the baseline.
  await send({ ...p, model: "broken" }, usage(0, 0, 0), "error");
  assert.equal(notes.length, 1);

  // Compaction rewrites the conversation silently.
  await handlers.get("session_compact")({}, ctx);
  p = { ...base, input: [{ role: "developer", content: "You are pi." }, { role: "user", content: "summary" }] };
  await send(p, usage(2, 0, 3000));
  assert.equal(notes.length, 1, "no report after /compact");

  // Provider-side miss: nothing changed, but nothing came from the cache.
  p = extend(p, { type: "message", role: "user" });
  await send(p, usage(3100, 0, 0));
  assert.equal(notes.length, 2);
  assert.match(notes[1].text, /^Prompt cache miss: read 0 of ~3.0k cached tokens/);

  // An expected break is labelled with its reason.
  await handlers.get("model_select")({ model: { id: "gpt-6-sol" } }, ctx);
  await send({ ...extend(p), model: "gpt-6-sol" }, usage(3200, 0, 0));
  assert.match(notes[2].text, /model changed; .*\[model switched to gpt-6-sol\]$/);

  const log = readFileSync(process.env.PI_CACHE_WATCH_LOG, "utf8").trim().split("\n").map((line) => JSON.parse(line));
  assert.deepEqual(log.map((entry) => entry.kind), ["local", "provider", "local"]);
  assert.equal(log[0].sessionId, "sess");
  assert.deepEqual(log[0].causes, ["tools changed (+web_search)"]);
  console.log("cache-watch: ok");
} finally {
  rmSync(temp, { recursive: true, force: true });
}
