import { expect, test, vi } from "vitest";
import { byPrice } from "./aiModels";
import { connect } from "./api/client";
import { type Channel, createChannels, putChannel } from "./channels";
import { tagOrder } from "./design/tags";
import { createLabels } from "./labels";
import { orderedMembers } from "./personList";
import { assigneesOf } from "./ticketFilter";
import type { Ticket } from "./tickets";

const names = [
  "Release 10",
  "Release 2",
  "école",
  "Zebra",
  "مدرسة",
  "ÉCOLE",
  "école",
  "ecole",
];
const rows = names.map((name, i) => ({ name, id: String(i) })).reverse();
const collator = new Intl.Collator(undefined, {
  sensitivity: "accent",
  numeric: true,
});
const expected = rows.toSorted(
  (a, b) => collator.compare(a.name, b.name) || Number(a.id) - Number(b.id),
);
const ids = (list: { id: string }[]) => list.map((one) => one.id);

const channel = (name: string): Channel => ({
  name,
  id: name,
  joined: true,
  private: false,
  archived: false,
  general: false,
  notify: "mentions",
});

const url = "http://test.local";

function channelsFrom(channels: Channel[]) {
  const fetch = async () => Response.json({ channels });
  return createChannels(url, "w", "me", () => {}, fetch);
}

test("loading, creating, renaming and leaving keep the channel order across reloads", async () => {
  const ten = channel("release-10");
  const two = channel("release-2");
  const other = { ...two, id: "private", private: true };
  const source = [ten, two];
  const api = channelsFrom(source);
  const loaded = await api.list();
  expect(loaded).toEqual({ ok: true, channels: [two, ten] });
  if (!loaded.ok) throw Error(loaded.message);
  const added = putChannel(loaded.channels, other);
  expect(added).toEqual([other, two, ten]);
  const renamed = { ...other, name: "release-20" };
  const changed = putChannel(added, renamed);
  expect(changed).toEqual([two, ten, renamed]);
  source.push(renamed);
  expect(await api.list()).toEqual({ ok: true, channels: changed });
  const left = { ...two, joined: false };
  const gone = { ...renamed, joined: false };
  expect(putChannel(changed, gone)).toEqual([two, ten]);
  expect(putChannel(changed, left)).toEqual([left, ten, renamed]);
  source[2] = other;
  expect(await api.list()).toEqual({ ok: true, channels: added });
});

test("a notification change and refresh need no new sort of 300 channels", async () => {
  const source = Array.from({ length: 300 }, (_, i) => channel(`room-${i}`));
  const api = channelsFrom(source);
  const loaded = await api.list();
  if (!loaded.ok) throw Error(loaded.message);
  const muted = channel("room-60");
  muted.notify = "muted";
  source[60] = muted;
  const sort = vi.spyOn(Array.prototype, "sort");
  const copySort = vi.spyOn(Array.prototype, "toSorted");
  try {
    const updated = putChannel(loaded.channels, muted);
    const refreshed = await api.list();
    expect(sort).not.toHaveBeenCalled();
    expect(copySort).not.toHaveBeenCalled();
    expect(updated).toEqual(source);
    expect(refreshed).toEqual({ ok: true, channels: source });
  } finally {
    sort.mockRestore();
    copySort.mockRestore();
  }
});

test("members and assignees agree across scripts, accents, case and equal names", () => {
  const members = rows.map((one) => ({
    ...one,
    role: "member" as const,
    joinedAt: "2026-01-01",
  }));
  const tickets = rows.map(
    (one) => ({ assignee: { ...one, kind: "person" } }) as Ticket,
  );
  const ordered = orderedMembers(members, "me", "", false, "name");
  expect.soft(ids(ordered)).toEqual(ids(expected));
  expect(assigneesOf(tickets)).toEqual(expected);
});

test("small label lists and searchable choices agree", async () => {
  const labels = rows.map((one) => ({ ...one, color: "blue" as const }));
  const fetch = async () => Response.json({ labels });
  const client = connect(url, "me", () => {}, fetch);
  const loaded = await createLabels(client, "w").list("p");
  if (!loaded.ok) throw Error(loaded.message);
  expect.soft(ids(loaded.labels)).toEqual(ids(expected));
  expect(tagOrder(labels, [])).toEqual(ids(expected));
});

test("models at the same price use numbers and break ties by model identifier", () => {
  const models = ["Release 10", "release 2", "Release 2"].map((name) => ({
    name,
    ownPrice: false,
  }));
  expect(byPrice(models).map((one) => one.name)).toEqual([
    "Release 2",
    "release 2",
    "Release 10",
  ]);
});
