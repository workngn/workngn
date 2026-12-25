import { createContext } from "react";
import { connect, sendFile } from "./api/client";
import { fileKind, type ShownFile } from "./design";
import { isFile, type SavedFile } from "./messages";
import { failure, isProblem, limit } from "./replies";
import type { FileApi } from "./uploads";

/** Where a workspace's files are. The page that shows messages gives it to them. */
export const FilesContext = createContext("");
export const filesAt = (workspaceId: string) =>
  `/api/v1/workspaces/${workspaceId}/files`;

/** What a message needs to show a file. */
export function shown(file: SavedFile, folder: string): ShownFile {
  const { id, name, size, type, width, height } = file;
  const href = `${folder}/${id}`;
  const picture = fileKind(type) === "picture" && width && height;
  return {
    id,
    name,
    size,
    type,
    href,
    ...(picture && { picture: { src: href, width, height } }),
  };
}

/** Everything the page can ask about files. Nothing here throws. */
export function createFileApi(
  baseUrl: string,
  workspaceId: string,
  accountId: string,
  onSignedOut: () => void,
): FileApi {
  const client = connect(baseUrl, accountId, onSignedOut, fetch);
  return {
    upload(file, onProgress) {
      const { answer, stop } = sendFile(
        baseUrl + filesAt(workspaceId),
        accountId,
        onSignedOut,
        file,
        onProgress,
      );
      return {
        answer: answer.then((reply) =>
          reply?.status === 201 && isFile(reply.body)
            ? { ok: true, file: reply.body }
            : {
                ...failure(reply?.body),
                ...(!isProblem(reply?.body) && { unreachable: true }),
              },
        ),
        stop,
      };
    },
    async remove(fileId) {
      try {
        await client.DELETE("/api/v1/workspaces/{workspaceId}/files/{fileId}", {
          params: { path: { workspaceId, fileId } },
          ...limit(),
        });
      } catch {
        // The server deletes it by itself after a day.
      }
    },
    async isThere() {
      try {
        const { response } = await client.GET("/api/v1/health", limit());
        return response.ok;
      } catch {
        return false;
      }
    },
  };
}
