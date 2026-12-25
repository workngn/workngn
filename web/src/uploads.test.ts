import { expect, test, vi } from "vitest";
import type { SavedFile } from "./messages";
import { createUploads, type UploadResult } from "./uploads";

const place = { channelId: "general" };
const file = (name: string, type = "text/plain") =>
  new File(["content"], name, { type });

/** Uploads that finish only when the test says so. */
function setup() {
  const started: {
    name: string;
    progress: (done: number) => void;
    finish: (result?: UploadResult) => Promise<void>;
    stopped: boolean;
  }[] = [];
  const removed: string[] = [];
  let open = true;
  let there = false;
  let last = 0;
  const uploads = createUploads(
    {
      upload(file, onProgress) {
        let resolve: (result: UploadResult) => void = () => {};
        const answer = new Promise<UploadResult>((next) => {
          resolve = next;
        });
        const saved: SavedFile = {
          id: `f${++last}`,
          name: file.name,
          size: file.size,
          type: "application/octet-stream",
        };
        const one = {
          name: file.name,
          progress: onProgress,
          finish: async (
            result: UploadResult = { ok: true as const, file: saved },
          ) => {
            resolve(result);
            await new Promise((next) => setTimeout(next));
          },
          stopped: false,
        };
        started.push(one);
        return {
          answer,
          stop: () => {
            one.stopped = true;
          },
        };
      },
      remove: async (id) => {
        removed.push(id);
      },
      isThere: async () => there,
    },
    () => open,
  );
  const states = () => uploads.waiting(place).map(({ state }) => state);
  const close = () => {
    open = false;
  };
  const connect = () => {
    there = true;
  };
  return { uploads, started, removed, states, close, connect };
}
const failed: UploadResult = { ok: false, message: "No connection." };

test("files go up at once, three at a time, and keep their order", async () => {
  const { uploads, started, states } = setup();
  uploads.add(
    place,
    ["1", "2", "3", "4"].map((name) => file(name)),
  );
  expect(started.map(({ name }) => name)).toEqual(["1", "2", "3"]);
  started[1]?.progress(0.5);
  expect(uploads.waiting(place)[1]?.done).toBe(0.5);
  await started[1]?.finish();
  expect(started.map(({ name }) => name)).toEqual(["1", "2", "3", "4"]);
  expect(states()).toEqual(["uploading", "ready", "uploading", "uploading"]);
  expect(uploads.waiting(place).map(({ name }) => name)).toEqual([
    "1",
    "2",
    "3",
    "4",
  ]);
});

test("a failed file stays, says why, and can be tried again", async () => {
  const { uploads, started, states } = setup();
  uploads.add(place, [file("1")]);
  await started[0]?.finish(failed);
  const [one] = uploads.waiting(place);
  expect(one).toMatchObject({ state: "failed", problem: "No connection." });
  uploads.retry(one?.key ?? "");
  expect(states()).toEqual(["uploading"]);
  await started[1]?.finish();
  expect(states()).toEqual(["ready"]);
});

test("a removed file is taken back from the server, also while it goes up", async () => {
  const { uploads, started, removed, states } = setup();
  uploads.add(place, [file("1"), file("2")]);
  await started[0]?.finish();
  const [one, two] = uploads.waiting(place);
  uploads.remove([one?.key ?? "", two?.key ?? ""]);
  expect(states()).toEqual([]);
  expect(removed).toEqual(["f1"]);
  expect(started[1]?.stopped).toBe(true);
  await started[1]?.finish(); // it arrived in the last moment
  expect(removed).toEqual(["f1", "f2"]);
  expect(states()).toEqual([]);
});

test("each channel and thread has its own files", () => {
  const { uploads } = setup();
  uploads.add(place, [file("1")]);
  uploads.add({ ...place, threadId: "t" }, [file("2")]);
  expect(uploads.waiting(place).map(({ name }) => name)).toEqual(["1"]);
  expect(uploads.places()).toEqual([place, { ...place, threadId: "t" }]);
});

test("files leave with their message, and can go up once more for it", async () => {
  const { uploads, started, states } = setup();
  uploads.add(place, [file("1"), file("2")]);
  await started[0]?.finish();
  await started[1]?.finish();
  const taken = uploads.take(place);
  expect(states()).toEqual([]);
  expect(taken.map(({ saved }) => saved?.id)).toEqual(["f1", "f2"]);
  const again = uploads.again(taken);
  await started[2]?.finish();
  await started[3]?.finish();
  expect(await again).toEqual({
    ok: true,
    files: [
      expect.objectContaining({ saved: expect.objectContaining({ id: "f3" }) }),
      expect.objectContaining({ saved: expect.objectContaining({ id: "f4" }) }),
    ],
  });
  const broken = uploads.again(taken);
  await started[4]?.finish(failed);
  await started[5]?.finish();
  expect(await broken).toEqual(failed);
});

test("nothing goes up after the person's page closed", async () => {
  const { uploads, started, states, close } = setup();
  uploads.add(
    place,
    ["1", "2", "3", "4"].map((name) => file(name)),
  );
  close();
  await started[0]?.finish();
  expect(started).toHaveLength(3);
  expect(states()).toEqual(["ready", "uploading", "uploading", "failed"]);
});

test("files of a lost channel go away, and their uploads stop", async () => {
  const { uploads, started, removed } = setup();
  const lost = { channelId: "secret", threadId: "t" };
  uploads.add(lost, [file("a.txt"), file("b.txt")]);
  uploads.add(place, [file("c.txt")]);
  await started[0]?.finish();
  uploads.clear(({ channelId }) => channelId === "secret");
  expect(uploads.waiting(lost)).toEqual([]);
  expect(uploads.waiting(place)).toHaveLength(1);
  expect(started.map(({ stopped }) => stopped)).toEqual([false, true, false]);
  expect(removed).toEqual(["f1"]);
});

test("when the page closes, uploads stop and can be tried again", async () => {
  const { uploads, started } = setup();
  uploads.add(place, [file("a.txt")]);
  uploads.stop();
  expect(started[0]?.stopped).toBe(true);
  await started[0]?.finish({ ok: false, message: "Stopped." });
  expect(uploads.waiting(place)).toMatchObject([{ state: "failed" }]);
});

test("without a connection, a file goes up by itself when the server answers, and only once", async () => {
  vi.useFakeTimers();
  const { uploads, started, states, connect } = setup();
  const lost: UploadResult = { ...failed, unreachable: true };
  const finish = async (at: number, result?: UploadResult) => {
    const finished = started[at]?.finish(result);
    await vi.advanceTimersByTimeAsync(0);
    await finished;
  };
  uploads.add(place, [file("1")]);
  await finish(0, lost);
  expect(uploads.waiting(place)[0]?.problem).toMatch(/by itself/);
  uploads.wake(); // someone looks at the page, but the server is still away
  await vi.advanceTimersByTimeAsync(60_000);
  expect(started).toHaveLength(1);
  connect();
  await vi.advanceTimersByTimeAsync(15_000);
  expect(states()).toEqual(["uploading"]);
  await finish(1, lost);
  uploads.wake();
  await vi.advanceTimersByTimeAsync(60_000);
  expect(started).toHaveLength(2);
  expect(uploads.waiting(place)[0]?.problem).toBe("No connection.");
  vi.useRealTimers();
});
