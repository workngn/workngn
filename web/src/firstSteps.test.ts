import { createElement as make } from "react";
import { renderToStaticMarkup as draw } from "react-dom/server";
import { afterEach, expect, test, vi } from "vitest";
import { NoticesPage } from "./NoticesPage";
import { AllProjects } from "./ProjectPages";
import { createProjects } from "./projects";

afterEach(() => vi.unstubAllGlobals());

test("a browser without notifications explains where to get them", () => {
  vi.stubGlobal("window", {
    isSecureContext: true,
    navigator: { userAgent: "Mac" },
  });
  const page = draw(
    make(NoticesPage, {
      choice: { off: false, hideText: false },
      send: vi.fn(),
      onSaved: vi.fn(),
    }),
  );
  expect(page).toContain("This browser can’t show notifications.");
  expect(page).toContain("a browser on a computer or the desktop app");
  expect(page).not.toMatch(/phone/i);
  expect(page).toContain("Your inbox keeps everything");
  expect(page).toContain("Settings for all your devices");
  expect(page).toContain("Pause for a time");
});

test("an empty project list explains how to start", () => {
  const page = draw(
    make(AllProjects, {
      base: "/w/1",
      channels: [],
      createChannel: vi.fn(),
      onChannelSaved: vi.fn(),
      result: { ok: true, projects: [] },
      api: createProjects("http://test.local", "1", "2", vi.fn()),
      onSaved: vi.fn(),
    }),
  );
  expect(page).toContain("No projects yet");
  expect(page).toContain("A project holds your team’s tickets.");
  expect(page).toContain("Everyone can create one");
  expect(page).toContain("a channel where your team talks about the tickets");
});
