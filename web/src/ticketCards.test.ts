import { afterEach, beforeEach, expect, test, vi } from "vitest";
import type { Project } from "./projects";
import { createTicketCards, splitNames } from "./ticketCards";
import type { Ticket, TicketList } from "./tickets";

const project = (prefix: string): Project => ({
  id: `project ${prefix}`,
  name: prefix,
  prefix,
  homeChannelId: `home of ${prefix}`,
});
const ticket = (prefix: string, number: number, version = 1): Ticket => ({
  id: `${prefix} ${number}`,
  projectId: `project ${prefix}`,
  number,
  title: `Version ${version}`,
  description: "",
  status: "todo",
  priority: "none",
  creator: { id: "b", name: "Bo" },
  createdAt: "2026-12-24T10:00:00Z",
  channelId: "c",
  threadId: "m",
  version,
  descriptionVersion: 1,
  place: "n",
});

function setup() {
  const server = { answer: { ok: true, tickets: [] } as TicketList };
  const ask = vi.fn(async (_names: string[]) => server.answer);
  const cards = createTicketCards(ask);
  const asked = () => ask.mock.calls.splice(0).map(([names]) => names);
  const shown = () =>
    [...cards.current()].map(([name, { title }]) => [name, title]);
  return { server, cards, asked, shown };
}
const settle = () => vi.advanceTimersByTimeAsync(0);

beforeEach(() => void vi.useFakeTimers());
afterEach(() => void vi.useRealTimers());

test("the names of tickets in a text", () => {
  const names = (text: string) => splitNames(text).filter((_, i) => i % 2);
  const text = "APP-12, see (WEB-3) or SHOP-1!";
  expect(names(text)).toEqual(["APP-12", "WEB-3", "SHOP-1"]);
  expect(splitNames(text).join("")).toBe(text);
  for (const other of [
    "app-12 APP-0 APP-012 A-1 TOOLONG-1 APP-1x X-APP-1 APP-1-B",
    "APP-1234567890 https://example.com/APP-1 a_APP-1",
  ])
    expect(splitNames(other)).toEqual([other]);
});

test("asks once for all messages, and only for projects that the person can see", async () => {
  const { server, cards, asked, shown } = setup();
  server.answer = { ok: true, tickets: [ticket("APP", 1)] };
  cards.want(["APP-1", "HIDE-1"]);
  cards.want(["APP-1", "APP-2"]);
  await settle();
  expect(asked()).toEqual([]); // it doesn't know the projects yet
  cards.setProjects([project("APP")]);
  await settle();
  expect(asked()).toEqual([["APP-1", "APP-2"]]);
  expect(shown()).toEqual([["APP-1", "Version 1"]]);
});

test("follows changes, and forgets what nobody shows or may see", async () => {
  const { server, cards, asked, shown } = setup();
  cards.setProjects([project("APP"), project("WEB")]);
  server.answer = { ok: true, tickets: [ticket("APP", 1), ticket("WEB", 1)] };
  const drop = cards.want(["APP-1"]);
  cards.want(["WEB-1"]);
  await settle();
  expect(asked()).toEqual([["APP-1", "WEB-1"]]);

  server.answer = { ok: true, tickets: [ticket("WEB", 1, 2)] };
  cards.reload("home of WEB");
  await settle();
  expect(asked()).toEqual([["WEB-1"]]);
  expect(shown()).toEqual([
    ["APP-1", "Version 1"],
    ["WEB-1", "Version 2"],
  ]);

  cards.setProjects([project("APP")]); // before any answer
  expect(shown()).toEqual([["APP-1", "Version 1"]]);
  drop();
  expect(shown()).toEqual([]);
});

test("a change during a question is asked for again, and so is a failed question", async () => {
  const { server, cards, asked, shown } = setup();
  cards.setProjects([project("APP")]);
  server.answer = { ok: false, message: "no" };
  cards.want(["APP-1"]);
  await settle();
  expect(asked()).toHaveLength(1);
  server.answer = { ok: true, tickets: [ticket("APP", 1)] };
  await vi.advanceTimersByTimeAsync(3000);
  expect(asked()).toHaveLength(1);
  expect(shown()).toHaveLength(1);

  cards.reload();
  await Promise.resolve();
  cards.reload();
  await settle();
  expect(asked()).toHaveLength(2);

  server.answer = { ok: true, tickets: [] }; // the person can't see it any more
  cards.reload();
  await settle();
  expect(shown()).toEqual([]);
});
