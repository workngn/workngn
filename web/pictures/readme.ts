import { execFileSync } from "node:child_process";
import { mkdirSync, writeFileSync } from "node:fs";
import { startTeam, test } from "../e2e/journey";
import type { Person } from "../e2e/person";
import { databaseName } from "../e2e/worker";

// Takes the picture of the app for the README of the project, light and dark, with made-up people.
// Run it with: scripts/e2e.sh --config pictures/config.ts

const folder = "../docs/pictures"; // the tests run in web/
const { expect } = test; // a second import of Playwright, from this folder, would break it

const problem = "Login fails when the email has a capital letter.";
const before = [
  ["Mia", "The new start page is online. Thanks for all the testing!"],
  ["Bo", "Looks good on my phone too. Version 2.4 can go out on Thursday."],
  ["Sam", problem],
] as const;
const answers = [
  [
    "Ana",
    "Seen it too. My phone writes the first letter as a capital by itself.",
  ],
  [
    "Bo",
    "**Found it.** We compare the email exactly as it was typed. My plan:\n\n1. Save every email in small letters\n2. Compare it in small letters too\n3. Add a test with `Sam@example.com`",
  ],
  ["Sam", "Then I'll make a ticket of it."],
] as const;
const after = [
  ["Mia", "I'm writing the release notes. What is still open for 2.4?"],
  ["Sam", "Only this one, and Bo is on it:\n\nAPP-1"],
] as const;

// A Tuesday morning: the channel, the thread with the line about the ticket, and the channel again.
const day = "2026-12-22";
const times: [text: string, time: string][] = [
  [before[0][1], "09:04"],
  [before[1][1], "09:11"],
  [before[2][1], "09:26"],
  [answers[0][1], "09:31"],
  [answers[1][1], "09:48"],
  [answers[2][1], "09:52"],
  ["Sam created APP-1", "09:53"],
  [after[0][1], "10:15"],
  [after[1][1], "10:18"],
];

/** The test writes everything within seconds. This spreads it over the morning. */
function spreadOut() {
  const place = new URL(process.env.E2E_MAIN_DATABASE_URL ?? "");
  place.pathname = `/${databaseName}`;
  const sent = Object.fromEntries(
    times.map(([text, time]) => [text, new Date(`${day}T${time}`)]),
  );
  const count = execFileSync("psql", [
    ...["-X", "-q", "-t", "-A", "-v", "ON_ERROR_STOP=1", place.href, "-c"],
    `WITH changed AS (UPDATE messages SET sent_at = sent.value::timestamptz
        FROM json_each_text($sent$${JSON.stringify(sent)}$sent$) AS sent
        WHERE sent.key = messages.text RETURNING 1)
      SELECT count(*) FROM changed`,
  ]);
  expect(Number(String(count))).toBe(times.length);
}

