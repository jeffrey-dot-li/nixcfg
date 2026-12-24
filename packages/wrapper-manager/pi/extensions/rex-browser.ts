import { accessSync, constants } from "node:fs";
import { delimiter, join } from "node:path";

/**
 * Lets programs that Pi runs on a remote machine open pages in the browser of
 * the computer in front of the user. `rex-open` does that, and forwards the
 * local port a sign-in comes back to, so logins finish without a tunnel.
 *
 * Rex should set this itself on Linux, but not every version does. The fish
 * config does the same for shells; Pi can be started without one. Setting it
 * here also reaches a Pi that was already running, with /reload.
 */
export default function rexBrowser() {
	if (process.platform !== "linux" || !process.env.REX_BLOCK || process.env.BROWSER) return;
	for (const dir of [...(process.env.PATH ?? "").split(delimiter), process.env.REX_BIN_DIR ?? ""]) {
		if (!dir) continue;
		try {
			const file = join(dir, "rex-open");
			accessSync(file, constants.X_OK);
			process.env.BROWSER = file;
			return;
		} catch {
			// Look further.
		}
	}
}
