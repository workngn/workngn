import { useEffect, useRef, useState } from "react";
import { Note } from "./design";

/** Keep the same live region for a whole save, including any queued choices. */
function SaveStatus({
  busy,
  saved,
}: {
  busy: boolean;
  saved?: boolean | string;
}) {
  const [slow, setSlow] = useState(false);
  useEffect(() => {
    if (!busy) {
      setSlow(false);
      return;
    }
    const timer = setTimeout(() => setSlow(true), 500);
    return () => clearTimeout(timer);
  }, [busy]);
  const message = busy ? slow && "Saving…" : saved === true ? "Saved." : saved;
  return (
    <span
      className={message ? "w-quiet w-small" : "w-hidden-text"}
      role="status"
    >
      {message}
    </span>
  );
}

/** Lock the fields that would disappear on success. Drafts kept elsewhere can stay editable. */
export function formSave(busy: boolean, saved?: string) {
  return { readOnly: busy, status: <SaveStatus busy={busy} saved={saved} /> };
}

type Reply = { ok: true } | { ok: false; message: string };

/**
 * A refusal in the middle of a run still matters when its last choice succeeds. While the page asks the
 * person something first ("asking"), nothing is being saved.
 */
export function useSaveFeedback(asking = false) {
  const [saved, setSaved] = useState(false);
  const [earlier, setEarlier] = useState("");
  const [busy, setBusy] = useState(false);
  function begin() {
    setEarlier("");
    setSaved(false);
    setBusy(true);
  }
  function finish(ok: boolean) {
    setSaved(ok);
    setBusy(false);
  }
  function refused(message: string) {
    setEarlier(`An earlier choice wasn't saved. ${message}`);
  }
  const status = (
    <>
      <SaveStatus busy={busy && !asking} saved={saved} />
      {earlier && <Note kind="problem">{earlier}</Note>}
    </>
  );
  return { begin, finish, refused, status };
}

/** Send in order. While a request runs only the latest replacement needs sending. */
export function useSaveChoice<T>(
  send: (value: T) => Promise<Reply>,
  mode: "latest" | "once" = "latest",
) {
  const next = useRef<() => Promise<Reply>>(undefined);
  const sending = useRef(false);
  const [pending, setPending] = useState<T>();
  const [problem, setProblem] = useState("");
  const feedback = useSaveFeedback();
  async function choose(value: T) {
    if (mode === "once" && sending.current) return;
    next.current = () => send(value);
    setPending(value);
    if (sending.current) return;
    sending.current = true;
    feedback.begin();
    setProblem("");
    while (next.current !== undefined) {
      const request = next.current;
      next.current = undefined;
      const result = await request();
      if (next.current === undefined) {
        feedback.finish(result.ok && mode === "latest");
        if (!result.ok) setProblem(result.message);
      } else if (!result.ok) feedback.refused(result.message);
    }
    sending.current = false;
    setPending(undefined);
  }
  return { pending, choose, problem, status: feedback.status };
}
