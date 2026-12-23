import type { ExtensionAPI } from "@earendil-works/pi-coding-agent";

/**
 * /undo: rewind the conversation by one user message and put its text back in
 * the editor, like choosing that message in /tree.
 *
 * It stays in the same session. Forking would give the conversation a new ID,
 * and everything that refers to it by ID would lose it: its card on the board,
 * its child agents, and `pi --session <id>`. What was undone stays in the
 * session file and can be reached with /tree.
 */
export default function undoLastMessage(pi: ExtensionAPI) {
	pi.registerCommand("undo", {
		description: "Rewind the last user message and put it back in the editor (/tree still has it)",
		handler: async (_args, ctx) => {
			// Pi refuses to move while a run is active.
			if (!ctx.isIdle()) ctx.abort();
			await ctx.waitForIdle();

			const lastUser = ctx.sessionManager
				.getBranch()
				.findLast((entry) => entry.type === "message" && entry.message.role === "user");
			if (!lastUser) {
				ctx.ui.notify("Nothing to undo", "warning");
				return;
			}
			try {
				const { cancelled } = await ctx.navigateTree(lastUser.id, { summarize: false });
				// Pi reopens a session at its last entry, so write one here: without
				// it, a restart before the next message brings the undone one back.
				if (!cancelled) pi.appendEntry("undo", {});
			} catch (error) {
				ctx.ui.notify(`Could not undo: ${(error as Error).message}`, "error");
			}
		},
	});
}
