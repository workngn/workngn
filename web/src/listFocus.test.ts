import { createElement, type ReactElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { MemoryRouter } from "react-router";
import { afterEach, expect, test, vi } from "vitest";
import { InboxList } from "./InboxPage";
import { InvitePeople } from "./InvitePeople";
import type { Inbox } from "./inbox";
import type { Live } from "./live";
import { MyWorkPage } from "./MyWorkPage";
import type { Tickets } from "./tickets";

const answer = vi.hoisted(() => vi.fn());
vi.mock("./useAnswer", () => ({ useAnswer: answer }));

// Server rendering doesn't attach refs. Keep the page's refs to attach by hand.
type Attach = (node: HTMLElement) => (() => void) | undefined;
const refs = new Map<string, Attach[]>();
vi.mock("react/jsx-dev-runtime", async (load) => {
  const runtime = await load<typeof import("react/jsx-dev-runtime")>();
  return {
    ...runtime,
    jsxDEV(...args: Parameters<typeof runtime.jsxDEV>) {
      const [tag, props] = args;
      const { ref } = props as { ref?: Attach | { current: HTMLElement } };
      if (typeof tag === "string" && ref) {
        const attach = (node: HTMLElement) => {
          if (typeof ref === "function") return ref(node);
          ref.current = node;
        };
        refs.set(tag, [...(refs.get(tag) ?? []), attach]);
      }
      return runtime.jsxDEV(...args);
    },
  };
});

afterEach(() => {
  refs.clear();
  vi.unstubAllGlobals();
});

const live = {} as Live;
function work() {
  const tickets = ["todo", "backlog"].map((status, id) => ({
    id: String(id),
    status,
    title: "Fix it",
    priority: "none",
  }));
  answer
    .mockReturnValueOnce([{ ok: true, tickets }])
    .mockReturnValueOnce([{ ok: true, runs: [] }]);
  return createElement(MyWorkPage, {
    base: "/w/1",
    projects: undefined,
    api: {} as Tickets,
    live,
  });
}

function inbox() {
  return createElement(InboxList, {
    base: "/w/1",
    channels: [],
    conversations: [],
    api: {} as Inbox,
    onChange: vi.fn(),
    onUndone: vi.fn(),
    view: {
      ok: true,
      earlier: false,
      rows: ["2", "1"].map((id) => ({
        id,
        kind: "mention" as const,
        createdAt: "2026-12-01T10:00:00Z",
        done: false,
      })),
    },
  });
}

function invites() {
  vi.stubGlobal("window", { location: new URL("https://example.com") });
  const invitations = ["2", "1"].map((id) => ({
    id,
    createdBy: "Ana",
    expiresAt: "2026-12-01T10:00:00Z",
  }));
  answer.mockReturnValueOnce([{ ok: true, invitations }]);
  return createElement(InvitePeople, {
    workspaceId: "1",
    accountId: "2",
    live,
    onSessionEnded: vi.fn(),
  });
}

function draw(page: ReactElement, tag: string, title: string) {
  renderToStaticMarkup(createElement(MemoryRouter, null, page));
  const body = {};
  const ownerDocument = { body, activeElement: body };
  function node() {
    const focus = vi.fn();
    return {
      ownerDocument,
      isConnected: true,
      contains: () => false,
      focus,
      hasAttribute: () => true,
      querySelector: () => ({ focus }),
    };
  }
  const heading = node();
  refs.get(title)?.[0]?.(heading as unknown as HTMLElement);
  const rows = refs.get(tag) ?? [];
  expect(rows).toHaveLength(2);
  const attach = (ref: Attach) => {
    const row = node();
    const detach = ref(row as unknown as HTMLElement);
    return {
      ...row,
      remove() {
        ownerDocument.activeElement = row;
        detach?.();
        row.isConnected = false;
        ownerDocument.activeElement = body;
      },
    };
  };
  const [first, last] = rows.map(attach);
  if (!first || !last) throw new Error("Missing rows");
  return {
    first,
    last,
    heading,
    ownerDocument,
    replace: () => attach(rows[0] as Attach),
  };
}

for (const [name, page, tag, title] of [
  ["My work", work, "li", "h1"],
  ["Inbox", inbox, "li", "h1"],
  ["Invite links", invites, "button", "h2"],
] as const) {
  test(`${name} continues below, then at the heading when empty`, async () => {
    const { first, last, heading } = draw(page(), tag, title);
    first.remove();
    await Promise.resolve();
    expect(last.focus).toHaveBeenCalledOnce();
    last.remove();
    await Promise.resolve();
    expect(heading.focus).toHaveBeenCalledOnce();
  });

  test(`${name} continues above the last row unless focus moved elsewhere`, async () => {
    const { first, last, ownerDocument, heading } = draw(page(), tag, title);
    last.remove();
    await Promise.resolve();
    expect(first.focus).toHaveBeenCalledOnce();
    first.remove();
    ownerDocument.activeElement = {};
    await Promise.resolve();
    expect(heading.focus).not.toHaveBeenCalled();
  });
}

test("My work follows the ticket into a different group", async () => {
  const { first, last, replace } = draw(work(), "li", "h1");
  first.remove();
  const moved = replace();
  await Promise.resolve();
  expect(moved.focus).toHaveBeenCalledOnce();
  expect(last.focus).not.toHaveBeenCalled();
});
