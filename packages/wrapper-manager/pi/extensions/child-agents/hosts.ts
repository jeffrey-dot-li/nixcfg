import { execFile } from "node:child_process";
import * as fs from "node:fs";
import * as os from "node:os";
import * as path from "node:path";

/**
 * Where a child agent runs: a Rex tab when a Rex server answers, otherwise a
 * detached tmux session (headless; `tmux attach -t <name>` to watch). Both run
 * the same interactive `pi`, so the child behaves the same either way.
 */

export interface LaunchSpec {
	childId: string;
	name: string;
	cwd: string;
	/** argv after the pi binary. */
	piArgs: string[];
	env: Record<string, string>;
	/** Rex session label for a parent outside Rex. */
	rexSessionLabel: string;
}

export type Launched =
	| { host: "rex"; rexSession?: string; rexWindow?: string }
	| { host: "tmux"; tmuxSession: string };

function run(file: string, args: string[], timeoutMs = 15_000): Promise<{ code: number; stdout: string; stderr: string }> {
	return new Promise((resolve) => {
		execFile(file, args, { timeout: timeoutMs, maxBuffer: 8 * 1024 * 1024 }, (error, stdout, stderr) => {
			const code = error ? (typeof (error as { code?: unknown }).code === "number" ? (error as { code: number }).code : 1) : 0;
			resolve({ code, stdout: String(stdout), stderr: String(stderr) });
		});
	});
}

function onPath(binary: string, env: NodeJS.ProcessEnv = process.env): string | undefined {
	for (const dir of (env.PATH ?? "").split(path.delimiter)) {
		if (!dir) continue;
		const candidate = path.join(dir, binary);
		try {
			fs.accessSync(candidate, fs.constants.X_OK);
			return candidate;
		} catch {
			// next
		}
	}
	return undefined;
}

export function findPi(env: NodeJS.ProcessEnv = process.env): string {
	// The wrapped `pi` on PATH (not process.execPath, the unwrapped binary), so a child
	// gets the same configuration step and environment as any session.
	return env.PI_AGENTS_PI_BIN || onPath("pi", env) || "pi";
}

export function findRex(env: NodeJS.ProcessEnv = process.env): string | undefined {
	if (env.PI_AGENTS_NO_REX === "1") return undefined;
	const candidates = [
		env.REX_BIN_DIR ? path.join(env.REX_BIN_DIR, "rex") : undefined,
		onPath("rex", env),
		path.join(os.homedir(), "Library/Application Support/com.superlogical.rex/RexServer/Versions/Current/Rex Server.app/Contents/MacOS/rex"),
		"/usr/bin/rex",
	];
	for (const candidate of candidates) {
		if (!candidate) continue;
		try {
			fs.accessSync(candidate, fs.constants.X_OK);
			return candidate;
		} catch {
			// next
		}
	}
	return undefined;
}

async function rexAnswers(rex: string): Promise<boolean> {
	const result = await run(rex, ["--autostart=false", "--timeout", "5s", "ls", "--json"], 8_000);
	return result.code === 0;
}

function envFlags(env: Record<string, string>, flag: string): string[] {
	return Object.entries(env).flatMap(([key, value]) => [flag, `${key}=${value}`]);
}

