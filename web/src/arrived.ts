import { fileNames, preview } from "./inbox";
import type { Message } from "./messages";

const most = 3;

/** What a screen reader says about new messages. More than a few at once are only counted. */
export function inWords(messages: Message[]): string[] {
  if (messages.length > most) return [`${messages.length} new messages`];
  return messages.map((message) => {
    const text = preview(message) || fileNames(message);
    if (message.answer)
      return `${message.answer.agent.name}, an agent: ${text}`;
    return message.notice ? text : `${message.author.name}: ${text}`;
  });
}
