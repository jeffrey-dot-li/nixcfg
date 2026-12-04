/** Pure helpers for spawning children (unit-tested in tests/child-agents.mjs). */

export const DEFAULT_MODEL = "agent-control-plane/oss/deepseek-v4-1-flash-1017";
export const DEFAULT_THINKING = "high";
/** Tools a child does not get unless spawn grants them ("+name"). */
export const DEFAULT_EXCLUDED_TOOLS = [
	"pi_messenger", // no message board
	"mcp", // MCP adapter proxy; its servers connect lazily, so without tools they never start
	"mcp__*",
	"agent", // no grandchildren
	"ask_user_question", // ask the parent instead
	"subagent", // pi-subagents, while it is still installed
	"contact_supervisor",
];

/**
 * The CLI tool arguments for a child. `tools` entries with a sign adjust the
 * default exclusions ("+mcp__*" grants, "-bash" removes); plain names replace the
 * default selection (`--tools`; reply_to_parent is always added). Exclusions apply
 * either way unless granted.
 */
export function childToolArgs(tools: string[] | undefined): string[] {
	const excluded = new Set(DEFAULT_EXCLUDED_TOOLS);
	const allow: string[] = [];
	for (const entry of tools ?? []) {
		const trimmed = entry.trim();
		if (!trimmed) continue;
		if (trimmed.startsWith("+")) excluded.delete(trimmed.slice(1));
		else if (trimmed.startsWith("-")) excluded.add(trimmed.slice(1));
		else {
			allow.push(trimmed);
			excluded.delete(trimmed);
		}
	}
	// An explicit selection turns off every other tool, extension tools included; the child
	// still needs reply_to_parent, its only way to report back.
	if (allow.length && !allow.includes("reply_to_parent")) allow.push("reply_to_parent");
	return [...(allow.length ? ["--tools", allow.join(",")] : []), ...(excluded.size ? ["--exclude-tools", [...excluded].join(",")] : [])];
}

export function childName(requested: string | undefined, id: string): string {
	const cleaned = (requested ?? "").replace(/[^A-Za-z0-9._ -]/g, "").trim().replace(/\s+/g, "-").slice(0, 40);
	return cleaned || `agent-${id}`;
}
