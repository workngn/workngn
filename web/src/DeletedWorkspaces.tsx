import { useRef } from "react";
import { SendButton } from "./design";
import { useAnswer } from "./useAnswer";
import type { DeletedList, Workspace, Workspaces } from "./workspaces";

const isProblem = (result: DeletedList) => !result.ok;
const dayFormat = new Intl.DateTimeFormat(undefined, { dateStyle: "long" });

type Props = { api: Workspaces; onRestored: (workspace: Workspace) => void };

/** The workspaces that can still come back. Without any, it shows nothing, also while it doesn't know yet. */
export function DeletedWorkspaces({ api, onRestored }: Props) {
  const [result, , reload] = useAnswer<DeletedList>(api.listDeleted, isProblem);
  const here = useRef<HTMLElement>(null);
  if (!result?.ok || result.workspaces.length === 0) return null;
  return (
    <section ref={here} className="deleted-workspaces">
      <h2>Deleted workspaces</h2>
      <ul className="rows">
        {result.workspaces.map((one) => (
          <li key={one.id}>
            <div>
              <strong>{one.name}</strong>
              <p className="quiet">
                {one.deletedBy} deleted it.{" "}
                {one.mayRestore
                  ? "You can bring it back until "
                  : "An owner can bring it back until "}
                {dayFormat.format(new Date(one.until))}.
                {one.mayRestore &&
                  " Computers have to be connected again, and keys and secrets entered again."}
              </p>
            </div>
            {one.mayRestore && (
              <div className="actions">
                <SendButton
                  send={async () => {
                    const answer = await api.restore(one.id);
                    if (!answer.ok) reload(); // another owner may have been faster
                    return answer;
                  }}
                  onDone={(answer) => {
                    // Whoever went on meanwhile, or signed out, isn't pulled away.
                    if (here.current) onRestored(answer.workspace);
                  }}
                >
                  Bring back<span className="for-readers"> {one.name}</span>
                </SendButton>
              </div>
            )}
          </li>
        ))}
      </ul>
    </section>
  );
}
