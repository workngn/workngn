import type { connect } from "./api/client";
import type { components } from "./api/schema.gen";
import { byName } from "./nameOrder";
import { failure, hasTexts, limit } from "./replies";

/** A colored label. It belongs to one project. */
export type TicketLabel = components["schemas"]["Label"];
export type LabelList = { ok: true; labels: TicketLabel[] } | Failure;
export type LabelResult = { ok: true; label: TicketLabel } | Failure;
type Failure = { ok: false; message: string };

const all =
  "/api/v1/workspaces/{workspaceId}/projects/{projectId}/labels" as const;

/** Everything the page can ask about the labels of a project. Nothing here throws. */
export function createLabels(
  client: ReturnType<typeof connect>,
  workspaceId: string,
) {
  const one = (projectId: string, labelId: string) => ({
    params: { path: { workspaceId, projectId, labelId } },
    ...limit(),
  });
  return {
    async list(projectId: string): Promise<LabelList> {
      try {
        const { data, error } = await client.GET(all, {
          params: { path: { workspaceId, projectId } },
          ...limit(),
        });
        const labels: unknown = data?.labels;
        return Array.isArray(labels) && labels.every(isLabel)
          ? { ok: true, labels: labels.sort(byName) }
          : failure(error);
      } catch {
        return failure();
      }
    },
    /** Trying again with the same ID never creates a second one. */
    create: (projectId: string, label: TicketLabel) =>
      labelFrom(
        client.POST(all, {
          params: { path: { workspaceId, projectId } },
          body: label,
          ...limit(),
        }),
      ),
    /** Changes only the fields that are given. */
    change: (
      projectId: string,
      labelId: string,
      changes: components["schemas"]["LabelChanges"],
    ) =>
      labelFrom(
        client.PATCH(`${all}/{labelId}`, {
          body: changes,
          ...one(projectId, labelId),
        }),
      ),
    async remove(
      projectId: string,
      labelId: string,
    ): Promise<{ ok: true } | Failure> {
      try {
        const { response, error } = await client.DELETE(
          `${all}/{labelId}`,
          one(projectId, labelId),
        );
        // Someone else may have deleted it already.
        return response.ok || response.status === 404
          ? { ok: true }
          : failure(error);
      } catch {
        return failure();
      }
    },
  };
}

async function labelFrom(
  request: Promise<{ data?: unknown; error?: unknown }>,
): Promise<LabelResult> {
  try {
    const { data, error } = await request;
    return isLabel(data) ? { ok: true, label: data } : failure(error);
  } catch {
    return failure();
  }
}

const isLabel = (value: unknown): value is TicketLabel =>
  hasTexts(value, ["id", "name", "color"]);
