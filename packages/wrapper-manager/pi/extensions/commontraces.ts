import { spawn } from "node:child_process";
import { existsSync } from "node:fs";
import { isAbsolute, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import type { ExtensionAPI, ExtensionCommandContext, ExtensionContext } from "@earendil-works/pi-coding-agent";

/**
 * commontraces (https://commontraces.org) is opt-in per Pi session and off by
 * default. While enabled, resources_discover contributes the packaged
 * commontraces skill, so the model sees it in the skill list and
 * /skill:commontraces works. The choice is a custom entry on the session
 * branch, so reload, resume, fork and /tree navigation follow it.
 *
 * Uploads never happen by themselves: only /commontraces upload (or the agent
 * acting on /commontraces share after the user answers) runs the CLI, and the
 * CLI still cleans locally and blocks anything that looks like a secret.
 */

const ENTRY_TYPE = "commontraces";
const STATUS_KEY = "commontraces";
const SKILL_DIR = fileURLToPath(new URL("../skills/commontraces", import.meta.url));

const USAGE = [
	"/commontraces on — load the commontraces skill for this session",
	"/commontraces off — unload it for this session",
	"/commontraces status — show whether it is on for this session",
	"/commontraces share — ask the agent to share this session (it waits for your answer first)",
	"/commontraces upload — clean this session and upload it as a private draft",
].join("\n");

export interface CliResult {
	code: number;
	stdout: string;
	stderr: string;
	error?: string;
}

/** Whether the active branch has the skill enabled; default off. */
export function sessionEnabled(ctx: Pick<ExtensionContext, "sessionManager">): boolean {
	let enabled = false;
	for (const entry of ctx.sessionManager.getBranch()) {
		if (entry.type !== "custom" || entry.customType !== ENTRY_TYPE) continue;
		const data = entry.data as { enabled?: unknown } | undefined;
		if (typeof data?.enabled === "boolean") enabled = data.enabled;
	}
	return enabled;
}

function currentSessionFile(ctx: ExtensionContext): string | undefined {
	const file = ctx.sessionManager.getSessionFile();
	if (!file) return undefined;
	const path = isAbsolute(file) ? file : resolve(ctx.sessionManager.getCwd(), file);
	return existsSync(path) ? path : undefined;
}

/** Run the Nix-managed CLI and collect its output without a shell. */
export function runCommontraces(args: string[], cwd: string): Promise<CliResult> {
	return new Promise((resolvePromise) => {
		let stdout = "";
		let stderr = "";
		let settled = false;
		const child = spawn("commontraces", args, {
			cwd,
			env: process.env,
			stdio: ["ignore", "pipe", "pipe"],
		});
		child.stdout.setEncoding("utf8");
		child.stderr.setEncoding("utf8");
		child.stdout.on("data", (chunk: string) => {
			stdout += chunk;
		});
		child.stderr.on("data", (chunk: string) => {
			stderr += chunk;
		});
		child.on("error", (error) => {
			if (settled) return;
			settled = true;
			resolvePromise({ code: 127, stdout, stderr, error: error.message });
		});
		child.on("close", (code) => {
			if (settled) return;
			settled = true;
			resolvePromise({ code: code ?? 1, stdout, stderr });
		});
	});
}

function parseResult(stdout: string): Record<string, unknown> | undefined {
	const text = stdout.trim();
	if (!text) return undefined;
	try {
		const parsed = JSON.parse(text);
		return parsed && typeof parsed === "object" ? (parsed as Record<string, unknown>) : undefined;
	} catch {
		const start = text.indexOf("{");
		const end = text.lastIndexOf("}");
		if (start < 0 || end <= start) return undefined;
		try {
			const parsed = JSON.parse(text.slice(start, end + 1));
			return parsed && typeof parsed === "object" ? (parsed as Record<string, unknown>) : undefined;
		} catch {
			return undefined;
		}
	}
}

function statusText(enabled: boolean): string {
	return enabled
		? "commontraces is on for this session (the skill is loaded)."
		: "commontraces is off for this session (default). Run /commontraces on to load the skill.";
}

async function toggle(pi: ExtensionAPI, ctx: ExtensionCommandContext, next: boolean): Promise<void> {
	if (sessionEnabled(ctx) === next) {
		ctx.ui.notify(`commontraces is already ${next ? "on" : "off"} for this session`, "info");
		return;
	}
	// Append the choice to this session branch first; reload re-discovers
	// resources and picks up the skill (or drops it) from the new branch state.
	await ctx.waitForIdle();
	pi.appendEntry(ENTRY_TYPE, { enabled: next });
	ctx.ui.notify(`commontraces ${next ? "on" : "off"}: reloading this session`, "info");
	await ctx.reload();
}

async function shareCurrentSession(pi: ExtensionAPI, ctx: ExtensionCommandContext): Promise<void> {
	if (!sessionEnabled(ctx)) {
		ctx.ui.notify("commontraces is off for this session; run /commontraces on first", "warning");
		return;
	}
	const file = currentSessionFile(ctx);
	if (!file) {
		ctx.ui.notify("This session isn't saved to disk yet; wait for an assistant response first", "warning");
		return;
	}
	const message = [
		"Help me share this Pi session on commontraces.org, using the installed `commontraces` CLI and the commontraces skill.",
		"",
		"The session file is:",
		file,
		"",
		'Follow the commontraces skill\'s ask step first: tell me what you would share and wait for my answer before you clean, upload or publish anything. This command is not approval to upload.',
	].join("\n");
	await ctx.waitForIdle();
	pi.sendUserMessage(message);
}

async function uploadCurrentSession(ctx: ExtensionCommandContext): Promise<void> {
	if (!sessionEnabled(ctx)) {
		ctx.ui.notify("commontraces is off for this session; run /commontraces on first", "warning");
		return;
	}
	const file = currentSessionFile(ctx);
	if (!file) {
		ctx.ui.notify("This session isn't saved to disk yet; wait for an assistant response first", "warning");
		return;
	}
	await ctx.waitForIdle();
	if (ctx.hasUI) {
		const ok = await ctx.ui.confirm(
			"Upload to commontraces?",
			`Clean this Pi session on this machine and upload it to commontraces.org as a private draft (not public).\n\n${file}`,
		);
		if (!ok) return;
	}
	ctx.ui.setStatus(STATUS_KEY, "commontraces: cleaning and uploading…");
	ctx.ui.notify("Cleaning this session and uploading it as a private draft…", "info");
	try {
		const result = await runCommontraces(["upload", file, "--yes", "--json"], ctx.sessionManager.getCwd());
		const parsed = parseResult(result.stdout);
		if (parsed?.uploaded) {
			const lines = [`Uploaded as a private draft: ${String(parsed.review_url ?? "https://commontraces.org/account#drafts")}`];
			if (typeof parsed.review === "string") lines.push(`Review file: ${parsed.review}`);
			if (typeof parsed.path === "string") lines.push(`Cleaned file: ${parsed.path}`);
			ctx.ui.notify(lines.join("\n"), "info");
			return;
		}
		const why =
			(typeof parsed?.stopped === "string" && parsed.stopped) ||
			(typeof parsed?.error === "string" && parsed.error) ||
			result.error ||
			result.stderr.trim() ||
			result.stdout.trim() ||
			`commontraces exited with code ${result.code}`;
		ctx.ui.notify(`Not uploaded: ${why}`, "warning");
	} finally {
		ctx.ui.setStatus(STATUS_KEY, undefined);
	}
}

export default function commontraces(pi: ExtensionAPI) {
	let enabled = false;
	// What the last resources_discover advertised, so /tree can point out when
	// the active branch disagrees with the skills already loaded.
	let discovered = false;
	pi.on("session_start", async (_event, ctx) => {
		enabled = sessionEnabled(ctx);
	});
	pi.on("session_tree", async (_event, ctx) => {
		enabled = sessionEnabled(ctx);
		if (enabled !== discovered) {
			ctx.ui.notify(`commontraces is ${enabled ? "on" : "off"} on this branch; /reload updates the loaded skill`, "warning");
		}
	});
	pi.on("resources_discover", async (_event, ctx) => {
		if (ctx?.sessionManager) enabled = sessionEnabled(ctx);
		discovered = enabled;
		return enabled ? { skillPaths: [SKILL_DIR] } : undefined;
	});

	pi.registerCommand("commontraces", {
		description: "commontraces.org session sharing (off by default): on|off|status|share|upload",
		handler: async (args, ctx) => {
			const [subcommand = "status"] = args.trim().split(/\s+/).filter(Boolean);
			switch (subcommand) {
				case "on":
					await toggle(pi, ctx, true);
					return;
				case "off":
					await toggle(pi, ctx, false);
					return;
				case "status":
					ctx.ui.notify(statusText(sessionEnabled(ctx)), "info");
					return;
				case "share":
					await shareCurrentSession(pi, ctx);
					return;
				case "upload":
					await uploadCurrentSession(ctx);
					return;
				default:
					ctx.ui.notify(`Unknown subcommand: ${subcommand}\n${USAGE}`, "warning");
			}
		},
	});
}
