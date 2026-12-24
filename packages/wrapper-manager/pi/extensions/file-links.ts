import { execFile } from "node:child_process";
import { statSync } from "node:fs";
import { homedir } from "node:os";
import { delimiter, dirname, join, resolve } from "node:path";
import type { ExtensionAPI } from "@earendil-works/pi-coding-agent";

/**
 * Makes paths in messages, such as `src/store.go:120`, links that open in the
 * Neovim beside Pi. Pi opens a clicked link with `open` or `xdg-open`; a
 * stand-in for it (openBeside in ../default.nix) passes these to `beside open`.
 *
 * Only existing files become links, so nothing else that looks like a path does.
 * A path may leave out its first directories (`core/src/table.rs`), if only one
 * file of the repository ends in it. `:436` alone is a line of the file before it.
 */
const PATH = String.raw`((?:~|\.{1,2})?/?[\w.@+-]+(?:/[\w.@+-]+)*)(?::(\d+)(?:[-:]\d+)*)?`;
// In order: things to leave alone (links, addresses), inline code, bare paths.
const TOKEN = new RegExp(
	String.raw`!?\[[^\]]*\]\([^)]*\)|<[^>\s]+>|\b[a-z][a-z+.-]*://\S+|(` + "`+" + String.raw`)(.+?)\1|(?<![\w/.~@-])${PATH}(?![\w/])`,
	"gi",
);
const WHOLE = new RegExp(`^${PATH}$`);
const LINE = /^:(\d+)(?:[-:]:?\d+)*$/;
const LOCAL_LINK = /^\[([^\]]*)\]\((?:file:\/\/)?([^)\s:#]+)(?::(\d+)(?:[-:]\d+)*|#L(\d+)(?:-L?\d+)?)?\)$/;

const OPENER = "@openBeside@/bin"; // Filled in by ../default.nix.

export function linkPaths(markdown: string, find: (path: string) => string | undefined, query = ""): string {
	let last: string | undefined; // The file that a line number alone belongs to.
	const address = (file: string, line?: string) => {
		const path = encodeURI(file).replace(/[()#?]/g, (c) => `%${c.charCodeAt(0).toString(16)}`);
		return `nvim-beside://${path}${query}${line ? `#L${line}` : ""}`;
	};
	const link = (text: string, path: string, line?: string): string | undefined => {
		// A plain word is only a path if it has a line or a directory.
		if (!line && !path.includes("/")) return undefined;
		const file = find(path);
		if (!file) return undefined;
		last = file;
		return `[${text}](${address(file, line)})`;
	};
	let fence = "";
	return markdown
		.split("\n")
		.map((row) => {
			const mark = /^\s*(`{3,}|~{3,})/.exec(row)?.[1];
			if (fence) {
				if (mark?.startsWith(fence)) fence = "";
				return row;
			}
			if (mark) {
				fence = mark;
				return row;
			}
			if (!row.trim()) last = undefined;
			return row.replace(TOKEN, (all, ticks?: string, code?: string, path?: string, line?: string) => {
				if (ticks && code) {
					const alone = last && LINE.exec(code.trim());
					if (alone) return `[${all}](${address(last!, alone[1])})`;
					const m = WHOLE.exec(code.trim());
					return (m && link(all, m[1]!, m[2])) ?? all;
				}
				if (!path) {
					// A link the agent wrote itself: Pi would pass a local one to an app.
					const own = LOCAL_LINK.exec(all);
					const file = own && find(decodeURI(own[2]!));
					if (!file) return all;
					last = file;
					return `[${own[1]}](${address(file, own[3] ?? own[4])})`;
				}
				// A full stop after a path ends the sentence.
				const dots = line ? "" : (/\.+$/.exec(path)?.[0] ?? "");
				const bare = path.slice(0, path.length - dots.length);
				const linked = bare && link(all.slice(0, all.length - dots.length), bare, line);
				return linked ? linked + dots : all;
			});
		})
		.join("\n");
}

export default function fileLinks(pi: ExtensionAPI) {
	if (!process.env.REX_BLOCK) return;
	// Without the stand-in the real one would pass these links to an app that
	// does not know them, on the user's computer if this one is remote.
	const path = (process.env.PATH ?? "").split(delimiter);
	if (path[0] !== OPENER) process.env.PATH = [OPENER, ...path.filter((dir) => dir !== OPENER)].join(delimiter);
	let roots = [process.cwd()];
	const cache = new Map<string, { at: number; file?: string }>();
	let files = new Map<string, string[]>(); // The repository's files, by name.
	let listing = false;

	const listFiles = () => {
		const root = roots.at(-1)!;
		if (listing) return;
		listing = true;
		const args = ["-C", root, "ls-files", "-z", "--cached", "--others", "--exclude-standard"];
		execFile("git", args, { timeout: 20_000, maxBuffer: 1 << 28 }, (error, stdout) => {
			listing = false;
			if (error) return; // Not a repository: only full paths work.
			const next = new Map<string, string[]>();
			for (const file of stdout.split("\0")) {
				const name = file.slice(file.lastIndexOf("/") + 1);
				const same = next.get(name);
				if (same) same.push(file);
				else if (name) next.set(name, [file]);
			}
			files = next;
			cache.clear();
		});
	};
	const findByEnd = (path: string): string | undefined => {
		if (/^[/~.]/.test(path)) return undefined;
		const found = files.get(path.slice(path.lastIndexOf("/") + 1))?.filter((file) => file.endsWith(`/${path}`));
		if (found?.length !== 1) return undefined;
		const file = join(roots.at(-1)!, found[0]!);
		return isFile(file) ? file : undefined;
	};

	const isFile = (path: string): boolean => {
		try {
			return statSync(path).isFile();
		} catch {
			return false;
		}
	};
	// Messages are rendered again and again while they stream.
	const find = (path: string): string | undefined => {
		const known = cache.get(path);
		if (known && Date.now() - known.at < 10_000) return known.file;
		const expanded = path.startsWith("~/") ? join(homedir(), path.slice(2)) : path;
		const file = roots.map((root) => resolve(root, expanded)).find(isFile) ?? findByEnd(expanded);
		if (cache.size > 5000) cache.clear();
		cache.set(path, { at: Date.now(), file });
		return file;
	};

	pi.on("session_start", (_event, ctx) => {
		roots = [ctx.cwd];
		for (let dir = ctx.cwd; dir !== dirname(dir); dir = dirname(dir)) {
			try {
				statSync(join(dir, ".git"));
				if (dir !== ctx.cwd) roots.push(dir);
				break;
			} catch {
				// Look further up.
			}
		}
		cache.clear();
		files = new Map();
		listFiles();
	});
	pi.on("agent_start", listFiles); // New files since.

	pi.registerMarkdownTransformer((markdown) => linkPaths(markdown, find, `?block=${process.env.REX_BLOCK}`));
}
