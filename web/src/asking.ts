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
