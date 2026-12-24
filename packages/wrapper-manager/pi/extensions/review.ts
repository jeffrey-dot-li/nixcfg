import { execFile } from "node:child_process";
import { Type } from "typebox";
import type { ExtensionAPI } from "@earendil-works/pi-coding-agent";

/**
 * `/review` opens a review in Neovim beside this session (see the `board` CLI):
 *
 *   /review                     what the agent asked to have reviewed, or else
 *                               the commits on the current branch
 *   /review <branch> [--base REF]
 *   /review pr <number>
 *
 * The agent asks for one with the request_review tool. That is the only thing
 * that lets the board open a review: a review checks out the branch it names.
 */
export default function review(pi: ExtensionAPI) {
	if (!process.env.REX_BLOCK || process.env.PI_AGENT_ID) return;

	const board = (cwd: string, ...argv: string[]) =>
		new Promise<string>((resolve, reject) => {
			execFile("board", argv, { cwd, timeout: 150_000 }, (error, stdout, stderr) => {
				if (error) reject(new Error(String(stderr).trim().replace(/^board: /, "") || error.message));
				else resolve(String(stdout).trim());
			});
		});

	pi.registerTool({
		name: "request_review",
		label: "Request review",
		description:
			"Ask the user to review commits of yours in their editor, line by line. It marks this thread's card on their board; they open the review from there, which checks the branch out in the repository's main checkout. Use it when commits are ready and reading the diff is what you need from them. Do not use it for answers, surveys, plans or a result they can read in your reply: just finish, and the board shows that you are done. Commit first; uncommitted work is not reviewed. A new request replaces your earlier one.",
		parameters: Type.Object({
			note: Type.String({ description: "What to look at first and what you need from them, in one or two sentences." }),
			branch: Type.Optional(Type.String({ description: "Branch or commit to review. Default: the branch checked out in dir." })),
			base: Type.Optional(Type.String({ description: "What to compare it with. Default: the main branch. Required when the work is on the main branch itself." })),
			pr: Type.Optional(Type.Integer({ minimum: 1, description: "Review this GitHub pull request instead of a branch." })),
			dir: Type.Optional(Type.String({ description: "The repository or worktree the work is in. Default: the current directory." })),
		}),
		async execute(_id, params, _signal, _onUpdate, ctx) {
			const argv = ["request-review", "--thread", ctx.sessionManager.getSessionId(), "--note", params.note, "--dir", params.dir ?? ctx.cwd];
			if (params.base) argv.push("--base", params.base);
			if (params.pr) argv.push("--pr", String(params.pr));
			if (params.branch) argv.push("--", params.branch);
			// A failure is thrown, so the agent sees why, for example uncommitted changes.
			return { content: [{ type: "text", text: await board(ctx.cwd, ...argv) }], details: {} };
		},
	});

	pi.registerCommand("review", {
		description: "Review in Neovim beside this session: /review, /review <branch> [--base REF], /review pr <number>",
		handler: async (args, ctx) => {
			const session = ctx.sessionManager.getSessionId();
			const words = args.trim().split(/\s+/).filter(Boolean);
			if (words[0] === "pr") words[0] = "--pr";
			try {
				const asked = await board(ctx.cwd, "threads", "--session", session, "--json").then((out) => JSON.parse(out)?.review, () => undefined);
				if (words.length > 0 || !asked) await board(ctx.cwd, "request-review", "--thread", session, ...words);
				ctx.ui.notify("Opening the review…", "info");
				await board(ctx.cwd, "open-review", session);
			} catch (error) {
				ctx.ui.notify(`review: ${(error as Error).message}`, "error");
			}
		},
	});
}
