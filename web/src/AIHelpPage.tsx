import {
  type KeyboardEvent,
  useEffect,
  useMemo,
  useRef,
  useState,
} from "react";
import { flushSync } from "react-dom";
import type { Members } from "./members";
import { CantShow, Loading } from "./NotLoaded";
import { OnlyOwners } from "./OnlyOwners";
import { formSave } from "./SaveFeedback";
import "./AIHelpPage.css";
import { AgentUseSection } from "./AgentUse";
import { KindSection, useChosen, WhatIsSent } from "./AIKinds";
import { PrivateForMembers, PrivateSection } from "./AIPrivate";
import { UseSection, useLimit } from "./AIUse";
import {
  type AI,
  type AICompany,
  type AIModel,
  type AIPrice,
  type AIService,
  companies,
  createAI,
  type Entered,
  type ModelAnswer,
  type ServiceAnswer,
  type ServiceList,
  stateOf,
} from "./ai";
import { byPrice } from "./aiModels";
import {
  Button,
  Buttons,
  Card,
  ChoiceField,
  EmptyState,
  Field,
  Label,
  Note,
  Question,
  Scene,
  SendButton,
} from "./design";
import type { Live } from "./live";
import { dollars, priceText, tooFine, toUnits } from "./money";
import { useAnswer } from "./useAnswer";
import { useOpen } from "./useOpen";
import { useSubmit } from "./useSubmit";
import type { Workspace } from "./workspaces";

type Props = {
  workspace: Workspace;
  members: Members;
  accountId: string;
  live: Live;
  onSessionEnded: () => void;
};

/** Everyone can open this page. Only owners see the services, and everyone their own use. */
export function AIHelpPage(props: Props) {
  const { workspace, accountId, live, onSessionEnded } = props;
  const api = useMemo(
    () =>
      createAI(window.location.origin, workspace.id, accountId, onSessionEnded),
    [workspace.id, accountId, onSessionEnded],
  );
  const owner = workspace.role === "owner";
  return (
    <div className="stack ai-help">
      <title>{`AI help in ${workspace.name} – Workngn`}</title>
      {owner ? (
        <Services api={api} live={live} />
      ) : (
        <>
          <h1>AI help</h1>
          <OnlyOwners
            workspace={workspace}
            members={props.members}
            live={live}
            can="connect an AI service"
          />
          <WhatIsSent api={api} live={live} />
          <PrivateForMembers api={api} live={live} />
        </>
      )}
      <UseSection key={workspace.role} owner={owner} api={api} live={live} />
      <AgentUseSection
        key={`agents ${workspace.role}`}
        owner={owner}
        api={api}
        live={live}
      />
    </div>
  );
}

const isProblem = (result: { ok: boolean }) => !result.ok;

