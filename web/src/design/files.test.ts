import { createElement as make } from "react";
import { renderToStaticMarkup as draw } from "react-dom/server";
import { expect, test } from "vitest";
import {
  biggestFile,
  chooseFiles,
  DropPlace,
  fileKind,
  fileSize,
  fileWord,
  MessageFiles,
  PictureView,
  pastedFiles,
  pictureBox,
  plainClick,
  type ShownFile,
  WaitingFile,
} from "./index";

const picture: ShownFile = {
  id: "1",
  name: "sketch.png",
  size: 348_160,
  type: "image/png",
  href: "/files/1",
  picture: { src: "/files/1/small", width: 1120, height: 630 },
};
const pdf: ShownFile = {
  id: "2",
  name: "notes.pdf",
  size: 1_258_291,
  type: "application/pdf",
  href: "/files/2",
};
const zip: ShownFile = {
  id: "3",
  name: "export.zip",
  size: 900,
  type: "application/zip",
  href: "/files/3",
};

test("pictures and PDFs open, everything else is only downloaded", () => {
  for (const type of ["image/png", "image/jpeg", "image/gif", "image/webp"])
    expect(fileKind(type)).toBe("picture");
  expect(fileKind("application/pdf")).toBe("pdf");
  expect(fileKind("image/svg+xml")).toBe("other");
  const html = draw(make(MessageFiles, { files: [pdf, zip] }));
  expect(html).toMatch(/<a[^>]*href="\/files\/2"[^>]*target="_blank"/);
  expect(html).toMatch(/<a[^>]*href="\/files\/3"[^>]*download="export.zip"/);
  expect(html).toContain("PDF, 1.3 MB");
  expect(html).toContain("ZIP file, 900 bytes");
  expect(html).not.toContain("<img"); // a PDF has no preview picture
});

test("sizes read as on a computer", () => {
  expect(fileSize(1)).toBe("1 byte");
  expect(fileSize(348_160)).toBe("348 kB");
  expect(fileSize(biggestFile)).toBe("26.2 MB");
  expect(fileWord("plan", "application/octet-stream")).toBe("File");
});

test("a picture keeps its place free and has a text for screen readers", () => {
  const html = draw(make(MessageFiles, { files: [picture] }));
  expect(html).toContain("aspect-ratio:384 / 216");
  expect(html).toContain("width:384px");
  expect(html).toContain('alt="sketch.png"');
  expect(html).toContain("348 kB");
  const described = {
    ...picture,
    picture: { ...picture.picture, text: "A sketch of the board" },
  } as ShownFile;
  expect(draw(make(MessageFiles, { files: [described] }))).toContain(
    'alt="A sketch of the board"',
  );
});

test("a very long or very wide picture keeps a place that can be seen", () => {
  expect(pictureBox(1080, 12_000)).toEqual({ width: 160, height: 320 });
  expect(pictureBox(12_000, 1080)).toEqual({ width: 384, height: 160 });
  expect(pictureBox(1120, 630)).toEqual({ width: 384, height: 216 });
  expect(pictureBox(40, 40)).toEqual({ width: 40, height: 40 }); // never made bigger
});

test("a paste with text adds no file, also when a picture of it comes along", () => {
  const picture = new File(["x"], "cells.png", { type: "image/png" });
  const paste = (text: string) => ({
    files: [picture],
    getData: (format: string) => (format === "text/plain" ? text : ""),
  });
  expect(pastedFiles(paste("Name\tPrice"))).toEqual([]);
  expect(pastedFiles(paste(""))).toEqual([picture]);
});

test("the large view names the picture and can be closed and walked", () => {
  const html = draw(
    make(PictureView, {
      file: picture,
      large: "/files/1/large",
      place: "2 of 4",
      onClose: () => {},
      onNext: () => {},
    }),
  );
  expect(html).toContain(
    '<dialog class="w-picture-view" aria-label="sketch.png"',
  );
  expect(html).toContain('src="/files/1/large"');
  expect(html).toContain('alt="sketch.png"');
  expect(html).toContain("2 of 4, 348 kB");
  expect(html).toContain("Close");
  // Off, but not "disabled": the focus stays in the view when the walk reaches an end.
  expect(html).toMatch(/<button[^>]*aria-disabled="true"[^>]*>Previous/);
  expect(html).toMatch(/<button[^>]*aria-disabled="false"[^>]*>Next/);
  expect(html).not.toContain('disabled=""');
});

