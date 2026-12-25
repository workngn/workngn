import type { components } from "./api/schema.gen";

export type Problem = components["schemas"]["Problem"];

export const unreachable =
  "The server can't be reached. Try again in a moment.";

/** Gives up on a request after 15 seconds. */
export const limit = () => ({ signal: AbortSignal.timeout(15_000) });

// The types describe what the server should send. These check what really arrived.

export function isProblem(value: unknown): value is Problem {
  return hasTexts(value, ["code", "message"]);
}

export function hasTexts(value: unknown, names: string[]): boolean {
  if (typeof value !== "object" || value === null) return false;
  const fields = value as Record<string, unknown>;
  return names.every((name) => typeof fields[name] === "string");
}

/** What to show when something didn't work: the server's own message if there is one. */
export function failure(error?: unknown): { ok: false; message: string } {
  return {
    ok: false,
    message: isProblem(error) ? error.message : unreachable,
  };
}

/** For requests that answer nothing if they worked. */
export async function done(
  request: Promise<{ response: Response; error?: unknown }>,
): Promise<{ ok: true } | { ok: false; message: string }> {
  try {
    const { response, error } = await request;
    return response.ok ? { ok: true } : failure(error);
  } catch {
    return failure();
  }
}
