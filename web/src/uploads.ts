import { fileKind } from "./design";
import { newId, type Place, type SavedFile } from "./messages";

export type UploadResult =
  { ok: true; file: SavedFile } | { ok: false; message: string };
/** Sends one file. "stop" ends it early, and then the answer doesn't matter any more. */
export type FileApi = {
  upload: (
    file: File,
    onProgress: (done: number) => void,
  ) => { answer: Promise<UploadResult>; stop: () => void };
  remove: (fileId: string) => Promise<unknown>;
};

/** A file that waits in a box to write in, or in a message that isn't sent yet. */
export type Upload = {
  key: string;
  name: string;
  size: number;
  type: string; // what the browser thinks. The server looks for itself
  file?: File; // missing after a reload. Then only the server has it
  state: "uploading" | "ready" | "failed";
  done: number; // from 0 to 1
  saved?: SavedFile;
  problem?: string;
  preview?: string; // an address of the picture on this computer
};
export type Uploads = ReturnType<typeof createUploads>;

const atOnce = 3;
const tooLate: UploadResult = { ok: false, message: "This page closed first." };
const notHere: UploadResult = {
  ok: false,
  message: "Its files waited too long. Discard it, and add them again.",
};
const keyOf = (place: Place) => place.threadId ?? place.channelId;

/**
 * Sends files as soon as someone chose them, and keeps them for their channel or thread, also
 * while the person looks elsewhere. "isOpen" says whether their page is still there. After that
 * nothing more goes up, because someone else may be signed in by then.
 */
export function createUploads(api: FileApi, isOpen: () => boolean) {
  const boxes = new Map<string, { place: Place; files: readonly Upload[] }>();
  const none: readonly Upload[] = [];
  const listeners = new Set<() => void>();
  const stops = new Map<string, () => void>(); // of the ones that go up now
  const queue: (() => void)[] = [];
  let running = 0;

  function tell() {
    for (const listener of listeners) listener();
  }

  function change(key: string, news: Partial<Upload>) {
    for (const [name, box] of boxes) {
      if (!box.files.some((one) => one.key === key)) continue;
      const files = box.files.map((one) =>
        one.key === key ? { ...one, ...news } : one,
      );
      boxes.set(name, { ...box, files });
      tell();
    }
  }
  const isHere = (key: string) =>
    [...boxes.values()].some(({ files }) =>
      files.some((one) => one.key === key),
    );

  /** Waits for its turn, and then sends the file. */
  function send(
    file: File,
    onProgress: (done: number) => void,
    onStart: (stop: () => void) => void,
    isWanted: () => boolean,
  ): Promise<UploadResult> {
    return new Promise((resolve) => {
      queue.push(async () => {
        if (!isWanted() || !isOpen()) return resolve(tooLate);
        running++;
        const { answer, stop } = api.upload(file, onProgress);
        onStart(stop);
        const result = await answer;
        running--;
        resolve(result);
        next();
      });
      next();
    });
  }
  function next() {
    while (running < atOnce && queue.length > 0) queue.shift()?.();
  }

  async function start({ key, file }: Upload) {
    if (!file) return;
    const result = await send(
      file,
      (done) => change(key, { done }),
      (stop) => stops.set(key, stop),
      () => isHere(key),
    );
    stops.delete(key);
    if (!isHere(key)) {
      if (result.ok && isOpen()) api.remove(result.file.id); // it arrived after all
    } else if (result.ok)
      change(key, { state: "ready", done: 1, saved: result.file });
    else change(key, { state: "failed", problem: result.message });
  }

  return {
    waiting: (place: Place) => boxes.get(keyOf(place))?.files ?? none,
    /** Where files wait. */
    places: () => [...boxes.values()].map(({ place }) => place),
    subscribe(listener: () => void) {
      listeners.add(listener);
      return () => {
        listeners.delete(listener);
      };
    },
    add(place: Place, files: File[]) {
      const more = files.map((file): Upload => {
        const { name, size, type } = file;
        const picture = fileKind(type) === "picture";
        return {
          key: newId(),
          name,
          size,
          type,
          file,
          state: "uploading",
          done: 0,
          ...(picture && { preview: URL.createObjectURL(file) }),
        };
      });
      const old = boxes.get(keyOf(place))?.files ?? none;
      boxes.set(keyOf(place), { place, files: [...old, ...more] });
      tell();
      for (const one of more) start(one);
    },
    retry(key: string) {
      const one = [...boxes.values()]
        .flatMap(({ files }) => files)
        .find((file) => file.key === key);
      if (one?.state !== "failed") return;
      change(key, { state: "uploading", done: 0, problem: undefined });
      start(one);
    },
    /** Takes files out of their box, and back from the server. */
    remove(keys: string[]) {
      for (const [name, box] of boxes) {
        const gone = box.files.filter(({ key }) => keys.includes(key));
        const files = box.files.filter(({ key }) => !keys.includes(key));
        if (files.length > 0) boxes.set(name, { ...box, files });
        else boxes.delete(name);
        this.discard(gone);
      }
      tell();
    },
    /** For places that the person can't write in any more. */
    clear(isGone: (place: Place) => boolean) {
      const gone = [...boxes.values()].filter(({ place }) => isGone(place));
      if (gone.length > 0)
        this.remove(gone.flatMap(({ files }) => files.map(({ key }) => key)));
    },
    /** For a page that closes. What was going up counts as failed, and can be tried again. */
    stop() {
      for (const stop of [...stops.values()]) stop();
    },
    /** For files that no message needs any more, and that aren't sent. */
    discard(files: readonly Upload[]) {
      this.forget(files);
      for (const { key, saved } of files) {
        stops.get(key)?.();
        if (saved && isOpen()) api.remove(saved.id);
      }
    },
    /** For files that were sent. */
    forget(files: readonly Upload[]) {
      for (const { preview } of files)
        if (preview) URL.revokeObjectURL(preview);
    },
    /** Takes all files of a place out of the box, for their message. */
    take(place: Place): readonly Upload[] {
      const files = boxes.get(keyOf(place))?.files ?? none;
      boxes.delete(keyOf(place));
      tell();
      return files;
    },
    /** Sends the files of a message once more, because the server had cleared them away. */
    async again(
      files: readonly Upload[],
    ): Promise<{ ok: true; files: Upload[] } | { ok: false; message: string }> {
      const results = await Promise.all(
        files.map(({ file }) =>
          file
            ? send(
                file,
                () => {},
                () => {},
                () => true,
              )
            : notHere,
        ),
      );
      const failed = results.find((result) => !result.ok);
      if (failed && !failed.ok) return failed;
      return {
        ok: true,
        files: files.map((one, i) => {
          const result = results[i];
          return result?.ok ? { ...one, saved: result.file } : one;
        }),
      };
    },
  };
}
