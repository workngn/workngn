// Chooses the Go tests and the browser tests of a pull request, so that most need a few minutes. main runs all of them after
// the merge, and a release takes only a commit where all were green. It reads two files: the names of the changed files, as
// changed.sh prints them, and the jobs that affected.sh has started for them. It writes lines for GITHUB_OUTPUT.
//   everything=true   nothing is left out. Only then may main believe later that these files were checked.
// In doubt it takes everything: for what is dangerous, for what every page uses, and for each file that nothing below names.
// Try it: git diff --no-renames --name-only origin/main >a; .github/affected.sh <a >b
//         GITHUB_EVENT_NAME=pull_request GITHUB_BASE_REF=main node .github/choose.mjs a b
import {
  appendFileSync,
  existsSync,
  readdirSync,
  readFileSync,
  realpathSync,
} from "node:fs";
import { dirname } from "node:path";

// Whoever changes one of these gets every test. A folder counts with all that is in it.
const dangerous = {
  "internal/accounts": "sign-in",
  "internal/addresses": "which addresses the server may call",
  "internal/agents": "who may use an agent",
  "internal/ai": "keys and money",
  "internal/answers": "who may see what",
  "internal/api": "every page and the runner use it",
  "internal/backup": "losing people's work",
  "internal/channels": "who may see what",
  "internal/computers": "keys of computers",
  "internal/config": "secrets of the server",
  "internal/connected": "keys of other services",
  "internal/database": "changes of the database",
  "internal/events": "everything live uses it",
  "internal/export": "who may see what",
  "internal/files": "who may see what",
  "internal/httpapi": "who may do what",
  "internal/inbox": "who may see what",
  "internal/local": "it ends programs and deletes files",
  "internal/mcp": "what an agent may do",
  "internal/members": "who may do what",
  "internal/messages": "who may see what",
  "internal/prices": "money",
  "internal/projects": "who may see what",
  "internal/runner":
    "closed areas, keys, and it ends programs and deletes files",
  "internal/runs": "who may see what",
  "internal/secrets": "keys",
  "internal/skills": "who may see what",
  "internal/tickets": "who may see what",
  "internal/unread": "who may see what",
  "internal/visible": "who may see what",
  "internal/workspaces": "who may see what, and deleting it all",
  "cmd/runner": "it ends programs and deletes files",
  "cmd/server": "it starts, updates and restores a server",
  "web/e2e/claude": "every test with an agent uses it",
  ".github/actions": "the checks themselves",
  ".github/affected.sh": "the checks themselves",
  ".github/changed.sh": "the checks themselves",
  ".github/choose.mjs": "the checks themselves",
  ".github/release.sh": "what people get",
  ".github/sign-mac.sh": "keys",
  ".github/try-sign-mac.sh": "keys",
  ".github/workflows/check.yml": "the checks themselves",
  ".github/workflows/codeql.yml": "the checks themselves",
  ".github/workflows/release.yml": "what people get",
  "web/src/AIHelpPage.tsx": "keys",
  "web/src/AIKinds.tsx": "keys",
  "web/src/AIPrivate.tsx": "who may see what",
  "web/src/AgentSecrets.tsx": "keys",
  "web/src/ChangeSignIn.tsx": "sign-in",
  "web/src/ConfirmEmail.tsx": "sign-in",
  "web/src/ConnectedToolsPage.tsx": "keys",
  "web/src/DeleteAccount.tsx": "losing people's work",
  "web/src/DeleteWorkspace.tsx": "losing people's work",
  "web/src/JoinPages.tsx": "sign-in",
  "web/src/PasswordPage.tsx": "sign-in",
  "web/src/ResetPages.tsx": "sign-in",
  "web/src/SignInPages.tsx": "sign-in",
  "web/src/SignedIn.tsx": "sign-in",
  "web/src/connectedTools.ts": "keys",
  "web/src/outbox.ts": "losing people's work",
  "web/src/secrets.ts": "keys",
  "web/src/session.ts": "sign-in",
};

