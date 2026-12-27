import { connect } from "./api/client";
import type { components } from "./api/schema.gen";
import {
  done,
  failure,
  hasTexts,
  isProblem,
  limit,
  unreachable,
} from "./replies";

export type Workspace = components["schemas"]["Workspace"];
export type DeletedWorkspace = components["schemas"]["DeletedWorkspace"];
export type ExampleDecision =
  components["schemas"]["ExampleDecision"]["decision"];
type Failure = { ok: false; message: string };
export type ListResult = { ok: true; workspaces: Workspace[] } | Failure;
export type WorkspaceResult = { ok: true; workspace: Workspace } | Failure;
export type DeletedList =
  { ok: true; workspaces: DeletedWorkspace[] } | Failure;
type Done = { ok: true } | Failure;
export type Workspaces = ReturnType<typeof createWorkspaces>;

/**
 * Everything the page can ask about workspaces. Nothing here throws.
 * It calls onSignedOut when the server says that nobody is signed in any more.
 */
export function createWorkspaces(
  baseUrl: string,
  accountId: string,
  onSignedOut: () => void,
  fetchFn: typeof fetch = fetch,
) {
  const client = connect(baseUrl, accountId, onSignedOut, fetchFn);

  return {
    async list(): Promise<ListResult> {
      try {
        const { data } = await client.GET("/api/v1/workspaces", limit());
        const workspaces: unknown = data?.workspaces;
        if (Array.isArray(workspaces) && workspaces.every(isWorkspace)) {
          return { ok: true, workspaces };
        }
      } catch {
        // Fall through: it's the same problem for the person.
      }
      return { ok: false, message: unreachable };
    },

    create(name: string): Promise<WorkspaceResult> {
      const body = { name };
      return workspaceFrom(
        client.POST("/api/v1/workspaces", { body, ...limit() }),
      );
    },

    /** "nameFrom" is the name that the person saw. */
    rename(
      workspaceId: string,
      name: string,
      nameFrom?: string,
    ): Promise<WorkspaceResult> {
      return workspaceFrom(
        client.PATCH("/api/v1/workspaces/{workspaceId}", {
          params: { path: { workspaceId } },
          body: { name, nameFrom },
          ...limit(),
        }),
      );
    },

    /** Closes it for everybody. "name" is what the person typed. Someone with only a name has no password. */
    delete(
      workspaceId: string,
      name: string,
      password?: string,
    ): Promise<Done> {
      return done(
        client.POST("/api/v1/workspaces/{workspaceId}/deletion", {
          params: { path: { workspaceId } },
          body: { name, password },
          ...limit(),
        }),
      );
    },

    async listDeleted(): Promise<DeletedList> {
      try {
        const { data, error } = await client.GET(
          "/api/v1/deleted-workspaces",
          limit(),
        );
        const workspaces: unknown = data?.workspaces;
        return Array.isArray(workspaces) && workspaces.every(isDeleted)
          ? { ok: true, workspaces }
          : failure(error);
      } catch {
        return failure();
      }
    },

    restore(workspaceId: string): Promise<WorkspaceResult> {
      return workspaceFrom(
        client.POST("/api/v1/deleted-workspaces/{workspaceId}/restore", {
          params: { path: { workspaceId } },
          ...limit(),
        }),
      );
    },

    /** Accepts the made-up result in the person's own example, or sends it back. */
    decideExample(
      workspaceId: string,
      decision: ExampleDecision,
    ): Promise<Done> {
      return doneFrom(
        client.PUT("/api/v1/workspaces/{workspaceId}/example", {
          params: { path: { workspaceId } },
          body: { decision },
          ...limit(),
        }),
      );
    },

    removeExample(workspaceId: string): Promise<Done> {
      return doneFrom(
        client.DELETE("/api/v1/workspaces/{workspaceId}/example", {
          params: { path: { workspaceId } },
          ...limit(),
        }),
      );
    },
  };
}

async function doneFrom(
  request: Promise<{ response: Response; error?: unknown }>,
): Promise<Done> {
  try {
    const { response, error } = await request;
    if (response.ok) return { ok: true };
    if (isProblem(error)) return { ok: false, message: error.message };
  } catch {
    // Fall through.
  }
  return { ok: false, message: unreachable };
}

async function workspaceFrom(
  request: Promise<{ data?: unknown; error?: unknown }>,
): Promise<WorkspaceResult> {
  try {
    const { data, error } = await request;
    if (isWorkspace(data)) return { ok: true, workspace: data };
    if (isProblem(error)) return { ok: false, message: error.message };
  } catch {
    // Fall through.
  }
  return { ok: false, message: unreachable };
}

const isDeleted = (value: unknown): value is DeletedWorkspace =>
  hasTexts(value, ["id", "name", "deletedBy", "until"]);

export function isWorkspace(value: unknown): value is Workspace {
  return hasTexts(value, ["id", "name", "role"]);
}

export const exampleName = "Example: small shop";
