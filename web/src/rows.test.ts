import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { MemoryRouter } from "react-router";
import { expect, test } from "vitest";
import { KeptEdit } from "./KeptText";
import { MessageRow } from "./MessageRow";
import type { Message } from "./messages";
import { createOutbox } from "./outbox";
import { WriteBox } from "./WriteBox";

const message: Message = {
  id: "m",
  number: 1,
  author: { id: "1", name: "Ana" },
  text: "Hello",
  sentAt: "2027-01-02T09:12:00Z",
};
const nothing = async () => ({ ok: false, message: "" }) as const;
type Row = Partial<Parameters<typeof MessageRow>[0]>;
const row = (change: Partial<Message> = {}, more: Row = {}) =>
  renderToStaticMarkup(
    createElement(
      MemoryRouter,
      null,
      createElement(MessageRow, {
        message: { ...message, ...change },
        mine: true,
        owner: false,
        readOnly: false,
        me: "1",
        channelId: "7",
        canReact: false,
        onReact: nothing,
        onEdit: nothing,
        onHold: () => {},
        onEdited: () => {},
        onDelete: nothing,
        onDeleted: () => {},
        ...more,
      }),
    ),
  );
const thread = {
  canReply: true,
  unsent: false,
  linkTo: (id: string) => ({ to: `/t/${id}` }),
};

test("a message in a channel leads to its thread", () => {
  expect(row({}, { thread })).toContain('<a href="/t/m"');
  expect(row({}, { thread })).toContain(">Reply</a>");
  expect(row()).not.toContain("<a");
  const readers = { thread: { ...thread, canReply: false } };
  expect(row({}, readers)).not.toContain("<a");
  expect(row({ replyCount: 2 }, readers)).toContain(">2 replies</a>");
  // Other people's messages can't be changed, but they can be answered.
  const others = row({}, { thread, mine: false });
  expect(others).not.toMatch(/>(Edit|Delete)</);
  expect(others).toContain(">Reply</a>");
});

test("a reply in the channel leads to the thread it came from", () => {
  const html = row({ threadId: "first", alsoInChannel: true }, { thread });
  expect(html).toContain('<a href="/t/first"');
  expect(html).toContain(">Replied in a thread</a>");
  expect(html).not.toContain(">Reply</a>");
});

test("a deleted message keeps its thread, and can't be changed", () => {
  const html = row({ text: "", deleted: true, replyCount: 1 }, { thread });
  expect(html).toContain("Message deleted");
  expect(html).toContain(">1 reply</a>");
  expect(html).not.toContain("<button");
  expect(html).not.toContain(">Reply</a>");
});

const keptEdit = (text: string) =>
  renderToStaticMarkup(
    createElement(KeptEdit, { original: "Hello", text, onDiscard: () => {} }),
  );

test("a deleted edit offers a copy and explains why it can't be saved", () => {
  const html = keptEdit("Hello again");
  expect(html).toContain("This message was deleted while");
  expect(html).toMatch(/>Copy<span[^>]*> the text</);
  expect(html).toContain("Discard my text");
});

test("a deleted edit says nothing when the original text is back", () => {
  expect(keptEdit("Hello")).toBe("");
});

const reactions = [
  { emoji: "👍", people: [{ id: "1", name: "Ana" }] },
  { emoji: "🎉", people: [{ id: "2", name: "Bo" }] },
];

test("reactions say who chose them, and which are yours", () => {
  const html = row({ reactions }, { canReact: true });
  expect(html).toContain('aria-pressed="true" aria-label="👍 You"');
  expect(html).toContain('aria-pressed="false" aria-label="🎉 Bo"');
  expect(html).not.toContain("aria-disabled");
  expect(html).toContain(">React</button>");
});

test("someone who can't react still learns who did", () => {
  const html = row({ reactions }, { mine: false });
  expect(html).toContain('aria-label="🎉 Bo"');
  expect(html.match(/aria-disabled="true"/g)).toHaveLength(2);
  expect(html).not.toContain(">React</button>");
});

