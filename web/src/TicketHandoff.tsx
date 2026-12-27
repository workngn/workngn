import { useEffect, useRef, useState } from "react";
import { flushSync } from "react-dom";
import { writeText } from "./CopyLink";
import { toolNames } from "./computers";
import { Button, Disclosure, LongField, Question } from "./design";
import { showHidden } from "./showHidden";
import { titleOf } from "./ticketWords";

export function ticketPrompt(number: string, title: string) {
  return `Review this ticket in the current project. Suggest a plan before making changes.\n\n${number} ${titleOf({ title })}`;
}

export function withDescription(text: string, description: string) {
  return `${text}\n\n${showHidden(description)}`;
}

const tools = `${toolNames.claude} or ${toolNames.codex}`;
const action = `Copy for ${tools}`;

type Props = { number: string; title: string; description?: string };

export function TicketHandoff(props: Props) {
  const button = useRef<HTMLButtonElement>(null);
  const [open, setOpen] = useState(false);
  if (open)
    return (
      <Preview
        {...props}
        close={() => {
          flushSync(() => setOpen(false));
          button.current?.focus();
        }}
      />
    );
  return (
    <div>
      <Button ref={button} kind="quiet" onClick={() => setOpen(true)}>
        {action}…
      </Button>
    </div>
  );
}

function Preview({
  number,
  title,
  description,
  close,
}: Props & { close: () => void }) {
  const field = useRef<HTMLTextAreaElement>(null);
  const card = useRef<HTMLFieldSetElement>(null);
  // Show the explanation too, while keeping the focused button in reach on short screens.
  useEffect(() => {
    card.current?.scrollIntoView({ block: "center" });
    card.current?.querySelector(":focus")?.scrollIntoView({ block: "nearest" });
  }, []);
  const [text, setText] = useState(() => ticketPrompt(number, title));
  const [added, setAdded] = useState(false);
  const [said, setSaid] = useState("");
  function edit(value: string) {
    setText(value);
    setSaid("");
  }
  async function copy() {
    if (!text.trim()) return;
    const copied = await writeText(text);
    if (field.current?.value !== text) return;
    if (!copied) {
      field.current.focus();
      field.current.select();
    }
    setSaid(
      copied
        ? "Copied."
        : "Copying was blocked. Copy the selected text yourself.",
    );
  }
  return (
    <Question
      ref={card}
      title={action}
      text={`Workngn only copies text. Remove private details first. Open ${tools} in your project’s terminal. Paste into the chat, never the shell. Your tool may send the text to its provider and charge you.`}
      afterDetail={
        <>
          <Disclosure name="Work in a separate Git checkout">
            <p>
              To keep edits apart, open a terminal in a Git project you trust.
              If your tool supports worktrees, type one of these commands before
              copying the ticket.
            </p>
            <ul>
              <li>
                <code>claude --worktree</code>
              </li>
              <li>
                <code>codex --worktree</code>
              </li>
            </ul>
            <p>
              Check the starting branch or commit and your account. Paste the
              reviewed text into the chat. If HEAD is detached, create a branch
              there. Commit your changes on a branch before removing the
              checkout.
            </p>
          </Disclosure>
          <LongField
            ref={field}
            label="Text to copy"
            rows={6}
            value={text}
            onChange={(event) => edit(event.target.value)}
          />
          {description && !added && (
            <Button
              onClick={() => {
                edit(withDescription(text, description));
                setAdded(true);
                field.current?.focus();
              }}
            >
              Add saved description
            </Button>
          )}
          <p role="status">{said}</p>
        </>
      }
      keep="Close preview"
      onKeep={close}
    >
      <Button aria-disabled={!text.trim()} onClick={copy}>
        Copy text
      </Button>
    </Question>
  );
}
