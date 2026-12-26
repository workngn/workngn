import { useEffect, useSyncExternalStore } from "react";
import { watchZone } from "./localTime";

const listeners = new Set<() => void>();
let timer: ReturnType<typeof setTimeout>;

const currentZone = () => new Intl.DateTimeFormat().resolvedOptions().timeZone;
let zone = currentZone();

function schedule() {
  zone = currentZone();
  watchZone(zone);
  const now = new Date();
  const midnight = new Date(now);
  midnight.setHours(24, 0, 0, 0);
  const month = Date.UTC(now.getUTCFullYear(), now.getUTCMonth() + 1, 1);
  timer = setTimeout(
    check,
    // A laptop can change zone while the page stays in focus.
    Math.min(60_000, Math.min(midnight.getTime(), month) - now.getTime()),
  );
}

function check() {
  clearTimeout(timer);
  schedule();
  for (const notify of listeners) notify();
}

// One clock for local dates and the monthly limit, including after sleep.
function subscribe(notify: () => void) {
  listeners.add(notify);
  if (listeners.size === 1) {
    schedule();
    window.addEventListener("focus", check);
    document.addEventListener("visibilitychange", check);
  }
  return () => {
    listeners.delete(notify);
    if (listeners.size === 0) {
      clearTimeout(timer);
      watchZone();
      window.removeEventListener("focus", check);
      document.removeEventListener("visibilitychange", check);
    }
  };
}

const localZone = () => (listeners.size ? zone : currentZone());
const today = () => `${new Date().toDateString()} ${localZone()}`;

export function useLocalDay() {
  return useSyncExternalStore(subscribe, today, today);
}

const utcMonth = () => new Date().toISOString().slice(0, 7);

export function useNewMonth(reload: () => void, chosen = "") {
  useEffect(() => {
    if (chosen) return;
    let month = utcMonth();
    return subscribe(() => {
      const next = utcMonth();
      if (next === month) return;
      month = next;
      reload();
    });
  }, [chosen, reload]);
}
