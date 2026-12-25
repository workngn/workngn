import {
  createContext,
  type ReactNode,
  useContext,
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
  const [open, setOpen] = useState<string>();
  const opener = useRef<Element>(null);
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

  /** Back to the picture that was clicked. If its message was sent meanwhile, it's another link. */
  function close() {
    setOpen(undefined);
    const old = opener.current;
    const address = old?.getAttribute("href");
    setTimeout(() => {
      const link = old?.isConnected
        ? old
        : [...document.querySelectorAll(".w-files a")].find(
            (one) => one.getAttribute("href") === address,
          );
      if (link instanceof HTMLElement) link.focus({ preventScroll: true });
    });
  }

  return (
    <OpenPicture
      value={(id) => {
        opener.current = document.activeElement;
        setOpen(id);
      }}
    >
      {props.children}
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
