import { createHash } from "node:crypto";
import { appendFileSync, mkdirSync } from "node:fs";
import { homedir } from "node:os";
import { dirname, join } from "node:path";
import type { ExtensionAPI } from "@earendil-works/pi-coding-agent";

/**
 * Prompt-cache watch: notify whenever a request cannot reuse the previous
 * request's cached prefix.
 *
 * - Local breaks (exact): each provider payload is compared with the previous
 *   one. The earlier conversation items must be an unchanged prefix of the new
 *   ones, and everything outside the items (system prompt, tools, model, ...)
 *   must be identical. Anything else names its cause.
 * - Provider misses (from usage): nothing changed locally, yet the response
 *   read far fewer cached tokens than the previous prompt had (expired entry,
 *   other replica). Only reported once this session has seen cache reads, so
 *   providers without caching stay quiet.
 *
 * Compaction resets the baseline silently: it is the one intended rewrite.
 * Events are appended to ~/.local/state/pi/cache-breaks.jsonl.
 */

/** Request fields that do not take part in the cached prefix. */
const VOLATILE = new Set([
	"stream", "stream_options", "max_tokens", "max_output_tokens", "max_completion_tokens",
	"include", "store", "metadata", "user", "temperature", "top_p", "service_tier",
	"parallel_tool_calls", "tool_choice", "text", "prompt_cache_retention", "prompt_cache_options",
]);
/** Fields of providers that continue a previous response and send only the new part. */
const CONTINUATION = ["previous_response_id", "thread_id", "conversation"];
/** Below this many prompt tokens providers do not cache at all. */
const MIN_CACHEABLE = 2048;

export interface Shape {
	items: string[]; // hash per conversation item, in order
	sizes: number[]; // serialized length per item (for token estimates)
	meta: Record<string, string>; // hash per non-item field
	tools: Map<string, string>; // tool name -> hash of its declaration
	first?: string; // hash of the first item (system/developer message)
}

const hash = (value: unknown) => createHash("sha1").update(JSON.stringify(value) ?? "").digest("base64");

/** Anthropic moves cache_control markers forward every request; they are not content. */
function stripCacheControl(value: unknown): unknown {
	if (Array.isArray(value)) return value.map(stripCacheControl);
	if (value && typeof value === "object") {
		const out: Record<string, unknown> = {};
		for (const [key, inner] of Object.entries(value)) if (key !== "cache_control") out[key] = stripCacheControl(inner);
		return out;
	}
	return value;
}

function toolName(tool: any): string {
	return String(tool?.name ?? tool?.function?.name ?? tool?.type ?? "?");
}

/** Reduce a provider payload (OpenAI Responses / Chat Completions, Anthropic, Google) to comparable hashes. */
export function shape(payload: any): Shape | undefined {
	if (!payload || typeof payload !== "object") return undefined;
	if (CONTINUATION.some((key) => payload[key])) return undefined;
	const itemsKey = ["input", "messages", "contents"].find((key) => Array.isArray(payload[key]));
	if (!itemsKey) return undefined;
	const items = (payload[itemsKey] as unknown[]).map(stripCacheControl);
	const serialized = items.map((item) => JSON.stringify(item) ?? "");
	const meta: Record<string, string> = {};
	const tools = new Map<string, string>();
	for (const [key, value] of Object.entries(payload)) {
		if (key === itemsKey || VOLATILE.has(key)) continue;
		if (key === "tools" && Array.isArray(value)) {
			for (const tool of value) tools.set(toolName(tool), hash(stripCacheControl(tool)));
		}
		meta[key] = hash(stripCacheControl(value));
	}
	const itemHashes = serialized.map((text) => createHash("sha1").update(text).digest("base64"));
	return { items: itemHashes, sizes: serialized.map((text) => text.length), meta, tools, first: itemHashes[0] };
}

export interface Break {
	causes: string[];
	/** Fraction of the previous request's serialized size that is no longer a valid prefix. */
	lostFraction: number;
	divergedAt?: number;
}

const LABELS: Record<string, string> = {
	tools: "tools changed",
	system: "system prompt changed",
	instructions: "system prompt changed",
	systemInstruction: "system prompt changed",
	model: "model changed",
	reasoning: "reasoning settings changed",
	thinking: "thinking settings changed",
	prompt_cache_key: "prompt cache key changed",
};

