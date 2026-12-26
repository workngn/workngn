import { useCallback, useEffect, useRef, useState } from "react";
import { createAnswer } from "./answer";
import { useReturn } from "./useReturn";
import { markStale } from "./versionNotice";

const takeNext = <T>(_old: T, next: T) => next;
const pause = 3000; // milliseconds before asking again after a problem

/**
 * Keeps one answer from the server up to date. It asks at the start, when the person
 * comes back to this tab, after "reload", and again after a problem. A good answer stays
 * on the page while newer questions fail. "merge" can combine it with the next one.
 * "reload" never interrupts a question. It asks once more after it, however often it's called.
 * Otherwise news that comes faster than the answers would keep every answer off the page.
 * "ask", "isProblem" and "merge" must stay the same functions between redraws.
 */
export function useAnswer<T>(
  ask: () => Promise<T>,
  isProblem: (answer: T) => boolean,
  merge: (old: T, next: T) => T = takeNext,
  part: "messages" | "list" = "list",
) {
  const [answer] = useState(() => createAnswer(isProblem, merge));
  const [shown, setShown] = useState<T>();
  // A failed request can matter even when the previous answer stays on screen.
  const [failed, setFailed] = useState<{ ask: typeof ask; result: T }>();
  const [round, setRound] = useState(0);
  const asking = useRef(false);
  const askAgain = useRef(false);

  // biome-ignore lint/correctness/useExhaustiveDependencies: a new round asks again
  useEffect(() => {
    let timer: number | undefined;
    let left = false;
    asking.current = true;
    askAgain.current = false;
    const ticket = answer.ask();
    ask().then((result) => {
      if (left) return;
      asking.current = false;
      const outcome = answer.take(ticket, result);
      setShown(() => answer.shown());
      setFailed(outcome === "problem" ? { ask, result } : undefined);
      if (askAgain.current) askNow();
      else if (outcome === "problem") timer = window.setTimeout(askNow, pause);
    });
    return () => {
      left = true;
      window.clearTimeout(timer);
    };
  }, [answer, ask, round]);
  const askNow = useCallback(() => setRound((n) => n + 1), []);
  const reload = useCallback(() => {
    if (asking.current) askAgain.current = true;
    else askNow();
  }, [askNow]);
  // The computer may have slept. Then the running question may never be answered.
  useReturn(askNow);

  /** Changes the answer to something the page already knows, such as a new sign-in. */
  const change = useCallback(
    (make: (old: T | undefined) => T | undefined) => {
      answer.change(make);
      setShown(() => answer.shown());
    },
    [answer],
  );
  const stale =
    failed?.ask === ask &&
    shown !== undefined &&
    (part === "messages" || !isProblem(shown));
  useEffect(() => (stale ? markStale(part) : undefined), [stale, part]);
  return [
    shown,
    change,
    reload,
    failed?.ask === ask ? failed.result : undefined,
  ] as const;
}