function Services({ api, live }: { api: AI; live: Live }) {
  const [result, setResult, reload] = useAnswer<ServiceList>(
    api.list,
    isProblem,
  );
  useEffect(
    () =>
      live.subscribe((news) => {
        if (news.kind === "ai" || news.kind === "reload") reload();
      }),
    [live, reload],
  );
  const heading = useRef<HTMLHeadingElement>(null);
  const opener = useRef<HTMLButtonElement>(null);
  const [connecting, setConnecting] = useState(false);
  const [connected, setConnected] = useState(""); // the ID of the newest one
  const [message, setMessage] = useState("");
  const services = result?.ok ? result.services : [];
  const limit = useLimit(api, live);
  const [summaries] = useChosen(api, "summaries", live);
  const [drafts] = useChosen(api, "drafts", live);
  /** The kinds of help that end with a service. */
  const usedFor = (id: string) => [
    ...(summaries?.ok && summaries.use?.serviceId === id ? ["summaries"] : []),
    ...(drafts?.ok && drafts.use?.serviceId === id ? ["ticket drafts"] : []),
  ];

  /** Shows a service as it is now, without waiting for the list. */
  function put(service: AIService) {
    setResult((old) => {
      if (!old?.ok) return old;
      const known = old.services.some((one) => one.id === service.id);
      return {
        ...old,
        services: known
          ? old.services.map((one) => (one.id === service.id ? service : one))
          : [...old.services, service],
      };
    });
  }

  function closeForm() {
    flushSync(() => setConnecting(false));
    opener.current?.focus(); // the form had the focus, and is gone
  }

  /** Something was saved after its form was closed. Another form may be open now, so it stays. */
  function late(words: string) {
    setMessage(words);
    reload();
  }

  function removed(service: AIService) {
    flushSync(() =>
      setResult((old) =>
        old?.ok
          ? {
              ...old,
              services: old.services.filter((one) => one.id !== service.id),
            }
          : old,
      ),
    );
    setMessage(`You removed ${service.name}. Any saved key is deleted here.`);
    // The button that had the focus is gone, unless the person went on to something else.
    if (document.activeElement === document.body) heading.current?.focus();
  }

  const usable = result?.ok && result.secretsKey === "usable";
  const connect = (
    <Button ref={opener} kind="main" onClick={() => setConnecting(true)}>
      Connect a service
    </Button>
  );
  return (
    <>
      <h1 ref={heading} tabIndex={-1}>
        AI help
      </h1>
      <p>
        AI help writes summaries and drafts of tickets, when someone asks for
        one. It needs an AI service and a key of your own.
      </p>
      {!result && <Loading />}
      {result && !result.ok && (
        <CantShow
          title="The AI services can't be shown"
          message={result.message}
        />
      )}
      {result?.ok && !usable && (
        <SecretsKeyNote broken={result.secretsKey === "broken"} />
      )}
      {result?.ok && (
        <section className="ai-group" aria-label="Services">
          <h2>Services</h2>
          {services.length > 0 && (
            <ul className="ai-services">
              {services.map((service) => (
                <li key={service.id}>
                  <Card>
                    <ServiceCard
                      service={service}
                      usable={usable === true}
                      isNew={service.id === connected}
                      usedFor={usedFor(service.id)}
                      api={api}
                      onChanged={(changed) => {
                        put(changed);
                        setMessage(""); // "You connected X" is old news, and wrong if X refused the key
                      }}
                      onLate={late}
                      onRemoved={() => removed(service)}
                    />
                  </Card>
                </li>
              ))}
            </ul>
          )}
          {usable && connecting && (
            <Card soft>
              <ConnectForm
                connected={services.map((service) => service.company)}
                limit={limit}
                api={api}
                onCancel={closeForm}
                onDone={(service) => {
                  setMessage(`You connected ${service.name}.`);
                  setConnected(service.id);
                  put(service);
                  closeForm();
                }}
                onLate={(service) => late(`You connected ${service.name}.`)}
              />
            </Card>
          )}
          {usable && !connecting && services.length > 0 && (
            <Buttons>{connect}</Buttons>
          )}
          {!connecting && services.length === 0 && (
            <EmptyState
              title="No service is connected"
              align="left"
              picture={<Scene name="closed-toolbox" size="small" />}
              action={usable && connect}
            >
              Everything else in Workngn works without one.
            </EmptyState>
          )}
        </section>
      )}
      <p className="w-quiet w-small" aria-live="polite">
        {message}
      </p>
      {(["summaries", "drafts"] as const).map((kind) => (
        <KindSection
          key={kind}
          kind={kind}
          api={api}
          live={live}
          services={usable ? services.filter((one) => one.keyReadable) : []}
        />
      ))}
      <PrivateSection api={api} live={live} />
    </>
  );
}

