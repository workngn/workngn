#!/usr/bin/env node
// Says what is missing in the text of an issue or a pull request, and how to repair it. GitHub runs it for every
// pull request, and you can run it before you open one:
//
//   node scripts/check-description.mjs pr text.md --title "What people can do now" --base origin/main
//   node scripts/check-description.mjs issue text.md --title "…" --labels bug,team-frontend
//
// It ends with 0 if everything is there, with 1 if something is missing, and with 2 if it can't check.
// It sees whether each part says something. Whether that is true, only a person or a review can see.
//
// The text comes from strangers. So nothing here runs it, puts it into a command, or prints it, because GitHub
// reads some printed lines as orders.
import { execFileSync } from "node:child_process";
import { readFileSync, realpathSync, writeFileSync } from "node:fs";
import { parseArgs } from "node:util";

/** The parts, as the templates in .github name them, with what to write if one is missing. */
export const parts = {
  notice: ["What people notice", "what is different for people, before and now. If nobody notices anything, say so and what is better inside."],
  why: ["Why", "in a sentence or more, what is hard, wrong or missing today, and for whom."],
  tested: ["Tested", "what you ran and saw pass. If nothing could be run, say so and why."],
  risk: ["What could go wrong", "what could break, and how to go back. This change is large or has the label core-team-only."],
  afterwards: ["What people can do afterwards", "what is possible or better when this is done."],
  done: ["Done when", "a list of things that a person can check."],
  happens: ["What happens", "what goes wrong, and what you see."],
  should: ["What should happen", "what you expected instead."],
  steps: ["How to see it", "the steps, from the page you begin on. \"It happened once, and I don't know how\" also helps."],
};
const task = ["why", "afterwards", "done"];
const problem = ["happens", "should", "steps"];
const names = new Map(Object.entries(parts).map(([key, [name]]) => [name.toLowerCase(), key]));
names.set("not tested", "untested"); // a part of its own, which nobody has to write

/** More changed lines than this count as a large change, without tests and files that a program writes. */
export const large = 1000;

const words = new Intl.Segmenter("en", { granularity: "word" }); // it also finds words in Japanese
const wordsIn = (text) =>
  [...words.segment(text)].filter((s) => s.isWordLike).map((s) => s.segment.toLowerCase());

