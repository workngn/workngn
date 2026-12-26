// Looks at every part in a real browser, in light and dark: can the text be read,
// does the keyboard reach everything, and does movement stop when a person asks for less.
import { createElement as make } from "react";
import { renderToStaticMarkup as draw } from "react-dom/server";
import {
  afterAll,
  afterEach,
  beforeAll,
  beforeEach,
  describe,
  expect,
  test,
} from "vitest";
import { PictureView } from "./files";
import { Gallery } from "./look/Gallery";
import { file } from "./reading";

const styles = ["./tokens.css", "./base.css", "./parts.css", "./look/look.css"];
const html = `<!doctype html><html lang="en"><head><meta charset="utf-8">
<style>${styles.map(file).join("\n")}</style></head>
<body>${draw(make(Gallery))}</body></html>`;

// Only the few parts of Playwright that this file uses. Its own types need all of Node's.
type Page = {
  setContent(html: string): Promise<void>;
  evaluate<Result, Given = undefined>(
    run: (given: Given) => Result,
    given?: Given,
  ): Promise<Result>;
  keyboard: { press(key: string): Promise<void> };
  emulateMedia(to: {
    reducedMotion: "reduce" | "no-preference";
  }): Promise<void>;
  setViewportSize(size: { width: number; height: number }): Promise<void>;
  close(): Promise<void>;
};
type Browser = {
  newPage(settings: {
    viewport: { width: number; height: number };
  }): Promise<Page>;
  close(): Promise<void>;
};
const library = "@playwright/test"; // not written in the import, so its types stay out

let browser: Browser | undefined;
let page: Page;

beforeAll(async () => {
  const { chromium } = (await import(library)) as {
    chromium: { launch(): Promise<Browser> };
  };
  browser = await chromium.launch();
}, 30_000);

// A page for each test, so that none sees what another one changed.
beforeEach(async () => {
  if (!browser) throw new Error("Missing browser");
  page = await browser.newPage({ viewport: { width: 1280, height: 900 } });
  await page.setContent(html);
});

afterEach(async () => {
  await page.close();
});

afterAll(async () => {
  await browser?.close();
});

describe.each(["light", "dark"])("in %s", (scheme) => {
  test("every text reaches a contrast of 4.5 to 1", async () => {
    const tooWeak = await page.evaluate((scheme) => {
      const numbers = (color: string) =>
        (color.match(/[\d.]+/g) ?? []).map(Number);
      const brightness = (color: number[]) => {
        const [r = 0, g = 0, b = 0] = color.slice(0, 3).map((part) => {
          const share = part / 255;
          return share <= 0.04045
            ? share / 12.92
            : ((share + 0.055) / 1.055) ** 2.4;
        });
        return 0.2126 * r + 0.7152 * g + 0.0722 * b;
      };
      const found: string[] = [];
      let checked = 0;
      for (const element of document.querySelectorAll(
        `[data-look="${scheme}"] *`,
      )) {
        const ownText = [...element.childNodes].some(
          (node) => node.nodeType === 3 && node.textContent?.trim(),
        );
        if (!ownText || element.closest(".w-hidden-text")) continue;
        let behind: Element | null = element;
        let surface: number[] | undefined;
        while (behind && !surface) {
          const color = numbers(getComputedStyle(behind).backgroundColor);
          if (color.length === 3 || (color[3] ?? 0) === 1) surface = color;
          behind = behind.parentElement;
        }
        if (!surface) continue;
        const text = brightness(numbers(getComputedStyle(element).color));
        const back = brightness(surface);
        const ratio =
          (Math.max(text, back) + 0.05) / (Math.min(text, back) + 0.05);
        checked += 1;
        if (ratio < 4.5) {
          found.push(`${ratio.toFixed(2)} ${element.textContent?.trim()}`);
        }
      }
      return { found, checked };
    }, scheme);
    expect(tooWeak.checked).toBeGreaterThan(60);
    expect(tooWeak.found).toEqual([]);
  });
});

test("signs and icons can be seen on what lies behind them", async () => {
  const weak = await page.evaluate(() => {
    const numbers = (color: string) =>
      (color.match(/[\d.]+/g) ?? []).map(Number);
    const brightness = (color: number[]) => {
      const [r = 0, g = 0, b = 0] = color.slice(0, 3).map((part) => {
        const share = part / 255;
        return share <= 0.04045
          ? share / 12.92
          : ((share + 0.055) / 1.055) ** 2.4;
      });
      return 0.2126 * r + 0.7152 * g + 0.0722 * b;
    };
    const found: string[] = [];
    // Drawings in the color of the text: icons and the agent's sign.
    const drawn = document.querySelectorAll(
      "svg[viewBox='0 0 16 16'], .w-sign-agent svg",
    );
    for (const drawing of drawn) {
      let behind: Element | null = drawing;
      let surface: number[] | undefined;
      while (behind && !surface) {
        const color = numbers(getComputedStyle(behind).backgroundColor);
        if (color.length === 3 || (color[3] ?? 0) === 1) surface = color;
        behind = behind.parentElement;
      }
      if (!surface) continue;
      const ink = brightness(numbers(getComputedStyle(drawing).color));
      const back = brightness(surface);
      const ratio = (Math.max(ink, back) + 0.05) / (Math.min(ink, back) + 0.05);
      if (ratio < 3) {
        found.push(`${ratio.toFixed(2)} ${drawing.parentElement?.textContent}`);
      }
    }
    return { found, checked: drawn.length };
  });
  expect(weak.checked).toBeGreaterThan(80);
  expect(weak.found).toEqual([]);
});

