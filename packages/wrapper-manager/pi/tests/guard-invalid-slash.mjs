// node --experimental-strip-types packages/wrapper-manager/pi/tests/guard-invalid-slash.mjs
import assert from "node:assert/strict";
import guard from "../extensions/guard-invalid-slash.ts";

let handler;
guard({ on: (_event, fn) => (handler = fn), getCommands: () => [{ name: "review" }, { name: "skill:rex" }] });

async function submit(text, source = "interactive") {
	let restored;
	const result = await handler({ text, source }, { ui: { setEditorText: (value) => (restored = value) } });
	return { action: result.action, restored };
}

for (const text of ["/review main", "/skill:rex", "/home/me/a.rs:12-15 why?", "/a/b", "hello /x", "/home/me/a b.md:3\nexplain"])
	assert.deepEqual(await submit(text), { action: "continue", restored: undefined }, text);
for (const text of ["/reveiw main", "/", "/tmpp"]) assert.deepEqual(await submit(text), { action: "handled", restored: text }, text);
assert.equal((await submit("/reveiw", "rpc")).action, "continue");
console.log("guard-invalid-slash: ok");
