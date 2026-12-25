import { useRef, useState } from "react";
import type { Channel, ChannelResult, Notify } from "./channels";
import { ChoiceField } from "./design";

const choices: Record<Notify, { name: string; hint: string }> = {
  all: {
    name: "All messages",
    hint: "Every message reaches your inbox. Your computer only notifies you when someone mentions you.",
  },
  mentions: {
    name: "Mentions only",
    hint: "Your inbox gets messages that mention you or @channel, and replies in threads you follow.",
  },
  muted: {
    name: "Muted",
    hint: "The menu doesn't mark new messages, and @channel doesn't reach you. Your inbox still gets messages that mention you by name, and replies in threads you follow.",
  },
};

/** What the person wants to hear about from a channel. It is saved as soon as they choose. */
export function ChannelNotify(props: {
  channel: Channel;
  send: (notify: Notify) => Promise<ChannelResult>;
  onSaved: (channel: Channel) => void;
}) {
  const [wanted, setWanted] = useState<Notify>(); // while it's on its way
  const [message, setMessage] = useState("");
  const [problem, setProblem] = useState("");
  const latest = useRef<Notify>(undefined);
  const before = useRef<Promise<void>>(Promise.resolve());
  const chosen = wanted ?? props.channel.notify;

  function choose(notify: Notify) {
    latest.current = notify;
    setWanted(notify);
    setMessage("");
    setProblem("");
    // One after the other, so that the last choice wins on the server too.
    before.current = before.current.then(async () => {
      if (latest.current !== notify) return;
      const result = await props.send(notify);
      if (result.ok) props.onSaved(result.channel);
      if (latest.current !== notify) return;
      setWanted(undefined);
      if (result.ok) setMessage("Saved.");
      else setProblem(result.message);
    });
  }

  return (
    <div className="channel-notify">
      <ChoiceField
        label="Notifications"
        hint={`${choices[chosen].hint} Only you see this choice.`}
        problem={problem}
        value={chosen}
        onChange={(event) => choose(event.target.value as Notify)}
      >
        {Object.entries(choices).map(([value, { name }]) => (
          <option key={value} value={value}>
            {name}
          </option>
        ))}
      </ChoiceField>
      <p className="quiet" role="status">
        {message}
      </p>
    </div>
  );
}
