import { expect, test, vi } from "vitest";
import { fileKind } from "./design/files";
import { createKeeper } from "./keptUnsent";
import { createOutbox } from "./outbox";
import { memory } from "./pretendStorage";
import { createRemembered } from "./remembered";

const channel = { channelId: "general" };
const reply = { ...channel, threadId: "lunch" };
const owner = { accountId: "ana", workspaceId: "acme" };
const open = () => true;
const pending = () => new Promise<never>(() => {});

function tab(shared = memory(), session = memory()) {
  return createKeeper(
    owner,
    open,
    createRemembered(
      () => shared,
      () => session,
    ),
  );
}

test("a reply draft keeps the chosen Bo and its channel choice on reload", () => {
  const session = memory();
  const draft = {
    text: "@Bo Lunch?",
    names: [{ start: 0, name: "Bo", id: "second-bo" }],
    alsoInChannel: true,
  };
  createOutbox(pending, open, undefined, tab(undefined, session)).keepDraft(
    reply,
    draft,
  );
  const back = createOutbox(pending, open, undefined, tab(undefined, session));
  expect(back.draft(reply)).toMatchObject(draft);
});

test("a second tab of the same writer gets neither draft nor queued message", () => {
  const shared = memory();
  const here = tab(shared);
  const box = createOutbox(pending, open, undefined, here);
  box.add(channel, "Lunch?");
  box.keepDraft(reply, { text: "Where?", alsoInChannel: false });
  const other = tab(shared).read();
  expect(other.entries).toEqual([]);
  expect(other.drafts).toEqual([]);
  expect(here.read().entries[0]?.text).toBe("Lunch?");
  expect(here.read().drafts[0]?.text).toBe("Where?");
});

test("after reload a shared reply waits for the earlier channel message", async () => {
  const keeper = tab();
  const before = createOutbox(pending, open, undefined, keeper);
  before.add(channel, "First");
  before.add({ ...reply, alsoInChannel: true }, "Next");
  let finish!: () => void;
  const first = new Promise<void>((resolve) => {
    finish = resolve;
  });
  const send = vi.fn(async () => {
    await first;
    return { ok: true, message: undefined } as const;
  });
  createOutbox(send, open, undefined, keeper).wake();
  expect(send).toHaveBeenCalledExactlyOnceWith(
    expect.objectContaining({ text: "First" }),
  );
  finish();
  await vi.waitFor(() =>
    expect(send).toHaveBeenNthCalledWith(
      2,
      expect.objectContaining({
        ...reply,
        text: "Next",
        alsoInChannel: true,
      }),
    ),
  );
});

test("only messages older than twelve hours need permission on reload", () => {
  const now = vi.spyOn(Date, "now").mockReturnValue(2_000_000_000_000);
  try {
    const keeper = tab();
    const boundary = Date.now() - 12 * 60 * 60 * 1000;
    keeper.write({
      entries: [boundary - 1, boundary].map((writtenAt, i) => ({
        ...channel,
        writtenAt,
        id: String(i),
        text: String(i),
      })),
      drafts: [],
      waiting: [],
    });
    const send = vi.fn(pending);
    const box = createOutbox(send, open, undefined, keeper);
    box.wake();
    expect(send).toHaveBeenCalledExactlyOnceWith(
      expect.objectContaining({ id: "1" }),
    );
    expect(box.entries()[0]?.problem).toContain("12 hours");
  } finally {
    now.mockRestore();
  }
});

test("an expired upload after reload keeps the text and asks for the file again", async () => {
  const keeper = tab();
  const saved = { id: "f", name: "plan.txt", size: 1, type: "text/plain" };
  createOutbox(pending, open, undefined, keeper).add(
    channel,
    "Our plan",
    undefined,
    [
      {
        ...saved,
        key: "plan",
        state: "ready",
        done: 1,
        saved,
        file: new File(["x"], saved.name),
      },
    ],
  );
  const send = vi.fn(
    async () => ({ ok: false, filesGone: true, message: "Gone" }) as const,
  );
  const api = { upload: vi.fn(), remove: vi.fn(), isThere: vi.fn() };
  const box = createOutbox(send, open, api, keeper);
  box.wake();
  await vi.waitFor(() =>
    expect(box.entries()[0]?.problem).toMatch(/add them again/),
  );
  expect(box.entries()[0]?.text).toBe("Our plan");
  expect(send).toHaveBeenCalledExactlyOnceWith(
    expect.objectContaining({ files: ["f"] }),
  );
  expect(api.upload).not.toHaveBeenCalled();
});

test("HEIC and AVIF are download only", () => {
  expect(fileKind("image/heic")).toBe("other");
  expect(fileKind("image/avif")).toBe("other");
});
