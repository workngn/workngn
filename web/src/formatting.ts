import { Hooks, Lexer, type Token, Tokenizer, type Tokens } from "marked";

/** A piece of a line. A string is plain text. */
export type Inline =
  | string
  | { kind: "bold" | "italics"; parts: Inline[] }
  | { kind: "code"; text: string }
  | { kind: "mention"; person?: string; agent?: string; typed: string } // without both, it's everyone
  | {
      kind: "link";
      address: string;
      parts: Inline[];
      /** Where it really goes, if its name looks like another address. */
      site: string | undefined;
    };

/** A part of a message with its own place on the page. */
export type Block =
  | { kind: "text"; parts: Inline[] }
  | { kind: "code"; label: string; text: string }
  | { kind: "quote"; blocks: Block[] }
  | { kind: "list"; items: Block[][] }
  | { kind: "numbers"; items: { number: string; blocks: Block[] }[] }; // "2." or "2)", as typed

const maxDepth = 10; // parts inside each other. Anything deeper stays plain text
const schemes = ["http:", "https:", "mailto:"];

// A channel shows fifty messages at once, so none of them may take long. A message that goes over
// one of these limits is shown as plain text, all of it. Even long real messages stay far below.
const maxSearch = 120_000; // characters the library looks through, from each sign to its partner
const maxParts = 1000; // such as a bold word or an item of a list, because drawing takes time too
let searched = 0; // in the message that is being read

// 20 signs for lists and quotes in front of one line. Nobody means that, and thousands of them
// keep the library busy for a long time. A line such as "- - - -" is fine.
const crowded =
  /^(?![-* \t]*$)[ \t]*(?:(?:[-+*]|\d{1,9}[.)])[ \t]+|>[ \t]*){20}/m;

/**
 * Splits a message into the parts we show. The marked library finds the parts, and this file
 * decides which ones count. Everything else stays text, exactly as it was typed.
 */
export function readMessage(text: string): Block[] {
  const typed = text.replace(/\r\n?/g, "\n");
  const plain: Block[] = [{ kind: "text", parts: findMentions([typed]) }];
  if (crowded.test(typed)) return plain;
  try {
    searched = 0;
    // The library compares each line with many patterns.
    countSearch(50 * typed.split("\n").length);
    const blocks = readBlocks(splitBlocks(typed));
    return countParts(blocks) > maxParts ? plain : blocks;
  } catch {
    return plain; // too much to search, or the library itself gave up
  }
}

function countParts(parts: (Block | Inline)[]): number {
  let count = 0;
  for (const part of parts) {
    if (typeof part === "string") continue;
    count++;
    if ("parts" in part) count += countParts(part.parts);
    else if (part.kind === "quote") count += countParts(part.blocks);
    else if (part.kind === "list")
      for (const item of part.items) count += 1 + countParts(item);
    else if (part.kind === "numbers")
      for (const { blocks } of part.items) count += 1 + countParts(blocks);
  }
  return count;
}

const options = () => ({
  gfm: true,
  hooks: new WordHooks(),
  tokenizer: new LimitedTokenizer(),
});
const splitBlocks = (text: string): Token[] =>
  new Lexer(options()).blockTokens(text, []);
function splitInline(text: string) {
  countUnclosed(text);
  return Lexer.lexInline(text, options());
}

function countSearch(characters: number) {
  searched += characters;
  if (searched > maxSearch) throw new Error("Too much to search");
}

/**
 * The library looks for links and code once before it asks our tokenizer. Without an end, it
 * looks through the rest of the text: for each "[", and for each backtick in a row.
 */
