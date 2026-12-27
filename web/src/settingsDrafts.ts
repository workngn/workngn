import { useState, useSyncExternalStore } from "react";

export type SettingsDrafts = ReturnType<typeof createSettingsDrafts>;

export function createSettingsDrafts() {
  const rename = createDraft<{ name: string; from?: string }>();
  const welcome = createDraft<string>();
  const tool = createDraft<{ name: string; address: string }>();
  return {
    rename,
    welcome,
    tool,
    isEmpty: () => !rename.read() && !welcome.read() && !tool.read(),
  };
}

function createDraft<T>() {
  let current: T | undefined;
  const listeners = new Set<() => void>();
  function edit(value?: T) {
    current = value;
    for (const listener of listeners) listener();
  }
  return {
    read: () => current,
    edit,
    saved(sent: T | undefined) {
      // A reply can arrive after the person came back and typed more.
      if (current === sent) edit();
    },
    subscribe(listener: () => void) {
      listeners.add(listener);
      return () => {
        listeners.delete(listener);
      };
    },
  };
}

/** Shared forms without a workspace draft keep their edits on this page. */
export function useDraft<T>(shared?: ReturnType<typeof createDraft<T>>) {
  const [local] = useState(() => createDraft<T>());
  const draft = shared ?? local;
  const value = useSyncExternalStore(draft.subscribe, draft.read, draft.read);
  return [draft, value] as const;
}
