import { type Block, displayMention, readMessage, textOf } from "./formatting";
import type { Message } from "./messages";
import { showHidden } from "./showHidden";

export type PreviewMessage = {
  text: string;
  mentions?: Message["mentions"];
  files?: readonly { name: string }[];
};

export const fileNames = ({ files = [] }: PreviewMessage) =>
  files.map(({ name }) => name).join(", ");

type Options = {
  lines?: "keep" | "first" | "join";
  longest?: number;
};

/** Read the whole message before cutting it. A link or code can end far beyond the preview. */
export function messageWords(
  message: PreviewMessage,
  { lines = "join", longest }: Options = {},
) {
  const first = lines === "first";
  const names = new Map(message.mentions?.map(({ id, name }) => [id, name]));
  const tidy = (text: string) =>
    first ? text.replace(/[^\S\n]+/g, " ") : text;
  const named = (text: string) =>
    tidy(text).replace(displayMention, (typed, id) => {
      if (!id) return "@channel";
      const name = names.get(id);
      return name ? `@${name}` : first ? "@someone" : typed;
    });

  function words(blocks: Block[]): string {
    return blocks
      .map((block) => {
        switch (block.kind) {
          case "text":
            return textOf(block.parts, named, tidy);
          case "code":
            // A title starts with the code itself, not the language above it.
            return block.label && !first
              ? `${block.label}\n${block.text}`
              : tidy(block.text);
          case "quote":
            return words(block.blocks);
          case "list":
            return block.items.map(words).join("\n");
          default: // numbered list
            return block.items
              .map(
                (item) => (first ? "" : `${item.number} `) + words(item.blocks),
              )
              .join("\n");
        }
      })
      .join("\n");
  }

  let text = message.text.trim()
    ? showHidden(words(readMessage(message.text)))
    : fileNames(message);
  if (first)
    text =
      text
        .split("\n")
        .find((line) => line.trim())
        ?.trim() ?? "";
  if (lines === "join") text = text.replace(/\s+/g, " ").trim();
  return longest === undefined ? text : shorten(text, longest);
}

const signs = new Intl.Segmenter();

/** Limits count code points, as on the server. Back up to a whole grapheme, then a whole word. */
export function shorten(
  text: string,
  longest: number,
  ending = "…",
  lines?: number,
) {
  const shown = lines ? text.split("\n", lines).join("\n") : text;
  const letters = [...shown];
  if (shown === text && letters.length <= longest) return text;
  const limit = letters
    .slice(0, Math.max(0, longest - ending.length))
    .join("").length;
  return wholeStart(shown, limit) + ending;
}

/** The last complete word before a UTF-16 offset, also used by search. */
export function wholeStart(shown: string, limit: number) {
  const end = signs.segment(shown).containing(limit)?.index ?? limit;
  let start = shown.slice(0, end);
  if (/\S/.test(shown[end] ?? "")) start = start.replace(/\s+\S*$/, "");
  return start.trimEnd();
}