function countUnclosed(text: string) {
  const lastBracket = text.lastIndexOf("]");
  for (const { index } of text.matchAll(/\[/g)) {
    const end = index < lastBracket ? text.indexOf("]", index) : text.length;
    countSearch(end - index);
  }
  const last = new Map<number, number>(); // where the last row of each length is
  for (const { 0: row, index } of text.matchAll(/`+/g))
    last.set(row.length, index);
  for (const { 0: row, index } of text.matchAll(/(?:\\[^\w\s])+|`+/g)) {
    if (row.startsWith("\\")) continue; // a backslash keeps a backtick from starting code
    if ((last.get(row.length) ?? 0) <= index)
      countSearch(row.length * (text.length - index));
  }
}

// Letters and numbers. Not in languages without spaces between words, where every sign would be
// inside a word.
const letter =
  "(?![\\p{scx=Han}\\p{scx=Hira}\\p{scx=Kana}\\p{scx=Thai}\\p{scx=Laoo}\\p{scx=Khmr}\\p{scx=Mymr}])[\\p{L}\\p{M}\\p{N}]";
const starsInWord = new RegExp(`(?<=${letter})\\*+(?=${letter})`, "gu");
// Stars that stand for any name, as in src/**/*.ts, C:\logs\*error* and test*.ts. Two stars in front of a word
// are bold, also after a slash.
const wildcards =
  /(?<=[/\\])(?:\*(?!\*)|\*+(?=[\s./\\]|$))|(?<!\S)\*+(?=[./])|(?<!\*)\*(?=\.\w)/g;

class WordHooks extends Hooks {
  // The library asks which signs it should ignore. Stars inside a word or number, as in 2*3*4,
  // those in a file pattern, and the first arm of ¯\_(ツ)_/¯ become letters here. This changes
  // only its private copy.
  override emStrongMask(text: string) {
    return text
      .replace(starsInWord, (stars) => "a".repeat(stars.length))
      .replace(wildcards, (stars) => "a".repeat(stars.length))
      .replaceAll("¯_", "¯a");
  }
}

/**
 * Where the plain lines below a list start. One between two points stays in the list, and so does
 * a line that starts with a space.
 */
function endOfList(text: string) {
  let end: number | undefined;
  for (const { 0: line, index } of text.matchAll(/[^\n]*\n?/g)) {
    if (/^(?:[-+*]|\d{1,9}[.)])(?:\s|$)/.test(line)) end = undefined;
    else if (!line.trim()) {
      if (end !== undefined) return end;
    } else if (/^\S/.test(line)) end ??= index;
  }
  return end;
}

class LimitedTokenizer extends Tokenizer {
  depth = 0;

  // Without a limit, thousands of ">" in a row are too much for the library.
  override blockquote(src: string) {
    // Only lines with a ">". The library would also take the lines below, so an answer would
    // become a part of the quote.
    const quoted = /^(?: {0,3}>[^\n]*(?:\n|$))+/.exec(src)?.[0];
    if (!quoted) return undefined;
    return this.oneDeeper(() => super.blockquote(quoted));
  }
  // The library would take a plain line below a list into its last point, although it was typed on
  // a line of its own.
  override list(src: string) {
    // A dash can be the first cell of a row. A run of dash-tab lines alone is a list.
    if (src.startsWith("-\t")) {
      const previous = this.lexer.state.lastToken?.raw ?? "";
      if (
        /\t[^\t\n]*\n$/.test(previous) ||
        /^(?:-\t[^\n]*\n)+(?!-\t)[^\n]*\t/.test(src)
      )
        return undefined;
    }
    const listed = src.slice(0, endOfList(src));
    if (!/^\d{1,9}[.)] /.test(listed))
      return this.oneDeeper(() => super.list(listed));

