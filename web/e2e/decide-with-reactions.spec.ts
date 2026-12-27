import { expect } from "@playwright/test";
import { startTeam, test } from "./journey";
import type { Person } from "./person";

test("eight answers survive an edit and a departure", async ({ open }) => {
  const { ana, bo } = await startTeam(open, { phone: true });
  const { pathname } = new URL(ana.page.url());
  const [, , workspace, , channel] = pathname.split("/");
  const acme = `/workspaces/${workspace}`;
  async function join(name: string) {
    const person = await open(name);
    const invite = await ana.ask("POST", `${acme}/invitations`);
    await person.createAccount({ invitation: invite.code });
    return person;
  }
  const cal = await join("Cal");
  const dee = await join("Dee");
  const eli = await join("Eli");
  const fay = await join("Fay");
  const gus = await join("Gus");
  const hal = await join("Hal");
  const ivy = await join("Ivy");

  const question = "Friday or Monday?";
  const edited = "Release on Friday or Monday?";
  await ana.say(question);
  await bo.sees(question);
  const row = ana.message(question);
  const id = await row.getAttribute("data-message-id");
  const path = `${acme}/channels/${channel}/messages/${id}/reactions/`;
  function add(person: Person, emoji: string) {
    return person.ask("PUT", path + encodeURIComponent(emoji));
  }
  await add(bo, "👍");
  await add(cal, "👍");
  await add(dee, "👀");
  await add(eli, "👍🏽");
  await add(fay, "👀");
  await expect(ana.button("👍 Bo and Cal")).toBeVisible();
  await expect(ana.button("👀 Dee and Fay")).toBeVisible();
  await expect(ana.button("👍🏽 Eli")).toBeVisible();
  await row.hover();
  await row.getByRole("button", { name: "Edit" }).click();
  await ana.page.getByLabel("Edit message").fill(edited);
  await ana.button("Save changes").click();
  await expect(bo.message(edited)).toContainText("(edited)");
  await expect(bo.button("👍 You and Cal")).toHaveAttribute(
    "aria-pressed",
    "true",
  );

  await add(gus, "❤");
  await add(hal, "❤️");
  await add(ivy, "👀");
  await add(fay, "👍");
  await fay.ask("DELETE", path + encodeURIComponent("👀"));
  await expect(ana.button("👀 Dee and Ivy")).toBeVisible();
  const leaving = await hal.ask("GET", "/me");
  await ana.ask("DELETE", `${acme}/members/${leaving.id}`);
  await ana.page.reload();
  await expect(ana.message(edited)).toContainText("(edited)");
  await expect(ana.button("👍 Bo, Cal and Fay")).toBeVisible();
  await expect(ana.button("👀 Dee and Ivy")).toBeVisible();
  await bo.button("Show names").tap();
  await expect(
    bo.message(edited).getByRole("list", { name: "Who reacted" }),
  ).toHaveText("👍 You, Cal and Fay👀 Dee and Ivy👍🏽 Eli❤️ Gus and Hal");
});

test("a failed switch keeps Bo's first answer", async ({ open }) => {
  const { ana, bo } = await startTeam(open);
  const text = "Friday or Monday?";
  await ana.say(text);
  await bo.sees(text);
  const row = bo.message(text);
  await row.hover();
  await bo.button("React").click();
  await bo.button("👍").click();
  await expect(row.getByRole("group")).toHaveCount(0);
  await expect(ana.button("👍 Bo")).toBeVisible();

  const requests: string[] = [];
  let release!: () => void;
  const wait = new Promise<void>((resolve) => {
    release = resolve;
  });
  await bo.page.route("**/reactions/*", async (route) => {
    requests.push(route.request().method());
    await wait;
    await route.abort();
  });
  try {
    await row.hover();
    await bo.button("React").click();
    await bo.button("👀").click();
    await expect(row.getByRole("status")).toHaveText("Saving 👀…");
    await bo.button("👍 You").click();
    await expect(bo.button("👍 You")).toHaveCount(0);
  } finally {
    release();
  }
  await expect(row.getByRole("alert")).toContainText("can't be reached");
  await expect(bo.button("👍 You")).toHaveAttribute("aria-pressed", "true");
  await expect(bo.button("👀 You")).toHaveCount(0);
  await expect(ana.button("👍 Bo")).toBeVisible();
  expect(requests).toEqual(["PUT"]);
});
