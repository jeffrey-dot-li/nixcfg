import { readFile, stat } from "node:fs/promises";
import { homedir } from "node:os";
import { join, resolve } from "node:path";
import type { ExtensionAPI } from "@earendil-works/pi-coding-agent";

/**
 * Gives every session the user's library of project knowledge, whatever
 * directory it starts in. The library is a private directory of its own; this
 * public repository only knows how to read one. Without one, nothing happens.
 *
 *   ~/.local/share/library   made with `library init` (or set PI_LIBRARY)
 *     INDEX.md             short overview, added to the system prompt
 *     skills/              the library's own skills
 *     skills.txt           more skill directories, one per line: ~ is allowed,
 *                          # starts a comment, missing directories are skipped
 */
function expand(path: string): string {
	return path === "~" || path.startsWith("~/") ? join(homedir(), path.slice(1)) : path;
}

export function libraryRoot(env: NodeJS.ProcessEnv = process.env): string {
	return expand(env.PI_LIBRARY || join(env.XDG_DATA_HOME || join(homedir(), ".local", "share"), "library"));
}

async function readOptional(path: string): Promise<string> {
	try {
		return await readFile(path, "utf8");
	} catch (error) {
		const code = (error as NodeJS.ErrnoException).code;
		if (code === "ENOENT" || code === "ENOTDIR") return "";
		throw error;
	}
}

export async function skillDirectories(root: string): Promise<string[]> {
	const listed = (await readOptional(join(root, "skills.txt")))
		.split("\n")
		.map((line) => line.replace(/(^|\s)#.*$/, "").trim())
		.filter(Boolean)
		.map((line) => resolve(root, expand(line)));
	const found: string[] = [];
	for (const path of new Set([join(root, "skills"), ...listed])) {
		if (await stat(path).then((s) => s.isDirectory(), () => false)) found.push(path);
	}
	return found;
}

export default function library(pi: ExtensionAPI) {
	const root = libraryRoot();
	let index = "";

	// Read once per session: a prompt that changes midway loses the cached prefix.
	pi.on("session_start", async () => {
		index = (await readOptional(join(root, "INDEX.md"))).trim();
	});

	pi.on("resources_discover", async () => ({ skillPaths: await skillDirectories(root) }));

	pi.on("before_agent_start", (event) => {
		if (!index) return;
		const text = `Library of project knowledge, in ${root} (paths below are relative to it):\n\n${index}`;
		const sections = event.systemPromptOptions && (event.systemPromptOptions.sections ??= {});
		if (sections) sections.library = text;
		else return { systemPrompt: `${event.systemPrompt}\n\n${text}` };
	});
}
