import { useCallback, useEffect, useMemo } from "react";
import type { Live } from "./live";
import {
  createProjects,
  type Project,
  type ProjectList,
  putProject,
} from "./projects";
import { useAnswer } from "./useAnswer";

const isProblem = (result: ProjectList) => !result.ok;

/** Keeps the workspace's projects up to date. */
export function useProjects(
  workspaceId: string,
  accountId: string,
  live: Live,
  onSessionEnded: () => void,
) {
  const api = useMemo(
    () =>
      createProjects(
        window.location.origin,
        workspaceId,
        accountId,
        onSessionEnded,
      ),
    [workspaceId, accountId, onSessionEnded],
  );
  const [result, setResult, reload] = useAnswer<ProjectList>(
    api.list,
    isProblem,
  );
  useEffect(
    () =>
      live.subscribe((news) => {
        // The channels decide which projects this person can see.
        if (["projects", "channels", "reload"].includes(news.kind)) reload();
      }),
    [live, reload],
  );
  const save = useCallback(
    (project: Project) => {
      setResult((old) => ({
        ok: true,
        projects: putProject(old?.ok ? old.projects : [], project),
      }));
      // The answer may be late, and someone else changed the project in the meantime.
      reload();
    },
    [setResult, reload],
  );
  return { api, result, save, reload };
}
