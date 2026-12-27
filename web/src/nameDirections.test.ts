import { createElement as make } from "react";
import { renderToStaticMarkup as draw } from "react-dom/server";
import { MemoryRouter } from "react-router";
import { describe, expect, test, vi } from "vitest";
import { inWords } from "./arrived";
import { PeoplePanel } from "./ChannelPeople";
import {
  archiveAgent,
  changeRole,
  disconnectComputer,
  removeFolder,
  removeMember,
  takeInstructionsOut,
} from "./confirmationWords";
import {
  AgentSign,
  BoardCard,
  ChannelName,
  LinkedTicket,
  PeopleChoice,
  PersonSign,
  Question,
  TicketLink,
} from "./design";
import { file } from "./design/reading";
import { type Conversation, namesOf, whyClosed } from "./direct";
import { InboxList } from "./InboxPage";
import { InvitePage } from "./InvitePage";
import { createInbox, type InboxItem } from "./inbox";
import type { Live } from "./live";
import { MembersPage } from "./MembersPage";
import { askOwner, inviteHint } from "./members";
import { namedPlace } from "./menuFacts";
import { createChannelPeople, privateQuestion, whoCanBeAdded } from "./people";
import { orderedMembers } from "./personList";
import { InvitedBy } from "./SignInPages";
import { TicketTexts } from "./TicketFields";
import { TicketFilters } from "./TicketFilters";
import { noticeFor } from "./teller";
import { createTicketEdits } from "./ticketEdits";
import { assigneesOf, noFilter } from "./ticketFilter";
import { describeChange } from "./ticketHistory";
import type { Ticket } from "./tickets";
import { assigneeWords } from "./ticketWords";

const date = "2027-01-01T00:00:00Z";
const owner = (name: string) => ({
  id: name,
  name,
  joinedAt: date,
  role: "owner" as const,
});
const css = file("./parts.css");
const samples = [
  ["ܐܠܦ", "ܐ", true],
  ["A١٢", "A", false],
  ["محمد", "م", true],
  ["טל", "ט", true],
  ["نور 42!", "ن", true],
  ["田中山田".repeat(10), "田", false],
  ["w".repeat(80), "W", false],
  ["x", "X", false],
  ["👩🏽‍💻Bo", "👩🏽‍💻", false],
  ["a\u0323\u0301na", "A\u0323\u0301", false],
] as const;

vi.mock("./useNarrow", () => ({ useNarrow: () => false }));

vi.mock("./useAnswer", () => ({
  useAnswer: () => [
    {
      ok: true,
      members: [owner("Me"), ...samples.map(([name]) => owner(name))],
      invitations: [],
    },
  ],
}));

test("workspace member rows and their actions", () => {
  vi.stubGlobal("window", { location: { origin: "http://test.local" } });
  try {
    const html = draw(
      make(
        MemoryRouter,
        null,
        make(MembersPage, {
          workspace: { id: "w", name: "Acme", role: "owner", files: false },
          chatWithPerson: { start: vi.fn(), open: vi.fn() },
          accountId: "Me",
          live: {} as Live,
          onSessionEnded: vi.fn(),
          onStale: vi.fn(),
          isHere: () => true,
        }),
      ),
    );
    for (const [name, , rtl] of samples) {
      const plain = rtl ? `\u2068${name}\u2069` : name;
      expect(html, name).toContain(`<strong dir="auto">${name}</strong>`);
      for (const action of ["Message", "Change"])
        expect(html, action).toContain(`aria-label="${action} ${plain}"`);
    }
  } finally {
    vi.unstubAllGlobals();
  }
});

