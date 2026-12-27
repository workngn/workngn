// Files in messages: how they look in a message, and how they wait in the box to write in.
// Nothing here talks to the server. The page gives the files and hears what people do.
import {
  type ClipboardEvent,
  createContext,
  type DragEvent,
  type ReactNode,
  type SyntheticEvent,
  useContext,
  useEffect,
  useRef,
  useState,
} from "react";
import { flushSync } from "react-dom";
import { Icon } from "./icons";
import { Help } from "./parts";

/** The server's rules. It checks them again. */
export const mostFiles = 10;
export const biggestFile = 25 * 1024 * 1024;

export type FileKind = "picture" | "pdf" | "other";

const pictures = ["image/png", "image/jpeg", "image/gif", "image/webp"];

/** Pictures and PDFs open in the browser. Everything else is only downloaded. */
export function fileKind(type: string): FileKind {
  if (pictures.includes(type)) return "picture";
  return type === "application/pdf" ? "pdf" : "other";
}

/** "340 KB" or "1.2 MB", as people know it from their computer. */
export function fileSize(bytes: number): string {
  if (bytes < 1024) return bytes === 1 ? "1 byte" : `${bytes} bytes`;
  if (bytes < 1024 * 1024) return `${Math.round(bytes / 1024)} KB`;
  const mb = bytes / (1024 * 1024);
  return `${mb < 10 ? Math.round(mb * 10) / 10 : Math.round(mb)} MB`;
}

/** "Picture", "PDF", or the ending of the name, like "ZIP file". */
export function fileWord(name: string, type: string): string {
  const kind = fileKind(type);
  if (kind === "picture") return "Picture";
  if (kind === "pdf") return "PDF";
  const ending = /\.([a-z0-9]{1,5})$/i.exec(name)?.[1];
  return ending ? `${ending.toUpperCase()} file` : "File";
}

/**
 * Which of the new files a message can take, and a plain sentence for each that it can't.
 * "already" is how many files wait in the box.
 */
export function chooseFiles<One extends { name: string; size: number }>(
  files: One[],
  already: number,
): { taken: One[]; problems: string[] } {
  const problems: string[] = [];
  const small = files.filter((one) => {
    if (one.size <= biggestFile) return true;
    problems.push(
      `"${one.name}" is larger than ${fileSize(biggestFile)}, so it can't be sent.`,
    );
    return false;
  });
  const room = Math.max(0, mostFiles - already);
  if (small.length > room) {
    const left = small.length - room;
    problems.push(
      `A message can have ${mostFiles} files. ${left === 1 ? "One was" : `${left} were`} left out.`,
    );
  }
  return { taken: small.slice(0, room), problems };
}

export type ShownFile = {
  id: string;
  name: string;
  /** In bytes. */
  size: number;
  /** As the server says it, like "image/png". */
  type: string;
  /** Where it opens or downloads. */
  href: string;
  /** For a picture: what to show, and its size, so that its place is kept free. */
  picture?: { src: string; width: number; height: number; text?: string };
  /** Somebody deleted it, or it was cleared away. */
  gone?: boolean;
};

const widest = 384; // of one picture alone, in pixels
const highest = 320;
const smallest = 160; // so that a very long or very wide one can still be seen and hit

/**
 * The place of one picture alone. It keeps its shape, at most 384 by 320. A very long
 * screenshot would become a thin line, so its place is at least 160 wide and shows the top
 * of it. A very wide one is at least 160 high and shows its left part. A picture that is
 * smaller than that is never made bigger.
 */
export function pictureBox(width: number, height: number) {
  const scale = Math.min(1, widest / width, highest / height);
  return {
    width: Math.round(Math.max(width * scale, Math.min(smallest, width))),
    height: Math.round(Math.max(height * scale, Math.min(smallest, height))),
  };
}

/**
 * What a paste adds as files. Cells copied from a spreadsheet, or text from a document,
 * often come as text together with a picture of it. Then the text is what people mean:
 * it goes into the box as always, and no file is added.
 */
export function pastedFiles(clipboard: {
  files: ArrayLike<File>;
  getData(format: string): string;
}): File[] {
  if (clipboard.getData("text/plain").trim()) return [];
  return Array.from(clipboard.files);
}

/**
 * The files of a message, below its text. Pictures come first: one alone is shown large,
 * several stand side by side as squares. PDFs and other files are rows with name and size.
 * A picture's place has its final size before it has loaded, so nothing jumps.
 */
