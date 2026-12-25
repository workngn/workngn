// Reads the guides in docs/guides and the notes of the versions in docs/releases. The website and GitHub show them,
// so a mistake stops the check here, with the name of the file. docs/guides/README.md and docs/releases/README.md say
// how to write them.

const groups = ["start", "workspace", "server"];
/** What a guide can ask about the newest version, such as "::: with mac". */
const parts = ["release", "mac", "windows", "linux", "runner"];
const mostChanges = 7;

const problem = (file, message) => new Error(`${file}: ${message}`);

/** Separates the lines between the dashes ("name: text") from the text below them. */
function split(file, text, known, several = []) {
  const lines = text.replaceAll("\r\n", "\n").split("\n");
  const end = lines.indexOf("---", 1);
  if (lines[0] !== "---" || end < 0) throw problem(file, "it must start with lines between two times three dashes (---)");
  const fields = new Map();
  for (const line of lines.slice(1, end)) {
    if (!line.trim()) continue;
    const [, name, value] = /^([a-z]+):(.*)$/.exec(line) ?? [];
    if (!name || !value.trim()) throw problem(file, `"${line}" must look like "name: text"`);
    if (!known.includes(name)) throw problem(file, `"${name}" isn't known. Use: ${known.join(", ")}`);
    if (fields.has(name) && !several.includes(name)) throw problem(file, `"${name}" is there twice`);
    fields.set(name, [...(fields.get(name) ?? []), value.trim()]);
  }
  const body = lines.slice(end + 1).join("\n").trim();
  if (!body) throw problem(file, "it has no text below the dashes");
  const one = (name) => {
    if (!fields.has(name)) throw problem(file, `"${name}" is missing`);
    return fields.get(name)[0];
  };
  return { fields, one, body };
}

/** The text without code, because anything may stand there. The lines keep their numbers. */
const blank = (code) => code.replace(/[^\n]/g, " ");
export const withoutCode = (text) =>
  text.replace(/^( *)(```+|~~~+)[\s\S]*?^ *\2/gm, blank).replace(/(`+)(?!`)[^\n]*?[^`]\1(?!`)/g, blank);

function checkBody(file, body) {
  const words = withoutCode(body);
  if (/^# /m.test(words)) throw problem(file, 'use "##" for headings. The title is already #');
  const html = /<\/?[a-z][^>\n]*>|<!--/i.exec(words);
  if (html && !/^<https:/.test(html[0])) throw problem(file, `HTML isn't allowed: ${html[0]}`);
  for (const [, alt, address] of words.matchAll(/!\[([^\]]*)\]\(([^)]*)\)/g))
    if (!alt.trim()) throw problem(file, `the picture "${address}" needs a description`);
  for (const [, address] of words.matchAll(/(?<!!)\[[^\]]*\]\(([^)]*)\)/g))
    if (!/^(https:\/\/|\/)/.test(address))
      throw problem(file, `the link "${address}" must start with https:// or, for a page of the website, with /`);
}

/** Checks one guide. "names" are the files of all guides. */
export function checkGuide(name, text, names) {
  const file = `docs/guides/${name}`;
  if (!/^[a-z0-9]+(-[a-z0-9]+)*\.md$/.test(name)) throw problem(file, "the name must look like short-name.md");
  const { one, body } = split(file, text, ["title", "summary", "group", "order"]);
  one("title");
  one("summary");
  if (!groups.includes(one("group"))) throw problem(file, `"group" must be one of ${groups.join(", ")}`);
  if (!/^\d+$/.test(one("order"))) throw problem(file, '"order" must be a whole number');

  let open = false;
  for (const line of text.split("\n")) {
    const mark = /^\s*:::(.*)$/.exec(line)?.[1].trim();
    if (mark === undefined) continue;
    const what = /^(?:with|without) (\w+)$/.exec(mark)?.[1];
    if (mark ? !parts.includes(what) : !open)
      throw problem(file, `"${line.trim()}" must look like "::: with release" or end such a part. It can ask for ${parts.join(", ")}`);
    open = mark !== "";
  }
  if (open) throw problem(file, 'a part that starts with ":::" has no end');

  checkBody(file, body);
  for (const [, address] of withoutCode(body).matchAll(/\]\((\/docs[^)]*)\)/g)) {
    const guide = /^\/docs\/([a-z0-9-]+)\/$/.exec(address)?.[1];
    if (address !== "/docs/" && !names.includes(`${guide}.md`))
      throw problem(file, `${address} isn't a guide. A link looks like /docs/chat/`);
  }
}

/** Reads the notes of one version, such as 0.1.0.md. */
export function readRelease(name, text) {
  const file = `docs/releases/${name}`;
  const version = /^(\d+\.\d+\.\d+)\.md$/.exec(name)?.[1];
  if (!version) throw problem(file, "the name must be a version, such as 0.1.0.md");
  const { fields, one, body } = split(file, text, ["date", "summary", "change", "picture"], ["change"]);
  const date = one("date");
  const day = new Date(`${date}T00:00:00Z`);
  // JavaScript turns 30 February into 2 March, so compare.
  if (Number.isNaN(day.getTime()) || day.toISOString().slice(0, 10) !== date)
    throw problem(file, `${date} isn't a real date, such as 2027-03-01`);
  const pair = (line, example) => {
    const both = line.split("|").map((part) => part.trim());
    if (both.length !== 2 || !both[0] || !both[1]) throw problem(file, `"${line}" must look like "${example}"`);
    return both;
  };
  const changes = (fields.get("change") ?? []).map((line) => pair(line, "Title | One sentence."));
  if (changes.length < 1 || changes.length > mostChanges)
    throw problem(file, `it needs 1 to ${mostChanges} lines such as "change: Title | One sentence.", and has ${changes.length}`);
  if (fields.has("picture")) pair(one("picture"), "name | What it shows");
  checkBody(file, body);
  return { version, date, summary: one("summary"), changes, body };
}
