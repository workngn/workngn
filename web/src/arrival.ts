import type { Workspace } from "./workspaces";

/** Goes with the address after signing in. So the page knows that nobody chose Home. */
export const justSignedIn = { justSignedIn: true };

type Place = { pathname: string; key: string; state: unknown };

/**
 * What opens after making a workspace, or joining one. Whoever made it first sees what Workngn is for. To
 * begin with something else, change only this.
 */
export const firstPage = ({ id, example }: Workspace) =>
  example === "open" ? `/w/${id}/example` : `/w/${id}`;

/**
 * Where someone starts who just arrived: in their only workspace. Nothing if they stay where they are,
 * because they opened another page, chose Home themselves, or have no workspace or several.
 */
export function startPage(
  { pathname, key, state }: Place,
  workspaces: Workspace[],
): string | undefined {
  const [only, another] = workspaces;
  if (!only || another) return undefined;
  // The first page of a visit has the key "default". A link gives the next one a key of its own, and that
  // stays after a reload.
  const opened = key === "default" || isJustSignedIn(state);
  const arrived =
    pathname === "/sign-in" ||
    pathname === "/sign-up" ||
    (pathname === "/" && opened);
  return arrived ? `/w/${only.id}` : undefined;
}

const isJustSignedIn = (state: unknown) =>
  (state as { justSignedIn?: unknown } | null)?.justSignedIn === true;
