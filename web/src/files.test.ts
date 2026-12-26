import { expect, test, vi } from "vitest";
import { createFileApi, shown } from "./files";

/** A request that the test answers by hand. */
class Pretend {
  static last: Pretend;
  upload: { onprogress?: (event: object) => void } = {};
  headers: Record<string, string> = {};
  onload?: () => void;
  onerror?: () => void;
  onabort?: () => void;
  status = 0;
  responseText = "";
  address = "";
  sent: unknown;
  constructor() {
    Pretend.last = this;
  }
  open(method: string, address: string) {
    this.address = `${method} ${address}`;
  }
  setRequestHeader(name: string, value: string) {
    this.headers[name] = value;
  }
  send(body: unknown) {
    this.sent = body;
  }
  abort() {
    this.onabort?.();
  }
  answer(status: number, body: unknown) {
    this.status = status;
    this.responseText = typeof body === "string" ? body : JSON.stringify(body);
    this.onload?.();
  }
}

vi.stubGlobal("XMLHttpRequest", Pretend);

function start(onSignedOut = () => {}) {
  const api = createFileApi("http://x", "1", "7", onSignedOut);
  const progress: number[] = [];
  const file = new File(["hello"], "Übersicht 1/2.png");
  const { answer, stop } = api.upload(file, (done) => progress.push(done));
  return { request: Pretend.last, answer, stop, progress, file };
}
const saved = { id: "f", name: "a.png", size: 5, type: "image/png" };

test("a file goes up with its name, its owner and its progress", async () => {
  const { request, answer, progress, file } = start();
  expect(request.address).toBe("POST http://x/api/v1/workspaces/1/files");
  expect(request.headers).toEqual({
    "Workbench-Account": "7",
    "Content-Type": "application/octet-stream",
    "Workbench-File-Name": "%C3%9Cbersicht%201%2F2.png",
  });
  expect(request.sent).toBe(file);
  request.upload.onprogress?.({ loaded: 1, total: 4 });
  expect(progress).toEqual([0.25]);
  request.answer(201, saved);
  expect(await answer).toEqual({ ok: true, file: saved });
});

test("a refusal says why, and other answers count as unreachable", async () => {
  const refused = start();
  refused.request.answer(409, { code: "files_full", message: "Full." });
  expect(await refused.answer).toEqual({ ok: false, message: "Full." });
  const strange = start();
  strange.request.answer(201, "<html>");
  expect(await strange.answer).toMatchObject({ ok: false });
  const lost = start();
  lost.request.onerror?.();
  expect(await lost.answer).toMatchObject({ ok: false });
  const signedOut = vi.fn();
  start(signedOut).request.answer(401, {});
  expect(signedOut).toHaveBeenCalledOnce();
});

test("an upload without any progress ends after a minute", async () => {
  vi.useFakeTimers();
  const { request, answer } = start();
  vi.advanceTimersByTime(50_000);
  request.upload.onprogress?.({ loaded: 1, total: 4 });
  vi.advanceTimersByTime(50_000);
  const result = vi.fn();
  answer.then(result);
  await Promise.resolve();
  expect(result).not.toHaveBeenCalled();
  vi.advanceTimersByTime(10_000);
  vi.useRealTimers();
  expect(await answer).toMatchObject({ ok: false });
});

test("a picture without a size is a row, like other files", () => {
  const picture = { ...saved, width: 4, height: 3 };
  expect(shown(picture, "/files")).toEqual({
    ...saved,
    href: "/files/f",
    picture: { src: "/files/f", width: 4, height: 3 },
  });
  expect(shown(saved, "/files").picture).toBeUndefined();
});

test("a proxy upload limit needs a change, not another upload", async () => {
  const { request, answer } = start();
  request.answer(413, "<html>Too large</html>");
  expect(await answer).toEqual({
    ok: false,
    message:
      "The proxy refused this file. Ask whoever runs the server to allow uploads of up to 25 MB.",
  });
  const large = start();
  large.request.answer(413, { code: "file_too_large", message: "Too big." });
  expect(await large.answer).toEqual({ ok: false, message: "Too big." });
});

test("a proxy page while the server starts leaves the upload waiting", async () => {
  const { request, answer } = start();
  request.answer(503, "<html>Starting</html>");
  expect(await answer).toMatchObject({ ok: false, unreachable: true });
});

test("a file that a proxy refuses doesn't go up again", async () => {
  const { request, answer } = start();
  request.answer(403, "<html>Blocked</html>");
  expect(await answer).toEqual({
    ok: false,
    message:
      "Something in front of the server refused this. Ask whoever runs the server to check its proxy.",
  });
});
