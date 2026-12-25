import {
  createContext,
  type ReactNode,
  useCallback,
  useEffect,
  useRef,
  useState,
} from "react";
import { inWords } from "./arrived";
import type { History } from "./messages";
import type { Outbox } from "./outbox";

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
  const [said, say] = useLog();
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
    if (fresh.length > 0) say(...inWords(fresh));
  }, [history, me, openThread, say]);
  return <Log name="Just arrived" said={said} />;
}

export const Say = createContext<(text: string) => void>(() => {});

/** One log for the writer, even when a reply appears in two lists. */
export function Confirmations({
  outbox,
  children,
}: {
  outbox: Outbox;
  children: ReactNode;
}) {
  const [said, say] = useLog();
  useEffect(() => outbox.onSent(() => say("Message sent.")), [outbox, say]);
  return (
    <Say value={say}>
      {children}
      <Log name="Your actions" said={said} />
    </Say>
  );
}

function useLog() {
  const [said, setSaid] = useState<string[]>([]);
  const say = useCallback(
    (...lines: string[]) => setSaid((old) => [...old, ...lines]),
    [],
  );
  useEffect(() => {
    if (said.length === 0) return;
    const timer = window.setTimeout(() => setSaid([]), short);
    return () => window.clearTimeout(timer);
  }, [said]);
  return [said, say] as const;
}

function Log({ name, said }: { name: string; said: string[] }) {
  return (
    <div className="w-hidden-text" role="log" aria-label={name}>
      {said.map((text, i) => (
        // biome-ignore lint/suspicious/noArrayIndexKey: they are only added at the end
        <p key={i}>{text}</p>
      ))}
    </div>
  );
}
