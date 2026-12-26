import type { Channel } from "./channels";
import type { Message } from "./messages";
import { messageWords } from "./messageWords";
import type { Project } from "./projects";
import { titleLimit } from "./ticketWords";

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
  const subject = message.text.replace(
    /^\s*(?:<@(?:(?:person|agent):[^>\s]+|channel)>[\s,:]*)+/,
    "",
  );
  return messageWords(
    { text: subject || message.text, mentions: message.mentions },
    { lines: "first", longest: titleLimit },
  );
}