/** Only owners see this. Nothing is broken when the server is new, so it's only red if something is. */
function SecretsKeyNote({ broken }: { broken: boolean }) {
  return (
    <Note kind={broken ? "problem" : "plain"}>
      {broken
        ? "This server can't read or store the keys of AI services, because its SECRETS_KEY isn't a real key. Its administrator has to correct it, or make a new one with "
        : "One step is missing before you can connect an AI service: this server needs a SECRETS_KEY to store keys safely. Its administrator can make one with "}
      <code>server new-secrets-key</code>, add it to the server's settings and
      restart the server. Everything else works.
    </Note>
  );
}

const dayFormat = new Intl.DateTimeFormat(undefined, { dateStyle: "long" });
const timeFormat = new Intl.DateTimeFormat(undefined, {
  dateStyle: "medium",
  timeStyle: "short",
});

type CardProps = {
  service: AIService;
  usable: boolean; // whether the server can store keys
  isNew: boolean; // connected on this page just now
  usedFor: string[]; // the kinds of help that end when it's removed
  api: AI;
  onChanged: (service: AIService) => void;
  onLate: (words: string) => void;
  onRemoved: () => void;
};

/** One service, with its state and what an owner can do with it. */
function ServiceCard(props: CardProps) {
  const { service, usable, api, onChanged } = props;
  const [doing, setDoing] = useState<"replace" | "remove">();
  const [loaded, setLoaded] = useState<{
    models: AIModel[];
    pricesFrom: string;
    of: string;
  }>();
  // Another owner may replace the key. The old key's models say nothing about the new one.
  const offer =
    loaded?.of === service.keyAddedAt && service.keyReadable
      ? loaded
      : undefined;
  const replace = useRef<HTMLButtonElement>(null);
  const remove = useRef<HTMLButtonElement>(null);
  const { name, lastTest } = service;
  const state = stateOf(service);

  const [asking, setAsking] = useState(false);

  /** Asks which models there are. It can take long, so the button says what it waits for. */
  async function load() {
    setAsking(true);
    const answer = await api.models(service.id);
    setAsking(false);
    return answer;
  }

  /** Closes what is open, and puts the focus back on the button that opened it. */
  function stop() {
    const opener = doing === "remove" ? remove : replace;
    flushSync(() => setDoing(undefined));
    opener.current?.focus();
  }

  const ofService = <span className="w-hidden-text"> of {name}</span>;
  return (
    <div className="ai-service">
      <div className="ai-service-head">
        <h3>{name}</h3>
        {/* A screen reader says it when a test ends. */}
        <span aria-live="polite">
          <Label kind={state.kind} icon={state.icon}>
            {state.word}
          </Label>
        </span>
      </div>
      <p className="w-quiet w-small">
        {service.keyAddedBy} added the key on{" "}
        {dayFormat.format(new Date(service.keyAddedAt))}.
        {lastTest &&
          ` Last tried ${lastTest.model ? `with ${lastTest.model} ` : ""}on ${timeFormat.format(new Date(lastTest.at))}.`}
      </p>
      {usable && !service.keyReadable && (
        <Note kind="problem">
          The server's SECRETS_KEY has changed, so it can't read this key any
          more. Enter the key again.
        </Note>
      )}
      {service.keyReadable && lastTest?.message && (
        <Note kind="problem">{lastTest.message}</Note>
      )}
      {!doing && offer && (
        <TestForm
          service={service}
          models={offer.models}
          pricesFrom={offer.pricesFrom}
          api={api}
          onTested={onChanged}
          onPriced={(model) =>
            setLoaded(
              (old) => old && { ...old, models: swap(old.models, model) },
            )
          }
          onLate={props.onLate}
        />
      )}
      {doing === "replace" && (
        <KeyForm
          company={service.company}
          name={name}
          address={service.address ?? ""}
          action={`Replace key of ${name}`}
          cancel="Keep old key"
          send={(entered) => api.replace(service.id, entered)}
          onCancel={stop}
          onDone={(changed) => {
            onChanged(changed);
            stop();
          }}
          onLate={() =>
            props.onLate(`The new key of ${name} was already saved.`)
          }
        />
      )}
      {doing === "remove" && (
        <Question
          text={removeWords(service, props.usedFor)}
          keep={`Keep ${name}`}
          onKeep={stop}
        >
          <SendButton
            send={() => api.remove(service.id)}
            onDone={props.onRemoved}
          >
            Remove {name}
          </SendButton>
        </Question>
      )}
      {!doing && (
        <Buttons>
          {service.keyReadable && !offer && (
            <SendButton
              send={load}
              onDone={(answer) => {
                if (answer.models.length > 0)
                  setLoaded({
                    models: answer.models,
                    pricesFrom: answer.pricesFrom,
                    of: answer.service.keyAddedAt,
                  });
                onChanged(answer.service);
              }}
            >
              {asking ? `Asking ${name}…` : `Test ${name}`}
            </SendButton>
          )}
          {usable && (
            <Button ref={replace} onClick={() => setDoing("replace")}>
              Replace key{ofService}
            </Button>
          )}
          <Button ref={remove} onClick={() => setDoing("remove")}>
            Remove {name}
          </Button>
        </Buttons>
      )}
      {!doing && props.isNew && !offer && !lastTest && (
        <p className="w-quiet w-small">
          The key is stored, but nobody has tried it yet. Test it to see whether
          it works.
        </p>
      )}
    </div>
  );
}

