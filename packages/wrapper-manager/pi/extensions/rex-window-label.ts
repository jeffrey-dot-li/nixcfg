import { execFile } from "node:child_process";
import type { ExtensionAPI, ExtensionContext } from "@earendil-works/pi-coding-agent";

/**
 * Labels Pi's Rex window with the session's name, or else with its git branch
 * and first prompt, so windows are not all called "Window 1a2b3c4d". Child
 * agents and the Board Manager are left alone: whatever opened them names them.
 */
function oneLine(text: string, max: number): string {
	const cleaned = text.replace(/\s+/g, " ").trim();
	return cleaned.length > max ? `${cleaned.slice(0, max - 1)}…` : cleaned;
}

function userText(content: unknown): string {
	if (typeof content === "string") return content;
	if (!Array.isArray(content)) return "";
	return content.map((b: { type?: string; text?: string }) => (b.type === "text" ? (b.text ?? "") : "")).join(" ");
}

function gitBranch(cwd: string): Promise<string> {
	return new Promise((resolve) => {
		execFile("git", ["branch", "--show-current"], { cwd, timeout: 1500 }, (err, stdout) => resolve(err ? "" : String(stdout).trim()));
	});
}

export default function rexWindowLabel(pi: ExtensionAPI) {
	if (!process.env.REX_BLOCK || process.env.PI_AGENT_ID || process.env.PI_BOARD_MANAGER) return;
	let current = "";

	// message_end comes before the message is in the session, so it is passed in.
	const update = async (ctx: ExtensionContext, justAsked = "") => {
		if (!ctx.hasUI) return;
		let label = oneLine(pi.getSessionName() ?? "", 42);
		if (!label) {
			const prompts = ctx.sessionManager
				.getBranch()
				.map((e) => (e.type === "message" && e.message.role === "user" ? userText(e.message.content).trim() : ""));
			const first = [...prompts, justAsked.trim()].find((t) => t && !t.startsWith("/"));
			if (!first) return;
			const branch = await gitBranch(ctx.cwd);
			label = branch ? `${branch} · ${oneLine(first, 34)}` : oneLine(first, 42);
		}
		if (label === current) return;
		current = label;
		execFile("rex", ["window", "rename", "--", label], { timeout: 2000 }, () => {
			// Best effort: only the label is lost.
		});
	};

	pi.on("session_start", (_e, ctx) => update(ctx));
	pi.on("session_info_changed", (_e, ctx) => update(ctx));
	pi.on("message_end", async (e, ctx) => {
		if (e.message.role === "user") await update(ctx, userText(e.message.content));
	});
}
