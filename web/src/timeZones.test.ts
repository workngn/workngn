import { afterEach, expect, test, vi } from "vitest";
import { monthName } from "./AIUse";
import { lastSeen } from "./computers";
import { costWords } from "./costWords";
import { newestFirst } from "./direct";
import { conversationDay } from "./directList";
import { oldText } from "./lastSeen";
import { localFormat } from "./localTime";
import { type Message, withText } from "./messages";
import { isWanted, morningAfter } from "./notices";
import { orderedMembers } from "./personList";
import { isAbout, timeLeft } from "./questions";
import { runTime } from "./runTime";
import { matchingSkills } from "./SkillsPage";
import { createSearch, filterSentence, readSearch } from "./search";
import { sentWhen } from "./sentWhen";
import { changeFrom } from "./sinceAsked";
import type { Skill } from "./skills";
import { replySummary } from "./threads";
import type { Run } from "./tickets";

afterEach(() => {
  vi.unstubAllEnvs();
  vi.useRealTimers();
});

const zones = ["America/Los_Angeles", "Pacific/Kiritimati", "Asia/Kolkata"];

test.each(zones)("a month of costs is the same month in %s", (zone) => {
  vi.stubEnv("TZ", zone);
  const december = new Date("2024-12-01T00:00Z").toLocaleDateString(undefined, {
    timeZone: "UTC",
    month: "long",
    year: "numeric",
  });
  expect(monthName("2024-12")).toBe(december);
});

test.each(zones)("New Year and a slow clock in %s", (zone) => {
  vi.stubEnv("TZ", zone);
  const at = new Date(2024, 11, 31, 23, 59);
  const now = new Date(2025, 0, 1, 0, 1);
  vi.useFakeTimers({ now });
  const text = at.toISOString();
  const clock = { hour: "numeric", minute: "2-digit" } as const;
  const full = {
    ...clock,
    day: "numeric",
    month: "short",
    year: "numeric",
  } as const;
  const expected = at.toLocaleString(undefined, full);
  expect(sentWhen(at, now)).toBe(expected);
  expect(runTime(text)).toBe(expected);
  expect(runTime(text, "log")).toBe(expected);
  expect(conversationDay(at, now)).toBe("Yesterday");
  expect(lastSeen({ lastSeenAt: text }, now)).toBe(
    `Last seen ${at.toLocaleString(undefined, { ...full, month: "long" })}`,
  );
  expect(oldText(+at, now)).toContain(
    at.toLocaleString(undefined, { dateStyle: "medium", timeStyle: "short" }),
  );
  const reply = { replyCount: 1, lastReplyAt: text } as Message;
  expect(replySummary(reply, now)).toBe(
    `1 reply, ${at.toLocaleDateString(undefined, { dateStyle: "medium" })}`,
  );
  const behind = new Date(+now - 3_600_000);
  const actual = at.toLocaleTimeString(undefined, { timeStyle: "short" });
  expect(sentWhen(at, behind)).toBe(actual);
  expect(conversationDay(at, behind)).toBe(actual);
  expect(timeLeft(now.toISOString(), +at)).toBe("2 min left");
  const run = { takenAt: text, workingSince: text, state: "working" } as Run;
  expect(costWords(run, behind)).toBe("for less than 1 min");
});

