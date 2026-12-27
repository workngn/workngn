import {
  type FormEvent,
  type ReactNode,
  useRef,
  useState,
  useSyncExternalStore,
} from "react";
import {
  Link,
  Navigate,
  useLocation,
  useNavigate,
  useParams,
} from "react-router";
import {
  type AgentProps,
  AgentsProblem,
  useAgents,
  useOwnComputers,
} from "./AgentsPage";
import { changedAgent, newAgent } from "./agentForms";
import type { Agent } from "./agents";
import { agentTextWarning } from "./agentTextWarning";
import { type CodingTool, type Computer, toolNames } from "./computers";
import { CancelChanges, Discard } from "./Discard";
import {
  Button,
  Buttons,
  ChoiceField,
  EmptyState,
  Fact,
  Field,
  LongField,
  Note,
  nameInList,
  Scene,
} from "./design";
import { FocusHeading } from "./FocusHeading";
import { LevelField } from "./ModelFields";
import {
  isFullName,
  type Level,
  levelChoices,
  levelName,
  modelChoices,
  modelName,
  toolWarning,
} from "./models";
import { CantShow, Loading } from "./NotLoaded";
import { NotYet } from "./NotYet";
import { notConnected, toolOn } from "./readiness";
import { formSave } from "./SaveFeedback";
import { goneWords } from "./secrets";
import { useAlone } from "./useAlone";
import { useOpen } from "./useOpen";

export function CreateAgent(props: AgentProps) {
  const { base, workspace, forms } = props;
  const { computers, disconnected, problem } = useOwnComputers(props);
  const { typed } = useSyncExternalStore(forms.subscribe, () =>
    forms.read(newAgent),
  );
  // Once someone typed something, the form stays, whatever happens to their computers.
  const started = Object.values(typed).some((edit) => edit !== undefined);
  // Remember the automatic choice if the only computer disappears.
  const [only, setOnly] = useState<string>();
  const lost = disconnected?.some((one) => one.id === only);
  const automatic = lost
    ? only
    : computers?.length === 1
      ? computers[0]?.id
      : undefined;
  if (automatic !== only) setOnly(automatic);
  const noComputer = computers?.length === 0 && !started && !lost;
  return (
    <div className="stack">
      <title>{`Create an agent in ${nameInList(workspace.name)} – Workngn`}</title>
      {(!computers || noComputer) && (
        <FocusHeading>Create an agent</FocusHeading>
      )}
      {!computers && !problem && <Loading />}
      {problem && (
        <CantShow title="Your computers can't be shown" message={problem} />
      )}
      {noComputer && (
        <EmptyState
          align="left"
          title="Connect a computer first"
          picture={<Scene name="loose-cable" size="small" />}
          action={
            <Link
              className="w-button w-button-main"
              to={`${base}/computers/connect`}
            >
              Connect a computer
            </Link>
          }
        >
          An agent runs on your own computer, and you have none connected.
        </EmptyState>
      )}
      {computers && !noComputer && (
        <AgentForm
          {...props}
          computers={computers}
          disconnected={disconnected}
          automatic={automatic}
        />
      )}
    </div>
  );
}

export function EditAgent(props: AgentProps) {
  const { base, workspace, accountId } = props;
  const { agentId = "" } = useParams();
  const { result, reload } = useAgents(props);
  const { computers, disconnected, problem } = useOwnComputers(props);
  const agent = result?.ok && result.agents.find((one) => one.id === agentId);
  if (result?.ok && (!agent || agent.ownerId !== accountId)) {
    // The server would refuse a change.
    return <Navigate to={`${base}/agents/${agentId}`} replace />;
  }
  const failed = (result && !result.ok && result.message) || problem;
  return (
    <div className="stack">
      <title>{`Edit an agent of ${nameInList(workspace.name)} – Workngn`}</title>
      {!failed && !(agent && computers) && <Loading />}
      {failed && <AgentsProblem message={failed} />}
      {agent && computers && (
        <AgentForm
          {...props}
          key={agent.id}
          agent={agent}
          computers={computers}
          disconnected={disconnected}
          onRefused={reload}
        />
      )}
    </div>
  );
}

const allTools = ["claude", "codex", "opencode", "kimi"] as const;

/** What stands in the field for a full name at first. It is no name yet, so the server refuses it. */
const fullName = "claude-";

type FormProps = AgentProps & {
  agent?: Agent; // or a new one
  computers: Computer[];
  disconnected?: Computer[];
  automatic?: string;
  onRefused?: () => void;
};

