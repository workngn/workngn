import { createContext } from "react";
import type { ChangedFile, PiecesResult } from "./changes";
import type { RunComment } from "./comments";

export type Destination = {
  file: number;
  comment: RunComment;
  previous: boolean;
  origin: HTMLElement;
};

export const ReviewLines = createContext<{
  files: ChangedFile[];
  load: (number: number) => Promise<PiecesResult>;
  go: (target: Destination) => void;
} | null>(null);
