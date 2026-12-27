import type { FolderOnGitHub, SkillContent, SkillFile } from "./skills";

// The same limits as on the server, which checks everything again.
export const mostFiles = 50;
export const fileLimit = 200_000; // bytes
const goodPart = /^[A-Za-z0-9_]([A-Za-z0-9 ._+@()-]*[A-Za-z0-9_+@()-])?$/;

/** A file that the person picked. "path" begins with the name of the folder. */
export type PickedFile = {
  path: string;
  size: number;
  read: () => Promise<ArrayBuffer>;
};
export type LeftOut = { path: string; why: string };
export type SkillFolder = {
  folder: string;
  name: string; // from the header, or the folder's name. It may not be allowed as it is
  content: SkillContent;
  leftOut: LeftOut[];
  /** Names in the header of SKILL.md that we don't use. */
  unused: string[];
};
export type FolderResult =
  { ok: true; found: SkillFolder } | { ok: false; message: string };

const reasons: Record<FolderOnGitHub["leftOut"][number]["why"], string> = {
  hidden: "hidden",
  name: "its name doesn't work on every computer",
  large: "larger than 200 kB",
  not_text: "not text",
  not_plain: "a link, or something else that isn't a plain file",
};

/** Reads a folder that the server got from GitHub, in the same way as one from this computer. */
export async function readGitHub(from: FolderOnGitHub): Promise<FolderResult> {
  const result = await readFolder(
    from.files.map(({ path, text }) => {
      const bytes = new TextEncoder().encode(text);
      return {
        path: `${from.folder}/${path}`,
        size: bytes.length,
        read: async () => bytes.buffer,
      };
    }),
  );
  if (!result.ok) return result;
  const left = from.leftOut.map(({ path, why }) => ({
    path,
    why: reasons[why] ?? "it can't be used",
  }));
  const leftOut = [...left, ...result.found.leftOut];
  return { ok: true, found: { ...result.found, leftOut } };
}

/** Reads a picked folder that holds one skill. It runs nothing and sends nothing. */
export async function readFolder(picked: PickedFile[]): Promise<FolderResult> {
  const leftOut = new Map<string, string>();
  const good: PickedFile[] = [];
  const folder = picked[0]?.path.split("/")[0] ?? "";
  for (const file of picked) {
    const parts = file.path.split("/").slice(1);
    const path = parts.join("/");
    const hidden = parts.findIndex((part) => part.startsWith("."));
    if (hidden >= 0) {
      // One line for a hidden folder, whatever is in it.
      const inside = hidden < parts.length - 1 ? "/" : "";
      leftOut.set(
        parts.slice(0, hidden + 1).join("/") + inside,
        reasons.hidden,
      );
    } else if (!parts.every((part) => goodPart.test(part)) || path.length > 200)
      leftOut.set(path, reasons.name);
    else if (file.size > fileLimit) {
      if (path === "SKILL.md") return no(`SKILL.md is ${reasons.large}.`);
      leftOut.set(path, reasons.large);
    } else good.push({ ...file, path });
  }
  if (!good.some((file) => file.path === "SKILL.md"))
    return no("This folder has no file SKILL.md that can be used at its top.");
  if (good.length - 1 > mostFiles)
    return no(
      `This folder has ${good.length - 1} files besides SKILL.md. A skill can have 50.`,
    );

  const double = clash(good.map((file) => file.path));
  if (double)
    return no(
      `${double[0]} and ${double[1]} have the same name on a Mac or on Windows. Rename one, then choose the folder again.`,
    );

  let main: string | undefined;
  const files: SkillFile[] = [];
  for (const { path, read } of good) {
    let text: string | undefined;
    try {
      text = textOf(await read());
    } catch {
      return no(`${path} can't be read. Choose the folder again.`);
    }
    if (path === "SKILL.md")
      main = text?.replace("\ufeff", "").replaceAll("\r\n", "\n");
    else if (text === undefined) leftOut.set(path, reasons.not_text);
    else files.push({ path, text });
  }
  if (main === undefined) return no("SKILL.md isn't text.");
  files.sort((a, b) => (a.path < b.path ? -1 : 1));
  const { name, description, unused, rest } = readHeader(main);
  return {
    ok: true,
    found: {
      folder,
      name: name || folder,
      content: { description, instructions: rest, files },
      leftOut: [...leftOut].map(([path, why]) => ({ path, why })),
      unused,
    },
  };
}

/** Two paths that differ only in capital letters, also in the name of a folder. */
function clash(paths: string[]): [string, string] | undefined {
  const known = new Map<string, string>();
  for (const path of paths) {
    const parts = path.split("/");
    for (let count = 1; count <= parts.length; count++) {
      const part = parts.slice(0, count).join("/");
      const first = known.get(part.toLowerCase());
      if (first !== undefined && first !== part) return [first, part];
      known.set(part.toLowerCase(), part);
    }
  }
  return undefined;
}

const no = (message: string) => ({ ok: false as const, message });

/** Every sign of the file, also its line ends. Nothing if it isn't text. */
function textOf(bytes: ArrayBuffer): string | undefined {
  try {
    const text = new TextDecoder("utf-8", {
      fatal: true,
      ignoreBOM: true, // so it stays, although the name says the opposite
    }).decode(bytes);
    return text.includes("\0") ? undefined : text;
  } catch {
    return undefined;
  }
}

/** A script is everything that isn't clearly only a text to read. */
export const isScript = ({ path }: SkillFile) => !/\.(md|txt)$/i.test(path);

/**
 * Takes the name and the description out of the lines between "---" at the top. That is all we use.
 * It understands the usual ways to write a text there, and no others: this isn't a reader for YAML.
 */
export function readHeader(text: string) {
  const header = /^---[ \t]*\n([\s\S]*?)\n---[ \t]*(?:\n|$)/.exec(text);
  const fields = new Map<string, string[]>();
  let current: string[] | undefined;
  for (const line of header?.[1]?.split("\n") ?? []) {
    const start = /^([A-Za-z][\w-]*):(.*)$/.exec(line);
    if (start?.[1]) {
      current = [start[2]?.trim() ?? ""];
      fields.set(start[1], current);
    } else if (!line.startsWith("#")) current?.push(line.trim());
  }
  const value = (name: string) => oneLine(fields.get(name) ?? []);
  return {
    name: value("name"),
    description: value("description"),
    unused: [...fields.keys()].filter(
      (name) => name !== "name" && name !== "description",
    ),
    rest: (header ? text.slice(header[0].length) : text).trim(),
  };
}

function oneLine([first = "", ...more]: string[]): string {
  // ">" or "|" says that the text begins on the next line.
  const lines = /^[>|][+-]?$/.test(first) ? more : [first, ...more];
  const text = lines.filter(Boolean).join(" ");
  const quoted = /^(["'])([\s\S]*)\1$/.exec(text);
  if (!quoted) return text.replace(/\s+#.*$/, "");
  const inside = quoted[2] ?? "";
  return quoted[1] === "'"
    ? inside.replaceAll("''", "'")
    : inside.replace(/\\(["\\])/g, "$1");
}
