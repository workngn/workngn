import type { Message } from "./messages";
import { messageWords, shorten } from "./messageWords";
import { nameInList } from "./people";

const most = 3;

/** What a screen reader says about new messages. More than a few at once are only counted. */
export function inWords(messages: Message[]): string[] {
  if (messages.length > most) return [`${messages.length} new messages`];
  return messages.map((message) => {
    // Only the first lines, because nobody can skip through what is read out.
    const lines = messageWords(message, { lines: "keep" });
    const text = shorten(lines, 400, "…", 6).replace(/\s+/g, " ").trim();
    if (message.answer)
      return `${nameInList(message.answer.agent.name)}, an agent: ${text}`;
    return message.notice
      ? text
      : `${nameInList(message.author.name)}: ${text}`;
  });
}
