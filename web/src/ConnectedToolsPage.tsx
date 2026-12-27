import {
  type KeyboardEvent,
  useEffect,
  useMemo,
  useRef,
  useState,
} from "react";
import { flushSync } from "react-dom";
import { Link } from "react-router";
import "./ConnectedToolsPage.css";
import { ActionWords } from "./ActionWords";
import {
  type ActionLevel,
  arrivalFrom,
  type ConnectedTool,
  type ConnectedTools,
  createConnectedTools,
  type EnteredKey,
  handoverFrom,
  levels,
  problemOf,
  stateOf,
  type ToolAction,
  type ToolAnswer,
  type ToolList,
  type UnknownProgram,
  usersOf,
} from "./connectedTools";
import {
  Button,
  Buttons,
  Card,
  ChoiceField,
  CopyButton,
  Disclosure,
  EmptyState,
  Field,
  Label,
  Note,
  nameInList,
  Question,
  Scene,
  SendButton,
} from "./design";
import { type AppLinks, appLinks, insideApp } from "./desktopApp";
import type { Live } from "./live";
import { localFormat } from "./localTime";
import type { Members } from "./members";
import { CantShow, Loading } from "./NotLoaded";
import { OnlyOwners } from "./OnlyOwners";
import { type SettingsDrafts, useDraft } from "./settingsDrafts";
import { useAnswer } from "./useAnswer";
import { useOpen } from "./useOpen";
import { useSubmit } from "./useSubmit";
import type { Workspace } from "./workspaces";

type Props = {
  draft: SettingsDrafts["tool"];
  workspace: Workspace;
  members: Members;
  accountId: string;
  live: Live;
  onSessionEnded: () => void;
};

/** Owners connect tools here. The server tells members nothing about them. */
export function ConnectedToolsPage(props: Props) {
  const { workspace, accountId, live, onSessionEnded } = props;
  const api = useMemo(
    () =>
      createConnectedTools(
        window.location.origin,
        workspace.id,
        accountId,
        onSessionEnded,
      ),
    [workspace.id, accountId, onSessionEnded],
  );
  return (
    <div className="stack tools">
      <title>{`Connected tools in ${nameInList(workspace.name)} – Workngn`}</title>
      {workspace.role === "owner" ? (
        <Tools
          draft={props.draft}
          api={api}
          live={live}
          workspaceId={workspace.id}
        />
      ) : (
        <>
          <h1>Connected tools</h1>
          <OnlyOwners
            workspace={workspace}
            members={props.members}
            live={live}
            can="connect tools"
          />
        </>
      )}
    </div>
  );
}

const isProblem = (result: { ok: boolean }) => !result.ok;

