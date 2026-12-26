import { useCallback, useEffect, useRef, useState } from "react";
import { createAnswer } from "./answer";
import { type Kept, markOld } from "./lastSeen";
import { wasRefused, wasUnreachable } from "./replies";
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
 * "kept" is the copy of what this tab showed here last. It comes back while the server can't be
 * reached, and only then. The last result says up to when it was right, while it's
 * on the page.
 * "ask", "isProblem", "merge" and "kept" must stay the same between redraws.
 */
export function useAnswer<T>(
  ask: () => Promise<T>,
  isProblem: (answer: T) => boolean,
  merge: (old: T, next: T) => T = takeNext,
  part: "messages" | "list" = "list",
  kept?: Kept<T>,
) {
  const [answer] = useState(() => createAnswer(isProblem, merge));
  const [shown, setShown] = useState<T>();
  // A failed request can matter even when the previous answer stays on screen.
  const [failed, setFailed] = useState<{ ask: typeof ask; result: T }>();
  const [round, setRound] = useState(0);
  const [since, setSince] = useState<number>(); // up to when the copy on the page was right
  const refused = useRef(false); // what is shown may be from before the server refused it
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
      const noReply = wasUnreachable(result);
      const outcome = answer.take(ticket, result, noReply);
      if (outcome === "good") refused.current = false;
      if (wasRefused(result)) {
        refused.current = true;
        kept?.drop();
      }
      const copy = noReply ? kept?.find() : undefined;
      if (copy) answer.showOld(copy.value);
      setSince(answer.isOld() ? copy?.at : undefined);
      setShown(() => answer.shown());
      setFailed(outcome === "problem" ? { ask, result } : undefined);
      if (askAgain.current) askNow();
      else if (outcome === "problem") timer = window.setTimeout(askNow, pause);
    });
    return () => {
      left = true;
      window.clearTimeout(timer);
    };
  }, [answer, ask, round, kept]);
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
  useEffect(() => {
    if (shown === undefined || !answer.isGood() || refused.current) return;
    kept?.keep(shown);
  }, [answer, shown, kept]);
  useEffect(() => {
    if (!kept) return;
    const unwatch = kept.watch(() => {
      if (!answer.isOld() || kept.find()) return;
      answer.endOld();
      setSince(undefined);
      setShown(() => answer.shown());
    });
    return () => {
      unwatch();
      if (answer.isGood()) kept.leave();
    };
  }, [answer, kept]);
  useEffect(() => (since === undefined ? undefined : markOld(since)), [since]);
  const stale =
    failed?.ask === ask &&
    since === undefined &&
    shown !== undefined &&
    (part === "messages" || !isProblem(shown));
  useEffect(() => (stale ? markStale(part) : undefined), [stale, part]);
  return [
    shown,
    change,
    reload,
    failed?.ask === ask ? failed.result : undefined,
    since,
  ] as const;
}
