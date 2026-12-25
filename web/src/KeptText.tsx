import { Discard } from "./Discard";
import { Button, Buttons, CopyButton, LongField, Note } from "./design";
import type { Typed } from "./unsaved";

type Props = { texts: readonly Typed[]; onDiscard: () => void };

/** What someone had typed in forms when their page closed, so that they can copy it. */
export function KeptText({ texts, onDiscard }: Props) {
  if (texts.length === 0) return null;
  return (
    <section className="stack kept-text" aria-label="Text you didn't save">
      <Note>
        You typed this before this page closed, and it wasn't saved. Copy what
        you still need.
      </Note>
      {texts.map(({ label, text }, index) => (
        // biome-ignore lint/suspicious/noArrayIndexKey: the list never changes its order
        <LongField key={index} label={label} readOnly value={text} rows={2} />
      ))}
      <Buttons>
        <Discard
          key={texts.length}
          label="Discard text"
          question={`Discard ${texts.length} unsaved ${texts.length === 1 ? "text" : "texts"}?`}
          keep="Keep text"
          onDiscard={onDiscard}
        />
      </Buttons>
    </section>
  );
}

/** The edit box above still holds the person's own words. */
export function KeptEdit(props: {
  original: string;
  changed?: boolean; // Two people can have the same name.
  text: string;
  onDiscard: () => void;
}) {
  const changed = props.changed ?? props.text !== props.original;
  if (!changed) return null;
  return (
    <>
      <Note kind="problem">
        This message was deleted while you were changing it. Your text is still
        here, so you can copy it.
      </Note>
      <Buttons>
        <CopyButton button name="text" text={props.text} />
        <Button onClick={props.onDiscard}>Discard my text</Button>
      </Buttons>
    </>
  );
}
