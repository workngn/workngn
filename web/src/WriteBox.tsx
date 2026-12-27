import {
  type FormEvent,
  useEffect,
  useId,
  useRef,
  useState,
  useSyncExternalStore,
} from "react";
import {
  AddFiles,
  Button,
  chooseFiles,
  DropPlace,
  fieldFeedback,
  fileKind,
  Icon,
  Note,
  WaitingFile,
  WaitingFiles,
} from "./design";
import { checkMessage } from "./excess";
import { sendOnEnter } from "./MessageRow";
import { toldBy, toStored } from "./naming";
import { messagePlace, type Outbox, type Place } from "./outbox";
import { hint } from "./shortcuts";
import type { Upload } from "./uploads";
import { useNaming } from "./useNaming";

const noFiles: readonly Upload[] = [];
const uploadWarning = "Your files are still uploading. Send again in a moment.";
const never = () => () => {};

const stackControls = "(max-width: 18rem)";
const stacked = () => globalThis.matchMedia?.(stackControls).matches ?? false;

function watchWidth(listener: () => void) {
  const screen = window.matchMedia(stackControls);
  screen.addEventListener("change", listener);
  return () => screen.removeEventListener("change", listener);
}

type StatusFile = Pick<Upload, "name" | "state" | "waits" | "problem" | "file">;

const uploadingNow = (one: StatusFile) => one.state === "uploading";
const failedUpload = (one: StatusFile) => one.state === "failed";
const waits = (one: StatusFile) => one.waits;

/** Announce the group once the current round ends. */
export function readyWords(files: readonly StatusFile[]) {
  const count = files.length;
  if (!count || files.some(uploadingNow)) return "";
  const failed = files.filter(failedUpload);
  const waiting = failed.filter(waits).length;
  const help = failed.length - waiting;
  if (!failed.length)
    return count === 1
      ? `${files[0]?.name} is ready to send.`
      : `${count} files are ready to send.`;
  if (count === 1 || !failed[0]?.problem) return "";
  const pause = waiting
    ? `${waiting} ${waiting === 1 ? "file is" : "files are"} waiting for the connection.`
    : "";
  if (!help) return pause;
  const next = failed.some((one) => one.file && !one.waits)
    ? "Try again or remove the failed files."
    : help === 1
      ? "Remove it and add it again."
      : "Remove them and add them again.";
  return `${pause} ${help} ${help === 1 ? "file needs" : "files need"} attention. ${next}`.trim();
}

type Props = {
  place: Place;
  label: string;
  outbox: Outbox;
  /** Offers to send a reply to the channel too. */
  alsoLabel?: string;
  /** The keyboard starts here, because someone came to write. */
  atOnce?: boolean;
};