export function MessageFiles(props: {
  files: ShownFile[];
  /**
   * A plain click on a picture calls this, for the large view. With Ctrl, Cmd, Shift or the
   * middle button the link still opens a new tab. Without it, every click opens a new tab.
   */
  onOpen?: (file: ShownFile) => void;
}) {
  const { onOpen } = props;
  const shown = props.files.filter(
    (one) => !one.gone && one.picture && fileKind(one.type) === "picture",
  );
  const rows = props.files.filter((one) => !shown.includes(one));
  const [alone] = shown;
  return (
    <div className="w-files">
      {shown.length === 1 && alone?.picture && (
        <PictureLink
          file={alone}
          picture={alone.picture}
          onOpen={onOpen}
          large
        />
      )}
      {shown.length > 1 && (
        <ul className="w-file-tiles" aria-label="Pictures in this message">
          {shown.map(
            (one) =>
              one.picture && (
                <li key={one.id}>
                  <PictureLink
                    file={one}
                    picture={one.picture}
                    onOpen={onOpen}
                  />
                </li>
              ),
          )}
        </ul>
      )}
      {rows.length > 0 && (
        <ul className="w-file-rows" aria-label="Files in this message">
          {rows.map((one) => (
            <li key={one.id}>
              <FileRow file={one} />
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}

/** Whether a click is a plain one: the left button, and no key that asks for a new tab. */
export function plainClick(click: {
  button: number;
  ctrlKey: boolean;
  metaKey: boolean;
  shiftKey: boolean;
  altKey: boolean;
}) {
  return (
    click.button === 0 &&
    !click.ctrlKey &&
    !click.metaKey &&
    !click.shiftKey &&
    !click.altKey
  );
}

/** Changes when the workspace reconnects. Only failed pictures need another request. */
export const PictureConnection = createContext(0);

function Picture(props: {
  name: string;
  aspectRatio?: string;
  children: (onError: (event: SyntheticEvent) => void) => ReactNode;
}) {
  const connection = useContext(PictureConnection);
  const [failedOn, setFailedOn] = useState<number>();
  const hadFocus = useRef(false); // when the picture failed, so that the keyboard keeps its place
  if (failedOn !== connection)
    return props.children(({ currentTarget }) => {
      const link = currentTarget.closest("a");
      hadFocus.current = !!link && link === document.activeElement;
      setFailedOn(connection);
    });
  return (
    <button
      ref={(button) => {
        if (hadFocus.current) button?.focus();
        hadFocus.current = false;
      }}
      type="button"
      className="w-picture-retry"
      style={{ aspectRatio: props.aspectRatio }}
      onClick={({ currentTarget }) => {
        const place = currentTarget.parentElement;
        const view = currentTarget.closest("dialog");
        flushSync(() => setFailedOn(undefined));
        // The button is gone. In the large view, the keyboard goes to "Close", as when it opens.
        (view?.querySelector("button") ?? place?.querySelector("a"))?.focus();
      }}
    >
      This picture couldn't load. <span>Try again</span>
      <span className="w-hidden-text"> with {props.name}</span>
    </button>
  );
}

function PictureLink(props: {
  file: ShownFile;
  picture: NonNullable<ShownFile["picture"]>;
  onOpen?: (file: ShownFile) => void;
  large?: boolean;
}) {
  const { file, picture, onOpen } = props;
  const { width, height } = picture;
  const box = pictureBox(width, height);
  const aspectRatio = props.large ? `${box.width} / ${box.height}` : undefined;
  return (
    <figure
      className={props.large ? "w-file-picture" : "w-file-tile"}
      style={props.large ? { width: box.width } : undefined}
    >
      <Picture key={picture.src} name={file.name} aspectRatio={aspectRatio}>
        {(onError) => (
          <a
            href={file.href}
            target="_blank"
            rel="noreferrer"
            onClick={
              onOpen &&
              ((event) => {
                if (!plainClick(event)) return;
                event.preventDefault();
                onOpen(file);
              })
            }
            style={{
              aspectRatio,
              maxWidth: props.large ? box.width : undefined,
            }}
          >
            <img
              onError={onError}
              src={picture.src}
              alt={picture.text || file.name}
              width={width}
              height={height}
              loading="lazy"
            />
          </a>
        )}
      </Picture>
      <figcaption>
        <span className="w-file-name">{file.name}</span>
        <span className="w-file-size">{fileSize(file.size)}</span>
      </figcaption>
    </figure>
  );
}

function FileRow({ file }: { file: ShownFile }) {
  const word = fileWord(file.name, file.type);
  const facts = (
    <span className="w-file-facts">
      <span className="w-file-name">{file.name}</span>
      <span className="w-file-size">
        {file.gone
          ? "This file is no longer here."
          : `${word}, ${fileSize(file.size)}`}
      </span>
    </span>
  );
  if (file.gone)
    return (
      <p className="w-file-row w-file-gone">
        <span className="w-file-sign">
          <Icon name="file" size={20} />
        </span>
        {facts}
      </p>
    );
  const opens = fileKind(file.type) !== "other";
  return (
    <a
      className="w-file-row"
      href={file.href}
      {...(opens
        ? { target: "_blank", rel: "noreferrer" }
        : { download: file.name })}
    >
      <span className="w-file-sign">
        <Icon name="file" size={20} />
      </span>
      {facts}
      <span className="w-file-does">
        {opens ? "Open" : "Download"}
        {!opens && <Icon name="download" />}
      </span>
    </a>
  );
}

/**
 * One picture, large, over the page. Chat opens it when somebody clicks a picture in a
 * message, and takes it away in "onClose": Escape, the button "Close" and a click beside
 * the picture all end there. With several pictures in a message, give "onPrevious" and
 * "onNext" where there is one, and "place", like "2 of 4"; the arrow keys walk them too.
 * "large" is the address of the picture in a size for the screen. The whole file still
 * opens in a new tab, from the link.
 */
export function PictureView(props: {
  file: ShownFile;
  large: string;
  place?: string;
  onClose: () => void;
  onPrevious?: () => void;
  onNext?: () => void;
}) {
  const { file, onClose, onPrevious, onNext } = props;
  const box = useRef<HTMLDialogElement>(null);
  const close = useRef<HTMLButtonElement>(null);
  useEffect(() => {
    const dialog = box.current;
    if (dialog && !dialog.open) dialog.showModal();
    // Not on "Open in a new tab", where Enter would leave the page.
    close.current?.focus();
    return () => dialog?.close();
  }, []);
  const text = file.picture?.text || file.name;
  return (
    <dialog
      ref={box}
      className="w-picture-view"
      aria-label={file.name}
      onCancel={(event) => {
        event.preventDefault();
        onClose();
      }}
      onClick={(event) => event.target === event.currentTarget && onClose()}
      onKeyDown={(event) => {
        // Let the browser cancel the dialog without also closing the thread.
        if (event.key === "Escape") event.stopPropagation();
        if (event.key === "ArrowLeft") onPrevious?.();
        if (event.key === "ArrowRight") onNext?.();
      }}
    >
      <div className="w-picture-view-head">
        {/* Read out with each step, because the focus stays on the button. */}
        <span className="w-file-facts" aria-live="polite" aria-atomic="true">
          <span className="w-file-name">{file.name}</span>
          <span className="w-file-size">
            {props.place ? `${props.place}, ` : ""}
            {fileSize(file.size)}
          </span>
        </span>
        <a
          className="w-button"
          href={file.href}
          target="_blank"
          rel="noreferrer"
        >
          Open in a new tab
        </a>
        <a
          className="w-button"
          href={file.href}
          download={file.name}
          aria-label={`Download ${file.name}`}
          title="Download"
        >
          <Icon name="download" />
        </a>
        <button
          ref={close}
          type="button"
          className="w-button"
          onClick={onClose}
        >
          <Icon name="close" /> Close
        </button>
      </div>
      <div className="w-picture-view-place">
        <Picture key={props.large} name={file.name}>
          {(onError) => (
            <img
              onError={onError}
              src={props.large}
              alt={text}
              // Never larger than it is: a small picture stays sharp.
              style={{
                maxWidth: file.picture?.width,
                maxHeight: file.picture?.height,
              }}
            />
          )}
        </Picture>
      </div>
      {(onPrevious || onNext) && (
        <div className="w-picture-view-walk">
          <button
            type="button"
            className="w-button"
            // Off, but still there for the keyboard: the focus stays in the view at the first picture.
            aria-disabled={!onPrevious}
            onClick={onPrevious}
          >
            Previous
          </button>
          <button
            type="button"
            className="w-button"
            aria-disabled={!onNext}
            onClick={onNext}
          >
            Next
          </button>
        </div>
      )}
    </dialog>
  );
}

/**
 * The button that adds files, for the box to write in. On a server where files are turned
 * off, leave it out: nothing then hints at files.
 */
export function AddFiles(props: {
  onFiles: (files: File[]) => void;
  disabled?: boolean;
}) {
  // The field for files exists only while the choice is open, so the Tab key never meets it.
  function choose() {
    const input = document.createElement("input");
    input.type = "file";
    input.multiple = true;
    input.onchange = () => props.onFiles([...(input.files ?? [])]);
    input.click();
  }
  return (
    <button
      type="button"
      className="w-button w-button-quiet w-add-files"
      aria-label="Add files"
      title="Add files"
      disabled={props.disabled}
      onClick={choose}
    >
      <Icon name="attach" size={20} />
    </button>
  );
}

/**
 * Stands around the box to write in. Files dropped on it and pictures pasted into it go to
 * "onFiles". While somebody drags files over it, it says what dropping does. Without
 * "onFiles", where files are turned off, it does nothing.
 */
export function DropPlace(props: {
  onFiles?: (files: File[]) => void;
  /** Only for the look page: shows it as while files are dragged over it. */
  showDrop?: boolean;
  children: ReactNode;
}) {
  const { onFiles } = props;
  const [over, setOver] = useState(0); // enter and leave come for every child
  if (!onFiles) return <div className="w-drop">{props.children}</div>;
  const withFiles = (event: DragEvent) =>
    event.dataTransfer.types.includes("Files");
  return (
    // biome-ignore lint/a11y/noStaticElementInteractions: the button "Add files" does the same for the keyboard
    <div
      className="w-drop"
      onDragEnter={(event) => withFiles(event) && setOver((n) => n + 1)}
      onDragLeave={(event) =>
        withFiles(event) && setOver((n) => Math.max(0, n - 1))
      }
      onDragOver={(event) => withFiles(event) && event.preventDefault()}
      onDrop={(event) => {
        if (!withFiles(event)) return;
        event.preventDefault();
        setOver(0);
        onFiles([...event.dataTransfer.files]);
      }}
      onPaste={(event: ClipboardEvent) => {
        const pasted = pastedFiles(event.clipboardData);
        if (pasted.length === 0) return; // text goes into the box as always
        event.preventDefault();
        onFiles(pasted);
      }}
    >
      {props.children}
      {(over > 0 || props.showDrop) && (
        <p className="w-drop-here">
          <Icon name="attach" size={20} /> Drop files here to add them
        </p>
      )}
    </div>
  );
}

/** The files that wait in the box to write in, above the text. */
export function WaitingFiles(props: { children: ReactNode }) {
  return (
    <ul className="w-waiting" aria-label="Files of this message">
      {props.children}
    </ul>
  );
}

export type WaitingState = "uploading" | "ready" | "failed";

/**
 * One file that waits to be sent: its name, and its size, its progress, or why it failed.
 * "Remove" is always there. A picture can show itself small, from the person's own computer.
 */
export function WaitingFile(props: {
  name: string;
  size: number;
  type: string;
  state: WaitingState;
  /** While it uploads: how much is done, from 0 to 1. */
  done?: number;
  /** A small picture of it. */
  preview?: string;
  onRemove: () => void;
  /** After it failed. */
  onRetry?: () => void;
  /** After it failed: why, as a whole sentence, in place of "The upload failed." */
  problem?: string;
}) {
  const { name, state } = props;
  const percent = Math.round(Math.min(1, Math.max(0, props.done ?? 0)) * 100);
  return (
    <li
      className={`w-waiting-file${state === "failed" ? " w-waiting-failed" : ""}`}
    >
      <span className="w-file-sign">
        {props.preview ? (
          <img src={props.preview} alt="" />
        ) : (
          <Icon name="file" size={20} />
        )}
      </span>
      <span className="w-file-facts">
        <span className="w-file-name">{name}</span>
        {state === "ready" && (
          <span className="w-file-size">
            {fileSize(props.size)}
            <span className="w-hidden-text"> Ready to send.</span>
          </span>
        )}
        {state === "uploading" && (
          <span className="w-waiting-progress">
            <progress
              value={percent}
              max={100}
              aria-label={`Uploading ${name}`}
            />
            <span className="w-file-size">{percent}%</span>
          </span>
        )}
        {state === "failed" && (
          <span className="w-waiting-problem" role="alert">
            <span className="w-hidden-text">{name}: </span>
            {props.problem || "The upload failed."}
            {props.problem && <Help message={props.problem} />}
            {props.onRetry && (
              <button
                type="button"
                className="w-waiting-retry"
                onClick={props.onRetry}
              >
                Try again
                <span className="w-hidden-text"> with {name}</span>
              </button>
            )}
          </span>
        )}
      </span>
      <button
        type="button"
        className="w-waiting-remove"
        title="Remove"
        onClick={props.onRemove}
      >
        <Icon name="close" />
        <span className="w-hidden-text">Remove {name}</span>
      </button>
    </li>
  );
}
