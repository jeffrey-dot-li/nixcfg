import { randomBytes } from "node:crypto";
import * as fs from "node:fs";
import * as path from "node:path";
import type { ExtensionAPI, ExtensionContext } from "@earendil-works/pi-coding-agent";
import { Type } from "typebox";
import { closeChildTerminal, focusChild, launchChild } from "./hosts.ts";
import {
	type ChildMeta,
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
import { childName, childToolArgs, DEFAULT_MODEL, DEFAULT_THINKING } from "./options.ts";
import { type ReplyDetails, renderAgentCall, renderAgentResult, renderReply } from "./render.ts";

const STOP_GRACE_MS = 20_000;
const FOOTER_MS = 5_000;
/** A child that has not written its status this long after launch never started as a child. */
const START_TIMEOUT_MS = 45_000;

/** When the child's current process was launched: its spawn, or its latest resume. */
const launchedAt = (meta: ChildMeta) => meta.resumedAt ?? meta.startedAt;

const resumeHint = (id: string) => `resume it with agent({ action: "resume", id: "${id}", message })`;

interface Child {
	meta: ChildMeta;
	status?: ChildStatus;
	live: boolean;
}

export function parentAgent(pi: ExtensionAPI, root: string): void {
	let ctxRef: ExtensionContext | undefined;
	let sessionId: string | undefined;
	let stopWatching: (() => void) | undefined;
	let footer: NodeJS.Timeout | undefined;
	/** Children this parent asked to stop: their "stopped" notice is expected. */
	const stopping = new Set<string>();
	/** Children already reported as failing to start. */
	const reportedNoStart = new Set<string>();

	const dirOf = () => parentDir(root, sessionId!);

	const children = (): Child[] => {
		if (!sessionId) return [];
		let entries: string[] = [];
		try {
			entries = fs.readdirSync(dirOf());
		} catch {
			return [];
		}
		const result: Child[] = [];
		for (const entry of entries) {
			const meta = readJson<ChildMeta>(path.join(dirOf(), entry, "meta.json"));
			if (!meta) continue;
			const status = readJson<ChildStatus>(path.join(dirOf(), entry, "status.json"));
			const live = status ? status.state !== "stopped" && isProcessAlive(status.pid) : Date.now() - Date.parse(launchedAt(meta)) < 60_000;
			result.push({ meta, status, live });
		}
		return result.sort((a, b) => a.meta.startedAt.localeCompare(b.meta.startedAt));
	};

	const find = (idOrName: string | undefined): Child | undefined => {
		if (!idOrName) return undefined;
		const all = children();
		return all.find((child) => child.meta.id === idOrName) ?? all.filter((child) => child.meta.name === idOrName).at(-1);
	};

	const send = (child: Child, message: ToChild) => post(path.join(childDir(root, sessionId!, child.meta.id), "inbox"), message);

	/** Wake the parent about a child that launched but never came up as a child. */
	const checkStarts = () => {
		for (const child of children()) {
			const { meta, status } = child;
			if (status || reportedNoStart.has(meta.id) || stopping.has(meta.id)) continue;
			const age = Date.now() - Date.parse(launchedAt(meta));
			if (age < START_TIMEOUT_MS || age > 10 * START_TIMEOUT_MS) continue;
			reportedNoStart.add(meta.id);
			const where = meta.host === "rex" ? "its Rex tab" : `tmux session ${meta.tmuxSession}`;
			pi.sendMessage(
				{
					customType: "agent_stopped",
					content: `Child agent ${meta.name} (id ${meta.id}) did not start as a child within ${START_TIMEOUT_MS / 1000}s: it has not read its task. Check ${where}; stop it with agent({ action: "stop", id: "${meta.id}" }) and do the work another way if it does not recover.`,
					display: true,
					details: { childId: meta.id, name: meta.name },
				},
				{ triggerTurn: true, deliverAs: "steer" },
			);
		}
	};

	const updateFooter = () => {
		const ctx = ctxRef;
		if (!ctx?.hasUI) return;
		const live = children().filter((child) => child.live);
		if (!live.length) {
			ctx.ui.setStatus("child-agents", undefined);
			return;
		}
		const busy = live.filter((child) => child.status?.state === "busy" || child.status?.state === "starting").length;
		const done = live.filter((child) => child.status?.final && child.status.state === "idle").length;
		const idle = live.length - busy - done;
		const parts = [`agents ${live.length}`, busy && `${busy} busy`, idle && `${idle} idle`, done && `${done} done`].filter(Boolean);
		ctx.ui.setStatus("child-agents", parts.join(" · "));
	};

	const writeParentRecord = (endedAt?: string) => {
		if (!sessionId || !ctxRef) return;
		const record: ParentRecord = { sessionId, pid: process.pid, cwd: ctxRef.cwd, updatedAt: new Date().toISOString(), ...(endedAt ? { endedAt } : {}) };
		writeJsonAtomic(path.join(dirOf(), "parent.json"), record);
	};

	const deliver = (message: ToParent) => {
		if (message.kind === "reply") {
			const details: ReplyDetails = { childId: message.childId, name: message.name, message: message.message, final: message.final, ts: message.ts };
			const header = `**${message.final ? "Final result" : "Update"} from child agent ${message.name}** (id ${message.childId}; message it with agent({ action: "send", id: "${message.childId}", message }), stop it with agent({ action: "stop", id: "${message.childId}" }))`;
			pi.sendMessage({ customType: "agent_reply", content: `${header}\n\n${message.message}`, display: true, details }, { triggerTurn: true, deliverAs: "steer" });
		} else if (message.kind === "stopped") {
			const child = find(message.childId);
			// A child that already sent its final result, or that this parent stopped, needs no wake-up.
			const expected = stopping.has(message.childId) || Boolean(child?.status?.final);
			pi.sendMessage(
				{
					customType: "agent_stopped",
					content: `Child agent ${message.name} (id ${message.childId}) stopped: ${message.reason}.${message.sessionId ? ` Its session ${message.sessionId} is kept; ${resumeHint(message.childId)}.` : ""}`,
					display: true,
					details: message,
				},
				{ triggerTurn: !expected, deliverAs: "steer" },
			);
		}
		updateFooter();
	};

	const listText = (only?: Child): string => {
		const all = only ? [only] : children();
		if (!all.length) return "No child agents.";
		return all
			.map(({ meta, status, live }) => {
				const sessionFile = status?.sessionFile ?? meta.sessionFile;
				const state = live ? (status?.final && status.state === "idle" ? "done (final result sent)" : (status?.state ?? "starting")) : sessionFile ? "stopped (resumable)" : "stopped";
				const context = status?.contextTokens ? `, context ${Math.round(status.contextTokens / 1000)}k${status.contextPercent ? ` (${status.contextPercent}%)` : ""}` : "";
				const where = meta.host === "rex" ? "Rex tab" : `tmux ${meta.tmuxSession}`;
				const reply = status?.lastReply ? `\n  last reply: ${status.lastReply}` : "";
				const session = status?.sessionId ?? meta.sessionId;
				return `- ${meta.name} (id ${meta.id}): ${state}; ${status?.model ?? meta.model} ${status?.thinking ?? meta.thinking}${context}; ${where}; started ${meta.startedAt}${meta.resumedAt ? `, resumed ${meta.resumedAt}` : ""}${session ? `; session ${session}` : ""}${reply}`;
			})
			.join("\n");
	};

	const launch = (meta: ChildMeta, sessionArgs: string[]) =>
		launchChild({
			childId: meta.id,
			name: meta.name,
			cwd: meta.cwd,
			piArgs: [...sessionArgs, "--name", meta.name, "--model", meta.model, "--thinking", meta.thinking, ...(meta.toolArgs ?? childToolArgs(undefined))],
			env: { PI_AGENTS_DIR: root, PI_AGENT_PARENT: sessionId!, PI_AGENT_ID: meta.id, PI_AGENT_NAME: meta.name },
			rexSessionLabel: `agents: ${path.basename(ctxRef?.cwd ?? meta.cwd)}`,
		});

	/** Relaunch a stopped child on its saved session: same id, name, mailbox and tools. */
	const resumeChild = async (child: Child, message: string | undefined) => {
		const { meta, status } = child;
		const sessionFile = status?.sessionFile ?? meta.sessionFile;
		if (!sessionFile || !fs.existsSync(sessionFile)) throw new Error(`${meta.name} has no saved session to resume.`);
		const dir = childDir(root, sessionId!, meta.id);
		stopping.delete(meta.id);
		reportedNoStart.delete(meta.id);
		const resumed: ChildMeta = {
			...meta,
			model: status?.model ?? meta.model,
			thinking: status?.thinking ?? meta.thinking,
			sessionFile,
			sessionId: status?.sessionId ?? meta.sessionId,
			resumedAt: new Date().toISOString(),
			host: "tmux",
		};
		delete resumed.rexSession;
		delete resumed.rexWindow;
		delete resumed.tmuxSession;
		writeJsonAtomic(path.join(dir, "meta.json"), resumed);
		// The old status describes the stopped process; the relaunched one writes its own.
		fs.rmSync(path.join(dir, "status.json"), { force: true });
		if (message?.trim()) post(path.join(dir, "inbox"), { kind: "follow_up", text: message } satisfies ToChild);
		writeParentRecord();
		const launched = await launch(resumed, ["--session", sessionFile]);
		Object.assign(resumed, launched);
		writeJsonAtomic(path.join(dir, "meta.json"), resumed);
		updateFooter();
		return { resumed, launched };
	};

	const stopChild = async (child: Child) => {
		stopping.add(child.meta.id);
		send(child, { kind: "stop" });
		const deadline = Date.now() + STOP_GRACE_MS;
		while (Date.now() < deadline) {
			await new Promise((resolve) => setTimeout(resolve, 500));
			const status = readJson<ChildStatus>(path.join(childDir(root, sessionId!, child.meta.id), "status.json"));
			if (!status || status.state === "stopped" || !isProcessAlive(status.pid)) break;
		}
		await closeChildTerminal(child.meta);
	};

	pi.registerTool({
		name: "agent",
		label: "Child agent",
		description: `Start and control child agents: ordinary Pi sessions that work in parallel (in a Rex tab, or headless) and report back with reply_to_parent. A child starts on ${DEFAULT_MODEL} (thinking ${DEFAULT_THINKING}) with the normal tools minus the message board, MCP, nested agents and ask_user_question.

Actions:
- spawn: task (required), name, model ("provider/id"), thinking, tools (usually omit; ["+mcp__*"] grants, ["-bash"] removes, plain names replace the whole default set), cwd, instructions (appended to the child's system prompt). Returns its id.
- send: id, message, mode ("steer" default: delivered at the child's next tool boundary; or "follow_up": after its current run). An idle child starts a turn.
- list: optional id. State, model, context, last reply.
- compact: id, optional instructions.
- configure: id, model and/or thinking.
- stop: id. Ends the child and closes its tab; its session is kept.
- resume: id, optional message. Relaunches a stopped child on its saved session (same id, name, model and tools), so it continues where it left off; message is delivered once it has started.`,
		promptSnippet: "Start child agents for parallel or delegated work; they report back with reply_to_parent",
		promptGuidelines: [
			"Use agent spawn for work that can run in parallel or that you want kept out of your context. Give the child a self-contained task: it has not seen this conversation.",
			"After spawning, continue independent work or end your turn. A child's replies (interim updates and its final result) arrive as messages that wake you; do not poll with agent list or sleep to wait.",
			"Stop a child (agent stop) once its final result is in and you have no follow-up for it; a finished child otherwise stays idle.",
			"Omit tools when spawning unless the task needs a change: the default set already has read, bash, edit, write, codemode, background tasks (task_*), web search and todo. To adjust it, use +name or -name entries; a list of plain names replaces the whole set and silently drops everything not named, such as background tasks.",
		],
		parameters: Type.Object({
			action: Type.Union([Type.Literal("spawn"), Type.Literal("send"), Type.Literal("list"), Type.Literal("compact"), Type.Literal("configure"), Type.Literal("stop"), Type.Literal("resume")]),
			task: Type.Optional(Type.String()),
			name: Type.Optional(Type.String()),
			model: Type.Optional(Type.String()),
			thinking: Type.Optional(Type.String()),
			tools: Type.Optional(
				Type.Array(Type.String(), {
					description:
						'Usually omit: the default set (read, bash, edit, write, codemode, task_* background tools, web search, todo) suits most tasks. Adjust with "+name" (grant, e.g. "+mcp__*") or "-name" (remove). Plain names replace the whole set and drop everything else, background tasks included; use them only when the child must be restricted.',
				}),
			),
			cwd: Type.Optional(Type.String()),
			instructions: Type.Optional(Type.String()),
			id: Type.Optional(Type.String({ description: "Child id (or name)" })),
			message: Type.Optional(Type.String()),
			mode: Type.Optional(Type.Union([Type.Literal("follow_up"), Type.Literal("steer")])),
		}),
		renderCall(args, theme, context) {
			return renderAgentCall(args as Record<string, unknown>, theme, Boolean(context?.expanded));
		},
		renderResult(result, options, theme, context) {
			return renderAgentResult(result, options, theme, Boolean(context?.isError));
		},
		async execute(_toolCallId, params, _signal, _onUpdate, ctx) {
			ctxRef = ctx;
			sessionId ??= ctx.sessionManager.getSessionId();
			const ok = (text: string, details: object = {}) => ({ content: [{ type: "text" as const, text }], details });
			const target = () => {
				const child = find(params.id);
				if (!child) throw new Error(`No child agent "${params.id ?? ""}". agent({ action: "list" }) shows them.`);
				return child;
			};
			switch (params.action) {
				case "spawn": {
					if (!params.task?.trim()) throw new Error("spawn needs a task");
					const model = params.model ?? DEFAULT_MODEL;
					const [provider, ...rest] = model.split("/");
					if (!rest.length || !ctx.modelRegistry.find(provider!, rest.join("/"))) throw new Error(`Unknown model "${model}"; use "provider/id".`);
					const thinking = params.thinking ?? DEFAULT_THINKING;
					const id = randomBytes(4).toString("hex");
					const name = childName(params.name, id);
					const cwd = params.cwd ? path.resolve(ctx.cwd, params.cwd) : ctx.cwd;
					const dir = childDir(root, sessionId, id);
					writeParentRecord();
					const meta: ChildMeta = {
						id,
						name,
						parentSessionId: sessionId,
						cwd,
						model,
						thinking,
						task: params.task,
						host: "tmux",
						startedAt: new Date().toISOString(),
						toolArgs: childToolArgs(params.tools),
						...(params.instructions ? { instructions: params.instructions } : {}),
					};
					writeJsonAtomic(path.join(dir, "meta.json"), meta);
					// The task waits in the inbox; the child reads it once it has started.
					post(path.join(dir, "inbox"), { kind: "prompt", text: params.task } satisfies ToChild);
					const launched = await launch(meta, []);
					Object.assign(meta, launched);
					writeJsonAtomic(path.join(dir, "meta.json"), meta);
					updateFooter();
					const where = launched.host === "rex" ? "a Rex tab" : `headless tmux session ${launched.tmuxSession} (tmux attach -t ${launched.tmuxSession})`;
					return ok(`Started child agent ${name} (id ${id}) in ${where}, on ${model} (thinking ${thinking}). It reports with reply_to_parent; continue other work or end your turn.`, { id, name, ...launched });
				}
				case "send": {
					const child = target();
					if (!params.message?.trim()) throw new Error("send needs a message");
					if (!child.live) throw new Error(`${child.meta.name} has stopped; ${resumeHint(child.meta.id)}.`);
					send(child, { kind: params.mode === "follow_up" ? "follow_up" : "steer", text: params.message });
					return ok(`Sent to ${child.meta.name}.`);
				}
				case "list":
					return ok(listText(params.id ? target() : undefined));
				case "compact": {
					const child = target();
					send(child, { kind: "compact", instructions: params.instructions });
					return ok(`Asked ${child.meta.name} to compact.`);
				}
				case "configure": {
					const child = target();
					if (!params.model && !params.thinking) throw new Error("configure needs model and/or thinking");
					send(child, { kind: "configure", model: params.model, thinking: params.thinking });
					return ok(`Asked ${child.meta.name} to switch${params.model ? ` to ${params.model}` : ""}${params.thinking ? ` (thinking ${params.thinking})` : ""}.`);
				}
				case "stop": {
					const child = target();
					await stopChild(child);
					updateFooter();
					const after = readJson<ChildStatus>(path.join(childDir(root, sessionId, child.meta.id), "status.json"));
					const session = after?.sessionId ?? child.status?.sessionId;
					return ok(`Stopped ${child.meta.name} (id ${child.meta.id}).${session ? ` Its session ${session} is kept; ${resumeHint(child.meta.id)}.` : ""}`, { id: child.meta.id, sessionId: session });
				}
				case "resume": {
					const child = target();
					if (child.live) throw new Error(`${child.meta.name} is still running; message it with agent({ action: "send", id: "${child.meta.id}", message }).`);
					const { resumed, launched } = await resumeChild(child, params.message);
					const where = launched.host === "rex" ? "a Rex tab" : `headless tmux session ${launched.tmuxSession} (tmux attach -t ${launched.tmuxSession})`;
					return ok(
						`Resumed child agent ${resumed.name} (id ${resumed.id}) on its session ${resumed.sessionId ?? resumed.sessionFile} in ${where}.${params.message?.trim() ? " Your message is delivered once it has started." : " It is idle until you message it."}`,
						{ id: resumed.id, name: resumed.name, sessionId: resumed.sessionId, ...launched },
					);
				}
			}
		},
	});

	pi.registerMessageRenderer<ReplyDetails>("agent_reply", (message, _options, theme) => (message.details ? renderReply(message.details, theme) : undefined));

	pi.registerCommand("agents", {
		description: "List this session's child agents; show, message, compact, stop or resume one",
		handler: async (_args, ctx) => {
			ctxRef = ctx;
			sessionId ??= ctx.sessionManager.getSessionId();
			const all = children();
			if (!all.length) {
				ctx.ui.notify("No child agents in this session", "info");
				return;
			}
			const labels = listText().split("\n- ").map((line, index) => `${index + 1}. ${line.replace(/^- /, "").split("\n")[0]}`);
			const picked = await ctx.ui.select("Child agents", labels);
			if (picked === undefined) return;
			const child = all[labels.indexOf(picked)];
			if (!child) return;
			const actions = child.live
				? [child.meta.host === "rex" ? "Show tab" : `Headless: tmux attach -t ${child.meta.tmuxSession}`, "Send message", "Compact", "Stop"]
				: ["Resume", "Resume with a message"];
			const action = await ctx.ui.select(child.meta.name, actions);
			if (action === "Resume" || action === "Resume with a message") {
				const text = action === "Resume" ? undefined : await ctx.ui.input(`Message to ${child.meta.name} once resumed`, "");
				try {
					const { resumed } = await resumeChild(child, text);
					ctx.ui.notify(`Resumed ${resumed.name}`, "info");
				} catch (error) {
					ctx.ui.notify(error instanceof Error ? error.message : String(error), "error");
				}
			} else if (action === "Show tab") {
				if (!(await focusChild(child.meta))) ctx.ui.notify("Could not focus its Rex tab", "warning");
			} else if (action === "Send message") {
				const text = await ctx.ui.input(`Message to ${child.meta.name}`, "");
				if (text?.trim()) send(child, { kind: "steer", text });
			} else if (action === "Compact") {
				send(child, { kind: "compact" });
			} else if (action === "Stop") {
				await stopChild(child);
				updateFooter();
			}
		},
	});

	pi.on("session_start", async (_event, ctx) => {
		ctxRef = ctx;
		sessionId = ctx.sessionManager.getSessionId();
		// Reattach: this session's children (if any) keep running across reloads and resumes.
		if (fs.existsSync(dirOf())) writeParentRecord();
		stopWatching?.();
		stopWatching = watchInbox<ToParent>(path.join(dirOf(), "parent"), deliver);
		if (footer) clearInterval(footer);
		footer = setInterval(() => {
			if (fs.existsSync(dirOf())) writeParentRecord();
			checkStarts();
			updateFooter();
		}, FOOTER_MS);
		footer.unref?.();
		updateFooter();
	});

	pi.on("session_shutdown", async () => {
		stopWatching?.();
		stopWatching = undefined;
		if (footer) clearInterval(footer);
		// Children stop themselves if this session does not come back within a few minutes
		// (a VS Code reload ends the process the same way a quit does).
		if (sessionId && fs.existsSync(dirOf())) writeParentRecord(new Date().toISOString());
	});
}
