import { expect, test, vi } from "vitest";
import { createKeeper } from "./keptUnsent";
import type { Message, MessageResult, SendResult } from "./messages";
import {
  belongsTo,
  createOutbox,
  hiddenReplies,
  type Place,
  waitsForServer,
} from "./outbox";
import { memory } from "./pretendStorage";
import { createRemembered } from "./remembered";

const saved = (id: string, text: string): MessageResult => ({
  ok: true,
  message: { id, text } as Message,
});

/** An outbox whose sends finish only when the test says so. */
function setup() {
  const sends: {
    request: string;
    id: string;
    finish: (result: MessageResult) => Promise<void>;
  }[] = [];
  let open = true;
  const outbox = createOutbox(
    ({ channelId, threadId, alsoInChannel, id, text }) =>
      new Promise((resolve) => {
        const finish = async (result: MessageResult) => {
          resolve(result);
          await new Promise((next) => setTimeout(next));
        };
        const place = [channelId, threadId, alsoInChannel && "both"];
        const request = [...place, text].filter(Boolean).join(" ");
        sends.push({ request, id, finish });
      }),
    () => open,
  );
  const started = async () => {
    await new Promise((next) => setTimeout(next));
    return sends.map((send) => send.request);
  };
  const close = () => {
    open = false;
  };
  const reopen = () => {
    open = true;
  };
  return { outbox, sends, started, close, reopen };
}

test("messages in one channel go one after the other, so they keep their order", async () => {
  const { outbox, sends, started } = setup();
  outbox.add({ channelId: "general" }, "one");
  outbox.add({ channelId: "general" }, "two");
  outbox.add({ channelId: "app" }, "elsewhere");
  expect(outbox.entries().map((entry) => entry.text)).toEqual([
    "one",
    "two",
    "elsewhere",
  ]);
  expect(await started()).toEqual(["general one", "app elsewhere"]);
  await sends[0]?.finish(saved(sends[0].id, "one"));
  expect(await started()).toContain("general two");
  expect(outbox.entries()[0]?.sent?.text).toBe("one");
});

test("a failed message stays, and trying again uses the same ID", async () => {
  const { outbox, sends, started } = setup();
  outbox.add({ channelId: "general" }, "one");
  outbox.add({ channelId: "general" }, "two");
  await started();
  await sends[0]?.finish({ ok: false, message: "No connection." });
  expect(outbox.entries()[0]?.problem).toBe("No connection.");
  expect(await started()).toEqual(["general one", "general two"]);

  const id = outbox.entries()[0]?.id ?? "";
  outbox.retry(id);
  outbox.retry(id); // a double click
  expect(outbox.entries()[0]?.problem).toBeUndefined();
  await sends[1]?.finish(saved("x", "two"));
  expect(await started()).toEqual([
    "general one",
    "general two",
    "general one",
  ]);
  expect(sends[2]?.id).toBe(id);
});

test("it tells the page about every change, until the page stops listening", async () => {
  const { outbox } = setup();
  const listener = vi.fn();
  const stop = outbox.subscribe(listener);
  outbox.add({ channelId: "general" }, "one");
  expect(listener).toHaveBeenCalledTimes(1);
  expect(outbox.entries()).toBe(outbox.entries()); // React needs the same list back
  outbox.remove(outbox.entries()[0]?.id ?? "");
  expect(listener).toHaveBeenCalledTimes(2);
  expect(outbox.entries()).toEqual([]);
  stop();
  outbox.add({ channelId: "general" }, "two");
  expect(listener).toHaveBeenCalledTimes(2);
});

test("a reply keeps its thread when it is sent again, and waits for its channel", async () => {
  const { outbox, sends, started } = setup();
  outbox.add({ channelId: "general" }, "one");
  outbox.add(
    { channelId: "general", threadId: "t", alsoInChannel: true },
    "two",
  );
  // The channel shows both, so they must keep their order.
  expect(await started()).toEqual(["general one"]);
  await sends[0]?.finish(saved("x", "one"));
  await started();
  await sends[1]?.finish({ ok: false, message: "No connection." });
  outbox.retry(outbox.entries()[1]?.id ?? "");
  expect((await started()).slice(1)).toEqual([
    "general t both two",
    "general t both two",
  ]);
  expect(sends[2]?.id).toBe(sends[1]?.id);
});

