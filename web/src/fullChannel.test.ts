import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { expect, test } from "vitest";
import { Reactions } from "./MessageReactions";
import { matchingPeople } from "./personList";
import { whoReacted } from "./reactions";
import { createWhoToName } from "./whoToName";

const people = Array.from({ length: 300 }, (_, i) => ({
  id: String(i),
  name: `Member ${i}`,
  role: "member" as const,
  joinedAt: "2026-03-01T12:00:00Z",
}));

test("a reaction keeps its short preview and offers every name", () => {
  const html = renderToStaticMarkup(
    createElement(Reactions, {
      reactions: [{ emoji: "👍", people }],
      me: "299",
      canReact: true,
      onChoose: () => {},
      onFocusLost: () => {},
    }),
  );
  expect(html).toContain("280 others");
  expect(html).toContain("Show all names");
  expect(html).not.toContain("Member 298");
  const names = ["You", ...people.slice(0, -1).map((p) => p.name)];
  expect(whoReacted(people, "299", "all")).toBe(
    new Intl.ListFormat("en-GB").format(names),
  );
});

test("the last of 300 people can be found and mentioned", async () => {
  expect(matchingPeople(people, "299")).toEqual([people[299]]);
  const lookup = createWhoToName({
    me: "0",
    channels: [
      {
        id: "app",
        name: "app",
        joined: true,
        notify: "mentions",
        archived: false,
        general: false,
        private: true,
      },
    ],
    members: async () => ({ ok: true, members: people }),
    inside: async () => ({ ok: true, people }),
  });
  expect((await lookup("app"))?.offered.map((p) => p.id)).toEqual([
    ...people.slice(1).map((p) => p.id),
    "channel",
  ]);
});
