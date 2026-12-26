// Uses the choice of people in a real browser, with the keyboard only, and listens to what a
// screen reader would hear. The part lies under the title of a side panel, inside a form, so
// this also shows that Escape and Enter go to the list first.
import { fileURLToPath } from "node:url";
import {
  afterAll,
  afterEach,
  beforeAll,
  beforeEach,
  expect,
  test,
} from "vitest";
import { file } from "./reading";

type Page = {
  setViewportSize(size: { width: number; height: number }): Promise<void>;
  setContent(html: string): Promise<void>;
  waitForSelector(find: string): Promise<unknown>;
  close(): Promise<void>;
  evaluate<Result>(run: () => Result): Promise<Result>;
  keyboard: {
    press(key: string): Promise<void>;
    type(text: string): Promise<void>;
  };
};
type Browser = { newPage(): Promise<Page>; close(): Promise<void> };
type Built = { output: { code?: string }[] }[];
// Not written in the imports, so their types stay out. Both need all of Node's.
const library = "@playwright/test";
const builder = "vite";

let browser: Browser | undefined;
let page: Page;
let html: string;

beforeAll(async () => {
  const { build } = (await import(builder)) as {
    build(settings: object): Promise<Built>;
  };
  const built = await build({
    configFile: false,
    // The test runner would ask for React's other form, which does not start here.
    mode: "production",
    oxc: { jsx: { development: false } },
    logLevel: "silent",
    define: { "process.env.NODE_ENV": '"production"' },
    build: {
      write: false,
      lib: {
        entry: fileURLToPath(new URL("./look/Try.tsx", import.meta.url)),
        formats: ["iife"],
        name: "Try",
      },
    },
  });
  const code = built[0]?.output[0]?.code ?? "";
  const styles = ["./tokens.css", "./base.css", "./parts.css"].map(file);
  const { chromium } = (await import(library)) as {
    chromium: { launch(): Promise<Browser> };
  };
  browser = await chromium.launch();
  html = `<!doctype html><html lang="en"><head><meta charset="utf-8">
<style>${styles.join("\n")}</style></head>
<body><div id="root"></div><script>${code.replaceAll("</script", "<\\/script")}</script></body></html>`;
}, 60_000);

// A page for each test, so that none needs what another one did.
beforeEach(async () => {
  if (!browser) throw new Error("Missing browser");
  page = await browser.newPage();
  await page.setContent(html);
  await page.waitForSelector("[role=combobox]");
  await page.evaluate(() =>
    document.querySelector<HTMLInputElement>("[role=combobox]")?.focus(),
  );
});

afterEach(async () => {
  await page.close();
});

afterAll(async () => {
  await browser?.close();
});

/** What the page shows and says right now. */
const now = () =>
  page.evaluate(() => {
    const field = document.querySelector<HTMLInputElement>("[role=combobox]");
    const text = (find: string) =>
      [...document.querySelectorAll(find)].map((one) => one.textContent ?? "");
    const at = field?.getAttribute("aria-activedescendant");
    return {
      typed: field?.value,
      focused: document.activeElement === field,
      open: field?.getAttribute("aria-expanded"),
      options: text("[role=option]"),
      active: at ? document.getElementById(at)?.textContent : undefined,
      selected: text("[role=option][aria-selected=true]"),
      chosen: text(".w-people-one"),
      heard: text("[role=status]").join(" "),
      message: document.querySelector("textarea")?.value,
      inMessage: document.activeElement === document.querySelector("textarea"),
      activeName: (() => {
        const id = document
          .querySelector("textarea")
          ?.getAttribute("aria-activedescendant");
        return id ? document.getElementById(id)?.textContent : undefined;
      })(),
      above: text(".w-people-list-above [role=option]"),
      changes: Number(text("#changes")[0]),
      closed: Number(text("#closed")[0]),
      sent: Number(text("#sent")[0]),
    };
  });
const press = async (...keys: string[]) => {
  for (const key of keys) await page.keyboard.press(key);
};

test("typing finds people, the arrows walk the list, and Enter picks", async () => {
  await page.keyboard.type("A");
  let seen = await now();
  expect(seen.options).toEqual([
    "AAna Pereira",
    "CChidi Adeyemi",
    "ClaudeAgent",
    "DDana Okafor",
  ]);
  expect(seen.open).toBe("true");
  expect(seen.active).toBe("AAna Pereira");
  expect(seen.heard).toContain("4 to choose from.");

  await press("ArrowDown");
  seen = await now();
  expect(seen.active).toBe("CChidi Adeyemi");
  expect(seen.selected).toEqual(["CChidi Adeyemi"]);
  await press("ArrowUp", "ArrowUp");
  expect((await now()).active).toBe("DDana Okafor"); // goes around
  await press("ArrowDown", "ArrowDown");

  await press("Enter");
  seen = await now();
  expect(seen.chosen).toEqual(["CChidi Adeyemi"]);
  expect(seen.heard).toContain("Chidi Adeyemi added. 1 of 3 chosen.");
  expect(seen).toMatchObject({ typed: "", focused: true, open: "false" });
  expect(seen.sent).toBe(0); // Enter picked, and did not send the form
});

test("Escape closes the list first, and only then the panel around it", async () => {
  await page.keyboard.type("zz");
  let seen = await now();
  expect(seen.heard).toContain("Nobody found.");
  await press("Escape");
  seen = await now();
  expect(seen.heard).not.toContain("Nobody found.");
  expect(seen.closed).toBe(0);
  await press("Escape");
  expect((await now()).closed).toBe(1);
});

