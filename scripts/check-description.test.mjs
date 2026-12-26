import assert from "node:assert/strict";
import { execFileSync, spawnSync } from "node:child_process";
import { mkdtempSync, readFileSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { test } from "node:test";
import { checkIssue, checkPull, decide, large, parts } from "./check-description.mjs";

const title = "Keep the keyboard's place after Clear filters";
const small = `## What people notice
Tab goes on from the button, not from the top of the page.

## Why
People who use only the keyboard had to start again.

## Tested
A new page test, which failed before.

Closes #12`;
const pull = (body, more = {}) => checkPull({ title, body, ...more });
const about = (answers, ...names) => {
  assert.equal(answers.length, names.length, answers.join("\n"));
  names.forEach((name, i) => assert.ok(answers[i].includes(name), `${answers[i]} doesn't name ${name}`));
};
const template = (name) => readFileSync(new URL(`../.github/${name}`, import.meta.url), "utf8").replace(/^---\n[\s\S]*?\n---\n/, "");

test("a small change passes with a few honest sentences", () => {
  assert.deepEqual(pull(small), []);
  assert.deepEqual(pull(small.replaceAll("\n", "\r\n")), []); // as GitHub's own form sends it
  assert.deepEqual(pull(small.replace("Closes #12", "No issue: it's one wrong word.")), []);
  assert.deepEqual(pull(small.replace("A new page test, which failed before.", "Nothing to run: only a comment changed.")), []);
  assert.deepEqual(pull(small.replaceAll("## ", "### ")), []);
});

test("a text without content doesn't pass", () => {
  const all = ["Why", "What people notice", "Tested"];
  about(pull("Closes #1"), ...all);
  about(pull(""), ...all, "No issue");
  about(pull(`<!-- ${small} -->`), ...all, "No issue");
  about(pull(`<!-- never closed ${small}`), ...all, "No issue");
  about(pull(`\`\`\`\n${small}\n\`\`\``), ...all, "No issue");
  about(pull(small.replace("Tab goes on from the button, not from the top of the page.", `${title}.`)), all[1]);
  about(pull(small.replace("People who use only the keyboard had to start again.", "Tab goes on from the button, not from the top of the page.")), "repeats");
  for (const filler of ["", "TODO", "-", "n/a", "See above.", "All tests pass.", "- [ ]", "yes yes yes yes", "Closes #12", "![Two buttons in a row](a.png)"])
    about(pull(small.replace("A new page test, which failed before.", filler)), "Tested");
  about(pull(small.replace("## Tested", "## Not tested")), "Tested");
  about(pull(small.replace("A new page test, which failed before.", "\n**Not tested:** Safari on an old phone.")), "Tested");
  about(pull(small.replace("Closes #12", "No issue:")), "No issue");
  about(pull(small.replace("Closes #12", "`Closes #12`")), "No issue");
  about(pull(small.replace("Closes #12", "Closes #")), "No issue");
});

test("a large or dangerous change says what could go wrong", () => {
  about(pull(small, { labels: ["core-team-only"] }), "What could go wrong");
  about(pull(small, { lines: large + 1 }), "What could go wrong");
  assert.deepEqual(pull(`${small}\n## What could go wrong\nNothing is stored, so going back is safe.`, { labels: ["core-team-only"], lines: large + 1 }), []);
});

test("a change that people see has a picture, or a reason", () => {
  const files = ["web/src/Tickets.tsx"];
  about(pull(small, { files }), "no picture");
  assert.deepEqual(pull(`${small}\n![Before and after](https://example.com/a.png)`, { files }), []);
  assert.deepEqual(pull(`${small}\nNo picture: only the keyboard's place changes.`, { files }), []);
  assert.deepEqual(pull(small, { files: ["web/src/Tickets.test.tsx", "docs/features.md"] }), []);
});

test("Dependabot's pull requests pass, and nobody else's for free", () => {
  assert.deepEqual(pull("Bumps a library.", { author: "dependabot[bot]" }), []);
  assert.notDeepEqual(pull("Bumps a library.", { author: "dependabot" }), []);
});

const asTask = `**What people can do afterwards:** Nobody undoes the change of somebody else.

**Why:** Saving the color can bring the old name back.

**Done when:**
- [ ] Both changes stay`;
const asProblem = `### What happens
The old name comes back.

### What should happen
Both changes stay.

### How to see it
1. Open a label in two windows.`;

test("an issue that somebody can start with", () => {
  assert.deepEqual(checkIssue({ title, body: asTask }), []);
  assert.deepEqual(checkIssue({ title, body: asProblem, labels: ["bug"] }), []);
  assert.deepEqual(checkIssue({ title, body: asTask, labels: ["bug"] }), []); // a maintainer wrote it as a task
  about(checkIssue({ title, body: "Please repair this." }), "Why", "afterwards", "Done when");
  about(checkIssue({ title, body: "Please repair this.", labels: ["bug"] }), "What happens", "What should happen", "How to see it");
  about(checkIssue({ title, body: asTask.replace("- [ ] Both changes stay", "When both changes stay.") }), "no list");
});

// So the names in the program and in the templates can't drift apart.
test("the templates have our parts, and an unfilled one doesn't pass", () => {
  const name = (key) => parts[key][0];
  about(pull(template("pull_request_template.md")), name("why"), name("notice"), name("tested"), "No issue");
  assert.ok(template("pull_request_template.md").includes(`## ${name("risk")}\n`));
  const wanted = (file, labels, ...keys) => {
    for (const key of keys) assert.ok(template(`ISSUE_TEMPLATE/${file}`).includes(`### ${name(key)}\n`), `${file}: ${name(key)}`);
    about(checkIssue({ title, body: template(`ISSUE_TEMPLATE/${file}`), labels }), ...keys.map(name));
  };
  wanted("task.md", [], "why", "afterwards", "done");
  wanted("bug.md", ["bug"], "happens", "should", "steps");
});

const issue = (body, labels, more = {}) => ({ title, body, state: "open", user: { login: "somebody", type: "User" }, author_association: "NONE", labels: labels.map((name) => ({ name })), ...more });
const owner = { author_association: "OWNER" };

test("ready is taken away from a thin issue, with one comment that changes", () => {
  const first = decide(issue(null, ["ready"], owner), []);
  assert.ok(first.removeReady && first.comment === 0 && first.text.includes("Done when"));
  const ours = { id: 7, user: { login: "github-actions[bot]" }, body: first.text };
  assert.deepEqual(decide(issue(null, ["ready"], owner), [ours]), { removeReady: true, comment: 0, text: "" }); // it says so already
  assert.equal(decide(issue("### Why\nThe old name comes back.", ["ready"], owner), [ours]).comment, 7);
  const good = decide(issue(asTask, ["ready"], owner), [ours]);
  assert.ok(!good.removeReady && good.comment === 7 && good.text.includes("Thank you"));
  // A stranger's comment that looks like ours stays as it is.
  assert.equal(decide(issue(null, ["ready"], owner), [{ ...ours, user: { login: "somebody" } }]).comment, 0);
});

test("nobody is scolded", () => {
  const nothing = { removeReady: false, comment: 0, text: "" };
  assert.deepEqual(decide(issue(null, [], owner), []), nothing); // our own notes, before they are ready
  assert.deepEqual(decide(issue("The list jumps to the top when I press Escape.", ["bug"]), []), nothing);
  assert.deepEqual(decide(issue("検索の結果を保存したいです。毎日同じ言葉を探しています。", ["enhancement"]), []), nothing);
  assert.deepEqual(decide(issue(asTask, ["ready"], owner), []), nothing);
  assert.deepEqual(decide(issue("", ["ready"], { state: "closed" }), []), nothing);
  const asked = decide(issue(template("ISSUE_TEMPLATE/bug.md"), ["bug"]), []);
  assert.ok(!asked.removeReady && asked.text.includes("Thank you for telling us"));
});

test("what a stranger writes is never printed or run", () => {
  const folder = mkdtempSync(join(tmpdir(), "description-"));
  const evil = "::error::hello $(touch gone) `touch gone` ##[add-path]x";
  writeFileSync(join(folder, "pull.json"), JSON.stringify({ title: evil, body: `## Why\n${evil}\n## ${evil}`, labels: [{ name: evil }], user: { login: evil } }));
  writeFileSync(join(folder, "issue.json"), JSON.stringify(issue(evil, ["ready", evil])));
  writeFileSync(join(folder, "comments.json"), JSON.stringify([[{ id: 1, user: null, body: evil }]]));
  const run = (...words) => spawnSync(process.execPath, [new URL("check-description.mjs", import.meta.url).pathname, ...words], { cwd: folder, encoding: "utf8" });
  const pulled = run("pr", "pull.json");
  assert.equal(pulled.status, 1);
  assert.doesNotMatch(pulled.stdout + pulled.stderr, /hello|::|##\[/);
  const decided = run("decide", "issue.json", "comments.json", "--comment", "answer.json");
  assert.equal(decided.stdout, "remove=true\ncomment=new\n");
  assert.doesNotMatch(readFileSync(join(folder, "answer.json"), "utf8"), /hello/);
  assert.equal(run("pr").status, 2);
  assert.equal(execFileSync("ls", [folder], { encoding: "utf8" }).includes("gone"), false);
});

test("a very long text is read quickly", () => {
  const started = Date.now();
  for (const piece of ["<!--", "```", "`a", "**", "# ", "![", "<", "no issue", "closes ", "- [ ", " "]) pull(piece.repeat(65_536 / piece.length));
  assert.ok(Date.now() - started < 3000);
});
