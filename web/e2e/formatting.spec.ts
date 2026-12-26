import { expect } from "@playwright/test";
import { startTeam, test } from "./journey";
import { refuse } from "./refusal";

const text = [
  "**Plan** for [today](https://example.com/plan):",
  "",
  "2. Test `login`",
  "5. <b>Rest</b>",
].join("\n");

test("Bo sees the formatting of Ana's message", async ({ open }) => {
  const { ana, bo } = await startTeam(open);
  await ana.say(text);

  const main = bo.page.getByRole("main");
  await expect(main.getByRole("strong").getByText("Plan")).toBeVisible();
  const link = main.getByRole("link", { name: "today" });
  await expect(link).toHaveAttribute("href", "https://example.com/plan");
  await expect(link).toHaveAttribute("target", "_blank");
  await expect(main.locator("ol ol > li")).toHaveText([
    "Test login",
    "<b>Rest</b>",
  ]);
  await expect(main.getByRole("code")).toHaveText("login");

  // Editing shows what Ana typed.
  await ana.button("Edit").click();
  await expect(ana.page.getByLabel("Edit message")).toHaveValue(text);
});

test("a message shows signs that nobody could see, and keeps them as they are", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  const typed =
    "Looks good\u{e0048}\u{e0069} \u202e**now**\u200b 👩‍💻 می\u200cخواهم";
  await ana.say(typed);
  await expect(bo.page.getByRole("main")).toContainText(
    "Looks good[U+E0048][U+E0069] [U+202E]now[U+200B] 👩‍💻 می\u200cخواهم",
  );
  await ana.button("Edit").click();
  await expect(ana.page.getByLabel("Edit message")).toHaveValue(typed);
});

test("a message that couldn't be sent has formatting too", async ({ open }) => {
  const ana = await open("Ana");
  await ana.signUp();
  await ana.createWorkspace("Acme");
  // Only sending fails. The page may load its messages again at any moment, and needs them.
  await ana.page.route("**/messages", (route) =>
    route.request().method() === "POST" ? refuse(route) : route.fallback(),
  );
  await ana.say("**Hello**");
  await expect(ana.button("Try again")).toBeVisible();
  const main = ana.page.getByRole("main");
  await expect(main.getByRole("strong")).toHaveText(["Ana", "Hello"]); // her name, and her word
});

test("pasted bullets stay under their number and a dash stays in its cell", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  const main = bo.page.getByRole("main");
  await ana.say("1. parent\n  - child\n  - another\n2. next");
  await expect(main.locator("ol ol > li > p")).toHaveText(["parent", "next"]);
  await expect(main.locator("ol ol > li:first-child > ul > li")).toHaveText([
    "child",
    "another",
  ]);

  const rows = "Item\tCost\n-\t9\nB\t3";
  await ana.say(rows);
  await expect(
    main.locator("p.text").filter({ hasText: "Cost" }),
  ).toHaveJSProperty("textContent", rows);

  await ana.say("- one\n- two");
  await ana.say("-\tthree\n-\tfour");
  await expect(main.locator("ul > li > p.text")).toHaveText([
    "child",
    "another",
    "one",
    "two",
    "three",
    "four",
  ]);
});