test.each(zones)("search and notification days in %s", async (zone) => {
  vi.stubEnv("TZ", zone);
  const fetchFn = vi.fn(async (_request: Request) =>
    Response.json({ results: [], tickets: [], earlier: false }),
  );
  const api = createSearch(
    "http://test.local",
    "1",
    "a",
    vi.fn(),
    fetchFn as typeof fetch,
  );
  for (const [day, westHours] of [
    ["2024-02-29", 24],
    ["2024-03-10", 23],
    ["2024-11-03", 25],
    ["2024-12-31", 24],
  ] as const) {
    const search = readSearch({ from: day, until: day });
    const start = new Date(`${day}T00:00`);
    const hours = zone === "America/Los_Angeles" ? westHours : 24;
    const end = new Date(+start + hours * 3_600_000);
    await api.find(search);
    await api.findTickets(search);
    expect(fetchFn.mock.calls).toHaveLength(2);
    for (const [request] of fetchFn.mock.calls.splice(0)) {
      expect(await request.json()).toEqual({
        from: start.toISOString(),
        until: end.toISOString(),
      });
    }
    expect(filterSentence(search, [], [])).toContain(
      start.toLocaleDateString(undefined, { dateStyle: "long" }),
    );
    expect(conversationDay(start, end)).toBe("Yesterday");
    const morning = morningAfter(start);
    expect(morning).toEqual(new Date(+end + 8 * 3_600_000));
    const choice = {
      off: false,
      hideText: false,
      pausedUntil: morning.toISOString(),
    };
    expect(isWanted(choice, +morning - 1)).toBe(false);
    expect(isWanted(choice, +morning)).toBe(true);
  }
});

test.each(zones)("local dates on either side of leap day in %s", (zone) => {
  vi.stubEnv("TZ", zone);
  const clock = { hour: "numeric", minute: "2-digit" } as const;
  const styles = {
    time: { timeStyle: "short" },
    clock,
    log: { ...clock, hour: "2-digit" },
    weekday: { weekday: "long" },
    pause: { ...clock, weekday: "long" },
    invite: { ...clock, day: "numeric", month: "long" },
    day: { day: "numeric", month: "short" },
    date: { dateStyle: "medium" },
    long: { dateStyle: "long" },
    full: { dateStyle: "full" },
    thisYear: { ...clock, day: "numeric", month: "short" },
    history: { dateStyle: "medium", timeStyle: "short" },
    message: { dateStyle: "full", timeStyle: "short" },
    conversation: { dateStyle: "full", timeStyle: "medium" },
  } as const;
  for (const at of [new Date(2024, 1, 29, 23, 59), new Date(2024, 2, 1)]) {
    for (const style of Object.keys(styles) as (keyof typeof styles)[]) {
      expect(localFormat(style).format(at)).toBe(
        at.toLocaleString(undefined, { ...styles[style], timeZone: zone }),
      );
    }
  }
});

test.each(zones)("ordering and edits use instants in %s", (zone) => {
  vi.stubEnv("TZ", zone);
  // The clock in Los Angeles repeats the hour starting at 1 am.
  const first = "2024-11-03T01:59:00-07:00";
  const last = "2024-11-03T01:01:00-08:00";
  const message = {
    id: "1",
    sentAt: last,
    editedAt: last,
    text: "New",
    run: { number: 1 },
  } as Message;
  const asking = { question: { askedAt: first }, number: 1 } as Run;
  expect(isAbout(message, asking)).toBe(true);
  const news = { kind: "changed", channelId: "1", message } as const;
  const edits = new Map([["1", first]]);
  expect(changeFrom(news, "1", { edits })).toEqual(["edited", "1"]);
  expect(changeFrom(news, "1", { edits })).toBe(undefined);
  expect(withText(message, { ...message, editedAt: first, text: "Old" })).toBe(
    message,
  );
  const chat = { id: "1", lastAt: first, people: [], closed: false };
  const list = newestFirst({ ok: true, conversations: [chat] }, "1", message);
  expect(list.ok && list.conversations[0]?.lastAt).toBe(last);
  const people = [first, last].map((joinedAt, i) => ({
    id: String(i),
    name: String(i),
    role: "member" as const,
    joinedAt,
  }));
  expect(orderedMembers(people, "", "", false, "latest")[0]?.joinedAt).toBe(
    last,
  );
  const skills = [first, last].map(
    (changedAt, i) =>
      ({ name: String(i), description: "", changedAt }) as Skill,
  );
  expect(matchingSkills(skills, "", true)[0]?.changedAt).toBe(last);
});