/** Where people write and add files. It keeps what isn't sent while they look elsewhere. */
export function WriteBox(props: Props) {
  const { place, label, outbox, alsoLabel, atOnce } = props;
  const draft = outbox.draft(place);
  // Said when somebody comes back to a draft, and not while they write it.
  const [found, setFound] = useState(!!draft?.text);
  const also = useRef<HTMLInputElement>(null);
  const box = useRef<HTMLTextAreaElement>(null);
  // biome-ignore lint/correctness/useExhaustiveDependencies: only when it appears
  useEffect(() => {
    if (atOnce) box.current?.focus();
  }, []);
  const [warning, setProblem] = useState<string | { fileKey: string }>("");
  const problemId = useId();
  const { uploads } = outbox; // missing if this server doesn't keep files
  const waiting = () => uploads?.waiting(place) ?? noFiles;
  const chosen = useSyncExternalStore(
    uploads?.subscribe ?? never,
    waiting,
    waiting,
  );
  // Once uploaded, show and announce the name and kind that readers will get.
  const files = chosen.map((one) =>
    one.saved
      ? {
          ...one,
          name: one.saved.name,
          preview:
            fileKind(one.saved.type) === "picture" ? one.preview : undefined,
        }
      : one,
  );
  const uploading = files.some(uploadingNow);
  const failures = files.filter(failedUpload);
  const waitingCount = failures.filter(waits).length;
  const failed = failures[0];
  const groupProblems =
    files.length > 1 && (uploading || waitingCount > 0 || failures.length > 1);
  let problem = typeof warning === "string" ? warning : "";
  if (typeof warning !== "string" && failed?.key === warning.fileKey) {
    const next = failed.waits
      ? "Wait for the connection, then send again."
      : failed.file
        ? "Try it again, or remove it."
        : "Remove it, and add it again.";
    problem =
      failed.waits && groupProblems
        ? `Nothing was sent. ${next}`
        : `Nothing was sent. "${failed.name}" isn't uploaded. ${next}`;
  }
  useEffect(() => {
    if (!uploading && problem === uploadWarning) setProblem("");
  }, [uploading, problem]);

  function addFiles(more: File[]) {
    const { taken, problems } = chooseFiles(more, files.length);
    uploads?.add(place, taken);
    setProblem(problems.join(" "));
    box.current?.focus();
  }

  const naming = useNaming({
    field: box,
    channelId: place.channelId,
    reply: !!place.threadId,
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
    const { text: typed, names } = naming.toSend();
    const { text, tooLong } = checkMessage(toStored(typed, names));
    if (!box.current || (!text && files.length === 0)) return;
    if (failed) {
      setProblem({ fileKey: failed.key });
      return;
    }
    if (uploading) {
      setProblem(uploadWarning);
      return;
    }
    if (tooLong) {
      setProblem(tooLong);
      return;
    }
    const asking = naming.asked;
    if (asking.kind === "unknown") {
      void naming.load();
      setProblem(`Nothing was sent. ${asking.line} Send again in a moment.`);
      return;
    }
    if (asking.kind === "choose") {
      setProblem("Nothing was sent. Choose a project first.");
      return;
    }
    const unknown = () =>
      setProblem(
        'Nothing was sent. The page can\'t load whom "@" would tell. Send again if it should go without telling anybody by name.',
      );
    if (!asked && naming.mustWait(() => send(false), unknown)) return;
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
    setFound(false);
    box.current.focus();
    setProblem("");
  }

  const below = useSyncExternalStore(watchWidth, stacked, stacked);
  const clip = uploads && <AddFiles onFiles={addFiles} />;
  const form = (
    <form className={below ? "write write-stacked" : "write"} onSubmit={submit}>
      {files.length > 0 && (
        <WaitingFiles>
          {files.map(({ key, ...one }, index) => {
            const sameName = files.filter((file) => file.name === one.name);
            const name =
              sameName.length > 1
                ? `${one.name} (${index + 1} of ${files.length})`
                : one.name;
            const onRemove = () => {
              uploads?.remove([key]);
              setProblem("");
              box.current?.focus();
            };
            const onRetry =
              one.file && !one.waits && !one.queued
                ? () => {
                    uploads?.retry(key);
                    setProblem("");
                    box.current?.focus();
                  }
                : undefined;
            if (!one.queued && !(groupProblems && one.state === "failed"))
              return (
                <WaitingFile
                  key={key}
                  {...one}
                  name={name}
                  onRemove={onRemove}
                  onRetry={onRetry}
                />
              );
            // Queued files have no progress yet. Group errors share one announcement below.
            return (
              <li
                key={key}
                className={
                  one.queued || one.waits
                    ? "w-waiting-file"
                    : "w-waiting-file w-waiting-failed"
                }
              >
                <span className="w-file-sign">
                  {one.preview ? (
                    <img src={one.preview} alt="" />
                  ) : (
                    <Icon name="file" size={20} />
                  )}
                </span>
                <span className="w-file-facts">
                  <span className="w-file-name">{name}</span>
                  <span
                    className={
                      one.queued || one.waits
                        ? "w-file-size"
                        : "w-waiting-problem"
                    }
                  >
                    {one.queued
                      ? "Waiting to upload"
                      : one.waits && waitingCount > 1
                        ? "Waiting for the connection"
                        : one.problem}
                    {onRetry && (
                      <button
                        type="button"
                        className="w-waiting-retry"
                        aria-label={`Try again with ${name}`}
                        onClick={onRetry}
                      >
                        Try again
                      </button>
                    )}
                  </span>
                </span>
                <button
                  type="button"
                  className="w-waiting-remove"
                  aria-label={`Remove ${name}`}
                  title="Remove"
                  onClick={onRemove}
                >
                  <Icon name="close" />
                </button>
              </li>
            );
          })}
        </WaitingFiles>
      )}
      {/* It must be there before the first file. Otherwise a screen reader doesn't say it. */}
      {uploads && (
        <p className="w-hidden-text" role="status">
          {failed && !groupProblems ? "" : readyWords(files)}
        </p>
      )}
      {groupProblems && waitingCount > 0 && (
        <Note>
          {waitingCount} of {files.length} waiting for the connection.
        </Note>
      )}
      {!below && clip}
      <div className="w-people-place">
        {naming.list}
        <textarea
          {...naming.fieldProps}
          ref={box}
          className="w-field-input"
          aria-label={label}
          {...fieldFeedback(
            naming.describedBy,
            problem ? problemId : undefined,
          )}
          placeholder={label}
          defaultValue={draft?.text}
          rows={1}
          enterKeyHint="enter"
          onChange={() => {
            naming.changed();
            keep();
            setProblem("");
            // In a low window it scrolls away, and the browser only follows the cursor in it.
            box.current?.scrollIntoView({ block: "nearest" });
          }}
          onKeyDown={(event) => {
            if (!naming.onKeyDown(event)) sendOnEnter(event);
          }}
        />
      </div>
      {below && clip}
      <Button type="submit" kind="main" {...hint("send", "Send")}>
        Send
      </Button>
      {naming.line}
      {naming.projectChoice}
      {naming.question(() => send(true))}
      {found && (
        <p className="told quiet">
          This draft is only in this {messagePlace()}.
        </p>
      )}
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
      {problem && (
        <Note id={problemId} kind="problem">
          {problem}
        </Note>
      )}
    </form>
  );
  return <DropPlace {...(uploads && { onFiles: addFiles })}>{form}</DropPlace>;
}
