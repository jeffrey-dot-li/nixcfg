import { getMarkdownTheme } from "@earendil-works/pi-coding-agent";
import { Box, Markdown, Spacer, Text, type Component } from "@earendil-works/pi-tui";

type Theme = { fg(color: string, text: string): string; bg(color: string, text: string): string; bold(text: string): string };

const PREVIEW = 100;

function oneLine(text: unknown): string {
	const flat = String(text ?? "").replace(/\s+/g, " ").trim();
	return flat.length > PREVIEW ? `${flat.slice(0, PREVIEW - 1)}…` : flat;
}

export interface ReplyDetails {
	childId: string;
	name: string;
	message: string;
	final: boolean;
	ts: string;
}

/** A child's reply, styled like a user prompt so it is clear it started the turn. */
export function renderReply(details: ReplyDetails, theme: Theme): Component {
	const box = new Box(1, 1, (text) => theme.bg("userMessageBg", text));
	const kind = details.final ? theme.fg("success", "final") : theme.fg("dim", "update");
	box.addChild(new Text(`${theme.fg("accent", `⇠ ${theme.bold(details.name)}`)} ${kind}${theme.fg("dim", ` · ${details.childId}`)}`, 0, 0));
	box.addChild(new Spacer(1));
	box.addChild(new Markdown(details.message, 0, 0, getMarkdownTheme()));
	return box;
}

/** One line per agent call. */
export function agentCallLine(args: Record<string, unknown>, theme: Theme): string {
	const title = (icon: string, label: string) => theme.fg("toolTitle", `${icon} ${label}`);
	const dim = (text: string) => (text ? ` ${theme.fg("dim", text)}` : "");
	const who = String(args.id ?? args.name ?? "");
	switch (args.action) {
		case "spawn": {
			const extras = [args.model, args.thinking].filter(Boolean).join(" ");
			return `${title("⊕", `spawn ${String(args.name ?? "")}`.trim())}${extras ? dim(`(${extras})`) : ""}${theme.fg("dim", ":")} ${oneLine(args.task)}`;
		}
		case "send":
			return `${title("✉", `→ ${who}`)}${args.mode === "follow_up" ? dim("(follow-up)") : ""}${theme.fg("dim", ":")} ${oneLine(args.message)}`;
		case "list":
			return `${title("☰", "list agents")}${dim(who)}`;
		case "compact":
			return `${title("⟲", "compact")}${dim(who)}`;
		case "configure":
			return `${title("⚙", "configure")}${dim(`${who} ${[args.model, args.thinking].filter(Boolean).join(" ")}`.trim())}`;
		case "stop":
			return `${title("■", "stop")}${dim(who)}`;
		case "resume":
			return `${title("↻", `resume ${who}`.trim())}${args.message ? `${theme.fg("dim", ":")} ${oneLine(args.message)}` : ""}`;
		default:
			return title("▸", String(args.action ?? "agent"));
	}
}

export function renderAgentCall(args: Record<string, unknown>, theme: Theme, expanded: boolean): Component {
	let text = agentCallLine(args, theme);
	const body = args.action === "spawn" ? args.task : args.action === "send" || args.action === "resume" ? args.message : undefined;
	if (expanded && typeof body === "string" && body) text += `\n${body.split("\n").map((line) => `  ${line}`).join("\n")}`;
	return new Text(text, 0, 0);
}

/** Nothing on success, the error otherwise; everything when expanded. */
export function renderAgentResult(
	result: { content?: Array<{ type: string; text?: string }> },
	options: { expanded: boolean; isPartial: boolean },
	theme: Theme,
	isError: boolean,
): Component {
	const text = (result.content ?? []).filter((part) => part.type === "text").map((part) => part.text ?? "").join("\n").trim();
	if (options.isPartial || !text) return new Text("", 0, 0);
	if (options.expanded) return new Text(theme.fg(isError ? "error" : "dim", text), 0, 0);
	if (isError) return new Text(theme.fg("error", `  ↳ ${oneLine(text)}`), 0, 0);
	return new Text("", 0, 0);
}
