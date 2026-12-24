import { mkdirSync, renameSync, rmSync, writeFileSync } from "node:fs";
import { homedir } from "node:os";
import { join } from "node:path";
import type { ExtensionAPI, ExtensionContext } from "@earendil-works/pi-coding-agent";

/**
 * Tells the board what Pi's own status ("done" after every run) leaves out:
 *
 *   waiting   background tasks of this session that wake it when they finish, so
 *             it has only paused
 *   watched   the user was looking at this pane when the run ended, so there is
 *             nothing to tell them
 *
 * One file per session, read by the board (internal/board/live.go). Child agents
 * report to their parent, not to the board.
 */
interface Task {
	name: string;
	status: string;
	notifyOnCompletion?: boolean;
	ownedByCurrentInstance?: boolean;
}
interface Registry {
	list(scope: string): Promise<Task[]>;
	on(event: "changed", listener: () => void): void;
}

const API = Symbol.for("pi-background-task.api");
const FOCUS_IN = "\x1b[I";
const FOCUS_OUT = "\x1b[O";

const directory = () => join(process.env.XDG_STATE_HOME || join(homedir(), ".local", "state"), "pi", "threads");

export default function threadStatus(pi: ExtensionAPI) {
	if (!process.env.REX_BLOCK || process.env.PI_AGENT_ID || process.env.PI_LIBRARIAN) return;

	let file: string | undefined;
	let session = "";
	let focused = false;
	let status: { settledAt?: string; watched?: boolean } = {};
	let followed: Registry | undefined;
	let stopListening: (() => void) | undefined;
	let queue: Promise<void> = Promise.resolve();

	const registry = () => (globalThis as Record<symbol, { registries?: Map<string, Registry> } | undefined>)[API]?.registries?.get(session);

	const save = () => {
		queue = queue
			.then(async () => {
				const to = file;
				if (!to) return;
				const tasks = (await registry()?.list("session").catch(() => [])) ?? [];
				const waiting = tasks
					.filter((t) => (t.status === "running" || t.status === "starting") && t.notifyOnCompletion !== false && t.ownedByCurrentInstance !== false)
					.map((t) => t.name);
				if (file !== to) return; // The session changed meanwhile.
				mkdirSync(directory(), { recursive: true });
				writeFileSync(`${to}.tmp`, JSON.stringify({ pid: process.pid, ...status, waiting }));
				renameSync(`${to}.tmp`, to);
			})
			.catch(() => {
				// Best effort: the board then shows it as before.
			});
		return queue;
	};
	const follow = () => {
		const current = registry();
		if (!current || current === followed) return;
		followed = current;
		current.on("changed", () => void save());
	};
	const forget = () => {
		if (file) rmSync(file, { force: true });
		file = undefined;
	};

	pi.on("session_start", (_event, ctx: ExtensionContext) => {
		if (!ctx.hasUI) return;
		session = ctx.sessionManager.getSessionId();
		file = join(directory(), `${session}.json`);
		status = {};
		stopListening?.();
		// Pi turns focus reports on, but keeps FOCUS_OUT from onTerminalInput. So
		// look at its input as well; it is already being read, and nothing is taken.
		const listener = (chunk: Buffer | string) => {
			const data = String(chunk);
			const lost = data.lastIndexOf(FOCUS_OUT);
			// Typing means looking too: no report comes before the first change.
			if (lost >= 0) focused = data.lastIndexOf(FOCUS_IN) > lost;
			else if (data.includes(FOCUS_IN) || !data.startsWith("\x1b")) focused = true;
		};
		process.stdin.on("data", listener);
		stopListening = () => process.stdin.off("data", listener);
		follow();
		void save();
	});
	pi.on("agent_start", () => {
		status = {};
		void save();
	});
	pi.on("agent_settled", async () => {
		follow();
		status = { settledAt: new Date().toISOString(), watched: focused };
		await save();
	});
	pi.on("session_shutdown", () => {
		stopListening?.();
		stopListening = undefined;
		followed = undefined;
		forget();
	});
}
