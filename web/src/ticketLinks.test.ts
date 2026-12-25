import { expect, test, vi } from "vitest";
import { createTicketLinks, linkable } from "./ticketLinks";
import type { Ticket } from "./tickets";

const url = "http://test.local";
const ticket = (id: string, projectId = "p"): Ticket => ({
  id,
  projectId,
  number: 1,
  title: "Login fails",
  status: "todo",
  priority: "none",
  creator: { id: "8", name: "Bo" },
  createdAt: "2027-01-02T09:12:00Z",
  channelId: "5",
  threadId: "m1",
  version: 1,
  descriptionVersion: 1,
  place: "n",
});
const answer = {
  links: [{ kind: "blocks", ticket: ticket("t2") }],
  unseenBlocks: true,
};

test("links are read, added and removed", async () => {
  const fetchFn = vi.fn(async (_request: Request) => Response.json(answer));
  const api = createTicketLinks(
    url,
    "1",
    "a",
    vi.fn(),
    fetchFn as typeof fetch,
  );
  const good = { ok: true, ...answer };
  expect(await api.list("t1")).toEqual(good);
  expect(await api.add("t1", "blocks", "t2")).toEqual(good);
  expect(await api.remove("t1", "blocks", "t2")).toEqual(good);
  const requests = fetchFn.mock.calls.map(([request]) => request);
  const links = `${url}/api/v1/workspaces/1/tickets/t1/links`;
  expect(requests.map((one) => `${one.method} ${one.url}`)).toEqual([
    `GET ${links}`,
    `POST ${links}`,
    `DELETE ${links}/blocks/t2`,
  ]);
  expect(await requests[1]?.json()).toEqual({ kind: "blocks", ticketId: "t2" });
});

test("a refusal says why, and an odd answer isn't shown", async () => {
  const refusal = { code: "link_not_allowed", message: "They would wait." };
  const refused = async () => Response.json(refusal, { status: 409 });
  const api = createTicketLinks(
    url,
    "1",
    "a",
    vi.fn(),
    refused as typeof fetch,
  );
  expect(await api.add("t1", "blocks", "t2")).toEqual({
    ok: false,
    message: "They would wait.",
  });
  for (const odd of [
    {},
    { links: [{ kind: "blocks" }], unseenBlocks: false },
  ]) {
    const other = async () => Response.json(odd);
    const broken = createTicketLinks(
      url,
      "1",
      "a",
      vi.fn(),
      other as typeof fetch,
    );
    expect(await broken.list("t1")).toMatchObject({ ok: false });
  }
});

test("only tickets that can be linked are offered", () => {
  const found = [ticket("t1"), ticket("t2"), ticket("t3"), ticket("t4", "q")];
  const links = [{ kind: "blocks" as const, ticket: ticket("t2") }];
  const ids = (kind: "blocks" | "relates_to" | "parent") =>
    linkable(ticket("t1"), kind, links, found).map(({ id }) => id);
  expect(ids("blocks")).toEqual(["t3", "t4"]); // not itself, and not twice
  expect(ids("relates_to")).toEqual(["t2", "t3", "t4"]);
  expect(ids("parent")).toEqual(["t2", "t3"]); // only from the same project
});
