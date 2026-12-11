// Node 24: node tests/universal-agents.mjs [managed-resources store path]
import assert from "node:assert/strict";
import { copyFileSync, mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";

const source = process.argv[2]
  ? resolve(process.argv[2])
  : dirname(dirname(fileURLToPath(import.meta.url)));
const temp = mkdtempSync(join(tmpdir(), "pi-universal-agents-test-"));
// The test itself may run inside Rex; start from outside it.
delete process.env.REX_BLOCK;
const cwd = process.cwd();
try {
  const extensionDir = join(temp, "package", "extensions");
  mkdirSync(extensionDir, { recursive: true });
  const modulePath = join(extensionDir, "load-universal-agents.mts");
  copyFileSync(join(source, "extensions", "load-universal-agents.ts"), modulePath);
  const rulesPath = join(temp, "package", "AGENTS.md");
  // The built package must ship the actual rules alongside its extension.
  assert.ok(readFileSync(join(source, "AGENTS.md"), "utf8").includes("Universal Pi defaults"));
  writeFileSync(rulesPath, "# Universal defaults\nKeep answers concise.\n");
  const machinePath = join(temp, "AGENTS.md");
  writeFileSync(machinePath, "# Machine rules\nUse VM-specific settings.\n");
  const machineBefore = readFileSync(machinePath, "utf8");
  process.chdir(temp); // Unrelated cwd with its own AGENTS.md.

  const { default: register } = await import(pathToFileURL(modulePath).href);
  function instance() {
    const events = new Map();
    register({ on: (name, callback) => events.set(name, callback) });
    return events;
  }
  const events = instance();
  const existing = "Pi core prompt\nMachine rules\nProject rules\nOther extension instructions";
  // Pi 1.8: the rules go in a named prompt section (Pi diffs sections and keeps
  // the cached prefix); nothing is returned, so the rest of the prompt is untouched.
  async function section(handlers) {
    const event = { systemPrompt: existing, systemPromptOptions: { sections: {} } };
    const result = await handlers.get("before_agent_start")(event);
    assert.equal(result, undefined, "no returned systemPrompt");
    assert.equal(event.systemPrompt, existing, "existing prompt untouched");
    return event.systemPromptOptions.sections.universal_defaults;
  }
  await events.get("session_start")({ reason: "startup" });
  const text = await section(events);
  assert.ok(text.startsWith("Universal Pi defaults"));
  assert.ok(text.includes("Keep answers concise."));
  assert.equal(readFileSync(machinePath, "utf8"), machineBefore, "machine-local file untouched");
  assert.equal(await section(events), text, "same section every run (no cumulative injection)");

  writeFileSync(rulesPath, "# Updated defaults\nUse the new rules.\n");
  assert.equal(await section(events), text, "cache rules until session startup/reload");
  await events.get("session_start")({ reason: "reload" });
  const refreshed = await section(events);
  assert.ok(refreshed.includes("Use the new rules."));
  assert.ok(!refreshed.includes("Keep answers concise."));

  process.env.REX_BLOCK = "block:test";
  const inRex = await section(events);
  delete process.env.REX_BLOCK;
  assert.equal(inRex, refreshed, "same prompt inside and outside Rex (prompt cache survives a terminal switch)");

  assert.equal(await section(instance()), refreshed, "fallback before startup");
  // Pi without systemPromptOptions: prepend to the returned prompt, as before.
  const legacy = await events.get("before_agent_start")({ systemPrompt: existing });
  assert.ok(legacy.systemPrompt.startsWith("Universal Pi defaults") && legacy.systemPrompt.endsWith(existing));
  writeFileSync(rulesPath, " \n ");
  await events.get("session_start")({ reason: "resume" });
  assert.equal(await section(events), undefined, "empty rules are a no-op");
  console.log("PASS: package-relative rules in a prompt section, legacy fallback, cache/reload, empty file, and untouched machine rules");
} finally {
  process.chdir(cwd);
  rmSync(temp, { recursive: true, force: true });
}
