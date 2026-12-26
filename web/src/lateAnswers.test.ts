import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { expect, test, vi } from "vitest";
import type { Channel } from "./channels";
import type { Thread } from "./messages";
import { createSummaries } from "./summaries";
import { useNewSummary, useThreadSummary } from "./ThreadSummary";
import { useThreadTicket } from "./ThreadTicket";
import { createThreadDrafts } from "./threadDrafts";

vi.mock("react", async (original) => ({
  ...(await original<typeof import("react")>()),
  useSyncExternalStore: (_subscribe: unknown, snapshot: () => unknown) =>
    snapshot(),
}));
vi.mock("./useAnswer", () => ({
  useAnswer: () => [{ ok: true, taken: false }],
}));

const service = { serviceId: "s", service: "Example", model: "small" };
const place = { channelId: "app", messageId: "1" };
const form = { id: "a", projectId: "p", title: "Mine", ownTitle: true };
const problem = "Someone deleted a message while the AI read it.";
const thread: Thread = {
  ok: true,
  first: {
    id: "1",
    number: 1,
    author: { id: "a", name: "Ana" },
    text: "Hi",
    sentAt: "2027-01-01T00:00:00Z",
  },
  messages: [],
  earlier: false,
  following: false,
};
const channel = { id: "app", name: "app" } as Channel;

function SummaryTop({
  summaries,
}: {
  summaries: ReturnType<typeof createSummaries>;
}) {
  return useThreadSummary({
    help: { summaries, service, onStale: vi.fn() },
    channel,
    threadId: "1",
    onJump: vi.fn(),
    thread,
  });
}

function NewTop({
  summaries,
}: {
  summaries: ReturnType<typeof createSummaries>;
}) {
  return useNewSummary({
    help: { summaries, service, onStale: vi.fn() },
    channel,
    fresh: undefined,
    onJump: vi.fn(),
  });
}

function TicketTop({
  drafts,
}: {
  drafts: ReturnType<typeof createThreadDrafts>;
}) {
  type Props = Parameters<typeof useThreadTicket>[0];
  return useThreadTicket({
    drafts,
    service,
    thread: place,
    channels: [channel],
    loaded: { ...thread, first: { ...thread.first, deleted: true } },
    base: "/w",
    onStale: vi.fn(),
    projects: { ok: true, projects: [] },
    members: {} as Props["members"],
    inside: vi.fn(),
    api: {} as Props["api"],
    live: {} as Props["live"],
  }).ticket;
}

test("deleting the only reply leaves the reason, and a button that closes it", async () => {
  const summaries = createSummaries(async () => ({
    ok: false,
    message: problem,
  }));
  await summaries.ask(
    { id: "1", channelId: "app", count: "2 messages", messages: [] },
    service,
  );
  const text = renderToStaticMarkup(createElement(SummaryTop, { summaries }));
  expect(text).toContain(problem);
  expect(text).toContain("Hide problem");
  expect(text).not.toContain("Try again");
});

test("deleting the first message leaves the reason the draft is missing", async () => {
  const drafts = createThreadDrafts(async () => ({
    ok: false,
    message: problem,
  }));
  await drafts.ask(place, form, service, "2 messages", []);
  const text = renderToStaticMarkup(createElement(TicketTop, { drafts }));
  expect(text).toContain(problem);
  expect(text).not.toContain("Draft with AI");
});

test("a paid draft can still be copied after the first message is deleted", () => {
  const drafts = createThreadDrafts(vi.fn());
  const from = { ...service, messages: 2, sentMessages: 2 };
  const drafted = {
    description: "Old cards fail",
    priority: "high" as const,
    labelIds: [],
    from,
  };
  drafts.keep("1", { ...form, drafted });
  const text = renderToStaticMarkup(createElement(TicketTop, { drafts }));
  expect(text).toContain("The first message is gone");
  expect(text).toContain("Old cards fail");
});

test("a channel's reason has no retry once nothing is new", async () => {
  const summaries = createSummaries(async () => ({
    ok: false,
    message: "Busy",
  }));
  await summaries.ask(
    {
      id: "app",
      channelId: "app",
      count: "5 messages",
      messages: [],
      after: 1,
    },
    service,
  );
  const text = renderToStaticMarkup(createElement(NewTop, { summaries }));
  expect(text).toContain("Busy");
  expect(text).toContain("Hide problem");
  expect(text).not.toContain("Try again");
});