// Go code that is none of that. Its own tests run, those of every package that uses it, and the most important ways.
const harmless = [
  "cmd/licenses",
  "deploy",
  "desktop/test/pretend",
  "internal/aitest",
  "internal/buildinfo",
  "internal/compress",
  "internal/connectedtest",
  "internal/dbtest",
  "internal/known",
  "internal/mail",
  "internal/mailtest",
  "internal/models",
  "internal/moving/chat",
  "internal/moving/tables",
  "internal/names",
  "internal/page",
  "internal/places",
  "internal/porttest",
  "internal/readable",
  "scripts/pack",
  "web",
];

// They look at the whole project, and take seconds.
const alwaysPackages = ["cmd/licenses", "deploy"];

// Tests that read a file outside of their own package.
const readers = {
  "web/src/readiness.ts": "internal/runner/programs",
  "web/src/mergeExamples.json": "internal/runner/copies",
  "desktop/src/setup.rs": "internal/runner/programs",
  "docs/settings.md": "internal/config",
  "docs/guides/export.md": "internal/export",
};

// The most important ways through the product, for every change that starts browser tests.
const always = [
  ["arrival", "an empty server starts with an account, and Bo's arrival shows"],
  [
    "arrival",
    "someone with one workspace starts in it, and still gets to Home",
  ],
  ["talk", "Ana invites Bo, and they talk without reloading"],
  ["private", "only the people in a private channel see it"],
  ["tickets", "Bo creates a ticket, and both talk in its thread"],
  [
    "runs",
    "Ana gives a ticket to an agent and sees that it waits, works and has finished",
  ],
  ["inbox", "a mention arrives live, is opened, done and taken back"],
  ["nothing-stays", "Bo signs out, and Ana finds nothing of him"],
  ["keyboard", "Ana does everything with the keyboard"],
];

// What belongs together: files of web/src, without what follows the name, and the browser tests for them. A file can stand in
// several. What isn't here gets every test: the frame around all pages, sign-in, keys, what keeps unsent texts, and the design.
const topics = {
  inbox: {
    files: "inbox inboxOrder inboxWords InboxPage InboxStrip nextQuestion",
    tests: "inbox inbox-walk after-a-holiday questions unread waiting",
  },
  tickets: {
    files: `AddTicket CopyLink DefaultAgent TicketFields TicketFilters TicketLabels TicketMore TicketPages TicketRowEditor
      TicketSuggestions TicketText labelEdits labels suggestions ticketAddress ticketCards ticketEdits ticketFilter ticketHistory
      ticketLinks ticketOrder ticketRows ticketWords tickets`,
    tests: `tickets ticket-changes ticket-links ticket-reload assignee-names cards copy-link drafts labels meanwhile my-work
      project-settings board`,
  },
  projects: {
    files:
      "BoardPage ProjectPages ViewSwitch board projectChanges projectPrefix projects useDragging useKeyboardMoves useMoves useOpenCard",
    tests: "board projects project-settings name-limits my-work touch-targets",
  },
  myWork: {
    files: "MyWorkFilters MyWorkPage",
    tests: "my-work live-refresh tickets",
  },
  runs: {
    files: `RunCalls RunDecision RunLogView RunQuestion RunRequests RunTalk StartQuestion TicketRuns accept beforeWork callWords
      costWords money questions runLog runTime runWords sinceAsked starts useRunConnection workWords`,
    tests:
      "runs questions changes agents otherTools live-refresh agentSteps loading",
  },
  changes: {
    files:
      "ChangedFile ChangesPage ChangesView ReadChanges SendBack changes comments",
    tests: "changes comments runs",
  },
  agents: {
    files: `AgentFolders AgentPage AgentSkills AgentSteps AgentTakeOut AgentText AgentUse AgentUsers AgentWorkspace AgentsPage
      agentText agentTextWarning agentUseWords agents agentsToAsk aiModels toolsOfAgent`,
    tests:
      "agents agentForms agentSteps agentSecrets connectedTools findAgents folders take-out computers",
  },
  computers: {
    files:
      "ComputerReadiness ComputersPage ConnectComputer GetRunner computers readiness runnerFiles runnerName",
    tests: "computers connectInApp folders agentSteps runs",
  },
  answers: {
    files:
      "AgentAnswer ThreadAnswers ThreadSummary answer asking askingAgents summaries summaryWords",
    tests: "answers summary drafts ai threads",
  },
  skills: {
    files:
      "SkillChanges SkillForm SkillImport SkillPage SkillTexts SkillsPage skillDiff skillFolder skillForms skills",
    tests: "skills slow-saves name-limits",
  },
  threads: {
    files:
      "NewReplies Thread ThreadPanel ThreadTicket replies threadTickets threads",
    tests:
      "threads replies thread-tickets write-layout write-large-text low-window still readers",
  },
  messages: {
    files: `FormattedText MessageActions MessageList MessagePerson MessageReactions MessageRow arrived formatting groups reactions
      sentWhen useScrolling`,
    tests:
      "reading replies reactions late-reactions formatting groups message-focus more still readers in-view threads",
  },
  files: { files: "FilesOf LargePicture files", tests: "files" },
  channels: {
    files: `BrowseDirect ChannelLinks ChannelMessages ChannelName ChannelNotify ChannelPages ChannelPeople DirectLinks DirectPages NewChannel NewConversation direct
      directList personList`,
    tests:
      "channel-menu direct direct-list notify private name-limits slow-saves",
  },
  search: {
    files: "QuickSwitcher SearchPage quickSwitch search useOpenOverPage",
    tests: "search quick-switch quick-switch-height loading direct",
  },
  members: {
    files: "InvitePage InvitePeople MembersPage invitations",
    tests: "members honest-invitation live-lists welcome touch-targets",
  },
  lists: {
    files: "CreateHead KeepListRow useListPlace useRowFocus",
    tests: "agents computers skills members new-page my-work",
  },
  notices: {
    files: "NoticesPage teller notices useNotices",
    tests: "notices system-notices desktop-notices notify",
  },
  shortcuts: {
    files: "ShortcutWindow shortcuts",
    tests: "shortcuts keyboard quick-switch account-menu",
  },
  start: {
    files: "AccountMenu ExamplePage MenuHeading firstSteps menuFacts",
    tests: "example welcome account-menu waiting",
  },
};

