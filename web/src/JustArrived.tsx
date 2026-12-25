import { useEffect, useRef, useState } from "react";
import { inWords } from "./arrived";
import type { History } from "./messages";

type Props = {
  history: History | undefined;
  me: string;
  /** The thread beside the list. It says its replies itself. */
  openThread?: string | undefined;
};
const short = 10_000; // milliseconds until what was said goes away

/**
 * Tells a screen reader what others just wrote. The list itself can't do that: it would also read
 * out earlier messages when they load, and every edit and emoji.
 */
export function JustArrived({ history, me, openThread }: Props) {
  const last = useRef<number>(undefined);
  const [said, setSaid] = useState<string[]>([]);
  useEffect(() => {
    if (!history) return;
    const before = last.current;
    last.current = Math.max(before ?? 0, history.messages.at(-1)?.number ?? 0);
    if (before === undefined) return; // it just opened
    const fresh = history.messages.filter(
      ({ number, author, answer, threadId }) =>
        number > before &&
        (author.id !== me || answer) &&
        (!threadId || threadId !== openThread),
    );
    if (fresh.length > 0) setSaid((old) => [...old, ...inWords(fresh)]);
  }, [history, me, openThread]);
  useEffect(() => {
    if (said.length === 0) return;
    const timer = window.setTimeout(() => setSaid([]), short);
    return () => window.clearTimeout(timer);
  }, [said]);
  return (
    <div className="w-hidden-text" role="log" aria-label="Just arrived">
      {said.map((text, i) => (
        // biome-ignore lint/suspicious/noArrayIndexKey: they are only added at the end
        <p key={i}>{text}</p>
      ))}
    </div>
  );
}
