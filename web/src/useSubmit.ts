import { type FormEvent, useRef, useState } from "react";
import { markSaved } from "./unsaved";

type Failure = { ok: false; message: string };

/**
 * Sends a form once, however often it is clicked, and remembers why it failed. If the form is
 * gone when the answer comes, onSuccess isn't called: someone else may be using the page by then.
 */
export function useSubmit<Success extends { ok: true }>(
  send: (text: (field: string) => string) => Promise<Success | Failure>,
  onSuccess: (result: Success) => void | Promise<void>,
) {
  const sending = useRef(false); // changes at once, while busy waits for a redraw
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState("");

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (sending.current) return;
    sending.current = true;
    const form = event.currentTarget;
    const fields = new FormData(form);
    setBusy(true);
    setProblem("");
    const result = await send((field) => String(fields.get(field) ?? ""));
    if (!form.isConnected) {
      if (result.ok) markSaved(textsIn(form), fields);
      return;
    }
    // Creating an account can still be waiting for the invitation.
    if (result.ok) await onSuccess(result);
    else setProblem(result.message);
    sending.current = false;
    setBusy(false);
  }

  return { busy, problem, submit, forget: () => setProblem("") };
}

const textsIn = (form: HTMLFormElement) =>
  [...form.elements].filter(
    (one) =>
      one instanceof HTMLInputElement || one instanceof HTMLTextAreaElement,
  );
