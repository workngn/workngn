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

  return {
    shown: () => shown,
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
    take(ticket: number, answer: T): "good" | "problem" | "too late" {
      if (ticket !== newest) return "too late";
      if (isProblem(answer)) {
        if (shown === undefined || isProblem(shown)) shown = answer;
        return "problem";
      }
      const old = before?.answer;
      const first =
        old !== undefined && !isProblem(old) ? merge(old, answer) : answer;
      shown = changes.reduce<T | undefined>((all, make) => make(all), first);
      before = undefined;
      changes = [];
      return "good";
    },
    change(make: Change<T>) {
      changes.push(make);
      shown = make(shown);
    },
  };
}
