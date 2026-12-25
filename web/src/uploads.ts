import { fileKind } from "./design";
import { newId, type Place, type SavedFile } from "./messages";

export type UploadResult = { ok: true; file: SavedFile } | Failure;
type Failure = {
  ok: false;
  message: string;
  unreachable?: true; // nobody refused it, so it can go up later
};
/** Sends one file. "stop" ends it early, and then the answer doesn't matter any more. */
export type FileApi = {
  upload: (
    file: File,
    onProgress: (done: number) => void,
  ) => { answer: Promise<UploadResult>; stop: () => void };
  remove: (fileId: string) => Promise<unknown>;
  /** Whether the server answers. It costs almost nothing, unlike a file. */
  isThere: () => Promise<boolean>;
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
  waits?: true; // for the connection. Then it goes up by itself
  tried?: true; // it went up by itself already, so the next time is up to the person
  preview?: string; // an address of the picture on this computer
};
/** The files of one box, as they are kept through a reload. */
export type KeptFiles = { place: Place; files: readonly Upload[] };
export type Uploads = ReturnType<typeof createUploads>;

const atOnce = 3;
const tooLate: UploadResult = {
  ok: false,
  message: "This page closed first.",
  unreachable: true,
};
const waitsForServer =
  "The server can't be reached. This goes up by itself once it can.";
const cutOff = "Its upload was cut off. Remove it, and add it again.";
const longestPause = 15_000; // milliseconds between two looks for the server
const notHere: UploadResult = {
  ok: false,
  message: "Its files waited too long. Discard it, and add them again.",
};
const keyOf = (place: Place) => place.threadId ?? place.channelId;

/**
 * Sends files as soon as someone chose them, and keeps them for their channel or thread, also
 * while the person looks elsewhere. "isOpen" says whether their page is still there. After that
 * nothing more goes up, because someone else may be signed in by then.
 *
 * An upload that finds no connection starts again by itself, once, when the server answers. A
 * large file shouldn't go up over and over on a connection that keeps breaking.
 *
 * "before" is what was left before a reload, and "keep" hears when that changes.
 */
export function createUploads(
  api: FileApi,
  isOpen: () => boolean,
  before: readonly KeptFiles[] = [],
  keep: () => void = () => {},
) {
  const boxes = new Map<string, KeptFiles>();
  for (const { place, files } of before)
    boxes.set(keyOf(place), { place, files: files.map(asLeft) });
  const none: readonly Upload[] = [];
  const listeners = new Set<() => void>();
  const stops = new Map<string, () => void>(); // of the ones that go up now
  const queue: (() => void)[] = [];
  let running = 0;
  let looking = false; // for the server
  let looks = 0; // since it last answered
  let timer: ReturnType<typeof setTimeout> | undefined;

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
      if (news.state) keep(); // not with every bit of progress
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

  async function start(one: Upload) {
    const { key, file } = one;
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
    else if (result.unreachable && !one.tried) {
      change(key, { state: "failed", problem: waitsForServer, waits: true });
      lookLater();
    } else change(key, { state: "failed", problem: result.message });
  }

  function startAgain(one: Upload, tried?: true) {
    const fresh = { problem: undefined, waits: undefined, tried };
    change(one.key, { state: "uploading", done: 0, ...fresh });
    start({ ...one, ...fresh });
  }

  const waitingForServer = () =>
    [...boxes.values()].flatMap(({ files }) =>
      files.filter(({ waits }) => waits),
    );

  function lookLater() {
    if (timer !== undefined) return;
    timer = setTimeout(look, Math.min(2000 * 2 ** looks, longestPause));
    looks++;
  }

  /** Starts what waits, if the server answers. Otherwise it looks again later. */
  async function look() {
    clearTimeout(timer);
    timer = undefined;
    if (looking || !isOpen() || waitingForServer().length === 0) return;
    looking = true;
    const isThere = await api.isThere();
    looking = false;
    if (!isOpen()) return;
    if (!isThere) return lookLater();
    looks = 0;
    for (const one of waitingForServer()) startAgain(one, true);
  }

  return {
    waiting: (place: Place) => boxes.get(keyOf(place))?.files ?? none,
    /** What a reload keeps. The storage takes no contents, only what the server has already. */
    kept: (): KeptFiles[] =>
      [...boxes.values()].map(({ place, files }) => ({
        place,
        files: files.map(withoutContents),
      })),
    /** Looks at once whether files can go up now, because the connection may be back. */
    wake() {
      looks = 0;
      look();
    },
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
      keep();
      tell();
      for (const one of more) start(one);
    },
    retry(key: string) {
      const one = [...boxes.values()]
        .flatMap(({ files }) => files)
        .find((file) => file.key === key);
      if (one?.state === "failed" && one.file) startAgain(one);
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
      keep();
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
      keep();
      tell();
      return files;
    },
    /** Sends the files of a message once more, because the server had cleared them away. */
    async again(
      files: readonly Upload[],
    ): Promise<{ ok: true; files: Upload[] } | Failure> {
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

/** The storage takes no files. The server has them already, and the page only needs their names. */
export const withoutContents = ({ file: _, preview: __, ...one }: Upload) =>
  one as Upload;

/** After a reload, the page has a file no more. So one that the server doesn't have is lost. */
const asLeft = (one: Upload): Upload =>
  one.state === "ready" && one.saved
    ? one
    : { ...one, state: "failed", problem: cutOff, waits: undefined };
