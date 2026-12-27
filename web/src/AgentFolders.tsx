import {
  useCallback,
  useEffect,
  useId,
  useMemo,
  useRef,
  useState,
} from "react";
import { flushSync } from "react-dom";
import { Link } from "react-router";
import type { AgentProps } from "./AgentsPage";
import type { Agent } from "./agents";
import { folderLines } from "./beforeWork";
import { WhatToDo } from "./ComputerReadiness";
import {
  type Computer,
  type Computers,
  createComputers,
  type Folder,
  type FolderList,
} from "./computers";
import { removeFolder } from "./confirmationWords";
import { Button, Card, Note, Question, SendButton } from "./design";
import { insideApp } from "./desktopApp";
import { useAnswer } from "./useAnswer";

const isProblem = (result: FolderList) => !result.ok;

/**
 * The folders that agents on this agent's computer may work in. Here the owner can only take one
 * back. Approving needs the app or a command on the computer itself.
 */
export function AgentFolders(
  props: AgentProps & { agent: Agent; computer: Computer | undefined },
) {
  const { agent, workspace, accountId, live, onSessionEnded } = props;
  const { computerId } = agent;
  const mine = agent.ownerId === accountId;
  const id = useId();
  const heading = useRef<HTMLHeadingElement>(null);
  const lastRemoval = useRef<Folder | undefined>(undefined);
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
  const load = useCallback(async () => {
    // A request started before removal can still show the old approval.
    const folder = lastRemoval.current;
    const result = await api.folders(computerId);
    if (folder && folder === lastRemoval.current && result.ok) {
      const notice = removalMessage(folder, result.folders);
      if (!notice) lastRemoval.current = undefined;
      setMessage(notice);
    }
    return result;
  }, [api, computerId]);
  const [result, , reload] = useAnswer<FolderList>(load, isProblem);
  useEffect(
    () =>
      live.subscribe((news) => {
        if (
          ["computers", "projects", "channels", "reload", "back"].includes(
            news.kind,
          )
        )
          reload();
      }),
    [live, reload],
  );

  /** Its owner can give the agent work in this project now. */
  const leadsOn = (folder: Folder) =>
    mine &&
    !agent.archived &&
    agent.status !== "needs_computer" &&
    !folder.removed &&
    props.projects?.some((one) => one.id === folder.projectId);

  function removed(folder: Folder) {
    lastRemoval.current = folder;
    setMessage(removalMessage(folder));
    reload();
    heading.current?.focus(); // the button is gone
  }

  return (
    <section className="agents-users" aria-labelledby={id}>
      <h2 id={id} ref={heading} tabIndex={-1}>
        Approved folders
      </h2>
      <p className="quiet">
        {agent.status === "needs_computer"
          ? `${agent.computerName} was disconnected, so none of its folders count any more.`
          : `Agents on ${agent.computerName} may work only in copies of these folders.`}
      </p>
      {result && !result.ok && <Note kind="problem">{result.message}</Note>}
      {result?.ok &&
        result.folders.length === 0 &&
        agent.status !== "needs_computer" && (
          <p>
            {mine
              ? "None yet."
              : `Ask ${agent.ownerName} to approve a folder for your project.`}
          </p>
        )}
      {result?.ok && result.folders.length > 0 && (
        <Card>
          <ul className="rows members">
            {result.folders.map((folder) => (
              <li key={folder.projectId}>
                <div className="agents-folder">
                  <span>
                    <strong>{folder.prefix}</strong> {folder.projectName}
                  </span>
                  <span className="quiet">
                    {folder.name}
                    {folder.removed &&
                      ". Removed. The computer confirms it when it's online."}
                  </span>
                  {leadsOn(folder) && (
                    <Link to={`${props.base}/p/${folder.projectId}`}>
                      Open {folder.prefix} tickets
                    </Link>
                  )}
                </div>
                {mine && !folder.removed && (
                  <RemoveFolder
                    key={folder.name}
                    folder={folder}
                    computer={agent.computerName}
                    send={() => api.removeFolder(computerId, folder.projectId)}
                    onDone={() => removed(folder)}
                  />
                )}
              </li>
            ))}
          </ul>
        </Card>
      )}
      {result?.ok && result.folders.some(leadsOn) && (
        <p>
          To give {agent.name} work, choose it under “Assignee” on a ticket.
        </p>
      )}
      {mine && agent.status !== "needs_computer" && (
        <div>
          {folderLines(
            props.projects,
            result?.ok ? result.folders : [],
            props.computer,
            insideApp(),
          ).map((line) => (
            <WhatToDo key={line.text} line={line} />
          ))}
        </div>
      )}
      <div aria-live="polite">
        {message && <Note kind="good">{message}</Note>}
      </div>
    </section>
  );
}

export function removalMessage(folder: Folder, folders: Folder[] = []) {
  if (folders.some((one) => one.projectId === folder.projectId && !one.removed))
    return "";
  return `No new work starts in ${folder.name}.`;
}

function RemoveFolder(props: {
  folder: Folder;
  computer: string;
  send: () => ReturnType<Computers["removeFolder"]>;
  onDone: () => void;
}) {
  const [asking, setAsking] = useState(false);
  const opener = useRef<HTMLButtonElement>(null);
  if (!asking) {
    return (
      <Button ref={opener} onClick={() => setAsking(true)}>
        <span>
          Remove
          <span className="w-hidden-text">
            {" "}
            the folder for {props.folder.prefix}
          </span>
        </span>
      </Button>
    );
  }
  return (
    <Question
      text={removeFolder(props.folder.name, props.computer)}
      keep="Keep approval"
      onKeep={() => {
        flushSync(() => setAsking(false));
        opener.current?.focus();
      }}
    >
      <SendButton kind="danger" send={props.send} onDone={props.onDone}>
        Remove approval
      </SendButton>
    </Question>
  );
}
