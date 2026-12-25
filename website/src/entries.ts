/** Reads changelog entries and releases. A mistake in a file stops the build with its name. */

export const labels = ["New", "Improved", "Fixed"] as const;
export type Label = (typeof labels)[number];

export type Entry = {
  date: string; // 2027-03-01
  slug: string; // the end of its address: /changelog/slug/
  title: string;
  labels: Label[];
  summary: string;
  notes?: string; // what the notes of a version say instead of the summary, or "none"
  order: number; // decides between entries of the same day
  body: string;
};

export type Release = {
  version: string; // 0.1.0
  date: string;
  summary: string;
  downloads: { name: string; address: string }[];
  body: string;
};

export function readEntry(file: string, text: string): Entry {
  const [, date, slug] =
    /^(\d{4}-\d{2}-\d{2})-([a-z0-9]+(?:-[a-z0-9]+)*)\.md$/.exec(file) ?? [];
  if (!date || !slug)
    throw problem(file, "the name must look like 2027-03-01-short-name.md");
  checkDate(file, date);

  const { fields, body } = split(file, text);
  const read = reader(file, fields, [
    "title",
    "labels",
    "summary",
    "notes",
    "order",
  ]);
  const order = read.optional("order") ?? "0";
  if (!/^\d+$/.test(order))
    throw problem(file, '"order" must be a whole number');
  return {
    date,
    slug,
    title: read.one("title"),
    labels: read.one("labels").split(",").map(toLabel(file)),
    summary: read.one("summary"),
    notes: read.optional("notes"),
    order: Number(order),
    body,
  };
}

export const docGroups = {
  start: "Start here",
  workspace: "For people in a workspace",
  server: "For whoever runs the server",
} as const;
export type DocGroup = keyof typeof docGroups;

/** One page of the guides. Its file's name is its address: docs/chat.md is /docs/chat/. */
export type Doc = {
  slug: string;
  title: string;
  summary: string;
  group: DocGroup;
  order: number;
  body: string;
};

export function readDoc(file: string, text: string): Doc {
  const slug = /^([a-z0-9]+(?:-[a-z0-9]+)*)\.md$/.exec(file)?.[1];
  if (!slug) throw problem(file, "the name must look like short-name.md");

  const { fields, body } = split(file, text);
  const read = reader(file, fields, ["title", "summary", "group", "order"]);
  const group = read.one("group");
  if (!(group in docGroups))
    throw problem(
      file,
      `"${group}" isn't a group. Use ${Object.keys(docGroups).join(", ")}`,
    );
  const order = read.one("order");
  if (!/^\d+$/.test(order))
    throw problem(file, '"order" must be a whole number');
  return {
    slug,
    title: read.one("title"),
    summary: read.one("summary"),
    group: group as DocGroup,
    order: Number(order),
    body,
  };
}

export function readRelease(file: string, text: string): Release {
  const version = /^(\d+\.\d+\.\d+)\.md$/.exec(file)?.[1];
  if (!version)
    throw problem(file, "the name must be a version, such as 0.1.0.md");

  const { fields, body } = split(file, text);
  const read = reader(file, fields, ["date", "summary", "download"]);
  const date = read.one("date");
  checkDate(file, date);
  const downloads = (fields.get("download") ?? []).map((line) => {
    const [name, address] = line.split("|").map((part) => part.trim());
    if (!name || !address?.startsWith("https://"))
      throw problem(file, `"${line}" must look like "macOS | https://…"`);
    return { name, address };
  });
  return { version, date, summary: read.one("summary"), downloads, body };
}

/** Newest first. Two entries of one day need numbers, and every address is used once. */
export function inOrder(entries: Entry[]): Entry[] {
  const sorted = entries.toSorted(
    (a, b) => b.date.localeCompare(a.date) || b.order - a.order,
  );
  sorted.forEach((entry, i) => {
    const next = sorted[i + 1];
    if (next?.date === entry.date && next.order === entry.order)
      throw new Error(
        `"${entry.slug}" and "${next.slug}" have the same date. Give each its own "order", such as order: 2`,
      );
    if (sorted.findIndex((one) => one.slug === entry.slug) !== i)
      throw new Error(
        `Two changelog entries have the address "${entry.slug}". Rename one of the files`,
      );
  });
  return sorted;
}

/** Newest version first: 0.10.0 is newer than 0.9.0. */
export const byVersion = (releases: Release[]) =>
  releases.toSorted((a, b) =>
    b.version.localeCompare(a.version, "en", { numeric: true }),
  );

export const problem = (file: string, message: string) =>
  new Error(`${file}: ${message}`);

function checkDate(file: string, date: string) {
  const day = new Date(`${date}T00:00:00Z`);
  // JavaScript turns 30 February into 2 March, so compare.
  if (Number.isNaN(day.getTime()) || !day.toISOString().startsWith(date))
    throw problem(file, `${date} isn't a real date, such as 2027-03-01`);
}

const toLabel = (file: string) => (text: string) => {
  const label = labels.find((one) => one === text.trim());
  if (!label)
    throw problem(
      file,
      `"${text.trim()}" isn't a label. Use New, Improved or Fixed`,
    );
  return label;
};

/** Separates the lines between the dashes ("name: text") from the text below them. */
function split(file: string, text: string) {
  const lines = text.replaceAll("\r\n", "\n").split("\n");
  if (lines[0] !== "---")
    throw problem(file, "it must start with a line of three dashes (---)");
  const end = lines.indexOf("---", 1);
  if (end < 0) throw problem(file, "it has no second line of three dashes");

  const fields = new Map<string, string[]>();
  for (const line of lines.slice(1, end)) {
    if (!line.trim()) continue;
    const [, name, value] = /^([a-z]+):(.*)$/.exec(line) ?? [];
    if (!name || value === undefined)
      throw problem(file, `"${line}" must look like "name: text"`);
    fields.set(name, [...(fields.get(name) ?? []), value.trim()]);
  }
  const body = lines
    .slice(end + 1)
    .join("\n")
    .trim();
  if (!body) throw problem(file, "it has no text below the dashes");
  return { fields, body };
}

function reader(file: string, fields: Map<string, string[]>, known: string[]) {
  for (const [name, values] of fields) {
    if (!known.includes(name))
      throw problem(file, `"${name}" isn't known. Use: ${known.join(", ")}`);
    if (values.length > 1 && name !== "download")
      throw problem(file, `"${name}" is there twice`);
  }
  const optional = (name: string) => fields.get(name)?.[0];
  function one(name: string) {
    const value = optional(name);
    if (value === undefined) throw problem(file, `"${name}" is missing`);
    if (!value) throw problem(file, `"${name}" is empty`);
    return value;
  }
  return { one, optional };
}
