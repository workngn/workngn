// The website has no React, so every drawing is also saved as a plain file in svg/.
// This test fails when a file no longer matches the code. To write the files again:
// UPDATE_SVG=1 pnpm vitest run src/design/svg.test.ts
import { existsSync, readFileSync, writeFileSync } from "node:fs";
import { createElement as make } from "react";
import { renderToStaticMarkup as draw } from "react-dom/server";
import { expect, test } from "vitest";
import {
  AgentAtWork,
  AgentSign,
  BrokenLine,
  CodePage,
  Icon,
  iconNames,
  Logo,
  NothingWaits,
  OwnComputer,
  OwnServer,
  SpeechBubbles,
  TalkToResult,
  TicketCheck,
} from "./index";

function onlySvg(html: string): string {
  const svg = /<svg.*<\/svg>/.exec(html)?.[0];
  if (!svg) throw new Error("Nothing was drawn");
  return svg;
}

const files: [string, string][] = [
  ["logo.svg", draw(make(Logo, { size: 28 }))],
  ["agent-sign.svg", onlySvg(draw(make(AgentSign, { name: "A" })))],
  [
    "agent-sign-small.svg",
    onlySvg(draw(make(AgentSign, { name: "A", small: true }))),
  ],
  ["talk-to-result.svg", draw(make(TalkToResult, {}))],
  ["nothing-waits.svg", draw(make(NothingWaits, {}))],
  ["broken-line.svg", draw(make(BrokenLine, {}))],
  ["speech-bubbles.svg", draw(make(SpeechBubbles, {}))],
  ["ticket-check.svg", draw(make(TicketCheck, {}))],
  ["agent-at-work.svg", draw(make(AgentAtWork, {}))],
  ["own-server.svg", draw(make(OwnServer, {}))],
  ["code-page.svg", draw(make(CodePage, {}))],
  ["own-computer.svg", draw(make(OwnComputer, {}))],
  ...iconNames.map((name): [string, string] => [
    `icon-${name}.svg`,
    draw(make(Icon, { name })).replace(
      "<svg ",
      '<svg xmlns="http://www.w3.org/2000/svg" ',
    ),
  ]),
];

test.each(files)("svg/%s is the same as in the code", (name, drawn) => {
  const place = new URL(`./svg/${name}`, import.meta.url);
  if (process.env.UPDATE_SVG) writeFileSync(place, `${drawn}\n`);
  expect(existsSync(place), `svg/${name} is missing`).toBe(true);
  expect(readFileSync(place, "utf8")).toBe(`${drawn}\n`);
});