// Browser tests of what belongs to no single topic. They run with everything, and when they change themselves.
const broad = `ai-private breaking catch-up change-sign-in confirm-email connection-notice delete-account delete-workspace
  field-feedback finish journey last-seen mentions message-length name-only names new-page on-a-train one-look one-program overnight
  pending phone save-feedback setup-link takeover unsent update-recovery version-notice write-box writers`;

const most = 40; // more files than this take as long as everything
const goParts = ["requests and half of the runner", "everything else"];
const words = (text) => text.split(/\s+/).filter(Boolean);
const inside = (file, folder) =>
  file === folder || file.startsWith(`${folder}/`);
const read = (file) => readFileSync(file, "utf8");

// The Go packages, and for each the ones that use it, also only in a test. Written in every system's files, so this finds
// at least what "go list" would. deploy/choose_test.go compares them.
function goPackages() {
  const uses = {};
  for (const top of [
    "cmd",
    "deploy",
    "desktop",
    "internal",
    "scripts",
    "web",
  ]) {
    const walk = (folder) => {
      for (const one of readdirSync(folder, { withFileTypes: true })) {
        const name = `${folder}/${one.name}`;
        if (
          one.isDirectory() &&
          !["node_modules", "testdata", "target", "dist"].includes(one.name)
        )
          walk(name);
        else if (one.name.endsWith(".go")) {
          uses[folder] ??= new Set();
          for (const [, used] of read(name).matchAll(/"workbench\/([\w/-]+)"/g))
            uses[folder].add(used);
        }
      }
    };
    walk(top);
  }
  return uses;
}

function usersOf(packages, uses) {
  const all = new Set(packages);
  for (const one of all)
    for (const user in uses) if (uses[user].has(one)) all.add(user);
  return all;
}

// The browser tests that use a file of web/e2e, also through another one.
function testsWith(file) {
  const names = readdirSync("web/e2e").filter((name) => name.endsWith(".ts"));
  const uses = Object.fromEntries(
    names.map((name) => [
      name,
      new Set(
        [...read(`web/e2e/${name}`).matchAll(/from "\.\/([\w.-]+)"/g)].map(
          (found) => `${found[1]}.ts`,
        ),
      ),
    ]),
  );
  return [...usersOf([file], uses)]
    .filter((name) => name.endsWith(".spec.ts"))
    .map((name) => name.slice(0, -8));
}

