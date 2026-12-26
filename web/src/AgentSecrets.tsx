import {
  type KeyboardEvent,
  type ReactNode,
  useEffect,
  useId,
  useMemo,
  useRef,
  useState,
} from "react";
import { flushSync } from "react-dom";
import type { AgentProps } from "./AgentsPage";
import type { Agent } from "./agents";
import {
  Button,
  Buttons,
  Card,
  Field,
  Note,
  Question,
  SendButton,
} from "./design";
import { createSecrets, type Secret, type SecretList } from "./secrets";
import "./skills.css";
import { useAnswer } from "./useAnswer";
import { useSubmit } from "./useSubmit";

type Props = AgentProps & { agent: Agent };
type Open = { what: "add" } | { what: "replace" | "delete"; name: string };

const isProblem = (result: SecretList) => !result.ok;

/** What an agent may use at which website. Only its owner sees this, and nobody sees a value again. */
export function AgentSecrets(props: Props) {
  const { agent, accountId, live, workspace, onSessionEnded } = props;
  const api = useMemo(
    () =>
      createSecrets(
        window.location.origin,
        workspace.id,
        accountId,
        agent.id,
        onSessionEnded,
      ),
    [workspace.id, accountId, agent.id, onSessionEnded],
  );
  const [result, setResult, reload] = useAnswer<SecretList>(
    api.list,
    isProblem,
  );
  useEffect(
    () =>
      live.subscribe((news) => {
        // Moving the agent or disconnecting its computer deletes them.
        if (["agents", "computers", "reload", "back"].includes(news.kind))
          reload();
      }),
    [live, reload],
  );
  const id = useId();
  const heading = useRef<HTMLHeadingElement>(null);
  const [open, setOpen] = useState<Open>();
  const [message, setMessage] = useState("");

  function start(next: Open) {
    setMessage("");
    setOpen(next);
  }
  function close() {
    flushSync(() => setOpen(undefined));
    heading.current?.focus(); // what was pressed is gone
  }
  function changed(now: SecretList, what: string) {
    setResult(() => now);
    setMessage(what);
    close();
  }

  const list = result?.ok ? result.secrets : [];
  return (
    <section className="skills-given" aria-labelledby={id}>
      <h2 id={id} ref={heading} tabIndex={-1}>
        Secrets
      </h2>
      <div className="skills-message" aria-live="polite">
        {message && <Note kind="good">{message}</Note>}
      </div>
      <p>
        A secret is a key for one website, for example to publish a package.
        Only you see this list, and nobody can read a secret again.
      </p>
      {result && !result.ok && <Note kind="problem">{result.message}</Note>}
      {result?.ok && list.length === 0 && (
        <p className="quiet">{agent.name} has no secrets.</p>
      )}
      {list.length > 0 && (
        <Card>
          <ul className="rows skills-rows">
            {list.map((secret) => (
              <Row
                key={secret.name}
                secret={secret}
                busy={open !== undefined}
                onAsk={(what) => start({ what, name: secret.name })}
              >
                {open?.what === "replace" && open.name === secret.name && (
                  <SecretForm
                    action="Replace secret"
                    send={(text) => api.replace(secret.name, text("value"))}
                    onDone={(now) => changed(now, `You replaced ${open.name}.`)}
                    onCancel={close}
                  />
                )}
                {open?.what === "delete" && open.name === secret.name && (
                  <Question
                    text={`Delete the secret ${secret.name} for ${agent.name}? Nobody can bring it back here. A computer could still have a copy, so also replace it at ${secret.website}.`}
                    keep="Keep secret"
                    onKeep={close}
                  >
                    <SendButton
                      kind="danger"
                      send={() => api.remove(secret.name)}
                      onDone={(now) =>
                        changed(now, `You deleted ${secret.name}.`)
                      }
                    >
                      Delete secret
                    </SendButton>
                  </Question>
                )}
              </Row>
            ))}
          </ul>
        </Card>
      )}
      {open?.what === "add" && (
        <Card>
          <SecretForm
            action="Add secret"
            isNew
            send={(text) =>
              api.add({
                name: text("name"),
                website: text("website"),
                value: text("value"),
              })
            }
            onDone={(now) => changed(now, "You added a secret.")}
            onCancel={close}
          >
            <Note kind="warning">
              {agent.name} can do whatever this key allows at its website, and a
              text in a ticket could trick it. Everyone who may use {agent.name}{" "}
              can use the key through it. So take a key with few rights and an
              end date.
            </Note>
          </SecretForm>
        </Card>
      )}
      {result?.ok &&
        !open &&
        (agent.status === "needs_computer" ? (
          <p className="quiet">Choose a computer for {agent.name} first.</p>
        ) : (
          <Buttons>
            <Button onClick={() => start({ what: "add" })}>Add a secret</Button>
          </Buttons>
        ))}
    </section>
  );
}

