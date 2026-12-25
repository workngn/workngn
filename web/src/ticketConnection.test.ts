import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { expect, test, vi } from "vitest";
import type { Agents } from "./agents";
import type { Live, News } from "./live";
import { useAgents, useComputers } from "./TicketRuns";

const agents = vi.fn();
const computers = vi.fn();

vi.mock("./useAnswer", () => ({
  useAnswer: (list: unknown) => [undefined, undefined, list],
}));
vi.mock("react", async (original) => ({
  ...(await original<typeof import("react")>()),
  useEffect: (subscribe: () => void) => subscribe(),
}));

function Ticket({ live }: { live: Live }) {
  useAgents({ list: agents } as unknown as Agents, live);
  useComputers({ list: computers }, live);
  return null;
}

test("a ticket checks agents and computers when the connection returns", () => {
  const listeners = new Set<(news: News) => void>();
  const live: Live = {
    start: vi.fn(),
    check: vi.fn(),
    subscribe(listener: (news: News) => void) {
      listeners.add(listener);
      return () => listeners.delete(listener);
    },
  };
  renderToStaticMarkup(createElement(Ticket, { live }));
  for (const hear of listeners) hear({ kind: "back" });
  expect(agents).toHaveBeenCalledOnce();
  expect(computers).toHaveBeenCalledOnce();
});