/** What removing a service means. */
export function removeWords(
  { company, name }: Pick<AIService, "company" | "name">,
  usedFor: string[],
) {
  const off =
    usedFor.length > 0
      ? ` This also turns off ${usedFor.join(" and ")} for everyone. What was used so far stays in the list below.`
      : "";
  const still =
    company === "compatible"
      ? ""
      : ` The key itself still works until you delete it at ${name}.`;
  return `Remove ${name} for everyone in this workspace? Workngn deletes any saved key for good.${off}${still} To use it again, connect it again.`;
}

/** Puts a model in the place of the old one with its name. */
const swap = (models: AIModel[], model: AIModel) =>
  models.map((one) => (one.name === model.name ? model : one));

type TestProps = {
  service: AIService;
  models: AIModel[];
  pricesFrom: string;
  api: AI;
  onTested: (service: AIService) => void;
  onPriced: (model: AIModel) => void;
  onLate: (words: string) => void;
};

/** Lets the owner choose a model, and asks it one tiny question. It must have a price first. */
function TestForm(props: TestProps) {
  const { service, api, onTested } = props;
  const models = byPrice(props.models);
  const menu = useRef<HTMLSelectElement>(null);
  const change = useRef<HTMLButtonElement>(null);
  useEffect(() => menu.current?.focus(), []); // the button that led here is gone
  const [chosen, setChosen] = useState(
    () => service.lastTest?.model ?? models[0]?.name, // stays, also when a new price changes the order
  );
  const [pricing, setPricing] = useState(false);
  const [priceMessage, setPriceMessage] = useState("");
  const asks = useRef(false);
  const model = models.find(({ name }) => name === chosen) ?? models[0];
  if (!model) return null;
  const { name, price } = model;
  const asksPrice = !price || pricing;
  asks.current = asksPrice;

  /** The price form of this answer is gone. If there is another one now, it stays open. */
  function latePrice(priced: AIModel) {
    if (asks.current) setPricing(true); // it may only be open because there was no price
    props.onPriced(priced);
    props.onLate(`The price of ${priced.name} was already changed.`);
  }

  /** Someone else changed the price, so this one was refused. The form stays, and compares with it. */
  function changedPrice(now: AIModel) {
    if (asks.current) setPricing(true);
    props.onPriced(now);
  }

  function closePrice(priced?: AIModel) {
    flushSync(() => {
      if (priced) {
        props.onPriced(priced);
        setPriceMessage(
          priced.ownPrice ? "Price saved." : "Custom price removed.",
        );
      }
      setPricing(false);
    });
    (change.current ?? menu.current)?.focus(); // without a price, there is nothing to change
  }
  return (
    <div className="ai-form">
      <ChoiceField
        ref={menu}
        label="Model to test"
        value={name}
        onChange={(event) => {
          setChosen(event.target.value);
          setPriceMessage("");
          setPricing(false);
        }}
        hint={`${service.name} accepted the key and listed these models. The test asks one tiny question, which can cost a little. An answer can take up to 2 minutes.`}
      >
        {models.map((one) => (
          <option key={one.name}>{one.name}</option>
        ))}
      </ChoiceField>
      {price && (
        <p className="w-small">
          For a million tokens, {name} costs ${priceText(price.input)} for what
          is sent and ${priceText(price.output)} for the answer.{" "}
          <span className="w-quiet">
            {model.ownPrice
              ? "An owner entered this price."
              : `This is from our price list of ${dayFormat.format(new Date(`${props.pricesFrom}T12:00`))}.`}
          </span>
        </p>
      )}
      {price && !pricing && (
        <Buttons>
          <SendButton
            key={name}
            send={() => api.test(service.id, name)}
            onDone={(answer) => onTested(answer.service)}
          >
            Ask this model
          </SendButton>
          <Button
            ref={change}
            onClick={() => {
              setPriceMessage("");
              setPricing(true);
            }}
          >
            Change price
          </Button>
        </Buttons>
      )}
      <span role="status" className="w-quiet w-small">
        {priceMessage}
      </span>
      {asksPrice && (
        <PriceForm
          key={name} // another model starts with its own price
          model={model}
          send={(entered) => api.setPrice(service.id, model, entered)}
          onChanged={changedPrice}
          onCancel={() => closePrice()}
          onDone={closePrice}
          onLate={latePrice}
        />
      )}
    </div>
  );
}

