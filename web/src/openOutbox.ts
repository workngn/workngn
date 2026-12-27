import { createFileApi } from "./files";
import { createMessages } from "./messages";
import { remembered } from "./remembered";
import { createSkills } from "./skills";
import type { Own } from "./unsaved";
import type { Workspace } from "./workspaces";

/** What a person hasn't sent in a workspace. There is one for each, however often this is asked. */
export function openOutbox(
  unsaved: Own,
  { id, files }: Pick<Workspace, "id" | "files">,
  accountId: string,
  onSessionEnded: () => void,
) {
  const from = [window.location.origin, id, accountId, onSessionEnded] as const;
  return unsaved.outbox(
    id,
    createMessages(...from).send,
    files ? createFileApi(...from) : undefined,
  );
}

/**
 * After a reload, only the workspace on the page has its outbox. This opens the others where
 * something was left, so that it goes out without a visit. Restore skill drafts too, so signing
 * out asks before losing work in another workspace.
 */
export function openLeftOutboxes(
  unsaved: Own,
  workspaces: readonly Workspace[],
  accountId: string,
  onSessionEnded: () => void,
) {
  for (const workspace of workspaces) {
    const owner = { accountId, workspaceId: workspace.id };
    if (remembered.unsent(owner))
      openOutbox(unsaved, workspace, accountId, onSessionEnded);
    if (remembered.unsent(owner, "skills"))
      unsaved.skillForms(
        workspace.id,
        createSkills(
          window.location.origin,
          workspace.id,
          accountId,
          onSessionEnded,
        ),
      );
  }
}
