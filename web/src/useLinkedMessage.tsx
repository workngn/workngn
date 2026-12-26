import { useContext, useEffect, useRef, useState } from "react";
import { useLocation } from "react-router";
import { Note } from "./design";
import { focusOn } from "./focus";
import { isAt, messageParameter } from "./links";
import type { Messages } from "./messages";
import { LinksContext } from "./PlaceLink";
import type { GoTo } from "./useGoTo";

type Options = {
  channelId: string;
  threadId: string | undefined;
  api: Messages;
  /** Shows a message of the channel. */
  onChannel: (goTo: GoTo) => void;
};
type State = { opened: string; goTo?: GoTo; says?: string };

/**
 * Follows an address that somebody copied from a message. It asks first where the message is, because
 * looking for one that isn't there would load the whole channel.
 */
export function useLinkedMessage(options: Options) {
  const { channelId, threadId, api, onChannel } = options;
  const links = useContext(LinksContext)?.links;
  const { key, search } = useLocation();
  const wanted = new URLSearchParams(search).get(messageParameter);
  const [state, setState] = useState<State>();
  // Coming back from a thread leads to the same address, and must not jump there again.
  const seen = useRef(new Set<string>());
  // biome-ignore lint/correctness/useExhaustiveDependencies: once for each address that is opened
  useEffect(() => {
    if (!wanted || !links || seen.current.has(key)) return;
    seen.current.add(key);
    const messageId = wanted;
    const show = () => {
      if (threadId) setState({ opened: key, goTo: { messageId } });
      else onChannel({ messageId });
    };
    const say = (says: string) => setState({ opened: key, says });
    async function look(from: NonNullable<typeof links>) {
      const result = await from.find(messageId);
      if (!result.ok) return show(); // the channel can still have it
      const { message } = result;
      if (!message || !isAt(message, { channelId, threadId }))
        return say("This message doesn't exist, or it was deleted.");
      if (!message.deleted) return show();
      // A deleted message keeps its place only as long as it has replies.
      const stays =
        !message.threadId && (await api.thread(channelId, messageId)).ok;
      return stays ? show() : say("Message deleted");
    }
    look(links);
  }, [key]);
  const now = state?.opened === key ? state : undefined;
  return {
    /** The reply to show in the open thread. */
    reply: now?.goTo,
    /** Says why there is nothing to show. It stands above the box to write in. */
    note: now?.says && (
      <div key={key} className="linked-note" ref={focusOn}>
        <Note>{now.says}</Note>
      </div>
    ),
  };
}