type Priced = Extract<ModelAnswer, { ok: true }>;

type PriceProps = {
  model: AIModel;
  send: (price?: AIPrice) => Promise<ModelAnswer>;
  onChanged: (now: AIModel) => void;
  onCancel: () => void;
  onDone: (model: AIModel) => void;
  /** Like onDone, but this form was closed in the meantime. */
  onLate: (model: AIModel) => void;
};

function readPrice(text: string) {
  const amount = toUnits(text, 3);
  if (amount === undefined)
    return tooFine(text, 3)
      ? "A price can have at most 3 digits after the point. Round it up, for example 0.0375 to 0.038."
      : "Write both prices in dollars, like 4 or 0.75.";
  if (amount > 10_000_000) return "A price can be at most $10,000.";
  return amount;
}

/** Asks what a model costs. The amounts go to the server as whole numbers. */
function PriceForm(props: PriceProps) {
  const { model, onCancel } = props;
  const { name, price } = model;
  const form = useRef<HTMLFormElement>(null);
  const [errors, setErrors] = useState<{ input?: string; output?: string }>({});
  function check(field: "input" | "output", text: string) {
    const value = text && readPrice(text);
    setErrors((old) => ({
      ...old,
      [field]: typeof value === "string" ? value : undefined,
    }));
  }
  const changing = price !== undefined;
  useEffect(() => {
    const typing = form.current?.contains(document.activeElement);
    if (changing && !typing) form.current?.querySelector("input")?.focus();
  }, [changing]);
  // If the price changes while the form is open, a field that nobody touched takes the new one.
  // Otherwise, saving again would bring the old one back.
  const before = useRef(price);
  useEffect(() => {
    for (const name of ["input", "output"] as const) {
      const field = form.current?.elements.namedItem(name);
      const old = before.current ? priceText(before.current[name]) : "";
      if (field instanceof HTMLInputElement && field.value === old)
        field.value = price ? priceText(price[name]) : "";
    }
    before.current = price;
  }, [price]);
  const open = useOpen();
  async function send(entered?: AIPrice): Promise<ModelAnswer> {
    const answer = await props.send(entered);
    if (answer.ok && !open.current) props.onLate(answer.model);
    if (!answer.ok && answer.now) props.onChanged(answer.now);
    return answer;
  }
  function done(answer: { model: AIModel }) {
    if (open.current) props.onDone(answer.model);
  }
  const forget = useRef(false);
  const { busy, problem, submit } = useSubmit<Priced>(
    async (text) => {
      if (forget.current) return send();
      const input = readPrice(text("input"));
      const output = readPrice(text("output"));
      if (typeof input === "number" && typeof output === "number")
        return send({ input, output });
      setErrors({
        input: typeof input === "string" ? input : undefined,
        output: typeof output === "string" ? output : undefined,
      });
      return { ok: false as const, message: "" };
    },
    (answer) => done(answer),
  );
  const saving = formSave(busy);
  return (
    <form
      ref={form}
      className="ai-form"
      onSubmit={(event) => {
        forget.current =
          (event.nativeEvent as SubmitEvent).submitter?.getAttribute(
            "value",
          ) === "forget";
        return submit(event);
      }}
      onKeyDown={(event: KeyboardEvent) => {
        if (event.nativeEvent.isComposing || event.keyCode === 229) return; // picking a Japanese word
        if (event.key === "Escape" && price) onCancel();
      }}
    >
      {!price && (
        <Note>
          We don't know what {name} costs. Enter its price, so that it counts
          for the monthly limit. For a model on your own computer, enter 0.
        </Note>
      )}
      <Field
        label="Price for a million tokens sent, in dollars"
        readOnly={saving.readOnly}
        name="input"
        inputMode="decimal"
        autoComplete="off"
        required
        hint="Each price can be up to $10,000 with at most 3 digits after the point."
        onChange={(event) => check("input", event.target.value)}
        problem={errors.input}
        defaultValue={price && priceText(price.input)}
      />
      <Field
        label="Price for a million tokens in answers, in dollars"
        readOnly={saving.readOnly}
        name="output"
        inputMode="decimal"
        autoComplete="off"
        required
        onChange={(event) => check("output", event.target.value)}
        problem={errors.output}
        defaultValue={price && priceText(price.output)}
        hint="The company's page about prices shows both. Past requests keep the price they were counted with."
      />
      <Buttons>
        <Button type="submit" aria-disabled={busy}>
          Save price
        </Button>
        {price && <Button onClick={onCancel}>Keep old price</Button>}
      </Buttons>
      {model.ownPrice && (
        <Buttons>
          <Button
            type="submit"
            value="forget"
            formNoValidate
            aria-disabled={busy}
          >
            Remove custom price
          </Button>
        </Buttons>
      )}
      {saving.status}
      {problem && <Note kind="problem">{problem}</Note>}
    </form>
  );
}

