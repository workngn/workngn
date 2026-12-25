import { Discard } from "./Discard";
import { Buttons, LongField, Note } from "./design";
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
