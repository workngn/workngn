import { readFileSync } from "node:fs";
import { expect, test } from "vitest";

const read = (path: string) => readFileSync(`../${path}`, "utf8");
const page = read("docs/architecture.md").split("\n## ");

function chapter(title: string) {
  return expect(page.find((part) => part.startsWith(`${title}\n`)));
}

function numberIn(path: string, pattern: RegExp) {
  const match = read(path).match(pattern);
  if (!match?.[1]) throw new Error(`Missing ${pattern} in ${path}`);
  return Number(match[1]);
}

test("the architecture uses the current limits for live updates and chat", () => {
  const days = /interval '(\d+) days'/;
  chapter("The parts").toContain(
    `${numberIn("internal/events/events.go", days)}-day list`,
  );
  chapter("The path of one live update").toContain(
    `within ${numberIn("internal/events/events.go", /loadLimit = (\d+) \* time\.Second/)} seconds`,
  );
  chapter("How reactions work").toContain(
    `page of ${numberIn("internal/messages/messages.go", /pageSize\s+= (\d+)/)} messages`,
  );
  const emoji = read("internal/messages/emoji.txt").trim().split(/\s+/);
  chapter("How reactions work").toContain(
    `a list of Unicode's ${emoji.length.toLocaleString("en-US")} emoji`,
  );
  chapter("How mentions and the inbox work").toContain(
    `come back for ${numberIn("internal/inbox/inbox.go", days)} days`,
  );
  chapter("How direct messages work").toContain(
    `2 to ${numberIn("internal/channels/direct.go", /maxGroup = (\d+)/)} people`,
  );
});

test("the architecture uses the current search and offline limits", () => {
  chapter("How search works").toContain(
    `up to ${numberIn("internal/httpapi/linked.go", /linkedLimit = (\d+)/)} IDs`,
  );
  chapter("How search works").toContain(
    `above messages, ${numberIn("internal/tickets/search.go", /searchPage = (\d+)/)} at a time`,
  );
  chapter("If a part of the page breaks").toContain(
    `last ${numberIn("web/src/lastSeen.ts", /const limit = (\d+)/)} places`,
  );
  chapter("If a part of the page breaks").toContain(
    `older than ${numberIn("web/src/outbox.ts", /tooOld = (\d+) \* 60 \* 60 \* 1000/)} hours`,
  );
});
