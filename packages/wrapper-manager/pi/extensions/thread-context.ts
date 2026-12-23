import { execFile } from "node:child_process";
import type { ExtensionAPI, ExtensionContext } from "@earendil-works/pi-coding-agent";

/**
 * Pinned 2-line context banner to eliminate cold-start disorientation when
 * switching back into an agent window:
 *
 *   [feat/kueue-replay] Goal: Bound arm64 replay buffer
 *   Last asked: Profile replay/buffer.go allocation...
 *
 * The goal is the one set with `/goal <text>` (stored in the session), else the
 * session's name, else its first prompt. The Rex window is labelled with it too,
 * except for child agents and the Board Manager, whose windows are named by
 * whatever opened them.
 */
const WIDGET_KEY = "thread-context";
const GOAL_ENTRY = "thread-goal";

function oneLine(text: string, max = 96): string {
	const cleaned = text.replace(/\s+/g, " ").trim();
	return cleaned.length > max ? `${cleaned.slice(0, max - 1)}…` : cleaned;
}

function extractUserText(content: unknown): string {
	if (typeof content === "string") return content;
	if (Array.isArray(content)) {
		return content
			.filter((b): b is { type: string; text?: string } => typeof b === "object" && b !== null && (b as { type?: string }).type === "text")
			.map((b) => b.text ?? "")
			.join(" ");
	}
	return "";
}

function detectBranch(cwd: string): Promise<string> {
	return new Promise((resolve) => {
		execFile("git", ["branch", "--show-current"], { cwd, timeout: 1500 }, (err, stdout) => {
			resolve(err ? "" : String(stdout).trim());
		});
	});
}

function renameRexWindow(label: string) {
	if (!process.env.REX_BLOCK || process.env.PI_AGENT_ID || process.env.PI_BOARD_MANAGER) return;
	execFile("rex", ["window", "rename", label], { timeout: 2000 }, () => {
		// Best-effort; ignore if rex CLI isn't on PATH or server rejects.
	});
}

export default function threadContext(pi: ExtensionAPI) {
	let cachedBranch = "";
	let lastRenamed = "";

	const deriveFromHistory = (ctx: ExtensionContext, justAsked?: string) => {
		let explicitGoal = "";
		let firstUser = "";
		let lastUser = "";
		for (const entry of ctx.sessionManager.getBranch()) {
			if (entry.type === "custom" && entry.customType === GOAL_ENTRY) {
				explicitGoal = (entry.data as { goal?: string } | undefined)?.goal ?? "";
			}
			if (entry.type === "message" && entry.message.role === "user") {
				const txt = oneLine(extractUserText(entry.message.content));
				if (!txt || txt.startsWith("/")) continue;
				if (!firstUser) firstUser = txt;
				lastUser = txt;
			}
		}
		// message_end comes before the message is in the session.
		if (justAsked && !justAsked.startsWith("/")) {
			firstUser ||= justAsked;
			lastUser = justAsked;
		}
		return { goal: explicitGoal || pi.getSessionName() || firstUser, lastAsked: lastUser };
	};

	const render = async (ctx: ExtensionContext, justAsked?: string) => {
		if (!ctx.hasUI) return;
		if (!cachedBranch) cachedBranch = await detectBranch(ctx.cwd);
		const { goal, lastAsked } = deriveFromHistory(ctx, justAsked);
		if (!goal && !lastAsked) {
			ctx.ui.setWidget(WIDGET_KEY, undefined);
			return;
		}
		const { theme } = ctx.ui;
		const prefix = cachedBranch ? theme.fg("accent", `[${cachedBranch}] `) : "";
		const lines = [
			`${prefix}${theme.fg("muted", "Goal:")} ${goal || "(none)"}`,
		];
		if (lastAsked && lastAsked !== goal) {
			lines.push(`${theme.fg("dim", "Last asked:")} ${theme.fg("dim", lastAsked)}`);
		}
		ctx.ui.setWidget(WIDGET_KEY, lines, { placement: "aboveEditor" });

		// Auto-label Rex window once we have a branch or goal (never overwrite child labels).
		const winLabel = cachedBranch
			? (goal ? `${cachedBranch} · ${oneLine(goal, 34)}` : cachedBranch)
			: oneLine(goal, 42);
		if (winLabel && winLabel !== lastRenamed) {
			lastRenamed = winLabel;
			renameRexWindow(winLabel);
		}
	};

	pi.registerCommand("goal", {
		description: "Set or update the pinned Goal line for this agent thread",
		handler: async (args, ctx) => {
			const goal = oneLine(args, 120);
			pi.appendEntry(GOAL_ENTRY, { goal });
			await render(ctx);
			ctx.ui.notify(goal ? `Goal set: ${goal}` : "Goal cleared (using the session name or first prompt).", "info");
		},
	});

	pi.on("session_start", async (_e, ctx) => {
		cachedBranch = "";
		await render(ctx);
	});
	pi.on("message_end", async (e, ctx) => {
		if (e.message.role === "user") await render(ctx, oneLine(extractUserText(e.message.content)));
	});
	pi.on("session_info_changed", async (_e, ctx) => render(ctx));
	pi.on("session_tree", async (_e, ctx) => render(ctx));
}
