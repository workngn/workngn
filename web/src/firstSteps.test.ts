import { createElement as make } from "react";
import { renderToStaticMarkup as draw } from "react-dom/server";
import { MemoryRouter } from "react-router";
import { afterEach, expect, test, vi } from "vitest";
import { ExamplePage } from "./ExamplePage";
import { NoticesPage } from "./NoticesPage";
import { AllProjects } from "./ProjectPages";
import { createProjects } from "./projects";
import { createWorkspaces } from "./workspaces";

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
  expect(page).toContain("A project holds your tickets.");
  expect(page).toContain("Everyone can create one");
  expect(page).toContain(
    "Choose a home channel for conversations about the tickets.",
  );
  expect(page).not.toContain("your team");
});

test.each(["open", "accepted", "sent_back"] as const)(
  "the %s example offers a first project only while the list is empty",
  (state) => {
    function example(noProjects: boolean) {
      return draw(
        make(
          MemoryRouter,
          null,
          make(ExamplePage, {
            base: "/w/1",
            workspace: { id: "1", name: "App", role: "owner", files: false },
            state,
            noProjects,
            api: createWorkspaces("http://test.local", "2", vi.fn()),
            onSaved: vi.fn(),
            onStale: vi.fn(),
          }),
        ),
      );
    }
    expect(example(true)).toContain('href="/w/1/projects"');
    expect(example(true)).toContain("your first ticket");
    expect(example(false)).not.toContain("Create project");
    expect(example(false)).toContain("Go to # general");
  },
);

test("pausing leaves agent decisions in the inbox and hiding text keeps counts", () => {
  vi.stubGlobal("window", { isSecureContext: false });
  const page = draw(
    make(NoticesPage, {
      choice: { off: false, hideText: false },
      send: vi.fn(),
      onSaved: vi.fn(),
    }),
  );
  expect(page).toContain("agent needs your permission");
  expect(page).toContain("how many new things");
});