test("each place has its own entries", () => {
  const { outbox } = setup();
  outbox.add({ channelId: "a" }, "one");
  outbox.add({ channelId: "a", threadId: "t" }, "two");
  const texts = (place: Place) =>
    outbox
      .entries()
      .filter((entry) => belongsTo(entry, place))
      .map((entry) => entry.text);
  expect(texts({ channelId: "a" })).toEqual(["one"]);
  expect(texts({ channelId: "a", threadId: "t" })).toEqual(["two"]);
  expect(texts({ channelId: "b", threadId: "t" })).toEqual([]);
});

test("a message that was saved before its place opens is not added to the new list", async () => {
  // The list loads afterwards. It has the message, or somebody deleted it since.
  const { outbox, sends, started } = setup();
  const place = { channelId: "a", threadId: "t" };
  outbox.add(place, "one");
  outbox.add({ channelId: "b" }, "elsewhere");
  outbox.add(place, "two");
  await started();
  await sends[0]?.finish(saved("x", "one"));
  await sends[1]?.finish(saved("y", "elsewhere"));
  outbox.forgetSent(place);
  const left = outbox.entries().map((entry) => entry.text);
  expect(left).toEqual(["elsewhere", "two"]);
});

test("replies that no message on the page leads to", async () => {
  const { outbox, sends, started } = setup();
  const reply = (threadId: string) => ({ channelId: "a", threadId });
  const draft = (place: Place, text: string) =>
    outbox.keepDraft(place, { text, alsoInChannel: false });
  const hidden = (shown: string[], open?: string) =>
    hiddenReplies(outbox, "a", new Set(shown), open);
  outbox.add(reply("one"), "first");
  outbox.add(reply("one"), "second");
  outbox.add({ channelId: "a" }, "not a reply");
  await started();
  expect(hidden([])).toEqual([]); // still on their way
  for (const at of [0, 1, 2]) {
    await sends[at]?.finish({ ok: false, message: "No connection." });
    await started();
  }
  draft(reply("one"), "third");
  draft(reply("two"), "fourth");
  draft(reply("three"), "  ");
  draft({ channelId: "a" }, "in the channel");
  draft({ channelId: "b", threadId: "four" }, "elsewhere");

  // One line for each thread. What couldn't be sent comes first.
  const one = { threadId: "one", text: "first", unsent: true };
  const two = { threadId: "two", text: "fourth", unsent: false };
  expect(hidden([])).toEqual([one, two]);
  expect(hidden(["one"])).toEqual([two]);
  expect(hidden([], "two")).toEqual([one]);
});

test("a draft remembers whether it goes to the channel too", () => {
  const { outbox } = setup();
  const place = { channelId: "a", threadId: "t" };
  outbox.keepDraft(place, { text: "hello", alsoInChannel: true });
  expect(outbox.draft(place)).toEqual({ text: "hello", alsoInChannel: true });
  expect(outbox.draft({ channelId: "a" })).toBeUndefined();
  outbox.keepDraft(place, { text: "", alsoInChannel: true });
  expect(outbox.draft(place)?.alsoInChannel).toBe(true);
  outbox.keepDraft(place, { text: "", alsoInChannel: false });
  expect(outbox.draft(place)).toBeUndefined();
});

test("a discarded draft is gone, and the page hears about it", () => {
  const { outbox } = setup();
  const heard = vi.fn();
  outbox.subscribe(heard);
  outbox.keepDraft({ channelId: "7" }, { text: "a", alsoInChannel: false });
  const before = outbox.entries();
  outbox.discardDraft({ channelId: "7" });
  expect(outbox.drafts()).toEqual([]);
  expect(heard).toHaveBeenCalledTimes(1);
  expect(outbox.entries()).not.toBe(before); // React draws again only for a new list
});

test("nothing leaves once the writer's page is closed", async () => {
  const { outbox, sends, started, close } = setup();
  outbox.add({ channelId: "general" }, "one");
  outbox.add({ channelId: "general" }, "two");
  outbox.add({ channelId: "general", threadId: "7" }, "reply");
  await started();
  close();
  await sends[0]?.finish({ ok: false, message: "No connection." });
  outbox.retry(outbox.entries()[0]?.id ?? "");
  outbox.add({ channelId: "app" }, "elsewhere");
  expect(await started()).toEqual(["general one"]);
});

