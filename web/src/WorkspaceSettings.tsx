import { Link, useNavigate } from "react-router";
import { DeleteWorkspace } from "./DeleteWorkspace";
import { Card } from "./design";
import { ExportWorkspace } from "./ExportWorkspace";
import { OnlyHere } from "./InvitePeople";
import { NameForm } from "./NameForm";
import type { SettingsDrafts } from "./settingsDrafts";
import { useHealth } from "./useHealth";
import { WorkspaceTitle } from "./WorkspaceTitle";
import type { Workspace, Workspaces } from "./workspaces";

type Props = {
  rename: SettingsDrafts["rename"];
  /** Someone whose account only the app opens has none. */
  hasPassword: boolean;
  workspace: Workspace;
  api: Workspaces;
  onSaved: (workspace: Workspace) => void;
  /** Whether this person's pages are still open. */
  isHere: () => boolean;
  onStale: () => void;
};

/** What only owners can change. The server checks that too. */
export function WorkspaceSettings(props: Props) {
  const { workspace, api } = props;
  const navigate = useNavigate();
  return (
    <div className="stack">
      <WorkspaceTitle>Workspace settings</WorkspaceTitle>
      <h1>Workspace settings</h1>
      <Card>
        <section className="invite">
          <h2>Invite people</h2>
          {!props.hasPassword ? (
            <OnlyHere />
          ) : (
            <p>
              Create and cancel invite links on the page{" "}
              <Link to={`/w/${workspace.id}/members`}>Members</Link>.
            </p>
          )}
        </section>
      </Card>
      <Card>
        <section className="invite">
          <h2>Connected tools</h2>
          <p>
            Connect other software that agents can use, and choose what they may
            do with it, on the page{" "}
            <Link to={`/w/${workspace.id}/tools`}>Connected tools</Link>.
          </p>
          <p>
            Taking over from someone? Check which accounts the tools and{" "}
            <Link to={`/w/${workspace.id}/ai`}>AI help</Link> use. Replace
            personal sign-ins and keys before they expire.
          </p>
        </section>
      </Card>
      <Card>
        <NameForm
          title="Rename this workspace"
          button="Rename workspace"
          draft={props.rename}
          hint="Everyone in this workspace sees the new name."
          startName={workspace.name}
          savedMessage="Workspace renamed."
          send={(name, from) => api.rename(workspace.id, name, from)}
          onDone={(result) => props.onSaved(result.workspace)}
        />
      </Card>
      <Card>
        <ExportWorkspace workspaceId={workspace.id} />
      </Card>
      <Card>
        <DeleteWorkspace
          hasPassword={props.hasPassword}
          workspace={workspace}
          api={api}
          onDeleted={() => {
            // The answer can come so late that this is someone else's page.
            if (!props.isHere()) return;
            navigate("/");
            props.onStale();
          }}
        />
      </Card>
      <Version />
    </div>
  );
}

/** The version of the server, which also delivers this page. */
function Version() {
  const health = useHealth();
  if (health?.kind !== "ok") return null;
  return <p className="w-quiet w-small">Workngn {health.version}</p>;
}
