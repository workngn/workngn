import { useEffect, useMemo, useRef } from "react";
import { useNavigate } from "react-router";
import type { Channel } from "./channels";
import { icon, insideApp, showInApp } from "./desktopApp";
import type { Conversation } from "./direct";
import { createHeld } from "./heldNotices";
import { createInbox, type InboxItem, readInbox } from "./inbox";
import type { Live } from "./live";
import { canShow, claim, isWanted, readChoice, showNotice } from "./notices";
import {
  createTeller,
  isAt,
  manyNotice,
  type Notice,
  noticeFor,
  workspaceNotice,
} from "./teller";
import { isWatched } from "./useReading";

type Props = {
  base: string; // the workspace's address, such as "/w/123"
  workspaceId: string;
  workspaceName?: string;
  accountId: string;
  channels: Channel[];
  conversations: Conversation[];
  live: Live;
  onSessionEnded: () => void;
};

const pause = 1000; // milliseconds. The tab where the person looks goes first

/** Shows system notifications as long as a page of this workspace is open. */
export function useNotices(props: Props) {
  const { base, workspaceId, accountId, live, onSessionEnded } = props;
  const navigate = useNavigate();
  const latest = useRef({ ...props, navigate });
  useEffect(() => {
    latest.current = { ...props, navigate };
  });
  const inbox = useMemo(
    () =>
      createInbox(
        window.location.origin,
        workspaceId,
        accountId,
        onSessionEnded,
      ),
    [workspaceId, accountId, onSessionEnded],
  );
  useEffect(() => {
    let choice: ReturnType<typeof readChoice>;
    let isHere = true;
    const both = {
      list: inbox.list,
      isWanted: () => canShow() && isWanted(choice, Date.now()),
      isLookedAt: (item: InboxItem) =>
        isWatched() && isAt(window.location.pathname, base, item),
      manyNotice: (count: number) => manyNotice(count, base),
    };
    const named = (notice: Notice) =>
      workspaceNotice(notice, latest.current.workspaceName, !!choice?.hideText);
    const held = createHeld({
      ...both,
      isWanted: () => choice && both.isWanted(),
      show: (notice) => showInApp(named(notice)),
    });
    const teller = createTeller({
      ...both,
      isDirect: ({ channelId }) =>
        latest.current.conversations.some(({ id }) => id === channelId),
      noticeFor: (item) => {
        const { channels, conversations } = latest.current;
        return noticeFor(item, base, channels, conversations);
      },
      claim: (ids) => claim({ accountId, workspaceId }, ids, () => isHere),
      show(notice, ids) {
        if (!insideApp())
          return showNotice(named(notice), (page) =>
            latest.current.navigate(page),
          );
        held.show(notice, ids);
        return () => {}; // the app removes them only all together, see "icon" in desktopApp.ts
      },
      wait: () => new Promise((resolve) => setTimeout(resolve, pause)),
    });
    const unsubscribe = live.subscribe((news) => {
      if (news.kind === "stale") choice = undefined;
      if (news.kind !== "state") return;
      choice = readChoice(news.state) ?? choice;
      const state = readInbox(news.state);
      if (!state) return;
      icon.show(state.open);
      teller.changed(state.mark, choice?.pausedUntil);
    });
    return () => {
      isHere = false;
      unsubscribe();
      teller.stop();
      held.stop();
      icon.end();
    };
  }, [inbox, base, live, accountId, workspaceId]);

  // Notifications of a channel that the person lost must not stay on the screen.
  const { channels } = props;
  const known = useRef<Channel[]>([]);
  useEffect(() => {
    if (channels.length === 0) return; // they aren't there yet
    const isThere = new Set(channels.map(({ id }) => id));
    if (known.current.some(({ id }) => !isThere.has(id))) icon.clear();
    known.current = channels;
  }, [channels]);
}