test("nobody reacts to a deleted message", () => {
  const deleted = { text: "", deleted: true, replyCount: 1 };
  expect(row(deleted, { canReact: true })).not.toContain("<button");
});

test("the channel says that a reply wasn't sent", () => {
  const unsent = { thread: { ...thread, unsent: true } };
  expect(row({}, unsent)).toContain("Your reply wasn&#x27;t sent");
  expect(row({}, { thread })).not.toContain("sent</a>");
});

test("the box keeps a separate draft for a thread, and can send to the channel too", () => {
  const outbox = createOutbox(nothing, () => true);
  const inThread = { channelId: "7", threadId: "t" };
  outbox.keepDraft(
    { channelId: "7" },
    { text: "for all", alsoInChannel: false },
  );
  outbox.keepDraft(inThread, { text: "for the thread", alsoInChannel: true });
  const box = (props: object) =>
    renderToStaticMarkup(
      createElement(WriteBox, {
        place: { channelId: "7" },
        label: "Message #app",
        outbox,
        ...props,
      }),
    );
  expect(box({})).toContain(">for all</textarea>");
  expect(box({})).not.toContain("checkbox");
  const reply = box({
    place: inThread,
    alsoLabel: "Also send to #app",
  });
  expect(reply).toContain(">for the thread</textarea>");
  expect(reply).toContain("Also send to #app");
  expect(reply).toMatch(/type="checkbox" checked=""/);
});

test("the channel says where replies are new, in words", () => {
  const news = { thread: { ...thread, unread: true } };
  expect(row({ replyCount: 1 }, news)).toContain(">New</span>");
  expect(row({ replyCount: 1 }, { thread })).not.toContain(">New</span>");
  // Only lines by the product are there, so there is nothing to count.
  expect(row({}, news)).toContain(">Open thread</a>");
  expect(row({}, { thread })).not.toContain("Open thread");
});

test("a notice is no message of the person it is about", () => {
  const text = "Ana added *Bo*.";
  const notice = row(
    { text, notice: true },
    { owner: true, canReact: true, thread: { ...thread, canReply: true } },
  );
  expect(notice).toContain("Ana added *Bo*."); // a name isn't formatting
  expect(notice).not.toContain("<strong>Ana</strong>");
  expect(notice).toContain("From Workngn");
  expect(notice).not.toMatch(/>Edit<|>Delete</);
  expect(notice).not.toMatch(/>React<|>Reply<|w-message-more/); // nothing to answer

  // Whoever types the same words gets a message of their own.
  const typed = row({ text });
  expect(typed).toContain("<strong>Ana</strong>");
  expect(typed).not.toContain("From Workngn");
  expect(typed).toMatch(/>Edit</);
});

test("a message names whom it mentions", () => {
  const id = "0199a7c2-1f3e-7abc-8def-0123456789ab";
  const change = {
    text: `Thanks <@person:${id}>`,
    mentions: [{ id, name: "Bo" }],
  };
  expect(row(change)).toContain('Thanks <span class="w-mention">@Bo</span>');
  expect(row(change, { me: id })).toContain("w-mention-me");
});

test("the writer learns who couldn't be told", () => {
  const change = { unreached: [{ id: "4", name: "Cy" }] };
  expect(row(change)).toContain(
    "Cy can&#x27;t see this, so they weren&#x27;t told.",
  );
  expect(row(change, { mine: false })).not.toContain("weren");
});

test("the box says who will be told, and a draft keeps it", () => {
  const outbox = createOutbox(nothing, () => true);
  const place = { channelId: "7" };
  const names = [
    { start: 0, id: "2", name: "Bo" },
    { start: 4, id: "3", name: "Bo", note: "joined 5 March 2026" },
  ];
  outbox.keepDraft(place, { text: "@Bo @Bo hi", alsoInChannel: false, names });
  const box = () =>
    renderToStaticMarkup(
      createElement(WriteBox, { place, label: "Message", outbox }),
    );
  expect(box()).toContain("This tells Bo and Bo (joined 5 March 2026).");
  outbox.keepDraft(place, { text: "@Bo hi", alsoInChannel: false });
  expect(box()).not.toContain("This tells");
});

