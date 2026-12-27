import { expect, test, vi } from "vitest";
import { createUnsaved } from "./unsaved";

test("reload waits for memory-only text, including drafts when storage is blocked", () => {
  const own = createUnsaved().of("bo");
  own.arrive();
  expect(own.canReload()).toBe(true);
  const box = own.outbox("acme", () => new Promise<never>(() => {}));
  box.keepDraft(
    { channelId: "general" },
    { text: "Wait", alsoInChannel: false },
  );
  expect(own.canReload()).toBe(false);
  const saved = new Map();
  vi.stubGlobal("window", {
    sessionStorage: {
      getItem: (key: string) => saved.get(key),
      setItem: (key: string, value: string) => saved.set(key, value),
    },
  });
  try {
    box.save();
    expect(own.canReload()).toBe(true);
    expect(own.isEmpty()).toBe(false);
    own.leave([{ label: "Name", text: "Still here" }]);
    expect(own.canReload()).toBe(false);
  } finally {
    vi.unstubAllGlobals();
  }
});
