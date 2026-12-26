import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { expect, test } from "vitest";
import { MessageList } from "./MessageList";
import type { History, Message } from "./messages";
import { createOutbox, type Outgoing, waitsForServer } from "./outbox";
import { unreachable } from "./replies";
import { WriteBox } from "./WriteBox";

const outbox = createOutbox(
  async () => ({ ok: false, message: "" }),
  () => true,
);
const message: Message = {
  id: "m",
  number: 1,
  author: { id: "1", name: "Ana" },
  text: "Hello",
  sentAt: "2027-01-02T09:12:00Z",
};
const history: History = { ok: true, messages: [message], earlier: false };
const nothing: History = { ok: true, messages: [], earlier: false };
type Props = Partial<Parameters<typeof MessageList>[0]>;
const list = (change: Props) =>
  renderToStaticMarkup(
    createElement(MessageList, {
      history,
      waiting: [],
      me: "1",
      myName: "Ana",
      outbox,
      loading: false,
      problem: "",
      onEarlier: () => {},
      earlierLabel: "Show earlier messages",
      row: ({ text }: Message) => text,
      ...change,
    }),
  );
const entry: Outgoing = { id: "o", channelId: "7", text: "On my way" };

test("loading a channel or thread keeps unsent messages in view", () => {
  for (const inThread of [false, true]) {
    const html = list({
      history: undefined,
      loading: true,
      waiting: [entry],
      inThread,
    });
    expect(html).toContain('role="status"');
    expect(html).toContain("On my way");
  }
});

test("an empty channel says how to start", () => {
  const empty = "The first one can be a question, a problem or a plan.";
  const html = list({ history: nothing, empty });
  expect(html).toMatch(/<h3[^>]*>No messages yet<\/h3>/);
  expect(html).toContain(empty);
  // Not while anything is there, on its way or still loading. A thread says nothing.
  const others: Props[] = [
    { empty },
    { empty, history: nothing, waiting: [entry] },
    { empty, history: undefined },
    { empty, history: { ...nothing, earlier: true } },
    { history: nothing },
  ];
  for (const change of others)
    expect(list(change)).not.toContain("No messages yet");
});

test("a message on its way looks like the writer's other messages", () => {
  const html = list({ waiting: [entry], myName: "Bo" });
  expect(html).toMatch(/w-sign[^>]*>B<.*<strong>Bo<\/strong>.*On my way/);
  expect(html).toContain("Sending…");
});

test("a lost answer leaves delivery open and explains how to retry", () => {
  const html = list({ waiting: [{ ...entry, problem: unreachable }] });
  expect(html).toMatch(
    /role="alert".*No reply from the server. Your message may have been sent. Try again/,
  );
  expect(html).toContain("post it twice.");
  expect(html).not.toContain("Not sent.");
});

test("a message that waits for the connection doesn't claim that it wasn't sent", () => {
  const waits = { ...entry, problem: waitsForServer, waits: true as const };
  const html = list({ waiting: [waits] });
  expect(html).toContain("goes out by itself");
  expect(html).not.toContain("Not sent.");
});

test("what wasn't sent says why, and can be tried again or discarded", () => {
  const html = list({ waiting: [{ ...entry, problem: "No connection." }] });
  expect(html).toMatch(
    /w-note-problem" role="alert".*Not sent\. No connection\./,
  );
  expect(html).toMatch(/class="w-button"[^>]*>Try again</);
  expect(html).toMatch(/class="w-button"[^>]*>Discard</);
  expect(html).not.toContain("Sending…");
  expect(list({ waiting: [entry] })).toContain("Sending…");
});

test("earlier messages come with a button, or a reason why not", () => {
  const html = list({
    history: { ...history, earlier: true },
    loading: true,
    problem: "No connection.",
  });
  expect(html).toMatch(
    /class="w-button"[^>]*aria-disabled="true"[^>]*>Show earlier|aria-disabled="true"[^>]*class="w-button"[^>]*>Show earlier/,
  );
  expect(html).not.toContain("w-state");
  expect(html).toMatch(/w-note-problem" role="alert".*No connection\./);
});

test("the box to write in looks like the other fields, with one main button", () => {
  const html = renderToStaticMarkup(
    createElement(WriteBox, {
      place: { channelId: "7" },
      label: "Message #app",
      outbox,
    }),
  );
  expect(html).toMatch(/<textarea[^>]*class="w-field-input"/);
  expect(html).toMatch(
    /type="submit" [^>]*class="w-button w-button-main">Send</,
  );
});

test("retry and discard name each failed message by its start or files", () => {
  const failed = { ...entry, problem: unreachable };
  const file = {
    key: "1",
    name: "plan.txt",
    size: 4,
    type: "text/plain",
    state: "ready" as const,
    done: 1,
  };
  const html = list({
    waiting: [
      { ...failed, text: `On my way ${"soon ".repeat(100)}` },
      { ...failed, id: "p", text: "", files: [file] },
    ],
  });
  for (const action of ["Try again", "Discard"]) {
    const start = `aria-label="${action}: `;
    expect(html).toContain(`${start}On my way`);
    expect(html).not.toContain(`${start}On my way ${"soon ".repeat(20)}`);
    expect(html).toContain(`${start}plan.txt"`);
  }
});
