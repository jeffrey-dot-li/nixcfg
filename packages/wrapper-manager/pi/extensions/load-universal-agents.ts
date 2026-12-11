import { readFile } from "node:fs/promises";
import type { ExtensionAPI } from "@earendil-works/pi-coding-agent";

/**
 * Load Nix-managed defaults without replacing Pi's machine-local AGENTS.md.
 * Resolve relative to this extension so the installed store package works from
 * any cwd, including VMs and sessions using a different PI_CODING_AGENT_DIR.
 */
export default function loadUniversalAgents(pi: ExtensionAPI) {
	const instructionsFile = new URL("../AGENTS.md", import.meta.url);
	let instructions: string | undefined;

	pi.on("session_start", async () => {
		instructions = (await readFile(instructionsFile, "utf8")).trim();
	});

	pi.on("before_agent_start", async (event) => {
		// Also support loading this extension before any session_start event.
		instructions ??= (await readFile(instructionsFile, "utf8")).trim();
		if (!instructions) return;

		const text = `Universal Pi defaults (Nix-managed). Machine-local and project instructions (AGENTS.md files) may specialize or override these defaults:\n\n${instructions}`;
		// A named prompt section rather than a returned systemPrompt: Pi diffs
		// sections and appends a patch for changed ones, so tool loads and prompt
		// changes keep the cached prefix. A returned systemPrompt replaces the whole
		// prompt on every run. (Pi before 1.8 has no systemPromptOptions.)
		const sections = event.systemPromptOptions && (event.systemPromptOptions.sections ??= {});
		if (sections) sections.universal_defaults = text;
		else return { systemPrompt: `${text}\n\n${event.systemPrompt}` };
	});
}
