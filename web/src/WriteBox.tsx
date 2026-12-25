import { type FormEvent, useRef, useState, useSyncExternalStore } from "react";
import {
  AddFiles,
  Button,
  chooseFiles,
  DropPlace,
  Note,
  WaitingFile,
  WaitingFiles,
} from "./design";
import { excess } from "./excess";
import { sendOnEnter } from "./MessageRow";
import { toldBy, toStored } from "./naming";
import type { Outbox, Place } from "./outbox";
import type { Upload } from "./uploads";
import { useNaming } from "./useNaming";

const limit = 10_000; // characters, as on the server
const noFiles: readonly Upload[] = [];
const never = () => () => {};

/** What a screen reader says once all chosen files are uploaded. One that failed says so itself. */
export function readyWords(files: readonly Pick<Upload, "name" | "state">[]) {
  if (files.some(({ state }) => state === "uploading")) return "";
  const ready = files.filter(({ state }) => state === "ready");
  if (ready.length === 0) return "";
  return ready.length === 1
    ? `${ready[0]?.name} is ready to send.`
    : `${ready.length} files are ready to send.`;
}

type Props = {
  place: Place;
  label: string;
  outbox: Outbox;
  /** Offers to send a reply to the channel too. */
  alsoLabel?: string;
};

/** Where people write and add files. It keeps what isn't sent while they look elsewhere. */
export function WriteBox({ place, label, outbox, alsoLabel }: Props) {
  const draft = outbox.draft(place);
  const also = useRef<HTMLInputElement>(null);
  const box = useRef<HTMLTextAreaElement>(null);
  const [problem, setProblem] = useState("");
  const { uploads } = outbox; // missing if this server doesn't keep files
  const waiting = () => uploads?.waiting(place) ?? noFiles;
  const files = useSyncExternalStore(
    uploads?.subscribe ?? never,
    waiting,
    waiting,
  );

  function addFiles(more: File[]) {
    const { taken, problems } = chooseFiles(more, files.length);
    uploads?.add(place, taken);
    setProblem(problems.join(" "));
    box.current?.focus();
  }

  const naming = useNaming({
    field: box,
    channelId: place.channelId,
    start: { text: draft?.text ?? "", names: draft?.names ?? [] },
    asks: { files: files.length > 0, onChoice: () => setProblem("") },
  });

  const keep = () =>
    outbox.keepDraft(place, {
      ...naming.written(),
      alsoInChannel: also.current?.checked ?? false,
    });

  function submit(event: FormEvent) {
    event.preventDefault();
    send(false);
  }
  function send(asked: boolean) {
    const { text: typed, names } = naming.written();
    const text = toStored(typed, names).trimEnd();
    if (!box.current || (!text && files.length === 0)) return;
    const failed = files.find(({ state }) => state === "failed");
    if (failed) {
      setProblem(
        `Nothing was sent. "${failed.name}" isn't uploaded. ${failed.file ? "Try it again, or remove it." : "Remove it, and add it again."}`,
      );
      return;
    }
    if (files.some(({ state }) => state === "uploading")) {
      setProblem("Your files are still uploading. Send again in a moment.");
      return;
    }
    const tooLong = excess(text, "A message", limit, []);
    if (tooLong) {
      setProblem(tooLong);
      return;
    }
    const asking = naming.asked;
    if (asking.kind === "unknown") {
      setProblem(`Nothing was sent. ${asking.line} Send again in a moment.`);
      return;
    }
    if (asking.kind === "choose") {
      setProblem("Nothing was sent. Choose a project first.");
      return;
    }
    if (!asked && naming.mustAsk()) return;
    const { people, agents } = toldBy(names);
    outbox.add(
      also.current?.checked ? { ...place, alsoInChannel: true } : place,
      text,
      [...people, ...agents],
      uploads?.take(place),
      asking.kind === "agent" ? asking.ask : undefined,
    );
    if (also.current) also.current.checked = false;
    box.current.value = "";
    naming.clear();
    keep();
    box.current.focus();
    setProblem("");
  }

  const form = (
    <form className="write" onSubmit={submit}>
      {files.length > 0 && (
        <WaitingFiles>
          {files.map(({ key, ...one }) => (
            <WaitingFile
              key={key}
              {...one}
              onRemove={() => {
                uploads?.remove([key]);
                setProblem("");
                box.current?.focus();
              }}
              onRetry={
                one.file && // only the server's copy is left after a reload
                (() => {
                  uploads?.retry(key);
                  setProblem("");
                  box.current?.focus();
                })
              }
            />
          ))}
        </WaitingFiles>
      )}
      {/* It must be there before the first file. Otherwise a screen reader doesn't say it. */}
      {uploads && (
        <p className="w-hidden-text" role="status">
          {readyWords(files)}
        </p>
      )}
      {uploads && <AddFiles onFiles={addFiles} />}
      <div className="w-people-place">
        {naming.list}
        <textarea
          {...naming.fieldProps}
          ref={box}
          className="w-field-input"
          aria-label={label}
          aria-describedby={naming.describedBy}
          aria-invalid={problem ? true : undefined}
          placeholder={label}
          defaultValue={draft?.text}
          rows={1}
          onChange={() => {
            naming.changed();
            keep();
            setProblem("");
          }}
          onKeyDown={(event) => {
            if (!naming.onKeyDown(event)) sendOnEnter(event);
          }}
        />
      </div>
      <Button type="submit" kind="main">
        Send
      </Button>
      {naming.line}
      {naming.projectChoice}
      {naming.question(() => send(true))}
      {alsoLabel && (
        <label className="also">
          <input
            ref={also}
            type="checkbox"
            defaultChecked={draft?.alsoInChannel}
            onChange={keep}
          />
          {alsoLabel}
        </label>
      )}
      {problem && <Note kind="problem">{problem}</Note>}
    </form>
  );
  return <DropPlace {...(uploads && { onFiles: addFiles })}>{form}</DropPlace>;
}
