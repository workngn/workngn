import { readdirSync, readFileSync } from "node:fs";
import { expect, test } from "vitest";

const read = (file: string) => readFileSync(`../${file}`, "utf8");

type Places = Record<string, string>;
const words = "zero one two three four five six seven eight nine ten".split(
  " ",
);

// # stands for the number, as digits or as a word. The sentence around it may change a little: then the number
// with the word behind it, and half of the other longer words, must still stand together in one.
function says(text: string, sentence: string, value: number): boolean {
  const ways = [value.toLocaleString("en-US"), String(value), words[value]];
  if (value === 1) ways.push("an?");
  if (value === 0.5) ways.push("half");
  const number = `(?<![\\w.,])(?:${ways.filter(Boolean).join("|")})(?!\\w|[.,]\\d)`;
  const find = (part: string) =>
    new RegExp(
      part.replace(/[.*+?^${}()|[\]\\]/g, "\\$&").replace("#", () => number),
      "i",
    );
  if (find(sentence).test(text)) return true;
  const core = sentence.match(/[^\s#]*#[^\s\w]*(?: \w+)?/)?.[0] ?? sentence;
  const others = sentence.replace(core, " ").match(/[a-z]{4,}/gi) ?? [];
  return text.split(/\n|(?<=[.!?]) /).some((line) => {
    const here = others.filter((word) => find(word).test(line));
    return (
      here.length > 0 &&
      here.length * 2 >= others.length &&
      find(core).test(line)
    );
  });
}

test("guide limits match the code and the words on the page", () => {
  const guides = new Map<string, string>();
  const files = readdirSync("../docs/guides", {
    recursive: true,
    encoding: "utf8",
  });
  for (const file of files) {
    if (file.endsWith(".md")) {
      guides.set(file.slice(0, -3), read(`docs/guides/${file}`));
    }
  }

  // Reads a number from the code and looks for it in the guides, and on pages in web/src.
  function check(
    file: string,
    pattern: RegExp,
    places: Places,
    pages: Places = {},
    convert = (s: string) => Number(s.replaceAll("_", "")),
  ) {
    const source =
      /^(web|desktop|cmd)\//.test(file) || file === "compose.yaml"
        ? file
        : `internal/${file}`;
    const code = read(source);
    const match = code.match(pattern);
    if (!match?.[1]) {
      throw new Error(`${source} has no ${pattern} any more. Correct this row`);
    }
    const line = code.slice(0, match.index).split("\n").length;
    const from = `${source}:${line}`;
    const value = convert(match[1]);
    for (const [name, sentence] of Object.entries(places)) {
      expect(
        says(guides.get(name) ?? "", sentence, value),
        `${name}.md needs “${sentence}” with ${value} from ${from}`,
      ).toBe(true);
    }
    for (const [name, sentence] of Object.entries(pages)) {
      expect(
        says(read(`web/src/${name}`), sentence, value),
        `web/src/${name} needs “${sentence}” with ${value} from ${from}`,
      ).toBe(true);
    }
  }

  const filesGo = "files/files.go";
  check(
    filesGo,
    /SizeLimit\s+= (\d+) << 20\b/,
    {
      chat: "A file may be up to # MB",
      settings: "allows uploads of at least # MB",
    },
    {
      "api/client.ts": "allow uploads of up to # MB",
      "design/files.tsx": "biggestFile = # * 1024 * 1024;",
    },
  );
  check(
    filesGo,
    /MessageLimit = (\d+)/,
    { chat: "a message can have up to # files" },
    { "design/files.tsx": "mostFiles = #;" },
  );
  check(filesGo, /UnsentLimit\s+= (\d+)/, {
    chat: "Up to # unsent files can wait",
  });
  check(
    "web/src/outbox.ts",
    /tooOld = (\d+) \* 60 \* 60 \* 1000;/,
    { chat: "waits more than # hours" },
    { "outbox.ts": "written more than # hours ago" },
  );
  // The group includes the person starting it.
  check(
    "channels/direct.go",
    /maxGroup = (\d+)/,
    { chat: "pick up to # people" },
    { "direct.ts": "mostPeople = #;" },
    (n) => Number(n) - 1,
  );

  check(
    "workspaces/invitations.go",
    /invitationLength = (\d+) \* 24 \* time\.Hour/,
    {
      "first-day": "A link works for up to # days",
      "first-steps": "A link works for up to # days",
      workspace: "A link works for up to # days",
    },
    {
      "InvitePage.tsx": "for # days.",
      "confirmationWords.ts": "A link works for up to # days",
    },
  );
  check(
    "workspaces/invitations.go",
    /RuneCountInString\(welcome\) > (\d+)/,
    { workspace: "write up to # characters" },
    { "InvitePeople.tsx": "limitInput(currentTarget, #)" },
  );
  const restore = "workspaces/delete.go";
  check(
    restore,
    /restoreDays = (\d+)/,
    {
      "first-steps": "without the # days to bring it back",
      workspace: "For # days, any owner",
    },
    { "DeleteWorkspace.tsx": "For # days," },
  );
  check(restore, /restoreDays = (\d+)/, {
    workspace: "After # days, the workspace",
  });
  check(
    "inbox/inbox.go",
    /done_at < now\(\) - interval '(\d+) days'/,
    { inbox: "a done item back, for # days" },
    { "InboxPage.tsx": "stays here for # days" },
  );
  const projects = "projects/projects.go";
  check(
    projects,
    /allowedPrefix = .*\{(\d+),/,
    {
      tickets: "Use # to",
      "first-day": "your own # to",
    },
    { "ProjectPages.tsx": "Use # to" },
  );
  check(
    projects,
    /allowedPrefix = .*\{\d+,(\d+)\}/,
    {
      tickets: "# letters from A to Z",
      "first-day": "# letters from A to Z",
    },
    { "ProjectPages.tsx": "# letters from A to Z." },
  );

  const accounts = "accounts/accounts.go";
  check(
    accounts,
    /minPassword = (\d+)/,
    {
      "first-day": "at least # characters",
      "first-steps": "at least # characters",
      "own-computer": "at least # characters",
      security: "at least # characters",
    },
    { "SignInPages.tsx": "At least # characters." },
  );
  check(
    accounts,
    /maxPassword = (\d+)/,
    { security: "at most # bytes" },
    { "SignInPages.tsx": "The limit is # bytes." },
  );
  check(
    "names/names.go",
    /CleanLine\(name, (\d+)\)/,
    { "own-computer": "name of up to # characters" },
    { "SignInPages.tsx": "maxLength={#}" },
  );
  check(accounts, /SessionLength = (\d+) \* 24 \* time\.Hour/, {
    "own-computer": "after # days without use",
    "mac-app": "After # days without use",
    security: "about # days after your last use",
  });
  // The SQL keeps the last n + 1 old names (inclusive slice) and the
  // name that just changed, for n + 2 in all.
  check(
    accounts,
    /cardinality\(array_remove\(former_names, name\)\) - (\d+), 1/,
    { security: "up to # former names" },
    {},
    (n) => Number(n) + 2,
  );
  check(
    "accounts/resets.go",
    /now\(\) \+ interval '(\d+) hour'/,
    {
      commands: "expires after # hour",
      "first-steps": "newest link works, once, for # hour",
      security: "use it once, within # hour",
    },
    { "ResetPages.tsx": "for # hour." },
  );
  check(
    "accounts/confirm.go",
    /now\(\) \+ interval '(\d+) hour'/,
    {
      security: "link works once, for # hour",
      "first-steps": "Open it within # hour",
    },
    { "WaitingEmail.tsx": "Open it within # hour" },
  );
  const attempts = "accounts/attempts.go";
  check(attempts, /freeForAddress = (\d+)/, {
    settings: "after # failed sign-ins",
  });
  check(attempts, /freeForEmail\s+= (\d+)/, {
    security: "After # messages from one account",
  });
  check(attempts, /freeForEmail\s+= (\d+)/, {
    security: "after # tries",
  });
  check(attempts, /ip\.Prefix\((\d+)\)/, { security: "a /# for IPv6" });
  check(
    attempts,
    /last_attempt < clock_timestamp\(\) - interval '(\d+) hour'/,
    { security: "# hour without tries" },
  );

  const find = "web/src/design/find.tsx";
  check(find, /rowsToSearch = (\d+)/, {
    agents: "# or more agents",
    chat: "# or more channels",
    "first-steps": "# or more items",
    keyboard: "# or more labels",
    tickets: "# or more labels",
    workspace: "# or more people,",
  });
  check(find, /rowsToSearch = (\d+)/, {
    agents: "# or more skills",
    workspace: "# or more people in a channel",
  });
  check(find, /rowsToSearch = (\d+)/, {
    agents: "From # on, you can also search",
  });
  check("web/src/ChangesView.tsx", /files\.length >= (\d+) &&/, {
    agents: "From # files on",
  });
  check("web/src/lastSeen.ts", /const limit = (\d+);/, {
    agents: "last # places",
  });
  check("computers/pairings.go", /CodeLength = (\d+) \* time\.Minute/, {
    agents: "code that works for # minutes",
    security: "works once for # minutes",
  });
  check("runner/context.go", /mostProjectText = ([\d_]+)/, {
    agents: "at most # characters",
  });
  // Each poll compares elapsed time with "alone". The waits do not add
  // to that limit. The server has its own silence timer in runs/runs.go.
  check("runner/work.go", /alone = (\d+) \* time\.Minute/, {
    agents: "reach the server for about # minutes",
  });
  check("runs/pause.go", /patience\s+= (\d+) \* time\.Hour/, {
    agents: "After # hours without an answer",
  });
  check(
    "runs/pause.go",
    /patience\s+= (\d+) \* time\.Hour/,
    {},
    { "runWords.ts": "its question within # day" },
    (n) => Number(n) / 24,
  );
  check(
    "runs/approve.go",
    /decideWithin = (\d+) \* time\.Minute/,
    { agents: "After # minutes without a decision" },
    { "AgentTools.tsx": "you have # minutes to" },
  );
  const limits = "runner/limits.go";
  check(limits, /usualLimits\s+= limits\{Minutes: (\d+)/, {
    agents: "work for # minutes",
    security: "stops after # minutes",
  });
  check(limits, /usualLimits\s+= .*Cost: (\d+)/, {
    agents: "cost an estimated US$#,",
    security: "an estimated US$#,",
  });
  check(limits, /usualLimits\s+= .*Day: (\d+)/, {
    agents: "US$# a day",
    security: "US$# a day",
  });
  check(limits, /mostLimits\s+= limits\{Minutes: (\d+)/, {
    agents: "choose is # minutes",
    security: "up to # minutes",
  });
  check(limits, /mostLimits\s+= .*Cost: (\d+)/, {
    agents: "US$# for a run",
    security: "US$# for a run",
  });
  check(limits, /mostLimits\s+= .*Day: (\d+)/, {
    agents: "US$# a day",
    security: "US$# a day",
  });

  // The database counts billionths of a dollar. The notice compares
  // five times the amount used with four times the monthly limit.
  const spending = "ai/spending.go";
  check(spending, /return (\d+) \* Dollar, nil/, {
    "ai-help": "AI help stops at an estimated US$# a month",
  });
  check(
    "database/migrations/00018_ai_spending.sql",
    /monthly .* DEFAULT (\d+)/,
    { "ai-help": "at first an estimated US$#." },
    {},
    (n) => Number(n) / 1_000_000_000,
  );
  check(
    spending,
    /notice\.Used\*5 >= limit\*(\d+)/,
    { "ai-help": "Owners are told at #%" },
    {},
    (n) => (100 * Number(n)) / 5,
  );
  check(spending, /min\(price\.Input, price\.Output\) < (\d+)/, {
    "ai-help": "enter # as its price",
  });
  check(
    "ai/client.go",
    /askLimit\s+= (\d+) \* time\.Minute/,
    { "ai-help": "We wait # minutes" },
    {
      "ThreadSummary.tsx": "This can take up to # minutes.",
      "ThreadTicket.tsx": "This can take up to # minutes.",
    },
  );
  check(
    "ai/threads.go",
    /ask\.replies && thread\.Replies == (\d+)/,
    { "ai-help": "needs at least # reply" },
    {},
    (n) => Number(n) + 1,
  );
  check("web/src/summaries.ts", /const few = (\d+);/, {
    "ai-help": "at least # messages",
  });

  check("httpapi/httpapi.go", /liveBeat = (\d+) \* time\.Second/, {
    settings: "sign of life every # seconds",
  });
  check(
    "web/src/live.ts",
    /silenceLimit = ([\d_]+);/,
    { settings: "open for at least # seconds" },
    {},
    (n) => Number(n.replaceAll("_", "")) / 1000,
  );
  const config = "config/config.go";
  check(config, /network\.Bits\(\) == (\d+)/, { settings: "ports, `/#`" });
  check(config, /number < (\d+) \|\| number >/, {
    settings: "a whole number from # to",
  });
  check(config, /number < \d+ \|\| number > ([\d_]+)/, {
    settings: "#. Leave the setting out",
  });
  check(config, /limit = "(\d+)"/, { settings: "default of # GiB" });
  check(
    config,
    /Limit: number << (\d+)/,
    { settings: "Each GiB is # bytes" },
    {},
    (n) => 2 ** Number(n),
  );
  check("local/update.go", /kept = (\d+)/, {
    "own-computer": "last # backups from before updates",
  });
  check("local/update.go", /kept = (\d+)/, {
    "own-computer": "last # from before going back",
  });
  check(
    "desktop/src/updates.rs",
    /DAY: Duration = Duration::from_secs\((\d+) \* 60 \* 60\)/,
    { "mac-app": "once # day" },
    {},
    (s) => Number(s) / 24,
  );

  // These counts come from lists or conditions instead of numeric literals.
  check(
    "compose.yaml",
    /\nvolumes:\n((?: {2}.+\n)+)/,
    { commands: "in # volumes" },
    {},
    (s) => s.trimEnd().split("\n").length,
  );
  check(
    config,
    /(Server: getenv\("MAIL_.+)/,
    { settings: "Leave all # `MAIL_`" },
    {},
    (s) => s.split('getenv("MAIL_').length - 1,
  );
  check(
    "web/src/ChannelNotify.tsx",
    /const choices.* = \{([\s\S]*?)\n\};/,
    { inbox: "has # choices" },
    {},
    (s) => s.split("name:").length - 1,
  );
  check(
    accounts,
    /(case someone:\s+return ErrSignUpClosed)/,
    { "first-day": "link works for # account" },
    {},
    () => 1,
  );
  check(
    "httpapi/diagnostics.go",
    /time\.AfterFunc\((time\.Minute),/,
    { install: "once # minute at most" },
    {},
    () => 1,
  );

  // These estimates come from the text in the Mac app.
  const own = "desktop/pages/own.js";
  check(
    own,
    /first time can take (half) a minute/,
    { "own-computer": "first start can take # a minute" },
    {},
    () => 0.5,
  );
  check(own, /a lot of data, this can take (\d+) minutes/, {
    "own-computer": "a lot of data, this can take # minutes",
  });
});
