import { type ReactNode, useEffect, useRef, useState } from "react";
import { flushSync } from "react-dom";
import { useLimit } from "./AIUse";
import type { AI, AIKind, AIModel, AIService, ChosenAnswer } from "./ai";
import { byPrice, firstChoice } from "./aiModels";
import { Button, Buttons, Card, ChoiceField, Note, SendButton } from "./design";
import type { Live } from "./live";
import { dollars, priceText } from "./money";
import { useAnswer } from "./useAnswer";

const isProblem = (result: { ok: boolean }) => !result.ok;

/** What the page says about each kind of help. */
const words = {
  summaries: {
    heading: "Summaries",
    help: "summaries",
    one: "a summary",
    when: "When someone asks for a summary of a thread or of new messages in a public channel, their text and the names of their writers and of attached files go to",
    what: "a thread or new messages",
    gets: "It gets the text, and the names of the writers and of attached files.",
  },
  drafts: {
    heading: "Ticket drafts",
    help: "ticket drafts",
    one: "a draft",
    when: "When someone asks for a draft of a ticket from a thread in a public channel, the thread's text, the names of its writers and of attached files, and the names of the project's labels go to",
    what: "a thread",
    gets: "It gets the text, the names of the writers and of attached files, and the names of the project's labels. It only suggests a ticket: a person changes it and creates it.",
  },
};

/** The same about a private channel where someone turned it on. */
export const sentHere = (kind: AIKind, service: string) =>
  `When someone there then asks for ${words[kind].one}, that channel's text goes to ${service}. ${words[kind].gets}`;

/** Keeps what the page says about a kind of help up to date, also when someone else changes it. */
export function useChosen(api: AI, kind: AIKind, live: Live) {
  const [result, , reload] = useAnswer<ChosenAnswer>(
    api.kinds[kind].chosen,
    isProblem,
  );
  useEffect(
    () =>
      live.subscribe((news) => {
        if (news.kind === "ai" || news.kind === "reload") reload();
      }),
    [live, reload],
  );
  return [result, reload] as const;
}

/** Says whether messages leave this server, and to whom. Everyone may know, because it's their text. */
export function WhatIsSent({ api, live }: { api: AI; live: Live }) {
  const [summaries] = useChosen(api, "summaries", live);
  const [drafts] = useChosen(api, "drafts", live);
  if (!summaries || !drafts) return null;
  if (summaries.ok && !summaries.use && drafts.ok && !drafts.use)
    return <p>AI help is off, so no messages are sent to an AI service.</p>;
  return (
    <>
      <Sent kind="summaries" result={summaries} />
      <Sent kind="drafts" result={drafts} />
    </>
  );
}

export function Sent(props: { kind: AIKind; result: ChosenAnswer }) {
  const { kind, result } = props;
  const { help, when } = words[kind];
  if (!result.ok)
    return (
      <p>
        We can't tell right now whether messages are sent to an AI service for{" "}
        {help}.
      </p>
    );
  if (!result.use)
    return <p>AI {help} are off, so no messages are sent for them.</p>;
  return (
    <p className="ai-sent">
      AI {help} are on. {when} {result.use.service} (model {result.use.model}).
    </p>
  );
}

/** "from" is the model that is used now. Without one, this kind of help is off. */
type Offer = { service: AIService; models: AIModel[]; from?: string };

/** Where owners turn a kind of help on and off. "services" are those whose key the server can use. */
export function KindSection(props: {
  kind: AIKind;
  api: AI;
  live: Live;
  services: AIService[];
}) {
  const { api, kind, services } = props;
  const { heading: title, help } = words[kind];
  const [result, reload] = useChosen(api, kind, props.live);
  const heading = useRef<HTMLHeadingElement>(null);
  const { limit, limitProblem } = useLimit(api, props.live);
  const [offer, setOffer] = useState<Offer>();
  const [message, setMessage] = useState("");
  const use = result?.ok ? result.use : undefined;
  const off = result?.ok === true && !use;

  const used = services.find(({ id }) => id === use?.serviceId);

  // The form names one company. If that service changes or goes, a click must not count for
  // another one. It also closes when another owner was faster.
  const now = services.find(({ id }) => id === offer?.service.id);
  const asBefore = offer?.from
    ? use?.model === offer.from && used?.id === offer.service.id
    : off;
  if (offer && (!asBefore || !now || !isSame(now, offer.service)))
    setOffer(undefined);

  const show = (chosen: Offer) => {
    setMessage("");
    setOffer(chosen);
  };

  /** Closes what had the focus, and puts the focus on the heading unless it is elsewhere by now. */
  function close(words: string) {
    flushSync(() => {
      setOffer(undefined);
      setMessage(words);
    });
    if (document.activeElement === document.body) heading.current?.focus();
    reload();
  }

  if (!result) return null;
  return (
    <section className="ai-group" aria-labelledby={`ai-${kind}`}>
      <h2 id={`ai-${kind}`} ref={heading} tabIndex={-1}>
        {title}
      </h2>
      <Sent kind={kind} result={result} />
      {use && (
        <>
          <p className="w-quiet w-small">{whatTurnsOff(kind, used)}</p>
          {!offer && (
            <Buttons>
              {used && (
                <Choose
                  key={used.keyAddedAt} // what the old key's service said is gone with it
                  service={used}
                  api={api}
                  onModels={(models) =>
                    show({ service: used, models, from: use.model })
                  }
                >
                  Change model for {help}
                </Choose>
              )}
              <SendButton
                send={api.kinds[kind].turnOff}
                onDone={() =>
                  close(
                    `You turned off ${help}. A message in #general tells everyone.`,
                  )
                }
              >
                Turn off {help}
              </SendButton>
            </Buttons>
          )}
        </>
      )}
      {off && !offer && services.length > 0 && (
        <Buttons>
          {services.map((service) => (
            <Choose
              key={`${service.id} ${service.keyAddedAt}`} // as above
              service={service}
              api={api}
              onModels={(models) => show({ service, models })}
            >
              Set up {help} with {service.name}
            </Choose>
          ))}
        </Buttons>
      )}
      {off && !offer && services.length === 0 && (
        <p>To turn them on, connect a service first.</p>
      )}
      {offer && (
        <Card soft>
          {limitProblem}
          <KindForm
            {...offer}
            kind={kind}
            limit={limit}
            send={(model) => api.kinds[kind].turnOn(offer.service.id, model)}
            onCancel={() => close("")}
            onDone={(model) =>
              close(
                offer.from
                  ? `${title} now use ${model}.`
                  : `You turned on ${help} with ${offer.service.name}. A message in #general tells everyone.`,
              )
            }
          />
        </Card>
      )}
      <p className="w-quiet w-small" aria-live="polite">
        {message}
      </p>
    </section>
  );
}

