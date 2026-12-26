import { useEffect, useState } from "react";
import { isPaused, type NoticeChoice } from "./notices";
import { SideLink } from "./SideLink";
import { useReturn } from "./useReturn";

/** Whether notifications are paused now. It changes by itself when the pause ends. */
export function usePaused(choice: NoticeChoice) {
  const [, setNow] = useState(Date.now);
  useReturn(() => setNow(Date.now()));
  useEffect(() => {
    if (!choice.pausedUntil) return;
    const left = Date.parse(choice.pausedUntil) - Date.now();
    if (left <= 0) return;
    const timer = setTimeout(() => setNow(Date.now()), left + 100);
    return () => clearTimeout(timer);
  }, [choice.pausedUntil]);
  return !choice.off && isPaused(choice, Date.now());
}

/** Stands in the menu for as long as the pause lasts. */
export function PauseLink(props: { base: string; choice: NoticeChoice }) {
  return usePaused(props.choice) ? (
    <SideLink to={`${props.base}/notifications`}>Notifications paused</SideLink>
  ) : null;
}