function Tools(props: {
  draft: SettingsDrafts["tool"];
  api: ConnectedTools;
  live: Live;
  workspaceId: string;
}) {
  const { api, live, workspaceId } = props;
  const [result, setResult, reload] = useAnswer<ToolList>(api.list, isProblem);
  useEffect(
    () =>
      live.subscribe((news) => {
        if (news.kind === "tools" || news.kind === "reload") reload();
      }),
    [live, reload],
  );
  const heading = useRef<HTMLHeadingElement>(null);
  const opener = useRef<HTMLButtonElement>(null);
  const { draft } = props;
  const [adding, setAdding] = useState(() => !!draft.read());
  const [message, setMessage] = useState("");
  // Someone who comes back from a tool. It counts once, so it leaves the address.
  const [arrival, setArrival] = useState(() =>
    arrivalFrom(window.location.hash),
  );
  useEffect(() => {
    if (arrivalFrom(window.location.hash))
      window.history.replaceState(
        window.history.state,
        "",
        window.location.pathname + window.location.search,
      );
  }, []);
  const [fresh, setFresh] = useState(""); // a tool that was just added
  // In the app, a link brings what the person's browser got. The page may have been open for a while.
  useEffect(() => {
    async function receive() {
      const handover = handoverFrom(window.location.hash);
      if (!handover) return;
      window.history.replaceState(
        window.history.state,
        "",
        window.location.pathname + window.location.search,
      );
      setArrival(undefined);
      setFresh("");
      setArrival(await api.finishSignIn(handover));
      reload();
    }
    receive();
    window.addEventListener("popstate", receive);
    return () => window.removeEventListener("popstate", receive);
  }, [api, reload]);
  const tools = result?.ok ? result.tools : [];

  /** Shows a tool as it is now, without waiting for the list. */
  function put(tool: ConnectedTool) {
    setResult((old) => {
      if (!old?.ok) return old;
      const known = old.tools.some((one) => one.id === tool.id);
      return {
        ...old,
        tools: known
          ? old.tools.map((one) => (one.id === tool.id ? tool : one))
          : [...old.tools, tool],
      };
    });
  }

  function closeForm() {
    flushSync(() => setAdding(false));
    opener.current?.focus(); // the form had the focus, and is gone
  }

  function removed(tool: ConnectedTool, now: boolean) {
    flushSync(() =>
      setResult((old) =>
        old?.ok
          ? { ...old, tools: old.tools.filter((one) => one.id !== tool.id) }
          : old,
      ),
    );
    const what = signedIn(tool) ? "sign-in" : "key";
    setMessage(
      !signedIn(tool) && !tool.hasKey
        ? `You removed ${tool.name} and its action settings.`
        : now || !usersOf(tool)
          ? `You removed ${tool.name}. Its ${what} is deleted here.`
          : `You removed ${tool.name}. Its ${what} is deleted here when the runs that use it have ended.`,
    );
    // The button that had the focus is gone, unless the person went on to something else.
    if (document.activeElement === document.body) heading.current?.focus();
  }

  const usable = result?.ok && result.secretsKey === "usable";
  const add = (
    <Button ref={opener} kind="main" onClick={() => setAdding(true)}>
      Connect a tool
    </Button>
  );
  return (
    <>
      <h1 ref={heading} tabIndex={-1}>
        Connected tools
      </h1>
      <p>
        Connect a tool that your team uses, see what it can do, and set the most
        that agents may do with it. After that, the owner of an agent can turn
        it on for the agent.
      </p>
      {!result && <Loading />}
      {result && !result.ok && (
        <CantShow
          title="The connected tools can't be shown"
          message={result.message}
        />
      )}
      {result?.ok && !usable && (
        <Note kind={result.secretsKey === "broken" ? "problem" : "plain"}>
          {result.secretsKey === "broken"
            ? "This server can't read or store the keys of tools, because its SECRETS_KEY isn't a real key. Its administrator has to correct it, or make a new one with "
            : "One step is missing before you can connect a tool: this server needs a SECRETS_KEY to store keys safely. Its administrator can make one with "}
          <code>server new-secrets-key</code>, add it to the server's settings
          and restart the server.
        </Note>
      )}
      {tools.length > 0 && (
        <ul className="tools-list" aria-label="Tools">
          {tools.map((tool) => (
            <li key={tool.id}>
              <Card>
                <ToolCard
                  tool={tool}
                  usable={usable === true}
                  api={api}
                  agents={`/w/${workspaceId}/agents`}
                  problem={
                    arrival?.toolId === tool.id
                      ? problemOf(arrival, tool.name)
                      : ""
                  }
                  checksNow={
                    fresh === tool.id ||
                    (arrival?.toolId === tool.id && arrival.how === "done")
                  }
                  onChanged={(changed) => {
                    setArrival(undefined);
                    put(changed);
                    setMessage("");
                  }}
                  onLate={(words) => {
                    setMessage(words);
                    reload();
                  }}
                  onStale={reload}
                  onRemoved={(now) => removed(tool, now)}
                />
              </Card>
            </li>
          ))}
        </ul>
      )}
      {usable && adding && (
        <Card soft>
          <KeyForm
            newTool={draft}
            action="Connect this tool"
            cancel="Cancel"
            send={async (entered, text) => {
              const typed = draft.read();
              const answer = await api.add(
                text("name"),
                text("address"),
                entered,
              );
              if (answer.ok) draft.saved(typed);
              return answer;
            }}
            onCancel={() => {
              draft.edit();
              closeForm();
            }}
            onDone={(tool) => {
              setMessage(`You connected ${tool.name}.`);
              put(tool);
              setFresh(tool.id);
              if (!draft.read()) closeForm();
            }}
            onLate={(tool) => {
              setMessage(`You connected ${tool.name}.`);
              reload();
            }}
          />
        </Card>
      )}
      {usable && !adding && tools.length > 0 && <Buttons>{add}</Buttons>}
      {result?.ok && !adding && tools.length === 0 && (
        <EmptyState
          title="No tool is connected"
          level={2}
          align="left"
          picture={<Scene name="closed-toolbox" size="small" />}
          action={usable && add}
        >
          You need the address the tool gives you for connecting agents (MCP).
          Most tools also need a key or an account.
        </EmptyState>
      )}
      <p className="w-quiet w-small" aria-live="polite">
        {message}
      </p>
    </>
  );
}

