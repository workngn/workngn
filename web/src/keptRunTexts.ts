import { createContext } from "react";
import { type Owner, remembered } from "./remembered";

/** What someone writes about one run, under names such as "whole" or that of a line. */
export type RunTexts = {
  get: (name: string) => string | undefined;
  set: (name: string, text: string) => unknown;
  delete: (name: string) => unknown;
  all: () => [name: string, text: string][];
};
/**
 * Comments that aren't added, changes to a comment, and answers to an agent. "sent" has the ID of each comment that
 * is on its way, so that the server knows it again after a reload.
 */
export type RunTextKind = "comments" | "sent" | "edits" | "answers";
export type KeptRunTexts = ReturnType<typeof keepRunTexts>;

/** Which of an agent's answers someone chose isn't a text, but the text beside it needs it. */
export const choiceOf = (question: number) => `choice ${question}`;

/** Keeps them for one workspace, also through a reload of this tab, see keptUnsent.ts. */
export function keepRunTexts(owner: Owner, isKept: () => boolean) {
  const runs = new Map<string, Map<string, string>>();
  const saved = remembered.unsent(owner, "runs");
  if (Array.isArray(saved))
    for (const [run, name, text] of saved.filter(Array.isArray))
      if ([run, name, text].every((one) => typeof one === "string"))
        textsOf(run).set(name, text);

  function textsOf(run: string) {
    const known = runs.get(run) ?? new Map<string, string>();
    runs.set(run, known);
    return known;
  }
  const entries = () =>
    [...runs].flatMap(([run, texts]) =>
      [...texts].map(([name, text]) => [run, name, text] as const),
    );
  function save() {
    if (!isKept()) return;
    const all = entries();
    remembered.saveUnsent(owner, all.length ? all : undefined, "runs");
  }
  return {
    save,
    of(runId: string, kind: RunTextKind): RunTexts {
      const texts = textsOf(`${kind} ${runId}`);
      return {
        get: (name) => texts.get(name),
        set(name, text) {
          texts.set(name, text);
          save();
        },
        delete(name) {
          if (texts.delete(name)) save();
        },
        all: () => [...texts],
      };
    },
    texts: () =>
      entries().flatMap(([run, name, text]) =>
        name.startsWith("choice ") || run.startsWith("sent ") ? [] : [text],
      ),
  };
}

export const RunTextsContext = createContext<
  (runId: string, kind: RunTextKind) => RunTexts
>((runId, kind) =>
  keepRunTexts({ accountId: "", workspaceId: "" }, () => false).of(runId, kind),
);
