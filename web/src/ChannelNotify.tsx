import type { Channel, ChannelResult, Notify } from "./channels";
import { ChoiceField } from "./design";
import { useSaveChoice } from "./SaveFeedback";

const choices: Record<Notify, { name: string; hint: string }> = {
  all: {
    name: "All messages",
    hint: "Every message in the channel reaches your inbox, and replies in threads you follow. Your computer only notifies you when someone mentions you.",
  },
  mentions: {
    name: "Mentions only",
    hint: "Your inbox gets messages that mention you or @channel, and replies in threads you follow.",
  },
  muted: {
    name: "Muted",
    hint: "The menu doesn't mark new messages, and @channel doesn't reach you. Your inbox still gets replies in threads you follow, and messages that mention you by name. Those also notify you.",
  },
};

/** What the person wants to hear about from a channel. It is saved as soon as they choose. */
export function ChannelNotify(props: {
  channel: Channel;
  send: (notify: Notify) => Promise<ChannelResult>;
  onSaved: (channel: Channel) => void;
}) {
  const { pending, choose, problem, status } = useSaveChoice(
    async (notify: Notify) => {
      const result = await props.send(notify);
      if (result.ok) props.onSaved(result.channel);
      return result;
    },
  );
  const chosen = pending ?? props.channel.notify;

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
      {status}
    </div>
  );
}
