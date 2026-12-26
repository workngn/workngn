import { expect, test } from "vitest";
import type { Agent } from "./agents";
import type { Channel } from "./channels";
import type { Person } from "./members";
import { channelReach, createWhoToName } from "./whoToName";

const person = (id: string, name: string, day = 3): Person => ({
  id,
  name,
  role: "member",
  joinedAt: `2026-03-0${day}T12:00:00Z`,
});
const channel = (id: string, secret: boolean): Channel => ({
  id,
  name: id,
  joined: true,
  notify: "mentions",
  archived: false,
  general: false,
  private: secret,
});
const ana = person("1", "Ana");
const bo = person("2", "Bo");
const otherBo = person("3", "bo", 5);
const cy = person("4", "Cy");

/** What the list offers Ana, with the quiet words. Bo and Cy are in every place. */
async function offered(place: string, members = [ana, bo, cy], answers = true) {
  const found = await nameable(place, members, answers);
  return found?.offered.map(({ name, note }) =>
    note ? `${name}, ${note}` : name,
  );
}
function nameable(place: string, members = [ana, bo, cy], answers = true) {
  const failed = { ok: false, message: "" } as const;
  const list = createWhoToName({
    me: ana.id,
    channels: [channel("app", false), channel("board", true)],
    members: async () => (answers ? { ok: true, members } : failed),
    inside: async () =>
      answers ? { ok: true, people: [ana, bo, otherBo] } : failed,
  });
  return list(place);
}

test("a public channel offers everyone in the workspace", async () => {
  expect(await offered("app")).toEqual([
    "Bo",
    "Cy",
    "channel, everyone in #app",
  ]);
});

test("a private channel offers only who can see it", async () => {
  expect(await offered("board")).toEqual(["Bo", "channel, everyone in #board"]);
});

test("a conversation offers its people, and has no word for all of them", async () => {
  expect(await offered("conversation")).toEqual(["Bo"]);
});

test("two people with the same name have the day they joined", async () => {
  const names = await offered("app", [ana, bo, otherBo, cy]);
  const day = (n: number) =>
    new Intl.DateTimeFormat(undefined, { dateStyle: "long" }).format(
      new Date(`2026-03-0${n}T12:00:00Z`),
    );
  expect(names?.slice(0, 3)).toEqual([
    `Bo, joined ${day(3)}`,
    `bo, joined ${day(5)}`,
    "Cy",
  ]);
});

test("without an answer there is nobody to offer", async () => {
  expect(await offered("app", [], false)).toBeUndefined();
});

test("it knows who can't see a private place", async () => {
  expect((await nameable("board"))?.outside).toEqual([{ id: "4", name: "Cy" }]);
  expect((await nameable("app"))?.outside).toEqual([]);
});

test("agents come after the people, and not into a conversation", async () => {
  const claude = {
    id: "a",
    name: "Claude",
    ownerName: "Sam",
    computerId: "c",
    computerName: "Mac",
    online: true,
    projects: [],
  };
  const other = { ...claude, id: "b", ownerName: "Bo" };
  const list = createWhoToName({
    me: ana.id,
    channels: [channel("app", false)],
    members: async () => ({ ok: true, members: [ana, bo] }),
    inside: async () => ({ ok: true, people: [ana, bo] }),
    agents: async () => ({ agents: [claude, other], minutes: 5, cost: 1 }),
  });
  const names = (await list("app"))?.offered.map(({ name, agent, note }) => [
    name,
    agent,
    note,
  ]);
  expect(names).toEqual([
    ["Bo", undefined, undefined],
    ["Claude", true, "Sam's agent"],
    ["Claude", true, "Bo's agent"],
    ["channel", undefined, "everyone in #app"],
  ]);
  const talk = await list("conversation");
  expect(talk?.offered.map(({ name }) => name)).toEqual(["Bo"]);
});

