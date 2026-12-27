import { Fragment, useEffect, useMemo, useState } from "react";
import { Link } from "react-router";
import {
  type Computers,
  createComputers,
  type Found,
  type Outcome,
  waitForAnswer,
} from "./computers";
import "./computers.css";
import {
  Button,
  Buttons,
  Card,
  Fact,
  Field,
  Note,
  nameInList,
  OwnComputer,
  SendButton,
} from "./design";
import { canConnectHere, codeFromApp, insideApp } from "./desktopApp";
import { FocusHeading } from "./FocusHeading";
import { GetRunner } from "./GetRunner";
import { runnersFor } from "./runnerName";
import { useHealth } from "./useHealth";
import { useSubmit } from "./useSubmit";
import type { Workspace } from "./workspaces";

type Props = {
  base: string; // the workspace's address
  workspace: Workspace;
  accountId: string;
  onSessionEnded: () => void;
};

type Step =
  | { name: "start" } // inside the desktop app, until it says whether it can connect this computer
  | { name: "here" } // it can
  | { name: "code" }
  | { name: "check"; code: string; found: Found }
  | { name: "wait"; pairingId: string; found: Found; here: boolean };

const start = (): Step => ({ name: insideApp() ? "start" : "code" });

const notice =
  "Connect only your own computer. Agents can work on it if it's a Mac without a Workngn of its own. The logs of their runs are sent to this server, and can include source code.";

/** Lets the app show its code, and enters that code for the person who is signed in. */
async function connectHere(api: Computers) {
  const shown = await codeFromApp();
  if (!shown.ok) return shown;
  const found = await api.lookUp(shown.code);
  if (!found.ok) return found;
  const claimed = await api.claim(shown.code);
  return claimed.ok ? { ...claimed, found } : claimed;
}

/**
 * Connects a person's own computer: enter its code, check it, then answer on the computer. The
 * desktop app does the first two for the computer that it runs on.
 */
export function ConnectComputer(props: Props) {
  const { base, workspace, accountId, onSessionEnded } = props;
  const api = useMemo(
    () =>
      createComputers(
        window.location.origin,
        workspace.id,
        accountId,
        onSessionEnded,
      ),
    [workspace.id, accountId, onSessionEnded],
  );
  const [step, setStep] = useState(start);
  const again = () => setStep(start());
  useEffect(() => {
    if (step.name !== "start") return;
    let left = false;
    canConnectHere().then((can) => {
      if (!left) setStep(can ? { name: "here" } : { name: "code" });
    });
    return () => {
      left = true;
    };
  }, [step]);

  return (
    <div className="stack">
      <title>{`Connect a computer to ${nameInList(workspace.name)} – Workngn`}</title>
      {step.name === "here" && (
        <div className="stack computers-step">
          <FocusHeading>Connect this computer</FocusHeading>
          <p>{notice}</p>
          <Buttons>
            <SendButton
              kind="main"
              send={() => connectHere(api)}
              onDone={({ id, found }) =>
                setStep((now) =>
                  now === step
                    ? { name: "wait", pairingId: id, found, here: true }
                    : now,
                )
              }
            >
              Connect this computer
            </SendButton>
            <Button onClick={() => setStep({ name: "code" })}>
              Connect another computer
            </Button>
          </Buttons>
        </div>
      )}
      {step.name === "code" && (
        <EnterCode
          api={api}
          onFound={(code, found) => setStep({ name: "check", code, found })}
        />
      )}
      {step.name === "check" && (
        <div className="stack computers-step">
          <FocusHeading>Is this your computer?</FocusHeading>
          <Card>
            <Fact name="Computer">{step.found.name}</Fact>
            <Fact name="System">{step.found.system}</Fact>
          </Card>
          <p>{notice}</p>
          <Buttons>
            <SendButton
              kind="main"
              send={() => api.claim(step.code)}
              onDone={({ id }) =>
                // A late answer changes nothing if the person already left this step.
                setStep((now) =>
                  now === step
                    ? {
                        name: "wait",
                        pairingId: id,
                        found: step.found,
                        here: false,
                      }
                    : now,
                )
              }
            >
              Connect computer
            </SendButton>
            <Button onClick={again}>Enter another code</Button>
          </Buttons>
        </div>
      )}
      {step.name === "wait" && (
        <Wait
          api={api}
          pairingId={step.pairingId}
          computer={step.found.name}
          workspace={workspace.name}
          here={step.here}
          base={base}
          onAgain={again}
        />
      )}
      <p>
        <Link className="w-button w-button-quiet" to={`${base}/computers`}>
          See all computers
        </Link>
      </p>
    </div>
  );
}

