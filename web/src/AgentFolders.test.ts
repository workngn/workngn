import { expect, test } from "vitest";
import { removalMessage } from "./AgentFolders";

const app = {
  projectId: "1",
  prefix: "APP",
  projectName: "Web app",
  name: "app",
  removed: false,
};

test("only a fresh approval for the same project clears the removal notice", () => {
  const notice = "No new work starts in app.";
  expect(removalMessage(app, [])).toBe(notice);
  expect(removalMessage(app, [{ ...app, removed: true }])).toBe(notice);
  expect(removalMessage(app, [{ ...app, projectId: "2" }])).toBe(notice);
  expect(removalMessage(app, [{ ...app }])).toBe("");
});
