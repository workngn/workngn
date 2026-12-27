import { hasTexts } from "./replies";
import type { Notice } from "./teller";

// The page can also run inside the desktop app, which then answers a few requests. The page can only
// ask. Whether this computer gets connected is decided in the app's own window.
// docs/desktop.md lists the requests.

type App = { invoke(request: string, values?: object): Promise<unknown> };

const app = () => (window as { __TAURI_INTERNALS__?: App }).__TAURI_INTERNALS__;

export const insideApp = () => app() !== undefined;

const askAbout = async () =>
  (await app()?.invoke("about")) as
    | {
        connected?: unknown;
        canConnect?: unknown;
        canSwitch?: unknown;
        links?: unknown;
      }
    | undefined;

/** Whether the app has a list of servers to switch between. An older one hasn't. */
export async function canSwitchServer(): Promise<boolean> {
  try {
    return (await askAbout())?.canSwitch === true;
  } catch {
    return false;
  }
}

/** Opens that list in the app's own window. The page never learns what is in it. */
export async function switchServer() {
  try {
    await app()?.invoke("switch_server");
  } catch {
    // The app's window is open already.
  }
}

/** Whether the app can connect the computer that it runs on, and hasn't yet. */
export async function canConnectHere(): Promise<boolean> {
  try {
    const about = await askAbout();
    return about?.canConnect === true && about.connected === false;
  } catch {
    return false;
  }
}

const links = ["workngn", "workngn-beta", "workngn-canary"] as const;
export type AppLinks = (typeof links)[number];

/** The first part of the links that open this app. An older app doesn't say it. */
export async function appLinks(): Promise<AppLinks | undefined> {
  try {
    const about = await askAbout();
    return links.find((one) => one === about?.links);
  } catch {
    return undefined;
  }
}

/**
 * Asks the app for this computer's code. Call it only after a click, because the app allows only a
 * few tries.
 */
export async function codeFromApp(): Promise<
  { ok: true; code: string } | { ok: false; message: string }
> {
  let message = "The app can't connect this computer now. Try again.";
  try {
    const answer = await app()?.invoke("connect");
    if (hasTexts(answer, ["code"]))
      return { ok: true, code: (answer as { code: string }).code };
  } catch (reason) {
    if (typeof reason === "string") message = reason; // a sentence for people
  }
  return { ok: false, message };
}

/**
 * Shows a notification of the computer. A click on it opens the page in the app. The answer says whether the app left
 * it out because there were too many in this minute. If they're turned off on this computer, the inbox has it anyway.
 */
export async function showInApp({ title, text, page }: Notice) {
  try {
    await app()?.invoke("notify", { title, text, page });
    return false;
  } catch (reason) {
    return reason === "Too many notifications. Wait a minute."; // the same words as in desktop/src/shell.rs
  }
}

/**
 * The number on the app's icon. It goes to the app one request after the other, so that an old
 * number never arrives last. Sending 0 also removes all notifications of the app.
 */
export function createIcon(send: (count: number) => Promise<unknown>) {
  let wanted: number | undefined;
  let sent: number | undefined;
  let clearing = false;
  let busy = false;

  async function catchUp() {
    if (busy) return;
    busy = true;
    while (clearing || wanted !== sent) {
      const count = clearing ? 0 : (wanted ?? 0);
      clearing = false;
      sent = count;
      wanted ??= 0;
      try {
        await send(count);
      } catch {
        // An older app can't do it.
      }
    }
    busy = false;
  }
  const clear = () => {
    clearing = true;
    catchUp();
  };
  return {
    show(count: number) {
      wanted = count;
      catchUp();
    },
    /** Removes the notifications, for example of a channel that the person lost. The number stays. */
    clear,
    /** For someone who signed out or left the workspace. Nothing of theirs stays on the screen. */
    end() {
      wanted = 0;
      clear();
    },
  };
}

/** In a browser, this does nothing. */
export const icon = createIcon(
  async (count) => await app()?.invoke("unread", { count }),
);