test("take the picture for the README", async ({ open }) => {
  test.setTimeout(150_000);
  const { ana, bo } = await startTeam(open);
  const { page } = ana;
  const people: Record<string, Person> = { Ana: ana, Bo: bo };
  for (const name of ["Sam", "Mia"]) {
    const person = await open(name);
    await person.joinWith(await ana.createInviteLink(), "Acme");
    people[name] = person;
  }
  const personOf = (name: string) => {
    const person = people[name];
    if (!person) throw new Error(`${name} isn't here`);
    return person;
  };
  const menu = page.getByRole("navigation");

  for (const name of ["design", "releases", "app"]) {
    await menu.getByRole("link", { name: "All channels" }).click();
    await ana.button("Create channel").click();
    await page.getByLabel("Name").fill(name);
    await ana.button("Create channel").click();
    await ana.heading(`# ${name}`).waitFor();
  }
  const channel = page.url();
  for (const [name, prefix, home] of [
    ["App", "APP", "# app"],
    ["Website", "WEB", "# design"],
  ] as const) {
    await menu.getByRole("link", { name: "All projects" }).click();
    await ana.button("Create project").click();
    await page.getByLabel("Name").fill(name);
    await page.getByLabel("Prefix").fill(prefix);
    await page.getByLabel("Home channel").selectOption(home);
    await ana.button("Create project").click();
    await ana.heading(name).waitFor();
  }
  for (const name of ["Sam", "Mia", "Bo"]) {
    const person = personOf(name);
    await person.page.goto(channel);
    await person.button("Join channel").click();
  }
  await page.goto(channel);

  const say = async (name: string, text: string, box: string) => {
    const person = personOf(name);
    const field = person.page.getByRole("textbox", { name: box, exact: true });
    await field.fill(text);
    await field.press("Enter");
    await person.hasSentAll();
  };
  const openThread = async ({ page }: Person) => {
    const row = page
      .getByRole("main")
      .getByRole("listitem")
      .filter({ hasText: problem });
    await row.hover();
    await row
      .getByRole("link", { name: /Reply|repl(y|ies)/ })
      .first()
      .click();
  };
  for (const [name, text] of before) await say(name, text, "Message #app");
  for (const [name, text] of answers) {
    const person = personOf(name);
    if (!person.page.url().includes("/t/")) await openThread(person);
    await say(name, text, "Reply");
  }
  // Sam's plan becomes ticket APP-1. The conversation stays the same one.
  const { page: sams } = personOf("Sam");
  await sams.getByRole("button", { name: "Create ticket" }).click();
  const form = sams.getByRole("form", { name: "Create a ticket" });
  await form.getByLabel("Title").fill(problem.replace(/\.$/, ""));
  await form.getByLabel("Project").selectOption("App (APP)");
  await form.getByRole("button", { name: "Create ticket" }).click();
  await sams.getByRole("link", { name: /APP-1/ }).first().click();
  for (const [field, value] of [
    ["Status", "In progress"],
    ["Priority", "High"],
    ["Assignee", "Bo"],
  ] as const) {
    const saved = sams.waitForResponse((r) => r.request().method() !== "GET");
    await sams.getByLabel(field).selectOption(value);
    await saved;
  }
  await sams.goto(channel);
  for (const [name, text] of after) await say(name, text, "Message #app");

  await expect(page.getByRole("main")).toContainText("In progress");
  spreadOut();
  await page.clock.setFixedTime(new Date(`${day}T10:20`));
  await page.reload();
  await expect(page.getByRole("main")).toContainText("10:18");
  await expect(page.getByRole("complementary")).toContainText("09:53");
  await page.setViewportSize({ width: 1200, height: 720 });
  await page.mouse.move(0, 0); // buttons that only show under the mouse
  await page.evaluate(() => (document.activeElement as HTMLElement).blur());
  mkdirSync(folder, { recursive: true });
  for (const colorScheme of ["light", "dark"] as const) {
    await page.emulateMedia({ colorScheme, reducedMotion: "reduce" });
    const picture = await page.screenshot();
    const line = await page.evaluate(() =>
      getComputedStyle(document.body).getPropertyValue("--w-control-border"),
    );
    writeFileSync(
      `${folder}/app-${colorScheme}.webp`,
      await framed(picture, line),
    );
  }

  /** Round corners and a fine line, as WebP. The browser can do it, so this needs no other program. */
  async function framed(png: Buffer, line: string) {
    const data = await (await page.context().newPage()).evaluate(
      async ([address, color]) => {
        const image = new Image();
        image.src = address ?? "";
        await image.decode();
        const canvas = document.createElement("canvas");
        canvas.width = image.naturalWidth;
        canvas.height = image.naturalHeight;
        const pen = canvas.getContext("2d");
        if (!pen) throw new Error("This browser can't draw");
        pen.roundRect(1, 1, canvas.width - 2, canvas.height - 2, 24);
        pen.save();
        pen.clip();
        pen.drawImage(image, 0, 0);
        pen.restore();
        pen.strokeStyle = color ?? "";
        pen.lineWidth = 2;
        pen.stroke();
        return canvas.toDataURL("image/webp", 0.86);
      },
      [`data:image/png;base64,${png.toString("base64")}`, line],
    );
    return Buffer.from(data.split(",")[1] ?? "", "base64");
  }
});