type ConnectProps = {
  limit: number | undefined; // for a month. Missing until the page knows it
  connected: AICompany[];
  api: AI;
  onCancel: () => void;
  onDone: (service: AIService) => void;
  onLate: (service: AIService) => void;
};

/** Lets the owner choose a company, and shows what it keeps before they enter a key. */
function ConnectForm(props: ConnectProps) {
  const { connected, api } = props;
  const menu = useRef<HTMLSelectElement>(null);
  useEffect(() => menu.current?.focus(), []);
  // Each company once. There can be several compatible services, each with its own address.
  const free = ({ id }: { id: AICompany }) =>
    id === "compatible" || !connected.includes(id);
  const [chosen, setChosen] = useState(companies.find(free)?.id);
  // The chosen one stays, also if someone connects it now. Otherwise the form would lose its text.
  const choices = companies.filter((one) => one.id === chosen || free(one));
  const company = choices.find(({ id }) => id === chosen);
  if (!company) return null;
  return (
    <div className="ai-form">
      <h3>Connect a service</h3>
      <ChoiceField
        ref={menu}
        label="Service"
        value={company.id}
        onChange={(event) => setChosen(event.target.value as AICompany)}
        hint={company.keeps}
      >
        {choices.map((choice) => (
          <option key={choice.id} value={choice.id}>
            {choice.name}
          </option>
        ))}
      </ChoiceField>
      {company.link && (
        <a
          className="w-small"
          href={company.link}
          target="_blank"
          rel="noreferrer"
        >
          What {company.name} does with the text, in its own words
        </a>
      )}
      <p className="w-small">
        Connecting sends no messages. Later, each summary or draft can cost
        money, and the company charges the owner of the key.
        {props.limit !== undefined &&
          ` Workngn stops at an estimated ${dollars(props.limit)} a month, and you can change that under “Use of AI help”.`}
      </p>
      <KeyForm
        key={company.id} // another company starts with an empty key
        company={company.id}
        name={company.name}
        address=""
        main
        action={
          company.id === "compatible"
            ? "Connect this service"
            : `Connect ${company.name}`
        }
        cancel="Cancel"
        send={(entered) => api.connect(company.id, entered)}
        onCancel={props.onCancel}
        onDone={props.onDone}
        onLate={props.onLate}
      />
    </div>
  );
}

