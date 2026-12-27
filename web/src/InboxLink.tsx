import { useMemo } from "react";
import { NeedsYouCount } from "./design";
import { createInbox } from "./inbox";
import type { Owner } from "./remembered";
import { SideLink } from "./SideLink";

type Who = Owner & { onSessionEnded: () => void };
export const useInbox = ({ workspaceId, accountId, onSessionEnded }: Who) =>
  useMemo(
    () =>
      createInbox(
        window.location.origin,
        workspaceId,
        accountId,
        onSessionEnded,
      ),
    [workspaceId, accountId, onSessionEnded],
  );

/** Leads to the inbox, with the number of open items. */
export function InboxLink(props: { base: string; open: number | undefined }) {
  return (
    <SideLink
      to={`${props.base}/inbox`}
      count={<NeedsYouCount count={props.open ?? 0} />}
    >
      Inbox
    </SideLink>
  );
}
