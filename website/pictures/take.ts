import { startTeam, test } from "../../web/e2e/journey";
import type { Person } from "../../web/e2e/person";

// Takes every picture of the product that the website shows, with made-up people.
// To add one, call take() with a new name when the page looks right.

const folder = "../website/content/pictures"; // the tests run in web/

const talk = [
  ["Sam", "Login fails when the email has a capital letter."],
  [
    "Ana",
    "Seen it too. My phone writes the first letter as a capital by itself.",
  ],
  [
    "Bo",
    "**Found it.** We compare the email exactly as it was typed. My plan:\n\n1. Save every email in small letters\n2. Compare it in small letters too\n3. Add a test with `Sam@example.com`",
  ],
  ["Mia", "People who already signed up with capitals need the same change."],
] as const;

test("take the pictures", async ({ open }) => {
  const { ana, bo } = await startTeam(open);
  const people: Record<string, Person> = { Ana: ana, Bo: bo };
  for (const name of ["Sam", "Mia"]) {
    const person = await open(name);
    await person.joinWith(await ana.createInviteLink(), "Acme");
    people[name] = person;
  }

  await ana.page.getByRole("link", { name: "All channels" }).click();
  await ana.heading("All channels").waitFor();
  await ana.page.getByLabel("Name").fill("app");
  await ana.button("Create channel").click();
  await ana.heading("# app").waitFor();
  const channel = ana.page.url();

  for (const [name, text] of talk) {
    const person = people[name];
    if (!person) throw new Error(`${name} isn't here`);
    const { page } = person;
    if (person !== ana && !page.url().startsWith(channel)) {
      await page.goto(channel);
      await person.button("Join channel").click();
    }
    const box = page.getByRole("textbox", { name: "Message #app" });
    await box.fill(text);
    await box.press("Enter");
    await person.hasSentAll();
  }
  await ana.page.getByText("already signed up").waitFor();
  await take(ana, "channel", 620, 860);

  await ana.page.getByRole("link", { name: "Members" }).click();
  await ana.heading("Members of Acme").waitFor();
  await take(ana, "members", 400);
});

/** Four versions of the page without the list beside it: light and dark, wide and on a phone. */
async function take(
  { page }: Person,
  name: string,
  wideHeight: number,
  phoneHeight = 700,
) {
  const main = page.getByRole("main");
  await page.mouse.move(0, 0); // buttons that only show under the mouse
  await main.evaluate(() => (document.activeElement as HTMLElement).blur());
  for (const [size, width, height] of [
    ["", 976, wideHeight],
    ["-phone", 390, phoneHeight],
  ] as const) {
    await page.setViewportSize({ width, height });
    for (const colorScheme of ["light", "dark"] as const) {
      await page.emulateMedia({ colorScheme, reducedMotion: "reduce" });
      await main.screenshot({
        path: `${folder}/${name}${size}-${colorScheme}.png`,
      });
    }
  }
  // Back to a wide page, so the next picture finds the menu.
  await page.setViewportSize({ width: 976, height: wideHeight });
}
