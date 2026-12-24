import { execFile } from "node:child_process";
import type { ExtensionAPI, ExtensionCommandContext } from "@earendil-works/pi-coding-agent";

/**
 * `/card` puts this session on a card of the board (the `board` CLI), or
 * switches it to another one, without leaving the conversation:
 *
 *   /card            choose a card, or make a new one
 *   /card <title>    make a new card with this title
 *
 * The card chosen last is the one this session's questions show up on.
 */
interface Card {
	id: string;
	kind: string;
	title: string;
	priority: string;
	col: string;
	repo?: string;
	threads?: Array<{ session: string }>;
}

function board(args: string[]): Promise<string> {
	return new Promise((resolve, reject) => {
		execFile("board", args, { timeout: 15_000 }, (error, stdout, stderr) => {
			if (error) reject(new Error(String(stderr).trim() || error.message));
			else resolve(String(stdout));
		});
	});
}

const NEW = "+ New card…";

export default function card(pi: ExtensionAPI) {
	if (process.env.PI_AGENT_ID || process.env.PI_LIBRARIAN) return;

	const add = async (title: string, ctx: ExtensionCommandContext) => {
		// --dir lets the board link a session that has no messages yet.
		await board(["add", "--current", "--col", "active", "--link", ctx.sessionManager.getSessionId(), "--dir", ctx.cwd, "--", title]);
		ctx.ui.notify(`New card: ${title}`, "info");
	};

	pi.registerCommand("card", {
		description: "Put this session on a card of the board: /card, or /card <new title>",
		handler: async (args, ctx) => {
			try {
				const title = args.trim();
				if (title) return await add(title, ctx);

				const session = ctx.sessionManager.getSessionId();
				const cards = (JSON.parse(await board(["ls", "--all", "--json"])) as Card[]).filter((c) => c.kind === "card" && c.col !== "done");
				const labels = cards.map((c, i) => {
					const linked = c.threads?.some((t) => t.session === session) ? " (linked)" : "";
					return `${i + 1}. ${c.priority} ${c.title}${c.repo ? ` · ${c.repo}` : ""}${linked}`;
				});
				const choice = await ctx.ui.select("Which card is this session for?", [...labels, NEW]);
				if (!choice) return;
				if (choice === NEW) {
					const name = (await ctx.ui.input("New card", pi.getSessionName() ?? ""))?.trim();
					if (name) await add(name, ctx);
					return;
				}
				const chosen = cards[labels.indexOf(choice)]!;
				await board(["link", "--current", chosen.id, session, "--dir", ctx.cwd]);
				ctx.ui.notify(`Working on: ${chosen.title}`, "info");
			} catch (error) {
				ctx.ui.notify(`board: ${(error as Error).message}`, "error");
			}
		},
	});
}