const signedIn = ({ signIn }: ConnectedTool) =>
  signIn === "done" || signIn === "ended";

type CardProps = {
  tool: ConnectedTool;
  problem: string; // of a sign-in that just ended
  checksNow: boolean; // without a click, because the person waits for it
  usable: boolean; // whether the server can store keys
  api: ConnectedTools;
  agents: string; // the page with the agents
  onChanged: (tool: ConnectedTool) => void;
  /** Something was saved after its form was closed. */
  onLate: (words: string) => void;
  onStale: () => void;
  onRemoved: (now: boolean) => void;
};

/** One tool, with its state, its actions, and what an owner can do with it. */
function ToolCard(props: CardProps) {
  const { tool, usable, api, onChanged } = props;
  const { name } = tool;
  const [doing, setDoing] = useState<"replace" | "remove" | "signIn">();
  const [asking, setAsking] = useState(false);
  const replace = useRef<HTMLButtonElement>(null);
  const remove = useRef<HTMLButtonElement>(null);
  const again = useRef<HTMLButtonElement>(null);
  const checked = useRef(false);
  const [problem, setProblem] = useState("");
  const [tried, setTried] = useState(false); // without a click
  const state = stateOf(tool);
  const users = usersOf(tool);
  const access = signedIn(tool) ? "sign-in" : tool.hasKey ? "key" : undefined;

  /** It can take long, so the button says what it waits for. */
  async function check() {
    setProblem("");
    setAsking(true);
    const answer = await api.check(tool.id);
    setAsking(false);
    return answer;
  }

  /** The person has just done their part, and waits to hear if it works. */
  async function checkNow() {
    const answer = await check();
    if (answer.ok) onChanged(answer.tool);
    else setProblem(answer.message);
    setTried(true);
  }

  // biome-ignore lint/correctness/useExhaustiveDependencies: once, whatever else changes
  useEffect(() => {
    if (!props.checksNow) checked.current = false;
    if (!props.checksNow || checked.current) return;
    checked.current = true;
    setDoing((old) => (old === "signIn" ? undefined : old)); // it has worked
    checkNow();
  }, [props.checksNow]);

  /** Closes what is open, and puts the focus back on the button that opened it. */
  function stop() {
    const opener = { remove, replace, signIn: again }[doing ?? "replace"];
    flushSync(() => setDoing(undefined));
    opener.current?.focus();
  }

  return (
    <div className="tools-one">
      <div className="tools-head">
        <h2>{name}</h2>
        {/* A screen reader says it when a check ends. */}
        <span aria-live="polite">
          <Label kind={state.kind} icon={state.icon}>
            {state.word}
          </Label>
        </span>
      </div>
      <p className="tools-address">{tool.address}</p>
      <p className="w-quiet w-small">
        {tool.keyAddedBy}{" "}
        {signedIn(tool)
          ? "signed in"
          : tool.hasKey
            ? "added the key"
            : "added it, no key,"}{" "}
        on {localFormat("long").format(new Date(tool.keyAddedAt))}.
        {tool.checkedAt &&
          ` Last checked on ${localFormat("history").format(new Date(tool.checkedAt))}.`}
      </p>
      {users && <p className="w-small">Used right now by {users}.</p>}
      {usable && !tool.keyReadable && (
        <Note kind="problem">
          The server's SECRETS_KEY has changed, so it can't read this{" "}
          {signedIn(tool) ? "sign-in" : "key"} any more.{" "}
          {signedIn(tool) ? "Sign in again." : "Enter the key again."}
        </Note>
      )}
      {tool.keyReadable && tool.problem && tool.signIn !== "offered" && (
        <Note kind="problem">{tool.problem}</Note>
      )}
      {(problem || props.problem) && (
        <Note kind="problem">{problem || props.problem}</Note>
      )}
      {usable &&
        !doing &&
        (tool.signIn === "offered" || tool.signIn === "ended") && (
          <SignIn {...props} />
        )}
      {doing === "signIn" && <SignIn {...props} onCancel={stop} />}
      {doing === "replace" && (
        <KeyForm
          header={tool.header}
          action={
            tool.signIn ? `Use this key for ${name}` : `Replace key of ${name}`
          }
          cancel={tool.signIn ? "Cancel" : "Keep old key"}
          send={(entered) => api.replaceKey(tool.id, entered)}
          onCancel={stop}
          onDone={(changed) => {
            onChanged(changed);
            stop();
            checkNow();
          }}
          onLate={() =>
            props.onLate(`The new key of ${name} was already saved.`)
          }
        />
      )}
      {doing === "remove" && (
        <Question
          text={
            signedIn(tool)
              ? `Remove ${name} for everyone in this workspace? Workngn deletes its saved sign-in and action settings for good and asks ${name} to end the access.`
              : !tool.hasKey
                ? `Remove ${name} for everyone in this workspace? Workngn deletes its action settings for good.`
                : `Remove ${name} for everyone in this workspace? Workngn deletes its saved key and action settings for good. The key itself still works until you delete it at ${name}.`
          }
          detail={
            users && (
              <p>
                {users} can still use it until the work there has ended.{" "}
                {access
                  ? `To stop that too, delete the ${access} now.`
                  : "You can end access for those runs now too."}
              </p>
            )
          }
          keep={`Keep ${name}`}
          onKeep={stop}
        >
          <SendButton
            send={() => api.remove(tool.id, false)}
            onDone={() => props.onRemoved(false)}
          >
            Remove {name}
          </SendButton>
          {users && (
            <SendButton
              send={() => api.remove(tool.id, true)}
              onDone={() => props.onRemoved(true)}
            >
              {access
                ? `Remove and delete ${access} now`
                : "Remove and end access now"}
            </SendButton>
          )}
        </Question>
      )}
      {!doing && (
        <Buttons>
          {tool.keyReadable && (
            <SendButton
              send={check}
              onDone={(answer) => onChanged(answer.tool)}
            >
              {asking ? `Asking ${name}…` : `Check ${name}`}
            </SendButton>
          )}
          {usable && (
            <Button ref={replace} onClick={() => setDoing("replace")}>
              {tool.signIn ? "Use a key instead" : "Replace key"}
              <span className="w-hidden-text"> of {name}</span>
            </Button>
          )}
          {usable && tool.signIn === "done" && (
            <Button ref={again} onClick={() => setDoing("signIn")}>
              Sign in again<span className="w-hidden-text"> to {name}</span>
            </Button>
          )}
          <Button ref={remove} onClick={() => setDoing("remove")}>
            Remove {name}
          </Button>
        </Buttons>
      )}
      {tried && !asking && state.kind === "good" && (
        <Note>
          {name} works. Choose below what agents may do with it. Then open{" "}
          <Link to={props.agents}>an agent of yours</Link>, and turn {name} on
          there.
        </Note>
      )}
      {!tool.checkedAt && !asking && tool.actions.length === 0 && (
        <p className="w-quiet w-small">
          Nobody has asked {name} yet. Check it to see whether the key works and
          what the tool can do.
        </p>
      )}
      {tool.actions.length > 0 && <Actions {...props} />}
    </div>
  );
}

