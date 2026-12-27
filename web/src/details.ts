import { insideApp } from "./desktopApp";

// The server delivers the page. Keep its first and last reported versions in this tab only.
let first: string | undefined;
let latest: string | undefined;

function isVersion(version: unknown): version is string {
  return (
    typeof version === "string" &&
    /^(dev|\d+\.\d+\.\d+(-(rc|beta|canary|pull)\.\d+)?)$/.test(version)
  );
}

export async function appVersion() {
  if (!globalThis.window || !insideApp()) return;
  try {
    const app = window as {
      __TAURI_INTERNALS__?: {
        invoke(request: "about"): Promise<{ version?: unknown }>;
      };
    };
    const version = (await app.__TAURI_INTERNALS__?.invoke("about"))?.version;
    if (isVersion(version)) return version;
  } catch {
    // The report still works if the app can't answer.
  }
}

export function noteVersion(version: unknown) {
  if (!isVersion(version)) return;
  first ??= version;
  latest = version;
}

const computer = [
  "This coding tool isn't connected on this computer. Its owner can connect it there.",
  "Its work is only in the folder on that computer, and won't be on a branch.",
  "The list of changes couldn't be sent.",
  "The run failed on its computer.",
];

const server = [
  "This server can't send email.",
  "If that address is wrong, the server's administrator can correct PUBLIC_URL.",
  "Something went wrong.",
  "No reply from the server.",
  "Something went wrong here",
  "The server can't be reached.",
  "The database isn't responding.",
  "The proxy sent a page instead of an answer.",
  "The proxy refused this file.",
  "Something in front of the server refused this.",
  "The server had a problem.",
  "The server's disk is full, so nothing can be saved.",
  "This server has no place for files.",
  "This server has no space left for files.",
  "This server can't keep keys yet.",
  "The server's SECRETS_KEY isn't a real key.",
  "A sign-in at a tool needs a Workngn address that starts with https://.",
  "The server may not connect to this address.",
  "If the tool is in your own network, the server's administrator must allow it with TOOLS_LOCAL_ADDRESSES.",
  "If the service is in your own network, the server's administrator must allow it with AI_LOCAL_SERVICES.",
  "Something went wrong on the server, so there is no summary.",
  "Something went wrong on the server, so there is no draft.",
  "This server can't read or store the keys of tools, because its SECRETS_KEY isn't a real key.",
  "This server can't read or store the keys of AI services, because its SECRETS_KEY isn't a real key.",
  "One step is missing before you can connect a tool: this server needs a SECRETS_KEY to store keys safely.",
  "One step is missing before you can connect an AI service: this server needs a SECRETS_KEY to store keys safely.",
];

const owner = [
  "A connected tool needs a workspace owner.",
  "refused, until an owner puts the tool right",
  "We have no price for this model, so nothing was sent. Ask an owner to enter the price.",
  "The server can't read the key of the AI service, so nothing was sent. Ask an owner to look at the AI help page.",
  "An owner can raise it. Otherwise, try again next month.",
  "Ask an owner to look at it.",
  "Ask an owner to choose another one.",
  "Ask an owner to check it.",
  "Ask an owner to check the account there, or to choose another model.",
  "Try again, or ask an owner to choose another model.",
];

// Nobody has to help with what goes out by itself once the connection is back.
const goesOn = /This goes (out|up) by itself/;

// What somebody may not do isn't here either: the sentence already names who can, and details add nothing.
// Only fixed words may leave the page. Even a server error can quote a name or a whole address.
export function helpFor(message: string) {
  if (goesOn.test(message)) return;
  if (computer.includes(message))
    return {
      sentence: message,
      recipient: "the computer's owner",
      show:
        message === "The list of changes couldn't be sent." ||
        message === "The run failed on its computer.",
    };
  // Some forms put the action that failed before the server's sentence.
  const sentence = server.find(
    (line) =>
      message.startsWith(line) ||
      message.endsWith(line) ||
      message.includes(`. ${line}`),
  );
  if (sentence)
    return { sentence, recipient: "the person who runs the server" };
  const ask = owner.find((line) => message.endsWith(line));
  if (!ask) return;
  const what = ["There is no summary.", "There is no draft."].find((line) =>
    message.includes(line),
  );
  return {
    sentence: what ? `${what} ${ask}` : ask,
    recipient: "a workspace owner",
    show: ask === "A connected tool needs a workspace owner.",
  };
}

const pages = new Map([
  ["c", "Channel"],
  ["p", "Project"],
  ["members", "Members"],
  ["inbox", "Inbox"],
  ["search", "Search"],
  ["settings", "Settings"],
  ["agents", "Agents"],
  ["computers", "Computers"],
  ["ai", "AI help"],
  ["tools", "Connected tools"],
  ["skills", "Skills"],
  ["my-work", "My work"],
  ["notifications", "Notifications"],
  ["direct", "Conversations"],
  ["channels", "Channels"],
  ["projects", "Projects"],
  ["invite", "Invite"],
  ["example", "Example"],
]);

function pageKind(path: string) {
  const [, root, , page, , part, , sub] = path.split("/");
  if (root !== "w") return root ? "Account" : "Workspaces";
  if (page === "c" && part === "t") return "Thread";
  if (page === "p" && part === "t")
    return sub === "changes" ? "Changes" : "Ticket";
  if (page === "p" && part === "board") return "Board";
  return pages.get(page ?? "") ?? "Workspace";
}

function browser(agent: string) {
  for (const [name, mark] of [
    ["Edge", /Edg[AiOS]*\/(\d+)/],
    ["Firefox", /(?:Firefox|FxiOS)\/(\d+)/],
    ["Chrome", /(?:Chrome|CriOS)\/(\d+)/],
    ["Safari", /Version\/(\d+).* Safari\//],
  ] as const) {
    const version = mark.exec(agent)?.[1];
    if (version) return `${name} ${version}`;
  }
  return "unknown";
}

type Device = { pathname: string; userAgent: string; onLine: boolean };

export function details(message: string, device: Device, at: Date) {
  const help = helpFor(message);
  if (!help) return;
  return [
    `Time: ${at.toISOString()}`,
    `Page: ${pageKind(device.pathname)}`,
    `Problem: ${help.sentence}`,
    `Page version: ${first ?? "unknown"}`,
    `Server version: ${latest ?? "unknown"}`,
    globalThis.window && insideApp()
      ? "Desktop app: unknown"
      : `Browser: ${browser(device.userAgent)}`,
    `Network: ${device.onLine ? "online" : "offline"}`,
  ].join("\n");
}
