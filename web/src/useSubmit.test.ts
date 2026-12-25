import { createElement, type FormEvent } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { expect, test, vi } from "vitest";
import { useSubmit } from "./useSubmit";

type Submit = ReturnType<typeof useSubmit>["submit"];

function Form(props: {
  send: () => Promise<{ ok: true }>;
  accept: () => Promise<void>;
  capture: (submit: Submit) => void;
}) {
  const { submit } = useSubmit(props.send, props.accept);
  props.capture(submit);
  return null;
}

test("a second submit is ignored while the invitation is pending", async () => {
  const send = vi.fn(async () => ({ ok: true as const }));
  let finish!: () => void;
  const invitation = new Promise<void>((resolve) => {
    finish = resolve;
  });
  let submit!: Submit;
  renderToStaticMarkup(
    createElement(Form, {
      send,
      accept: () => invitation,
      capture: (handler) => {
        submit = handler;
      },
    }),
  );
  const event = {
    preventDefault() {},
    currentTarget: { isConnected: true },
  } as FormEvent<HTMLFormElement>;
  vi.stubGlobal("FormData", class {});
  try {
    const first = submit(event);
    await Promise.resolve();
    const second = submit(event);
    finish();
    await Promise.all([first, second]);
    expect(send).toHaveBeenCalledTimes(1);
  } finally {
    vi.unstubAllGlobals();
  }
});
