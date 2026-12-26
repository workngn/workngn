import {
  useCallback,
  useEffect,
  useLayoutEffect,
  useMemo,
  useRef,
} from "react";
import { useLocation, useMatch, useNavigate } from "react-router";
import { focusOn, messageNeighbor } from "./focus";
import { rowId } from "./MessageRow";

/**
 * What is open beside the channel, a thread or its people, is part of the address, so it can be
 * shared. Closing it goes back if it was opened from the channel. So the back button of a phone
 * closes it too, and isn't in the way later.
 */
export function useAddress(channel: string) {
  const threadId = useMatch(`${channel}/t/:threadId`)?.params.threadId;
  const people = useMatch(`${channel}/people`) !== null;
  const isOpen = threadId !== undefined || people;
  const { key, state } = useLocation();
  const navigate = useNavigate();
  const fromChannel = state?.fromChannel === true;
  const closing = useRef(false); // going back takes a moment, and a second click can come first
  // biome-ignore lint/correctness/useExhaustiveDependencies: every new address starts afresh
  useEffect(() => {
    closing.current = false;
  }, [key]);
  const close = useCallback(() => {
    if (closing.current) return;
    closing.current = true;
    if (fromChannel) navigate(-1);
    else navigate(channel, { replace: true });
  }, [fromChannel, navigate, channel]);

  // Remember the exact link before the panel takes focus.
  const opener = useRef<HTMLAnchorElement>(null);
  const nearby = useRef<HTMLElement>(undefined);
  useLayoutEffect(() => {
    if (!threadId) return;
    const link = document.querySelector<HTMLAnchorElement>(".channel a:focus");
    opener.current =
      link?.pathname === `${channel}/t/${threadId}` ? link : null;
    const row = opener.current?.closest<HTMLElement>(".message");
    nearby.current = row ? messageNeighbor(row) : undefined;
  }, [channel, threadId]);

  // However it closes, focus returns to what opened it, unless the person is already elsewhere.
  const last = useRef({ threadId, people });
  useEffect(() => {
    const before = last.current;
    last.current = { threadId, people };
    if (threadId || people || document.activeElement !== document.body) return;
    if (before.people) document.getElementById("channel-people")?.focus();
    if (before.threadId) {
      if (opener.current?.isConnected) {
        opener.current.focus({ preventScroll: true });
        if (document.activeElement === opener.current) return;
      }
      focusOn(
        document.getElementById(rowId(before.threadId)) ??
          (nearby.current?.isConnected
            ? nearby.current
            : document.getElementById("channel-name")),
      );
    }
  }, [threadId, people]);

  // Where a search result is. The same object as long as the address is, so it asks only once.
  const wanted = state?.goTo;
  const goTo = useMemo(
    () => (typeof wanted === "string" ? { messageId: wanted } : undefined),
    [wanted],
  );

  const linkTo = (place: string) => ({
    to: `${channel}/${place}`,
    replace: isOpen,
    state: { fromChannel: !isOpen || fromChannel },
  });
  return { threadId, people, opened: key, goTo, linkTo, close };
}
