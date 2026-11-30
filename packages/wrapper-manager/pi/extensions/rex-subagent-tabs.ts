import type { ExtensionAPI } from "@earendil-works/pi-coding-agent";

const LAUNCH_KEYS = ["action", "agent", "task", "workflow", "workflowScript", "tasks", "chain"];

/**
 * The subagent request a call carries. The tool declares only `args`, so models that drop
 * undeclared fields send the whole call nested: `subagent({args:{agent, task, ...}})`. A call
 * with no launch or action field of its own but such fields inside `args` is that shape; a
 * top-level `{workflow:"parallel", args:{tasks}}` is not, since it has its own `workflow`.
 */
// biome-ignore lint/suspicious/noExplicitAny: subagent tool input is pi-subagents' own schema.
export function subagentRequest(input: any): any {
	if (!input || typeof input !== "object") return input;
	const own = LAUNCH_KEYS.some((key) => input[key] !== undefined);
	const nested = input.args && typeof input.args === "object" && !Array.isArray(input.args) ? input.args : undefined;
	return !own && nested && LAUNCH_KEYS.some((key) => nested[key] !== undefined) ? nested : input;
}

/** External CLI agents cannot run in Rex tabs (pi-subagents rejects them there). */
const EXTERNAL_AGENT = /^(claude-code|codex-exec|cursor-agent)(-writer)?$/;

// biome-ignore lint/suspicious/noExplicitAny: subagent tool input is pi-subagents' own schema.
export function addRexPlacement(call: any, env: NodeJS.ProcessEnv = process.env): boolean {
	const input = subagentRequest(call);
	if (!env.REX_BLOCK || env.PI_REX_SUBAGENT_TABS === "0") return false;
	if (env.PI_SUBAGENT_CHILD === "1" || env.PI_SUBAGENTS_HERDR_BRIDGE === "1") return false;
	// Management calls are left alone, except resume: a child resumed in Rex reopens in a tab too.
	if (!input || typeof input !== "object" || (input.action && input.action !== "resume")) return false;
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
