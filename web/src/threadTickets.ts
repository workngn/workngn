import type { Channel } from "./channels";
import { type Block, type Inline, readMessage } from "./formatting";
import type { Message } from "./messages";
import type { Project } from "./projects";

const titleLimit = 200; // characters, as on the server

/**
 * Whether threads there can become tickets at all. A conversation isn't in the list of channels, so
 * its threads never can: what people say there belongs in no project.
 */
export function takesTickets(channels: Channel[], channelId: string): boolean {
  return channels.some((one) => one.id === channelId && !one.archived);
}

/**
 * The projects that a thread can go to. The same people must see both: either both channels are
 * public, or the thread is in the project's home channel. The server checks it again.
 */
export function fittingProjects(
  projects: Project[],
  channels: Channel[],
  channelId: string,
): Project[] {
  const find = (id: string) => channels.find((channel) => channel.id === id);
  const from = find(channelId);
  if (!from || !takesTickets(channels, channelId)) return [];
  return projects.filter(({ homeChannelId }) => {
    if (homeChannelId === channelId) return true;
    const home = find(homeChannelId);
    return home && !home.archived && !home.private && !from.private;
  });
}

/** The project that the form starts with: the only one, or the only one at home in this channel. */
export function likelyProject(projects: Project[], channelId: string): string {
  const atHome = projects.filter((one) => one.homeChannelId === channelId);
  const [first, second] = atHome.length > 0 ? atHome : projects;
  return first && !second ? first.id : ""; // nobody should create it in a project they didn't notice
}

/** The first line of a message without its formatting, as the title of a ticket. */
export function titleFrom(message: Pick<Message, "text" | "mentions">): string {
  const names = new Map(message.mentions?.map(({ id, name }) => [id, name]));
  const subject = message.text.replace(
    /^\s*(?:<@(?:(?:person|agent):[^>\s]+|channel)>[\s,:]*)+/,
    "",
  );
  const text = (subject || message.text)
    .replaceAll("<@channel>", "@channel")
    .replace(
      /<@(?:person|agent):([^>\s]+)>/g,
      (_, id) => `@${names.get(id) ?? "someone"}`,
    );
  const line = firstLine(readMessage(text)).replace(/\s+/g, " ").trim();
  const letters = [...line]; // an emoji counts as one
  if (letters.length <= titleLimit) return line;
  const start = letters.slice(0, titleLimit - 1).join("");
  return `${start.replace(/\s+\S*$/, "")}…`; // no half words, unless it is all one word
}

function firstLine(blocks: Block[]): string {
  for (const block of blocks) {
    const line = lineOf(block);
    if (line) return line;
  }
  return "";
}

function lineOf(block: Block): string {
  switch (block.kind) {
    case "text":
      return firstOf(plain(block.parts));
    case "code":
      return firstOf(block.text);
    case "quote":
      return firstLine(block.blocks);
    case "list":
      return firstLine(block.items.flat());
    case "numbers":
      return firstLine(block.items.flatMap((item) => item.blocks));
  }
}

const firstOf = (text: string) =>
  text.split("\n").find((line) => line.trim() !== "") ?? "";

const plain = (parts: Inline[]): string =>
  parts
    .map((part) => {
      if (typeof part === "string") return part;
      if (part.kind === "code") return part.text;
      return part.kind === "mention" ? part.typed : plain(part.parts);
    })
    .join("");
