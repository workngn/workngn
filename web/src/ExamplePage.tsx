import { type ReactNode, useEffect, useRef, useState } from "react";
import { Link } from "react-router";
import {
  AgentSign,
  AgentWord,
  Button,
  Buttons,
  Card,
  Icon,
  Label,
  LinesChanged,
  Note,
  PersonSign,
  SendButton,
} from "./design";
import { exampleWindows, saveExample } from "./exampleTour";
import { useSaveChoice } from "./SaveFeedback";
import { WorkspaceTitle } from "./WorkspaceTitle";
import {
  type ExampleDecision,
  exampleName,
  type Workspace,
  type Workspaces,
} from "./workspaces";
import "./changes.css";
import "./example.css";

type State = NonNullable<Workspace["example"]>;
type Props = {
  base: string;
  noProjects: boolean;
  workspace: Workspace;
  state: State;
  api: Workspaces;
  onSaved: (workspace: Workspace) => void;
  /** Loads the workspace again, because the example may be gone. */
  onStale: () => void;
  general?: string; // the address of #general, if it is known
};

/**
 * What Workngn is for, shown with made-up work: a talk becomes a ticket, an agent brings a result, and the
 * person decides. All of it is written here. It's no real project, ticket or run, so it can't get among
 * them, and no button here starts anything.
 */
export function ExamplePage(props: Props) {
  const { workspace, state, api, onSaved, onStale } = props;
  const windows = useRef<ReturnType<typeof exampleWindows>>(undefined);
  const deciding = useRef(false);
  const [gone, setGone] = useState("");
  useEffect(() => {
    const other = exampleWindows(workspace.id, () => {
      // A late decision gets its own explanation before leaving the page.
      if (!deciding.current) onStale();
    });
    windows.current = other;
    return () => {
      windows.current = undefined;
      other.close();
    };
  }, [workspace.id, onStale]);

  // Leaving by the menu must clear the old entry too.
  useEffect(() => {
    if (gone) return onStale;
  }, [gone, onStale]);

  async function decide(decision: ExampleDecision) {
    deciding.current = true;
    const result = await saveExample(api, workspace.id, decision);
    deciding.current = false;
    if (result.ok) windows.current?.changed();
    else if (result.gone) setGone(result.message);
    return result;
  }

  if (gone)
    return (
      <>
        <WorkspaceTitle>{exampleName}</WorkspaceTitle>
        <h1>{exampleName}</h1>
        <Note kind="problem">{gone}</Note>
        <Link to={props.base}>Back to {workspace.name}</Link>
      </>
    );
  return (
    <>
      <WorkspaceTitle>{exampleName}</WorkspaceTitle>
      <h1>{exampleName}</h1>
      <div className="example">
        <Card soft>
          <div className="example-about">
            <p>
              This is an example, and only you see it. We made it up: nobody
              wrote these messages, and no agent worked. It costs nothing. Until
              you remove it, you find it again behind your name in the menu.
            </p>
            <SendButton
              send={() => saveExample(api, workspace.id)}
              onDone={() => {
                windows.current?.changed();
                const { example: _, ...rest } = workspace;
                onSaved(rest);
              }}
            >
              Remove example
            </SendButton>
          </div>
        </Card>
        <ol className="example-line">
          <Stop title="Two people find a problem">
            <Message name="Mia">
              The total is wrong when somebody uses a voucher. A customer just
              called.
            </Message>
            <Message name="Tom">
              I see it too. It takes the voucher off twice.
            </Message>
          </Stop>
          <Stop title="Their talk becomes a ticket">
            <Ticket state={state} />
          </Stop>
          <Stop title="An agent brings back a result">
            <Result />
          </Stop>
          <Stop title="You decide" yours={state === "open"}>
            <Decision {...props} decide={decide} />
          </Stop>
        </ol>
      </div>
    </>
  );
}

/** One stop on the way from the talk to the result. */
function Stop(props: { title: string; yours?: boolean; children: ReactNode }) {
  return (
    <li className={props.yours ? "example-stop example-yours" : "example-stop"}>
      <h2>{props.title}</h2>
      {props.children}
    </li>
  );
}

const Mark = () => <Label>Example</Label>;

function Message(props: { name: string; children: ReactNode }) {
  return (
    <div className="example-message">
      <PersonSign name={props.name} />
      <div>
        <p className="example-who">
          <strong>{props.name}</strong> <Mark />
        </p>
        <p>{props.children}</p>
      </div>
    </div>
  );
}

const ticketStates: Record<State, ReactNode> = {
  open: "In review",
  accepted: "Done",
  sent_back: "Todo",
};

function Ticket({ state }: { state: State }) {
  return (
    <div className="example-ticket">
      <span className="example-number">
        <Icon name="ticket" /> SHOP-4
      </span>
      <strong>Voucher counts twice</strong>
      <Mark />
      <span className="example-state" role="status">
        <span className="w-hidden-text">Status: </span>
        {ticketStates[state]}
      </span>
    </div>
  );
}

