import { expect, test, vi } from "vitest";
import {
  createLinks,
  isAt,
  type LinkedResult,
  messagePath,
  readPlace,
} from "./links";

const id = (n: number) =>
  `00000000-0000-4000-8000-${String(n).padStart(12, "0")}`;
const origin = "https://chat.example.com";
const base = `/w/${id(1)}`;
const [channelId, threadId, messageId] = [id(2), id(3), id(4)];
const read = (address: string) => readPlace(address, origin, base);

test("the address of a message leads back to it", () => {
  const first = messagePath(channelId, { id: messageId });
  expect(read(`${origin}${base}/${first}`)).toEqual({
    kind: "message",
    id: messageId,
    channelId,
    threadId: undefined,
    path: `${base}/c/${channelId}?message=${messageId}`,
  });
  const reply = messagePath(channelId, { id: messageId, threadId });
  expect(read(`${origin}${base}/${reply}`)).toMatchObject({
    id: messageId,
    threadId,
    path: `${base}/c/${channelId}/t/${threadId}?message=${messageId}`,
  });
  // The address of an open thread, from before messages had their own.
  expect(read(`${origin}${base}/c/${channelId}/t/${threadId}`)).toMatchObject({
    id: threadId,
    threadId,
  });
});

test("the address of a ticket, on its own page or beside the board", () => {
  const ticket = { kind: "ticket", id: id(6), projectId: id(5) };
  for (const path of [
    `p/${id(5)}/t/${id(6)}`,
    `p/${id(5)}/board/t/${id(6)}?label=x`,
  ])
    expect(read(`${origin}${base}/${path}`)).toEqual({
      ...ticket,
      path: `${base}/${path}`,
    });
});

test("any other address is an ordinary link", () => {
  const path = `${base}/${messagePath(channelId, { id: messageId })}`;
  expect(read(origin + path)).toBeDefined();
  for (const address of [
    `http://chat.example.com${path}`,
    `https://chat.example.com:8443${path}`,
    `https://chat.example.com.evil.example${path}`,
    `https://evil.chat.example.com${path}`,
    `https://ana@chat.example.com${path}`,
    `https://chat.example.com@evil.example${path}`,
    `${origin}${path.replace(base, `/w/${id(9)}`)}`,
    `${origin}${path}#more`,
    `${origin}${path}&more=1`,
    `${origin}${path}x`,
    `${origin}/more${path}`,
    `${origin}${base}/c/${channelId}`,
    `${origin}${base}/c/${channelId}?message=latest`,
    `${origin}${base}/members`,
    `mailto:ana@chat.example.com`,
    "no address",
  ])
    expect(read(address), address).toBeUndefined();
});

test("a message is only where its address says", () => {
  const at = { channelId, threadId: undefined };
  expect(isAt({ id: messageId, channelId }, at)).toBe(true);
  expect(isAt({ id: messageId, channelId: id(9) }, at)).toBe(false);
  expect(isAt({ id: messageId, channelId, threadId }, at)).toBe(false);
  const inThread = { channelId, threadId };
  expect(isAt({ id: messageId, channelId, threadId }, inThread)).toBe(true);
  expect(isAt({ id: threadId, channelId }, inThread)).toBe(true);
  expect(isAt({ id: messageId, channelId }, inThread)).toBe(false);
});

test("asks once for all links, and forgets what the person can no longer see", async () => {
  vi.useFakeTimers();
  const answer: { now: LinkedResult } = {
    now: { ok: true, messages: [{ id: "a", channelId }], tickets: [] },
  };
  const ask = vi.fn(async (_m: string[], _t: string[]) => answer.now);
  const links = createLinks(ask);
  links.want(["message a", "ticket b"]);
  links.want(["message a", "message c"]);
  await vi.advanceTimersByTimeAsync(0);
  expect(ask.mock.calls).toEqual([[["a", "c"], ["b"]]]);
  expect([...links.current().keys()]).toEqual(["message a"]);

  answer.now = {
    ok: true,
    messages: [{ id: "a", channelId, deleted: true }],
    tickets: [],
  };
  links.reloadMessage("a");
  await vi.advanceTimersByTimeAsync(0);
  expect(ask).toHaveBeenLastCalledWith(["a"], []);
  expect(links.current().get("message a")).toMatchObject({
    message: { deleted: true },
  });

  answer.now = { ok: true, messages: [], tickets: [] };
  links.again();
  await vi.advanceTimersByTimeAsync(0);
  expect(links.current().size).toBe(0);
  vi.useRealTimers();
});

test("links copied in the Mac app follow the workspace to its server", () => {
  for (const path of [
    messagePath(channelId, { id: messageId, threadId }),
    `p/${id(5)}/t/${id(6)}`,
  ]) {
    const local = "http://127.0.0.1:8470";
    const here = `${base}/${path}`;
    expect(read(local + here)).toEqual(read(origin + here));
    expect(read(local + here.replace(base, `/w/${id(9)}`))).toBeUndefined();
    expect(read(`http://127.0.0.1:9000${here}`)).toBeUndefined();
    expect(read(`http://127.0.0.1:8470.example.com${here}`)).toBeUndefined();
  }
});
