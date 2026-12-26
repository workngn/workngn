type Change<T> = (old: T | undefined) => T | undefined;

/**
 * Holds one answer from the server, and the changes the page hears about while it asks again.
 * An answer may have been written just before such a change, so the change is made once more
 * on top of it. That's why changes must give the same result when they are made twice.
 */
export function createAnswer<T>(
  isProblem: (answer: T) => boolean,
  merge: (old: T, next: T) => T,
) {
  let shown: T | undefined;
  let before: { answer: T | undefined } | undefined; // what was shown when we asked
  let changes: Change<T>[] = []; // since then
  let newest = 0;
  let old = false; // what is shown is a copy from an earlier visit
  let problem: T | undefined; // the last answer, if it was one

  return {
    shown: () => shown,
    isOld: () => old,
    /** Whether the server gave what is shown, since the page was opened. */
    isGood: () => shown !== undefined && !old && !isProblem(shown),
    /** Starts a question. Its ticket goes to take, with the answer. */
    ask(): number {
      // After a problem, the next answer still builds on what was shown before the first question.
      // So the changes since then must be kept too.
      if (!before) {
        before = { answer: shown };
        changes = [];
      }
      return ++newest;
    },
    /** A good answer stays while newer questions fail. An older one never replaces a newer one. */
    take(
      ticket: number,
      answer: T,
      noReply = false,
    ): "good" | "problem" | "too late" {
      if (ticket !== newest) return "too late";
      if (isProblem(answer)) {
        problem = answer;
        // A copy only stands in for a server that says nothing at all.
        if (shown === undefined || isProblem(shown) || (old && !noReply)) {
          shown = answer;
          old = false;
        }
        return "problem";
      }
      // "before" is never a copy, so nothing old gets into the new answer.
      const last = before?.answer;
      const first =
        last !== undefined && !isProblem(last) ? merge(last, answer) : answer;
      shown = changes.reduce<T | undefined>((all, make) => make(all), first);
      before = undefined;
      changes = [];
      old = false;
      problem = undefined;
      return "good";
    },
    /** Shows a copy from an earlier visit until the next answer, if there is nothing better. */
    showOld(copy: T) {
      if (shown !== undefined && !isProblem(shown)) return;
      shown = changes.reduce<T | undefined>((all, make) => make(all), copy);
      old = true;
    },
    /** The copy may not be shown any more. */
    endOld() {
      if (!old) return;
      shown = problem;
      old = false;
    },
    change(make: Change<T>) {
      if (before) changes.push(make);
      shown = make(shown);
    },
  };
}
