// What people say about the result of a run. A comment reaches the agent only when someone who may
// use it sends the result back.

import type { connect } from "./api/client";
import type { components } from "./api/schema.gen";
import {
  type ChangedFile,
  type NumberedLine,
  numbered,
  type Piece,
} from "./changes";
import { done, failure, hasTexts, limit } from "./replies";
import type { Preview } from "./tickets";

export type RunComment = components["schemas"]["RunComment"];
type AgentTextPart = components["schemas"]["AgentTextPart"];

/** A line of a changed file, counted before ("old") or after the change. */
export type Place = { file: number; side: "old" | "new"; line: number };

type Failure = { ok: false; message: string };
export type CommentList = { ok: true; comments: RunComment[] } | Failure;
export type CommentResult = { ok: true } | Failure;
/** What the page asks about the comments on runs. */
export type Comments = {
  list: (runId: string) => Promise<CommentList>;
  /** Sending the same ID twice writes only one. Without a place, it's about the whole result. */
  add: (
    runId: string,
    id: string,
    text: string,
    place?: Place,
  ) => Promise<CommentResult>;
  change: (runId: string, id: string, text: string) => Promise<CommentResult>;
  remove: (runId: string, id: string) => Promise<CommentResult>;
};

const all = "/api/v1/workspaces/{workspaceId}/runs/{runId}/comments" as const;

/** Reads and writes the comments in one workspace. Nothing here throws. */
export function createComments(
  client: ReturnType<typeof connect>,
  workspaceId: string,
): Comments {
  const one = (runId: string, commentId: string) => ({
    params: { path: { workspaceId, runId, commentId } },
    ...limit(),
  });
  return {
    async list(runId) {
      try {
        const { data, error } = await client.GET(all, {
          params: { path: { workspaceId, runId } },
          ...limit(),
        });
        const comments: unknown = data?.comments;
        return Array.isArray(comments) && comments.every(isComment)
          ? { ok: true, comments }
          : failure(error);
      } catch {
        return failure();
      }
    },
    add: (runId, id, text, place) =>
      done(
        client.POST(all, {
          params: { path: { workspaceId, runId } },
          body: { id, text, ...place },
          ...limit(),
        }),
      ),
    change: (runId, id, text) =>
      done(
        client.PATCH(`${all}/{commentId}`, {
          ...one(runId, id),
          body: { text },
        }),
      ),
    remove: (runId, id) =>
      done(client.DELETE(`${all}/{commentId}`, one(runId, id))),
  };
}

const isComment = (value: unknown): value is RunComment =>
  hasTexts(value, ["id", "text", "createdAt"]) &&
  hasTexts((value as RunComment).author, ["id", "name"]);

type Side = Place["side"];

/** The number of a line on one side, or nothing if the line isn't there. */
export const numberOn = (side: Side, line: NumberedLine) =>
  side === "old"
    ? line.kind === "added"
      ? undefined
      : line.old
    : line.kind === "removed"
      ? undefined
      : line.now;

/** The comments on one line. Before the change, the file may have had another name. */
export const commentsOn = (
  comments: RunComment[],
  file: ChangedFile,
  line: NumberedLine,
  sides: Side[] = ["old", "new"],
) =>
  comments.filter(
    (one) =>
      one.side !== undefined &&
      sides.includes(one.side) &&
      one.line === numberOn(one.side, line) &&
      one.file === nameOn(one.side, file),
  );

/** All comments on the lines of a file. */
export const commentsIn = (comments: RunComment[], file: ChangedFile) =>
  comments.filter((one) => one.side && one.file === nameOn(one.side, file));

const nameOn = (side: Side, file: ChangedFile) =>
  side === "old" ? file.oldName || file.name : file.name;

/** Such as "login.go, line 12". Nothing for a comment on the whole result. */
export const placeWords = (
  one: Pick<RunComment, "file" | "line" | "side">,
): string =>
  one.file
    ? `${one.file}, line ${one.line}${one.side === "old" ? " before the change" : ""}`
    : "";

export type Offered = { id: string; part: AgentTextPart };

/** The comments that an agent would get. The server names them in the same order in both places. */
export function offeredComments({ start, text }: Preview): Offered[] {
  const parts = text.parts.filter((part) => part.kind === "comment");
  return (start.comments ?? []).flatMap((id, at) => {
    const part = parts[at];
    return part ? [{ id, part }] : [];
  });
}

/** How many diff lines to reveal to reach a comment. A later run can reuse
 * the same number for different text. The server quotes at most 500 characters. */
export function reviewLine(
  pieces: Piece[],
  comment: RunComment,
  previous: boolean,
) {
  if (!comment.side || !comment.line) return;
  let position = 0;
  for (const piece of numbered(pieces)) {
    for (const line of piece.lines) {
      position++;
      if (numberOn(comment.side, line) !== comment.line) continue;
      if (
        previous &&
        (line.text !== comment.quote || [...line.text].length > 500)
      )
        return;
      return position;
    }
  }
}
