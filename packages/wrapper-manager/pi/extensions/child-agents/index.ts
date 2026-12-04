import type { ExtensionAPI } from "@earendil-works/pi-coding-agent";
import { childAgent } from "./child.ts";
import { agentsRoot } from "./mailbox.ts";
import { parentAgent } from "./parent.ts";

/**
 * Child agents: ordinary Pi sessions a parent session starts and controls (see
 * child-agents-spec.md). A process started as a child (PI_AGENT_PARENT set) gets
 * reply_to_parent and the control channel; any other session gets the `agent`
 * tool, the /agents command and the footer count. Children do not get `agent`,
 * so there are no grandchildren.
 */
export default function childAgents(pi: ExtensionAPI): void {
	if (process.env.PI_AGENT_PARENT && process.env.PI_AGENT_ID && process.env.PI_AGENTS_DIR) {
		childAgent(pi);
		return;
	}
	parentAgent(pi, agentsRoot());
}
