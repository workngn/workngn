import { readdirSync, readFileSync } from "node:fs";
import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { afterEach, expect, test, vi } from "vitest";
import { appVersion, details } from "./details";
import { MessageList } from "./MessageList";
import { createOutbox } from "./outbox";
import { unreachable } from "./replies";
import { SignedOutNote } from "./SignedOutNote";
import { WriteBox } from "./WriteBox";

afterEach(() => vi.unstubAllGlobals());

const place = { channelId: "general" };
const outbox = createOutbox(
  async () => ({ ok: false, message: "" }),
  () => true,
);

for (const app of [true, false]) {
  const where = app ? "window" : "tab";
  const open = () =>
    vi.stubGlobal("window", app ? { __TAURI_INTERNALS__: {} } : {});

  test(`a restored draft belongs to this ${where}`, () => {
    open();
    outbox.keepDraft(place, { text: "Half", alsoInChannel: false });
    expect(
      renderToStaticMarkup(
        createElement(WriteBox, { place, label: "Message", outbox }),
      ),
    ).toContain(`This draft is only in this ${where}.`);
  });

  test(`a change of account explains what this ${where} keeps`, () => {
    open();
    const html = renderToStaticMarkup(
      createElement(SignedOutNote, {
        before: { name: "Bo", email: "", id: "1" },
        now: { name: "Ana", email: "", id: "2" },
        kept: true,
        onContinue: () => {},
      }),
    );
    expect(html).toContain(
      `Ana signed in to this ${app ? "app" : "browser"}, so this ${where} stopped working for Bo.`,
    );
    expect(html).toContain(
      `This ${where} keeps it until you close or reload it, and shows it when Bo signs in.`,
    );
  });

  test(`waiting, refused and uncertain messages stay in this ${where}`, () => {
    open();
    const entry = { ...place, id: "1", text: "Hello", writtenAt: Date.now() };
    const queue = createOutbox(
      async () => ({ ok: false, message: "" }),
      () => false,
      undefined,
      {
        read: () => ({ entries: [entry], waiting: [], drafts: [] }),
        write: () => {},
      },
    );
    const html = renderToStaticMarkup(
      createElement(MessageList, {
        history: undefined,
        waiting: [
          ...queue.entries(),
          { ...entry, id: "2", problem: unreachable },
          { ...entry, id: "3", problem: "Too long." },
        ],
        me: "1",
        myName: "Bo",
        outbox: queue,
        loading: false,
        problem: "",
        onEarlier: () => {},
        earlierLabel: "Earlier",
        row: () => null,
      }),
    ).replaceAll("&#x27;", "'");
    expect
      .soft(html)
      .toContain(
        `The server can't be reached. This goes out by itself from this ${where} once it can, and never twice.`,
      );
    expect
      .soft(html)
      .toContain(
        `No reply from the server. Your message may have been sent. Try again in this ${where}. Workngn won't post it twice.`,
      );
    expect
      .soft(html)
      .toContain(`Not sent. Too long. It's only in this ${where}.`);
  });
}

test("copied details identify the desktop app even without its version", () => {
  vi.stubGlobal("window", { __TAURI_INTERNALS__: {} });
  const lines = details(
    "Something went wrong here",
    { pathname: "/", userAgent: "Chrome/100", onLine: true },
    new Date(),
  );
  expect(lines).toContain("Desktop app: unknown");
  expect(lines).not.toContain("Browser:");
});

test("only the version from the app's about reply goes in the report", async () => {
  const invoke = vi
    .fn()
    .mockResolvedValueOnce({ version: "1.2.3-beta.4", extra: "private" })
    .mockResolvedValueOnce({ version: "1.2.3\nprivate" })
    .mockRejectedValueOnce(Error());
  vi.stubGlobal("window", { __TAURI_INTERNALS__: { invoke } });
  expect(await appVersion()).toBe("1.2.3-beta.4");
  expect(invoke).toHaveBeenCalledWith("about");
  expect(await appVersion()).toBeUndefined();
  expect(await appVersion()).toBeUndefined();
});

// Files whose words about a browser or a tab were read, and are true in the app or never shown there.
const checked = [
  "MessageRow.tsx", // says "elsewhere" there
  "NoticesPage.tsx", // has a part of its own for the app
  "ConnectedToolsPage.tsx", // these sign-ins do happen in a browser
  "connectedTools.ts",
  "PasswordPage.tsx", // "for example in a browser"
  "design/look/Gallery.tsx", // an example, never in the product
  // Still wrong in the app, see #1154.
  "CopyLink.tsx",
  "design/files.tsx",
];

test("a new sentence about a browser or a tab is checked for the app", () => {
  const files = readdirSync("src", { recursive: true, encoding: "utf8" })
    .map((file) => file.replaceAll("\\", "/"))
    .filter((file) => /(?<!\.test)\.tsx?$/.test(file))
    .filter((file) => {
      const source = readFileSync(`src/${file}`, "utf8")
        .replace(/\/\*[\s\S]*?\*\//g, "")
        .replace(/(^|\s)\/\/.*$/gm, "");
      // Two words side by side, so that names in the code don't count.
      return /[a-z',.]\s+(browsers?|tabs?)\b(?!\s*[=(:])|\b[Bb]rowsers? [a-z]/.test(
        source,
      );
    });
  expect(files.filter((file) => !checked.includes(file))).toEqual([]);
});
