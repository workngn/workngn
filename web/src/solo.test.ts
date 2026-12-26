import { createElement as make } from "react";
import { renderToStaticMarkup as draw } from "react-dom/server";
import { MemoryRouter } from "react-router";
import { afterEach, expect, test, vi } from "vitest";
import { agentTextWarning } from "./agentTextWarning";
import { ConfirmEmail } from "./ConfirmEmail";
import type { Live } from "./live";
import { MembersPage } from "./MembersPage";
import type { Session } from "./session";
import { whoReads } from "./ticketWords";

const ana = { id: "1", name: "Ana", role: "owner", joinedAt: "2026-01-01" };
const bo = { ...ana, id: "2", name: "Bo", role: "member" };
const answer = vi.hoisted(() => vi.fn());
vi.mock("./useAnswer", () => ({ useAnswer: answer }));
afterEach(() => {
  vi.unstubAllGlobals();
});

function members(people: (typeof ana)[], hostname: string, hasPassword = true) {
  vi.stubGlobal("window", {
    location: { hostname, origin: `https://${hostname}` },
  });
  answer.mockReturnValue([{ ok: true, members: people, invitations: [] }]);
  const page = make(MembersPage, {
    workspace: { id: "w", name: "Acme", role: "owner", files: false },
    hasPassword,
    chatWithPerson: { start: vi.fn(), open: vi.fn() },
    accountId: ana.id,
    live: {} as Live,
    onSessionEnded: vi.fn(),
    onStale: vi.fn(),
    isHere: () => true,
  });
  return draw(make(MemoryRouter, {}, page));
}

test("a name-only account finds the team guide instead of a local invite link", () => {
  const html = members([ana], "127.0.0.1", false);
  expect(html).toContain(
    "https://workngn.ai/docs/own-computer/#when-others-want-to-join",
  );
  expect(html).not.toMatch(/Create invite link|Anyone who has/);
  expect(members([ana], "localhost")).toContain("Only this computer");
  expect(members([ana], "example.com")).toContain("Create invite link");
});

test("the only owner sees how to step down only once there is someone to promote", () => {
  const advice = "make someone else an owner";
  const solo = members([ana], "example.com");
  expect(solo).not.toContain(advice);
  expect(solo).not.toContain("Change Ana");
  expect(members([ana, bo], "example.com")).toContain(advice);
});

test("an empty ticket thread offers a place for notes when alone", () => {
  expect(whoReads({ name: "general", private: false }, true)).toBe(
    "Keep notes about this ticket here.",
  );
});

test("the solo warning keeps the advice about secrets and earlier runs", () => {
  expect(agentTextWarning(true)).toBe(
    "Don't write passwords or anything private. Earlier runs keep the text they got, even after a change.",
  );
  expect(agentTextWarning(false)).toContain("Everyone here can read this");
});

test("a person without email never has to reopen a confirmation email", () => {
  const page = make(ConfirmEmail, {
    account: { id: "1", name: "Ana", email: "" },
    session: {} as Session,
    onChanged: vi.fn(),
    onSessionEnded: vi.fn(),
  });
  const html = draw(make(MemoryRouter, {}, page));
  expect(html).not.toContain("from your email");
  expect(html).toContain("This account has no email address.");
});
