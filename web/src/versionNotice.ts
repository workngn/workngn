import type { HealthView } from "./health";

// Each mounted list owns its warning until it recovers or leaves the page.
const listeners = new Set<() => void>();
const stale = { messages: 0, list: 0 };
const notify = () => {
  for (const listener of listeners) listener();
};

export function markStale(part: "messages" | "list") {
  stale[part]++;
  notify();
  return () => {
    stale[part]--;
    notify();
  };
}

export function watchStale(listener: () => void) {
  listeners.add(listener);
  return () => {
    listeners.delete(listener);
  };
}

let retired = false;

export function requestReload() {
  if (retired) return;
  retired = true;
  notify();
}

export function staleText() {
  if (retired) return "This page is out of date.";
  if (stale.messages && stale.list)
    return "Messages and lists may be out of date.";
  if (stale.messages) return "Messages may be missing.";
  if (stale.list)
    return "A list could not be refreshed and may be out of date.";
  return "";
}

export function createVersionNotice() {
  let first: string | undefined;
  let dismissed: string | undefined;

  return {
    check(health: HealthView, stale = false) {
      if (health.kind !== "ok") return;
      const version = health.version.trim();
      if (!version || version === "dev") return;
      first ??= version;
      if (version !== first && (stale || version !== dismissed)) return version;
    },
    dismiss(version: string) {
      dismissed = version;
    },
  };
}