/** Leaves out what GitHub doesn't show. A comment inside code is code. */
const visible = (text) =>
  text
    .slice(0, 100_000)
    .replace(/\r\n?/g, "\n")
    .replace(/(```[\s\S]*?(?:```|$)|`[^`\n]*`)|<!--[\s\S]*?(?:-->|$)/g, (_, code) => code ?? "");

const withoutCode = (text) => text.replace(/```[\s\S]*?(?:```|$)|`[^`\n]*`/g, " ");

/** The text of each part that we know. A part can begin with a heading, or with its name in bold. */
function read(text) {
  const found = {};
  let part = "";
  let level = 7;
  let inCode = false;
  for (const line of visible(text).split("\n")) {
    if (line.trimStart().startsWith("```")) inCode = !inCode;
    const heading = inCode ? null : /^(#{1,6})\s+(.*)$/.exec(line);
    const bold = inCode ? null : /^\*\*([^*]+)\*\*(.*)$/.exec(line);
    const name = (heading?.[2] ?? bold?.[1] ?? "").replace(/[\s#:*?]+$/, "").toLowerCase();
    if (names.has(name)) {
      part = names.get(name);
      level = heading ? heading[1].length : 7;
      found[part] = `${found[part] ?? ""}\n${bold ? bold[2] : ""}`;
    } else if (heading && heading[1].length <= level) part = "";
    else if (part) found[part] += `\n${line}`;
  }
  return found;
}

const empty = new Set(
  [
    "to do", "to be done", "to be decided", "to be added", "to follow", "coming soon", "work in progress", "not applicable",
    "see above", "see below", "see title", "see the title", "see issue", "see the issue", "see the code", "see commits", "see the commits",
    "as above", "same as above", "as described above", "as in the title", "nothing to say", "fill this in", "lorem ipsum dolor",
    "i tested it", "it was tested", "tested it locally", "it works now", "it works fine", "works as expected", "everything works fine",
    "all tests pass", "all tests passed", "the tests pass", "all checks pass", "fixes the bug", "fixed the bug", "fixes the issue",
    "it is better", "it is better now", "because it is better",
  ],
);

/** Whether a part tells a reader something. It never asks for more than three words. */
function says(part, title) {
  const plain = withoutTheTemplate(part ?? "");
  const all = wordsIn(plain);
  if (all.length < 3 || new Set(all).size < 3 || empty.has(all.join(" "))) return false;
  const known = new Set(wordsIn(title));
  return !all.every((word) => known.has(word)); // the title once more
}

const withoutTheTemplate = (part) =>
  part
    .replace(/^\s*(?:[-*+]|\d+[.)])?\s*(?:\[[ xX]\])?\s*/gm, "")
    .replace(/^\*\*(?:Before|Now):?\*\*:?/gm, "")
    .replace(/!\[[^\]]*\]\([^)]*\)/g, " ") // a picture says nothing to who can't see it
    .replace(/<[^<>]*>/g, " ")
    .replace(/https?:\/\/\S+/g, " ")
    .replace(/^.*\b(?:close[sd]?|fix(?:e[sd])?|resolve[sd]?|part of):? +#\d+.*$/gim, " ");

const same = (one, other) => one !== undefined && wordsIn(one).join(" ") === wordsIn(other ?? "").join(" ");

/** What is missing of these parts, in plain sentences. */
function missing(wanted, found, title) {
  const answers = [];
  wanted.forEach((key, i) => {
    const [name, how] = parts[key];
    if (found[key] === undefined) answers.push(`The part "${name}" is missing. Write ${how}`);
    else if (!says(found[key], title)) answers.push(`The part "${name}" says nothing yet, or only what the title says. Write ${how}`);
    else if (wanted.slice(0, i).some((before) => same(found[key], found[before])))
      answers.push(`The part "${name}" repeats another part. Write ${how}`);
  });
  return answers;
}

/** The rest of a line such as "No issue: it's one wrong word." */
const reason = (text, what) =>
  new RegExp(`^[ \\t>*_-]*no ${what}[*_]*:[*_]*(.*)$`, "im").exec(text)?.[1];

/**
 * What a pull request misses.
 * @param {{ title: string, body: string, labels?: string[], author?: string, files?: string[], lines?: number }} pull
 */
export function checkPull({ title, body, labels = [], author = "", files = [], lines = 0 }) {
  if (author === "dependabot[bot]") return []; // GitHub gives this name to nobody else
  const wanted = ["why", "notice", "tested"];
  if (labels.includes("core-team-only") || lines > large) wanted.push("risk");
  const answers = missing(wanted, read(body), title);
  const text = withoutCode(visible(body));
  const issue =
    /\b(?:close[sd]?|fix(?:e[sd])?|resolve[sd]?|part of):? +(?:(?:workngn\/workngn)?#|https:\/\/github\.com\/workngn\/workngn\/issues\/)[1-9]\d*/i;
  if (!issue.test(text) && !says(reason(text, "issue"), title))
    answers.push('No issue is named. Write "Closes #" and its number, "Part of #" if more is to come, or a line "No issue:" with the reason.');
  const seen = files.some((file) => /^(?:web\/src|website)\//.test(file) && !/\.(?:test|spec)\.|(?:^|\/)(?:package\.json|pnpm-lock\.yaml|tsconfig[^/]*)$/.test(file));
  const picture = /!\[[^\]]*\]\([^)\s]+[^)]*\)|<(?:img|video)\s|^https:\/\/github\.com\/user-attachments\/\S+$/im;
  if (seen && !picture.test(text) && !says(reason(text, "picture"), title))
    answers.push('This changes files of the page or the website, but there is no picture. Add one, or a line "No picture:" with the reason.');
  return answers;
}

/**
 * What an issue misses before somebody can start.
 * @param {{ title: string, body: string, labels?: string[] }} issue
 */
export function checkIssue({ title, body, labels = [] }) {
  const found = read(body);
  const asTask = missing(task, found, title);
  if (found.done !== undefined && !asTask.some((one) => one.includes(`"${parts.done[0]}"`))) {
    const points = found.done.split("\n").filter((line) => /^\s*(?:[-*+]|\d+[.)])\s/.test(line));
    if (!points.some((point) => says(point, title))) asTask.push(`The part "${parts.done[0]}" has no list. Write ${parts.done[1]}`);
  }
  const asProblem = missing(problem, found, title);
  if (!asTask.length || !asProblem.length) return [];
  return labels.includes("bug") || found.happens !== undefined ? asProblem : asTask;
}

const mark = "<!-- check-description -->"; // finds our own comment again
const list = (answers) => answers.map((one) => `- ${one}`).join("\n");

/**
 * What the workflow does with an issue. GitHub can't refuse one, so the label "ready" is the gate.
 * @param {any} issue as GitHub's API gives it
 * @param {any[]} comments
 * @returns {{ removeReady: boolean, comment: number, text: string }} no text means no comment, and 0 a new one
 */