type KeyProps = {
  company: AICompany;
  name: string;
  address: string;
  main?: boolean;
  action: string;
  cancel: string;
  send: (entered: Entered) => Promise<ServiceAnswer>;
  onCancel: () => void;
  onDone: (service: AIService) => void;
  /** Like onDone, but this form was closed in the meantime. */
  onLate: (service: AIService) => void;
};

/** Asks for a key. The page never keeps it: it goes from the field to the server. */
function KeyForm(props: KeyProps) {
  const compatible = props.company === "compatible";
  const form = useRef<HTMLFormElement>(null);
  const { main } = props;
  const open = useOpen();
  useEffect(() => {
    if (!main) form.current?.querySelector("input")?.focus();
  }, [main]);
  const { busy, problem, submit } = useSubmit(
    async (text) => {
      const answer = await props.send({
        address: text("address"),
        key: text("key"),
        paid: text("paid") === "on",
      });
      // useSubmit ignores this one. But whoever closed the form should know that it was saved. If
      // the whole page is gone too, as after signing out, this reaches nobody.
      if (answer.ok && !open.current) props.onLate(answer.service);
      return answer;
    },
    (answer) => props.onDone(answer.service),
  );
  return (
    <form
      ref={form}
      className="ai-form"
      onSubmit={submit}
      onKeyDown={(event: KeyboardEvent) => {
        if (event.nativeEvent.isComposing || event.keyCode === 229) return; // picking a Japanese word
        if (event.key === "Escape") props.onCancel();
      }}
    >
      {compatible && (
        <Field
          label="Address"
          name="address"
          inputMode="url"
          autoComplete="off"
          spellCheck={false}
          required
          defaultValue={props.address}
          placeholder="https://ai.example.com/v1"
          hint="It often ends in /v1. An address in your own network must be allowed by the server's administrator."
        />
      )}
      <Field
        label={compatible ? "Key, if the service needs one" : "Key"}
        name="key"
        type="password"
        autoComplete="new-password" // so the browser doesn't fill in the account's password
        spellCheck={false}
        required={!compatible}
        hint={
          compatible
            ? "It is stored encrypted, and nobody can see it again. A new address always needs the key again."
            : `Make a key at ${props.name} and paste it here. It is stored encrypted, and nobody can see it again.`
        }
      />
      {props.company === "google" && (
        <label className="ai-paid">
          <input type="checkbox" name="paid" required />
          <span>This key belongs to a paid Google account</span>
        </label>
      )}
      <Buttons>
        <Button
          type="submit"
          kind={main ? "main" : "plain"}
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
