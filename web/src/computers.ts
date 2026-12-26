import { connect } from "./api/client";
import type { components } from "./api/schema.gen";
import type { Role } from "./members";
import { failure, hasTexts, isProblem, limit } from "./replies";

export type Computer = components["schemas"]["Computer"];
export type CodingTool = components["schemas"]["CodingTool"];
export type ToolOnComputer = components["schemas"]["ToolOnComputer"];
type Failure = { ok: false; message: string };
export type Folder = components["schemas"]["ApprovedFolder"];
export type FolderList = { ok: true; folders: Folder[] } | Failure;
export type ComputerList = { ok: true; computers: Computer[] } | Failure;
/** What a computer says about itself before it is connected. */
export type Found = { ok: true; name: string; system: string };
/** "forgotten" means that the server can't tell any more how it ended. */
export type Outcome =
  | {
      ok: true;
      state: components["schemas"]["Pairing"]["state"] | "forgotten";
    }
  | Failure;
export type Computers = ReturnType<typeof createComputers>;

export const toolNames: Record<CodingTool, string> = {
  claude: "Claude Code",
  codex: "Codex",
  opencode: "OpenCode",
  kimi: "Kimi",
};

const workspace = "/api/v1/workspaces/{workspaceId}";
const pause = 2000; // milliseconds between two questions about a computer's answer

/** Everything the page can ask about the computers of one workspace. Nothing here throws. */
export function createComputers(
  baseUrl: string,
  workspaceId: string,
  accountId: string,
  onSignedOut: () => void,
  fetchFn: typeof fetch = fetch,
) {
  const client = connect(baseUrl, accountId, onSignedOut, fetchFn);
  const here = () => ({ params: { path: { workspaceId } }, ...limit() });

  return {
    async list(): Promise<ComputerList> {
      try {
        const { data, error } = await client.GET(
          `${workspace}/computers`,
          here(),
        );
        const computers: unknown = data?.computers;
        if (Array.isArray(computers) && computers.every(isComputer)) {
          return { ok: true, computers };
        }
        return failure(error);
      } catch {
        return failure();
      }
    },

    async disconnect(computerId: string): Promise<{ ok: true } | Failure> {
      try {
        const { response, error } = await client.DELETE(
          `${workspace}/computers/{computerId}`,
          { params: { path: { workspaceId, computerId } }, ...limit() },
        );
        return response.ok ? { ok: true } : failure(error);
      } catch {
        return failure();
      }
    },

    /** Makes a computer look for its programs again. The answer comes later, with the list. */
    async check(computerId: string): Promise<{ ok: true } | Failure> {
      try {
        const { response, error } = await client.POST(
          `${workspace}/computers/{computerId}/check`,
          { params: { path: { workspaceId, computerId } }, ...limit() },
        );
        return response.ok ? { ok: true } : failure(error);
      } catch {
        return failure();
      }
    },

    /** The folders approved on a computer, for projects that this person can see. */
    async folders(computerId: string): Promise<FolderList> {
      try {
        const { data, error } = await client.GET(
          `${workspace}/computers/{computerId}/folders`,
          { params: { path: { workspaceId, computerId } }, ...limit() },
        );
        const folders: unknown = data?.folders;
        return Array.isArray(folders) && folders.every(isFolder)
          ? { ok: true, folders }
          : failure(error);
      } catch {
        return failure();
      }
    },

    async removeFolder(
      computerId: string,
      projectId: string,
    ): Promise<{ ok: true } | Failure> {
      try {
        const { response, error } = await client.DELETE(
          `${workspace}/computers/{computerId}/folders/{projectId}`,
          {
            params: { path: { workspaceId, computerId, projectId } },
            ...limit(),
          },
        );
        return response.ok ? { ok: true } : failure(error);
      } catch {
        return failure();
      }
    },

    /** Finds out which computer shows this code. */
    async lookUp(code: string): Promise<Found | Failure> {
      try {
        const { data, error } = await client.POST(
          `${workspace}/pairings/look-up`,
          { body: { code }, ...here() },
        );
        return data && hasTexts(data, ["name", "system"])
          ? { ok: true, name: data.name, system: data.system }
          : failure(error);
      } catch {
        return failure();
      }
    },

    /** Makes the computer ask its owner. The ID is for asking what they answered. */
    async claim(code: string): Promise<{ ok: true; id: string } | Failure> {
      try {
        const { data, error } = await client.POST(
          `${workspace}/pairings/claim`,
          { body: { code }, ...here() },
        );
        return data && hasTexts(data, ["id"])
          ? { ok: true, id: data.id }
          : failure(error);
      } catch {
        return failure();
      }
    },

    async outcome(pairingId: string): Promise<Outcome> {
      try {
        const { data, error } = await client.GET(
          `${workspace}/pairings/{pairingId}`,
          { params: { path: { workspaceId, pairingId } }, ...limit() },
        );
        const states = ["asked", "connected", "refused", "ended"];
        if (data && states.includes(data.state)) {
          return { ok: true, state: data.state };
        }
        return isProblem(error) && error.code === "code_ended"
          ? { ok: true, state: "forgotten" }
          : failure(error);
      } catch {
        return failure();
      }
    },
  };
}

/** Asks every 2 seconds until the computer has answered. The result stops it. */
export function waitForAnswer(
  ask: () => Promise<Outcome>,
  onOutcome: (outcome: Outcome) => void,
) {
  let left = false;
  let timer: ReturnType<typeof setTimeout> | undefined;
  async function look() {
    const outcome = await ask();
    if (left) return;
    onOutcome(outcome);
    if (!outcome.ok || outcome.state === "asked") {
      timer = setTimeout(look, pause);
    }
  }
  look();
  return () => {
    left = true;
    clearTimeout(timer);
  };
}

export function canDisconnect(
  computer: Computer,
  accountId: string,
  role: Role,
): boolean {
  return (
    computer.status !== "disconnected" &&
    (role === "owner" || computer.ownerId === accountId)
  );
}

/** Says when an offline computer was last online, for example "Last seen 14:02". */
export function lastSeen(
  computer: Pick<Computer, "lastSeenAt">,
  now: Date,
  locale?: string,
) {
  return `Last seen ${timeOf(computer.lastSeenAt, now, locale)}`;
}

/** A time such as "14:02", with the day only when it isn't today. */
export function timeOf(text: string, now: Date, locale?: string) {
  const seen = new Date(text);
  const today = seen.toDateString() === now.toDateString();
  const time = new Intl.DateTimeFormat(locale, {
    ...(today ? {} : { day: "numeric", month: "long" }),
    ...(seen.getFullYear() === now.getFullYear() ? {} : { year: "numeric" }),
    hour: "numeric",
    minute: "2-digit",
  });
  return time.format(seen);
}

function isFolder(value: unknown): value is Folder {
  return (
    hasTexts(value, ["projectId", "prefix", "projectName", "name"]) &&
    typeof (value as Folder).removed === "boolean"
  );
}

function isComputer(value: unknown): value is Computer {
  return (
    hasTexts(value, [
      "id",
      "name",
      "system",
      "ownerId",
      "ownerName",
      "status",
      "lastSeenAt",
    ]) &&
    ["online", "offline", "disconnected"].includes((value as Computer).status)
  );
}
