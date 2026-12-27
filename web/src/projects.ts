import { connect } from "./api/client";
import type { components } from "./api/schema.gen";
import type { Channel } from "./channels";
import { failure, hasTexts, isProblem, limit } from "./replies";

export type Project = components["schemas"]["Project"];
type NewProject = components["schemas"]["NewProject"];
type ProjectChanges = components["schemas"]["ProjectChanges"];
type Failure = { ok: false; message: string };
export type ProjectList = { ok: true; projects: Project[] } | Failure;
export type ProjectResult = { ok: true; project: Project } | Failure;
export type Projects = ReturnType<typeof createProjects>;

const all = "/api/v1/workspaces/{workspaceId}/projects";

/** Everything the page can ask about the projects of one workspace. Nothing here throws. */
export function createProjects(
  baseUrl: string,
  workspaceId: string,
  accountId: string,
  onSignedOut: () => void,
  fetchFn: typeof fetch = fetch,
) {
  const client = connect(baseUrl, accountId, onSignedOut, fetchFn);

  const tries = new Map<string, NewProject[]>(); // to create a project, by its ID

  /** Changes only the fields that are given. */
  const change = (
    projectId: string,
    changes: ProjectChanges,
    onPrefixTaken?: () => void,
  ) =>
    projectFrom(
      client.PATCH(`${all}/{projectId}`, {
        params: { path: { workspaceId, projectId } },
        body: changes,
        ...limit(),
      }),
      onPrefixTaken,
    );

  return {
    async list(): Promise<ProjectList> {
      try {
        const { data, error } = await client.GET(all, {
          params: { path: { workspaceId } },
          ...limit(),
        });
        const projects: unknown = data?.projects;
        if (Array.isArray(projects) && projects.every(isProject)) {
          return { ok: true, projects: sorted(projects) };
        }
        return failure(error);
      } catch {
        return failure();
      }
    },
    /** Creates a project. Trying again with the same ID never creates a second one. */
    async create(
      project: NewProject,
      onPrefixTaken?: () => void,
    ): Promise<ProjectResult> {
      const result = await projectFrom(
        client.POST(all, {
          params: { path: { workspaceId } },
          body: project,
          ...limit(),
        }),
        onPrefixTaken,
      );
      const earlier = tries.get(project.id) ?? [];
      tries.set(project.id, [...earlier, project]);
      if (!result.ok) return result;
      const saved = result.project;
      const isSaved = ({ name, prefix }: NewProject) =>
        saved.name === name.trim() &&
        saved.prefix === prefix.trim().toUpperCase();
      // It may be the project from an earlier try, before the person typed something else. If it's
      // none of the tries, someone else has changed it since, and that stays.
      if (isSaved(project) || !earlier.some(isSaved)) return result;
      const { name, prefix } = project;
      const from = { nameFrom: saved.name, prefixFrom: saved.prefix };
      return change(saved.id, { name, prefix, ...from }, onPrefixTaken);
    },
    change,
  };
}

/** Adds a project to a list, or replaces its older version. */
export function putProject(list: Project[], project: Project): Project[] {
  return sorted(
    list.filter((other) => other.id !== project.id).concat(project),
  );
}

function sorted(list: Project[]): Project[] {
  return list.toSorted(
    (a, b) => a.name.localeCompare(b.name) || a.prefix.localeCompare(b.prefix),
  );
}

async function projectFrom(
  request: Promise<{ data?: unknown; error?: unknown }>,
  onPrefixTaken?: () => void,
): Promise<ProjectResult> {
  try {
    const { data, error } = await request;
    if (isProblem(error) && error.code === "prefix_taken") onPrefixTaken?.();
    return isProject(data) ? { ok: true, project: data } : failure(error);
  } catch {
    return failure();
  }
}

function isProject(value: unknown): value is Project {
  return hasTexts(value, ["id", "name", "prefix", "homeChannelId"]);
}

/** The project's home, unless the list of channels is a moment behind. */
export function homeOf(project: Project, channels: Channel[]) {
  return channels.find((channel) => channel.id === project.homeChannelId);
}