/** Compare two consecutive requests; undefined when the previous one is still a valid cached prefix. */
export function compare(prev: Shape, next: Shape): Break | undefined {
	const causes: string[] = [];
	for (const key of new Set([...Object.keys(prev.meta), ...Object.keys(next.meta)])) {
		if (prev.meta[key] === next.meta[key]) continue;
		if (key === "tools") {
			const added = [...next.tools.keys()].filter((name) => !prev.tools.has(name));
			const removed = [...prev.tools.keys()].filter((name) => !next.tools.has(name));
			const changed = [...next.tools.keys()].filter((name) => prev.tools.has(name) && prev.tools.get(name) !== next.tools.get(name));
			const order = !added.length && !removed.length && !changed.length;
			const parts = [...added.map((n) => `+${n}`), ...removed.map((n) => `-${n}`), ...changed.map((n) => `~${n}`)];
			causes.push(order ? "tools reordered" : `tools changed (${parts.join(", ")})`);
		} else causes.push(LABELS[key] ?? `${key} changed`);
	}
	let divergedAt: number | undefined;
	for (let i = 0; i < prev.items.length; i++) {
		if (next.items[i] !== prev.items[i]) {
			divergedAt = i;
			break;
		}
	}
	if (divergedAt !== undefined) {
		causes.push(divergedAt === 0 ? "first message rewritten (system prompt)" : `message ${divergedAt + 1} of ${prev.items.length} rewritten`);
	}
	if (!causes.length) return undefined;
	const total = prev.sizes.reduce((a, b) => a + b, 0) || 1;
	// A change outside the items invalidates everything; otherwise what follows the divergence.
	const metaBroken = causes.length > (divergedAt === undefined ? 0 : 1);
	const kept = metaBroken ? 0 : prev.sizes.slice(0, divergedAt).reduce((a, b) => a + b, 0);
	return { causes: [...new Set(causes)], lostFraction: 1 - kept / total, divergedAt };
}

const fmt = (n: number) => (n >= 10_000 ? `${Math.round(n / 1000)}k` : n >= 1000 ? `${(n / 1000).toFixed(1)}k` : String(Math.round(n)));

export default function cacheWatch(pi: ExtensionAPI) {
	const logFile = process.env.PI_CACHE_WATCH_LOG ?? join(process.env.XDG_STATE_HOME ?? join(homedir(), ".local", "state"), "pi", "cache-breaks.jsonl");
	let baseline: Shape | undefined;
	let promptTokens = 0; // previous request's prompt size (input + cache read + cache write)
	let lastResponseAt = 0;
	let sawCacheReads = false;
	let pending: Shape | undefined; // the latest payload, until its response ends
	let pendingReason: string | undefined; // why the next break is expected (tree navigation, model switch)

	function report(ctx: any, kind: "local" | "provider", text: string, extra: Record<string, unknown>) {
		try {
			ctx?.ui?.notify?.(`Prompt cache ${kind === "local" ? "break" : "miss"}: ${text}`, "warning");
		} catch {}
		try {
			mkdirSync(dirname(logFile), { recursive: true });
			const model = ctx?.model ? `${ctx.model.provider}/${ctx.model.id}` : undefined;
			appendFileSync(logFile, `${JSON.stringify({ ts: new Date().toISOString(), kind, text, model, sessionId: ctx?.sessionManager?.getSessionId?.(), cwd: ctx?.cwd, ...extra })}\n`);
		} catch {}
	}

	function reset() {
		baseline = undefined;
		promptTokens = 0;
		pending = undefined;
	}

	pi.on("session_start", async () => {
		reset();
		sawCacheReads = false;
		pendingReason = undefined;
	});
	// Compaction rewrites the conversation on purpose; start over without a report.
	pi.on("session_compact", async () => reset());
	pi.on("session_tree", async () => {
		pendingReason = "after /tree navigation";
	});
	pi.on("model_select", async (event: any) => {
		pendingReason = `model switched to ${event?.model?.id ?? "another model"}`;
	});

	// The latest payload is compared when its response ends: requests of the
	// conversation end in an assistant message, while side requests made by
	// extensions (a judge, a summary, a page question) or cache warming do not,
	// and are replaced by the next payload.
	pi.on("before_provider_request", (event: any) => {
		pending = shape(event?.payload);
	});

	pi.on("message_end", async (event: any, ctx: any) => {
		const message = event?.message;
		if (message?.role !== "assistant" || !message.usage) return;
		const current = pending;
		pending = undefined;
		if (message.stopReason === "error" || message.stopReason === "aborted") return;
		const usage = message.usage;
		const read = Number(usage.cacheRead ?? 0);
		const prompt = Number(usage.input ?? 0) + read + Number(usage.cacheWrite ?? 0);
		const found = current && baseline ? compare(baseline, current) : undefined;
		const numbers = promptTokens ? `read ${fmt(read)} of ~${fmt(promptTokens)} cached tokens` : `read ${fmt(read)} cached tokens`;
		if (found) {
			report(ctx, "local", `${found.causes.join("; ")}; ${numbers}${pendingReason ? ` [${pendingReason}]` : ""}`, {
				causes: found.causes,
				divergedAt: found.divergedAt,
				cacheRead: read,
				expected: promptTokens,
				reason: pendingReason,
			});
		} else if (read > 0) sawCacheReads = true;
		// Nothing changed locally, yet far less than the previous prompt came from the cache.
		if (!found && sawCacheReads && promptTokens >= MIN_CACHEABLE && read < promptTokens * 0.5 && prompt >= promptTokens) {
			const idle = lastResponseAt ? Math.round((Date.now() - lastResponseAt) / 60_000) : 0;
			report(ctx, "provider", `${numbers}${idle ? ` (idle ${idle} min; the cache entry probably expired)` : " (served without the cache)"}`, {
				cacheRead: read,
				expected: promptTokens,
				idleMinutes: idle,
			});
		}
		if (read > 0) sawCacheReads = true;
		if (found || current) pendingReason = undefined;
		if (current) baseline = current;
		if (prompt > 0) promptTokens = prompt;
		lastResponseAt = Date.now();
	});
}
