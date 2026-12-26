import { connection } from "./api/client";
import type { components } from "./api/schema.gen";
import { isMessage, type MessageNews } from "./messages";

type LiveUpdate = components["schemas"]["LiveUpdate"];

/** What the live connection tells the page. */
export type News =
  | MessageNews
  | { kind: "channels" } // load the list of channels again
  | { kind: "workspace" } // load the workspaces again
  | { kind: "members" } // load the members again. It may be about this person's own role
  | { kind: "computers" } // load the computers again
  | { kind: "projects" } // load the list of projects again
  | { kind: "tickets"; home: string } // load the tickets of the projects with this home channel again
  | { kind: "agents" } // load the agents again
  | { kind: "skills" } // load the skills again
  | { kind: "state"; state: unknown } // all of the person's own state. It replaces the one before
  | { kind: "stale" } // hide old counts until the next personal state
  | { kind: "tools" } // load the connected tools again
  | { kind: "ai" } // load the AI services again
  | { kind: "reload" } // load everything again, because some changes were missed
  | { kind: "back" } // the connection was lost and works again. "reload" may follow
  | { kind: "refused" } // the person may have lost access
  | { kind: "late"; late: boolean }; // whether the connection has been away for a while
export type Live = ReturnType<typeof createLive>;

const signedOut = 4401; // the server's codes for ending a connection
const noAccess = 4404;
const serverStops = 1001;

const longestPause = 10_000; // milliseconds between two attempts
const readyLimit = 15_000; // for a new connection to start
const silenceLimit = 60_000; // the server says something every 25 seconds
const lateAfter = 10_000; // before the page mentions a lost connection

/**
 * Keeps one connection to a workspace, and connects again after every loss. It gives the
 * last number it saw, so the server sends what was missed, once and in order. The person's
 * own state has no number: the server sends the current one after every connection. The address
 * says whose page it is, because a browser can't add a header here. An account ID isn't a secret.
 */
