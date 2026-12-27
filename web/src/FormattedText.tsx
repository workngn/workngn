import { Fragment, memo, type ReactNode, useMemo, useState } from "react";
import { useCopyButton } from "./CopyLink";
import { Button, Disclosure, Mention } from "./design";
import { type Block, type Inline, readMessage } from "./formatting";
import type { Message } from "./messages";
import { messageWords } from "./messageWords";
import { TextLink } from "./PlaceLink";
import { showHidden } from "./showHidden";
import { TicketText } from "./TicketText";
import { showAboveBox } from "./useScrolling";

type Props = {
  text: string;
  /** A shortened preview already stripped of formatting. */
  literal?: boolean;
  /** The names of the people in the text. */
  mentions?: Message["mentions"];
  me?: string; // the ID of the person who reads it
  /** Shows the ticket where the text names one, such as APP-12, and what an address here leads to. */
  tickets?: boolean;
  /** Shows where links lead, but nobody can click them. For what an agent wrote. */
  plainLinks?: boolean;
};

/**
 * A message with its formatting. It is read again only when its text changes. Signs that nobody could
 * see are written out only here, after the reading, so they never change the formatting.
 * Each paragraph runs in the direction of its own words (see .text in styles.css), and so do lists.
 */
export const FormattedText = memo((props: Props) => {
  const { text, mentions, me, tickets, plainLinks = false } = props;
  const blocks = useMemo(
    () => (props.literal ? [] : readMessage(text)),
    [text, props.literal],
  );
  if (props.literal) return <p className="text">{text}</p>;
  const mention: Leaves["mention"] = (part) => {
    if (part.agent) {
      const agent = mentions?.find(({ id }) => id === part.agent);
      if (!agent) return part.typed;
      return <Mention kind="agent">@{agent.name}</Mention>;
    }
    if (!part.person) return <Mention kind="everyone">@channel</Mention>;
    const person = mentions?.find(({ id }) => id === part.person);
    if (!person) return part.typed; // nobody in this workspace
    const kind = person.id === me ? "me" : "person";
    return <Mention kind={kind}>@{person.name}</Mention>;
  };
  const words: Leaves["words"] = (typed) =>
    tickets ? <TicketText text={showHidden(typed)} /> : showHidden(typed);
  const leaves = { mention, words, plainLinks, names: tickets === true };
  if (!me) return showBlocks(blocks, leaves); // ticket descriptions and previews stay as they are
  // What a person wrote around a log stays in view.
  const content = showAll(blocks, (block) => {
    if (!isLong(block)) return showBlock(block, leaves);
    return (
      <LongPart name={block.label || "Code"} text={block.text}>
        {showBlock({ ...block, label: "" }, leaves)}
      </LongPart>
    );
  });
  const folded = blocks.filter(isLong).map((block) => linesOf(block.text));
  const left = folded.reduce((all, lines) => all - lines, linesOf(text));
  if (left <= mostLines) return content;
  const start = messageWords(
    { text, mentions },
    { lines: "first", longest: 60 },
  );
  return (
    <LongPart name={start} text={text}>
      {content}
    </LongPart>
  );
});

const mostLines = 100; // more than this fold, so a pasted log doesn't push everything else away
const linesOf = (text: string) => text.split("\n").length;
const isLong = (block: Block): block is Extract<Block, { kind: "code" }> =>
  block.kind === "code" && linesOf(block.text) > mostLines;

/** A line that opens a long text, with a button to copy it. */
function LongPart(props: { name: string; text: string; children: ReactNode }) {
  const text = showHidden(props.text);
  const [blocked, setBlocked] = useState(false);
  const { press, word, status } = useCopyButton(
    text,
    () => setBlocked(true),
    "Copy text",
  );
  return (
    <Disclosure
      name={`${showHidden(props.name)} (${linesOf(text)} lines)`}
      onToggle={({ currentTarget }) => {
        if (currentTarget.open) showAboveBox(currentTarget);
      }}
    >
      {blocked ? (
        <textarea
          aria-label="Text to copy"
          readOnly
          value={text}
          ref={(field) => field?.select()}
        />
      ) : (
        <Button kind="quiet" onClick={press}>
          {word}
        </Button>
      )}
      {status}
      {/* biome-ignore lint/a11y/noNoninteractiveTabindex: the keyboard must reach it to scroll */}
      <div className="long-message" tabIndex={0}>
        {props.children}
      </div>
    </Disclosure>
  );
}

