import type { components } from "./api/schema.gen";

type Schemas = components["schemas"];
/** What an agent asks before it goes on: something it doesn't know, or a yes to one command
 * or to one call of a connected tool. */
export type RunQuestion = Schemas["RunQuestion"];
export type Asking = {
  question?: RunQuestion;
  computerOwner?: { id: string; name: string };
};
/** Only the owner of the computer decides, with a button, and never by a text. */
export const needsYes = ({ kind }: RunQuestion) => kind !== "question";
export type Decision = Schemas["NewRunDecision"]["decision"];
export type AnswerResult =
  { ok: true } | { ok: false; message: string; unreachable?: true };

/** A missing reply tells us nothing about whether the server saved the decision. */
export function lostDecision(
  what: "answer" | "decision" | "message" = "decision",
) {
  return {
    ok: false,
    unreachable: true,
    decision: true,
    message: `The server didn't reply, so your ${what} may not have arrived.`,
  } as const;
}

/** Check the run even if the button didn't get a reply. Never repeat the request. */
export async function checkAfter<T extends AnswerResult>(
  request: Promise<T>,
  reload: () => void,
): Promise<T> {
  const result = await request;
  if (!result.ok && result.unreachable) reload();
  return result;
}
