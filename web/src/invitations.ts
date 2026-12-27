import { connect } from "./api/client";
import type { components } from "./api/schema.gen";
import { failure, hasTexts, isProblem, limit, unreachable } from "./replies";
import { isWorkspace, type WorkspaceResult } from "./workspaces";

export type Invitation = components["schemas"]["Invitation"];
type Failure = { ok: false; message: string };
export type InvitationList = { ok: true; invitations: Invitation[] } | Failure;
export type NewInvitation =
  { ok: true; invitation: Invitation; code: string } | Failure;
export type LookUp =
  | {
      kind: "works";
      workspaceName: string;
      invitedBy?: string;
      welcome?: string;
    }
  | { kind: "ended"; message: string }
  | { kind: "problem"; message: string };

/** Browsers never send the part after the #, so the secret code stays out of server logs. */
export const inviteLink = (origin: string, code: string) =>
  `${origin}/join#${code}`;
export const codeFromHash = (hash: string) => hash.replace(/^#/, "");
export const isInviteLink = (page: unknown): page is string =>
  typeof page === "string" && page.startsWith("/join#");

/** Whether an address leads every computer to itself, so nobody else can open a link that starts with it. */
export const opensOnlyHere = (hostname: string) =>
  /^((.+\.)?localhost|127(\.\d+){3}|0\.0\.0\.0|\[::1?\])$/.test(hostname);

/** Everything the page can ask about invite links. Nothing here throws. */
export function createInvitations(
  baseUrl: string,
  accountId: string | null, // looking up a link works without signing in
  onSignedOut: () => void,
  fetchFn: typeof fetch = fetch,
) {
  const client = connect(baseUrl, accountId, onSignedOut, fetchFn);

  return {
    async lookUp(code: string): Promise<LookUp> {
      try {
        const { data, error } = await client.POST(
          "/api/v1/invitations/look-up",
          { body: { code }, ...limit() },
        );
        if (hasTexts(data, ["workspaceName"]) && data) {
          const { workspaceName, invitedBy, welcome } = data;
          // An older server doesn't say who.
          return typeof invitedBy === "string" && invitedBy
            ? {
                kind: "works",
                workspaceName,
                invitedBy,
                ...(typeof welcome === "string" && welcome && { welcome }),
              }
            : { kind: "works", workspaceName };
        }
        if (isProblem(error) && error.code === "invitation_ended") {
          return { kind: "ended", message: error.message };
        }
      } catch {
        // Fall through: it's the same problem for the person.
      }
      return { kind: "problem", message: unreachable };
    },

    async accept(code: string): Promise<WorkspaceResult> {
      try {
        const { data, error } = await client.POST(
          "/api/v1/invitations/accept",
          { body: { code }, ...limit() },
        );
        if (isWorkspace(data)) return { ok: true, workspace: data };
        return failure(error);
      } catch {
        return failure();
      }
    },

    async list(workspaceId: string): Promise<InvitationList> {
      try {
        const { data, error } = await client.GET(
          "/api/v1/workspaces/{workspaceId}/invitations",
          { params: { path: { workspaceId } }, ...limit() },
        );
        const invitations: unknown = data?.invitations;
        if (Array.isArray(invitations) && invitations.every(isInvitation)) {
          return { ok: true, invitations };
        }
        return failure(error);
      } catch {
        return failure();
      }
    },

    /** "welcome" is what the people who open the link read first. It can be empty. */
    async create(workspaceId: string, welcome: string): Promise<NewInvitation> {
      try {
        const { data, error } = await client.POST(
          "/api/v1/workspaces/{workspaceId}/invitations",
          {
            params: { path: { workspaceId } },
            body: { welcome },
            ...limit(),
          },
        );
        if (data && isInvitation(data.invitation) && hasTexts(data, ["code"])) {
          return { ok: true, invitation: data.invitation, code: data.code };
        }
        return failure(error);
      } catch {
        return failure();
      }
    },

    async cancel(
      workspaceId: string,
      invitationId: string,
    ): Promise<{ ok: true } | Failure> {
      try {
        const { response, error } = await client.DELETE(
          "/api/v1/workspaces/{workspaceId}/invitations/{invitationId}",
          { params: { path: { workspaceId, invitationId } }, ...limit() },
        );
        return response.ok ? { ok: true } : failure(error);
      } catch {
        return failure();
      }
    },
  };
}

function isInvitation(value: unknown): value is Invitation {
  return hasTexts(value, ["id", "createdBy", "expiresAt"]);
}

/** Whether nobody on another computer can open this address. */
export const isLocal = () =>
  typeof window !== "undefined" && opensOnlyHere(window.location.hostname);