test("a message with files shows once who wasn't told, below the files", () => {
  const files = [{ id: "f", name: "plan.pdf", size: 9, type: "x/y" }];
  const html = row({ files, unreached: [{ id: "2", name: "Bo" }] });
  expect(html.split("they weren&#x27;t told")).toHaveLength(2);
  expect(html.indexOf("plan.pdf")).toBeLessThan(html.indexOf("told"));
});

test("a line about an agent's run has the agent's sign and leads to the run", () => {
  const run = {
    number: 2,
    ticketId: "t1",
    projectId: "p1",
    agent: { id: "a", name: "Claude" },
    starterId: "s",
    ownerId: "o",
  };
  const text = "Claude finished APP-12. 3 files changed";
  const line = row({ notice: true, text, run });
  expect(line).toContain(text);
  expect(line).toContain("w-sign-agent");
  expect(line).toContain('/p/p1/t/t1#run-2"');
  expect(line).not.toContain("Ana");
  expect(row({ notice: true, text })).not.toContain("w-sign-agent");
});

// The public page promises this: what an agent writes carries the label "Agent", and it has no photo.
test("what an agent wrote has its sign, leads to the run and has no links", () => {
  const run = {
    number: 2,
    ticketId: "t1",
    projectId: "p1",
    agent: { id: "a", name: "Claude" },
    starterId: "s",
    ownerId: "o",
  };
  const text = "**See** https://example.com and [this](https://example.com)";
  const wrote = { author: run.agent, byAgent: true, run, text };
  const seen = (me: string) => row(wrote, { mine: false, me });
  expect(seen("x")).toContain("w-sign-agent");
  expect(seen("x")).toContain(">Agent<");
  expect(seen("x")).not.toContain("<img");
  expect(seen("x")).toContain('/p/p1/t/t1#run-2"');
  expect(seen("x")).toContain(text);
  expect(seen("x")).not.toContain('example.com"');
  // Who started the run and who has the agent can delete it. Nobody can edit it.
  expect(seen("x")).not.toMatch(/>(Edit|Delete)</);
  for (const me of ["s", "o"]) {
    expect(seen(me)).toContain(">Delete<");
    expect(seen(me)).not.toContain(">Edit<");
  }
});

test("a later message of a group has no name to see, but readers hear it", () => {
  const first = row();
  expect(first).toContain("byline");
  const later = row({ editedAt: message.sentAt }, { follows: true });
  expect(later).toContain("w-message-row-follows");
  expect(later).not.toContain("byline");
  expect(later).not.toContain("w-sign");
  const parts = new Intl.DateTimeFormat(undefined, {
    timeStyle: "short",
  }).formatToParts(new Date(message.sentAt));
  const hour = parts.find((part) => part.type === "hour")?.value;
  const minute = parts.find((part) => part.type === "minute")?.value;
  expect(
    later.match(/^<li[^>]*><time class="w-message-time"[^>]*>([^<]*)</)?.[1],
  ).toBe(`${hour}:${minute}`);
  expect(later).toContain('<span class="w-hidden-text">Ana </span>');
  expect(later).toContain('<span class="w-message-edited">(edited)</span>');
  expect(later).toContain(">Edit</button>");
});

test("returning to an edit keeps the chosen name and checks the original message", () => {
  const outbox = createOutbox(nothing, () => true);
  const place = { channelId: "7" };
  outbox.keepEdit({
    place,
    original: message,
    seen: message.text,
    text: "Hello @Bo",
    names: [{ start: 6, id: "2", name: "Bo" }],
  });
  const editing = { edits: { outbox, place } };
  const restored = row({}, editing);
  expect(restored).toContain("Hello @Bo</textarea>");
  expect(restored).toContain("This tells Bo.");
  const changed = row({ text: "Other tab" }, editing);
  expect(changed).toContain("Other tab");
  expect(changed).toContain("Keep mine");
  expect(changed).toContain("Use the new one");
  const gone = row({ deleted: true, text: "" }, editing);
  expect(gone).toContain("Discard my text");
  expect(gone).not.toContain("Save changes");
});