test("what couldn't leave stays, and its writer can send it after coming back", async () => {
  const { outbox, sends, started, close, reopen } = setup();
  outbox.add({ channelId: "general" }, "one");
  outbox.add({ channelId: "general" }, "two");
  await started();
  close();
  await sends[0]?.finish(saved(sends[0].id, "one"));
  await started();
  const two = outbox.entries()[1];
  expect(two?.problem).toBe("This page closed first.");
  reopen();
  outbox.retry(two?.id ?? "");
  expect(await started()).toEqual(["general one", "general two"]);
  expect(sends[1]?.id).toBe(two?.id);
});

test("a reply that wasn't sent shows the names of the people in it", async () => {
  const outbox = createOutbox(
    async () => ({ ok: false, message: "No answer." }),
    () => true,
  );
  const id = "0199a7c2-1f3e-7abc-8def-0123456789ab";
  const place = { channelId: "a", threadId: "t" };
  outbox.add(place, `<@person:${id}> hi`, [{ id, name: "Bo" }]);
  await vi.waitFor(() => expect(outbox.entries()[0]?.problem).toBeDefined());
  const [reply] = hiddenReplies(outbox, "a", new Set(), undefined);
  expect(reply?.text).toBe("@Bo hi");
});

test("files go with their message by their IDs, and go up again if the server cleared them away", async () => {
  let last = 0;
  const requests: unknown[] = [];
  const answers: SendResult[] = [
    { ok: false, message: "Gone.", filesGone: true },
    saved("x", ""),
  ];
  const removed: string[] = [];
  const outbox = createOutbox(
    async ({ id: _, ...message }) => {
      requests.push(message);
      return answers.shift() ?? { ok: false, message: "No." };
    },
    () => true,
    {
      upload: ({ name, size, type }) => ({
        answer: Promise.resolve({
          ok: true,
          file: { id: `f${++last}`, name, size, type },
        }),
        stop: () => {},
      }),
      remove: async (id) => removed.push(id),
      isThere: async () => true,
    },
  );
  const place = { channelId: "general" };
  const settled = () => new Promise((next) => setTimeout(next));
  const { uploads } = outbox;
  if (!uploads) throw new Error("no uploads");

  uploads.add(place, [new File(["a"], "plan.pdf")]);
  await settled();
  // A draft can be only files.
  expect(outbox.drafts()).toEqual([
    { place, text: "", alsoInChannel: false, files: ["plan.pdf"] },
  ]);
  outbox.add(place, "", [], uploads.take(place));
  expect(outbox.drafts()).toEqual([]);
  await settled();
  expect(requests).toEqual([
    { ...place, text: "", files: ["f1"] },
    { ...place, text: "", files: ["f2"] },
  ]);
  expect(outbox.entries()[0]?.sent).toBeDefined();

  // One that couldn't be sent keeps its files until it's discarded.
  uploads.add(place, [new File(["a"], "two.pdf")]);
  await settled();
  outbox.add(place, "look", [], uploads.take(place));
  await settled();
  const [, second] = outbox.entries();
  expect(second).toMatchObject({
    problem: "No.",
    files: [{ name: "two.pdf" }],
  });
  expect(removed).toEqual([]);
  outbox.remove(second?.id ?? "");
  expect(removed).toEqual(["f3"]);

  uploads.add(place, [new File(["a"], "three.pdf")]);
  await settled();
  outbox.discardDraft(place);
  expect(outbox.draft(place)).toBeUndefined();
  expect(removed).toEqual(["f3", "f4"]);
});

test("if the agent can't answer any more, trying again sends only the message", async () => {
  const asks: unknown[] = [];
  const outbox = createOutbox(
    async ({ ask, id, text }) => {
      asks.push(ask);
      return ask
        ? { ok: false, message: "No.", askRefused: true }
        : saved(id, text);
    },
    () => true,
  );
  const ask = { agentId: "a", projectId: "p", computerId: "c" };
  outbox.add({ channelId: "general" }, "where?", [], [], ask);
  await vi.waitFor(() =>
    expect(outbox.entries()[0]?.problem).toBe(
      "The agent can't answer here any more. Try again to send only your message.",
    ),
  );
  outbox.retry(outbox.entries()[0]?.id ?? "");
  await vi.waitFor(() => expect(outbox.entries()[0]?.sent).toBeDefined());
  expect(asks).toEqual([ask, undefined]);
});

const away: SendResult = { ok: false, message: "Away.", unreachable: true };
const settled = () => new Promise((next) => setTimeout(next));

