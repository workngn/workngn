/** Reads the guides and the releases. A mistake in a file stops the build with its name. */

export type Release = {
  version: string; // 0.1.0
  date: string; // 2027-06-01
  summary: string; // one sentence
  changes: { title: string; text: string }[]; // the key changes, the most important first
  picture?: { name: string; alt: string };
  downloads: { name: string; address: string }[];
  body: string; // the longer text on its own page
};

/** More than this, and nobody sees what matters. */
const mostChanges = 7;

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
  const read = reader(file, fields, [
    "date",
    "summary",
    "change",
    "picture",
    "download",
  ]);
  const date = read.one("date");
  checkDate(file, date);
  /** The two parts of a line such as "macOS | https://…". */
  const pair = (line: string, example: string) => {
    const [first, second, ...more] = line.split("|").map((one) => one.trim());
    if (!first || !second || more.length > 0)
      throw problem(file, `"${line}" must look like "${example}"`);
    return [first, second] as const;
  };

  const changes = (fields.get("change") ?? []).map((line) => {
    const [title, text] = pair(line, "Title | One sentence.");
    return { title, text };
  });
  if (changes.length === 0 || changes.length > mostChanges)
    throw problem(
      file,
      `it needs 1 to ${mostChanges} key changes, each in a line such as "change: Title | One sentence.", and has ${changes.length}`,
    );
  const line = read.optional("picture");
  const picture =
    line === undefined ? undefined : pair(line, "name | What it shows");
  const downloads = (fields.get("download") ?? []).map((line) => {
    const [name, address] = pair(line, "macOS | https://…");
    if (!address.startsWith("https://"))
      throw problem(file, `"${line}" must look like "macOS | https://…"`);
    return { name, address };
  });
  return {
    version,
    date,
    summary: read.one("summary"),
    changes,
    ...(picture && { picture: { name: picture[0], alt: picture[1] } }),
    downloads,
    body,
  };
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
  const several = ["change", "download"];
  for (const [name, values] of fields) {
    if (!known.includes(name))
      throw problem(file, `"${name}" isn't known. Use: ${known.join(", ")}`);
    if (values.length > 1 && !several.includes(name))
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
