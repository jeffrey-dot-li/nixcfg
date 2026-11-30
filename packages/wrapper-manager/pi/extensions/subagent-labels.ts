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

const hasLabel = (value: unknown) => typeof value === "string" && value.trim() !== "";

/**
 * Why a `subagent` call that starts children must be refused, or undefined when
 * every child it starts directly is named. Management calls (`action`) and
 * workflow scripts are not checked: a script names each child with its required
 * `runs.run` key (and an optional label), and refusing a child mid-script would
 * fail the workflow halfway through.
 */
// biome-ignore lint/suspicious/noExplicitAny: subagent tool input is pi-subagents' own schema.
export function missingLabel(call: any): string | undefined {
	const input = subagentRequest(call);
	if (!input || typeof input !== "object" || input.action) return undefined;
	if (input.workflow === "parallel") {
		const tasks = Array.isArray(input.args?.tasks) ? input.args.tasks : [];
		const unnamed = tasks.flatMap((task: unknown, index: number) => (hasLabel((task as { label?: unknown })?.label) ? [] : [index]));
		if (unnamed.length === 0) return undefined;
		return `Every args.tasks item needs a "label": 2-4 words naming that child, for example "review auth flow". Missing on item${unnamed.length > 1 ? "s" : ""} ${unnamed.join(", ")} (0-based). Add them and call again.`;
	}
	if (input.workflow !== undefined) return undefined;
	if (typeof input.agent === "string" && !hasLabel(input.label)) {
		return 'A subagent launch needs a "label" next to its agent and task: 2-4 words naming the child, for example "fix login retry". It names the child\'s session, status row and Rex tab. Add it and call again.';
	}
	return undefined;
}

/**
 * Subagents must be named. pi-subagents' optional `label` names a child's
 * session, status and Fleet rows, and (patched) its Rex tab; without one they
 * fall back to a task excerpt and `subagent-<run id>`. Refusing an unnamed
 * launch before anything starts costs one retry and never changes the prompt.
 */
export default function subagentLabels(pi: ExtensionAPI) {
	pi.on("tool_call", async (event) => {
		if (event.toolName !== "subagent") return;
		const reason = missingLabel(event.input);
		if (reason) return { block: true, reason };
	});
}