    // Some editors indent nested blocks by two spaces instead of aligning them with the text.
    // Move their contents along with them.
    let extra = 0;
    let moves = false;
    const added: { index: number; extra: number }[] = [];
    const aligned = listed.replace(
      /^\d{1,9}[.)] |^ {2}(?=[^\n])/gm,
      (prefix, index) => {
        if (prefix !== "  ") {
          extra = prefix.length - 2;
          moves = false;
          return prefix;
        }
        moves ||= /^(?:[-+*][ \t]|>|```|~~~)/.test(
          listed.slice(index + 2, index + 5),
        );
        if (!moves) return prefix;
        added.push({ index, extra });
        return prefix + " ".repeat(extra);
      },
    );
    const list = this.oneDeeper(() => super.list(aligned));
    // The lexer advances by raw.length. Leave the text after the list untouched.
    if (list && added.length) {
      let end = list.raw.length;
      for (const { index, extra } of added) {
        if (index >= end) break;
        end -= extra;
      }
      list.raw = listed.slice(0, end);
    }
    return list;
  }
  override emStrong(...args: Parameters<Tokenizer["emStrong"]>) {
    const [src, masked] = args;
    if (!/^[*_]/.test(src)) return undefined;
    if (masked.at(-src.length) !== src[0]) return undefined; // see WordHooks
    // The library says the same about snake_case, so there's nothing to search.
    const before = masked[masked.length - src.length - 1] ?? "";
    if (src[0] === "_" && /[\p{L}\p{N}]/u.test(before)) return undefined;
    return this.search(src, /^(?:\*{1,9}[^\s*]|_{1,9}[^\s_])/, () =>
      this.oneDeeper(() => super.emStrong(...args)),
    );
  }
  override link(src: string) {
    return this.search(src, /^!?\[[^\]]*\]\(|^!?\[[^\]]*\[/, () =>
      this.oneDeeper(() => super.link(src)),
    );
  }
  override url(src: string) {
    const link = super.url(src);
    if (!link?.raw.endsWith("]")) return link;
    // A bracket that was opened before the address closes behind it, and isn't part of it.
    let extra = link.raw.split("]").length - link.raw.split("[").length;
    let end = link.raw.length;
    for (; extra > 0 && link.raw[end - 1] === "]"; extra--) end--;
    return end < link.raw.length ? super.url(src.slice(0, end)) : link;
  }
  override codespan(src: string) {
    return this.search(src, /^`/, () => super.codespan(src));
  }
  override tag(src: string) {
    return this.search(src, /^<[!?/a-z]/i, () => super.tag(src));
  }
  // Each piece of text costs time too. The library looks for an email address in its first word.
  override inlineText(src: string) {
    const word = /^[^\n][\w.!#$%&'*+/=?^`{|}~-]*/.exec(src)?.[0] ?? "";
    countSearch(50 + word.length);
    return super.inlineText(src);
  }
  /** Without a partner, a sign makes the library look through all the text after it. */
  private search<T extends { raw: string }>(
    src: string,
    opens: RegExp,
    read: () => T | undefined,
  ) {
    if (!opens.test(src)) return undefined;
    const found = read();
    countSearch((found?.raw ?? src).length);
    return found;
  }
  private oneDeeper<T>(read: () => T) {
    if (this.depth >= maxDepth) return undefined;
    this.depth++;
    try {
      return read();
    } finally {
      this.depth--;
    }
  }

  // A line under a text would make the text a heading, and "[1]: address" would disappear.
  // We want neither, and no tables or crossed-out text. So the library shouldn't look for them.
  override br() {
    return undefined;
  }
  override table() {
    return undefined;
  }
  override lheading() {
    return undefined;
  }
  override def() {
    return undefined;
  }
  override del() {
    return undefined;
  }
}

/**
 * Text that follows other text becomes one block, with the empty lines between them. So a
 * message without formatting looks exactly as it was typed.
 */
function readBlocks(tokens: Token[]): Block[] {
  const blocks: Block[] = [];
  let texts: Token[] = [];
  const endText = () => {
    const parts = findMentions(readTexts(texts));
    if (parts.length > 0) blocks.push({ kind: "text", parts });
    texts = [];
  };
  for (const token of tokens) {
    const block = readBlock(token);
    if (!block) {
      texts.push(token);
      continue;
    }
    endText();
    blocks.push(block);
  }
  endText();
  return blocks;
}

/** A list, quote or block of code. Without content, such as a single "-", it's only text. */
function readBlock(token: Token): Block | undefined {
  switch (token.type) {
    case "code": {
      const { codeBlockStyle, lang = "", text } = token as Tokens.Code;
      if (codeBlockStyle === "indented" || !(lang || text)) return undefined;
      return { kind: "code", label: lang, text };
    }
    case "blockquote": {
      const blocks = readBlocks((token as Tokens.Blockquote).tokens);
      return blocks.length > 0 ? { kind: "quote", blocks } : undefined;
    }
    case "list": {
      const list = token as Tokens.List;
      const items = list.items.map((item) => readBlocks(item.tokens));
      if (items.every((item) => item.length === 0)) return undefined;
      if (!list.ordered) return { kind: "list", items };
      const numbers = items.map((blocks, index) => {
        const typed = list.items[index]?.raw.trimStart() ?? "";
        return { number: /^\d+[.)]/.exec(typed)?.[0] ?? "", blocks };
      });
      return { kind: "numbers", items: numbers };
    }
  }
}

/** Uses "raw", what was typed, because the library removes spaces from its other version. */
function readTexts(tokens: Token[]): Inline[] {
  const typed = tokens.map((token) => token.raw);
  // The empty lines around a block belong to nobody.
  while (typed.length > 0 && !typed[0]?.trim()) {
    typed.shift();
    tokens = tokens.slice(1);
  }
  while (typed.length > 0 && !typed.at(-1)?.trim()) typed.pop();
  if (typed.length > 0) typed.push((typed.pop() ?? "").trimEnd());
  return typed.flatMap((text, index) => {
    const type = tokens[index]?.type;
    const formatted = type === "paragraph" || type === "text";
    if (!formatted) return text;
    const parts = splitInline(text);
    return readInline(parts, 0, usefulBackslashes(text, parts));
  });
}

