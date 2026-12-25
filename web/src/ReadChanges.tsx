import { Link } from "react-router";
import type { Run } from "./tickets";

/** The way to the page with the changed lines of a run, see ChangesPage. "address" is the ticket's. */
export function ReadChanges({ run, address }: { run: Run; address: string }) {
  if (!run.work?.saved || run.work.files === 0) return null;
  return (
    <p className="w-run-changes">
      <Link className="w-button" to={`${address}/changes/${run.number}`}>
        Read the changes
      </Link>
    </p>
  );
}
