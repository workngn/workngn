import type { Work } from "./tickets";

export type WorkWords = {
  line: string; // what happened, in one short line
  careful: string[]; // what could harm the person who uses the work
  notes: string[]; // what else to know before using it
};

const secretsLost =
  "The agent had secrets, and the program on that computer ended before it saved the work. It doesn't know the secrets any more, so it can't check the files for them. The computer's owner can look through the folder and take what is needed.";

/** Says what an agent's work is, and what to know before using it. Branch and folder are shown as facts. */
export function workWords(work: Work): WorkWords {
  if (!work.saved && work.onlyInFolder)
    return {
      line: "Its work is only in the folder on that computer, and won't be on a branch.",
      careful: [],
      notes: [secretsLost],
    };
  if (!work.saved)
    return {
      line: "Its work isn't saved on a branch yet.",
      careful: [],
      notes: [
        "It is still in the folder on that computer. The program there says why, and tries again when it starts.",
      ],
    };
  const careful: string[] = [];
  const notes: string[] = [];
  if (work.hooks.length > 0)
    careful.push(
      `Git starts files by itself when someone uses it in this folder, and these were changed: ${work.hooks.join(", ")}. Read them first.`,
    );
  if (work.unclear.length > 0)
    careful.push(
      `Git's settings in this folder start something that we can't check: ${work.unclear.join(", ")}. The agent may have changed it.`,
    );
  if (work.files > 0)
    notes.push(
      "Read the changes before you run them, because running them gives them your rights. The code can then open everything that you can, also your messages.",
    );
  notes.push(...notOnBranch(work));
  notes.push(
    "The agent's temporary files lie beside the folder. They will be deleted together with it, without a check.",
  );
  return {
    line:
      work.files === 0
        ? work.secret?.length
          ? "Nothing new is on the branch."
          : "It changed no files."
        : `Changed ${count(work.files, "file")}. Nothing is merged yet.`,
    careful,
    notes,
  };
}

/** What the agent changed that can't be found on the branch, so nobody sees it there. */
export function notOnBranch(work: Work): string[] {
  const notes: string[] = [];
  if (work.hidden > 0)
    notes.push(
      `${count(work.hidden, "new file")} can't be on the branch, because the agent's own ignore rules hide them. They are only in the folder.`,
    );
  if (work.leftOut.length > 0)
    notes.push(
      `Not on the branch, because they may be private or lie too deep: ${work.leftOut.join(", ")}.`,
    );
  if (work.secret?.length)
    notes.push(
      `Not on the branch, because they hold a key of the computer's owner or a secret of the agent: ${work.secret.join(", ")}. They are only in the folder there. Take the key out before you use them.`,
    );
  return notes;
}

const count = (number: number, what: string) =>
  `${number} ${what}${number === 1 ? "" : "s"}`;