export function createLive(
  baseUrl: string,
  workspaceId: string,
  accountId: string,
  onSignedOut: () => void,
  Socket: typeof WebSocket = WebSocket,
) {
  const address = `${baseUrl.replace(/^http/, "ws")}/api/v1/workspaces/${workspaceId}/live`;
  const listeners = new Set<(news: News) => void>();
  const missed = new Set<(channelId: string) => void>();
  let socket: WebSocket | undefined;
  let number: number | undefined; // the page has seen everything up to here
  let state: News | undefined; // the person's own state, once the server has sent it
  let ready = false;
  let failures = 0; // attempts since the last good connection
  let heard = 0; // when the server last said something
  let late = false;
  let retry: ReturnType<typeof setTimeout> | undefined;
  let silence: ReturnType<typeof setTimeout> | undefined;
  let lateTimer: ReturnType<typeof setTimeout> | undefined;
  const silent = () => Date.now() - heard >= silenceLimit;

  function tell(news: News) {
    for (const listener of listeners) listener(news);
  }

  function setLate(next: boolean) {
    if (late === next) return;
    late = next;
    tell({ kind: "late", late });
  }

  function forgetState() {
    if (!state) return;
    state = undefined;
    tell({ kind: "stale" });
  }

  function listenFor(limit: number) {
    heard = Date.now();
    clearTimeout(silence);
    silence = setTimeout(() => lose(), limit);
  }

  function open() {
    // A retry timer can be the first thing to run after sleep.
    if (silent()) forgetState();
    clearTimeout(retry);
    retry = undefined;
    ready = false;
    lateTimer ??= setTimeout(() => setLate(true), lateAfter);
    const query = new URLSearchParams({ account: accountId });
    if (number !== undefined) query.set("after", String(number));
    const mine = new Socket(`${address}?${query}`);
    socket = mine;
    listenFor(readyLimit);
    mine.onmessage = (event) => {
      // A queued heartbeat can arrive before the wake event.
      if (silent()) {
        check();
        return;
      }
      listenFor(silenceLimit);
      receive(event.data);
    };
    mine.onclose = (event) => {
      if (event.code === signedOut) {
        stop();
        onSignedOut();
        return;
      }
      const refused = !ready || event.code === noAccess;
      lose(event.code);
      // Browsers don't say why a connection never opened. An ordinary request will.
      if (refused) tell({ kind: "refused" });
    };
  }

  function drop() {
    clearTimeout(silence);
    if (!socket) return;
    socket.onmessage = null;
    socket.onclose = null;
    socket.close();
    socket = undefined;
  }

  function lose(code?: number) {
    if (silent()) forgetState();
    connection.dispatchEvent(new Event("lost"));
    drop();
    lateTimer ??= setTimeout(() => setLate(true), lateAfter);
    // Half of the pause is random, so that not every page comes back at the same moment. A server that
    // stops ends all connections at once, so then the first attempts are spread over two seconds.
    const pause = Math.min(1000 * 2 ** failures, longestPause);
    const wait =
      code === serverStops
        ? 1000 + 2000 * Math.random()
        : pause * (0.5 + Math.random() / 2);
    failures++;
    retry = setTimeout(open, wait);
  }

  function stop() {
    drop();
    clearTimeout(retry);
    clearTimeout(lateTimer);
    retry = undefined;
    lateTimer = undefined;
  }

  function receive(data: unknown) {
    const update = read(data);
    if (!update) return;
    const back = !ready && number !== undefined; // it was connected before
    number = update.number;
    if (update.kind === "ready") {
      if (!ready) state = undefined; // it may be old. The server sends the current one
      ready = true;
      failures = 0;
      clearTimeout(lateTimer);
      lateTimer = undefined;
      setLate(false);
      if (back) tell({ kind: "back" });
    }
    const news = newsFrom(update, (channelId) => {
      for (const reload of missed) reload(channelId);
    });
    if (news?.kind === "state") state = news;
    if (news) tell(news);
  }

  function check() {
    if (retry !== undefined) {
      forgetState();
      open();
    } else if (socket && silent()) {
      drop(); // the computer slept, and the timers with it
      open();
    }
  }

  return {
    /** Calls the listener with all news from now on, and at once with the person's own state. */
    subscribe(
      listener: (news: News) => void,
      onMissed?: (channelId: string) => void,
    ) {
      if (onMissed) missed.add(onMissed);
      listeners.add(listener);
      if (state) listener(state);
      return () => {
        listeners.delete(listener);
        if (onMissed) missed.delete(onMissed);
      };
    },
    /** Opens the connection. The result ends it. */
    start() {
      open();
      return stop;
    },
    /** Looks at the connection at once, because the person or the network is back. */
    check,
  };
}

function read(data: unknown): LiveUpdate | undefined {
  try {
    const update = JSON.parse(String(data));
    return typeof update?.kind === "string" && typeof update.number === "number"
      ? update
      : undefined;
  } catch {
    return undefined;
  }
}

function newsFrom(
  update: LiveUpdate,
  missed: (channelId: string) => void,
): News | undefined {
  const { channelId, messageId, message } = update;
  switch (update.kind) {
    case "ready":
      return update.reload ? { kind: "reload" } : undefined;
    case "channels_changed":
      return { kind: "channels" };
    case "workspace_changed":
      return { kind: "workspace" };
    case "members_changed":
      return { kind: "members" };
    case "computers_changed":
      return { kind: "computers" };
    case "projects_changed":
      return { kind: "projects" };
    case "tickets_changed":
      return channelId ? { kind: "tickets", home: channelId } : undefined;
    case "agents_changed":
      return { kind: "agents" };
    case "skills_changed":
      return { kind: "skills" };
    case "connected_tools_changed":
      return { kind: "tools" };
    case "own_state":
      if (update.state === undefined) return undefined;
      return { kind: "state", state: update.state };
    case "ai_changed":
      return { kind: "ai" };
    case "message_sent":
    case "message_changed":
      if (!channelId) return undefined;
      if (!isMessage(message)) {
        missed(channelId);
        return undefined;
      }
      return {
        kind: update.kind === "message_sent" ? "sent" : "changed",
        channelId,
        message,
      };
    case "message_deleted":
      if (!channelId || !messageId) return undefined;
      // It only comes along if it still has replies.
      if (isMessage(message))
        return { kind: "deleted", channelId, messageId, message };
      if (message !== undefined) missed(channelId);
      return { kind: "deleted", channelId, messageId };
    default:
      return undefined; // a sign of life, or something newer than this page
  }
}