for (const [name, first, rtl] of samples)
  describe(name, () => {
    const plain = rtl ? `\u2068${name}\u2069` : name;
    const person = owner(name);
    const channel = {
      id: "c",
      name,
      joined: true,
      notify: "mentions" as const,
      archived: false,
      general: false,
      private: false,
    };
    const reply: InboxItem = {
      id: "i",
      kind: "reply",
      text: name,
      channelId: "c",
      createdAt: date,
      message: {
        id: "m",
        number: 1,
        author: person,
        text: "Hello",
        sentAt: date,
        threadId: "t",
      },
    };

    test("person and agent initials", () => {
      for (const sign of [PersonSign, AgentSign])
        expect(draw(make(sign, { name }))).toContain(`>${first}<`);
    });

    test("inbox row, hidden sender and done button", () => {
      const html = draw(
        make(
          MemoryRouter,
          null,
          make(InboxList, {
            base: "/w",
            channels: [channel],
            conversations: [],
            api: createInbox("http://test.local", "w", "me", vi.fn()),
            view: {
              ok: true,
              rows: [{ ...reply, done: false }],
              earlier: false,
            },
            onChange: vi.fn(),
            onUndone: vi.fn(),
          }),
        ),
      );
      expect(html).toContain(
        `class="w-inbox-who"${rtl ? ' dir="auto"' : ""}>${name}</span> replied in ${plain}`,
      );
      expect(css).toMatch(/\.w-inbox-who \{[^}]*unicode-bidi: isolate/);
      expect(html).toContain(`from ${plain}</span>`);
      expect(html).toContain(
        `aria-label="Mark as done, ${plain} replied in ${plain}: Hello"`,
      );
    });

    test("new message announcements for people and agents", () => {
      const message = reply.message;
      if (!message) throw new Error("Missing reply");
      const answer = {
        agent: person,
        ownerId: "me",
        branch: "main",
        commit: "abc",
        seconds: 1,
        cut: false,
      };
      expect(inWords([message, { ...message, answer }])).toEqual([
        `${plain}: Hello`,
        `${plain}, an agent: Hello`,
      ]);
    });

    test("notification sender, ticket and channel", () => {
      expect(noticeFor(reply, "", [], []).title).toBe(
        `${plain} replied in ${plain}`,
      );
      expect(
        noticeFor({ ...reply, kind: "mention" }, "", [channel], []).title,
      ).toBe(`${plain} mentioned you in #${plain}`);
    });

    test("ticket heading and linked ticket row", () => {
      const props = {
        ticket: { id: "t", title: name, description: "Saved" } as Ticket,
        edits: createTicketEdits(vi.fn()),
        readOnly: true,
        onSaved: vi.fn(),
        onRefused: vi.fn(),
        children: null,
        middle: null,
      };
      expect(draw(make(TicketTexts, props))).toContain(
        `<bdi>${name}</bdi></h1>`,
      );
      const row = draw(
        make(LinkedTicket, {
          title: name,
          number: "PAY-4",
          href: "/t",
          status: "Todo",
          stage: "waiting",
          assignee: {
            name: assigneeWords({
              status: "todo",
              assignee: { id: "b", kind: "person", name },
            }),
            sign: null,
          },
        }),
      );
      expect(row).toContain(`class="w-ticket-link-title">${name}</span>`);
      expect(row).toContain(`, ${plain} has it`);
    });

    test("ticket card and link keep their full titles and assignee", () => {
      const props = { number: "PAY-4", title: name, href: "/ticket" };
      const who = assigneeWords({
        status: "todo",
        assignee: { id: "b", kind: "person", name, left: true },
      });
      const card = draw(make(BoardCard, { ...props, assignee: who }));
      expect(card).toContain(
        `class="w-ticket-title" href="/ticket">${name}</a>`,
      );
      expect(card).toContain(`${plain} (left)`);
      const link = draw(
        make(TicketLink, {
          ...props,
          status: "Todo",
          stage: "waiting",
          assignee: { name, sign: null },
        }),
      );
      expect(link).toContain(`class="w-ticket-link-title">${name}</span>`);
      expect(link).toContain(`, ${plain} has it`);
      for (const selector of ["w-ticket-title", "w-ticket-link-title"])
        expect(css, selector).toMatch(
          new RegExp(`[.]${selector} [{][^}]*unicode-bidi: plaintext`),
        );
    });

    test("ticket history keeps each value separate", () => {
      const change = {
        number: 1,
        changedAt: date,
        person,
        from: name,
        to: name,
        suggestedBy: person,
      };
      for (const field of ["title", "assignee", "labels", "blocks"] as const) {
        const line = describeChange({ ...change, field });
        expect(line, field).toContain(`as the agent ${plain} suggested`);
        expect(line.split(plain).length - 1, field).toBe(
          field === "title" || field === "assignee" ? 3 : 2,
        );
      }
    });

    test("a private conversation", () => {
      const direct = { people: [person] } as unknown as Conversation;
      expect(namesOf(direct)).toBe(plain);
      expect(whyClosed(direct)).toContain(`${plain} isn't in this workspace`);
    });

    test("invitation and channel name", () => {
      const invitation = draw(
        make(InvitedBy, { name, to: name, welcome: "Hello" }),
      );
      expect(invitation).toContain(
        `<bdi>${name}</bdi> invited you to <bdi>${name}</bdi>.`,
      );
      expect(invitation).toContain(`<bdi>${name}</bdi> writes:`);
      const label = draw(make(ChannelName, { name, private: true }));
      expect(label).toContain(
        rtl ? `<bdi>${name}</bdi>` : `</span>${name}<span`,
      );
    });

    test("channel heading, member row and message button", () => {
      const html = draw(
        make(PeoplePanel, {
          channel,
          accountId: "me",
          owner: true,
          people: [person],
          addable: [],
          message: "",
          whomToAsk: "",
          onClose: vi.fn(),
          chatWithPerson: { start: vi.fn(), open: vi.fn() },
          api: createChannelPeople("http://test.local", "w", "me", vi.fn()),
          onAdded: vi.fn(),
          onRemoved: vi.fn(),
          onPrivate: vi.fn(),
        }),
      );
      expect(html).toContain(`People in #${plain}</h2>`);
      expect(html).toContain(`<strong dir="auto">${name}</strong>`);
      expect(html).toContain(`aria-label="Message ${plain}"`);
      expect(html).toContain(
        `Remove<span class="w-hidden-text"> ${plain}</span>`,
      );
      expect(inviteHint([person])).toBe(
        `${plain} can invite people and change roles.`,
      );
      expect(askOwner([person])).toBe(`Ask ${plain}.`);
    });

    test("picker option, chosen name and remove button", () => {
      const html = draw(
        make(PeopleChoice, {
          label: "People",
          people: [person],
          chosen: [{ ...person, id: "other", note: "Agent" }],
          startText: name,
          onChange: vi.fn(),
        }),
      );
      expect(html).toContain(`aria-label="Remove ${plain}, Agent"`);
      if (rtl) expect(html.split(`<bdi>${name}</bdi>`)).toHaveLength(3);
    });

    test("confirmation questions", () => {
      const questions = [
        removeMember(name, name, false, false),
        removeMember(name, name, true, true),
        changeRole(name, "owner"),
        changeRole(name, "member"),
        privateQuestion(name, 2),
        archiveAgent(name),
        takeInstructionsOut(name),
        removeFolder(name, name),
        disconnectComputer(name, name),
      ];
      for (const text of questions) {
        const props = {
          text,
          keep: "Cancel",
          onKeep: vi.fn(),
          children: "Continue",
        };
        const html = draw(make(Question, props));
        expect(html, text).toContain(plain);
        expect(text.replaceAll(plain, ""), text).not.toContain(name);
      }
    });

    test("browser tab and invitation", () => {
      vi.stubGlobal("window", { location: { origin: "http://test.local" } });
      try {
        const html = draw(
          make(
            MemoryRouter,
            null,
            make(InvitePage, {
              accountId: "me",
              workspace: { id: "w", name, role: "owner", files: false },
              say: vi.fn(),
              onSessionEnded: vi.fn(),
            }),
          ),
        );
        expect(html).toContain(
          `<title>Invite people – ${plain} – Workngn</title>`,
        );
        expect(html).toContain(`join <bdi>${name}</bdi> for 7 days`);
      } finally {
        vi.unstubAllGlobals();
      }
    });
  });