/** How to show the smallest parts. */
type Leaves = {
  mention: (part: Extract<Inline, { kind: "mention" }>) => ReactNode;
  words: (typed: string) => ReactNode;
  plainLinks: boolean;
  /** Whether tickets and messages show their names. */
  names: boolean;
};

/** Parts have no name of their own, and they never move. So their place can be their key. */
function showAll<T>(parts: T[], show: (part: T) => ReactNode): ReactNode {
  return parts.map((part, place) => (
    // biome-ignore lint/suspicious/noArrayIndexKey: see above
    <Fragment key={place}>{show(part)}</Fragment>
  ));
}

const showBlocks = (blocks: Block[], leaves: Leaves) =>
  showAll(blocks, (block) => showBlock(block, leaves));
const showInline = (parts: Inline[], leaves: Leaves): ReactNode =>
  showAll(parts, (part) => showPart(part, leaves));

function showBlock(block: Block, leaves: Leaves) {
  switch (block.kind) {
    case "text":
      return <p className="text">{showInline(block.parts, leaves)}</p>;
    case "code":
      return (
        <>
          {block.label && (
            <p className="code-label">{showHidden(block.label)}</p>
          )}
          {/* biome-ignore lint/a11y/noNoninteractiveTabindex: the keyboard must reach it to scroll long lines */}
          <pre className="code" dir="ltr" tabIndex={0}>
            <code>{showHidden(block.text)}</code>
          </pre>
        </>
      );
    case "quote":
      return (
        <blockquote dir="auto">{showBlocks(block.blocks, leaves)}</blockquote>
      );
    case "list":
      return (
        <ul dir="auto">
          {showAll(block.items, (item) => (
            <li>{showBlocks(item, leaves)}</li>
          ))}
        </ul>
      );
    case "numbers": {
      const longest = Math.max(
        ...block.items.map((item) => item.number.length),
      );
      return (
        <ol
          dir="auto"
          style={{ paddingInlineStart: `max(1.75rem, ${longest + 1}ch)` }}
        >
          {showAll(block.items, (item) => showNumbered(item, leaves))}
        </ol>
      );
    }
  }
}

/** Browsers count by themselves and write "2." for "2)". So we give them the typed number. */
function showNumbered(
  { number, blocks }: { number: string; blocks: Block[] },
  leaves: Leaves,
) {
  return (
    <li
      value={Number.parseInt(number, 10)}
      style={{ listStyleType: `"${number} "` }}
    >
      {showBlocks(blocks, leaves)}
    </li>
  );
}

function showPart(part: Inline, leaves: Leaves): ReactNode {
  if (typeof part === "string") return leaves.words(part);
  switch (part.kind) {
    case "bold":
      return <strong>{showInline(part.parts, leaves)}</strong>;
    case "italics":
      return <em>{showInline(part.parts, leaves)}</em>;
    case "code":
      return <code dir="ltr">{showHidden(part.text)}</code>;
    case "mention":
      return leaves.mention(part);
    case "link":
      if (leaves.plainLinks) {
        const shown = showInline(part.parts, leaves);
        if (part.parts.length === 1 && part.parts[0] === part.address)
          return shown;
        return (
          <>
            {shown} <bdi className="quiet">({part.address})</bdi>
          </>
        );
      }
      return (
        <TextLink address={part.address} bare={leaves.names && isBare(part)}>
          {/* A link can't hold another one. */}
          {showInline(part.parts, { ...leaves, words: showHidden })}
          {part.site && (
            <>
              {" "}
              <bdi className="quiet">({part.site})</bdi>
            </>
          )}
        </TextLink>
      );
  }
}

/** Whether a link shows only its address, and no words that somebody chose for it. */
const isBare = ({ parts, address }: Extract<Inline, { kind: "link" }>) =>
  parts.length === 1 &&
  typeof parts[0] === "string" &&
  URL.parse(parts[0])?.href === address;
