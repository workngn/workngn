import { Link } from "react-router";
import { DeletedWorkspaces } from "./DeletedWorkspaces";
import { Scene } from "./design";
import { isLocal } from "./invitations";
import { NameForm } from "./NameForm";
import { unreachable } from "./replies";
import type { Account } from "./session";
import { WorkspaceTitle } from "./WorkspaceTitle";
import type { Workspace, Workspaces } from "./workspaces";

type HomeProps = {
  account: Account;
  workspaces: Workspace[];
  api: Workspaces;
  onCreated: (workspace: Workspace) => void;
  onRestored: (workspace: Workspace) => void;
};

export function Home(props: HomeProps) {
  const { account, workspaces, api, onCreated, onRestored } = props;
  return (
    <>
      <title>Home – Workngn</title>
      <h1>Welcome, {account.name}</h1>
      {/* Someone with a workspace came for it, so only a low strip stands above it. */}
      <Scene
        name={workspaces.length > 0 ? "desk-by-window-strip" : "desk-by-window"}
        size="wide"
        wideOnly
      />
      {workspaces.length > 0 ? (
        <>
          <h2>Your workspaces</h2>
          <ul className="workspaces">
            {workspaces.map((workspace) => (
              <li key={workspace.id}>
                <Link to={`/w/${workspace.id}`}>{workspace.name}</Link>
              </li>
            ))}
          </ul>
        </>
      ) : (
        <>
          <p>
            Write messages in channels and track work in tickets. Agents can
            write code for those tickets{" "}
            {isLocal()
              ? "on a Mac, but not yet on one where Workngn was set up with “Use it on this computer”."
              : "on a Mac you connect."}
          </p>
          {!isLocal() && (
            <p>
              Does your team already have a workspace here? Ask one of its
              owners for an invite link.
            </p>
          )}
        </>
      )}
      <DeletedWorkspaces api={api} onRestored={onRestored} />
      <NameForm
        title="Create a workspace"
        button="Create workspace"
        send={async (name) => {
          const result = await api.create(name);
          if (!result.ok && result.message === unreachable)
            return {
              ok: false as const,
              message:
                "No reply from the server. The workspace may already exist. Reload Home and check before creating it again.",
            };
          return result;
        }}
        onDone={(result) => onCreated(result.workspace)}
      />
    </>
  );
}

export function NotFound() {
  return (
    <>
      <WorkspaceTitle>Page not found</WorkspaceTitle>
      <h1>This page doesn't exist</h1>
      <p>
        The address may be mistyped. <Link to="/">Go to Home</Link>
      </p>
    </>
  );
}
