import { useContext } from "react";
import { MessageFiles } from "./design";
import { FilesContext, shown } from "./files";
import { LargePicture, OpenPicture } from "./LargePicture";
import type { SavedFile } from "./messages";

type Props = { files: readonly SavedFile[] };

/** The files of a message, below its text. Only pictures open over the page. */
export function FilesOf({ files }: Props) {
  const folder = useContext(FilesContext);
  const open = useContext(OpenPicture);
  if (files.length === 0) return null;
  // Outside a list of messages, such as the first one of a thread.
  if (!open)
    return (
      <LargePicture groups={[files]}>
        <FilesOf files={files} />
      </LargePicture>
    );
  return (
    <MessageFiles
      files={files.map((one) => shown(one, folder))}
      onOpen={({ id }) => open(id)}
    />
  );
}
