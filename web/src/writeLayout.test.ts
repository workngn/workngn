import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { expect, test, vi } from "vitest";
import { createOutbox } from "./outbox";
import { WriteBox } from "./WriteBox";

test("Add files follows the text box only when the controls stand below it", () => {
  const outbox = createOutbox(vi.fn(), () => true, {
    upload: vi.fn(),
    remove: vi.fn(),
    isThere: vi.fn(),
  });
  const box = createElement(WriteBox, {
    place: { channelId: "7" },
    label: "Message #general",
    outbox,
  });
  try {
    vi.stubGlobal("matchMedia", () => ({ matches: false }));
    expect(renderToStaticMarkup(box)).toMatch(/Add files.*<textarea.*>Send</);
    vi.stubGlobal("matchMedia", () => ({ matches: true }));
    expect(renderToStaticMarkup(box)).toMatch(/<textarea.*Add files.*>Send</);
  } finally {
    vi.unstubAllGlobals();
  }
});

test("only a draft that somebody comes back to says where it stays", () => {
  const outbox = createOutbox(vi.fn(), () => true);
  const place = { channelId: "7" };
  const box = () =>
    renderToStaticMarkup(
      createElement(WriteBox, { place, label: "Message #general", outbox }),
    );
  expect(box()).not.toContain("only in this tab");
  outbox.keepDraft(place, { text: "See you", names: [], alsoInChannel: false });
  expect(box()).toContain("This draft is only in this tab.");
});
