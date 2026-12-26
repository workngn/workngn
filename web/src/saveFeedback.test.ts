import { createElement as make } from "react";
import { renderToStaticMarkup as draw } from "react-dom/server";
import { MemoryRouter } from "react-router";
import { expect, test, vi } from "vitest";
import { InvitePage } from "./InvitePage";
import { NameForm } from "./NameForm";
import { useSaveChoice } from "./SaveFeedback";
import type { Workspace } from "./workspaces";

vi.mock("react", async (load) => {
  const react = await load<typeof import("react")>();
  return {
    ...react,
    useState: (initial: unknown) =>
      react.useState(initial === false ? true : initial),
  };
});

test("a submitted name stays still until the reply", () => {
  const html = draw(
    make(NameForm, {
      title: "Workspace",
      button: "Create workspace",
      send: vi.fn(),
      onDone: vi.fn(),
    }),
  );
  expect(html).toMatch(/<input[^>]*readonly/i);
});

test("a pending invitation keeps the sentence that will go to the channel", () => {
  vi.stubGlobal("window", {
    location: { origin: "https://example.com", hostname: "example.com" },
  });
  try {
    const html = draw(
      make(
        MemoryRouter,
        null,
        make(InvitePage, {
          workspace: { name: "Team" } as Workspace,
          accountId: "a",
          say: vi.fn(),
          onSessionEnded: vi.fn(),
        }),
      ),
    );
    expect(html).toMatch(/<input[^>]*readonly/i);
  } finally {
    vi.unstubAllGlobals();
  }
});

type Reply = { ok: true } | { ok: false; message: string };
function Field(props: {
  mode: "once" | "latest";
  send: (value: string) => Promise<Reply>;
  capture: (choose: (value: string) => Promise<void>) => void;
}) {
  const { choose } = useSaveChoice(props.send, props.mode);
  props.capture(choose);
  return null;
}

/** Exercise the handlers with real refs, including two clicks before a redraw. */
function choice(mode: "once" | "latest") {
  let refuse!: () => void;
  const first = new Promise<Reply>((resolve) => {
    refuse = () => resolve({ ok: false, message: "Refused." });
  });
  const send = vi
    .fn<(value: string) => Promise<Reply>>()
    .mockReturnValueOnce(first)
    .mockResolvedValue({ ok: true });
  let choose!: (value: string) => Promise<void>;
  draw(
    make(Field, {
      send,
      mode,
      capture: (handler) => {
        choose = handler;
      },
    }),
  );
  return { send, choose, refuse };
}

test("only the last correction follows a refused choice", async () => {
  const { choose, send, refuse } = choice("latest");
  const pending = choose("high");
  await choose("low");
  await choose("medium");
  expect(send.mock.calls).toEqual([["high"]]);
  refuse();
  await pending;
  expect(send.mock.calls).toEqual([["high"], ["medium"]]);
});

test("the other answer can't be sent or queued until the first is refused", async () => {
  const { choose, send, refuse } = choice("once");
  const pending = choose("accepted");
  await choose("sent_back");
  refuse();
  await pending;
  expect(send.mock.calls).toEqual([["accepted"]]);
  await choose("sent_back");
  expect(send.mock.calls).toEqual([["accepted"], ["sent_back"]]);
});
