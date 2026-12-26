import { useEffect, useState } from "react";
import { connection } from "./api/client";
import type { Run } from "./tickets";

/** An answer to another request tells us to ask again. Only fresh runs end the notice. */
export function useRunConnection(runs: Run[] | undefined, reload: () => void) {
  const [lost, setLost] = useState<number>();
  useEffect(() => {
    setLost(undefined);
    if (!runs) return;
    const away = () => {
      const at = Date.now();
      setLost((first) => first ?? at);
      connection.addEventListener("answered", reload, { once: true });
    };
    connection.addEventListener("lost", away);
    return () => {
      connection.removeEventListener("lost", away);
      connection.removeEventListener("answered", reload);
    };
  }, [runs, reload]);
  return lost;
}
