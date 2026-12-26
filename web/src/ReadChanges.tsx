import { Link, useLocation } from "react-router";
import { runAnchor } from "./runWords";
import type { Run } from "./tickets";

/** The way to the page with the changed lines of a run, see ChangesPage. "address" is the ticket's. */
export function ReadChanges({ run, address }: { run: Run; address: string }) {
  const { state, hash } = useLocation();
  if (!run.work?.saved || run.work.files === 0) return null;
  // Keep the inbox one Back away as we move through results.
  const fromInbox = !!state?.inboxOrder && hash === `#${runAnchor(run.number)}`;
  return (
    <p className="w-run-changes">
      <Link
        className="w-button"
        to={`${address}/changes/${run.number}`}
        replace={fromInbox}
        state={fromInbox ? { inboxOrder: state.inboxOrder } : undefined}
      >
        Read the changes
      </Link>
    </p>
  );
}