// "file:line" for one test. Playwright takes that beside whole files.
function place([file, title]) {
  const lines = read(`web/e2e/${file}.spec.ts`).split("\n");
  const line =
    lines.findIndex((one) => one.startsWith(`test(${JSON.stringify(title)},`)) +
    1;
  if (!line) throw new Error(`${file}.spec.ts has no test "${title}" any more`);
  return `e2e/${file}.spec.ts:${line}`;
}

// What in the lists above no longer fits the project. A pull request that causes one of the first kind is red at once. The
// second kind only makes a choice worse. deploy/choose_test.go looks at the Go packages.
export function gaps() {
  const wrong = Object.keys(dangerous)
    .filter((one) => !existsSync(one))
    .map(
      (one) =>
        `calls ${one} dangerous, and it isn't there any more. If it has a new name, put that in its place`,
    );
  for (const way of always) {
    try {
      place(way);
    } catch (problem) {
      wrong.push(`always runs a test that is gone: ${problem.message}`);
    }
  }
  const files = readdirSync("web/src").map((name) => name.split(".")[0]);
  const specs = readdirSync("web/e2e")
    .filter((name) => name.endsWith(".spec.ts"))
    .map((name) => name.slice(0, -8));
  const known = [
    ...words(broad),
    ...always.map(([file]) => file),
    ...Object.values(topics).flatMap((topic) => words(topic.tests)),
  ];
  const weak = [
    ...Object.values(topics)
      .flatMap((topic) => words(topic.files))
      .filter((one) => !files.includes(one))
      .map((one) => `names web/src/${one}, and it isn't there`),
    ...known
      .filter((one) => !specs.includes(one))
      .map((one) => `names the browser test ${one}, and it isn't there`),
    ...specs
      .filter((one) => !known.includes(one))
      .map((one) => `doesn't say for which files the browser test ${one} runs`),
  ];
  return { wrong, weak: [...new Set(weak)] };
}

// What to run for these files: { why } for everything, or the packages and browser tests.
export function choose(changed) {
  const uses = goPackages();
  const packages = new Set(alwaysPackages);
  const tests = new Set();
  const add = (names) => {
    for (const name of names) tests.add(name);
  };
  for (const file of changed) {
    const all = (why) => ({ why: `${file}: ${why}` });
    if (!/^[\w./ -]+$/.test(file)) return all("an unusual name");
    if (readers[file]) packages.add(readers[file]);

    // Nothing of these reaches a server, a page or a Go test, except what affected.sh starts for them anyway.
    if (
      inside(file, "docs") ||
      /^[A-Z_]+\.md$/.test(file) ||
      file === "LICENSE"
    )
      continue;
    if (
      /^\.github\/(ISSUE_TEMPLATE\/.*|pull_request_template\.md|dependabot\.yml|CODEOWNERS)$/.test(
        file,
      )
    )
      continue;
    const folder = dirname(file);
    if (file.endsWith("_test.go")) {
      if (existsSync(file)) packages.add(folder);
      continue;
    }
    const danger = Object.keys(dangerous).find((one) => inside(file, one));
    if (danger) return all(dangerous[danger]);
    if (
      inside(file, ".github") ||
      inside(file, "deploy") ||
      (inside(file, "desktop") && !file.endsWith(".go"))
    )
      continue; // deploy always runs, and tests these
    if (
      file.endsWith(".go") ||
      inside(file, "internal") ||
      inside(file, "cmd")
    ) {
      const own = harmless
        .filter((one) => inside(file, one))
        .sort((a, b) => b.length - a.length)[0];
      if (!own || !uses[own]) return all("nobody has said what it can break");
      for (const user of usersOf([own], uses)) packages.add(user);
      continue;
    }

    if (
      inside(file, "web/pictures") ||
      /^web\/src\/(.*\.test\.tsx?|mergeExamples\.json)$/.test(file)
    )
      continue; // page tests, which always run whole
    if (/^web\/src\/design\/(look\/.*|README\.md)$/.test(file)) continue; // no part of the product
    if (/^web\/e2e\/[\w-]+\.spec\.ts$/.test(file)) {
      if (existsSync(file)) tests.add(file.slice("web/e2e/".length, -8));
      continue;
    }
    if (/^web\/e2e\/[\w-]+\.ts$/.test(file) && existsSync(file)) {
      add(testsWith(file.slice("web/e2e/".length)));
      continue;
    }
    const name = /^web\/src\/([\w-]+)\.(ts|tsx|css)$/.exec(file)?.[1];
    const fits = Object.values(topics).filter((topic) =>
      words(topic.files).includes(name),
    );
    if (!fits.length)
      return all("every page may use it, or nobody has said what it can break");
    for (const topic of fits)
      add(
        words(topic.tests).filter((one) =>
          existsSync(`web/e2e/${one}.spec.ts`),
        ),
      );
  }
  if (packages.has("internal/runner"))
    return { why: "the runner's own tests need two computers" };
  if (tests.size > most)
    return { why: `${tests.size} files with browser tests fit` };
  const own = always.filter(([file]) => !tests.has(file)).map(place);
  return {
    packages: [...packages].sort(),
    tests: [...own, ...[...tests].sort().map((name) => `e2e/${name}.spec.ts`)],
    files: tests.size,
  };
}

