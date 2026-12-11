import type { ExtensionAPI, ExtensionContext } from "@earendil-works/pi-coding-agent";
import { Type } from "typebox";
import { titleRexTab } from "./hosts.ts";
import {
	type ChildMeta,
	type ChildState,
	type ChildStatus,
	childDir,
	isProcessAlive,
	type ParentRecord,
	parentDir,
	post,
	readJson,
	type ToChild,
	type ToParent,
	watchInbox,
	writeJsonAtomic,
} from "./mailbox.ts";
import * as path from "node:path";

/** A parent whose process is gone this long (a real quit, not a reload) stops its children. */
export const PARENT_GONE_MS = 5 * 60_000;
const HEARTBEAT_MS = 5_000;
/** Start reading the inbox anyway if resources_discover has not fired by then. */
const START_FALLBACK_MS = 15_000;

const CHILD_NOTE = (name: string) => `## Running as a child agent

You are "${name}", a child agent started by a parent Pi session, which controls your lifecycle (it can message you, compact you, switch your model or stop you). Otherwise you are a normal session: the rules above apply as written.

- The parent sees nothing you write unless you send it with reply_to_parent. Ending your turn does not report anything; it just leaves you idle until the next message, background-task notice or reminder.
- Send interim updates with reply_to_parent({ message, final: false }) when they help the parent (a finding that changes the plan, a question you cannot resolve yourself). Keep them short.
- When the task is done, send the result with reply_to_parent({ message, final: true }): what you did, what you found, and anything left open. Make it self-contained; the parent has not seen your transcript.
- Ask the parent, not the user, when you need a decision. The user may also type in your tab; treat that as coming from the parent.`;

