import { useMemo, useRef, useState } from "react";
import { useNavigate } from "react-router";
import { firstPage } from "./arrival";
import { Button, Buttons, Note, nameInList } from "./design";
import { NewLink, OnlyHere, useInvite, Welcome } from "./InvitePeople";
import { createInvitations, inviteLink } from "./invitations";
import { formSave } from "./SaveFeedback";
import type { Workspace } from "./workspaces";

type Props = {
  workspace: Workspace;
  accountId: string;
  /** Sends the first message in # general. */
  say: (text: string) => void;
  onSessionEnded: () => void;
};

/** Offers the invite link right after somebody named a workspace, because a team needs people next. */
export function InvitePage(props: Props) {
  const { workspace, accountId, say, onSessionEnded } = props;
  const navigate = useNavigate();
  const goOn = () => navigate(firstPage(workspace), { replace: true });
  const api = useMemo(
    () => createInvitations(window.location.origin, accountId, onSessionEnded),
    [accountId, onSessionEnded],
  );
  const written = useRef("");
  const [link, setLink] = useState<string>();
  const { busy, problem, submit, blocked } = useInvite(
    (welcome) => {
      written.current = welcome.trim();
      return api.create(workspace.id, written.current);
    },
    ({ code }) => {
      if (written.current) say(written.current);
      setLink(inviteLink(window.location.origin, code));
    },
  );
  const saving = formSave(busy);
  return (
    <div className="stack">
      <title>{`Invite people – ${nameInList(workspace.name)} – Workngn`}</title>
      <h1>Invite people</h1>
      <p>
        Anyone who has the link can join <bdi>{workspace.name}</bdi> for 7 days.
        You can make another one later, under Members.
      </p>
      <OnlyHere />
      {link ? (
        <>
          <NewLink link={link} copyNow />
          <Buttons>
            <Button kind="main" onClick={goOn}>
              Go on
            </Button>
          </Buttons>
        </>
      ) : (
        <form onSubmit={submit}>
          <Welcome
            readOnly={saving.readOnly}
            hint="One sentence, if you like. They read it before they join, and it becomes your first message in # general."
          />
          <Buttons>
            <Button type="submit" kind="main" aria-disabled={busy || blocked}>
              Copy link
            </Button>
            <Button aria-disabled={busy} onClick={() => !busy && goOn()}>
              Not now
            </Button>
          </Buttons>
          {saving.status}
          {problem && <Note kind="problem">{problem}</Note>}
        </form>
      )}
    </div>
  );
}
