import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { useCopy } from "./CopyLink";
import { inviteLifetime } from "./confirmationWords";
import { Button, Card, Field, Note } from "./design";
import { limitInput } from "./excess";
import {
  createInvitations,
  type InvitationList,
  inviteLink,
  isLocal,
  type NewInvitation,
} from "./invitations";
import type { Live } from "./live";
import { localFormat } from "./localTime";
import { keepsTrying } from "./NotLoaded";
import { unreachable } from "./replies";
import { formSave } from "./SaveFeedback";
import { type SettingsDrafts, useDraft } from "./settingsDrafts";
import { useAnswer } from "./useAnswer";
import { useRowFocus } from "./useRowFocus";
import { useSubmit } from "./useSubmit";

const isProblem = (result: InvitationList) => !result.ok;

type Props = {
  welcome?: SettingsDrafts["welcome"];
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
  const [draft, words] = useDraft(props.welcome);
  const [expanded, setExpanded] = useState(!!words);
  const list = result?.ok ? result.invitations : [];

  const { heading, rowRef } = useRowFocus(
    list.map((one) => one.id),
    (button) => button.focus(),
  );

  const { busy, problem, submit, blocked } = useInvite(
    async (welcome) => {
      const answer = await api.create(workspaceId, welcome);
      if (answer.ok) draft.saved(welcome);
      return answer;
    },
    ({ invitation, code }) => {
      setExpanded(true);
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
    () => {
      setExpanded(true);
      setCreated(undefined);
      reload();
    },
  );
  const newLink =
    created && list.some((one) => one.id === created.id) ? created : undefined;
  const saving = formSave(
    busy,
    newLink && !problem ? "Invite link created." : undefined,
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
    <section
      className="invite"
      data-folded={list.length > 0 && !expanded && !busy}
    >
      <h2 ref={heading}>
        {list.length > 0 ? (
          <>
            <span className="invite-title">Invite people</span>
            <Button
              className="invite-toggle"
              aria-expanded={expanded || busy}
              aria-disabled={busy}
              onClick={() => !busy && setExpanded(!expanded)}
            >
              Invite people{" "}
              <span aria-hidden="true">{expanded || busy ? "−" : "+"}</span>
            </Button>
          </>
        ) : (
          "Invite people"
        )}
      </h2>
      <p>Anyone who has the link can join as a member. {inviteLifetime}</p>
      <OnlyHere />
      <form onFocus={() => setExpanded(true)} onSubmit={submit}>
        <Welcome
          value={words ?? ""}
          onEdit={draft.edit}
          readOnly={saving.readOnly}
          hint="One sentence, if you like. They read it before they join."
        />
        <Button
          type="submit"
          kind="main"
          className="invite-create"
          aria-disabled={busy || blocked}
        >
          Create invite link
        </Button>
        {saving.status}
      </form>
      {problem && <Note kind="problem">{problem}</Note>}
      {newLink && <NewLink key={newLink.id} link={newLink.link} />}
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
              const text = `Created by ${one.createdBy}, expires ${localFormat("invite").format(new Date(one.expiresAt))}`;
              return (
                <li key={one.id}>
                  <div>
                    {text}
                    {cancelState?.problem && (
                      <Note kind="problem">{cancelState.problem}</Note>
                    )}
                  </div>
                  <Button
                    ref={rowRef(one.id)}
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

/** Says that nobody else can open a link, if that is so. */
export const OnlyHere = () =>
  isLocal() && (
    <Note kind="warning">
      Only this computer can open a link made here, because Workngn is open at{" "}
      {window.location.host}. To invite others, open Workngn at an address that
      they can reach, or{" "}
      <a
        href="https://workngn.ai/docs/own-computer/#when-others-want-to-join"
        target="_blank"
        rel="noopener noreferrer"
      >
        move your work to a server
      </a>{" "}
      first.
    </Note>
  );

/** Where whoever invites writes to the people who will open the link. */
export const Welcome = ({
  hint,
  readOnly,
  value,
  onEdit,
}: {
  value?: string;
  onEdit?: (words?: string) => void;
  hint: string;
  readOnly: boolean;
}) => (
  <Field
    label="What should they know first?"
    hint={hint}
    readOnly={readOnly}
    name="welcome"
    data-settings-draft={onEdit ? "" : undefined}
    value={value}
    onChange={({ currentTarget }) => {
      const words = limitInput(currentTarget, 200);
      onEdit?.(words || undefined);
    }}
    autoComplete="off"
  />
);

/**
 * Shows a new link. The server keeps only a hash of its code, so it can't be shown again. With "copyNow",
 * the click that made the link copies it too.
 */
export function NewLink({ link, copyNow }: { link: string; copyNow?: true }) {
  const button = useRef<HTMLButtonElement>(null);
  const { field, said, copy } = useCopy(link);

  // biome-ignore lint/correctness/useExhaustiveDependencies: once, for the click that made the link
  useEffect(() => {
    if (!copyNow) return;
    button.current?.focus(); // the one that was pressed is gone
    copy();
  }, []);

  return (
    <Card soft>
      <div className="new-link">
        <Field label="New invite link" ref={field} readOnly value={link} />
        <Button ref={button} onClick={copy}>
          Copy link
        </Button>
        <p role="status">{said || "Copy it now. It's shown only once."}</p>
      </div>
    </Card>
  );
}

/** A missing reply may mean a working link whose code can never be shown again. */
export function useInvite(
  create: (welcome: string) => Promise<NewInvitation>,
  done: (result: Extract<NewInvitation, { ok: true }>) => void,
  check?: () => void,
) {
  const { busy, problem, submit } = useSubmit(async (text) => {
    const result = await create(text("welcome"));
    if (!result.ok && result.message === unreachable) check?.();
    return result;
  }, done);
  const blocked = problem === unreachable;
  return {
    busy,
    blocked,
    problem: blocked
      ? "No reply from the server. The invite link may already work. Check Invite links under Members and cancel any unwanted link. Reload Members to make another."
      : problem,
    submit: blocked
      ? (event: React.FormEvent) => event.preventDefault()
      : submit,
  };
}
