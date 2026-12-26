import { createElement as make } from "react";
import { renderToStaticMarkup as draw } from "react-dom/server";
import { MemoryRouter } from "react-router";
import { expect, test, vi } from "vitest";
import type { Live } from "./live";
import { MembersPage } from "./MembersPage";

const joinedAt = "2026-01-01T00:00:00Z";
const members = [
  { id: "1", name: "Ana", role: "owner", joinedAt },
  { id: "2", name: "Bo", role: "member", joinedAt },
] as const;

vi.mock("./useAnswer", () => ({
  useAnswer: () => [{ ok: true, members, invitations: [] }],
}));

test("owners and members can message everyone except themselves", () => {
  vi.stubGlobal("window", { location: { origin: "http://test.local" } });
  try {
    for (const me of members) {
      const page = make(MembersPage, {
        workspace: { id: "w", name: "Acme", role: me.role, files: false },
        chatWithPerson: { start: vi.fn(), open: vi.fn() },
        accountId: me.id,
        live: {} as Live,
        onSessionEnded: vi.fn(),
        onStale: vi.fn(),
        isHere: () => true,
      });
      const html = draw(make(MemoryRouter, {}, page));
      const other = me.role === "owner" ? "Bo" : "Ana";
      expect(html).toContain(`aria-label="Message ${other}"`);
      expect(html).not.toContain(`aria-label="Message ${me.name}"`);
      expect(html.includes("Remove")).toBe(me.role === "owner");
    }
  } finally {
    vi.unstubAllGlobals();
  }
});