test("Backspace in the empty field takes out the last one", async () => {
  await page.keyboard.type("ch");
  await press("Enter");
  await page.keyboard.type("zz");
  await press("Backspace", "Backspace");
  expect((await now()).chosen).toEqual(["CChidi Adeyemi"]);
  await press("Backspace");
  const seen = await now();
  expect(seen.chosen).toEqual([]);
  expect(seen.heard).toContain("Chidi Adeyemi removed. 0 of 3 chosen.");
});

test("no more than the most can be chosen, and a button takes one out", async () => {
  for (const start of ["an", "bo", "cl"]) {
    await page.keyboard.type(start);
    await press("Enter");
  }
  let seen = await now();
  expect(seen.chosen).toEqual(["AAna Pereira", "BBo Lindqvist", "ClaudeAgent"]);
  expect(seen.heard).toContain("3 of 3 chosen. That is the most.");
  await page.keyboard.type("d");
  seen = await now();
  expect(seen.options).toEqual([]);
  expect(seen.open).toBe("false");

  // Shift+Tab goes back to the button of the last one.
  await page.keyboard.press("Shift+Tab");
  const name = await page.evaluate(() =>
    document.activeElement?.getAttribute("aria-label"),
  );
  expect(name).toBe("Remove Claude, Agent");
  await press("Enter");
  seen = await now();
  expect(seen.chosen).toEqual(["AAna Pereira", "BBo Lindqvist"]);
  expect(seen.heard).toContain("Claude, Agent removed. 2 of 3 chosen.");
  expect(seen.focused).toBe(true);
});

test("with the list closed, Enter sends the form", async () => {
  expect((await now()).open).toBe("false");
  await press("Enter");
  expect(await now()).toMatchObject({ sent: 1, closed: 0 });
});

test("typing @ in a box to write in opens the names above it, and Enter chooses", async () => {
  await page.evaluate(() => document.querySelector("textarea")?.focus());
  await page.keyboard.type("Mail ana@example.com, hi @b");
  let seen = await now();
  // The "@" in the address opened nothing.
  expect(seen.above).toEqual(["BBo Lindqvist"]);
  expect(seen.activeName).toBe("BBo Lindqvist");
  expect(seen.heard).toContain("1 to choose from. Enter chooses Bo Lindqvist.");
  const before = seen.changes;

  await press("Enter");
  seen = await now();
  expect(seen.message).toBe("Mail ana@example.com, hi @Bo Lindqvist ");
  expect(seen.above).toEqual([]);
  expect(seen.inMessage).toBe(true);
  expect(seen.changes).toBe(before + 1); // the page heard that the text changed
  expect(seen.sent).toBe(0); // Enter chose, and did not send
});

test("the arrows walk the names, Tab chooses, and everyone can be named", async () => {
  await page.evaluate(() => document.querySelector("textarea")?.focus());
  await page.keyboard.type("Hi @b");
  await press("Enter");
  await page.keyboard.type("@c");
  let seen = await now();
  expect(seen.above).toEqual([
    "CChidi Adeyemi",
    "ClaudeAgent",
    "channelEveryone here",
  ]);
  await press("ArrowDown", "ArrowDown", "ArrowDown", "ArrowUp");
  expect((await now()).activeName).toBe("channelEveryone here");
  await press("Tab");
  seen = await now();
  expect(seen.message).toBe("Hi @Bo Lindqvist @channel ");
  expect(seen.inMessage).toBe(true); // Tab chose, and did not leave the box
});

test("Escape closes only the names, and Enter sends again", async () => {
  await page.evaluate(() => document.querySelector("textarea")?.focus());
  await page.keyboard.type("@d");
  // A name that starts with it comes before those that only hold it.
  expect((await now()).above[0]).toBe("DDana Okafor");
  await press("Escape");
  let seen = await now();
  expect(seen.above).toEqual([]);
  expect(seen.closed).toBe(0); // the panel around it stayed open
  expect(seen.message).toContain("@d");
  await page.keyboard.type("a");
  expect((await now()).above).toEqual([]); // stays closed for this name
  await press("Enter");
  seen = await now();
  expect(seen.sent).toBe(1);
  await press("Escape");
  expect((await now()).closed).toBe(1);
});

test("with large text the names scroll above the message box", async () => {
  await page.setViewportSize({ width: 640, height: 360 });
  await page.evaluate(() => {
    document.documentElement.style.fontSize = "32px";
    const box = document.querySelector("textarea");
    const place = box?.closest<HTMLElement>(".w-people-place");
    if (!place || !box) throw new Error("Missing message box");
    place.style.cssText = "position:fixed; top:180px; left:20px; width:600px";
    box.value = "";
    box.focus();
  });
  await page.keyboard.type("@");
  await page.waitForSelector(".w-people-list-above");
  const seen = await page.evaluate(() => {
    const list = document.querySelector(".w-people-list-above");
    if (!list) throw new Error("Missing names");
    const { top, bottom } = list.getBoundingClientRect();
    list.scrollTop = list.scrollHeight;
    return { top, bottom, scrolled: list.scrollTop };
  });
  expect(seen.top).toBeGreaterThanOrEqual(0);
  expect(seen.bottom).toBeLessThanOrEqual(180);
  expect(seen.scrolled).toBeGreaterThan(0);
});
