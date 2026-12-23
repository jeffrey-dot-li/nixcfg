// node --experimental-strip-types packages/wrapper-manager/pi/tests/library.mjs
import assert from "node:assert/strict";
import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { homedir, tmpdir } from "node:os";
import { join } from "node:path";
import library, { libraryRoot, skillDirectories } from "../extensions/library.ts";

const root = mkdtempSync(join(tmpdir(), "library-"));
try {
	assert.equal(libraryRoot({ PI_LIBRARY: "~/x" }), join(homedir(), "x"));
	assert.equal(libraryRoot({ XDG_CONFIG_HOME: "/c" }), "/c/library");

	const run = async () => {
		process.env.PI_LIBRARY = root;
		const on = {};
		library({ on: (name, handler) => (on[name] = handler) });
		await on.session_start();
		const event = { systemPrompt: "", systemPromptOptions: {} };
		await on.before_agent_start(event);
		return { paths: (await on.resources_discover()).skillPaths, section: event.systemPromptOptions.sections?.library };
	};
	assert.deepEqual(await run(), { paths: [], section: undefined }, "an empty library has no effect");
	assert.deepEqual(await skillDirectories(join(root, "missing")), []);

	for (const dir of ["skills", "a", "with#hash"]) mkdirSync(join(root, dir));
	writeFileSync(join(root, "INDEX.md"), "Read topics/x.md\n");
	writeFileSync(join(root, "skills.txt"), `# comment\n${join(root, "a")}  # mine\na\n\nwith#hash\n~/no/such/dir\n`);
	const { paths, section } = await run();
	assert.deepEqual(paths, ["skills", "a", "with#hash"].map((d) => join(root, d)));
	assert.match(section, /Read topics\/x\.md$/);
	console.log("library: ok");
} finally {
	rmSync(root, { recursive: true });
}