/** Says whose account the agents will use, before anybody goes there. */
function SignIn(props: CardProps & { onCancel?: () => void }) {
  const { tool, api, onCancel } = props;
  const [asking, setAsking] = useState(false);
  const [entering, setEntering] = useState<UnknownProgram>();
  const change = useRef<HTMLButtonElement>(null);
  const [links, setLinks] = useState<AppLinks>(); // of the app, if the page is inside one
  const [waiting, setWaiting] = useState(false); // for the person's own browser
  const [old, setOld] = useState(false); // an app that can't do this yet
  useEffect(() => {
    if (!insideApp()) return;
    appLinks().then((found) => {
      setLinks(found);
      setOld(!found);
    });
  }, []);
  useEffect(() => {
    if (props.problem) setWaiting(false);
  }, [props.problem]);
  const { program } = tool;

  async function start() {
    setAsking(true);
    const answer = await api.signIn(tool.id, links);
    if (!("address" in answer) || links) setAsking(false); // otherwise this page is about to go
    return answer;
  }

  /** In a browser, this page goes away. The app stays, and opens the person's browser. */
  function go(address: string) {
    window.location.assign(address);
    if (!links) return;
    setEntering(undefined);
    setWaiting(true);
  }

  return (
    <div className="tools-sign-in">
      <p>
        {tool.signIn === "offered" &&
          `${tool.name} wants a sign-in in the browser, or a key. `}
        Agents will use the account that you sign in with at {tool.name}, for
        everybody in this workspace, and can do there what the account may do.
        An account only for Workngn, with few rights, is best.
      </p>
      {waiting && (
        <Note>
          <span role="status">
            {tool.name} is open in your browser. Sign in there within 10
            minutes, then let the browser open Workngn again. This page shows
            how it went.
          </span>
        </Note>
      )}
      {old ? (
        <p>
          The sign-in only works in your browser. Open{" "}
          <strong>{window.location.origin}</strong> there, and go to Connected
          tools.
        </p>
      ) : entering ? (
        <ProgramForm
          key={entering.service}
          {...props}
          app={links}
          onGo={go}
          unknown={entering}
          onOther={setEntering}
          onCancel={() => {
            flushSync(() => setEntering(undefined));
            change.current?.focus();
          }}
        />
      ) : (
        <Buttons>
          <SendButton
            kind="main"
            send={start}
            onDone={(answer) =>
              "address" in answer
                ? go(answer.address)
                : setEntering(answer.unknown)
            }
          >
            {asking
              ? `Asking ${tool.name}…`
              : waiting
                ? `Begin again at ${tool.name}`
                : `Sign in to ${tool.name}`}
          </SendButton>
          {program && (
            <Button ref={change} onClick={() => setEntering(program)}>
              Change client ID
              <span className="w-hidden-text"> for {tool.name}</span>
            </Button>
          )}
          {onCancel && <Button onClick={onCancel}>Cancel</Button>}
        </Buttons>
      )}
      {old && onCancel && (
        <Buttons>
          <Button onClick={onCancel}>Close</Button>
        </Buttons>
      )}
    </div>
  );
}

