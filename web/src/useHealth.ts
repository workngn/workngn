import { useEffect, useState } from "react";
import { type HealthView, loadHealth } from "./health";

const pause = 3000; // milliseconds between an answer and the next question

/** Keeps asking the server for its health. It is undefined until the first answer. */
export function useHealth(): HealthView | undefined {
  const [health, setHealth] = useState<HealthView>();
  useEffect(() => {
    let stopped = false;
    let timer: number | undefined;
    async function ask() {
      const answer = await loadHealth(window.location.origin);
      if (stopped) return;
      setHealth(answer);
      timer = window.setTimeout(ask, pause);
    }
    ask();
    // React runs this when the page goes away.
    return () => {
      stopped = true;
      window.clearTimeout(timer);
    };
  }, []);
  return health;
}