/** "at" is the place of the first token in the text, and "useful" are the backslashes to hide. */
function readInline(
  tokens: Token[],
  at: number,
  useful: Set<number>,
  inLink = false,
): Inline[] {
  const parts = places(tokens, at).map(([token, place]): Inline => {
    const inside = (link = inLink) =>
      readInline(inner(token), place + signsBefore(token), useful, link);
    switch (token.type) {
      case "strong":
        return { kind: "bold", parts: inside() };
      case "em":
        return { kind: "italics", parts: inside() };
      case "codespan":
        return { kind: "code", text: token.text };
      case "link": {
        // Browsers can't show a link inside another link.
        const url = inLink ? undefined : linkTarget(token);
        if (!url) return token.raw;
        const parts = inside(true);
        const name = textOf(parts);
        if (!visible(name) || turnsText.test(name)) return token.raw;
        const site = hiddenSite(name, url);
        return { kind: "link", address: url.href, parts, site };
      }
      case "escape":
        return useful.has(place) ? token.text : token.raw;
      default:
        return token.raw;
    }
  });
  return findMentions(parts);
}

// The same as in internal/messages/mentions.go, which decides who is told.
export const mentionPattern =
  /<@person:([0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12})>|<@agent:([0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12})>|<@channel>/g;

/** Match names for display, including short IDs. Only mentionPattern decides who is mentioned. */
export const displayMention = /<@(?:(?:person|agent):([^>\s]+)|channel)>/g;

/** The library can cut text anywhere, so this looks at pieces that follow each other as one. */
function findMentions(parts: Inline[]): Inline[] {
  const found: Inline[] = [];
  let text = "";
  const endText = () => {
    let from = 0;
    for (const match of text.matchAll(mentionPattern)) {
      const { 0: typed, 1: person, 2: agent, index } = match;
      if (index > from) found.push(text.slice(from, index));
      found.push({
        kind: "mention",
        typed,
        ...(person && { person }),
        ...(agent && { agent }),
      });
      from = index + typed.length;
    }
    if (from < text.length) found.push(text.slice(from));
    text = "";
  };
  for (const part of parts) {
    if (typeof part === "string") {
      text += part;
      continue;
    }
    endText();
    found.push(part);
  }
  endText();
  return found;
}

const inner = (token: Token): Token[] => (token as Tokens.Generic).tokens ?? [];

/** Each token with its place in the text. */
function places(tokens: Token[], at: number): [Token, number][] {
  let place = at;
  return tokens.map((token) => {
    const own = place;
    place += token.raw.length;
    return [token, own];
  });
}

/** How many signs stand in front of the text inside: "**" for bold, "[" for a link. */
function signsBefore(token: Token) {
  if (token.type === "strong") return 2;
  return token.type === "em" || token.raw.startsWith("[") ? 1 : 0;
}

/**
 * The places of the backslashes that keep a sign from formatting. We find them by reading the
 * text without any backslash. Others stay, so that C:\_build doesn't change.
 */
function usefulBackslashes(text: string, tokens: Token[]): Set<number> {
  // In \\, the first keeps nothing from formatting. Commas take their place while we look.
  const found = findPlaces(tokens, (token, place) =>
    token.type === "escape" ? [place] : [],
  );
  if (found.length === 0) return new Set();
  const letters = text.split("");
  for (const place of findPlaces(tokens, (token, place) =>
    token.raw === "\\\\" ? [place, place + 1] : [],
  ))
    letters[place] = ",";
  const clean = letters.join("");
  let without = "";
  let end = 0;
  for (const place of found) {
    without += clean.slice(end, place);
    end = place + 1;
  }
  without += clean.slice(end);
  const signs = new Set(findPlaces(splitInline(without), signPlaces));
  return new Set(
    // Each backslash before this one moved the sign one place to the left.
    found.filter(
      (place, before) =>
        // The backslash after a drive letter is always part of the path.
        !/\b[A-Za-z]:$/.test(text.slice(Math.max(0, place - 3), place)) &&
        (signs.has(place - before) || startsBlock(text, place)),
    ),
  );
}

function findPlaces(
  tokens: Token[],
  find: (token: Token, place: number) => number[],
  at = 0,
): number[] {
  return places(tokens, at).flatMap(([token, place]) => [
    ...find(token, place),
    ...findPlaces(inner(token), find, place + signsBefore(token)),
  ]);
}