type EnterCodeProps = {
  api: Computers;
  onFound: (code: string, found: Found) => void;
};

function EnterCode({ api, onFound }: EnterCodeProps) {
  const { busy, problem, submit } = useSubmit(
    async (text) => {
      const code = text("code");
      const found = await api.lookUp(code);
      return found.ok ? { ...found, code } : found;
    },
    ({ code, ...found }) => onFound(code, found),
  );
  const health = useHealth();
  const { own, others } = runnersFor(
    health?.kind === "ok" ? health.version : undefined,
  );
  return (
    <div className="stack computers-step">
      <FocusHeading>Connect a computer</FocusHeading>
      <p>The runner is the program that connects your computer.</p>
      <GetRunner />
      <p>
        On your own computer, run this command in a terminal. The runner will
        show you a code.
      </p>
      <pre className="computers-command">
        <code>{`${own} connect ${window.location.origin}`}</code>
      </pre>
      <p className="quiet">
        With {others.map((one) => one.app).join(" or ")}, the command begins
        with{" "}
        {others.map((one, index) => (
          <Fragment key={one.app}>
            {index > 0 && " or "}
            <code>{one.program}</code>
          </Fragment>
        ))}
        .
      </p>
      <form className="computers-code" onSubmit={submit}>
        <Field
          label="Code"
          hint="Enter only a code from your own computer, never one that somebody sent you."
          problem={problem}
          name="code"
          autoComplete="off"
          autoCapitalize="characters"
          spellCheck={false}
          required
        />
        <Button type="submit" kind="main" aria-disabled={busy}>
          Check code
        </Button>
      </form>
    </div>
  );
}

type WaitProps = {
  api: Computers;
  pairingId: string;
  computer: string;
  workspace: string;
  here: boolean; // the desktop app asks, so nobody needs a terminal
  base: string;
  onAgain: () => void;
};

/** Waits for the yes on the computer, and says how it went. */
function Wait(props: WaitProps) {
  const { api, pairingId, computer, workspace, here, base, onAgain } = props;
  const [outcome, setOutcome] = useState<Outcome>({ ok: true, state: "asked" });
  useEffect(
    () => waitForAnswer(() => api.outcome(pairingId), setOutcome),
    [api, pairingId],
  );
  const state = outcome.ok ? outcome.state : "asked";
  const { title, text } = {
    asked: {
      title: here
        ? "Now answer in the app's window"
        : "Now type yes on the computer",
      text: `${here ? "It" : "Its window"} shows who wants to connect ${computer} to ${workspace}. ${here ? "Say" : "Type"} yes only if that's your email address, or your own name if you have no address here.`,
    },
    connected: {
      title: `${computer} is connected`,
      text: here
        ? "It stays online while the app is open."
        : "Keep the window on the computer open. Closing it takes the computer offline.",
    },
    refused: {
      title: "The answer was no",
      text: `Nothing was connected. If that was a mistake, ${here ? "try again" : "run the command again to get a new code"}.`,
    },
    ended: {
      title: "Too late",
      text: `Nobody answered ${here ? "" : "on the computer "}in time. Nothing was connected. ${here ? "You can try again" : "Run the command again to get a new code"}.`,
    },
    forgotten: {
      title: "This page waited too long",
      text: "The server can't tell any more what the answer was. If the computer is in the list, it was a yes.",
    },
  }[state];
  return (
    <div className="stack computers-step">
      {state === "asked" && <OwnComputer width={200} />}
      <div className="stack" aria-live="polite">
        <FocusHeading>{title}</FocusHeading>
        {state === "connected" ? (
          <Note kind="good">{text}</Note>
        ) : (
          <p>{text}</p>
        )}
      </div>
      {!outcome.ok && (
        <Note kind="problem">{outcome.message} Asking again…</Note>
      )}
      {state === "connected" && (
        <>
          <p>Next, create an agent that works on it.</p>
          <Buttons>
            <Link className="w-button w-button-main" to={`${base}/agents/new`}>
              Create an agent
            </Link>
          </Buttons>
        </>
      )}
      {(state === "refused" || state === "ended") && (
        <Button kind="main" onClick={onAgain}>
          {here ? "Try again" : "Enter another code"}
        </Button>
      )}
    </div>
  );
}
