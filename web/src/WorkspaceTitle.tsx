import { createContext, useContext } from "react";
import { namedPlace } from "./menuFacts";
import { nameInList } from "./people";

/** The name of the open workspace, for someone who is in several. */
export const WorkspaceName = createContext<string | undefined>(undefined);

/** An empty inbox says nothing about the person's other workspaces. */
export function useNothingWaits() {
  const name = useContext(WorkspaceName);
  return `Nothing waits for you${name ? ` in ${nameInList(name)}` : ""}`;
}

/** Pages that don't already name their workspace. */
export function WorkspaceTitle({ children }: { children: string }) {
  const name = useContext(WorkspaceName);
  return <title>{`${namedPlace(children, name)} – Workngn`}</title>;
}
