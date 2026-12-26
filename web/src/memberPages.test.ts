import { createElement as make } from "react";
import { renderToStaticMarkup as draw } from "react-dom/server";
import { expect, test } from "vitest";
import { ComputerReadiness } from "./ComputerReadiness";
import { createComputers } from "./computers";
import { askOwner } from "./members";
import { WhoEdits } from "./NotYet";

const ana = {
  id: "1",
  name: "Ana",
  role: "owner",
  joinedAt: "2027-01-01",
} as const;
const cy = { ...ana, id: "2", name: "Cy" };

test("only an owner already in the channel can make it private", () => {
  expect(askOwner([ana, cy], [cy])).toBe("Ask Cy.");
  expect(askOwner([ana], [])).toBe("Add Ana first.");
});

test("the agent page names who can edit someone else's agent", () => {
  const words = (ownerName?: string, archived = false) =>
    draw(make(WhoEdits, { ownerName, archived }));
  expect(words("Cy")).toContain("Only Cy can edit this agent.");
  expect(words()).toBe("");
  expect(words("Cy", true)).toContain(
    "An archived agent can&#x27;t be edited.",
  );
});

test("only the computer owner gets setup commands and downloads", () => {
  const render = (mine: boolean) =>
    draw(
      make(ComputerReadiness, {
        mine,
        api: createComputers("http://test.local", "w", "1", () => {}),
        computer: {
          id: "c",
          name: "Desk",
          ownerName: "Cy",
          ownerId: "2",
          system: "Linux",
          status: "online",
          lastSeenAt: "",
          tools: {
            checkedAt: "2027-01-01T12:00:00Z",
            git: "missing",
            tools: [
              { tool: "claude", state: "ready", version: "2", key: "missing" },
            ],
          },
        },
      }),
    );
  expect(render(true)).toContain("Install Git");
  expect(render(true)).toContain("workngn-runner key");
  const other = render(false);
  expect(other).toContain("Git isn&#x27;t installed.");
  expect(other).not.toContain("Install Git");
  expect(other).not.toContain("workngn-runner key");
  expect(other).toContain("Ask Cy");
});