/** Whether a yes to one is a yes to the other. A new address can be another company. */
export const isSame = (one: AIService, other: AIService) =>
  one.name === other.name && one.keyAddedAt === other.keyAddedAt;

export function whatTurnsOff(kind: AIKind, service: AIService | undefined) {
  const address =
    service?.company === "compatible" ? " or gets a new address" : "";
  return `${words[kind].heading} turn off by themselves if this service is removed${address}. A new key keeps them on.`;
}

/** Asks the service for its models, because every kind of help needs one. */
function Choose(props: {
  service: AIService;
  api: AI;
  children: ReactNode;
  onModels: (models: AIModel[]) => void;
}) {
  const { id, name } = props.service;
  const [asking, setAsking] = useState(false);

  async function load() {
    setAsking(true);
    const answer = await props.api.models(id);
    setAsking(false);
    if (!answer.ok || answer.models.length > 0) return answer;
    const message =
      answer.service.lastTest?.message || `${name} listed no models.`;
    return { ok: false as const, message };
  }

  return (
    <SendButton send={load} onDone={({ models }) => props.onModels(models)}>
      {asking ? `Asking ${name}…` : props.children}
    </SendButton>
  );
}

/** Says what turning a kind of help on means, before the button that does it. Or changes its model. */
export function KindForm(
  props: Offer & {
    kind: AIKind;
    limit?: number; // for all AI help in a month. Missing until the page knows it
    send: (model: string) => ReturnType<AI["kinds"][AIKind]["turnOn"]>;
    onCancel: () => void;
    onDone: (model: string) => void;
  },
) {
  const { from } = props;
  const { name, lastTest } = props.service;
  const { help, one, what, gets } = words[props.kind];
  const models = byPrice(props.models).filter(({ price }) => price);
  const [chosen, setChosen] = useState(
    () => from ?? firstChoice(models, lastTest),
  );
  const model = models.find((one) => one.name === chosen) ?? models[0];
  const menu = useRef<HTMLSelectElement>(null);
  const cancel = useRef<HTMLButtonElement>(null);
  useEffect(() => (menu.current ?? cancel.current)?.focus(), []); // the button that led here is gone
  const buttons = (turnOn?: ReactNode) => (
    <Buttons>
      {turnOn}
      <Button ref={cancel} onClick={props.onCancel}>
        {from ? "Keep old model" : `Keep ${help} off`}
      </Button>
    </Buttons>
  );
  if (!model?.price)
    return (
      <div className="ai-form">
        <Note kind="problem">
          We know no price for the models of {name}, so {help} can't count
          toward your limit. Press “Test {name}” above and enter a price first.
        </Note>
        {buttons()}
      </div>
    );
  const { input, output } = model.price;
  return (
    <div className="ai-form">
      <h3>
        {from
          ? `Change the model for ${help}`
          : `Turn on ${help} with ${name}?`}
      </h3>
      {!from && (
        <ul>
          <li>
            Everyone in this workspace can then send {what} from a public
            channel to {name}. {gets}
          </li>
          <li>
            Nothing is sent until someone asks for {one}. Direct messages are
            never sent. Private channels are left out, unless an owner allows
            them and someone in the channel turns AI help on there.
          </li>
          <li>
            Each {one.slice(2)} costs money at {name} and counts toward the
            monthly limit
            {props.limit !== undefined &&
              `. AI help stops at an estimated ${dollars(props.limit)} a month, and you can change that under “Use of AI help”`}
            .
          </li>
          <li>A message in #general tells everyone that you turned it on.</li>
        </ul>
      )}
      <ChoiceField
        ref={menu}
        label={`Model for ${help}`}
        value={model.name}
        onChange={(event) => setChosen(event.target.value)}
        hint={`The cheapest is first, with the prices of a million tokens: sent, and in the answer. If one is missing, press “Test ${name}” above and enter its price.`}
      >
        {models.map((one) => (
          <option key={one.name} value={one.name}>
            {one.price &&
              `${one.name}: $${priceText(one.price.input)}, $${priceText(one.price.output)}`}
          </option>
        ))}
      </ChoiceField>
      <p className="w-small">
        For a million tokens, {model.name} costs ${priceText(input)} for what is
        sent and ${priceText(output)} for the answer.
      </p>
      {lastTest?.works === false && lastTest.model === model.name && (
        <Note kind="problem">
          {model.name} failed the last time. Choose another model, or test it
          again above first.
        </Note>
      )}
      {buttons(
        <SendButton
          kind="main"
          send={() => props.send(model.name)}
          onDone={() => props.onDone(model.name)}
        >
          {from ? "Save model" : `Turn on ${help}`}
        </SendButton>,
      )}
    </div>
  );
}