export function childAgent(pi: ExtensionAPI, env: NodeJS.ProcessEnv = process.env): void {
	const root = env.PI_AGENTS_DIR!;
	const parentSessionId = env.PI_AGENT_PARENT!;
	const childId = env.PI_AGENT_ID!;
	const dir = childDir(root, parentSessionId, childId);
	const parentInbox = path.join(parentDir(root, parentSessionId), "parent");
	const parentFile = path.join(parentDir(root, parentSessionId), "parent.json");
	const meta = readJson<ChildMeta>(path.join(dir, "meta.json"));
	const name = meta?.name ?? env.PI_AGENT_NAME ?? childId;

	let ctxRef: ExtensionContext | undefined;
	let state: ChildState = "starting";
	let lastReply: string | undefined;
	let lastReplyAt: string | undefined;
	let final = false;
	let stopWatching: (() => void) | undefined;
	let heartbeat: NodeJS.Timeout | undefined;
	let parentGoneSince: number | undefined;
	let titled = "";

	const writeStatus = () => {
		const ctx = ctxRef;
		const usage = ctx?.getContextUsage?.() as { tokens?: number | null; percent?: number | null; contextWindow?: number } | undefined;
		const percent = usage?.percent ?? (usage?.tokens && usage.contextWindow ? Math.round((usage.tokens / usage.contextWindow) * 100) : undefined);
		const model = ctx?.model ? `${ctx.model.provider}/${ctx.model.id}` : meta?.model;
		const status: ChildStatus = {
			id: childId,
			name,
			state,
			pid: process.pid,
			model,
			thinking: pi.getThinkingLevel?.(),
			contextTokens: usage?.tokens ?? undefined,
			contextPercent: percent ?? undefined,
			sessionFile: ctx?.sessionManager?.getSessionFile?.(),
			sessionId: ctx?.sessionManager?.getSessionId?.(),
			lastReply,
			lastReplyAt,
			final,
			updatedAt: new Date().toISOString(),
		};
		try {
			writeJsonAtomic(path.join(dir, "status.json"), status);
		} catch {
			// Next heartbeat retries.
		}
		const label = `${name} · ${final && state === "idle" ? "done" : state}`;
		if (label !== titled) {
			// The parent writes the tab's window id just after creating it, so read it fresh.
			const current = readJson<ChildMeta>(path.join(dir, "meta.json"));
			if (current?.host === "rex" && current.rexWindow) {
				titled = label;
				void titleRexTab(current.rexWindow, current.rexSession, label);
			}
		}
	};

	const setState = (next: ChildState) => {
		state = next;
		writeStatus();
	};

	const toParent = (message: ToParent) => post(parentInbox, message);

	const handle = (message: ToChild) => {
		const ctx = ctxRef;
		if (!ctx) return;
		switch (message.kind) {
			case "prompt":
			case "follow_up":
				if (ctx.isIdle()) pi.sendUserMessage(message.text);
				else pi.sendUserMessage(message.text, { deliverAs: "followUp" });
				break;
			case "steer":
				if (ctx.isIdle()) pi.sendUserMessage(message.text);
				else pi.sendUserMessage(message.text, { deliverAs: "steer" });
				break;
			case "compact":
				ctx.compact({ customInstructions: message.instructions });
				break;
			case "configure":
				void (async () => {
					if (message.model) {
						const [provider, ...rest] = message.model.split("/");
						const found = rest.length ? ctx.modelRegistry.find(provider!, rest.join("/")) : undefined;
						if (found) await pi.setModel(found);
					}
					if (message.thinking) pi.setThinkingLevel(message.thinking as never);
					writeStatus();
				})();
				break;
			case "stop":
				setState("stopping");
				ctx.shutdown();
				break;
		}
	};

	pi.registerTool({
		name: "reply_to_parent",
		label: "Reply to parent",
		description:
			"Send a message to the parent session that started you. It is the only way the parent sees your work. Use final: false for a short interim update or a question, final: true for the finished result (self-contained: what you did, found, and left open).",
		parameters: Type.Object({
			message: Type.String({ description: "Markdown text for the parent." }),
			final: Type.Optional(Type.Boolean({ description: "True when the task is done and this is the result. Default false." })),
		}),
		async execute(_id, params) {
			const isFinal = params.final === true;
			const ts = new Date().toISOString();
			toParent({ kind: "reply", childId, name, message: params.message, final: isFinal, ts });
			lastReply = params.message.replace(/\s+/g, " ").slice(0, 200);
			lastReplyAt = ts;
			final = final || isFinal;
			writeStatus();
			return {
				content: [{ type: "text", text: isFinal ? "Final result sent to the parent. You may end your turn; the parent will stop you or send more work." : "Update sent to the parent." }],
				details: { final: isFinal },
			};
		},
	});

	const note = meta?.instructions ? `${CHILD_NOTE(name)}\n\n### Instructions from the parent\n\n${meta.instructions}` : CHILD_NOTE(name);
	// A named section keeps the cached prefix (see load-universal-agents.ts).
	pi.on("before_agent_start", async (event: any) => {
		const sections = event.systemPromptOptions && (event.systemPromptOptions.sections ??= {});
		if (sections) sections.child_agent = note;
		else return { systemPrompt: `${event.systemPrompt}\n\n${note}` };
	});

	// Read the inbox (the task is waiting there) only once startup has finished:
	// resources_discover fires after every extension's session_start. A task sent
	// earlier reached the model before pi-ask-permission had loaded its config, so
	// the first tool calls were gated by its defaults (manual mode) and asked the user.
	const startReading = () => {
		stopWatching?.();
		stopWatching = watchInbox<ToChild>(path.join(dir, "inbox"), handle);
	};
	pi.on("resources_discover", async () => {
		startReading();
		return {};
	});

	pi.on("session_start", async (_event, ctx) => {
		ctxRef = ctx;
		setState(ctx.isIdle() ? "idle" : "busy");
		stopWatching?.();
		// Fallback if resources_discover never comes.
		const startTimer = setTimeout(startReading, START_FALLBACK_MS);
		stopWatching = () => clearTimeout(startTimer);
		if (heartbeat) clearInterval(heartbeat);
		heartbeat = setInterval(() => {
			// Stop when the parent's process has been gone a while and no parent came back.
			const parent = readJson<ParentRecord>(parentFile);
			const alive = parent ? isProcessAlive(parent.pid) && !parent.endedAt : false;
			if (alive) parentGoneSince = undefined;
			else parentGoneSince ??= Date.now();
			if (parentGoneSince !== undefined && Date.now() - parentGoneSince > PARENT_GONE_MS && state !== "stopping") {
				setState("stopping");
				ctxRef?.shutdown();
				return;
			}
			// agent_end can fire before Pi reports idle (queued continuations); settle it here.
			if (state === "busy" || state === "idle" || state === "starting") state = ctxRef?.isIdle() ? "idle" : "busy";
			writeStatus();
		}, HEARTBEAT_MS);
		heartbeat.unref?.();
	});

	pi.on("agent_start", async () => setState("busy"));
	pi.on("agent_end", async (_event, ctx) => {
		ctxRef = ctx;
		setState(ctx.isIdle() ? "idle" : "busy");
	});
	pi.on("turn_end", async (_event, ctx) => {
		ctxRef = ctx;
		writeStatus();
	});

	pi.on("session_shutdown", async (event) => {
		stopWatching?.();
		if (heartbeat) clearInterval(heartbeat);
		// /new or /resume typed in the child's tab replaces its session but keeps the process;
		// only a quit ends the child.
		if (event.reason !== "quit") return;
		state = "stopped";
		writeStatus();
		toParent({
			kind: "stopped",
			childId,
			name,
			ts: new Date().toISOString(),
			reason: "its session ended",
			sessionId: ctxRef?.sessionManager?.getSessionId?.(),
			sessionFile: ctxRef?.sessionManager?.getSessionFile?.(),
		});
	});
}