test("only a plain click opens the large view", () => {
  const click = {
    button: 0,
    ctrlKey: false,
    metaKey: false,
    shiftKey: false,
    altKey: false,
  };
  expect(plainClick(click)).toBe(true);
  expect(plainClick({ ...click, metaKey: true })).toBe(false);
  expect(plainClick({ ...click, ctrlKey: true })).toBe(false);
  expect(plainClick({ ...click, button: 1 })).toBe(false);
});

test("a failed upload can say why", () => {
  const html = draw(
    make(WaitingFile, {
      name: "notes.pdf",
      size: 10,
      type: "application/pdf",
      state: "failed",
      problem: "The server has no room left.",
      onRemove: () => {},
    }),
  );
  expect(html).toContain("The server has no room left.");
  expect(html).not.toContain("The upload failed.");
});

test("several pictures stand side by side, and a file that is gone says so", () => {
  const html = draw(
    make(MessageFiles, {
      files: [picture, { ...picture, id: "4" }, { ...pdf, gone: true }],
    }),
  );
  expect(html.match(/w-file-tile"/g)).toHaveLength(2);
  expect(html).toContain("This file is no longer here.");
  expect(html).not.toContain('href="/files/2"');
});

test("a file that is too big, and the eleventh, get a plain sentence", () => {
  const big = { name: "film.mov", size: biggestFile + 1 };
  const small = { name: "a.txt", size: 10 };
  const result = chooseFiles([big, small, small], 9);
  expect(result.taken).toEqual([small]);
  expect(result.problems).toEqual([
    '"film.mov" is larger than 25 MB, so it can\'t be sent.',
    "A message can have 10 files. One was left out.",
  ]);
  expect(chooseFiles([small], 0).problems).toEqual([]);
});

test("a waiting file shows its progress, or that it failed, and can be removed", () => {
  const base = { name: "a.pdf", size: 10, type: "application/pdf" };
  const one = (more: object) =>
    draw(make(WaitingFile, { ...base, onRemove: () => {}, ...more } as never));
  const uploading = one({ state: "uploading", done: 0.42 });
  expect(uploading).toContain('aria-label="Uploading a.pdf"');
  expect(uploading).toContain("42%");
  expect(uploading).toContain("Remove a.pdf");
  const failed = one({ state: "failed", onRetry: () => {} });
  expect(failed).toContain("The upload failed.");
  expect(failed).toContain("Try again");
  expect(one({ state: "ready" })).toContain("10 bytes");
});

test("where files are turned off, the place takes no drops", () => {
  const html = draw(make(DropPlace, null, "box"));
  expect(html).toBe('<div class="w-drop">box</div>');
});

function PictureWithKey({ event }: { event: Event }) {
  const dialog = PictureView({
    file: picture,
    large: "/files/1/large",
    onClose: () => {},
  });
  dialog.props.onKeyDown(event);
  return dialog;
}

test("Escape stays in the picture and leaves the browser free to close it", () => {
  const event = Object.assign(new Event("keydown", { cancelable: true }), {
    key: "Escape",
  });
  draw(make(PictureWithKey, { event }));
  expect(event.cancelBubble).toBe(true);
  expect(event.defaultPrevented).toBe(false);
});

test("the large view downloads the original with its sent name", () => {
  const html = draw(
    make(PictureView, {
      file: { ...picture, name: "صورة 📷.png" },
      large: "/small",
      onClose: () => {},
    }),
  );
  expect(html).toMatch(/<a[^>]*href="\/files\/1"[^>]*download="صورة 📷.png"/);
});

test("each waiting file says whether it is ready or failed, even after a reload", () => {
  const base = { name: "map", size: 0, type: "", onRemove: () => {} };
  const ready = draw(make(WaitingFile, { ...base, state: "ready" }));
  expect(ready).toContain("Ready to send");
  const failed = draw(
    make(WaitingFile, {
      ...base,
      state: "failed",
      problem: "Upload interrupted.",
    }),
  );
  expect(failed).toMatch(/role="alert">.*map.*Upload interrupted\./);
});
