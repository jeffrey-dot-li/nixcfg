import { execFile } from "node:child_process";
import type { ExtensionAPI } from "@earendil-works/pi-coding-agent";

/**
 * `/review` opens a review in Neovim beside this session (see the `board` CLI):
 *
 *   /review                     what the agent asked to have reviewed, or else
 *                               the commits on the current branch
 *   /review <branch> [--base REF]
 *   /review pr <number>
 */
export default function review(pi: ExtensionAPI) {
	if (!process.env.REX_BLOCK || process.env.PI_AGENT_ID) return;

	pi.registerCommand("review", {
		description: "Review in Neovim beside this session: /review, /review <branch> [--base REF], /review pr <number>",
		handler: async (args, ctx) => {
			const session = ctx.sessionManager.getSessionId();
			const board = (...argv: string[]) =>
				new Promise<string>((resolve, reject) => {
					execFile("board", argv, { cwd: ctx.cwd, timeout: 150_000 }, (error, stdout, stderr) => {
						if (error) reject(new Error(String(stderr).trim().replace(/^board: /, "") || error.message));
						else resolve(String(stdout).trim());
					});
				});
			const words = args.trim().split(/\s+/).filter(Boolean);
			if (words[0] === "pr") words[0] = "--pr";
			try {
				const asked = await board("threads", "--session", session, "--json").then((out) => JSON.parse(out)?.review, () => undefined);
				if (words.length > 0 || !asked) await board("request-review", "--thread", session, ...words);
				ctx.ui.notify("Opening the review…", "info");
				await board("open-review", session);
			} catch (error) {
				ctx.ui.notify(`review: ${(error as Error).message}`, "error");
			}
		},
	});
}
