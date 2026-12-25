import { expect, test, vi } from "vitest";
import type { Message, MessageResult, SendResult } from "./messages";
import { belongsTo, createOutbox, hiddenReplies, type Place } from "./outbox";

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
