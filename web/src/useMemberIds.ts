import { useEffect, useMemo, useState } from "react";
import type { Live } from "./live";
import { createMembers, type Members } from "./members";
import type { Workspace } from "./workspaces";

/** An archive or disconnect alone doesn't mean the owner left. */
export function useMemberIds(
  page: {
    workspace: Workspace;
    accountId: string;
    onSessionEnded: () => void;
    live: Live;
  },
  needed: boolean,
) {
  const { workspace, accountId, onSessionEnded, live } = page;
  const api = useMemo(
    () =>
      createMembers(
        window.location.origin,
        workspace.id,
        accountId,
        onSessionEnded,
      ),
    [workspace.id, accountId, onSessionEnded],
  );
  return useWorkspaceIds(api, live, needed);
}

// A private channel's assignee list cannot tell us who left the workspace.
export function useWorkspaceIds(api: Members, live: Live, needed: boolean) {
  const [ids, setIds] = useState<Set<string>>();
  useEffect(() => {
    if (!needed) {
      setIds(undefined);
      return;
    }
    let latest = 0;
    async function load() {
      const request = ++latest;
      const result = await api.list();
      if (request === latest)
        setIds(
          result.ok ? new Set(result.members.map((one) => one.id)) : undefined,
        );
    }
    load();
    const stop = live.subscribe(({ kind }) => {
      if (kind === "members" || kind === "reload") load();
    });
    return () => {
      latest++;
      stop();
    };
  }, [api, live, needed]);
  return ids;
}