type ProgramProps = CardProps & {
  app?: AppLinks;
  onGo: (address: string) => void;
  unknown: UnknownProgram;
  /** The tool names another service now. What was typed didn't go there. */
  onOther: (unknown: UnknownProgram) => void;
  onCancel: () => void;
};

/** For a service that only lets in programs that somebody registered there. */
function ProgramForm(props: ProgramProps) {
  const { tool, api, app, unknown, onGo, onOther, onCancel } = props;
  const form = useRef<HTMLFormElement>(null);
  useEffect(() => form.current?.querySelector("input")?.focus(), []);
  const { busy, problem, submit } = useSubmit(
    (text) =>
      api.signIn(tool.id, app, {
        service: unknown.service,
        id: text("id"),
        secret: text("secret"),
      }),
    (answer) =>
      "address" in answer ? onGo(answer.address) : onOther(answer.unknown),
  );
  return (
    <form
      ref={form}
      className="tools-form"
      onSubmit={submit}
      onKeyDown={(event: KeyboardEvent) => {
        if (event.nativeEvent.isComposing || event.keyCode === 229) return; // picking a Japanese word
        if (event.key === "Escape") onCancel();
      }}
    >
      <p>
        People sign in to {tool.name} at <strong>{unknown.service}</strong>. It
        only lets in programs that somebody registered there. Register Workngn
        there with this return address, and enter what you get:
      </p>
      <p className="tools-return">
        <code>{unknown.returnTo}</code>
        <CopyButton button name="return address" text={unknown.returnTo} />
      </p>
      <Field
        label="Client ID"
        name="id"
        autoComplete="off"
        spellCheck={false}
        required
        defaultValue={tool.program?.id}
      />
      <Field
        label="Client secret, if you got one"
        name="secret"
        type="password"
        autoComplete="new-password" // so the browser doesn't fill in the account's password
        spellCheck={false}
        hint={`It is stored encrypted, only goes to ${unknown.service}, and nobody can see it again.`}
      />
      <Buttons>
        <Button type="submit" kind="main" aria-disabled={busy}>
          {busy ? `Asking ${tool.name}…` : `Sign in to ${tool.name}`}
        </Button>
        <Button onClick={onCancel}>Cancel</Button>
      </Buttons>
      {problem && <Note kind="problem">{problem}</Note>}
    </form>
  );
}

