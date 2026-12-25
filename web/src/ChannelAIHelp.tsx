import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { flushSync } from "react-dom";
import "./ChannelAIHelp.css";
import type { AI, AIKind, ChosenService, HereAnswer, KindHere } from "./ai";
import type { Channel } from "./channels";
import { Button, Buttons, Label, Question, SendButton } from "./design";
import type { Live } from "./live";
import { useAnswer } from "./useAnswer";

const isProblem = (result: { ok: boolean }) => !result.ok;
/** A public channel needs no switch of its own. */
const nothing = async (): Promise<HereAnswer> => ({
  ok: true,
  allowed: true,
  kinds: [],
});

/** What a private channel's own switch says, up to date also when someone else uses it. */
export function useChannelAIHelp(ai: AI, channel: Channel, live: Live) {
  const { id } = channel;
  const ask = useMemo(
    () => (channel.private ? () => ai.inChannel(id) : nothing),
    [ai, id, channel.private],
  );
  const [here, change, reload] = useAnswer<HereAnswer>(ask, isProblem);
  useEffect(
    () =>
      live.subscribe(({ kind }) => {
        // A channel's own switch is news about channels, because only its people may hear of it.
        if (kind === "ai" || kind === "channels" || kind === "reload") reload();
      }),
    [live, reload],
  );
  return { here, change, reload };
}
type ChannelAI = ReturnType<typeof useChannelAIHelp>;

type Help = { service: ChosenService | undefined; onStale: () => void };

/** The same help, without a service where a private channel hasn't turned this kind on. */
export function useHelpHere<T extends Help>(
  help: T,
  kind: AIKind,
  channel: Channel,
  { here, reload }: ChannelAI,
): T {
  const { service, onStale } = help;
  const both = useCallback(() => {
    onStale();
    reload();
  }, [onStale, reload]);
  const on = !channel.private || isOn(here, kind, service);
  return { ...help, service: on ? service : undefined, onStale: both };
}

/** Whether the people of a private channel said yes to this very service. */
export function isOn(
  here: HereAnswer | undefined,
  kind: AIKind,
  service: ChosenService | undefined,
): boolean {
  if (!here?.ok || !service) return false;
  return here.kinds.some(
    (one) =>
      one.on &&
      one.kind === kind &&
      one.serviceId === service.serviceId &&
      one.service === service.service,
  );
}

const what: Record<AIKind, { one: string; sent: string }> = {
  summaries: {
    one: "a summary",
    sent: "For a summary, the text of a thread or of new messages, and the names of their writers and of attached files go to",
  },
  drafts: {
    one: "a ticket draft",
    sent: "For a ticket draft, the text of a thread, the names of its writers and of attached files, and the names of the project's labels go to",
  },
};

/** Says who gets text from this channel, and when. */
export function markWords(on: KindHere[]): string {
  const companies = [...new Set(on.map(({ service }) => service))].join(" or ");
  const asked = on.map(({ kind }) => what[kind].one).join(" or ");
  return `Messages from this channel go to ${companies} when someone here asks for ${asked}.`;
}

/** The lasting mark at the top of a private channel. */
export function ChannelAIMark({ here }: { here: HereAnswer | undefined }) {
  const on = here?.ok ? here.kinds.filter((one) => one.on) : [];
  if (on.length === 0) return null;
  return (
    <p className="channel-ai-mark w-small">
      <Label>AI help is on</Label>
      <span>{markWords(on)}</span>
    </p>
  );
}

/** The switch in the settings of a private channel, for everyone in it. */
export function ChannelAISwitch(props: {
  channel: Channel;
  ai: AI;
  state: ChannelAI;
}) {
  const { channel, ai, state } = props;
  const { here, change, reload } = state;
  const heading = useRef<HTMLHeadingElement>(null);
  const [message, setMessage] = useState("");
  if (!channel.private || !channel.joined || !here?.ok) return null;
  const { kinds, allowed } = here;
  if (kinds.length === 0) return null; // the workspace has no AI help
  const on = kinds.filter((one) => one.on);
  const missing = kinds.filter((one) => !one.on);

  /** The button that had the focus is gone. */
  function done(isOnNow: boolean, words: string) {
    flushSync(() => {
      change((old) =>
        old?.ok
          ? { ...old, kinds: old.kinds.map((one) => ({ ...one, on: isOnNow })) }
          : old,
      );
      setMessage(words);
    });
    if (document.activeElement === document.body) heading.current?.focus();
    reload();
  }

  return (
    <section className="channel-ai" aria-labelledby="channel-ai">
      <h2 id="channel-ai" ref={heading} tabIndex={-1}>
        AI help
      </h2>
      <p>
        {on.length > 0
          ? markWords(on)
          : allowed
            ? "AI help is off in this private channel, so nothing from it is sent to an AI service."
            : "AI help is off in private channels. An owner of the workspace can allow it."}
      </p>
      {missing.length > 0 && allowed && !channel.archived && (
        <TurnOn
          // The question names companies. If one changes, a click must not count for another.
          key={JSON.stringify(kinds)}
          channel={channel}
          kinds={kinds}
          again={on.length > 0}
          send={() => ai.turnOnIn(channel.id, kinds)}
          onDone={() =>
            done(true, "You turned on AI help. A message here tells everyone.")
          }
        />
      )}
      {on.length > 0 && (
        <Buttons>
          <SendButton
            send={() => ai.turnOffIn(channel.id)}
            onDone={() => done(false, "You turned off AI help.")}
          >
            Turn off AI help
          </SendButton>
        </Buttons>
      )}
      <p className="w-quiet w-small" role="status">
        {message}
      </p>
    </section>
  );
}

function TurnOn(props: {
  channel: Channel;
  kinds: KindHere[];
  /** Some help is on already, and an owner added another kind. */
  again: boolean;
  send: () => Promise<{ ok: true } | { ok: false; message: string }>;
  onDone: () => void;
}) {
  const { channel, kinds } = props;
  const [asking, setAsking] = useState(false);
  const opener = useRef<HTMLButtonElement>(null);
  const missing = kinds.filter((one) => !one.on);
  const name = props.again
    ? missing.map(({ kind }) => names[kind]).join(" and ")
    : "AI help";
  if (!asking)
    return (
      <Buttons>
        <Button ref={opener} onClick={() => setAsking(true)}>
          Turn on {name}
        </Button>
      </Buttons>
    );
  return (
    <Question
      text={`Turn on ${name} in #${channel.name}?`}
      detail={
        <ul>
          {missing.map(({ kind, service }) => (
            <li key={kind}>
              {what[kind].sent} {service}.
            </li>
          ))}
          <li>
            Everyone in this channel can then ask, also about earlier messages.
            Nothing is sent until someone does.
          </li>
          <li>
            A message here tells everyone that you turned it on, and a mark
            stays at the top. Everyone here can turn it off.
          </li>
        </ul>
      }
      keep={`Keep ${name} off`}
      onKeep={() => {
        flushSync(() => setAsking(false));
        opener.current?.focus();
      }}
    >
      <SendButton kind="main" send={props.send} onDone={props.onDone}>
        Turn on {name}
      </SendButton>
    </Question>
  );
}

const names: Record<AIKind, string> = {
  summaries: "summaries",
  drafts: "ticket drafts",
};