async function launchInRex(rex: string, spec: LaunchSpec, pi: string): Promise<Launched> {
	// The child's identity goes in the command itself (`env K=V pi ...`): older Rex servers
	// ignore --env without an error, which left children not knowing they were children.
	// --env stays too, so newer servers save the variables with the terminal for resume.
	const envBinary = onPath("env") ?? "/usr/bin/env";
	const command = ["--", envBinary, ...Object.entries(spec.env).map(([key, value]) => `${key}=${value}`), pi, ...spec.piArgs];
	const env = envFlags(spec.env, "--env");
	const block = process.env.REX_BLOCK;
	if (block) {
		// In Rex: a tab in the parent's own session, without taking focus.
		const result = await run(rex, ["window", "new", "-s", block, spec.name, "--focus=false", "--cwd", spec.cwd, ...env, "--json", ...command]);
		if (result.code !== 0) throw new Error(`rex window new failed: ${result.stderr.trim() || result.stdout.trim()}`);
		const created = JSON.parse(result.stdout);
		return { host: "rex", rexWindow: created.window_id ?? created.window?.window_id };
	}
	// Outside Rex (e.g. VS Code): a tab in the project's agents session, created on first use.
	const listed = await run(rex, ["ls", "--json"]);
	const sessions: Array<{ session_id: string; label?: string }> = listed.code === 0 ? (JSON.parse(listed.stdout).sessions ?? []) : [];
	const existing = sessions.find((session) => session.label === spec.rexSessionLabel);
	if (existing) {
		const result = await run(rex, ["window", "new", "-s", existing.session_id, spec.name, "--focus=false", "--cwd", spec.cwd, ...env, "--json", ...command]);
		if (result.code !== 0) throw new Error(`rex window new failed: ${result.stderr.trim() || result.stdout.trim()}`);
		const created = JSON.parse(result.stdout);
		return { host: "rex", rexSession: existing.session_id, rexWindow: created.window_id ?? created.window?.window_id };
	}
	const result = await run(rex, ["new", spec.rexSessionLabel, "--window", spec.name, "--cwd", spec.cwd, ...env, "--json", ...command]);
	if (result.code !== 0) throw new Error(`rex new failed: ${result.stderr.trim() || result.stdout.trim()}`);
	const created = JSON.parse(result.stdout);
	return { host: "rex", rexSession: created.session_id, rexWindow: created.initial_windows?.[0]?.window_id };
}

async function launchInTmux(spec: LaunchSpec, pi: string): Promise<Launched> {
	const tmux = onPath("tmux");
	if (!tmux) throw new Error("neither Rex nor tmux is available to run a child agent");
	const tmuxSession = `pi-agent-${spec.childId}`;
	// Several command arguments are run directly (no shell), so nothing needs quoting.
	const env = envFlags({ ...spec.env, PATH: process.env.PATH ?? "" }, "-e");
	const result = await run(tmux, ["new-session", "-d", "-s", tmuxSession, "-x", "200", "-y", "50", "-c", spec.cwd, ...env, pi, ...spec.piArgs]);
	if (result.code !== 0) throw new Error(`tmux new-session failed: ${result.stderr.trim()}`);
	return { host: "tmux", tmuxSession };
}

export async function launchChild(spec: LaunchSpec): Promise<Launched> {
	const pi = findPi();
	const rex = findRex();
	if (rex && (await rexAnswers(rex))) return launchInRex(rex, spec, pi);
	return launchInTmux(spec, pi);
}

/** Close a child's terminal when it did not stop by itself. */
export async function closeChildTerminal(meta: { host: "rex" | "tmux"; rexSession?: string; rexWindow?: string; tmuxSession?: string }): Promise<void> {
	if (meta.host === "rex" && meta.rexWindow) {
		const rex = findRex();
		if (rex) await run(rex, ["window", "close", ...(meta.rexSession ? ["-s", meta.rexSession] : []), meta.rexWindow]);
	} else if (meta.host === "tmux" && meta.tmuxSession) {
		const tmux = onPath("tmux");
		if (tmux) await run(tmux, ["kill-session", "-t", meta.tmuxSession]);
	}
}

/** Bring a child's Rex tab to the front. */
export async function focusChild(meta: { host: "rex" | "tmux"; rexSession?: string; rexWindow?: string }): Promise<boolean> {
	if (meta.host !== "rex" || !meta.rexWindow) return false;
	const rex = findRex();
	if (!rex) return false;
	const result = await run(rex, ["window", "focus", ...(meta.rexSession ? ["-s", meta.rexSession] : []), meta.rexWindow]);
	return result.code === 0;
}

/**
 * Child side: title its own Rex tab. Always by window id (from meta.json): without
 * one, `rex window rename` falls back to the active window, which is the user's.
 */
export async function titleRexTab(window: string | undefined, session: string | undefined, label: string): Promise<void> {
	if (!window) return;
	const rex = findRex();
	if (rex) await run(rex, ["window", "rename", ...(session ? ["-s", session] : []), window, label], 5_000);
}