function Actions(props: CardProps) {
  const { tool } = props;
  return (
    <section className="tools-actions" aria-label={`Actions of ${tool.name}`}>
      <h3>What agents may do</h3>
      <p className="w-quiet w-small">
        The words below are {tool.name}'s own, and nobody checked them. If the
        tool changes an action, it needs approval again.
      </p>
      <ul className="tools-list">
        {tool.actions.map((action) => (
          <li key={action.name}>
            <ActionRow {...props} action={action} />
          </li>
        ))}
      </ul>
      {tool.leftOut > 0 && (
        <p className="w-quiet w-small">
          {tool.leftOut === 1
            ? "1 more action can't be used here, "
            : `${tool.leftOut} more actions can't be used here, `}
          because of how the tool describes {tool.leftOut === 1 ? "it" : "them"}
          .
        </p>
      )}
    </section>
  );
}

/** One action. Only "Allowed" asks first, because then nobody looks at each call any more. */
function ActionRow(props: CardProps & { action: ToolAction }) {
  const { tool, action, api } = props;
  const menu = useRef<HTMLSelectElement>(null);
  const [asks, setAsks] = useState(""); // the version of the action that the question is about
  const [saving, setSaving] = useState<ActionLevel>();
  const [problem, setProblem] = useState("");

  async function save(level: ActionLevel): Promise<ToolAnswer> {
    const answer = await api.setLevel(tool.id, action, level);
    if (answer.ok) props.onChanged(answer.tool);
    else props.onStale(); // the tool may have changed the action
    return answer;
  }

  async function choose(level: ActionLevel) {
    if (saving) return;
    setProblem("");
    if (level === "allowed") {
      setAsks(action.print);
      return;
    }
    setSaving(level);
    const answer = await save(level);
    setSaving(undefined);
    if (!answer.ok) setProblem(answer.message);
  }

  function close() {
    flushSync(() => setAsks(""));
    menu.current?.focus();
  }

  const asking = asks === action.print && action.level !== "allowed";
  return (
    <div className="tools-action">
      <div className="tools-action-words">
        <h4>
          <code>{action.name}</code>{" "}
          {action.changed && (
            <Label kind="problem" icon="failed">
              Changed by the tool
            </Label>
          )}
        </h4>
        <ActionWords action={action} />
      </div>
      <ChoiceField
        ref={menu}
        label="Agents"
        aria-label={`What agents may do with ${action.name}`}
        value={asking ? "allowed" : (saving ?? action.level)}
        aria-disabled={saving !== undefined}
        problem={problem}
        onChange={(event) => choose(event.target.value as ActionLevel)}
      >
        {levels.map(({ id, name }) => (
          <option key={id} value={id}>
            {name}
          </option>
        ))}
      </ChoiceField>
      {asking && (
        <div className="tools-ask">
          <Question
            text={`Allow ${action.name} without asking? Then agents can use it at any time, with the full rights of the ${signedIn(tool) ? "account" : "key"}, and nobody looks at it first.`}
            detail={
              <>
                <p className="tools-words">
                  {tool.name} says: {action.description || "nothing about it."}
                </p>
                {action.definition && (
                  <p>
                    The tool also describes its fields in detail. Read that
                    first, under “Everything the tool says”.
                  </p>
                )}
              </>
            }
            keep="Don't allow it"
            onKeep={close}
          >
            <SendButton send={() => save("allowed")} onDone={close}>
              Allow {action.name}
            </SendButton>
          </Question>
        </div>
      )}
    </div>
  );
}