test("the workspace's name stays in its place behind a page or a notification", () => {
  expect(namedPlace("#general", "טל")).toBe("#general – \u2068טל\u2069");
  expect(namedPlace("#general", "Acme")).toBe("#general – Acme");
});

test("members and people to add put accented and capital letters with their neighbours", () => {
  const people = ["Zulu", "bob", "Éva", "ana", "Fred"].map(owner);
  for (const list of [
    orderedMembers(people, "", "", false, "name"),
    whoCanBeAdded(people, []),
  ])
    expect(list.map((one) => one.name)).toEqual([
      "ana",
      "bob",
      "Éva",
      "Fred",
      "Zulu",
    ]);
});

test("the filter sorts by the original names and keeps the notes after them", () => {
  const name = "نور 42!";
  const plain = `\u2068${name}\u2069`;
  const tickets = [
    { id: "a", name, kind: "person", left: true },
    { id: "b", name, kind: "person" },
    { id: "c", name, kind: "agent", left: true },
  ].map((assignee) => ({ assignee }) as Ticket);
  expect(assigneesOf(tickets).map((one) => one.id)).toEqual(["a", "b", "c"]);
  const html = draw(
    make(TicketFilters, {
      tickets,
      filter: noFilter,
      shown: tickets.length,
      labels: [],
      onChange: vi.fn(),
    }),
  );
  expect(html).toContain(`value="a">${plain} (left)</option>`);
  expect(html).toContain(`value="b">${plain}</option>`);
  expect(html).toContain(`value="c">${plain} (archived)</option>`);
});
