import {
  createContext,
  type ReactNode,
  useCallback,
  useContext,
  useEffect,
  useRef,
  useState,
} from "react";
import { PictureView } from "./design";
import { FilesContext, shown } from "./files";
import type { SavedFile } from "./messages";

/** Opens a picture over the page, by its ID. It is there inside LargePicture. */
export const OpenPicture = createContext<((id: string) => void) | undefined>(
  undefined,
);

/**
 * Shows a picture of a message large over the page. It stands outside the messages, so it stays
 * open when the one being sent becomes a sent one. "groups" are the files of each message.
 */
export function LargePicture(props: {
  groups: readonly (readonly SavedFile[])[];
  children: ReactNode;
}) {
  const folder = useContext(FilesContext);
  // null keeps the explanation after Back removes a missing picture's step.
  const [open, setOpen] = useState<string | null>();
  const opener = useRef<{ link: Element | null; address: string }>(null);
  const closing = useRef(false);
  const group = props.groups.find((files) =>
    files.some(({ id }) => id === open),
  );
  const pictures = (group ?? [])
    .map((one) => shown(one, folder))
    .filter(({ picture }) => picture);
  const place = pictures.findIndex(({ id }) => id === open);
  const file = pictures[place];
  const at = (index: number) => {
    const id = pictures[index]?.id;
    return id && (() => setOpen(id));
  };
  const previous = at(place - 1);
  const next = at(place + 1);

  const close = useCallback(() => {
    // Back takes a moment. A second click must not close the thread too.
    if (closing.current || !window.history.state?.largePicture) return;
    closing.current = true;
    window.history.back();
  }, []);

  const showing = typeof open === "string";
  const missing = showing && !file;
  useEffect(() => {
    if (!showing) return;
    function closed() {
      setOpen(missing ? null : undefined);
      focusOpener(opener.current);
    }
    window.addEventListener("popstate", closed, { once: true });
    return () => window.removeEventListener("popstate", closed);
  }, [showing, missing]);

  useEffect(() => {
    if (missing) close();
  }, [missing, close]);

  useEffect(() => {
    if (open !== null) return;
    const timer = setTimeout(() => setOpen(undefined), 10_000);
    return () => clearTimeout(timer);
  }, [open]);

  return (
    <OpenPicture
      value={(id) => {
        // Keep the router's address and visit key so the thread stays in place.
        const { history } = window;
        if (!history.state?.largePicture)
          history.pushState({ ...history.state, largePicture: true }, "");
        closing.current = false;
        opener.current = {
          link: document.activeElement,
          address: `${folder}/${id}`,
        };
        setOpen(id);
      }}
    >
      {props.children}
      {(missing || open === null) && (
        <p className="picture-gone" role="alert">
          The picture you opened is no longer here.
        </p>
      )}
      {file?.picture && (
        <PictureView
          file={file}
          large={file.picture.src}
          {...(pictures.length > 1 && {
            place: `${place + 1} of ${pictures.length}`,
          })}
          {...(previous && { onPrevious: previous })}
          {...(next && { onNext: next })}
          onClose={close}
        />
      )}
    </OpenPicture>
  );
}

/** If the message was sent meanwhile, the picture has another link. */
function focusOpener(opener: { link: Element | null; address: string } | null) {
  if (!opener) return;
  const { link: old, address } = opener;
  setTimeout(() => {
    const link =
      old?.isConnected && old.getAttribute("href") === address
        ? old
        : [...document.querySelectorAll(".w-files a")].find(
            (one) => one.getAttribute("href") === address,
          );
    if (link instanceof HTMLElement) link.focus({ preventScroll: true });
  });
}
