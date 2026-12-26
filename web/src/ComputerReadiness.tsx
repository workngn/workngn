import { useEffect, useRef, useState } from "react";
import type { Computer, Computers } from "./computers";
import { CopyButton, SendButton } from "./design";
import {
  finding,
  otherTools,
  type ReadinessLine,
  readiness,
  versionNotes,
} from "./readiness";

const patience = 60_000; // milliseconds. Two programs may each take 20 seconds to answer

/** One line about a computer, with what to type or where to get a program. */
export function WhatToDo({ line }: { line: ReadinessLine }) {
  const { text, command, link } = line;
  return (
    <p>
      {text}
      {command && (
        <>
          {" "}
          <span className="computers-command">
            <code>{command}</code> <CopyButton name="command" text={command} />
          </span>
        </>
      )}
      {link && (
        <>
          {" "}
          <a href={link.address} target="_blank" rel="noopener noreferrer">
            {link.text}
          </a>
        </>
      )}
    </p>
  );
}

/** Whether a computer has what agents need. Its owner can make it look again. */
export function ComputerReadiness(props: {
  computer: Computer;
  mine: boolean;
  api: Computers;
}) {
  const { computer, api } = props;
  const [asked, setAsked] = useState<string>(); // the time of the answer that we had then
  const [gaveUp, setGaveUp] = useState<string>(); // on a newer answer than this one
  const before = useRef("");
  const answer = computer.tools?.checkedAt ?? "never";
  const online = computer.status === "online";
  const checking = online && asked === answer;

  useEffect(() => {
    if (!checking) return;
    const timer = setTimeout(() => {
      setAsked(undefined);
      setGaveUp(answer);
    }, patience);
    return () => clearTimeout(timer);
  }, [checking, answer]);

  const { good, lines, checked, result } = readiness(computer, new Date());
  const needsOwner =
    !props.mine &&
    lines.some(
      (line) => line.command || line.link || finding(line) !== line.text,
    );
  const others = otherTools(computer.tools);
  const status = checking
    ? "Checking…"
    : gaveUp === answer
      ? "The computer didn't answer. Update the runner there, or try again."
      : checked;
  return (
    <div className="computers-tools">
      <div className={good ? "quiet" : undefined}>
        {lines.map((line) => (
          <WhatToDo
            key={line.text}
            line={props.mine ? line : { text: finding(line) }}
          />
        ))}
        {needsOwner && (
          <p>Ask {computer.ownerName} to finish setting up this computer.</p>
        )}
        {others && <p className="quiet">{others}</p>}
        {versionNotes(computer.tools).map((note) => (
          <p className="quiet" key={note}>
            {note}
          </p>
        ))}
        <p className="quiet" role="status">
          {status}
          {asked && asked !== answer && (
            <span className="w-hidden-text"> {result}</span>
          )}
        </p>
      </div>
      {props.mine && online && (
        <SendButton
          send={() => {
            before.current = answer; // the new one can be here before the reply
            setGaveUp(undefined);
            return api.check(computer.id);
          }}
          onDone={() => setAsked(before.current)}
        >
          <span>
            Check again
            <span className="w-hidden-text"> {computer.name}</span>
          </span>
        </SendButton>
      )}
    </div>
  );
}