/** Where the signs are that format, such as the four stars of **bold**. */
function signPlaces(token: Token, place: number): number[] {
  const { raw } = token;
  if (token.type === "codespan")
    return [...raw].flatMap((sign, index) =>
      sign === "`" ? [place + index] : [],
    );
  const formats =
    token.type === "strong" ||
    token.type === "em" ||
    (token.type === "link" && linkTarget(token));
  if (!formats) return [];
  const before = signsBefore(token);
  const inside = inner(token).reduce((sum, { raw }) => sum + raw.length, 0);
  return Array.from({ length: raw.length }, (_, index) => index)
    .filter((index) => index < before || index >= before + inside)
    .map((index) => place + index);
}

/** Whether a line would start a list, a quote or code without this backslash. */
function startsBlock(text: string, place: number) {
  // Only these can be in front. They are 13 characters at most, with the new line.
  const near = text.slice(Math.max(0, place - 13), place);
  const before = /(?:^|\n)( {0,3}\d{0,9})$/.exec(near)?.[1];
  if (before === undefined) return false;
  const start = place - before.length;
  const [line = ""] = text.slice(start).split("\n", 1);
  const without = line.replace("\\", "");
  // Some signs mean nothing directly below other text.
  const above = start > 0 ? "a\n" : "";
  return splitBlocks(above + without).some(hasContent);
}

/** Like readBlock, but only a quick look. Reading it all would take too long for each backslash. */
function hasContent(token: Token) {
  if (token.type === "list")
    return (token as Tokens.List).items.some((item) => item.text.trim());
  if (token.type === "blockquote")
    return !!(token as Tokens.Blockquote).text.trim();
  return token.type === "code" && !!readBlock(token);
}

/** Where a link goes, if it may open. A title would only appear with a mouse, so we show it all. */
function linkTarget(token: Token): URL | undefined {
  const { href, title } = token as Tokens.Link;
  return title ? undefined : safeAddress(href);
}

/** The browser itself reads the address, so we can't disagree about where it goes. */
function safeAddress(typed: string) {
  const url = URL.parse(typed);
  return url && schemes.includes(url.protocol) ? url : undefined;
}

export const textOf = (
  parts: Inline[],
  words = (text: string) => text,
  code = (text: string) => text,
): string =>
  parts
    .map((part) => {
      if (typeof part === "string") return words(part);
      if (part.kind === "mention") return words(part.typed);
      return part.kind === "code"
        ? code(part.text)
        : textOf(part.parts, words, code);
    })
    .join("");

/** Without characters that nobody can see. */
const visible = (text: string) =>
  text.replace(/[\p{C}\p{Default_Ignorable_Code_Point}\u2800]/gu, "").trim();

// Signs that let text run the other way, so that it can look like another address.
const turnsText = /[\u061c\u200e\u200f\u202a-\u202e\u2066-\u2069]/;

// Only words and the usual signs between them. A dot or colon must be at the end of a word.
const plainName =
  /^(?:[\p{L}\p{M}\p{N}\p{Extended_Pictographic}\p{RI} ,;!?'"“”‘’«»()&+=#%$€*_~`…–—、，！？；「」『』（）-]|\u200c|\u200d|\ufe0f|[.:。：](?=[. )"'”’]|$)|(?<!\/)\/(?!\/))*$/u;
// Letters of two alphabets in one word, because some of them look the same.
const mixedWord = new RegExp(
  `\\p{Script=Latin}[^ ]*(?![0-9\\p{Script=Latin}])${letter}|(?![0-9\\p{Script=Latin}])${letter}[^ ]*\\p{Script=Latin}`,
  "u",
);

/**
 * Where a link really goes, unless its name can't mislead: it is made of plain words, or it is
 * the site itself, letter by letter. Browsers write unusual letters in a site as "xn--...".
 */
function hiddenSite(typed: string, url: URL): string | undefined {
  const name = typed.trim().normalize("NFC");
  if (plainName.test(name) && !mixedWord.test(name)) return undefined;
  if (url.protocol === "mailto:") {
    const more = [...url.searchParams.keys()].some((key) =>
      /^(?:to|cc|bcc)$/i.test(key),
    );
    const site = url.pathname + (more ? url.search : "");
    const named = name.replace(/^mailto:/i, "").replace(/\?.*/, "");
    return named.toLowerCase() === site.toLowerCase() ? undefined : site;
  }
  const [, named = ""] =
    /^(?:https?:\/\/)?([^/?#\s]+)(?:[/?#]\S*)?$/i.exec(name) ?? [];
  return named.toLowerCase() === url.host ? undefined : url.host;
}
