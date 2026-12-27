import { useRef } from "react";
import { nameInList, SendButton } from "./design";
import { type Conversation, type Direct, freshState } from "./direct";
import type { Somebody } from "./people";
import type { Owner } from "./remembered";

export function personChat(
  {
    direct,
    base,
    accountId,
    workspaceId,
  }: Owner & { direct: Direct; base: string },
  jump: (to: string, state: object) => void,
) {
  return {
    start: (id: string) => direct.start([id]),
    open: ({ conversation }: { conversation: Conversation }) =>
      jump(
        `${base}/c/${conversation.id}`,
        freshState({ accountId, workspaceId }, conversation),
      ),
  };
}

export type PersonChat = ReturnType<typeof personChat>;

export function MessagePerson({
  person,
  chat,
}: {
  person: Somebody;
  chat: PersonChat;
}) {
  const button = useRef<HTMLButtonElement>(null);
  return (
    <SendButton
      buttonRef={button}
      kind="quiet"
      label={`Message ${nameInList(person.name)}`}
      send={() => chat.start(person.id)}
      onDone={(result) => {
        // A late reply mustn't take someone away from another page.
        if (button.current) chat.open(result);
      }}
    >
      Message
    </SendButton>
  );
}
