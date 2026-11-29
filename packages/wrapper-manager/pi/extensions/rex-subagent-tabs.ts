import type { ExtensionAPI } from "@earendil-works/pi-coding-agent";

/** External CLI agents cannot run in Rex tabs (pi-subagents rejects them there). */
const EXTERNAL_AGENT = /^(claude-code|codex-exec|cursor-agent)(-writer)?$/;

// biome-ignore lint/suspicious/noExplicitAny: subagent tool input is pi-subagents' own schema.
export function addRexPlacement(input: any, env: NodeJS.ProcessEnv = process.env): boolean {
	if (!env.REX_BLOCK || env.PI_REX_SUBAGENT_TABS === "0") return false;
	if (env.PI_SUBAGENT_CHILD === "1" || env.PI_SUBAGENTS_HERDR_BRIDGE === "1") return false;
	if (!input || typeof input !== "object" || input.action) return false; // management calls
	// Single children and the built-in parallel/chain workflows; not scripted workflows.
	if (input.workflow === true || (typeof input.workflow === "string" && input.workflow.includes("/"))) return false;
	if (typeof input.agent === "string" && EXTERNAL_AGENT.test(input.agent)) return false;
	if (input.machine !== undefined || input.options?.machine !== undefined) return false;
	input.options = { ...(input.options && typeof input.options === "object" ? input.options : {}), machine: "local" };
	return true;
}

/**
 * Inside a Rex pane, open subagents as their own visible Pi tabs in this Rex session.
 *
 * pi-subagents does that only for launches with `machine: "local"`, which fails
 * outside Rex, so it cannot be a fixed agent override. Adding it to each subagent
 * call when it runs keeps the system prompt identical in every terminal: moving
 * a session between Rex and VS Code neither breaks subagents nor invalidates the
 * prompt cache. A call that names a machine keeps it; PI_REX_SUBAGENT_TABS=0
 * turns this off.
 */
export default function rexSubagentTabs(pi: ExtensionAPI) {
	pi.on("tool_call", async (event) => {
		if (event.toolName === "subagent") addRexPlacement(event.input);
	});
}