test("without a connection, messages wait and then go out by themselves, in order", async () => {
  vi.useFakeTimers();
  try {
    let isBack = false;
    const sent: string[] = [];
    const outbox = createOutbox(
      async ({ id, text }) => {
        if (!isBack) return away;
        sent.push(`${text} ${id}`);
        return saved(id, text);
      },
      () => true,
    );
    const texts = ["one", "two", "three"];
    for (const text of texts) outbox.add({ channelId: "general" }, text);
    outbox.add({ channelId: "app" }, "elsewhere");
    await vi.advanceTimersByTimeAsync(60_000);
    const waiting = outbox.entries();
    expect(waiting.map(({ problem }) => problem)).toEqual(
      Array(4).fill(waitsForServer),
    );
    outbox.remove(waiting[1]?.id ?? ""); // changed their mind
    isBack = true;
    await vi.advanceTimersByTimeAsync(15_000);
    expect(sent.filter((one) => !one.startsWith("else"))).toEqual([
      `one ${waiting[0]?.id}`,
      `three ${waiting[2]?.id}`,
    ]);
    expect(outbox.entries().every((one) => one.sent && !one.problem)).toBe(
      true,
    );
    await vi.advanceTimersByTimeAsync(60_000);
    expect(sent).toHaveLength(3); // and only once
  } finally {
    vi.useRealTimers();
  }
});

test("what the server refuses waits for its writer, and holds up nothing", async () => {
  const outbox = createOutbox(
    async ({ id, text }) =>
      text === "no" ? { ok: false, message: "Refused." } : saved(id, text),
    () => true,
  );
  outbox.add({ channelId: "general" }, "no");
  outbox.add({ channelId: "general" }, "yes");
  await settled();
  outbox.wake();
  await settled();
  expect(outbox.entries()[0]?.problem).toBe("Refused.");
  expect(outbox.entries()[1]?.sent).toBeDefined();
});

test("a reload loses nothing that isn't sent, and only its writer gets it", async () => {
  const storage = memory();
  const kept = createRemembered(memory, () => storage);
  let isKept = true;
  const open = (who: string, send: () => Promise<SendResult>) =>
    createOutbox(
      send,
      () => true,
      undefined,
      createKeeper({ accountId: who, workspaceId: "w" }, () => isKept, kept),
    );
  const place = { channelId: "general" };
  const old = open("bo", () => new Promise(() => {})); // no answer ever comes
  old.add(place, "one");
  old.add({ ...place, threadId: "t" }, "two");
  old.keepDraft(place, { text: "half a", alsoInChannel: false });
  const ids = old.entries().map(({ id }) => id);

  expect(open("ana", async () => away).entries()).toEqual([]);
  const now = open("bo", async () => saved("x", "x"));
  expect(now.draft(place)?.text).toBe("half a");
  expect(now.entries().map(({ id }) => id)).toEqual(ids);
  now.wake();
  await settled();
  expect(now.entries().every(({ sent }) => sent)).toBe(true);
  now.keepDraft(place, { text: "", alsoInChannel: false });
  expect(storage.length).toBe(0);

  // After signing out, a late answer doesn't bring anything back.
  now.keepDraft(place, { text: "secret", alsoInChannel: false });
  isKept = false;
  kept.forget(() => true);
  now.keepDraft(place, { text: "secret 2", alsoInChannel: false });
  expect(storage.length).toBe(0);
});

test("a message from long ago doesn't go out by itself", async () => {
  const storage = memory();
  const kept = createRemembered(memory, () => storage);
  const keeper = createKeeper(
    { accountId: "bo", workspaceId: "w" },
    () => true,
    kept,
  );
  const general = { channelId: "general" };
  keeper.write({
    entries: [{ ...general, id: "1", text: "Lunch?", writtenAt: 1 }],
    drafts: [],
    waiting: [],
  });
  const send = vi.fn(async () => saved("1", "Lunch?"));
  const outbox = createOutbox(send, () => true, undefined, keeper);
  outbox.wake();
  await settled();
  expect(send).not.toHaveBeenCalled();
  expect(outbox.entries()[0]?.problem).toMatch(/12 hours/);
  outbox.retry("1");
  await settled();
  expect(outbox.entries()[0]?.sent).toBeDefined();
});