/** What is typed here is kept in "forms", so it's still there after a look at another page. */
function AgentForm(props: FormProps) {
  const alone = useAlone();
  const { agent, base, computers, forms, workspace } = props;
  const { state } = useLocation();
  const fromRun = state?.fromRun;
  const secretsGone = goneWords(workspace, "Its");
  const navigate = useNavigate();
  // It stays, also when the name changes elsewhere.
  const [title] = useState(agent ? `Edit ${agent.name}` : "Create an agent");
  const key = agent?.id ?? newAgent;
  const form = useSyncExternalStore(forms.subscribe, () => forms.read(key));
  const { typed, busy, problems } = form;
  const button = useRef<HTMLButtonElement>(null); // to go on, once a question is answered
  const open = useOpen();

  const picked = typed.computerId?.to ?? agent?.computerId ?? props.automatic;
  const gone = props.disconnected?.find((one) => one.id === picked);
  // A computer can be disconnected while this is open. Then nothing is chosen, and never the next
  // one in the list.
  const chosen = computers.find((one) => one.id === picked)?.id ?? "";
  const saved = {
    name: agent?.name ?? "",
    instructions: agent?.instructions ?? "",
    computerId: agent?.computerId ?? "",
    tool: agent?.tool ?? "claude",
    model: agent?.model ?? "",
    level: agent?.level ?? "",
  };
  const model = typed.model?.to ?? saved.model;
  const level = (typed.level?.to ?? saved.level) as Level;
  const tool = (typed.tool?.to ?? saved.tool) as CodingTool;
  const computer = computers.find((one) => one.id === chosen);
  // Only a computer that can work with another tool says that it's ready there.
  const canHave = (name: CodingTool) =>
    agent?.tool === name ||
    (toolOn(computer?.tools, name)?.state === "ready" && !unconnected(name));
  const unconnected = (name: CodingTool) =>
    notConnected(computer?.tools, name) &&
    !(agent?.tool === name && agent.computerId === chosen);
  const toConnect = allTools.filter(
    (name) =>
      unconnected(name) && toolOn(computer?.tools, name)?.state === "ready",
  );

  // No release can start Kimi yet, so it's only here where a computer can.
  const others = (["codex", "opencode", "kimi"] as const).filter(
    (name) => name !== "kimi" || canHave(name) || toConnect.includes(name),
  );
  const warning = toolWarning(tool);

  function chooseTool(next: CodingTool) {
    forms.edit(key, "tool", next, saved.tool);
    // The tools have different models and levels. What the other one doesn't have goes back to its own choice.
    const has = (list: { value: string }[], value: string) =>
      list.some((one) => one.value === value);
    if (!has(modelChoices(next, model), model))
      forms.edit(key, "model", "", saved.model);
    if (!has(levelChoices(next), level))
      forms.edit(key, "level", "", saved.level);
  }

  const text = (field: "name" | "instructions") =>
    typed[field]?.to ?? saved[field];

  async function submit(event: FormEvent) {
    event.preventDefault();
    if (agent?.archived || busy) return;
    // The computer they chose here is gone, and they have no other. The agent stays where it is.
    if (agent && !chosen) forms.takeSaved(key, "computerId");
    const done = await (agent ? forms.change(key) : forms.create(chosen));
    if (!open.current) return; // someone who left during a slow save stays where they are
    if (!done) return props.onRefused?.();
    const page = `${base}/agents/${done.agent.id}`;
    if (done.complete)
      navigate(page, {
        state: {
          message: `You ${agent ? "changed" : "created"} ${done.agent.name}.`,
          fromRun,
        },
      });
    else if (!agent) navigate(`${page}/edit`);
  }

  /** Asks what to do if the saved text changed since this person began. */
  function conflict(field: keyof typeof saved, what: string, now: ReactNode) {
    const edit = typed[field];
    if (!agent || !edit || busy) return null;
    if (edit.from === saved[field] || edit.to === saved[field]) return null;
    return (
      <Conflict
        what={what}
        now={now}
        onKeep={() => {
          forms.keepMine(key, field, saved[field]);
          button.current?.focus();
        }}
        onUse={() => {
          forms.takeSaved(key, field);
          button.current?.focus();
        }}
      />
    );
  }

  return (
    <>
      <FocusHeading>{title}</FocusHeading>
      {fromRun && (
        <Link to={fromRun.address}>Back to run {fromRun.number}</Link>
      )}
      <NotYet computer={computer} tool={tool} />
      <form className="agents-form" onSubmit={submit}>
        {agent?.archived && (
          <Note kind="problem">
            This agent was archived. Restore it on{" "}
            <Link to={`${base}/agents/${agent.id}`}>the agent's page</Link> to
            save your changes.
          </Note>
        )}
        <Field
          label="Name"
          value={text("name")}
          onChange={(event) =>
            forms.edit(key, "name", event.target.value, saved.name)
          }
          problem={problems.name}
          autoComplete="off"
          required
        />
        {conflict("name", "name", saved.name)}
        {(computers.length > 0 || gone) && (
          <ChoiceField
            label="Computer"
            hint="Only your own computers are here."
            value={chosen}
            onChange={(event) =>
              forms.edit(
                key,
                "computerId",
                event.target.value,
                saved.computerId,
              )
            }
            required={
              computers.length > 0 && (!agent || typed.computerId !== undefined)
            }
          >
            {!chosen && <option value="">Choose a computer</option>}
            {computers.map((computer) => (
              <option key={computer.id} value={computer.id}>
                {computer.name}
                {computer.status === "offline" && " (offline)"}
              </option>
            ))}
          </ChoiceField>
        )}
        {gone && <Note kind="problem">{gone.name} was disconnected.</Note>}
        {computers.length === 0 && (
          <Note>
            You have no connected computer.{" "}
            <Link to={`${base}/computers/connect`}>Connect a computer</Link>
          </Note>
        )}
        {conflict("computerId", "computer", agent?.computerName)}
        {agent && chosen && chosen !== saved.computerId && (
          <Note kind="warning">
            If {agent.name} moves, a run that waits for an answer stops, because
            only the old computer has its copy.{secretsGone}
          </Note>
        )}
        <ChoiceField
          label="Coding tool"
          hint="The program that does the agent's work on your computer."
          value={tool}
          onChange={(event) => chooseTool(event.target.value as CodingTool)}
          required
        >
          <option value="claude">
            {toolNames.claude}
            {toConnect.includes("claude") && " (not connected)"}
          </option>
          {others.map((name) => (
            <option key={name} value={name} disabled={!canHave(name)}>
              {toolNames[name]}
              {!canHave(name) &&
                (toConnect.includes(name)
                  ? " (not connected)"
                  : " (not available yet)")}
            </option>
          ))}
        </ChoiceField>
        {toConnect.length > 0 && (
          <Note>
            {toConnect.map((name) => toolNames[name]).join(" and ")}{" "}
            {toConnect.length > 1 ? "aren't" : "isn't"} connected on{" "}
            {computer?.name}. You can connect coding tools there, on the
            computer itself.
          </Note>
        )}
        {conflict("tool", "coding tool", toolNames[saved.tool])}
        {warning && <Note kind="warning">{warning}</Note>}
        <ChoiceField
          label="Model"
          hint={
            tool === "claude"
              ? "A short name always means the newest model of its kind."
              : tool === "opencode"
                ? "OpenCode uses the model that you chose on your computer."
                : undefined
          }
          value={isFullName(tool, model) ? fullName : model}
          onChange={(event) =>
            forms.edit(key, "model", event.target.value, saved.model)
          }
        >
          {modelChoices(tool, "").map((one) => (
            <option key={one.value} value={one.value}>
              {one.name}
            </option>
          ))}
          {tool === "claude" && (
            <option value={fullName}>Another one, by its full name</option>
          )}
        </ChoiceField>
        {isFullName(tool, model) && (
          <Field
            label="Full name of the model"
            hint="It begins with claude-, such as claude-opus-5-6."
            value={model}
            onChange={(event) =>
              forms.edit(
                key,
                "model",
                event.target.value || fullName, // so that the field stays
                saved.model,
              )
            }
            autoComplete="off"
            spellCheck={false}
          />
        )}
        {conflict("model", "model", modelName(saved.model))}
        <LevelField
          tool={tool}
          value={level}
          onChange={(next) => forms.edit(key, "level", next, saved.level)}
        />
        {conflict("level", "thinking level", levelName(saved.level))}
        <LongField
          label="Instructions"
          hint={agentTextWarning(alone)}
          value={text("instructions")}
          onChange={(event) =>
            forms.edit(
              key,
              "instructions",
              event.target.value,
              saved.instructions,
            )
          }
          problem={problems.instructions}
          rows={8}
        />
        {conflict("instructions", "instructions", saved.instructions)}
        {agent && (
          <p className="quiet">
            New runs use these instructions and this model, also when you
            continue earlier work. A run that already waits, works or waits for
            an answer keeps what it started with.
          </p>
        )}
        {problems.other && <Note kind="problem">{problems.other}</Note>}
        <Buttons>
          <Button
            ref={button}
            type={agent?.archived ? "button" : "submit"}
            kind="main"
            aria-disabled={busy || !!agent?.archived}
          >
            {agent?.archived
              ? "Archived"
              : agent
                ? "Save changes"
                : "Create agent"}
          </Button>
          {formSave(busy).status}
          <CancelChanges
            changed={changedAgent(typed, saved)}
            to={agent ? `${base}/agents/${agent.id}` : `${base}/agents`}
            state={{ fromRun }}
            onDiscard={() => forms.discard(key)}
          />
        </Buttons>
      </form>
    </>
  );
}

function Conflict(props: {
  what: string;
  now: ReactNode;
  onKeep: () => void;
  onUse: () => void;
}) {
  const { what, now } = props;
  return (
    <fieldset
      className="agents-conflict"
      aria-label={`Two versions of the ${what}`}
    >
      <Note kind="problem">
        You saved a change to the {what} on another page meanwhile.
      </Note>
      <Fact name="Saved now">
        <span className="agents-instructions">{now || "Nothing"}</span>
      </Fact>
      <Buttons>
        <Button onClick={props.onKeep}>Keep my {what}</Button>
        <Discard
          label={`Use the saved ${what}`}
          question={`Replace your unsaved ${what} with the saved ${what}?`}
          keep="Keep editing"
          onDiscard={props.onUse}
        />
      </Buttons>
    </fieldset>
  );
}
