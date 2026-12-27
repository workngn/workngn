import { createElement as make, type ReactNode } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { MemoryRouter } from "react-router";
import { expect, test, vi } from "vitest";
import { DirectList } from "./BrowseDirect";
import type { Chat } from "./ChannelPages";
import { ConversationPage } from "./DirectPages";
import { type Conversation, createDirect } from "./direct";
import type { Person } from "./members";
import { createOutbox } from "./outbox";
import { answers, draw } from "./pageRender";
import { remembered } from "./remembered";
import { createWhoToName, personNotes } from "./whoToName";

vi.mock("./ChannelMessages", () => ({
  ChannelMessages: ({ children }: { children: ReactNode }) => children,
}));
vi.mock("./WriteBox", () => ({
  WriteBox: ({ label }: { label: string }) => label,
}));

const ana: Person = {
  id: "1",
  name: "Ana",
  role: "member",
  joinedAt: "2020-01-02T12:00:00Z",
};
const other = {
  ...ana,
  id: "2",
  name: "ana",
  joinedAt: "2021-01-02T12:00:00Z",
};
const pair: Conversation = {
  id: "pair",
  people: [{ id: ana.id, name: ana.name }],
  closed: false,
};
const note = personNotes([ana, other]);
const owner = { accountId: "bo", workspaceId: "w", base: "/w/w", owner: false };

function list(members: Person[], conversations = [pair], search = "ana") {
  vi.spyOn(remembered, "page").mockReturnValue({ directSearch: search });
  const page = make(DirectList, {
    ...owner,
    members,
    conversations,
    ready: true,
    places: [],
    api: createDirect("https://example.com", "w", "bo", () => {}),
    outbox: createOutbox(
      async () => ({ ok: false, message: "No." }),
      () => true,
    ),
    writeToPerson: () => {},
  });
  const initialEntries = [
    { pathname: "/direct", state: { listPlace: "here" } },
  ];
  return renderToStaticMarkup(make(MemoryRouter, { initialEntries }, page));
}

test("an existing conversation counts names without a conversation", () => {
  expect(list([ana])).not.toContain("joined");
  const html = list([ana, other]);
  expect(html.split("</a>")[0]).toContain(note(ana));
});

test("Other people counts names in existing conversations", () => {
  const html = list([ana, other]);
  expect(html.split("Other people")[1]).toContain(note(other));
});

test("group names with equivalent accents each carry their own date", () => {
  const first = { ...ana, name: "Ána" };
  const second = { ...other, name: "A\u0301na" };
  const group = { ...pair, people: [second, first] };
  const html = list([first, second], [group], "");
  expect(html).toContain(
    `${second.name} (${note(other)}), ${first.name} (${note(ana)})`,
  );
});

test("a former member keeps Closed without borrowing a date", () => {
  const html = list([other], [{ ...pair, closed: true }]);
  expect(html).toContain("Closed");
  expect(html).not.toContain("joined");
});

test("the heading and box identify the recipient before sending", () => {
  answers({ ok: true, members: [ana, other] });
  const props = {
    ...owner,
    ...({} as Pick<Chat, "messages" | "live" | "outbox" | "unread">),
    accountName: "Bo",
    onSessionEnded: () => {},
    channels: [],
    children: null,
    list: { ok: true as const, conversations: [pair] },
  };
  const page = make(ConversationPage, props);
  const html = draw(page, "/c/:channelId", "/c/pair");
  expect(html.split("</h1>")[0]).toContain(`Ana (${note(ana)})`);
  expect(html).toContain(`Message Ana (${note(ana)})`);
});

test("an agent called Ana is marked Agent and stays out of DMs", async () => {
  const agent = {
    id: "agent",
    name: "Ana",
    ownerName: "Bo",
    computerId: "c",
    computerName: "Desk",
    online: true,
    projects: [],
  };
  const who = createWhoToName({
    me: "bo",
    channels: [
      {
        id: "app",
        name: "app",
        joined: true,
        notify: "mentions",
        archived: false,
        general: false,
        private: false,
      },
    ],
    members: async () => ({ ok: true, members: [ana] }),
    inside: async () => ({ ok: true, people: [ana] }),
    agents: async () => ({ agents: [agent], minutes: 5, cost: 1 }),
  });
  expect((await who("app"))?.offered[1]).toMatchObject({
    name: "Ana",
    note: "Agent",
  });
  expect((await who("pair"))?.offered).toEqual([{ id: ana.id, name: "Ana" }]);
});