test("the keyboard reaches every button, link and field, in order, with a ring", async () => {
  const all = "a[href], button, input, select, textarea, summary";
  const count = await page.evaluate(
    (all) => document.querySelectorAll(all).length,
    all,
  );
  expect(count).toBeGreaterThan(40);
  await page.evaluate(() => (document.activeElement as HTMLElement)?.blur());

  const visited: number[] = [];
  const withoutRing: string[] = [];
  for (let step = 0; step < count; step += 1) {
    await page.keyboard.press("Tab");
    const now = await page.evaluate((all) => {
      const active = document.activeElement;
      if (!active) return { at: -1, ring: false, name: "" };
      const style = getComputedStyle(active);
      return {
        at: [...document.querySelectorAll(all)].indexOf(active),
        ring:
          style.outlineStyle === "solid" &&
          Number.parseFloat(style.outlineWidth) >= 3,
        name: active.textContent?.trim() || active.tagName,
      };
    }, all);
    visited.push(now.at);
    if (!now.ring) withoutRing.push(now.name);
  }
  expect(visited).toEqual(Array.from({ length: count }, (_, at) => at));
  expect(withoutRing).toEqual([]);
}, 30_000);

test("Enter and Space press a button", async () => {
  await page.evaluate(() => {
    const button = document.querySelector("button");
    button?.addEventListener("click", () => {
      button.dataset.pressed = String(Number(button.dataset.pressed ?? 0) + 1);
    });
    button?.focus();
  });
  await page.keyboard.press("Enter");
  await page.keyboard.press("Space");
  const pressed = await page.evaluate(
    () => document.querySelector("button")?.dataset.pressed,
  );
  expect(pressed).toBe("2");
});

function moving() {
  return page.evaluate(() =>
    [...document.querySelectorAll("*")]
      .filter((element) => {
        const style = getComputedStyle(element);
        const slow = style.transitionDuration
          .split(",")
          .some((time) => Number.parseFloat(time) > 0);
        return slow || style.animationName !== "none";
      })
      .map((element) => element.className),
  );
}

test("parts move a little, and not at all when a person asks for less", async () => {
  await page.emulateMedia({ reducedMotion: "no-preference" });
  const usually = await moving();
  expect(usually.some((name) => name.includes("w-button"))).toBe(true);
  expect(usually.some((name) => name.includes("w-panel"))).toBe(true);

  await page.emulateMedia({ reducedMotion: "reduce" });
  expect(await moving()).toEqual([]);
  await page.emulateMedia({ reducedMotion: "no-preference" });
});

test("nothing is cut off on a narrow phone", async () => {
  await page.setViewportSize({ width: 320, height: 700 });
  const tooWide = await page.evaluate(() =>
    [...document.querySelectorAll("body *")]
      .filter((element) => element.getBoundingClientRect().right > innerWidth)
      .map((element) => `${element.tagName} ${element.className}`),
  );
  expect(tooWide).toEqual([]);
  await page.setViewportSize({ width: 1280, height: 900 });
});

test("with large text the picture keeps its height and the buttons are reachable", async () => {
  await page.setViewportSize({ width: 640, height: 360 });
  const picture = draw(
    make(PictureView, {
      file: {
        id: "1",
        name: "sketch.png",
        type: "image/png",
        size: 348160,
        href: "#",
      },
      large:
        "data:image/svg+xml,<svg xmlns='http://www.w3.org/2000/svg' width='800' height='600'/>",
      place: "2 of 3",
      onClose: () => {},
      onNext: () => {},
      onPrevious: () => {},
    }),
  );
  const seen = await page.evaluate((picture) => {
    document.documentElement.style.fontSize = "32px";
    document.body.innerHTML = picture;
    const view = document.querySelector("dialog");
    const image = document.querySelector("img");
    const walk = document.querySelector(".w-picture-view-walk");
    if (!view || !image || !walk) throw new Error("Missing picture view");
    view.showModal();
    view.scrollTop = view.scrollHeight;
    return {
      height: image.getBoundingClientRect().height,
      scrolled: view.scrollTop,
      bottom: walk.getBoundingClientRect().bottom,
    };
  }, picture);
  expect(seen.height).toBeGreaterThanOrEqual(180);
  expect(seen.scrolled).toBeGreaterThan(0);
  expect(seen.bottom).toBeLessThanOrEqual(360);
});
