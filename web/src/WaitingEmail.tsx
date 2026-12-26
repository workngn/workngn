import { useState } from "react";
import { Button, Note } from "./design";
import type { Account, Session, WaitingEmail } from "./session";

/** Says which new address waits for its link. The person can have another link sent, or keep the old address. */
export function WaitingForLink(props: {
  account: Account;
  waiting: WaitingEmail;
  session: Session;
  onGivenUp: () => void;
  onSessionEnded: () => void;
}) {
  const { account, waiting, session, onSessionEnded } = props;
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState("");
  const [again, setAgain] = useState(false);

  async function act(
    send: typeof session.sendEmailLinkAgain | typeof session.giveUpEmail,
    then: () => void,
  ) {
    if (busy) return;
    setBusy(true);
    setProblem("");
    setAgain(false);
    const result = await send(account.id, onSessionEnded);
    setBusy(false);
    if (result.ok) then();
    else setProblem(result.message);
  }

  return (
    <>
      <Note>
        We sent {again ? "another link" : "a link"} to{" "}
        <strong>{waiting.email}</strong>. Open it within 1 hour. Until then you
        sign in with {account.email}.
        {again && " The link before it doesn't work any more."}
      </Note>
      {problem && <Note kind="problem">{problem}</Note>}
      <div className="actions">
        <Button
          aria-disabled={busy}
          onClick={() => act(session.sendEmailLinkAgain, () => setAgain(true))}
        >
          Send the link again
        </Button>
        <Button
          aria-disabled={busy}
          onClick={() => act(session.giveUpEmail, props.onGivenUp)}
        >
          Keep {account.email}
        </Button>
      </div>
    </>
  );
}
