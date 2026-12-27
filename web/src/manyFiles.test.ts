import { expect, test, vi } from "vitest";
import { createUploads, type UploadResult } from "./uploads";
import { readyWords } from "./WriteBox";

const place = { channelId: "site" };
const photo = (name: string, body = name) =>
  new File([body], name, { type: "image/jpeg" });

function setup() {
  const remove = vi.fn(async () => {});
  const started: {
    name: string;
    progress: (done: number) => void;
    stop: () => void;
    finish: (failure?: UploadResult) => Promise<void>;
  }[] = [];
  const api = {
    remove,
    isThere: async () => true,
    upload(file: File, progress: (done: number) => void) {
      const stop = vi.fn();
      let resolve: (result: UploadResult) => void = () => {};
      const answer = new Promise<UploadResult>((done) => {
        resolve = done;
      });
      const { name, size, type } = file;
      const id = String(started.length + 1);
      started.push({
        name,
        progress,
        stop,
        async finish(failure) {
          resolve(failure ?? { ok: true, file: { id, name, size, type } });
          await new Promise((done) => setTimeout(done, 0));
        },
      });
      return { answer, stop };
    },
  };
  const uploads = createUploads(api, () => true);
  const files = () => uploads.waiting(place);
  return { api, uploads, files, started, remove };
}

test("removing a photo at 100% waits for its ID to give the server its place back", async () => {
  const { uploads, files, started, remove } = setup();
  uploads.add(place, [photo("blur.jpg")]);
  started[0]?.progress(1);
  uploads.remove([files()[0]?.key ?? ""]);
  expect(files()).toEqual([]);
  expect(started[0]?.stop).not.toHaveBeenCalled();
  await started[0]?.finish();
  expect(remove).toHaveBeenCalledExactlyOnceWith("1");
});

test("eight photos show whose turn it is and leave in selection order", async () => {
  const { uploads, files, started } = setup();
  const bytes = new Uint8Array(6 * 1024 * 1024);
  const photos = Array.from({ length: 8 }, (_, i) => {
    bytes[0] = i;
    return new File([bytes], `${i + 1}.jpg`, { type: "image/jpeg" });
  });
  uploads.add(place, photos.slice(0, 5));
  uploads.add(place, photos.slice(5));
  expect(started).toHaveLength(3);
  expect(
    files()
      .filter((one) => one.queued)
      .map((one) => one.name),
  ).toEqual(photos.slice(3).map((one) => one.name));
  await started[2]?.finish();
  expect(files()[3]?.queued).toBeFalsy();
  expect(started).toHaveLength(4);
  for (const index of [0, 1, 3, 4, 5, 6, 7]) await started[index]?.finish();
  expect(uploads.take(place).map((one) => one.saved?.name)).toEqual(
    photos.map((one) => one.name),
  );
});

test("a break has one count and only unfinished photos retry once", async () => {
  const { uploads, files, started, api } = setup();
  const lost: UploadResult = {
    ok: false,
    unreachable: true,
    message: "Try again in a moment.",
  };
  uploads.add(place, [photo("a"), photo("b"), photo("c")]);
  await started[2]?.finish();
  await started[0]?.finish(lost);
  await started[1]?.finish(lost);
  const words = readyWords(files());
  uploads.wake();
  await vi.waitFor(() => expect(started).toHaveLength(5));
  expect(words).toContain("2 files are waiting for the connection");
  expect(started.map((one) => one.name)).toEqual(["a", "b", "c", "a", "b"]);
  await started[3]?.finish(lost);
  await started[4]?.finish();
  uploads.wake();
  expect(started).toHaveLength(5);
  expect(readyWords(files())).toContain("Try again");
  const restored = createUploads(api, () => true, uploads.kept());
  expect(restored.waiting(place)).toMatchObject([
    {
      name: "a",
      state: "failed",
      problem: expect.stringContaining("add it again"),
    },
    { name: "b", state: "ready" },
    { name: "c", state: "ready" },
  ]);
});

test("a reload names unfinished photos without offering to retry lost files", () => {
  const { uploads, api } = setup();
  uploads.add(place, [photo("one"), photo("two")]);
  const restored = createUploads(api, () => true, uploads.kept());
  expect(readyWords(restored.waiting(place))).toBe(
    "2 files need attention. Remove them and add them again.",
  );
});

test("a group separates files waiting for the connection from ones needing help", async () => {
  const { uploads, files, started } = setup();
  uploads.add(place, [photo("first"), photo("second"), photo("third")]);
  await started[0]?.finish({
    ok: false,
    unreachable: true,
    message: "Offline",
  });
  await started[1]?.finish({ ok: false, message: "Refused" });
  expect(readyWords(files())).toBe("");
  await started[2]?.finish();
  expect(readyWords(files())).toBe(
    "1 file is waiting for the connection. 1 file needs attention. Try again or remove the failed files.",
  );
  uploads.wake();
  await vi.waitFor(() => expect(started).toHaveLength(4));
  await started[3]?.finish();
  expect(files().map((one) => one.state)).toEqual(["ready", "failed", "ready"]);
});

test("choosing the same photo twice flags the copy but keeps different bytes under the same name", async () => {
  const { uploads, files, started } = setup();
  uploads.add(place, [photo("site.jpg", "one")]);
  uploads.add(place, [photo("site.jpg", "one"), photo("site.jpg", "two")]);
  await vi.waitFor(() => expect(files()[1]?.problem).toContain("already"));
  await vi.waitFor(() => expect(started).toHaveLength(2));
  uploads.remove([files()[1]?.key ?? ""]);
  await started[1]?.finish();
  await started[0]?.finish();
  expect(uploads.take(place).map((one) => one.saved?.id)).toEqual(["1", "2"]);
});
