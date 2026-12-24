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
 */
const PATH = String.raw`((?:~|\.{1,2})?/?[\w.@+-]+(?:/[\w.@+-]+)*)(?::(\d+)(?:[-:]\d+)*)?`;
// In order: things to leave alone (links, addresses), inline code, bare paths.
const TOKEN = new RegExp(
	String.raw`!?\[[^\]]*\]\([^)]*\)|<[^>\s]+>|\b[a-z][a-z+.-]*://\S+|(` + "`+" + String.raw`)(.+?)\1|(?<![\w/.~@-])${PATH}(?![\w/])`,
	"gi",
);
const WHOLE = new RegExp(`^${PATH}$`);

const OPENER = "@openBeside@/bin"; // Filled in by ../default.nix.

export function linkPaths(markdown: string, find: (path: string) => string | undefined): string {
	const link = (text: string, path: string, line?: string): string | undefined => {
		// A plain word is only a path if it has a line or a directory.
		if (!line && !path.includes("/")) return undefined;
		const file = find(path);
		if (!file) return undefined;
		const url = encodeURI(file).replace(/[()#?]/g, (c) => `%${c.charCodeAt(0).toString(16)}`);
		return `[${text}](nvim-beside://${url}${line ? `#L${line}` : ""})`;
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
			return row.replace(TOKEN, (all, ticks?: string, code?: string, path?: string, line?: string) => {
				if (ticks && code) {
					const m = WHOLE.exec(code.trim());
					return (m && link(all, m[1]!, m[2])) ?? all;
				}
				if (!path) return all;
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
		const file = roots.map((root) => resolve(root, expanded)).find(isFile);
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
	});

	pi.registerMarkdownTransformer((markdown) => linkPaths(markdown, find));
}
