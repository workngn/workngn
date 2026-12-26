import { createElement } from "react";
import { expect, test, vi } from "vitest";
import { ConnectComputer } from "./ConnectComputer";
import type { Outcome } from "./computers";
import { draw, workspace } from "./pageRender";

// Render the step reached after a reply without starting the app or polling.
const reply = vi.hoisted(() => vi.fn());
vi.mock("react", async (load) => {
  const react = await load<typeof import("react")>();
  return {
    ...react,
    useState: (initial: unknown) => {
      const [value, set] = react.useState(initial);
      const { step, outcome } = reply();
      if (value && typeof value === "object") {
        if ("name" in value && value.name === "code") return [step, set];
        if ("state" in value && value.state === "asked") return [outcome, set];
      }
      return [value, set];
    },
  };
});

const found = { name: "Desk", system: "Linux" };
function show(step: object, outcome?: Outcome, member = false) {
  reply.mockReturnValue({ step, outcome });
  return draw(
    createElement(ConnectComputer, {
      base: "/w",
      workspace: { ...workspace, role: member ? "member" : "owner" },
      accountId: member ? "cy" : "bo",
      onSessionEnded: () => {},
    }),
  );
}

const wait = { name: "wait", found, here: false };

test("until the app answers, only the way back is offered", () => {
  const html = show({ name: "start" });
  expect(html).toContain("See all computers");
  expect(html).not.toContain("Connect this computer");
  expect(html).not.toContain("Check code");
});

test("an empty code form gives the commands for all three releases", () => {
  const html = show({ name: "code" });
  expect(html).toContain("workngn-runner connect https://example.com");
  expect(html).toContain("workngn-runner-beta");
  expect(html).toContain("workngn-runner-canary");
  expect(html).toContain("Check code");
  expect(html).not.toContain("Is this your computer?");
});

test.each([true, false])("check one computer (member %s)", (member) => {
  const html = show({ name: "check", found }, undefined, member);
  expect(html).toContain("Desk");
  expect(html).toContain("Linux");
  expect(html).toContain("can include source code");
  expect(html).toContain("Connect computer");
  expect(html).toContain("Enter another code");
});

test("a failed poll explains that it will ask again", () => {
  const html = show(wait, { ok: false, message: "No reply." });
  expect(html).toContain("No reply. Asking again…");
  expect(html).toContain("Now type yes on the computer");
  expect(html).not.toContain("Create an agent");
});

test("a forgotten answer points back to the computer list", () => {
  const html = show(wait, { ok: true, state: "forgotten" });
  expect(html).toContain("This page waited too long");
  expect(html).toContain("See all computers");
  expect(html).not.toContain("Create an agent");
});

test("a refusal in the app offers a retry without a command", () => {
  const html = show({ ...wait, here: true }, { ok: true, state: "refused" });
  expect(html).toContain("The answer was no");
  expect(html).toContain("Try again");
  expect(html).not.toContain("Enter another code");
});

test("an expired code and a connection have different next steps", () => {
  const late = show(wait, { ok: true, state: "ended" });
  expect(late).toContain("Too late");
  expect(late).toContain("Enter another code");
  const done = show(wait, { ok: true, state: "connected" });
  expect(done).toContain("Desk is connected");
  expect(done).toContain("Create an agent");
});