test("only a successful send is announced, once even if it arrived live first", async () => {
  const { outbox, sends, started } = setup();
  const said = vi.fn();
  const stop = outbox.onSent(said);
  outbox.add({ channelId: "general", threadId: "t" }, "one");
  await started();
  await sends[0]?.finish({ ok: false, message: "No connection." });
  expect(said).not.toHaveBeenCalled();
  const id = sends[0]?.id ?? "";
  outbox.retry(id);
  await started();
  outbox.arrived(id);
  expect(said).toHaveBeenCalledOnce();
  await sends[1]?.finish(saved(id, "one"));
  expect(said).toHaveBeenCalledOnce();
  outbox.add({ channelId: "general" }, "two");
  await started();
  const next = sends[2]?.id ?? "";
  await sends[2]?.finish(saved(next, "two"));
  outbox.arrived(next);
  expect(said).toHaveBeenCalledTimes(2);
  stop();
});

test("edits survive a reload separately from drafts and only in their own place", () => {
  const tab = memory();
  const store = createRemembered(memory, () => tab);
  const open = (accountId = "ana") =>
    createOutbox(
      async () => away,
      () => true,
      undefined,
      createKeeper({ accountId, workspaceId: "w" }, () => true, store),
    );
  const place = { channelId: "general", threadId: "t" };
  const original = {
    id: "m",
    number: 2,
    author: { id: "ana", name: "Ana" },
    text: "Hi",
    sentAt: "2027-01-02T09:12:00Z",
  };
  const edit = {
    place,
    original,
    seen: "Hi",
    text: "Hi @Bo",
    names: [{ start: 3, name: "Bo", id: "bo" }],
  };
  const old = open();
  old.keepDraft(place, { text: "Reply", alsoInChannel: false });
  old.keepEdit(edit);
  expect(open("bo").edits()).toEqual([]);
  const now = open();
  expect(now.edit(place, "m")).toEqual(edit);
  expect(now.edit({ channelId: "general" }, "m")).toBeUndefined();
  expect(now.draft(place)?.text).toBe("Reply");
  const first = now.edit(place, "m");
  now.keepEdit({ ...edit, text: "Hi @Bo!" });
  now.clearEdits((one) => one === first);
  expect(open().edit(place, "m")?.text).toBe("Hi @Bo!");
  now.discardDraft(place);
  now.clearEdits((one) => one.place.channelId === "general");
  expect(tab.length).toBe(0);
});

test("a missing thread still leads to its unfinished edit", () => {
  const { outbox } = setup();
  const place = { channelId: "a", threadId: "t" };
  const original = {
    id: "m",
    number: 2,
    author: { id: "1", name: "Ana" },
    text: "Hi",
    sentAt: "2027-01-02T09:12:00Z",
  };
  outbox.keepEdit({ place, original, seen: "Hi", text: "Better", names: [] });
  expect(hiddenReplies(outbox, "a", new Set(), undefined)).toMatchObject([
    { threadId: "t", text: "Better" },
  ]);
  expect(hiddenReplies(outbox, "a", new Set(), "t")).toEqual([]);
});

test.each(["America/Los_Angeles", "Pacific/Kiritimati", "Asia/Kolkata"])(
  "a waiting message ages by elapsed hours in %s",
  async (zone) => {
    vi.stubEnv("TZ", zone);
    vi.useFakeTimers({ now: new Date(2024, 10, 3) });
    try {
      const outbox = createOutbox(
        async () => away,
        () => true,
      );
      outbox.add({ channelId: "1" }, "Hello");
      await vi.advanceTimersByTimeAsync(0);
      vi.setSystemTime(Date.now() + 12 * 3_600_000 + 1);
      outbox.wake();
      await vi.advanceTimersByTimeAsync(0);
      expect(outbox.entries()[0]?.problem).toBe(
        "It was written more than 12 hours ago.",
      );
    } finally {
      vi.useRealTimers();
      vi.unstubAllEnvs();
    }
  },
);