const lines = [
  { kind: "same", number: 12, text: "function cartTotal(items, voucher) {" },
  {
    kind: "removed",
    number: 13,
    text: "  const total = sum(items) - voucher;",
  },
  { kind: "added", number: 13, text: "  const total = sum(items);" },
  { kind: "same", number: 14, text: "  return bill(total, voucher);" },
  { kind: "same", number: 15, text: "}" },
] as const;
const signs = {
  same: { sign: " ", word: "" },
  added: { sign: "+", word: "Added: " },
  removed: { sign: "−", word: "Removed: " },
} as const;

function Result() {
  return (
    <div className="example-message">
      <AgentSign name="Example agent" />
      <div>
        <p className="example-who">
          <strong>Example agent</strong> <AgentWord /> <Mark />
        </p>
        <p>
          The cart and the bill both took the voucher off. Now only the bill
          does.
        </p>
        <div className="changes-file example-file">
          <div className="changes-name changes-name-fixed">
            <span className="changes-path">cart.js</span>
            <LinesChanged added={1} removed={1} />
          </div>
          <table className="changes-lines" aria-label="What changed in cart.js">
            <colgroup>
              <col className="changes-numbers" />
              <col />
            </colgroup>
            <tbody>
              {lines.map(({ kind, number, text }) => (
                <tr key={kind + number}>
                  <td className={`changes-number changes-${kind}`}>{number}</td>
                  <td className={`changes-text changes-${kind}`}>
                    <span className="changes-plus" aria-hidden="true">
                      {signs[kind].sign}
                    </span>
                    {signs[kind].word && (
                      <span className="w-hidden-text">{signs[kind].word}</span>
                    )}
                    <code>{text}</code>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
        <p className="changes-hint">
          No agent did this. We wrote it as an example.
        </p>
      </div>
    </div>
  );
}

const outcomes: Record<ExampleDecision, { title: string; text: string }> = {
  accepted: {
    title: "You accepted the example",
    text: "The ticket is done now. With real work, the changes wait on a branch of their own, and nothing is merged until a person does it.",
  },
  sent_back: {
    title: "You sent the example back",
    text: "The ticket is back in Todo, but no agent starts here. With real work, you write what is missing, and the agent goes on with what it already did. Before it starts, you see what it gets and what it may cost.",
  },
};

function Decision(
  props: Props & {
    decide: (decision: ExampleDecision) => ReturnType<typeof saveExample>;
  },
) {
  const { base, workspace, state, onSaved } = props;
  const [again, setAgain] = useState(false);
  const outcome = useRef<HTMLHeadingElement>(null);
  const choice = useRef<HTMLParagraphElement>(null);
  const moved = useRef(false); // the button that was pressed is gone, so reading goes on here
  const decided = state !== "open" && !again;
  // biome-ignore lint/correctness/useExhaustiveDependencies: only when the buttons change
  useEffect(() => {
    if (moved.current) (outcome.current ?? choice.current)?.focus();
    moved.current = false;
  }, [decided]);

  const { pending, choose, status, problem } = useSaveChoice(
    async (decision: ExampleDecision) => {
      const result = await props.decide(decision);
      if (result.ok) {
        moved.current = true;
        setAgain(false);
        onSaved({ ...workspace, example: decision });
      }
      return result;
    },
    "once",
  );
  const onward = (
    <p>
      {decided ? "Now start" : "Or start"} with your own work.{" "}
      {props.noProjects ? (
        <>
          <Link to={`${base}/projects`} state={{ createProject: true }}>
            Create project
          </Link>{" "}
          for your first ticket.{" "}
        </>
      ) : (
        <>
          <Link to={`${base}/projects`}>Open your projects</Link>.{" "}
        </>
      )}
      <Link to={props.general ?? base}>Go to # general</Link>
      {props.noProjects && " to write a message first."}
    </p>
  );
  if (decided)
    return (
      <div className="example-decision">
        <h3 ref={outcome} tabIndex={-1}>
          {outcomes[state].title}
        </h3>
        <p>{outcomes[state].text}</p>
        <Buttons>
          <Button
            onClick={() => {
              moved.current = true;
              setAgain(true);
            }}
          >
            Decide again
          </Button>
        </Buttons>
        {onward}
      </div>
    );
  return (
    <div className="example-decision">
      <p ref={choice} tabIndex={-1}>
        Read what changed. Nothing counts as done until a person says so.
      </p>
      <Buttons>
        <Button
          kind="main"
          aria-disabled={!!pending}
          onClick={() => choose("accepted")}
        >
          Accept result
        </Button>
        <Button aria-disabled={!!pending} onClick={() => choose("sent_back")}>
          Send back
        </Button>
      </Buttons>
      {status}
      {problem && <Note kind="problem">{problem}</Note>}
      {onward}
    </div>
  );
}
