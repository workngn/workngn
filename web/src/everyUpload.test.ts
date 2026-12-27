import type { ReactElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { expect, test, vi } from "vitest";
import { createKeeper } from "./keptUnsent";
import { createOutbox } from "./outbox";
import { memory } from "./pretendStorage";
import { createRemembered } from "./remembered";
import type { FileApi, UploadResult } from "./uploads";
import { WriteBox } from "./WriteBox";

const place = { channelId: "general" };
const open = () => true;
const saved = {
  id: "1",
  name: "plan.png",
  type: "application/octet-stream",
  size: 4,
};
const api: FileApi = {
  upload: () => ({
    answer: Promise.resolve({ ok: true, file: saved }),
    stop: vi.fn(),
  }),
  remove: vi.fn(),
  isThere: async () => true,
};

// Keep the warning from one render to the next and submit without a browser.
let warning: unknown = "";
vi.mock("react", async (load) => ({
  ...(await load<typeof import("react")>()),
  useSyncExternalStore: (_: unknown, read: () => unknown) => read(),
  useId: () => "problem",
  useRef: () => ({ current: { focus: vi.fn() } }),
  useEffect: (effect: () => void) => effect(),
  useState: (initial: unknown) => [
    initial === "" ? warning : initial,
    (next: unknown) => {
      if (initial === "") warning = next;
    },
  ],
}));
vi.mock("./useNaming", () => ({
  useNaming: () => ({
    toSend: () => ({ text: "Plan", names: [] }),
    question: () => null,
    asked: { kind: "none" },
    mustWait: () => false,
    mustAsk: () => false,
    clear: vi.fn(),
    written: () => ({ text: "", names: [] }),
  }),
}));

function composer(files: FileApi) {
  warning = "";
  const send = vi.fn(async () => ({ ok: true, message: undefined }) as const);
  const outbox = createOutbox(send, open, files);
  const uploads = outbox.uploads;
  if (!uploads) throw new Error("No uploads");
  const render = () => WriteBox({ place, outbox, label: "Message" });
  const submit = () => {
    const form = render().props.children as ReactElement<{
      onSubmit: (event: { preventDefault: () => void }) => void;
    }>;
    form.props.onSubmit({ preventDefault: vi.fn() });
  };
  return { uploads, submit, send, html: () => renderToStaticMarkup(render()) };
}

test("a ready download no longer shows a broken picture in the draft", async () => {
  const { uploads, html } = composer(api);
  uploads.add(place, [new File(["text"], saved.name, { type: "image/png" })]);
  try {
    await vi.waitFor(() =>
      expect(html()).toContain("plan.png is ready to send."),
    );
    expect(html()).not.toContain("<img");
  } finally {
    uploads.forget(uploads.take(place));
  }
});

test("automatic recovery clears the failed Send warning", async () => {
  const upload = vi.fn(api.upload).mockReturnValueOnce({
    answer: Promise.resolve<UploadResult>({
      ok: false,
      unreachable: true,
      message: "Offline",
    }),
    stop: vi.fn(),
  });
  const { uploads, submit, html } = composer({ ...api, upload });
  uploads.add(place, [new File(["text"], saved.name)]);
  await vi.waitFor(() => expect(html()).toContain("This goes up by itself"));
  submit();
  expect(html()).toContain("Nothing was sent.");
  uploads.wake();
  await vi.waitFor(() =>
    expect(html()).toContain("plan.png is ready to send."),
  );
  expect(html()).not.toContain("Nothing was sent.");
});

test("a reload keeps only finished uploads usable, a fresh tab starts empty", async () => {
  const shared = memory();
  const session = memory();
  const upload = vi.fn(api.upload).mockReturnValueOnce({
    answer: new Promise(() => {}),
    stop: vi.fn(),
  });
  function tab(storage: Storage) {
    const keeper = createKeeper(
      { accountId: "ana", workspaceId: "acme" },
      open,
      createRemembered(
        () => shared,
        () => storage,
      ),
    );
    const { uploads } = createOutbox(vi.fn(), open, { ...api, upload }, keeper);
    if (!uploads) throw new Error("No uploads");
    return uploads;
  }
  const uploads = tab(session);
  uploads.add(place, [new File([], "empty"), new File(["text"], saved.name)]);
  await vi.waitFor(() =>
    expect(uploads.waiting(place)[1]?.state).toBe("ready"),
  );
  const back = tab(session).waiting(place);
  expect(back).toMatchObject([
    {
      name: "empty",
      state: "failed",
      problem: expect.stringContaining("cut off"),
    },
    { saved, state: "ready" },
  ]);
  expect(back.every((one) => !one.file)).toBe(true);
  expect(tab(memory()).waiting(place)).toEqual([]);
});

test("a ready file uses its sent name in the draft, Remove and announcement", async () => {
  const { uploads, html } = composer(api);
  uploads.add(place, [new File(["text"], "folder/plan.png")]);
  await vi.waitFor(() =>
    expect(uploads.waiting(place)[0]?.state).toBe("ready"),
  );
  const page = html();
  expect(page).toContain(">plan.png is ready to send.<");
  expect(page).toContain("Remove plan.png");
  expect(page).not.toContain("folder/");
});

test("the list of drafts uses the name people will receive", async () => {
  const box = createOutbox(vi.fn(), open, api);
  box.uploads?.add(place, [new File(["text"], "folder/plan.png")]);
  await vi.waitFor(() =>
    expect(box.uploads?.waiting(place)[0]?.state).toBe("ready"),
  );
  expect(box.draft(place)?.files).toEqual(["plan.png"]);
});

for (const action of ["retry", "remove"]) {
  test(`ten files keep their order after ${action} and wait for Send`, async () => {
    const names = Array.from({ length: 10 }, (_, i) => `part-${i}`);
    let refused = false;
    const { uploads, submit, send } = composer({
      ...api,
      upload({ name }) {
        const fail = name === "part-4" && !refused;
        if (fail) refused = true;
        return {
          stop: vi.fn(),
          answer: Promise.resolve<UploadResult>(
            fail
              ? { ok: false, message: "Try later." }
              : { ok: true, file: { ...saved, id: name, name } },
          ),
        };
      },
    });
    uploads.add(
      place,
      names.map((name) => new File(["text"], name)),
    );
    const settled = () =>
      vi.waitFor(() =>
        expect(uploads.waiting(place).map((one) => one.state)).not.toContain(
          "uploading",
        ),
      );
    await settled();
    const bad = uploads.waiting(place)[4];
    if (bad?.state !== "failed") throw new Error("Expected a failed upload");
    submit();
    expect(send).not.toHaveBeenCalled();
    if (action === "retry") uploads.retry(bad.key);
    else uploads.remove([bad.key]);
    await settled();
    expect(send).not.toHaveBeenCalled();
    submit();
    const files = names.filter(
      (name) => action === "retry" || name !== bad.name,
    );
    expect(send).toHaveBeenCalledExactlyOnceWith(
      expect.objectContaining({ text: "Plan", files }),
    );
  });
}
