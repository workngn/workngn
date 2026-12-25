import { connect } from "./api/client";
import type { components } from "./api/schema.gen";
import { insideApp, showInApp } from "./desktopApp";
import { type Owner, remembered } from "./remembered";
import { failure, limit } from "./replies";
import type { Notice } from "./teller";

/** Whether the person wants system notifications from a workspace, on all their devices. */
export type NoticeChoice = components["schemas"]["NotificationState"];
export type SetNotices = ReturnType<typeof createNoticeChoice>;

/**
 * What this browser allows. "insecure" means plain HTTP, and "missing" that it can't show any.
 * "app" means that the desktop app shows them, and the computer decides about it.
 */
export type Permission =
  "ask" | "granted" | "denied" | "insecure" | "missing" | "app";

type Place = {
  isSecureContext: boolean;
  navigator: { userAgent: string };
  Notification?: { permission: string };
};

export function permissionIn(place: Place): Permission {
  if (!place.isSecureContext) return "insecure";
  // Browsers on Android have the word, but show nothing that a page sends in this way.
  const android = place.navigator.userAgent.includes("Android");
  if (!place.Notification || android) return "missing";
  const { permission } = place.Notification;
  return permission === "granted" || permission === "denied"
    ? permission
    : "ask";
}

export const permissionNow = (): Permission =>
  insideApp() ? "app" : permissionIn(window as unknown as Place);

export const canShow = () => ["granted", "app"].includes(permissionNow());

/** Makes the browser ask the person. Call it only after a click on a button that says so. */
export async function askForPermission(): Promise<Permission> {
  await Notification.requestPermission();
  return permissionNow();
}

/** Shows a notification. "open" leads to its page after a click. The answer takes it away again. */
export function showNotice(
  notice: Notice,
  open: (page: string) => void,
): () => void {
  if (insideApp()) {
    showInApp(notice);
    return () => {}; // the app removes them only all together, see "icon" in desktopApp.ts
  }
  try {
    // The tag replaces an older one about the same thing.
    const shown = new Notification(notice.title, {
      body: notice.text,
      tag: notice.id,
    });
    shown.onclick = () => {
      window.focus();
      shown.close();
      open(notice.page);
    };
    return () => shown.close();
  } catch {
    return () => {}; // the inbox has it anyway
  }
}

export function readChoice(state: unknown): NoticeChoice | undefined {
  const choice = (state as { notifications?: NoticeChoice } | null | undefined)
    ?.notifications;
  return typeof choice?.off === "boolean" &&
    typeof choice.hideText === "boolean"
    ? choice
    : undefined;
}

export const isPaused = ({ pausedUntil }: NoticeChoice, now: number) =>
  pausedUntil !== undefined && Date.parse(pausedUntil) > now;

export const isWanted = (choice: NoticeChoice | undefined, now: number) =>
  !!choice && !choice.off && !isPaused(choice, now);

/** 8 o'clock tomorrow, where the person is. */
export function morningAfter(now: Date): Date {
  const morning = new Date(now);
  morning.setDate(now.getDate() + 1);
  morning.setHours(8, 0, 0, 0);
  return morning;
}

const mostKept = 200;

/** Takes items that no other tab of this browser has taken. */
export function claimIn(
  store: Pick<typeof remembered, "list" | "saveList">,
  owner: Owner,
  ids: string[],
): string[] {
  const old = store.list("told", owner);
  const free = ids.filter((id) => !old.includes(id));
  store.saveList("told", owner, [...old, ...free].slice(-mostKept));
  return free;
}

/**
 * One tab after the other, so that two can't take the same item. It can wait for that, so it looks
 * again whether the person is still here. Otherwise it would remember something after they left.
 */
export const claim = (
  owner: Owner,
  ids: string[],
  isHere: () => boolean,
): Promise<string[]> =>
  navigator.locks.request("workngn-told", () =>
    isHere() ? claimIn(remembered, owner, ids) : [],
  );

/** Changes the person's choice. It never throws. */
export function createNoticeChoice(
  baseUrl: string,
  workspaceId: string,
  accountId: string,
  onSignedOut: () => void,
) {
  const client = connect(baseUrl, accountId, onSignedOut, fetch);
  return async (choice: NoticeChoice) => {
    try {
      const { response, error } = await client.PUT(
        "/api/v1/workspaces/{workspaceId}/notifications",
        { params: { path: { workspaceId } }, body: choice, ...limit() },
      );
      return response.ok ? { ok: true as const } : failure(error);
    } catch {
      return failure();
    }
  };
}