test("after a night with the page open, only newer messages go out by themselves", async () => {
  vi.useFakeTimers();
  try {
    const general = { channelId: "general" };
    const sent: string[] = [];
    let online = false;
    const outbox = createOutbox(
      async ({ id, text }) => {
        if (!online) return away;
        sent.push(text);
        return saved(id, text);
      },
      () => true,
    );
    outbox.add(general, "Yesterday");
    await vi.advanceTimersByTimeAsync(1);
    outbox.add(general, "First");
    outbox.add(general, "Second");
    await vi.advanceTimersByTimeAsync(0);
    expect(outbox.entries().every((one) => one.waits)).toBe(true);

    vi.setSystemTime(Date.now() + 12 * 60 * 60 * 1000);
    online = true;
    outbox.wake();
    await vi.advanceTimersByTimeAsync(0);
    expect(sent).toEqual(["First", "Second"]);
    const [old] = outbox.entries();
    expect(old?.problem).toBe("It was written more than 12 hours ago.");
    expect(old?.waits).toBeUndefined();

    outbox.retry(old?.id ?? "");
    await vi.advanceTimersByTimeAsync(0);
    expect(sent).toEqual(["First", "Second", "Yesterday"]);
  } finally {
    vi.useRealTimers();
  }
});

test("trying one waiting message again doesn't send another old one", async () => {
  vi.useFakeTimers();
  try {
    const send = vi.fn(async (): Promise<SendResult> => away);
    const outbox = createOutbox(send, () => true);
    outbox.add({ channelId: "general" }, "One");
    outbox.add({ channelId: "general" }, "Two");
    await vi.advanceTimersByTimeAsync(0);
    vi.setSystemTime(Date.now() + 13 * 60 * 60 * 1000);
    const id = outbox.entries()[1]?.id ?? "";
    send.mockResolvedValue(saved(id, "Two"));
    outbox.retry(id);
    await vi.advanceTimersByTimeAsync(0);
    expect(outbox.entries()[0]?.problem).toMatch(/12 hours/);
    expect(outbox.entries()[1]?.sent?.id).toBe(id);
  } finally {
    vi.useRealTimers();
  }
});

test("a confirmed send without a readable copy leaves the queue and asks for history", async () => {
  const send = vi.fn(
    async (): Promise<SendResult> => ({
      ok: false,
      message: "Unexpected second send",
    }),
  );
  send.mockResolvedValueOnce({ ok: true, message: undefined });
  const outbox = createOutbox(send, () => true);
  const sent = vi.fn();
  outbox.onSent(sent);
  outbox.add({ channelId: "general" }, "one");
  await vi.waitFor(() => expect(sent).toHaveBeenCalledOnce());
  expect(send).toHaveBeenCalledOnce();
  expect(sent).toHaveBeenCalledWith(
    expect.objectContaining({ channelId: "general" }),
  );
  expect(outbox.entries()).toEqual([]);
});

test("a reply queued behind a slow send still needs permission after two weeks", async () => {
  const { outbox, sends, started } = setup();
  const clock = vi.spyOn(Date, "now");
  try {
    outbox.add({ channelId: "general" }, "First");
    outbox.add({ channelId: "general", threadId: "t" }, "Still today?");
    clock.mockReturnValue(Date.now() + 14 * 86_400_000);
    await sends[0]?.finish(saved("first", "First"));
    expect(await started()).toEqual(["general First"]);
    const reply = outbox.entries()[1];
    expect(reply?.problem).toMatch(/12 hours/);
    outbox.retry(reply?.id ?? "");
    expect(await started()).toEqual([
      "general First",
      "general t Still today?",
    ]);
  } finally {
    clock.mockRestore();
  }
});

test("a replacement upload that took two weeks cannot send the message", async () => {
  vi.useFakeTimers();
  try {
    let uploads = 0;
    const send = vi.fn(
      async (): Promise<SendResult> => ({
        ok: false,
        message: "Gone",
        filesGone: true,
      }),
    );
    const box = createOutbox(send, () => true, {
      upload: ({ name, size, type }) => {
        if (++uploads === 2) vi.setSystemTime(Date.now() + 14 * 86_400_000);
        return {
          answer: Promise.resolve({
            ok: true,
            file: { id: String(uploads), name, size, type },
          }),
          stop: () => {},
        };
      },
      remove: async () => {},
      isThere: async () => true,
    });
    const place = { channelId: "general" };
    box.uploads?.add(place, [new File(["a"], "plan.pdf")]);
    await vi.advanceTimersByTimeAsync(0);
    box.add(place, "Today", [], box.uploads?.take(place));
    await vi.advanceTimersByTimeAsync(0);
    expect(send).toHaveBeenCalledTimes(1);
    expect(box.entries()[0]?.problem).toMatch(/12 hours/);
    expect(box.entries()[0]?.files?.[0]?.saved?.id).toBe("2");
  } finally {
    vi.useRealTimers();
  }
});
