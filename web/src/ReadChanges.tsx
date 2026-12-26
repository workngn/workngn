import { Link, useLocation, useParams } from "react-router";
import { runAnchor } from "./runWords";
import type { Run } from "./tickets";

/** Links from a result to its changes and agent. "address" is the ticket's. */
export function ReadChanges({ run, address }: { run: Run; address: string }) {
  const { state, hash } = useLocation();
  const { workspaceId } = useParams();
  const changes = run.work?.saved && run.work.files > 0;
  if (!changes && !run.takenAt) return null;
  const fromRun = {
    address: `${address}#${runAnchor(run.number)}`,
    number: run.number,
  };
  // Keep the inbox one Back away as we move through results.
  const fromInbox = !!state?.inboxOrder && hash === `#${runAnchor(run.number)}`;
  return (
    <p className="w-run-changes">
      {changes && (
        <Link
          className="w-button"
          to={`${address}/changes/${run.number}`}
          replace={fromInbox}
          state={fromInbox ? { inboxOrder: state.inboxOrder } : undefined}
        >
          Read the changes
        </Link>
      )}{" "}
      {run.takenAt && (
        <Link
          to={`/w/${workspaceId}/agents/${run.agent.id}`}
          state={{ fromRun }}
        >
          View agent
        </Link>
      )}
    </p>
  );
}
