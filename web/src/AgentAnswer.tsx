import { moneyWords } from "./costWords";
import { AgentSign, AgentWord, Button } from "./design";
import type { Message } from "./messages";

type Answer = NonNullable<Message["answer"]>;

/** Which agent answered, above its text. */
export function AgentByline(props: {
  name: string;
  children?: React.ReactNode;
}) {
  return (
    <>
      <AgentSign name={props.name} />
      <p className="byline">
        <strong>{props.name}</strong> <AgentWord /> {props.children}
      </p>
    </>
  );
}

/** What an answer is based on, and the way on from it. */
export function AnswerBasis(props: {
  answer: Answer;
  onTicket?: (() => void) | undefined;
}) {
  const { answer, onTicket } = props;
  return (
    <>
      <p className="quiet answer-basis">{basisWords(answer)}</p>
      {onTicket && (
        <p>
          <Button kind="quiet" onClick={onTicket}>
            Create ticket
          </Button>
        </p>
      )}
    </>
  );
}

export function basisWords(answer: Answer): string {
  const { project, branch, commit, seconds, cost, cut } = answer;
  const at = [branch, commit && `at ${commit.slice(0, 7)}`]
    .filter(Boolean)
    .join(" ");
  const from = [project, at].filter(Boolean).join(", ");
  const time =
    seconds < 60
      ? `${Math.max(seconds, 1)} s`
      : `${Math.floor(seconds / 60)} min`;
  const money = cost === undefined ? "cost unknown" : moneyWords(cost);
  return [
    cut && "The answer was too long, so its end is missing.",
    from && `From ${from}.`,
    `${time}, ${money}.`,
  ]
    .filter(Boolean)
    .join(" ");
}
