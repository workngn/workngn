import { createElement as make } from "react";
import { renderToStaticMarkup as draw } from "react-dom/server";
import { expect, test } from "vitest";
import {
  Blocked,
  HiddenBlocker,
  LinkedTicket,
  LinkedTickets,
  Tag,
  TagChoice,
  TagColorChoice,
  TicketLink,
  tagColors,
} from "./index";
import { file } from "./reading";

const all = [
  { id: "1", name: "bug", color: "pink" },
  { id: "2", name: "design", color: "purple" },
] as const;

test("a label is a dot and a name, and never looks like a state", () => {
  const html = draw(make(Tag, { name: "bug", color: "pink" }));
  expect(html).toBe(
    '<span class="w-tag"><span class="w-tag-dot w-tag-pink"></span><span class="w-tag-name">bug</span></span>',
  );
  expect(html).not.toContain("w-label");
});

test("every color of a label has a word and a rule in the styles", () => {
  const css = file("./parts.css");
  for (const [color, word] of Object.entries(tagColors)) {
    expect(word).toMatch(/^[A-Z][a-z]+$/);
    expect(css).toContain(`var(--w-tag-${color})`);
  }
});

test("the choice shows the chosen labels, each with a way to take it away", () => {
  const html = draw(
    make(TagChoice, {
      name: "Filter by label",
      all: [...all],
      chosen: ["2"],
      onChange: () => {},
      onClear: () => {},
      startOpen: true,
    }),
  );
  expect(html).toContain("Filter by label");
  expect(html).toContain('1<span class="w-hidden-text"> chosen</span>');
  expect(html.match(/type="checkbox"/g)).toHaveLength(2);
  expect(html).toContain("Remove the label design");
  expect(html).not.toContain("Remove the label bug");
  expect(html).toContain("Clear");
});

test("without a choice there is nothing to clear, and no labels says so", () => {
  const html = draw(
    make(TagChoice, {
      name: "Labels",
      all: [],
      chosen: [],
      onChange: () => {},
      onClear: () => {},
      startOpen: true,
    }),
  );
  expect(html).not.toContain("Clear");
  expect(html).toContain("No labels yet.");
});

test("the colors of a label are buttons with words, and one is pressed", () => {
  const html = draw(
    make(TagColorChoice, { name: "Color", value: "teal", onChange: () => {} }),
  );
  expect(html.match(/<button/g)).toHaveLength(Object.keys(tagColors).length);
  expect(html.match(/aria-pressed="true"/g)).toHaveLength(1);
  expect(html).toMatch(/aria-pressed="true"[^>]*>.*?Teal/);
});

test("a ticket in a message is one link with number, title, status and who has it", () => {
  const html = draw(
    make(TicketLink, {
      number: "APP-12",
      title: "Login fails for me",
      status: "In progress",
      stage: "going",
      assignee: { name: "Ana", sign: "A" },
      href: "/tickets/12",
    }),
  );
  expect(html).toMatch(
    /^<a class="w-ticket-link w-ticket-link-going" href="\/tickets\/12">/,
  );
  const words = html
    .replace(/<svg.*?<\/svg>|<[^>]*>/g, " ")
    .replace(/\s+/g, " ");
  expect(words).toContain(
    "APP-12 Login fails for me In progress A , Ana has it",
  );
});

test("the end of a ticket shows in the sign and the title, not only in color", () => {
  const css = file("./parts.css");
  expect(css).toMatch(
    /\.w-ticket-link-cancelled \.w-ticket-link-title \{\s*text-decoration: line-through;/,
  );
  const sign = (stage: "waiting" | "going" | "done" | "cancelled") =>
    /<svg.*?<\/svg>/.exec(
      draw(
        make(TicketLink, {
          number: "A-1",
          title: "x",
          status: "s",
          stage,
          href: "/t",
        }),
      ),
    )?.[0];
  const all = (["waiting", "going", "done", "cancelled"] as const).map(sign);
  expect(new Set(all).size).toBe(4);
});

test("linked tickets are a named list, and a link can be taken away", () => {
  const html = draw(
    make(
      LinkedTickets,
      { name: "Blocked by" },
      make(LinkedTicket, {
        number: "OPS-4",
        title: "Renew the certificate",
        status: "Todo",
        stage: "waiting",
        href: "/t/4",
        onRemove: () => {},
      }),
      make(HiddenBlocker),
    ),
  );
  expect(html).toMatch(
    /^<section class="w-linked" aria-labelledby="[^"]+"><h3 /,
  );
  expect(html.match(/<li /g)).toHaveLength(2);
  expect(html).toContain('href="/t/4"');
  expect(html).toContain("Remove the link to OPS-4");
  expect(html).toContain("A ticket you can&#x27;t see");
});

test("the mark for a blocked ticket has a sign and the word", () => {
  const html = draw(make(Blocked));
  expect(html).toContain("<svg");
  expect(html).toContain("Blocked");
});