type KeyProps = {
  newTool?: SettingsDrafts["tool"];
  header?: string;
  action: string;
  cancel: string;
  send: (
    entered: EnteredKey,
    text: (field: string) => string,
  ) => Promise<ToolAnswer>;
  onCancel: () => void;
  onDone: (tool: ConnectedTool) => void;
  /** Like onDone, but this form was closed in the meantime. */
  onLate: (tool: ConnectedTool) => void;
};

/** Asks for a key. The page never keeps it: it goes from the field to the server. */
function KeyForm(props: KeyProps) {
  const [draft, typed] = useDraft(props.newTool);
  const [restored] = useState(!!typed);
  // A URL with credentials, a query or a fragment may contain a key. Keep it only in the open field.
  const [privateAddress, setPrivateAddress] = useState<string>();
  function edit(field: "name" | "address", value: string) {
    if (field === "address") {
      const sensitive = /[@?#]/.test(value);
      setPrivateAddress(sensitive ? value : undefined);
      if (sensitive) value = "";
    }
    const next = { name: "", address: "", ...typed, [field]: value };
    draft.edit(next.name || next.address ? next : undefined);
  }
  const form = useRef<HTMLFormElement>(null);
  const open = useOpen();
  useEffect(() => {
    if (!restored) form.current?.querySelector("input")?.focus();
  }, [restored]);
  const { busy, problem, submit } = useSubmit(
    async (text) => {
      const answer = await props.send(
        { header: text("header"), key: text("key") },
        text,
      );
      if (answer.ok && !open.current) props.onLate(answer.tool);
      return answer;
    },
    (answer) => props.onDone(answer.tool),
  );
  return (
    <form
      ref={form}
      className="tools-form"
      onSubmit={submit}
      onKeyDown={(event: KeyboardEvent) => {
        if (event.nativeEvent.isComposing || event.keyCode === 229) return; // picking a Japanese word
        if (event.key === "Escape") props.onCancel();
      }}
    >
      {props.newTool && (
        <>
          <Field
            label="Name"
            name="name"
            data-settings-draft=""
            readOnly={busy}
            value={typed?.name ?? ""}
            onChange={(event) => edit("name", event.target.value)}
            autoComplete="off"
            required
            placeholder="Sentry"
          />
          <Field
            label="Address"
            name="address"
            data-settings-draft=""
            readOnly={busy}
            value={privateAddress ?? typed?.address ?? ""}
            onChange={(event) => edit("address", event.target.value)}
            inputMode="url"
            autoComplete="off"
            spellCheck={false}
            required
            placeholder="https://tool.example.com/mcp"
            hint={
              privateAddress
                ? "This address may contain a key. It won't be kept if you leave this page."
                : "The tool's own instructions name its address for MCP. It can't be changed later, because the key is only for this address."
            }
          />
        </>
      )}
      <Field
        label="Key, if the tool needs one"
        readOnly={busy}
        name="key"
        type="password"
        autoComplete="new-password" // so the browser doesn't fill in the account's password
        spellCheck={false}
        hint={
          props.newTool
            ? "A key isn't kept when you leave this form. Make a key only for Workngn, with as few rights as possible, best only to read. It is stored encrypted, and nobody can see it again. Leave this empty if the tool offers a sign-in in the browser."
            : "Make a key only for Workngn, with as few rights as possible, best only to read. It is stored encrypted, and nobody can see it again."
        }
      />
      <Disclosure
        name="The key goes into another header"
        open={props.header ? true : undefined}
      >
        <Field
          label="Header"
          name="header"
          autoComplete="off"
          spellCheck={false}
          defaultValue={props.header}
          placeholder="X-Api-Key"
          hint="Only if the tool's instructions name one. Otherwise the key goes into Authorization, after Bearer."
        />
      </Disclosure>
      <Buttons>
        <Button
          type="submit"
          kind={props.newTool ? "main" : "plain"}
          aria-disabled={busy}
        >
          {props.action}
        </Button>
        <Button onClick={props.onCancel}>{props.cancel}</Button>
      </Buttons>
      {problem && <Note kind="problem">{problem}</Note>}
    </form>
  );
}
