import type { ExtensionAPI } from "@earendil-works/pi-coding-agent";

/** Results of calls at least this long get a duration footer; faster ones are untouched. */
const THRESHOLD_MS = 5_000;

export function formatDuration(ms: number): string {
	const s = ms / 1000;
	if (s < 60) return `${s.toFixed(1)}s`;
	const total = Math.round(s);
	if (total < 3600) return `${Math.floor(total / 60)}m${String(total % 60).padStart(2, "0")}s`;
	return `${Math.floor(total / 3600)}h${String(Math.floor((total % 3600) / 60)).padStart(2, "0")}m`;
}

type Part = { type: string; text?: string; [key: string]: unknown };

/** Content with `[7.2s]` on its own last line: appended to the last text part, or as a new one. */
export function withFooter(content: Part[], ms: number): Part[] {
	const footer = `[${formatDuration(ms)}]`;
	const parts = [...content];
	const last = parts[parts.length - 1];
	if (last?.type === "text" && typeof last.text === "string") {
		const sep = last.text === "" || last.text.endsWith("\n") ? "" : "\n";
		parts[parts.length - 1] = { ...last, text: `${last.text}${sep}${footer}` };
	} else parts.push({ type: "text", text: footer });
	return parts;
}

/**
 * Tell the model how long slow tool calls took, in the fewest tokens: results of
 * calls lasting THRESHOLD_MS or more end with a `[7.2s]` line; others are unchanged.
 *
 * Timing starts in this extension's `tool_call` handler, after earlier handlers
 * (such as a permission check) have run, and ends at `tool_result`. Calls made by
 * another tool (`parentToolCallId`) return to that tool, not the model, so they are
 * left alone. The footer becomes part of the stored result, so replays are
 * identical and the prompt cache is unaffected.
 */
export default function toolTiming(pi: ExtensionAPI) {
	const started = new Map<string, number>();

	pi.on("tool_call", async (event) => {
		if (!event.parentToolCallId) started.set(event.toolCallId, Date.now());
	});

	pi.on("tool_execution_end", async (event) => {
		started.delete(event.toolCallId);
	});

	pi.on("tool_result", async (event) => {
		const start = started.get(event.toolCallId);
		started.delete(event.toolCallId);
		if (start === undefined || event.parentToolCallId) return;
		const ms = Date.now() - start;
		if (ms < THRESHOLD_MS || !Array.isArray(event.content)) return;
		return {
			content: withFooter(event.content as Part[], ms),
			// Keep MCP-style structured content; replacing content alone would drop it.
			...(event.structuredContent === undefined ? {} : { structuredContent: event.structuredContent }),
		};
	});
}
