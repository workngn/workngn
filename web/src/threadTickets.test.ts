import { expect, test } from "vitest";
import type { Channel } from "./channels";
import type { Project } from "./projects";
import {
  fittingProjects,
  likelyProject,
  takesTickets,
  titleFrom,
} from "./threadTickets";

const channel = (id: string, more: Partial<Channel> = {}) =>
  ({ id, name: id, private: false, archived: false, ...more }) as Channel;
const project = (id: string, homeChannelId: string): Project => ({
  id,
  name: id,
  prefix: id.toUpperCase(),
  homeChannelId,
});
const channels = [
  channel("app"),
  channel("web"),
  channel("old", { archived: true }),
  channel("secret", { private: true }),
  channel("board", { private: true }),
];
const projects = channels.map(({ id }) => project(`in-${id}`, id));

test("only projects that the same people see fit", () => {
  const fits = (id: string) =>
    fittingProjects(projects, channels, id).map((one) => one.id);
  expect(fits("app")).toEqual(["in-app", "in-web"]);
  expect(fits("secret")).toEqual(["in-secret"]);
  expect(fits("old")).toEqual([]);
  expect(fits("unknown")).toEqual([]);
  // The project's channel went away a moment ago.
  expect(fittingProjects([project("x", "gone")], channels, "app")).toEqual([]);
});

test("threads of a conversation or an archived channel never become tickets", () => {
  expect(takesTickets(channels, "app")).toBe(true);
  expect(takesTickets(channels, "secret")).toBe(true);
  expect(takesTickets(channels, "old")).toBe(false);
  expect(takesTickets(channels, "a conversation")).toBe(false); // the list has only channels
});

test("a project is chosen already if there's no doubt", () => {
  const [app, web] = [project("a", "app"), project("w", "web")];
  expect(likelyProject([app, web], "app")).toBe("a");
  expect(likelyProject([web], "app")).toBe("w");
  expect(likelyProject([app, web], "other")).toBe("");
  expect(likelyProject([app, project("b", "app")], "app")).toBe("");
  expect(likelyProject([], "app")).toBe("");
});

const title = (text: string) => titleFrom({ text });

test("the title is the first line, without formatting", () => {
  expect(title("Login fails\nOnly in Safari")).toBe("Login fails");
  expect(title("\n\n  **Login** `fails` in _Safari_ ")).toBe(
    "Login fails in Safari",
  );
  expect(title("- Login fails\n- Search is slow")).toBe("Login fails");
  expect(title("> Login fails\n\nMe too")).toBe("Login fails");
  expect(title("```\nerror 42\n```")).toBe("error 42");
  expect(title("See [the page](https://example.com)")).toBe("See the page");
  expect(title("")).toBe("");
});

test("a long first line ends after a word, and still fits", () => {
  const long = title("word ".repeat(100));
  expect(long).toMatch(/word…$/);
  expect([...long].length).toBeLessThanOrEqual(200);
  expect([...title("🙂".repeat(300))]).toHaveLength(200);
  expect(title("🙂".repeat(200))).toBe("🙂".repeat(200));
});

const mentions = [
  { id: "a", name: "Ana" },
  { id: "b", name: "Bo" },
];

test("the title leaves out a person mentioned at the start", () => {
  const text = "<@person:a> the login fails";
  expect(titleFrom({ text, mentions })).toBe("the login fails");
});

test("the title leaves out several people at the start", () => {
  const text = "<@person:a> <@person:b> the login fails";
  expect(titleFrom({ text, mentions })).toBe("the login fails");
});

test.each(["<@person:a>,", "<@person:a>:", "<@person:a>, <@person:b>:"])(
  "the title leaves out leading mentions and punctuation in %s",
  (start) => {
    expect(title(`${start} the login fails`)).toBe("the login fails");
  },
);

test("the title keeps a message made up of mentions, commas and colons", () => {
  const text = "<@person:a>, <@person:b>:";
  expect(titleFrom({ text, mentions })).toBe("@Ana, @Bo:");
});

test("the title leaves out an agent mentioned at the start", () => {
  expect(title("<@agent:x> the login fails")).toBe("the login fails");
});

test("the title leaves out @channel at the start", () => {
  expect(title("<@channel> the login fails")).toBe("the login fails");
});

test("the title drops the first mention and shows later mentions as names", () => {
  const text = "<@person:b> and <@person:x>, tell <@channel>";
  expect(titleFrom({ text, mentions })).toBe("and @someone, tell @channel");
});

test("the title keeps a mention in the middle", () => {
  const text = "Tell <@person:a> the login fails";
  expect(titleFrom({ text, mentions })).toBe("Tell @Ana the login fails");
});

test("the title keeps a mention when it is the whole message", () => {
  expect(titleFrom({ text: "<@person:b>", mentions })).toBe("@Bo");
});

test("a title keeps mentions inside code as typed", () => {
  expect(titleFrom({ text: "Tell <@person:a> `<@person:a>`", mentions })).toBe(
    "Tell @Ana <@person:a>",
  );
  expect(title("```\n<@channel>\n```")).toBe("<@channel>");
});

test.each(["**Bo**", "**Bo  Cy**"])(
  "the title keeps the name %s as written",
  (name) => {
    expect(
      titleFrom({ text: "**Ask** <@person:b>", mentions: [{ id: "b", name }] }),
    ).toBe(`Ask @${name}`);
  },
);

test("a title still shortens spaces inside code beside a name", () => {
  expect(titleFrom({ text: "Tell <@person:b> `a   b`", mentions })).toBe(
    "Tell @Bo a b",
  );
});
