import { expect, test } from "vitest";
import { projectSaveMessage } from "./projectChanges";

test("a late save says what counts now", () => {
  const saved = { id: "p", homeChannelId: "c", name: "Shop", prefix: "PAY" };
  expect(projectSaveMessage(saved, { ...saved })).toBe(
    "The changes are saved.",
  );
  expect(projectSaveMessage(saved, { ...saved, name: "Till" })).toBe(
    "You saved Shop (PAY). The project is now Till (PAY).",
  );
});
