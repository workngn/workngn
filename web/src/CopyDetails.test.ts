import { createElement as h } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { expect, test } from "vitest";
import { AgentTools } from "./AgentTools";
import { CopyDetails, HelpBeside } from "./CopyDetails";
import { Note, ProblemHelp } from "./design";
import { CantShow, NotLoaded } from "./NotLoaded";
import { agent, agentProps, answers, draw } from "./pageRender";
import { unreachable } from "./replies";
import { Broken } from "./SafetyNet";

test.each(["page", "part", "line"] as const)(
  "a broken %s offers details even outside the router",
  (size) => {
    const html = renderToStaticMarkup(
      h(Broken, {
        size,
        onlyReload: size === "page",
        unsent: true,
        onTry: () => {},
      }),
    );
    expect(html).toContain("Copy details");
    expect(html).toContain("person who runs the server");
  },
);

test("a workspace that cannot load offers details without relying on its name", () => {
  const html = draw(
    h(NotLoaded, {
      loading: "Loading",
      title: "MARKED can't be shown",
      problem: { message: unreachable },
      onTry: () => {},
    }),
  );
  expect(html).toContain("Copy details");
});

test("a server failure offers help, a missing title doesn't", () => {
  const show = (message: string) =>
    draw(h(CantShow, { title: "The ticket can't be shown", message }));
  expect(show("Write a title.")).not.toContain("Copy details");
  expect(show("The server had a problem. Try again.")).toContain(
    "Copy details",
  );
});

test("a tool that needs an owner lets a member copy details", () => {
  answers({
    ok: true,
    tools: [
      { id: "one", name: "MARKED", on: true, needsOwner: true, actions: [] },
    ],
  });
  const html = draw(
    h(AgentTools, { ...agentProps("bo"), agent, runner: "runner" }),
  );
  expect(html).toContain("Copy details");
  expect(html).toContain("workspace owner");
});

test("a full disk needs help but a form mistake does not", () => {
  const show = (children: string) =>
    draw(
      h(
        ProblemHelp,
        { value: HelpBeside },
        h(Note, { kind: "problem", children }),
      ),
    );
  expect(show("Write a title.")).not.toContain("Copy details");
  expect(
    show("Not sent. The server's disk is full, so nothing can be saved."),
  ).toContain("Copy details");
});

test("a short break doesn't ask for a report", () => {
  const show = (after?: number) =>
    draw(h(CopyDetails, { message: unreachable, after }));
  expect(show()).toContain("Copy details");
  expect(show(60_000)).not.toContain("Copy details");
});

test("a lost answer beside a button can be tried again before it needs a report", () => {
  const show = (message: string) => draw(h(HelpBeside, { message }));
  expect(show(unreachable)).not.toContain("Copy details");
  expect(
    show("No reply from the server. The invite link may still work."),
  ).not.toContain("Copy details");
  expect(show("The server had a problem. Try again.")).toContain(
    "Copy details",
  );
});
