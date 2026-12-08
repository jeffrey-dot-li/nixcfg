import * as fs from "node:fs";
import * as os from "node:os";
import * as path from "node:path";

/**
 * File mailboxes between a parent session and its child agents.
 *
 *   <root>/<parent session id>/parent.json         parent's pid (who to wake, and whether it lives)
 *   <root>/<parent session id>/parent/             parent's inbox: replies and state changes
 *   <root>/<parent session id>/<child id>/inbox/   child's inbox: task, messages, control
 *   <root>/<parent session id>/<child id>/status.json  written by the child
 *   <root>/<parent session id>/<child id>/meta.json    written by the parent at spawn
 *
 * Addresses are session and child ids, never names, so renaming cannot break
 * delivery. Messages are written to a temporary file and renamed into place, so a
 * reader never sees half a message; readers rescan on a timer as well as on
 * directory events, so a missed event only delays delivery.
 */

export function agentsRoot(env: NodeJS.ProcessEnv = process.env): string {
	if (env.PI_AGENTS_DIR) return env.PI_AGENTS_DIR;
	const state = env.XDG_STATE_HOME || path.join(os.homedir(), ".local", "state");
	return path.join(state, "pi", "agents");
}

export function parentDir(root: string, parentSessionId: string): string {
	return path.join(root, safeId(parentSessionId));
}

export function childDir(root: string, parentSessionId: string, childId: string): string {
	return path.join(parentDir(root, parentSessionId), safeId(childId));
}

export function safeId(id: string): string {
	if (!/^[A-Za-z0-9][A-Za-z0-9._-]*$/.test(id)) throw new Error(`invalid id: ${id}`);
	return id;
}

export function writeJsonAtomic(file: string, value: unknown): void {
	fs.mkdirSync(path.dirname(file), { recursive: true });
	const tmp = `${file}.${process.pid}.${Math.random().toString(36).slice(2, 8)}.tmp`;
	fs.writeFileSync(tmp, `${JSON.stringify(value, null, 2)}\n`);
	fs.renameSync(tmp, file);
}

export function readJson<T>(file: string): T | undefined {
	try {
		return JSON.parse(fs.readFileSync(file, "utf8")) as T;
	} catch {
		return undefined;
	}
}

let sequence = 0;

/**
 * Drop a message into an inbox. Names sort by time, then by a per-process
 * sequence number, so one sender's messages are read in the order it posted them.
 */
export function post(inbox: string, message: object): string {
	fs.mkdirSync(inbox, { recursive: true });
	sequence = (sequence + 1) % 1_000_000;
	const name = `${Date.now().toString().padStart(14, "0")}-${sequence.toString().padStart(6, "0")}-${process.pid}-${Math.random().toString(36).slice(2, 8)}.json`;
	writeJsonAtomic(path.join(inbox, name), message);
	return name;
}

/** Messages in an inbox, oldest first; each is removed once `handle` returns. */
export function drain<T>(inbox: string, handle: (message: T) => void): number {
	let files: string[];
	try {
		files = fs.readdirSync(inbox).filter((file) => file.endsWith(".json")).sort();
	} catch {
		return 0;
	}
	let handled = 0;
	for (const file of files) {
		const full = path.join(inbox, file);
		const message = readJson<T>(full);
		try {
			fs.unlinkSync(full);
		} catch {
			continue; // another reader took it
		}
		if (message === undefined) continue; // unreadable (atomic writes make this a corrupt file)
		handle(message);
		handled++;
	}
	return handled;
}

/**
 * Watch an inbox: drain now, on directory events (debounced) and every
 * `rescanMs`. Returns a function that stops watching.
 */
export function watchInbox<T>(inbox: string, handle: (message: T) => void, rescanMs = 3_000): () => void {
	fs.mkdirSync(inbox, { recursive: true });
	let debounce: NodeJS.Timeout | undefined;
	const run = () => {
		debounce = undefined;
		try {
			drain(inbox, handle);
		} catch {
			// The next event or rescan retries.
		}
	};
	let watcher: fs.FSWatcher | undefined;
	try {
		watcher = fs.watch(inbox, () => {
			if (!debounce) debounce = setTimeout(run, 30);
		});
		watcher.on("error", () => watcher?.close());
	} catch {
		watcher = undefined; // the rescan still delivers
	}
	const timer = setInterval(run, rescanMs);
	timer.unref?.();
	run();
	return () => {
		clearInterval(timer);
		if (debounce) clearTimeout(debounce);
		watcher?.close();
	};
}

export function isProcessAlive(pid: number | undefined): boolean {
	if (!pid || pid <= 0) return false;
	try {
		process.kill(pid, 0);
		return true;
	} catch (error) {
		return (error as NodeJS.ErrnoException).code === "EPERM";
	}
}

// Message and record shapes shared by parent and child.

export type ChildState = "starting" | "busy" | "idle" | "stopping" | "stopped";

export interface ChildMeta {
	id: string;
	name: string;
	parentSessionId: string;
	cwd: string;
	model: string;
	thinking: string;
	task: string;
	/** Extra system-prompt text from spawn. */
	instructions?: string;
	host: "rex" | "tmux";
	rexSession?: string;
	rexWindow?: string;
	tmuxSession?: string;
	startedAt: string;
	/** The child's tool arguments (--tools / --exclude-tools), reused on resume. */
	toolArgs?: string[];
	/** Set when a stopped child was relaunched on its session (agent resume). */
	resumedAt?: string;
	/** The child's session, kept here when a resume clears its status. */
	sessionFile?: string;
	sessionId?: string;
}

export interface ChildStatus {
	id: string;
	name: string;
	state: ChildState;
	pid: number;
	model?: string;
	thinking?: string;
	contextTokens?: number;
	contextPercent?: number;
	sessionFile?: string;
	/** The child's Pi session id (`pi --session <id>` reopens it). */
	sessionId?: string;
	lastReply?: string;
	lastReplyAt?: string;
	final?: boolean;
	updatedAt: string;
}

export interface ParentRecord {
	sessionId: string;
	pid: number;
	cwd: string;
	updatedAt: string;
	/** Set when the parent's process ends; children stop if it does not return. */
	endedAt?: string;
}

export type ToChild =
	| { kind: "prompt"; text: string }
	| { kind: "steer"; text: string }
	| { kind: "follow_up"; text: string }
	| { kind: "compact"; instructions?: string }
	| { kind: "configure"; model?: string; thinking?: string }
	| { kind: "stop" };

export type ToParent =
	| { kind: "reply"; childId: string; name: string; message: string; final: boolean; ts: string }
	| { kind: "stopped"; childId: string; name: string; ts: string; reason: string; sessionId?: string; sessionFile?: string };