test("agents that don't answer in the channel are known, but not offered", async () => {
  const agent = (id: string, archived: boolean) =>
    ({ id, name: `Agent ${id}`, archived }) as Agent;
  const claude = {
    id: "a",
    name: "Claude",
    ownerName: "Bo",
    computerId: "c",
    computerName: "Mac",
    online: true,
    projects: [],
  };
  const ask = async (answering: boolean, reached = true) => {
    const list = createWhoToName({
      me: ana.id,
      channels: [channel("app", false)],
      members: async () => ({ ok: true, members: [ana, bo] }),
      inside: async () => ({ ok: true, people: [ana, bo] }),
      agents: async () =>
        reached
          ? {
              agents: answering ? [claude] : [],
              minutes: 5,
              cost: 1,
            }
          : undefined,
      allAgents: async () => ({
        ok: true,
        agents: [agent("a", false), agent("b", true)],
      }),
    });
    const found = await list("app");
    const offered = found?.offered.some((one) => one.agent) ?? false;
    return { offered, silent: found?.silent?.map(({ id }) => id) };
  };
  expect(await ask(false)).toEqual({ offered: false, silent: ["a"] });
  expect(await ask(true)).toEqual({ offered: true, silent: [] });
  // Nobody knows whether they answer, so the page doesn't say that they don't.
  expect(await ask(false, false)).toEqual({ offered: false, silent: [] });
});

test("both spellings of the same name show when each person joined", async () => {
  const names = await offered("app", [
    person("2", "José"),
    person("3", "JOSE\u0301", 5),
  ]);
  expect(names?.[0]).toMatch(/^José, joined /);
  expect(names?.[1]).toMatch(/^JOSE\u0301, joined /);
});

test("with 200 members, each name is read a bounded number of times", async () => {
  const few = [ana, bo, cy, otherBo];
  let reads = 0;
  const extra = Array.from({ length: 196 }, (_, i) => ({
    ...person(`p${i}`, `Person ${i}`),
    get name() {
      reads++;
      return `Person ${i}`;
    },
  }));
  const many = [...few, ...extra];
  const large = await nameable("app", many);
  expect(reads).toBeLessThanOrEqual(3 * many.length);
  expect(large?.offered.filter(({ id }) => !id.startsWith("p"))).toEqual(
    (await nameable("app", few))?.offered,
  );
  const board = await nameable("board", many);
  expect(board?.offered).toEqual((await nameable("board", few))?.offered);
  expect(board?.outside).toEqual(
    [cy, ...extra].map(({ id, name }) => ({ id, name })),
  );
});

const cem = () => ({ ...ana, name: "Cem", joinedAt: new Date().toISOString() });

test("a new writer can distinguish readers from the people they mention", async () => {
  const team = [cem(), bo, cy];
  expect((await nameable("app", team))?.readers).toBe(
    "Everyone in this workspace can read this.",
  );
  expect((await nameable("board", team))?.readers).toBe(
    "Only the people in #board can read this.",
  );
  expect((await nameable("conversation", team))?.readers).toBe(
    "Only the people in this conversation can read this.",
  );
  const earlier = {
    ...ana,
    joinedAt: new Date(Date.now() - 7200000).toISOString(),
  };
  expect((await nameable("app", [earlier, bo]))?.readers).toBeUndefined();
});

test("the first list of names says what an agent is", async () => {
  const lookup = createWhoToName({
    me: ana.id,
    channels: [channel("app", false)],
    members: async () => ({ ok: true, members: [cem(), bo] }),
    inside: async () => ({ ok: true, people: [ana, bo] }),
    agents: async () => ({
      agents: [
        {
          id: "a",
          name: "Sam",
          ownerName: "Bo",
          computerId: "c",
          computerName: "Mac",
          online: true,
          projects: [],
        },
      ],
      minutes: 5,
      cost: 1,
    }),
  });
  expect((await lookup("app"))?.offered.find((one) => one.agent)?.note).toBe(
    "Agent (AI program)",
  );
});

test("a channel mention counts the others, or nobody knows", async () => {
  const reach = channelReach(ana.id, async () => ({
    ok: true,
    people: [ana, bo],
  }));
  expect(await reach("app")).toBe(1);
  const failed = channelReach(ana.id, async () => ({ ok: false, message: "" }));
  expect(await failed("app")).toBeUndefined();
});
