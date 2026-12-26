import { connect } from "./api/client";
import { noteVersion } from "./details";

/** What the page needs to know: all is well, or one clear problem. */
export type HealthView =
  | { kind: "ok"; version: string; source?: string }
  | { kind: "problem"; message: string };

const answerLimit = 5000; // milliseconds

const unreachable: HealthView = {
  kind: "problem",
  message: "The server can't be reached.",
};

/** Asks the server for its health. It never throws: every failure becomes a "problem". */
export async function loadHealth(
  baseUrl: string,
  fetchFn: typeof fetch = fetch,
): Promise<HealthView> {
  const client = connect(baseUrl, null, () => {}, fetchFn);
  try {
    const { data, error } = await client.GET("/api/v1/health", {
      signal: AbortSignal.timeout(answerLimit),
    });
    const health = data ?? error; // status 200 fills data, and 503 fills error
    if (health?.database === "ok" || health?.database === "unavailable")
      noteVersion(health.version);
    // The types describe what the server should send. Check what really arrived.
    if (health?.database === "ok" && typeof health.version === "string") {
      const { version, source } = health;
      // It becomes a link, so nothing but an address of a website may pass.
      return /^https?:\/\//.test(String(source))
        ? { kind: "ok", version, source }
        : { kind: "ok", version };
    }
    if (health?.database === "unavailable") {
      return { kind: "problem", message: "The database isn't responding." };
    }
    return unreachable;
  } catch {
    return unreachable;
  }
}