function main() {
  const [changed, jobs] = process.argv
    .slice(2)
    .map((name) => read(name).split("\n").filter(Boolean));
  const go = jobs.includes("go=true");
  const browser = jobs.includes("browser=true");
  if (!jobs.some((line) => line.startsWith("go=")) || !changed.length)
    throw new Error(
      "Without the changed files and their jobs, nobody can choose",
    );
  if (process.env.GITHUB_EVENT_NAME === "pull_request") {
    const { wrong, weak } = gaps();
    for (const one of weak)
      console.error(`::notice::.github/choose.mjs ${one}`);
    for (const one of wrong)
      console.error(`::error::.github/choose.mjs ${one}`);
    if (wrong.length) process.exit(1);
  }
  let chosen;
  // A pull request from main into another branch puts its "All checks" on a commit of main, and a release would believe it.
  if (
    process.env.GITHUB_EVENT_NAME !== "pull_request" ||
    process.env.GITHUB_BASE_REF !== "main"
  )
    chosen = { why: "this is no pull request into main" };
  else if (changed.includes("everything"))
    chosen = { why: "somebody asked for it" };
  else {
    try {
      chosen = choose(changed);
    } catch (problem) {
      chosen = { why: String(problem) };
      console.error(`::warning::${problem}`);
    }
  }
  const some = !chosen.why;
  // The second computer is free if no Go tests run.
  const computers = some ? (chosen.files > 6 && !go ? 2 : 1) : 3;
  const out = {
    everything: !some || (!go && !browser),
    go_parts: JSON.stringify(some ? ["what the change can break"] : goParts),
    go_packages: some ? chosen.packages.map((one) => `./${one}`).join(" ") : "",
    browser_parts: JSON.stringify(
      Array.from(
        { length: computers },
        (_, i) => `${some ? "chosen, " : ""}${i + 1} of ${computers}`,
      ),
    ),
    browser_tests: some ? chosen.tests.join(" ") : "",
  };
  for (const [name, value] of Object.entries(out))
    console.log(`${name}=${value}`);
  const said =
    !go && !browser
      ? "No Go test and no browser test can notice this change."
      : some
        ? `Only some tests run here, and main runs all after the merge. Go: ${go ? out.go_packages : "none"}. Browser: ${browser ? out.browser_tests : "none"}.`
        : `All tests run that affected.sh starts, because of ${chosen.why}.`;
  console.error(said);
  if (process.env.GITHUB_STEP_SUMMARY)
    appendFileSync(process.env.GITHUB_STEP_SUMMARY, `${said}\n`);
}

if (process.argv[2] === "tables") {
  const uses = Object.fromEntries(
    Object.entries(goPackages()).map(([name, used]) => [name, [...used]]),
  );
  console.log(
    JSON.stringify({ dangerous, harmless, always, uses, gaps: gaps() }),
  ); // for deploy/choose_test.go
} else if (
  process.argv[1] &&
  realpathSync(process.argv[1]) === import.meta.filename
)
  main();