export function decide(issue, comments) {
  const labels = issue.labels.map((label) => label.name);
  const body = issue.body ?? "";
  const ours = comments.find((one) => one.user?.login === "github-actions[bot]" && one.body?.startsWith(mark));
  const nothing = { removeReady: false, comment: 0, text: "" };
  if (issue.pull_request || issue.state !== "open" || issue.user?.type === "Bot") return nothing;
  const answer = (removeReady, text) =>
    ours?.body === `${mark}\n${text}` ? { ...nothing, removeReady } : { removeReady, comment: ours?.id ?? 0, text: `${mark}\n${text}` };

  const answers = checkIssue({ title: issue.title, body, labels });
  if (labels.includes("ready") && answers.length)
    return answer(true, `I took the label \`ready\` away, because somebody who starts now would have to guess:\n\n${list(answers)}\n\nChange the text of the issue, and then add \`ready\` again.`);
  if (!answers.length) return ours ? answer(false, "Thank you, everything is there now.") : nothing;

  const inside = ["OWNER", "MEMBER", "COLLABORATOR"].includes(issue.author_association);
  if (inside || labels.includes("ready")) return nothing;
  // Somebody from outside. Any real text is welcome, in whatever form.
  const found = read(body);
  const isProblem = labels.includes("bug");
  const free = withoutTheTemplate(visible(body).replace(/^#{1,6}\s.*$/gm, ""));
  const enough = isProblem && found.happens !== undefined ? says(found.happens, issue.title) && says(found.steps, issue.title) : says(free, issue.title);
  if (enough) return ours ? answer(false, "Thank you, that helps.") : nothing;
  return answer(
    false,
    isProblem
      ? "Thank you for telling us. Two things would help us to find it:\n\n- What happens, and what did you expect?\n- How can we see it too? The steps, if you know them, and whether it was the browser or the desktop app.\n\nYou can add them to your text above. A few words are enough."
      : "Thank you for writing. What would you like to do with Workngn, and how do you do it today? A few words are enough, and you can add them to your text above.",
  );
}

/** The names and the number of changed lines between two states of the project. */
function changes(base, head) {
  const out = execFileSync("git", ["diff", "--no-renames", "--numstat", "-z", "--end-of-options", `${base}...${head}`], { encoding: "utf8", maxBuffer: 1 << 28 });
  const all = out.split("\0").filter(Boolean).map((line) => line.split("\t"));
  const written = /(?:^|\/)(?:pnpm-lock\.yaml|go\.sum|Cargo\.lock|openapi\.gen\.go|schema\.ts)$|_test\.go$|\.(?:test|spec)\.\w+$|^web\/e2e\/|\/testdata\//;
  return {
    files: all.map(([, , file]) => file),
    lines: all.filter(([, , file]) => !written.test(file)).reduce((sum, [more, less]) => sum + (Number(more) || 0) + (Number(less) || 0), 0),
  };
}

function main() {
  const { values, positionals } = parseArgs({
    allowPositionals: true,
    options: { title: { type: "string" }, labels: { type: "string" }, base: { type: "string" }, head: { type: "string", default: "HEAD" }, comment: { type: "string" } },
  });
  const [kind, file, second] = positionals;
  const usage = 'Usage: check-description.mjs pr|issue <text.md> --title "…" [--labels a,b] [--base origin/main] [--head HEAD]';
  if (!file || !["pr", "issue", "decide"].includes(kind)) throw new Error(usage);
  const json = (path) => JSON.parse(readFileSync(path, "utf8"));
  if (kind === "decide") {
    // For the workflow: two files from GitHub's API. The answer has only words of ours and a number.
    const { removeReady, comment, text } = decide(json(file), json(second).flat());
    writeFileSync(values.comment, JSON.stringify({ body: text }));
    console.log(`remove=${removeReady}\ncomment=${text ? comment || "new" : "none"}`);
    return;
  }
  let about;
  if (file.endsWith(".json")) {
    const { title, body, labels, user } = json(file);
    about = { title, body: body ?? "", labels: labels.map((label) => label.name), author: user.login };
  } else {
    if (values.title === undefined) throw new Error(usage);
    about = { title: values.title, body: readFileSync(file, "utf8"), labels: values.labels?.split(",") };
  }
  const answers = kind === "issue" ? checkIssue(about) : checkPull({ ...about, ...(values.base && changes(values.base, values.head)) });
  if (!answers.length) return console.log("The text has everything that it needs.");
  console.log(`The text isn't finished:\n\n${list(answers)}\n\ndocs/how-we-work.md says what belongs into an issue and a pull request.`);
  process.exitCode = 1;
}

if (process.argv[1] && realpathSync(process.argv[1]) === import.meta.filename)
  try {
    main();
  } catch (e) {
    console.error(e.message);
    process.exitCode = 2;
  }