function Row(props: {
  secret: Secret;
  busy: boolean; // a form or a question is open
  onAsk: (what: "replace" | "delete") => void;
  children: ReactNode;
}) {
  const { secret } = props;
  const hidden = <span className="w-hidden-text"> {secret.name}</span>;
  return (
    <li>
      <div>
        {secret.name}
        <p className="skills-small quiet">Only for {secret.website}</p>
        {secret.unreadable && (
          <Note kind="problem">
            The server can't open it any more. Replace it.
          </Note>
        )}
      </div>
      {!props.busy && (
        <div className="skills-actions">
          <Button onClick={() => props.onAsk("replace")}>
            <span>Replace{hidden}</span>
          </Button>
          <Button onClick={() => props.onAsk("delete")}>
            <span>Delete{hidden}</span>
          </Button>
        </div>
      )}
      {props.children}
    </li>
  );
}

/** The page never keeps a value: it goes from the field to the server. */
function SecretForm(props: {
  action: string;
  isNew?: boolean;
  send: (text: (field: string) => string) => Promise<SecretList>;
  onDone: (now: SecretList) => void;
  onCancel: () => void;
  children?: ReactNode;
}) {
  const form = useRef<HTMLFormElement>(null);
  useEffect(() => form.current?.querySelector("input")?.focus(), []);
  const { busy, problem, submit } = useSubmit(props.send, props.onDone);
  return (
    <form
      ref={form}
      className="skills-review secrets-form"
      onSubmit={submit}
      onKeyDown={(event: KeyboardEvent) => {
        if (event.nativeEvent.isComposing || event.keyCode === 229) return; // picking a Japanese word
        if (event.key === "Escape") props.onCancel();
      }}
    >
      {props.children}
      {props.isNew && (
        <>
          <Field
            label="Name"
            name="name"
            autoComplete="off"
            autoCapitalize="characters"
            spellCheck={false}
            placeholder="NPM_TOKEN"
            hint="Up to 100 characters. Use capital letters, digits and underscores. Don't start with a digit."
            required
          />
          <Field
            label="Website"
            name="website"
            inputMode="url"
            autoComplete="off"
            autoCapitalize="none"
            spellCheck={false}
            placeholder="registry.npmjs.org"
            hint="The only one that gets it."
            required
          />
        </>
      )}
      <Field
        label={props.isNew ? "Secret" : "New secret"}
        name="value"
        type="password"
        autoComplete="new-password" // so the browser doesn't fill in the account's password
        spellCheck={false}
        hint="Use 8 to 4,000 characters on one line, at least 6 of them besides spaces. Passwords of databases and keys for signing don't work here."
        required
      />
      <Buttons>
        <Button type="submit" kind="main" aria-disabled={busy}>
          {props.action}
        </Button>
        <Button onClick={props.onCancel}>Cancel</Button>
      </Buttons>
      {problem && <Note kind="problem">{problem}</Note>}
    </form>
  );
}
