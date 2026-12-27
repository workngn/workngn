import { useEffect, useState } from "react";
import { CopyDetails } from "./CopyDetails";
import { Button, ErrorState, LoadingState, Note } from "./design";
import { focusOn } from "./focus";

type Problem = { message: string };

/**
 * What stands on a page until its first answer. "useAnswer" asks again by itself after a problem,
 * so the button is only for people who don't want to wait, and the text doesn't tell them to.
 */
export function NotLoaded(props: {
  /** Such as "Loading Acme…". */
  loading: string;
  /** Such as "Acme can't be shown". */
  title: string;
  problem: Problem | undefined;
  onTry: () => void;
}) {
  const { problem } = props;
  if (!problem) return <LoadingState>{props.loading}</LoadingState>;
  return (
    <ErrorState
      title={props.title}
      level={2}
      action={
        <>
          <TryAgain problem={problem} onTry={props.onTry} />
          <CopyDetails message={problem.message} />
        </>
      }
    >
      {keepsTrying(problem.message)}
    </ErrorState>
  );
}

/** For a problem that "useAnswer" got: it asks again by itself. */
export const keepsTrying = (message: string) =>
  `${message.replace(" Try again in a moment.", "")} This page keeps trying.`;

/** What stands below a page's title until its first answer. Quick answers never show it. */
export const Loading = () => <LoadingState align="left">Loading…</LoadingState>;

/** Stands below a page's title when "useAnswer" got a problem. It asks again by itself. */
export function CantShow(props: {
  /** Such as "The skills can't be shown". */
  title: string;
  level?: 2 | 3;
  message: string;
}) {
  return (
    <ErrorState
      align="left"
      title={props.title}
      level={props.level ?? 2}
      action={<CopyDetails message={props.message} />}
    >
      {keepsTrying(props.message)}
    </ErrorState>
  );
}

/** A missing part of a page whose other answers are still useful. */
export function loadProblem(
  name: string,
  answer: { ok: true } | ({ ok: false } & Problem) | undefined,
  reload: () => void,
) {
  if (!answer || answer.ok) return null;
  return (
    <Note kind="problem">
      {name} can't be shown. {keepsTrying(answer.message)}{" "}
      <TryAgain problem={answer} onTry={reload} part={name} />
    </Note>
  );
}

/** Says "Trying…" until the next answer, also if that is the same problem again. */
export function TryAgain(props: {
  problem: Problem;
  onTry: () => void;
  /** Distinguishes retries when several parts of a page failed. */
  part?: string;
}) {
  const [tried, setTried] = useState<Problem>();
  // Once it worked, the button is gone, and the keyboard goes on with the page.
  const used = tried !== undefined;
  useEffect(
    () => () => {
      if (!used) return;
      setTimeout(() => {
        if (document.activeElement === document.body)
          focusOn(document.querySelector("main"));
      });
    },
    [used],
  );
  const action = tried === props.problem ? "Trying…" : "Try again";
  return (
    <Button
      aria-label={props.part ? `${action}: ${props.part}` : undefined}
      onClick={() => {
        setTried(props.problem);
        props.onTry();
      }}
    >
      {action}
    </Button>
  );
}
