import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { Button, Card, Field, Note } from "./design";
import {
  createInvitations,
  type InvitationList,
  inviteLink,
  opensOnlyHere,
} from "./invitations";
import type { Live } from "./live";
import { keepsTrying } from "./NotLoaded";
import { unreachable } from "./replies";
import { useAnswer } from "./useAnswer";
import { useSubmit } from "./useSubmit";

const isProblem = (result: InvitationList) => !result.ok;
const time = new Intl.DateTimeFormat(undefined, {
  day: "numeric",
  month: "long",
  hour: "numeric",
  minute: "2-digit",
});

type Props = {
  workspaceId: string;
  accountId: string;
  live: Live;
  onSessionEnded: () => void;
};

/** Lets an owner create an invite link, see the ones that work, and cancel them. */
export function InvitePeople(props: Props) {
  const { workspaceId, accountId, live, onSessionEnded } = props;
  const api = useMemo(
    () => createInvitations(window.location.origin, accountId, onSessionEnded),
    [accountId, onSessionEnded],
  );
  const ask = useCallback(() => api.list(workspaceId), [api, workspaceId]);
  const [result, setResult, reload] = useAnswer<InvitationList>(ask, isProblem);
  // Removing someone ends every link.
  useEffect(
    () =>
      live.subscribe((news) => {
        if (news.kind === "members" || news.kind === "reload") reload();
      }),
    [live, reload],
  );
  const [created, setCreated] = useState<{ id: string; link: string }>();
  const [cancellations, setCancellations] = useState<
    Record<string, { busy: boolean; problem?: string }>
  >({});
  const list = result?.ok ? result.invitations : [];

  const { busy, problem, submit } = useSubmit(
    () => api.create(workspaceId),
    ({ invitation, code }) => {
      setCreated({
        id: invitation.id,
        link: inviteLink(window.location.origin, code),
      });
      setResult((old) => ({
        ok: true,
        // The live update can have brought it already.
        invitations: [
          invitation,
          ...(old?.ok ? old.invitations : []).filter(
            (one) => one.id !== invitation.id,
          ),
        ],
      }));
    },
  );

  async function cancel(id: string) {
    if (cancellations[id]?.busy) return;
    setCancellations((old) => ({ ...old, [id]: { busy: true } }));
    const answer = await api.cancel(workspaceId, id);
    if (!answer.ok) {
      setCancellations((old) => ({
        ...old,
        [id]: {
          busy: false,
          problem:
            answer.message === unreachable
              ? "No reply from the server. The invite link may still work. Reload the page. If the link is still listed, cancel it again."
              : answer.message,
        },
      }));
      return;
    }
    setCancellations(({ [id]: _, ...rest }) => rest);
    setCreated((old) => (old?.id === id ? undefined : old));
    setResult((old) => ({
      ok: true,
      invitations: (old?.ok ? old.invitations : []).filter(
        (one) => one.id !== id,
      ),
    }));
  }

  return (
    <section className="invite">
      <h2>Invite people</h2>
      <p>
        Anyone who has the link can join as a member. A link works for 7 days,
        and you can cancel it at any time.
      </p>
      {opensOnlyHere(window.location.hostname) && (
        <Note kind="warning">
          Only this computer can open a link made here, because Workngn is open
          at {window.location.host}. To invite others, open Workngn at an
          address that they can reach, and make the link there.
        </Note>
      )}
      <form onSubmit={submit}>
        <Button type="submit" kind="main" aria-disabled={busy}>
          Create invite link
        </Button>
      </form>
      {problem && <Note kind="problem">{problem}</Note>}
      {created && list.some((one) => one.id === created.id) && (
        <NewLink key={created.id} link={created.link} />
      )}
      {result && !result.ok && (
        <Note kind="problem">
          The links that exist can't be shown. {keepsTrying(result.message)}
        </Note>
      )}
      {list.length > 0 && (
        <>
          <h3>Invite links</h3>
          <ul className="rows">
            {list.map((one) => {
              const cancelState = cancellations[one.id];
              const label = cancelState?.busy ? "Cancelling…" : "Cancel link";
              const text = `Created by ${one.createdBy}, expires ${time.format(new Date(one.expiresAt))}`;
              return (
                <li key={one.id}>
                  <div>
                    {text}
                    {cancelState?.problem && (
                      <Note kind="problem">{cancelState.problem}</Note>
                    )}
                  </div>
                  <Button
                    aria-label={`${label}: ${text}`}
                    aria-disabled={cancelState?.busy}
                    onClick={() => cancel(one.id)}
                  >
                    {label}
                  </Button>
                </li>
              );
            })}
          </ul>
        </>
      )}
    </section>
  );
}

/** Shows a new link. The server keeps only a hash of its code, so it can't be shown again. */
function NewLink({ link }: { link: string }) {
  const field = useRef<HTMLInputElement>(null);
  const [message, setMessage] = useState("");

  async function copy() {
    try {
      await navigator.clipboard.writeText(link);
      setMessage("Copied.");
    } catch {
      // Browsers allow copying only over HTTPS or on this computer.
      field.current?.select();
      setMessage(
        "Your browser blocked copying. The link is selected: copy it.",
      );
    }
  }

  return (
    <Card soft>
      <div className="new-link">
        <Field label="New invite link" ref={field} readOnly value={link} />
        <Button onClick={copy}>Copy link</Button>
        <p role="status">{message || "Copy it now. It's shown only once."}</p>
      </div>
    </Card>
  );
}
