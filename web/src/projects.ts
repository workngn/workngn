import { connect } from "./api/client";
import type { components } from "./api/schema.gen";
import { failure, hasTexts, limit } from "./replies";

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

  /** Changes only the fields that are given. */
  const change = (projectId: string, changes: ProjectChanges) =>
    projectFrom(
      client.PATCH(`${all}/{projectId}`, {
        params: { path: { workspaceId, projectId } },
        body: changes,
        ...limit(),
      }),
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
    async create(project: NewProject): Promise<ProjectResult> {
      const result = await projectFrom(
        client.POST(all, {
          params: { path: { workspaceId } },
          body: project,
          ...limit(),
        }),
      );
      if (!result.ok) return result;
      // It may be the project from an earlier try, before the person typed something else.
      const { name, prefix } = project;
      return result.project.name === name.trim() &&
        result.project.prefix === prefix.trim().toUpperCase()
        ? result
        : change(result.project.id, { name, prefix });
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
): Promise<ProjectResult> {
  try {
    const { data, error } = await request;
    return isProject(data) ? { ok: true, project: data } : failure(error);
  } catch {
    return failure();
  }
}

function isProject(value: unknown): value is Project {
  return hasTexts(value, ["id", "name", "prefix", "homeChannelId"]);
}
