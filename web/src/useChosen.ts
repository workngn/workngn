import { useEffect } from "react";
import type { AI, AIKind, ChosenAnswer } from "./ai";
import type { Live } from "./live";
import { useAnswer } from "./useAnswer";

const isProblem = (result: { ok: boolean }) => !result.ok;

/** Keeps what the page says about a kind of help up to date, also when someone else changes it. */
export function useChosen(api: AI, kind: AIKind, live: Live) {
  const [result, , reload] = useAnswer<ChosenAnswer>(
    api.kinds[kind].chosen,
    isProblem,
  );
  useEffect(
    () =>
      live.subscribe((news) => {
        if (news.kind === "ai" || news.kind === "reload") reload();
      }),
    [live, reload],
  );
  return [result, reload] as const;
}
