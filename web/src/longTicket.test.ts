import { expect, test, vi } from "vitest";
import { longTicket } from "./longTicketFixture";
import { historyEntries, loadThrough } from "./ticketHistory";
import { createTickets } from "./tickets";

function setup() {
  const data = longTicket();
  const fetchFn = vi.fn(async (req: Request) =>
    Response.json(data.answer(new URL(req.url))),
  );
  const api = createTickets(
    "http://test.local",
    "w",
    "cem",
    vi.fn(),
    fetchFn as typeof fetch,
  );
  return { data, api, fetchFn };
}

test("one save spanning pages reads as one entry, with run changes distinct from people", () => {
  const { changes } = longTicket();
  const rows = historyEntries(changes);
  expect(rows).toHaveLength(129);
  expect(rows.map((r) => r.text)).toContain(
    "Dia changed the priority from Low to High and changed the description.",
  );
  expect(rows.map((r) => r.text)).toContain(
    "The agent Check changed the status from In progress to In review.",
  );
});

test("one press reaches the first change, including both earlier pages", async () => {
  const { api, data, fetchFn } = setup();
  const first = await api.history(data.ticket.id);
  if (!first.ok) throw Error(first.message);
  const all = await loadThrough(first, 1, (before) =>
    api.history(data.ticket.id, before),
  );
  expect(all.ok && all.changes).toEqual(data.changes);
  expect(fetchFn).toHaveBeenCalledTimes(3);
});

test("a failed or repeated page stops the jump", async () => {
  const { api, data } = setup();
  const first = await api.history(data.ticket.id);
  if (!first.ok) throw Error(first.message);
  const failure = { ok: false as const, message: "Offline." };
  expect(await loadThrough(first, 1, async () => failure)).toBe(failure);
  expect((await loadThrough(first, 1, async () => first)).ok).toBe(false);
});

test("the same name alone never joins different authors or saves", () => {
  const line = longTicket().changes[0];
  if (!line?.person) throw Error("Missing handoff");
  const person = { ...line.person, id: "another" };
  expect(historyEntries([line, { ...line, person }])).toHaveLength(2);
  const changedAt = "2026-12-28T09:00:00.001Z";
  expect(historyEntries([line, { ...line, changedAt }])).toHaveLength(2);
});

test("returning to an expanded history loads only as far as the saved line", async () => {
  const { api, data, fetchFn } = setup();
  const first = await api.history(data.ticket.id);
  if (!first.ok) throw Error(first.message);
  const back = await loadThrough(first, 31, (before) =>
    api.history(data.ticket.id, before),
  );
  expect(back.ok && back.changes.at(-1)?.number).toBe(31);
  expect(fetchFn).toHaveBeenCalledTimes(2);
});

test("a name from right to left stays apart from the rest of its sentence", () => {
  const { changes } = longTicket();
  const line = changes.find((one) => one.person && one.field === "status");
  if (!line?.person) throw new Error("no such line");
  const name = "נועה";
  const said = (more: object) =>
    historyEntries([{ ...line, ...more }])[0]?.text;
  expect(said({ person: { ...line.person, name } })).toMatch(
    /^\u2068נועה\u2069 changed/,
  );
  expect(said({ person: undefined, agent: { ...line.person, name } })).toMatch(
    /^The agent \u2068נועה\u2069 changed/,
  );
});
