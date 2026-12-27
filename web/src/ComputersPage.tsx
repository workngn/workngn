import { useEffect, useEffectEvent, useMemo, useRef, useState } from "react";
import { flushSync } from "react-dom";
import { Link } from "react-router";
import {
  type Computer,
  type ComputerList,
  type Computers,
  canDisconnect,
  createComputers,
  lastSeen,
} from "./computers";
import { departedOwner, disconnectComputer } from "./confirmationWords";
import { CantShow, Loading } from "./NotLoaded";
import "./computers.css";
import { ComputerReadiness } from "./ComputerReadiness";
import {
  Button,
  Card,
  ConnectionState,
  EmptyState,
  Note,
  nameInList,
  PersonSign,
  Question,
  Scene,
  SendButton,
} from "./design";
import { previousOrigin } from "./links";
import type { Live } from "./live";
import { goneWords } from "./secrets";
import { useAnswer } from "./useAnswer";
import { useMemberIds } from "./useMemberIds";
import type { Workspace } from "./workspaces";

type Props = {
  base: string; // the workspace's address
  workspace: Workspace;
  accountId: string;
  live: Live;
  onSessionEnded: () => void;
};

const isProblem = (result: ComputerList) => !result.ok;

/** Shows everyone's computers. Their owners and workspace owners can disconnect them. */
export function ComputersPage(props: Props) {
  const { workspace, accountId, live, onSessionEnded } = props;
  const heading = useRef<HTMLHeadingElement>(null);
  const [message, setMessage] = useState("");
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
  const [result, setResult, reload] = useAnswer<ComputerList>(
    api.list,
    isProblem,
  );
  useEffect(
    () =>
      live.subscribe((news) => {
        // Nobody announces that a computer didn't come back after the server was away. So look
        // again each time the live connection is back.
        if (["computers", "members", "reload", "back"].includes(news.kind))
          reload();
      }),
    [live, reload],
  );

  function disconnected(computer: Computer) {
    setResult((old) =>
      old?.ok
        ? {
            ok: true,
            computers: old.computers.map((one) =>
              one.id === computer.id ? { ...one, status: "disconnected" } : one,
            ),
          }
        : old,
    );
    reload(); // it now has its place at the end
    setMessage(`You disconnected ${computer.name}.`);
  }

  const members = useMemberIds(
    props,
    !!result?.ok &&
      result.computers.some((one) => one.status === "disconnected"),
  );
  const none = result?.ok && result.computers.length === 0;
  const connect = (
    <Link
      className="w-button w-button-main"
      to={`${props.base}/computers/connect`}
    >
      Connect a computer
    </Link>
  );

  return (
    <div className="stack">
      <title>{`Computers of ${nameInList(workspace.name)} – Workngn`}</title>
      <div className="w-page-head">
        <h1 ref={heading} tabIndex={-1}>
          Computers
        </h1>
        {result && !none && connect}
      </div>
      {!result && <Loading />}
      {result && !result.ok && (
        <CantShow
          title="The computers can't be shown"
          message={result.message}
        />
      )}
      {none && (
        <EmptyState
          title="No computers yet"
          align="left"
          picture={<Scene name="loose-cable" size="small" />}
          action={connect}
        >
          Connect your own, so that agents can work on it. So far, that takes a
          Mac without a Workngn of its own.
        </EmptyState>
      )}
      {result?.ok && !none && (
        <Card>
          <ul className="rows members">
            {result.computers.map((computer) => (
              <ComputerRow
                key={computer.id}
                computer={computer}
                members={members}
                mine={computer.ownerId === accountId}
                canDisconnect={canDisconnect(
                  computer,
                  accountId,
                  workspace.role,
                )}
                api={api}
                secretsGone={goneWords(workspace, "Its agents'")}
                onDisconnected={() => disconnected(computer)}
                onFocusLost={() => heading.current?.focus()}
              />
            ))}
          </ul>
        </Card>
      )}
      <div aria-live="polite">
        {message && <Note kind="good">{message}</Note>}
      </div>
    </div>
  );
}

type RowProps = {
  computer: Computer;
  members: Set<string> | undefined;
  mine: boolean;
  canDisconnect: boolean;
  api: Computers;
  secretsGone: string; // what to say about them before disconnecting
  onDisconnected: () => void;
  onFocusLost: () => void;
};

function ComputerRow(props: RowProps) {
  const { computer, mine, api, canDisconnect } = props;
  const departure = departedOwner("computer", computer.ownerId, props.members);
  const previous = mine && computer.status === "offline" && previousOrigin();
  const [asking, setAsking] = useState(false);
  const opener = useRef<HTMLButtonElement>(null);

  // This person or someone else disconnected the computer. The button with the focus is gone, so
  // the keyboard needs a new place.
  const questionGone = asking && !canDisconnect;
  const focusLost = useEffectEvent(() => {
    if (document.activeElement === document.body) props.onFocusLost();
  });
  useEffect(() => {
    if (questionGone) focusLost();
  }, [questionGone]);

  /** Closes the question, and puts the focus back on the button that opened it. */
  function stop() {
    flushSync(() => setAsking(false));
    opener.current?.focus();
  }

  // The name can be long and stands right beside the button. Only a screen reader needs it here.
  const disconnect = (
    <span>
      Disconnect<span className="w-hidden-text"> {computer.name}</span>
    </span>
  );

  return (
    <li>
      <div className="computers-about">
        <strong>{computer.name}</strong>
        <div className="computers-owner quiet">
          <PersonSign name={computer.ownerName} small />
          <span>
            {computer.ownerName}
            {mine && " (you)"}, {computer.system}
          </span>
        </div>
        {computer.status === "disconnected" && departure && (
          <p className="quiet">{departure}</p>
        )}
        {computer.status === "offline" && (
          <>
            <p className="quiet">{lastSeen(computer, new Date())}</p>
            {previous && (
              <p className="quiet">
                If the runner still uses {previous}, disconnect this computer
                here and in the runner. Connect it again at{" "}
                {window.location.origin}, choose it for your agents and allow
                their folders again.
              </p>
            )}
          </>
        )}
      </div>
      <ConnectionState state={computer.status} />
      {canDisconnect && !asking && (
        <Button ref={opener} onClick={() => setAsking(true)}>
          {disconnect}
        </Button>
      )}
      {canDisconnect && asking && (
        <Question
          text={disconnectComputer(
            computer.name,
            mine ? undefined : computer.ownerName,
          )}
          detail={props.secretsGone}
          keep="Keep computer"
          onKeep={stop}
        >
          <SendButton
            kind="danger"
            send={() => api.disconnect(computer.id)}
            onDone={props.onDisconnected}
          >
            {disconnect}
          </SendButton>
        </Question>
      )}
      {computer.status !== "disconnected" && (
        <ComputerReadiness computer={computer} mine={mine} api={api} />
      )}
    </li>
  );
}
